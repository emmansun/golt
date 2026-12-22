// Package mapping compiles a declarative mapping table into a golt chainr
// spec.
//
// A mapping table describes which input path goes to which output path, with
// optional function calls, lookups, defaults and drops. It is a compact way to
// write the common data-shaping mappings; the result is a chainr spec made of
// the stock shift, modify-overwrite-beta, default and remove operations, so it
// can be inspected, traced or replaced by a hand written spec. A lookup rule
// uses the table's optional "mode": the default "runtime" calls the modifier
// function this package registers as [LookupFunctionName], so its compiled spec
// must run in a process where this package is present, not on another JOLT
// implementation; "stock" expands the entries at compile time into literal
// shift rules that need no function, at the cost of larger specs and limited
// entries (string values and defaults, no normalize, no "|", scalar source
// values).
//
// The table is a JSON object with an optional "lookups" member, an optional
// "templates" member, an optional "mode" member, optional "title",
// "description" and "intent" string metadata, and a required "rules" member
// holding a non-empty array of rule objects. The metadata strings are carried
// for readers only: compilation ignores them, they never enter the generated
// spec, and they are not a configuration language.
//
//	{"lookups": {
//	  "country": {"entries": {"US": "United States", "FR": "France"}}
//	 },
//	 "rules": [
//	  {"from": "order.id", "to": "orderId"},
//	  {"from": "items[].sku", "to": "lines[].code"},
//	  {"to": "lines[].quantity", "fn": "toInteger", "from": "items[].qty"},
//	  {"to": "lines[].label", "fn": "concat", "args": [
//	    {"from": "items[].sku"}, {"value": "-"}, {"from": "items[].unit"}
//	  ]},
//	  {"from": "origin", "to": "originCountry", "lookup": "country", "unknown": "drop"},
//	  {"to": "currency", "default": "USD"},
//	  {"from": "order.secret", "drop": true}
//	 ]}
//
// A template under "templates" is a named rule list with declared parameters
// written "{name}" in rule strings. A rule {"expand": "name", "with": {...}}
// is replaced at compile time by the template's rules with the parameters
// substituted, and the expanded rules go through the same checks as rules
// written directly. Templates may not expand other templates.
//
// A path is a dot separated list of literal keys, each optionally ending in
// "[]" to walk an array. The first segment is always a literal key. Literal
// segments may not contain whitespace or any of the JOLT path characters
// . * @ $ & [ ] | # ? \ ' , ( ) ".
//
// A [] on the output side takes its index from the matching [] on the input
// side, so the two sides must have the same number of wildcards. An input path
// with wildcards mapped to a target without any aggregates its values into one
// array, the way a shift writes several values to one output path.
package mapping

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"

	"github.com/emmansun/golt/internal/doc"
	"github.com/emmansun/golt/internal/modifier"
)

// ruleKind is which kind of rule one table entry is.
type ruleKind int

const (
	ruleCopy ruleKind = iota
	ruleFunction
	ruleDefault
	ruleDrop
	ruleLookup
)

// segment is one dot separated piece of a mapping path: either a literal key
// or the array wildcard written "[]".
type segment struct {
	key      string
	wildcard bool
}

// mappingPath is a parsed mapping path.
type mappingPath struct {
	raw           string
	segments      []segment
	wildcards     int
	wildPositions []int
}

// wildcardClass says how a function's source argument relates to the target's
// array wildcards.
type wildcardClass int

const (
	// aligned: the argument has the same wildcards as the target, so each
	// target instance reads the value at the same index.
	aligned wildcardClass = iota
	// broadcast: the argument has no wildcards and the target does, so the one
	// value is read by every target instance.
	broadcast
	// collect: the argument has wildcards and the target does not, so all
	// matches are gathered into one list.
	collect
)

// functionArg is one argument of a function rule: either a source path or a
// constant.
type functionArg struct {
	isSource bool
	from     mappingPath
	value    any
	class    wildcardClass
}

// mappingRule is one parsed and validated rule of the table.
type mappingRule struct {
	index int
	kind  ruleKind

	// sourcePath is the JSON path of the table entry the rule was written at,
	// such as $.rules[2]. It stays the expand rule's path for rules produced
	// by a template.
	sourcePath string

	from mappingPath
	to   mappingPath

	// fn is the function name of a function rule. hasArgs tells the shorthand
	// {"from": path, ...} form from the {"args": [...]} form.
	fn      string
	args    []functionArg
	hasArgs bool

	// lookupName names the top-level lookup table a lookup rule reads, and
	// lookup is the resolved table. unknown is keep, drop or default, and
	// lookupDefault is the value written by the default policy.
	lookupName    string
	lookup        *lookupTable
	unknown       string
	lookupDefault any

	defaultValue any

	// template and with record the expand rule a template-produced rule came
	// from, so a rule list or diff can name its role without re-reading the
	// table's "templates" member. Both are empty for a rule written directly.
	template string
	with     map[string]string

	// needsCheck is true for a function rule whose target is created by the
	// shift step (from shorthand, or any source argument): the modify step must
	// only descend into and write levels that already exist, so a missing
	// source leaves no empty containers behind.
	needsCheck bool
}

