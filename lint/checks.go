package lint

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/modifier"
)

const maxEscapeDepth = 16

// appendMember appends an object member to a document path, quoting the key
// when it is not a plain identifier so a dot in a key cannot read as another
// level.
func appendMember(parent, key string) string {
	if isPlainKey(key) {
		return parent + "." + key
	}
	return parent + "[" + strconv.Quote(key) + "]"
}

func appendIndex(parent string, index int) string {
	return parent + "[" + strconv.Itoa(index) + "]"
}

func isPlainKey(key string) bool {
	if key == "" {
		return false
	}
	for _, r := range key {
		switch {
		case r == '_' || r == '$':
			continue
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			continue
		default:
			return false
		}
	}
	return true
}

func (l *linter) lintSpec(spec Spec) {
	switch typed := spec.Value.(type) {
	case *golt.Array:
		l.lintChainrSpec(typed, spec.Name, "$")
	default:
		l.addFinding(Finding{
			Code:     CodeInvalidSpec,
			Severity: SeverityError,
			Message:  "chainr spec must be a JSON array, got " + describeValue(spec.Value),
			Source:   spec.Name,
			Path:     "$",
		})
	}
	l.scan(spec.Name, spec.Value, "$", nil, false, 0)
}

func (l *linter) lintChainrSpec(spec *golt.Array, source, prefix string) {
	if spec == nil {
		return
	}
	if spec.Len() == 0 {
		l.addFinding(Finding{
			Code:     CodeInvalidSpec,
			Severity: SeverityError,
			Message:  "chainr spec must not be empty",
			Source:   source,
			Path:     prefix,
		})
		return
	}
	for index, item := range spec.Items() {
		stepPath := appendIndex(prefix, index)
		object, ok := item.(*golt.Object)
		if !ok {
			l.addFinding(Finding{
				Code:     CodeInvalidSpec,
				Severity: SeverityError,
				Message:  "chainr step must be a JSON object, got " + describeValue(item),
				Source:   source,
				Path:     stepPath,
			})
			continue
		}
		rawOperation, present := object.Get("operation")
		operation, ok := rawOperation.(string)
		if !present || !ok || strings.TrimSpace(operation) == "" {
			l.addFinding(Finding{
				Code:     CodeInvalidSpec,
				Severity: SeverityError,
				Message:  "chainr step needs a non-empty \"operation\" string",
				Source:   source,
				Path:     appendMember(stepPath, "operation"),
			})
			continue
		}
		if !l.registryOps[operation] {
			operationPath := appendMember(stepPath, "operation")
			l.addFinding(Finding{
				Code:        CodeUnknownOperation,
				Severity:    SeverityError,
				Message:     fmt.Sprintf("unknown operation %q", operation),
				Source:      source,
				Path:        operationPath,
				Suggestions: replaceSuggestion(operationPath, operation, l.registryOpNames),
			})
		}
		if operation == golt.ChainrOp {
			l.addFinding(Finding{
				Code:     CodeNestedChainr,
				Severity: SeverityError,
				Message:  "nested chainr step: golt refuses a chainr inside a chainr; put the inner steps in the surrounding chain",
				Source:   source,
				Path:     stepPath,
			})
			if rawSpec, present := object.Get("spec"); present {
				if nested, ok := rawSpec.(*golt.Array); ok {
					l.lintChainrSpec(nested, source, appendMember(stepPath, "spec"))
				}
			}
			continue
		}
		if strings.HasPrefix(operation, "modify-") {
			if rawSpec, present := object.Get("spec"); present {
				l.lintModifySpec(rawSpec, source, appendMember(stepPath, "spec"))
			}
		}
	}
}

// lintModifySpec walks a modify-* step's spec and checks every "=name" or
// "=name(...)" expression against the functions available to a spec.
func (l *linter) lintModifySpec(value any, source, path string) {
	switch typed := value.(type) {
	case *golt.Object:
		if typed == nil {
			return
		}
		for _, key := range typed.Keys() {
			member, _ := typed.Get(key)
			l.lintModifySpec(member, source, appendMember(path, key))
		}
	case map[string]any:
		for _, key := range sortedKeys(typed) {
			l.lintModifySpec(typed[key], source, appendMember(path, key))
		}
	case *golt.Array:
		if typed == nil {
			return
		}
		for index, item := range typed.Items() {
			l.lintModifySpec(item, source, appendIndex(path, index))
		}
	case []any:
		for index, item := range typed {
			l.lintModifySpec(item, source, appendIndex(path, index))
		}
	case string:
		name := expressionFunctionName(typed)
		if name != "" && !modifier.HasFunction(name) {
			l.addFinding(Finding{
				Code:        CodeUnknownFunction,
				Severity:    SeverityError,
				Message:     fmt.Sprintf("unknown modifier function %q", name),
				Source:      source,
				Path:        path,
				Suggestions: replaceFunctionSuggestion(path, typed, name, modifier.FunctionNames()),
			})
		}
	}
}