// forbiddenPathChars are the characters a literal segment may not contain:
// the JOLT path symbols, the characters that would break a generated function
// call or transpose argument, and the quote.
const forbiddenPathChars = `.*@$&[]|#?\',()"`

// mode says how lookup rules are compiled. In runtime mode, the default, a
// lookup calls a modifier function registered by this package. In stock mode a
// lookup is expanded at compile time into literal shift rules.
const (
	modeRuntime = "runtime"
	modeStock   = "stock"
)

// mappingTable is a parsed table: its rules and the lookup tables they share.
// dedupe asks stock mode to compile lookup rules that share a table and policy
// through one dictionary instead of one expanded dictionary per rule. The
// metadata strings are validated and kept for explanation only; they do not
// affect compilation.
type mappingTable struct {
	mode          string
	dedupe        bool
	metadata      tableMetadata
	rules         []mappingRule
	lookups       map[string]*lookupTable
	order         []string
	templates     map[string]*mappingTemplate
	templateOrder []string
}

// tableMetadata holds the optional reader-facing strings of a table.
type tableMetadata struct {
	title       string
	description string
	intent      string
}

// parseTable reads the top-level table object, its lookup tables and its rules.
func parseTable(table any) (*mappingTable, error) {
	object, ok := table.(*doc.Object)
	if !ok {
		return nil, newError(CodeInvalidTable, "mapping table must be a JSON object with a \"rules\" array, got %s", describeValue(table)).atPath("$")
	}
	if err := checkKeysAt(object, "$", "rules", "lookups", "mode", "dedupe", "templates", "title", "description", "intent"); err != nil {
		return nil, enrich(CodeInvalidTable, err, "mapping table: %v", err)
	}
	metadata, err := parseTableMetadata(object)
	if err != nil {
		return nil, err
	}
	mode := modeRuntime
	if rawMode, present := object.Get("mode"); present {
		text, ok := rawMode.(string)
		if !ok {
			return nil, newError(CodeInvalidTable, "mapping table \"mode\" must be a string, got %s", describeValue(rawMode)).atPath("$.mode")
		}
		switch text {
		case modeRuntime, modeStock:
			mode = text
		default:
			return nil, newError(CodeInvalidTable, "mapping table \"mode\" must be \"runtime\" or \"stock\", got %q", text).atPath("$.mode")
		}
	}
	dedupe := false
	if rawDedupe, present := object.Get("dedupe"); present {
		value, ok := rawDedupe.(bool)
		if !ok {
			return nil, newError(CodeInvalidTable, "mapping table \"dedupe\" must be true or false, got %s", describeValue(rawDedupe)).atPath("$.dedupe")
		}
		if mode != modeStock {
			return nil, newError(CodeInvalidTable, "mapping table \"dedupe\" is only allowed with \"mode\": \"stock\"").atPath("$.dedupe")
		}
		dedupe = value
	}
	lookups, order, err := parseLookups(object)
	if err != nil {
		return nil, err
	}
	templates, templateOrder, err := parseTemplates(object)
	if err != nil {
		return nil, err
	}
	rawRules, present := object.Get("rules")
	if !present {
		return nil, newError(CodeInvalidTable, "mapping table needs a \"rules\" member").atPath("$.rules")
	}
	rulesArray, ok := rawRules.(*doc.Array)
	if !ok {
		return nil, newError(CodeInvalidTable, "mapping table \"rules\" must be an array, got %s", describeValue(rawRules)).atPath("$.rules")
	}
	if rulesArray.Len() == 0 {
		return nil, newError(CodeInvalidTable, "mapping table \"rules\" must not be empty").atPath("$.rules")
	}
	rules := make([]mappingRule, 0, rulesArray.Len())
	used := make(map[string]bool, len(lookups))
	for _, definition := range lookups {
		if definition.reverseOf != "" {
			used[definition.reverseOf] = true
		}
	}
	usedTemplates := make(map[string]bool, len(templates))
	accept := func(rule mappingRule) error {
		if rule.kind == ruleLookup {
			used[rule.lookupName] = true
			if mode == modeStock {
				if err := validateStockLookupRule(rule); err != nil {
					return err
				}
			}
		}
		rules = append(rules, rule)
		return nil
	}
	for rawIndex, item := range rulesArray.Items() {
		sourcePath := jsonPathIndex("$.rules", rawIndex)
		object, ok := item.(*doc.Object)
		if !ok {
			return nil, newError(CodeInvalidRule, "rule %d: expected an object, got %s", len(rules), describeValue(item)).atRule(len(rules)).atPath(sourcePath)
		}
		if _, hasExpand := object.Get("expand"); hasExpand {
			rawExpand, _ := object.Get("expand")
			expanded, err := expandTemplateRule(len(rules), sourcePath, object, templates)
			if err != nil {
				return nil, err
			}
			templateName := rawExpand.(string)
			usedTemplates[templateName] = true
			with := templateArguments(object)
			for _, expandedObject := range expanded {
				rule, err := parseRule(len(rules), sourcePath, expandedObject, lookups)
				if err != nil {
					if structured, ok := AsError(err); ok && structured.Template == "" {
						err = structured.atTemplate(templateName)
					}
					return nil, err
				}
				rule.template = templateName
				rule.with = with
				if err := accept(rule); err != nil {
					return nil, err
				}
			}
			continue
		}
		rule, err := parseRule(len(rules), sourcePath, object, lookups)
		if err != nil {
			return nil, err
		}
		if err := accept(rule); err != nil {
			return nil, err
		}
	}
	for _, name := range templateOrder {
		if !usedTemplates[name] {
			return nil, newError(CodeInvalidTemplate, "template %q is not used by any expand rule", name).atTemplate(name).atPath(jsonPathMember("$.templates", name))
		}
	}
	for _, name := range order {
		if !used[name] {
			return nil, newError(CodeInvalidLookup, "lookup %q is not used by any rule or reverseOf", name).atLookup(name).atPath(jsonPathMember("$.lookups", name))
		}
	}
	return &mappingTable{
		mode:          mode,
		dedupe:        dedupe,
		metadata:      metadata,
		rules:         rules,
		lookups:       lookups,
		order:         order,
		templates:     templates,
		templateOrder: templateOrder,
	}, nil
}