func expressionFunctionName(expression string) string {
	if !strings.HasPrefix(expression, "=") {
		return ""
	}
	body := expression[1:]
	if index := strings.IndexByte(body, '('); index >= 0 {
		body = body[:index]
	}
	return body
}

func (l *linter) lintTable(table Table) {
	l.lintMappingTable(table.Name, table.Value, "$")
	l.scan(table.Name, table.Value, "$", nil, false, 0)
}

func (l *linter) lintMappingTable(source string, value any, prefix string) {
	object, ok := value.(*golt.Object)
	if !ok {
		l.addFinding(Finding{
			Code:     CodeInvalidTable,
			Severity: SeverityError,
			Message:  "mapping table must be a JSON object, got " + describeValue(value),
			Source:   source,
			Path:     prefix,
		})
		return
	}
	lookupNames := make(map[string]bool)
	var lookupList []string
	if rawLookups, present := object.Get("lookups"); present {
		if lookups, ok := rawLookups.(*golt.Object); ok {
			for _, name := range lookups.Keys() {
				lookupNames[name] = true
			}
			lookupList = sortedNames(lookupNames)
			lookupsPath := appendMember(prefix, "lookups")
			for _, name := range lookups.Keys() {
				rawDefinition, _ := lookups.Get(name)
				definition, ok := rawDefinition.(*golt.Object)
				if !ok {
					continue
				}
				rawReverse, present := definition.Get("reverseOf")
				if !present {
					continue
				}
				referenced, ok := rawReverse.(string)
				if !ok || lookupNames[referenced] {
					continue
				}
				reversePath := appendMember(appendMember(lookupsPath, name), "reverseOf")
				l.addFinding(Finding{
					Code:        CodeUndefinedTable,
					Severity:    SeverityError,
					Message:     fmt.Sprintf("reverseOf names undefined lookup table %q", referenced),
					Source:      source,
					Path:        reversePath,
					Suggestions: replaceSuggestion(reversePath, referenced, lookupList),
				})
			}
		}
	}
	rulesPath := appendMember(prefix, "rules")
	if rawRules, present := object.Get("rules"); present {
		if rules, ok := rawRules.(*golt.Array); ok {
			for index, item := range rules.Items() {
				l.lintMappingRule(source, appendIndex(rulesPath, index), item, lookupNames, lookupList, false)
			}
		}
	}
	if rawTemplates, present := object.Get("templates"); present {
		if templates, ok := rawTemplates.(*golt.Object); ok {
			templatesPath := appendMember(prefix, "templates")
			for _, name := range templates.Keys() {
				rawDefinition, _ := templates.Get(name)
				definition, ok := rawDefinition.(*golt.Object)
				if !ok {
					continue
				}
				rawRules, present := definition.Get("rules")
				if !present {
					continue
				}
				rules, ok := rawRules.(*golt.Array)
				if !ok {
					continue
				}
				rulesPath := appendMember(appendMember(templatesPath, name), "rules")
				for index, item := range rules.Items() {
					l.lintMappingRule(source, appendIndex(rulesPath, index), item, lookupNames, lookupList, true)
				}
			}
		}
	}
}