// parseTableMetadata validates the optional top-level metadata strings. They
// are deliberately a fixed set of plain strings: metadata documents a table
// for humans and must not grow into another way to configure behavior.
func parseTableMetadata(object *doc.Object) (tableMetadata, error) {
	var metadata tableMetadata
	fields := []struct {
		key    string
		target *string
	}{
		{"title", &metadata.title},
		{"description", &metadata.description},
		{"intent", &metadata.intent},
	}
	for _, field := range fields {
		raw, present := object.Get(field.key)
		if !present {
			continue
		}
		text, ok := raw.(string)
		if !ok {
			return tableMetadata{}, newError(CodeInvalidTable, "mapping table %q must be a string, got %s", field.key, describeValue(raw)).atPath(jsonPathMember("$", field.key))
		}
		*field.target = text
	}
	return metadata, nil
}

// templateArguments reads the validated "with" object of an expand rule as
// the string arguments the template received.
func templateArguments(object *doc.Object) map[string]string {
	rawWith, present := object.Get("with")
	if !present {
		return nil
	}
	withObject, ok := rawWith.(*doc.Object)
	if !ok {
		return nil
	}
	args := make(map[string]string, withObject.Len())
	for _, key := range withObject.Keys() {
		rawValue, _ := withObject.Get(key)
		if text, ok := rawValue.(string); ok {
			args[key] = text
		}
	}
	return args
}

// validateStockLookupRule rejects a lookup the compile-time expansion cannot
// express in stock shift rules. Each message names the runtime mode as the
// alternative that supports the feature.
func validateStockLookupRule(rule mappingRule) error {
	table := rule.lookup
	fail := func(format string, args ...any) error {
		e := newError(CodeInvalidRule, format, args...).atRule(rule.index).atPath(rule.sourcePath).atLookup(rule.lookupName)
		if rule.template != "" {
			e.atTemplate(rule.template)
		}
		return e
	}
	if len(table.normalize) > 0 {
		return fail("rule %d: stock lookup %q cannot normalize the input; use \"mode\": \"runtime\"", rule.index, rule.lookupName)
	}
	for _, key := range table.order {
		if strings.ContainsRune(key, '|') {
			return fail("rule %d: stock lookup %q entry key %q cannot contain \"|\"; use \"mode\": \"runtime\"", rule.index, rule.lookupName, key)
		}
		if key == "*" && rule.unknown != "drop" {
			return fail("rule %d: stock lookup %q entry key \"*\" conflicts with its \"unknown\": %q fallback; use \"mode\": \"runtime\"", rule.index, rule.lookupName, rule.unknown)
		}
		value := table.entries[key]
		text, ok := value.(string)
		if !ok {
			return fail("rule %d: stock lookup %q entry %q value must be a string; use \"mode\": \"runtime\" for number and boolean values", rule.index, rule.lookupName, key)
		}
		if strings.ContainsRune(text, '|') {
			return fail("rule %d: stock lookup %q entry %q value cannot contain \"|\"; use \"mode\": \"runtime\"", rule.index, rule.lookupName, key)
		}
	}
	if rule.unknown == "default" {
		text, ok := rule.lookupDefault.(string)
		if !ok {
			return fail("rule %d: stock lookup %q default must be a string; use \"mode\": \"runtime\" for number and boolean defaults", rule.index, rule.lookupName)
		}
		if strings.ContainsRune(text, '|') {
			return fail("rule %d: stock lookup %q default cannot contain \"|\"; use \"mode\": \"runtime\"", rule.index, rule.lookupName)
		}
	}
	return nil
}

// parseLookups reads the top-level "lookups" object and resolves every
// reverseOf entry into its own entries.
func parseLookups(table *doc.Object) (map[string]*lookupTable, []string, error) {
	lookups := make(map[string]*lookupTable)
	raw, present := table.Get("lookups")
	if !present {
		return lookups, nil, nil
	}
	object, ok := raw.(*doc.Object)
	if !ok {
		return nil, nil, newError(CodeInvalidTable, "mapping table \"lookups\" must be an object, got %s", describeValue(raw)).atPath("$.lookups")
	}
	order := make([]string, 0, object.Len())
	for _, name := range object.Keys() {
		path := jsonPathMember("$.lookups", name)
		if !validFunctionName(name) {
			return nil, nil, newError(CodeInvalidLookup, "lookup name %q is not a valid identifier", name).atLookup(name).atPath(path)
		}
		rawDefinition, _ := object.Get(name)
		definitionObject, ok := rawDefinition.(*doc.Object)
		if !ok {
			return nil, nil, newError(CodeInvalidLookup, "lookup %q: expected an object, got %s", name, describeValue(rawDefinition)).atLookup(name).atPath(path)
		}
		definition, err := parseLookupDefinition(name, definitionObject)
		if err != nil {
			return nil, nil, err
		}
		lookups[name] = definition
		order = append(order, name)
	}
	for _, name := range order {
		definition := lookups[name]
		if definition.reverseOf == "" {
			continue
		}
		if err := resolveReverse(name, definition, lookups); err != nil {
			return nil, nil, err
		}
	}
	return lookups, order, nil
}

// parseLookupDefinition validates one lookup table definition: either entries,
// or a reverseOf reference to a forward table.
func parseLookupDefinition(name string, object *doc.Object) (*lookupTable, error) {
	basePath := jsonPathMember("$.lookups", name)
	entriesPath := jsonPathMember(basePath, "entries")
	failAt := func(path, format string, args ...any) (*lookupTable, error) {
		return nil, newError(CodeInvalidLookup, "lookup %q: %s", name, fmt.Sprintf(format, args...)).atLookup(name).atPath(path)
	}
	fail := func(format string, args ...any) (*lookupTable, error) {
		return failAt(basePath, format, args...)
	}
	if err := checkKeysAt(object, basePath, "entries", "reverseOf", "normalize"); err != nil {
		wrapped := enrich(CodeInvalidLookup, err, "lookup %q: %v", name, err)
		if wrapped.Lookup == "" {
			wrapped.atLookup(name)
		}
		if wrapped.Path == "" {
			wrapped.atPath(basePath)
		}
		return nil, wrapped
	}
	rawEntries, hasEntries := object.Get("entries")
	rawReverse, hasReverse := object.Get("reverseOf")
	if hasEntries == hasReverse {
		return fail("needs exactly one of \"entries\" and \"reverseOf\"")
	}
	definition := &lookupTable{name: name}
	if hasReverse {
		text, ok := rawReverse.(string)
		if !ok || text == "" {
			return failAt(jsonPathMember(basePath, "reverseOf"), "\"reverseOf\" must be a non-empty string")
		}
		definition.reverseOf = text
	} else {
		entriesObject, ok := rawEntries.(*doc.Object)
		if !ok {
			return failAt(entriesPath, "\"entries\" must be an object, got %s", describeValue(rawEntries))
		}
		if entriesObject.Len() == 0 {
			return failAt(entriesPath, "\"entries\" must not be empty")
		}
		definition.entries = make(map[string]any, entriesObject.Len())
		for _, key := range entriesObject.Keys() {
			if key == "" {
				return failAt(entriesPath, "entry key must not be empty")
			}
			value, _ := entriesObject.Get(key)
			if err := validateLookupEntryValue(value); err != nil {
				return failAt(jsonPathMember(entriesPath, key), "entry %q: %v", key, err)
			}
			definition.entries[key] = value
			definition.order = append(definition.order, key)
		}
	}
	if rawNormalize, present := object.Get("normalize"); present {
		normalizePath := jsonPathMember(basePath, "normalize")
		array, ok := rawNormalize.(*doc.Array)
		if !ok {
			return failAt(normalizePath, "\"normalize\" must be an array, got %s", describeValue(rawNormalize))
		}
		for index, item := range array.Items() {
			stepPath := jsonPathIndex(normalizePath, index)
			step, ok := item.(string)
			if !ok {
				return failAt(stepPath, "normalize step %d must be a string, got %s", index, describeValue(item))
			}
			switch step {
			case "trim", "lower", "upper":
				definition.normalize = append(definition.normalize, step)
			default:
				return failAt(stepPath, "normalize step %d is %q, want \"trim\", \"lower\" or \"upper\"", index, step)
			}
		}
	}
	return definition, nil
}