func (l *linter) lintMappingRule(source, rulePath string, item any, lookupNames map[string]bool, lookupList []string, template bool) {
	object, ok := item.(*golt.Object)
	if !ok {
		return
	}
	if rawLookup, present := object.Get("lookup"); present {
		if name, ok := rawLookup.(string); ok && !(template && strings.ContainsAny(name, "{}")) {
			if !lookupNames[name] {
				lookupPath := appendMember(rulePath, "lookup")
				l.addFinding(Finding{
					Code:        CodeUndefinedTable,
					Severity:    SeverityError,
					Message:     fmt.Sprintf("undefined lookup table %q", name),
					Source:      source,
					Path:        lookupPath,
					Suggestions: replaceSuggestion(lookupPath, name, lookupList),
				})
			}
		}
	}
	if rawFn, present := object.Get("fn"); present {
		if name, ok := rawFn.(string); ok && name != "" && !(template && strings.ContainsAny(name, "{}")) {
			if !modifier.HasFunction(name) {
				fnPath := appendMember(rulePath, "fn")
				l.addFinding(Finding{
					Code:        CodeUnknownFunction,
					Severity:    SeverityError,
					Message:     fmt.Sprintf("unknown modifier function %q", name),
					Source:      source,
					Path:        fnPath,
					Suggestions: replaceSuggestion(fnPath, name, modifier.FunctionNames()),
				})
			}
		}
	}
}

type nodeInfo struct {
	loc           Location
	order         int
	intentional   bool
	exactHash     string
	templateHash  string
	structureHash string
	exactSize     int
	fullSize      int
	ancestors     []string
}

// scan walks one value, recording container subtrees for duplicate and size
// analysis, checking rule set identities, and following strings that hold
// escaped JSON shaped like a spec or a mapping table.
func (l *linter) scan(source string, value any, path string, ancestors []string, inheritedIntentional bool, escapeDepth int) {
	switch typed := value.(type) {
	case *golt.Object:
		if typed == nil {
			return
		}
		intentional := inheritedIntentional || objectHasIntentionalMarker(typed)
		l.recordNode(source, typed, path, ancestors, intentional)
		l.checkRuleSet(source, path, typed)
		next := appendAncestor(ancestors, path)
		for _, key := range typed.Keys() {
			member, _ := typed.Get(key)
			l.scan(source, member, appendMember(path, key), next, intentional, escapeDepth)
		}
	case map[string]any:
		intentional := inheritedIntentional || mapHasIntentionalMarker(typed)
		l.recordNode(source, typed, path, ancestors, intentional)
		l.checkRuleSet(source, path, typed)
		next := appendAncestor(ancestors, path)
		for _, key := range sortedKeys(typed) {
			l.scan(source, typed[key], appendMember(path, key), next, intentional, escapeDepth)
		}
	case *golt.Array:
		if typed == nil {
			return
		}
		l.recordNode(source, typed, path, ancestors, inheritedIntentional)
		next := appendAncestor(ancestors, path)
		for index, item := range typed.Items() {
			l.scan(source, item, appendIndex(path, index), next, inheritedIntentional, escapeDepth)
		}
	case []any:
		l.recordNode(source, typed, path, ancestors, inheritedIntentional)
		next := appendAncestor(ancestors, path)
		for index, item := range typed {
			l.scan(source, item, appendIndex(path, index), next, inheritedIntentional, escapeDepth)
		}
	case string:
		l.checkEscapedJSON(source, typed, path, ancestors, inheritedIntentional, escapeDepth)
	}
}

func (l *linter) recordNode(source string, value any, path string, ancestors []string, intentional bool) {
	exact, err := encodeCanonical(make([]byte, 0, 64), value, scalarExact, true)
	if err != nil {
		return
	}
	full, err := encodeCanonical(make([]byte, 0, 64), value, scalarExact, false)
	if err != nil {
		return
	}
	template, err := encodeCanonical(make([]byte, 0, 64), value, scalarTemplate, true)
	if err != nil {
		return
	}
	structure, err := encodeCanonical(make([]byte, 0, 64), value, scalarStructure, true)
	if err != nil {
		return
	}
	l.nodes = append(l.nodes, nodeInfo{
		loc:           Location{Source: source, Path: path},
		order:         l.order,
		intentional:   intentional,
		exactHash:     hashBytes(exact),
		templateHash:  hashBytes(template),
		structureHash: hashBytes(structure),
		exactSize:     len(exact),
		fullSize:      len(full),
		ancestors:     append([]string(nil), ancestors...),
	})
	l.order++
}