// resolveReverse fills definition.entries with the inverse of its source table.
// The source values become keys, so each has to be a unique non-empty string.
// The reverse table's own normalize steps are applied to the derived keys
// because a lookup normalizes its input text before matching; the forward
// table's normalize steps do not change its values. Normalized keys must stay
// non-empty and unique.
func resolveReverse(name string, definition *lookupTable, lookups map[string]*lookupTable) error {
	basePath := jsonPathMember("$.lookups", name)
	reversePath := jsonPathMember(basePath, "reverseOf")
	failAt := func(path, format string, args ...any) error {
		return newError(CodeInvalidLookup, "lookup %q: %s", name, fmt.Sprintf(format, args...)).atLookup(name).atPath(path)
	}
	fail := func(format string, args ...any) error {
		return failAt(basePath, format, args...)
	}
	if definition.reverseOf == name {
		return failAt(reversePath, "\"reverseOf\" cannot name itself")
	}
	source, ok := lookups[definition.reverseOf]
	if !ok {
		return failAt(reversePath, "\"reverseOf\" names unknown lookup table %q", definition.reverseOf)
	}
	if source.reverseOf != "" {
		return failAt(reversePath, "\"reverseOf\" must name a forward lookup table, but %q is itself reverseOf", definition.reverseOf)
	}
	definition.entries = make(map[string]any, len(source.order))
	seen := make(map[string]string, len(source.order))
	seenKey := make(map[string]string, len(source.order))
	for _, key := range source.order {
		value := source.entries[key]
		text, ok := value.(string)
		if !ok {
			return fail("cannot reverse %q: entry %q value must be a string to become a key, got %s", definition.reverseOf, key, describeValue(value))
		}
		if text == "" {
			return fail("cannot reverse %q: entry %q has an empty value", definition.reverseOf, key)
		}
		if previous, duplicate := seen[text]; duplicate {
			return fail("cannot reverse %q: value %q is produced by both %q and %q", definition.reverseOf, text, previous, key)
		}
		seen[text] = key
		derived := applyNormalize(text, definition.normalize)
		if derived == "" {
			return fail("cannot reverse %q: entry %q value %q is empty after normalize", definition.reverseOf, key, text)
		}
		if previous, duplicate := seenKey[derived]; duplicate {
			return fail("cannot reverse %q: normalized key %q is produced by both %q and %q", definition.reverseOf, derived, previous, key)
		}
		seenKey[derived] = key
		definition.entries[derived] = key
		definition.order = append(definition.order, derived)
	}
	return nil
}

// validateLookupEntryValue checks that a lookup table maps to a scalar the
// generated output can hold.
func validateLookupEntryValue(value any) error {
	switch typed := value.(type) {
	case string, bool:
		return nil
	case json.Number:
		return validateNumber(typed)
	}
	return fmt.Errorf("value must be a string, number or boolean, got %s", describeValue(value))
}

// parseRule validates one rule object and the shape of its paths.
func parseRule(index int, sourcePath string, object *doc.Object, lookups map[string]*lookupTable) (mappingRule, error) {
	if _, hasLookup := object.Get("lookup"); hasLookup {
		return parseLookupRule(index, sourcePath, object, lookups)
	}
	rule := mappingRule{index: index, sourcePath: sourcePath}
	failAt := func(path, format string, args ...any) (mappingRule, error) {
		e := newError(CodeInvalidRule, "rule %d: %s", index, fmt.Sprintf(format, args...))
		e.atRule(index).atPath(path)
		return mappingRule{}, e
	}
	fail := func(format string, args ...any) (mappingRule, error) {
		return failAt(sourcePath, format, args...)
	}
	wrap := func(err error) (mappingRule, error) {
		return mappingRule{}, ruleFailure(CodeInvalidRule, rule, err, "rule %d: %v", index, err)
	}

	_, hasDrop := object.Get("drop")
	_, hasDefault := object.Get("default")
	_, hasFn := object.Get("fn")
	_, hasFrom := object.Get("from")
	_, hasTo := object.Get("to")
	_, hasArgs := object.Get("args")

	switch {
	case hasDrop:
		if err := checkKeysAt(object, sourcePath, "from", "drop"); err != nil {
			return wrap(err)
		}
		if !hasFrom {
			return fail("a drop rule needs \"from\"")
		}
		rawFrom, _ := object.Get("from")
		from, err := parsePath(rawFrom, "from", jsonPathMember(sourcePath, "from"))
		if err != nil {
			return wrap(err)
		}
		rawDrop, _ := object.Get("drop")
		dropped, ok := rawDrop.(bool)
		if !ok || !dropped {
			return failAt(jsonPathMember(sourcePath, "drop"), "\"drop\" must be true")
		}
		rule.kind = ruleDrop
		rule.from = from
		return rule, nil

	case hasDefault:
		if err := checkKeysAt(object, sourcePath, "to", "default"); err != nil {
			return wrap(err)
		}
		if !hasTo {
			return fail("a default rule needs \"to\"")
		}
		rawTo, _ := object.Get("to")
		to, err := parsePath(rawTo, "to", jsonPathMember(sourcePath, "to"))
		if err != nil {
			return wrap(err)
		}
		if to.wildcards > 0 {
			return failAt(jsonPathMember(sourcePath, "to"), "default target %q may not contain []", to.raw)
		}
		rawDefault, _ := object.Get("default")
		if err := validateDefaultValue(rawDefault); err != nil {
			return failAt(jsonPathMember(sourcePath, "default"), "%v", err)
		}
		rule.kind = ruleDefault
		rule.to = to
		rule.defaultValue = rawDefault
		return rule, nil

	case hasFn:
		if err := checkKeysAt(object, sourcePath, "to", "fn", "from", "args"); err != nil {
			return wrap(err)
		}
		if !hasTo {
			return fail("a function rule needs \"to\"")
		}
		rawTo, _ := object.Get("to")
		to, err := parsePath(rawTo, "to", jsonPathMember(sourcePath, "to"))
		if err != nil {
			return wrap(err)
		}
		rawFn, _ := object.Get("fn")
		name, ok := rawFn.(string)
		if !ok {
			return failAt(jsonPathMember(sourcePath, "fn"), "\"fn\" must be a string")
		}
		if !validFunctionName(name) {
			return failAt(jsonPathMember(sourcePath, "fn"), "%q is not a valid function name", name)
		}
		if !modifier.HasFunction(name) {
			return failAt(jsonPathMember(sourcePath, "fn"), "unknown function %q", name)
		}
		if hasFrom == hasArgs {
			return fail("a function rule needs exactly one of \"from\" and \"args\"")
		}
		rule.kind = ruleFunction
		rule.to = to
		rule.fn = name

		if hasFrom {
			rawFrom, _ := object.Get("from")
			from, err := parsePath(rawFrom, "from", jsonPathMember(sourcePath, "from"))
			if err != nil {
				return wrap(err)
			}
			if to.wildcards != 0 && to.wildcards != from.wildcards {
				return fail("target %q has %d [] but source %q has %d; a copy needs none or the same number",
					to.raw, to.wildcards, from.raw, from.wildcards)
			}
			rule.from = from
			rule.needsCheck = true
			return rule, nil
		}

		rawArgs, _ := object.Get("args")
		argsArray, ok := rawArgs.(*doc.Array)
		if !ok {
			return failAt(jsonPathMember(sourcePath, "args"), "\"args\" must be an array")
		}
		if argsArray.Len() == 0 {
			return failAt(jsonPathMember(sourcePath, "args"), "\"args\" must not be empty")
		}
		rule.hasArgs = true
		alignedSource := false
		argsPath := jsonPathMember(sourcePath, "args")
		for argIndex, item := range argsArray.Items() {
			arg, err := parseFunctionArg(argIndex, jsonPathIndex(argsPath, argIndex), item, to)
			if err != nil {
				return wrap(err)
			}
			if arg.isSource {
				rule.needsCheck = true
				if arg.class == aligned && to.wildcards > 0 {
					alignedSource = true
				}
			}
			rule.args = append(rule.args, arg)
		}
		if to.wildcards > 0 && !alignedSource {
			return fail("target %q has array wildcards, so at least one argument must read a source path with the same number of wildcards", to.raw)
		}
		return rule, nil

	case hasFrom && hasTo:
		if err := checkKeysAt(object, sourcePath, "from", "to"); err != nil {
			return wrap(err)
		}
		rawFrom, _ := object.Get("from")
		from, err := parsePath(rawFrom, "from", jsonPathMember(sourcePath, "from"))
		if err != nil {
			return wrap(err)
		}
		rawTo, _ := object.Get("to")
		to, err := parsePath(rawTo, "to", jsonPathMember(sourcePath, "to"))
		if err != nil {
			return wrap(err)
		}
		if to.wildcards != 0 && to.wildcards != from.wildcards {
			return fail("target %q has %d [] but source %q has %d; a copy needs none or the same number",
				to.raw, to.wildcards, from.raw, from.wildcards)
		}
		rule.kind = ruleCopy
		rule.from = from
		rule.to = to
		return rule, nil
	}

	return fail("expected {\"from\", \"to\"}, {\"from\", \"to\", \"lookup\", ...}, {\"to\", \"fn\", ...}, {\"to\", \"default\"} or {\"from\", \"drop\": true}")
}