func (l *linter) checkRuleSet(source, path string, value any) {
	var rawID, rawVersion any
	switch typed := value.(type) {
	case *golt.Object:
		if typed == nil {
			return
		}
		var hasID, hasVersion bool
		rawID, hasID = typed.Get("ruleSetId")
		rawVersion, hasVersion = typed.Get("version")
		if !hasID || !hasVersion {
			return
		}
	case map[string]any:
		var hasID, hasVersion bool
		rawID, hasID = typed["ruleSetId"]
		rawVersion, hasVersion = typed["version"]
		if !hasID || !hasVersion {
			return
		}
	default:
		return
	}
	idJSON, err := golt.CanonicalJSON(rawID)
	if err != nil {
		return
	}
	versionJSON, err := golt.CanonicalJSON(rawVersion)
	if err != nil {
		return
	}
	key := string(idJSON) + "\x00" + string(versionJSON)
	location := Location{Source: source, Path: path}
	prior := l.ruleSets[key]
	if len(prior) > 0 {
		related := append([]Location(nil), prior...)
		l.addFinding(Finding{
			Code:     CodeDuplicateRuleSet,
			Severity: SeverityError,
			Message:  fmt.Sprintf("ruleSetId %s version %s already appears", idJSON, versionJSON),
			Source:   source,
			Path:     path,
			Related:  related,
		})
	}
	l.ruleSets[key] = append(prior, location)
}

func (l *linter) checkEscapedJSON(source, text, path string, ancestors []string, inheritedIntentional bool, escapeDepth int) {
	if escapeDepth >= maxEscapeDepth {
		return
	}
	trimmed := strings.TrimSpace(text)
	if len(trimmed) == 0 || (trimmed[0] != '{' && trimmed[0] != '[') {
		return
	}
	decoded, err := golt.Decode([]byte(trimmed))
	if err != nil {
		return
	}
	kind, shape := "", ""
	switch typed := decoded.(type) {
	case *golt.Array:
		if looksLikeChainrSpec(typed) {
			kind, shape = "spec", "chainr spec"
		}
	case *golt.Object:
		if looksLikeMappingTable(typed) {
			kind, shape = "table", "mapping table"
		}
	}
	if kind == "" {
		return
	}
	l.addFinding(Finding{
		Code:     CodeEscapedJSON,
		Severity: SeverityWarning,
		Message:  fmt.Sprintf("string holds escaped JSON that looks like a %s; store it as nested JSON so lint and diff can inspect it", shape),
		Source:   source,
		Path:     path,
		Suggestions: []Suggestion{{
			Kind:     SuggestionReplace,
			Message:  "replace the escaped JSON string with the decoded JSON value",
			Path:     path,
			Value:    decoded,
			Expected: text,
		}},
	})
	if kind == "spec" {
		l.lintChainrSpec(decoded.(*golt.Array), source, path)
	} else {
		l.lintMappingTable(source, decoded, path)
	}
	l.scan(source, decoded, path, ancestors, inheritedIntentional, escapeDepth+1)
}

func looksLikeChainrSpec(array *golt.Array) bool {
	if array == nil || array.Len() == 0 {
		return false
	}
	for _, item := range array.Items() {
		object, ok := item.(*golt.Object)
		if !ok {
			return false
		}
		rawOperation, present := object.Get("operation")
		if !present {
			return false
		}
		if _, ok := rawOperation.(string); !ok {
			return false
		}
	}
	return true
}

func looksLikeMappingTable(object *golt.Object) bool {
	if object == nil {
		return false
	}
	rawRules, present := object.Get("rules")
	if !present {
		return false
	}
	rules, ok := rawRules.(*golt.Array)
	if !ok || rules.Len() == 0 {
		return false
	}
	sawRuleKey := false
	for _, item := range rules.Items() {
		rule, ok := item.(*golt.Object)
		if !ok {
			return false
		}
		for _, key := range []string{"from", "to", "fn", "lookup", "default", "drop", "expand"} {
			if _, present := rule.Get(key); present {
				sawRuleKey = true
				break
			}
		}
	}
	return sawRuleKey
}

func objectHasIntentionalMarker(object *golt.Object) bool {
	if object == nil {
		return false
	}
	raw, present := object.Get(intentionalMarker)
	if !present {
		return false
	}
	flag, ok := raw.(bool)
	return ok && flag
}

func mapHasIntentionalMarker(m map[string]any) bool {
	raw, present := m[intentionalMarker]
	if !present {
		return false
	}
	flag, ok := raw.(bool)
	return ok && flag
}

func appendAncestor(ancestors []string, path string) []string {
	next := make([]string, len(ancestors)+1)
	copy(next, ancestors)
	next[len(ancestors)] = path
	return next
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