// parseLookupRule validates one {"from", "to", "lookup", "unknown"} rule. The
// target must have the same array wildcards as the source and end in a literal
// member, because the value is written in place by the modify step.
func parseLookupRule(index int, sourcePath string, object *doc.Object, lookups map[string]*lookupTable) (mappingRule, error) {
	rule := mappingRule{index: index, sourcePath: sourcePath}
	failAt := func(path, format string, args ...any) (mappingRule, error) {
		e := newError(CodeInvalidRule, "rule %d: %s", index, fmt.Sprintf(format, args...))
		e.atRule(index).atPath(path)
		return mappingRule{}, e
	}
	fail := func(format string, args ...any) (mappingRule, error) {
		return failAt(sourcePath, format, args...)
	}
	wrap := func(err error) (mappingRule, error) {
		return mappingRule{}, ruleFailure(CodeInvalidRule, rule, err, "rule %d: %v", index, err)
	}
	if err := checkKeysAt(object, sourcePath, "from", "to", "lookup", "unknown", "default"); err != nil {
		return wrap(err)
	}
	rawFrom, hasFrom := object.Get("from")
	rawTo, hasTo := object.Get("to")
	if !hasFrom || !hasTo {
		return fail("a lookup rule needs \"from\" and \"to\"")
	}
	from, err := parsePath(rawFrom, "from", jsonPathMember(sourcePath, "from"))
	if err != nil {
		return wrap(err)
	}
	to, err := parsePath(rawTo, "to", jsonPathMember(sourcePath, "to"))
	if err != nil {
		return wrap(err)
	}
	if to.wildcards != from.wildcards {
		return fail("target %q has %d [] but source %q has %d; a lookup needs the same number",
			to.raw, to.wildcards, from.raw, from.wildcards)
	}
	if to.segments[len(to.segments)-1].wildcard {
		return failAt(jsonPathMember(sourcePath, "to"), "a lookup target must end in a literal key: %q", to.raw)
	}
	rawLookup, _ := object.Get("lookup")
	lookupName, ok := rawLookup.(string)
	if !ok {
		return failAt(jsonPathMember(sourcePath, "lookup"), "\"lookup\" must be a string")
	}
	table, exists := lookups[lookupName]
	if !exists {
		e := newError(CodeInvalidRule, "rule %d: unknown lookup table %q", index, lookupName)
		e.atRule(index).atPath(jsonPathMember(sourcePath, "lookup")).atLookup(lookupName)
		return mappingRule{}, e
	}
	rawUnknown, hasUnknown := object.Get("unknown")
	if !hasUnknown {
		return failAt(jsonPathMember(sourcePath, "unknown"), "a lookup rule needs \"unknown\": \"keep\", \"drop\" or \"default\"")
	}
	unknown, ok := rawUnknown.(string)
	if !ok {
		return failAt(jsonPathMember(sourcePath, "unknown"), "\"unknown\" must be a string")
	}
	switch unknown {
	case "keep", "drop", "default":
	default:
		return failAt(jsonPathMember(sourcePath, "unknown"), "\"unknown\" must be \"keep\", \"drop\" or \"default\", got %q", unknown)
	}
	rawDefault, hasDefault := object.Get("default")
	if unknown == "default" {
		if !hasDefault {
			return failAt(jsonPathMember(sourcePath, "default"), "\"unknown\": \"default\" needs a \"default\" value")
		}
		if err := validateDefaultValue(rawDefault); err != nil {
			return failAt(jsonPathMember(sourcePath, "default"), "%v", err)
		}
	} else if hasDefault {
		return failAt(jsonPathMember(sourcePath, "default"), "\"default\" is only allowed when \"unknown\" is \"default\"")
	}
	return mappingRule{
		index:         index,
		sourcePath:    sourcePath,
		kind:          ruleLookup,
		from:          from,
		to:            to,
		lookupName:    lookupName,
		lookup:        table,
		unknown:       unknown,
		lookupDefault: rawDefault,
		needsCheck:    true,
	}, nil
}

// parseFunctionArg reads one {"from": path} or {"value": scalar} argument and
// classifies its wildcards against the target.
func parseFunctionArg(index int, path string, item any, to mappingPath) (functionArg, error) {
	failAt := func(at, format string, args ...any) (functionArg, error) {
		e := newError(CodeInvalidRule, "argument %d: %s", index, fmt.Sprintf(format, args...))
		e.atPath(at)
		return functionArg{}, e
	}
	fail := func(format string, args ...any) (functionArg, error) {
		return failAt(path, format, args...)
	}
	wrap := func(err error) (functionArg, error) {
		return functionArg{}, enrich(CodeInvalidRule, err, "argument %d: %v", index, err)
	}
	object, ok := item.(*doc.Object)
	if !ok {
		return fail("expected an object, got %s", describeValue(item))
	}
	if err := checkKeysAt(object, path, "from", "value"); err != nil {
		return wrap(err)
	}
	rawFrom, hasFrom := object.Get("from")
	rawValue, hasValue := object.Get("value")
	if hasFrom == hasValue {
		return fail("needs exactly one of \"from\" and \"value\"")
	}
	if hasValue {
		if err := validateArgValue(rawValue); err != nil {
			return failAt(jsonPathMember(path, "value"), "%v", err)
		}
		return functionArg{isSource: false, value: rawValue}, nil
	}
	from, err := parsePath(rawFrom, "argument "+fmt.Sprint(index)+" from", jsonPathMember(path, "from"))
	if err != nil {
		return functionArg{}, err
	}
	arg := functionArg{isSource: true, from: from}
	switch {
	case from.wildcards == to.wildcards:
		arg.class = aligned
	case from.wildcards == 0 && to.wildcards > 0:
		arg.class = broadcast
	case from.wildcards > 0 && to.wildcards == 0:
		arg.class = collect
	default:
		return fail("source %q has %d [] and target has %d; they must match, or one side must have none", from.raw, from.wildcards, to.wildcards)
	}
	return arg, nil
}

// parsePath parses one dot separated mapping path. Each literal key may end in
// one or more "[]" suffixes, and every suffix walks an array level. path is
// the JSON path of the value in the table for structured errors.
func parsePath(value any, what, path string) (mappingPath, error) {
	fail := func(format string, args ...any) (mappingPath, error) {
		return mappingPath{}, newError(CodeInvalidPath, format, args...).atPath(path)
	}
	raw, ok := value.(string)
	if !ok {
		return fail("%s must be a string path, got %s", what, describeValue(value))
	}
	if raw == "" {
		return fail("%s must not be empty", what)
	}
	parts := strings.Split(raw, ".")
	result := mappingPath{raw: raw, segments: make([]segment, 0, len(parts))}
	for _, part := range parts {
		if part == "" {
			return fail("%s %q has an empty segment", what, raw)
		}
		key := part
		wildcards := 0
		for strings.HasSuffix(key, "[]") {
			key = key[:len(key)-2]
			wildcards++
		}
		if key == "" {
			return fail("%s %q must name a key before []", what, raw)
		}
		if strings.ContainsAny(key, forbiddenPathChars) {
			return fail("%s %q segment %q contains a reserved character", what, raw, key)
		}
		if strings.IndexFunc(key, unicode.IsSpace) >= 0 {
			return fail("%s %q segment %q contains whitespace", what, raw, key)
		}
		result.segments = append(result.segments, segment{key: key})
		for count := 0; count < wildcards; count++ {
			result.wildPositions = append(result.wildPositions, len(result.segments))
			result.segments = append(result.segments, segment{wildcard: true})
			result.wildcards++
		}
	}
	return result, nil
}

// checkKeysAt rejects any member of object that is not in allowed, reporting
// the JSON path of the offending member relative to parent. The error leaves
// the code empty for the caller to fill in.
func checkKeysAt(object *doc.Object, parent string, allowed ...string) error {
	permitted := make(map[string]bool, len(allowed))
	for _, key := range allowed {
		permitted[key] = true
	}
	for _, key := range object.Keys() {
		if !permitted[key] {
			return &Error{Message: fmt.Sprintf("unexpected field %q", key), Path: jsonPathMember(parent, key)}
		}
	}
	return nil
}

// validFunctionName reports whether name can be written between "=" and "(" in
// a modifier expression.
func validFunctionName(name string) bool {
	if name == "" {
		return false
	}
	for position, r := range name {
		if r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (position > 0 && r >= '0' && r <= '9') {
			continue
		}
		return false
	}
	return true
}

func validateDefaultValue(value any) error {
	switch typed := value.(type) {
	case string, bool:
		return nil
	case json.Number:
		return validateNumber(typed)
	}
	return fmt.Errorf("\"default\" must be a string, number or boolean, got %s", describeValue(value))
}

func validateArgValue(value any) error {
	switch typed := value.(type) {
	case nil, string, bool:
		return nil
	case json.Number:
		return validateNumber(typed)
	}
	return fmt.Errorf("\"value\" must be a string, number, boolean or null, got %s", describeValue(value))
}

func validateNumber(number json.Number) error {
	text := string(number)
	if text == "" || !json.Valid([]byte(text)) {
		return fmt.Errorf("%q is not a valid number", text)
	}
	if first := text[0]; first != '-' && (first < '0' || first > '9') {
		return fmt.Errorf("%q is not a valid number", text)
	}
	return nil
}

func describeValue(value any) string {
	switch value.(type) {
	case nil:
		return "null"
	case *doc.Object:
		return "an object"
	case *doc.Array:
		return "an array"
	case string:
		return "a string"
	case bool:
		return "a boolean"
	case json.Number:
		return "a number"
	}
	return fmt.Sprintf("%T", value)
}
