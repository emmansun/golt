package optimize

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"github.com/emmansun/golt/internal/doc"
	"github.com/emmansun/golt/internal/pathelement"
)

// Staging member names used between the steps of a rewritten lookup chain.
// They mirror the names the mapping compiler uses for its gather, dictionary
// and scatter steps.
const (
	stagingInputKey  = "_golt_input"
	stagingLookupKey = "_golt_dict"
	stagingCodesKey  = "_golt_codes"
)

// lookupShapeDedupePass replaces repeated literal lookup dispatch nodes inside
// a shift step with a gather, dictionary and scatter chain.
//
// Stock lookup nodes (the shape the mapping compiler produces, with placeholder
// keys) and legacy constant dispatch nodes (the hand-written shape without
// placeholders) are recognized by the same decoder and grouped by their
// dictionary and unknown policy. Only nodes that can be rewritten in place are
// replaced; ordinary copy rules and other dispatch nodes stay where they are.
// A rewritten node keeps its own placeholder keys and writes its mapped code at
// its original position through an embedded transpose, so legacy nodes keep
// writing nothing on an unmatched or null value and output member order does
// not depend on groups being contiguous.
func lookupDedupePass() pass {
	return pass{
		name:    "lookup-shape-dedupe",
		version: 2,
		run:     runLookupDedupe,
	}
}

// lookupNode is one recognized literal lookup dispatch subtree.
type lookupNode struct {
	object       *doc.Object
	sourcePath   []string
	location     string
	entries      []lookupEntry
	placeholders []lookupPlaceholder
	fallbackKind string // "", "keep" or "default"
	fallbackVal  string
	fallbackRaw  any
	writerRaw    any // nil when entries and fallback disagree
	writerTarget []string
	groupID      int
	slotID       int
}

type lookupEntry struct {
	rawKey    string
	key       string
	rawValue  string
	value     string
	writerRaw any
}

type lookupPlaceholder struct {
	key    string
	writer string
}

type lookupGroup struct {
	id    int
	sig   string
	rep   *lookupNode
	nodes []*lookupNode
}

func isStagingKey(key string) bool {
	return key == stagingInputKey || key == stagingLookupKey || key == stagingCodesKey
}

func isPlaceholderKey(key string) bool {
	if !strings.HasPrefix(key, "#(_golt_p") || !strings.HasSuffix(key, ")") {
		return false
	}
	inner := key[2 : len(key)-1]
	rest := strings.TrimPrefix(inner, "_golt_p")
	if rest == "" || rest[0] < '0' || rest[0] > '9' {
		return false
	}
	for index := 1; index < len(rest); index++ {
		c := rest[index]
		if (c < '0' || c > '9') && c != '_' {
			return false
		}
	}
	return true
}

// escapeLookupLiteralKey escapes every ASCII character of a literal entry key,
// the same way the mapping compiler's escapeStockLiteralKey does.
func escapeLookupLiteralKey(key string) string {
	var builder strings.Builder
	for index := 0; index < len(key); index++ {
		if key[index] < 0x80 {
			builder.WriteByte('\\')
		}
		builder.WriteByte(key[index])
	}
	return builder.String()
}

// escapeLookupHashValue escapes a constant written as #(...), the same way the
// mapping compiler's escapeStockHashValue does.
func escapeLookupHashValue(value string) string {
	var builder strings.Builder
	for index := 0; index < len(value); index++ {
		switch value[index] {
		case '\\', '@', '$', '[', ']', '&', '*':
			builder.WriteByte('\\')
		}
		builder.WriteByte(value[index])
	}
	return builder.String()
}

// decodeLookupLiteralKey decodes one left hand side key of a dispatch node the
// way the shift parser and lift's decodeLegacyLiteralKey read it.
func decodeLookupLiteralKey(raw string) (string, bool) {
	if raw == "" || strings.Contains(raw, "|") {
		return "", false
	}
	element, err := pathelement.ParseMatchable(raw)
	if err != nil {
		return "", false
	}
	if _, ok := element.(pathelement.Literal); !ok {
		return "", false
	}
	decoded := element.RawKey()
	if decoded == "" {
		return "", false
	}
	return decoded, true
}

// decodeLookupHashKey decodes a "#VALUE" or "#(VALUE)" constant key the way
// lift's decodeLegacyHashKey and the shift parser read it.
func decodeLookupHashKey(raw string) (string, bool) {
	if !strings.HasPrefix(raw, "#") || isPlaceholderKey(raw) || strings.Contains(raw, "|") {
		return "", false
	}
	element, err := pathelement.ParseMatchable(raw)
	if err != nil {
		return "", false
	}
	if _, ok := element.(pathelement.KeyData); !ok {
		return "", false
	}
	canonical := element.CanonicalForm()
	if !strings.HasPrefix(canonical, "#(") || !strings.HasSuffix(canonical, ")") {
		return "", false
	}
	return canonical[2 : len(canonical)-1], true
}

// lookupWriterTargets normalizes a writer value to its list of paths.
func lookupWriterTargets(raw any) ([]string, bool) {
	switch typed := raw.(type) {
	case string:
		return []string{typed}, true
	case *doc.Array:
		if typed == nil || typed.Len() == 0 {
			return nil, false
		}
		targets := make([]string, 0, typed.Len())
		for _, item := range typed.Items() {
			text, ok := item.(string)
			if !ok {
				return nil, false
			}
			targets = append(targets, text)
		}
		return targets, true
	}
	return nil, false
}

func sameLookupWriter(left, right any) bool {
	leftBytes, leftErr := canonicalBytes(left)
	rightBytes, rightErr := canonicalBytes(right)
	if leftErr != nil || rightErr != nil {
		return false
	}
	return bytes.Equal(leftBytes, rightBytes)
}

// recognizeLookupNode reports whether object has the literal dispatch shape of
// a stock lookup expansion or a legacy constant dispatch node.
func recognizeLookupNode(object *doc.Object) (*lookupNode, bool) {
	if object == nil || object.Len() == 0 {
		return nil, false
	}
	node := &lookupNode{object: object}
	writers := make([]any, 0)
	seenKeys := make(map[string]bool)
	fallbackSeen := false
	for _, key := range object.Keys() {
		raw, _ := object.Get(key)
		if isPlaceholderKey(key) {
			writer, ok := raw.(string)
			if !ok {
				return nil, false
			}
			node.placeholders = append(node.placeholders, lookupPlaceholder{key: key, writer: writer})
			continue
		}
		if key == "*" {
			if fallbackSeen {
				return nil, false
			}
			fallbackSeen = true
			fallback, ok := raw.(*doc.Object)
			if !ok || fallback.Len() != 1 {
				return nil, false
			}
			fallbackKey := fallback.Keys()[0]
			fallbackValue, _ := fallback.Get(fallbackKey)
			if _, ok := lookupWriterTargets(fallbackValue); !ok {
				return nil, false
			}
			switch {
			case fallbackKey == "@(1)":
				node.fallbackKind = "keep"
			default:
				decoded, ok := decodeLookupHashKey(fallbackKey)
				if !ok {
					return nil, false
				}
				node.fallbackKind = "default"
				node.fallbackVal = decoded
			}
			node.fallbackRaw = fallbackValue
			writers = append(writers, fallbackValue)
			continue
		}
		decodedKey, ok := decodeLookupLiteralKey(key)
		if !ok || seenKeys[decodedKey] {
			return nil, false
		}
		entryObject, ok := raw.(*doc.Object)
		if !ok || entryObject.Len() != 1 {
			return nil, false
		}
		valueKey := entryObject.Keys()[0]
		writerValue, _ := entryObject.Get(valueKey)
		decodedValue, ok := decodeLookupHashKey(valueKey)
		if !ok {
			return nil, false
		}
		if _, ok := lookupWriterTargets(writerValue); !ok {
			return nil, false
		}
		seenKeys[decodedKey] = true
		node.entries = append(node.entries, lookupEntry{
			rawKey:    key,
			key:       decodedKey,
			rawValue:  valueKey,
			value:     decodedValue,
			writerRaw: writerValue,
		})
		writers = append(writers, writerValue)
	}
	if len(node.entries) == 0 || len(writers) == 0 {
		return nil, false
	}
	node.writerRaw = writers[0]
	for _, candidate := range writers[1:] {
		if !sameLookupWriter(node.writerRaw, candidate) {
			node.writerRaw = nil
			break
		}
	}
	return node, true
}

// collectLookupNodes walks a shift spec and records every recognized lookup
// node. Staging members are skipped so a chain that was already rewritten is
// not recognized again.
func collectLookupNodes(object *doc.Object, path []string, location string, out *[]*lookupNode) {
	if node, ok := recognizeLookupNode(object); ok {
		node.sourcePath = append([]string(nil), path...)
		node.location = location
		*out = append(*out, node)
		return
	}
	for _, key := range object.Keys() {
		if len(path) == 0 && isStagingKey(key) {
			continue
		}
		raw, _ := object.Get(key)
		child, ok := raw.(*doc.Object)
		if !ok {
			continue
		}
		childPath := append(append([]string(nil), path...), key)
		collectLookupNodes(child, childPath, childLocation(location, key), out)
	}
}

func childLocation(parent, key string) string {
	if plainSegment(key) {
		return parent + "." + key
	}
	return parent + "[" + strconv.Quote(key) + "]"
}

func pathsOverlap(left, right string) bool {
	if left == right {
		return true
	}
	if strings.HasPrefix(left, right+".") {
		return true
	}
	return strings.HasPrefix(right, left+".")
}

// validateLiteralDictionaryKey checks that decoded key can be re-escaped into
// a dictionary literal entry and parsed back to the same key.
func validateLiteralDictionaryKey(key string) string {
	if key == "" || strings.Contains(key, "|") {
		return fmt.Sprintf("lookup entry key %q cannot be encoded as a dictionary key", key)
	}
	encoded := escapeLookupLiteralKey(key)
	if strings.Contains(encoded, "|") {
		return fmt.Sprintf("lookup entry key %q cannot be encoded as a dictionary key", key)
	}
	element, err := pathelement.ParseMatchable(encoded)
	if err != nil {
		return fmt.Sprintf("lookup entry key %q cannot be encoded as a dictionary key", key)
	}
	literal, ok := element.(pathelement.Literal)
	if !ok || literal.RawKey() != key {
		return fmt.Sprintf("lookup entry key %q cannot be encoded as a dictionary key", key)
	}
	return ""
}

// validateHashDictionaryValue checks that decoded value can be re-escaped as a
// "#(...)" constant and parsed back to the same value.
func validateHashDictionaryValue(value string) string {
	if strings.Contains(value, "|") {
		return fmt.Sprintf("lookup constant %q cannot be encoded as a hash key", value)
	}
	encoded := "#(" + escapeLookupHashValue(value) + ")"
	if strings.Contains(encoded, "|") {
		return fmt.Sprintf("lookup constant %q cannot be encoded as a hash key", value)
	}
	element, err := pathelement.ParseMatchable(encoded)
	if err != nil {
		return fmt.Sprintf("lookup constant %q cannot be encoded as a hash key", value)
	}
	if _, ok := element.(pathelement.KeyData); !ok {
		return fmt.Sprintf("lookup constant %q cannot be encoded as a hash key", value)
	}
	if element.CanonicalForm() != "#("+value+")" {
		return fmt.Sprintf("lookup constant %q cannot be encoded as a hash key", value)
	}
	return ""
}

// validateLookupDictionary checks that every entry key, entry value and the
// default value of a node survive the dictionary encoding round trip.
func validateLookupDictionary(node *lookupNode) string {
	for _, entry := range node.entries {
		if reason := validateLiteralDictionaryKey(entry.key); reason != "" {
			return reason
		}
		if reason := validateHashDictionaryValue(entry.value); reason != "" {
			return reason
		}
	}
	if node.fallbackKind == "default" {
		if reason := validateHashDictionaryValue(node.fallbackVal); reason != "" {
			return reason
		}
	}
	return ""
}

// validateLookupNode checks the static conditions a lookup node must satisfy
// to be rewritten. It returns an empty string when the node is eligible.
func validateLookupNode(node *lookupNode) string {
	if len(node.sourcePath) == 0 {
		return "lookup dispatch is the root of the shift step"
	}
	for _, segment := range node.sourcePath {
		if !plainSegment(segment) {
			return "lookup source path is not a plain literal path"
		}
	}
	if isStagingKey(node.sourcePath[0]) {
		return fmt.Sprintf("lookup source path %q uses a reserved staging key", strings.Join(node.sourcePath, "."))
	}
	if node.writerRaw == nil {
		return "entries and fallback write to different targets"
	}
	targets, ok := lookupWriterTargets(node.writerRaw)
	if !ok {
		return "target writer is not a string or array of strings"
	}
	seen := make(map[string]bool, len(targets))
	for _, target := range targets {
		parts, ok := plainPath(target)
		if !ok {
			return fmt.Sprintf("target %q is not a plain literal path", target)
		}
		if isStagingKey(parts[0]) {
			return fmt.Sprintf("target %q writes to a reserved staging key", target)
		}
		if seen[target] {
			return fmt.Sprintf("target %q is repeated by one lookup node", target)
		}
		seen[target] = true
	}
	node.writerTarget = targets
	for _, placeholder := range node.placeholders {
		parts, ok := plainPath(placeholder.writer)
		if !ok {
			return fmt.Sprintf("placeholder writer %q is not a plain literal path", placeholder.writer)
		}
		if isStagingKey(parts[0]) {
			return fmt.Sprintf("placeholder writer %q uses a reserved staging key", placeholder.writer)
		}
		for _, target := range targets {
			if pathsOverlap(placeholder.writer, target) {
				return fmt.Sprintf("placeholder path %q conflicts with target %q", placeholder.writer, target)
			}
		}
	}
	if reason := validateLookupDictionary(node); reason != "" {
		return reason
	}
	return ""
}

// dictionarySignature groups nodes by their ordered entries and unknown policy.
// Entry order is part of the signature because a dispatch without a fallback
// walks the literal entries in spec order, which decides the order of values
// accumulated into one target when a container has several matching keys.
func dictionarySignature(node *lookupNode) string {
	var builder strings.Builder
	for _, entry := range node.entries {
		fmt.Fprintf(&builder, "%d:%s=%d:%s;", len(entry.key), entry.key, len(entry.value), entry.value)
	}
	builder.WriteByte('|')
	builder.WriteString(node.fallbackKind)
	builder.WriteByte(':')
	builder.WriteString(node.fallbackVal)
	return builder.String()
}

func shiftStepSpec(operation string, spec any) *doc.Object {
	step := doc.NewObject()
	step.Set("operation", operation)
	step.Set("spec", spec)
	return step
}

func lookupCandidate(location, reason string) PassResult {
	return PassResult{
		Name:     "lookup-shape-dedupe",
		Version:  2,
		Status:   PassCandidate,
		Location: location,
		Reason:   reason,
	}
}

func runLookupDedupe(spec *doc.Array) ([]PassResult, bool) {
	results := make([]PassResult, 0)
	replacements := make(map[int][]any)
	for index := 0; index < spec.Len(); index++ {
		step, ok := stepAt(spec, index)
		if !ok {
			continue
		}
		operation, ok := stepOperation(step)
		if !ok || operation != "shift" {
			continue
		}
		stepSpecValue, ok := step.Get("spec")
		if !ok {
			continue
		}
		stepSpec, ok := stepSpecValue.(*doc.Object)
		if !ok {
			continue
		}
		nodes := make([]*lookupNode, 0)
		collectLookupNodes(stepSpec, nil, fmt.Sprintf("$[%d].spec", index), &nodes)
		if len(nodes) == 0 {
			continue
		}
		found, newSteps, applied := analyzeLookupStep(index, stepSpec, nodes)
		results = append(results, found...)
		if applied {
			replacements[index] = newSteps
		}
	}
	if len(replacements) == 0 {
		return results, false
	}
	items := make([]any, 0, spec.Len()+2*len(replacements))
	for index := 0; index < spec.Len(); index++ {
		if replacement, ok := replacements[index]; ok {
			items = append(items, replacement...)
			continue
		}
		item, _ := spec.At(index)
		items = append(items, item)
	}
	replaceItems(spec, items)
	return results, true
}

func analyzeLookupStep(index int, stepSpec *doc.Object, nodes []*lookupNode) ([]PassResult, []any, bool) {
	stepLocation := fmt.Sprintf("$[%d]", index)
	results := make([]PassResult, 0)
	eligible := make([]*lookupNode, 0, len(nodes))
	for _, node := range nodes {
		if reason := validateLookupNode(node); reason != "" {
			results = append(results, lookupCandidate(node.location, reason))
			continue
		}
		eligible = append(eligible, node)
	}
	groups := make([]*lookupGroup, 0)
	bySignature := make(map[string]*lookupGroup)
	for _, node := range eligible {
		signature := dictionarySignature(node)
		group := bySignature[signature]
		if group == nil {
			group = &lookupGroup{id: len(groups), sig: signature, rep: node}
			bySignature[signature] = group
			groups = append(groups, group)
		}
		group.nodes = append(group.nodes, node)
	}
	selectedGroups := make([]*lookupGroup, 0)
	selectedNodeSet := make(map[*lookupNode]bool)
	for _, group := range groups {
		if len(group.nodes) < 2 {
			for _, node := range group.nodes {
				results = append(results, lookupCandidate(node.location, "lookup dispatch is not repeated with the same dictionary and unknown policy"))
			}
			continue
		}
		selectedGroups = append(selectedGroups, group)
		for _, node := range group.nodes {
			selectedNodeSet[node] = true
		}
	}
	if len(selectedGroups) == 0 {
		return results, nil, false
	}
	selected := make([]*lookupNode, 0, len(nodes))
	selectedSet := make(map[*doc.Object]*lookupNode)
	for id, group := range selectedGroups {
		group.id = id
		for _, node := range group.nodes {
			node.groupID = id
		}
	}
	for _, node := range nodes {
		if !selectedNodeSet[node] {
			continue
		}
		node.slotID = len(selected)
		selected = append(selected, node)
		selectedSet[node.object] = node
	}

	blockers := make([]PassResult, 0)
	reportedNodeConflict := make(map[*lookupNode]bool)
	for left := 0; left < len(selected); left++ {
		for right := left + 1; right < len(selected); right++ {
			for _, leftTarget := range selected[left].writerTarget {
				for _, rightTarget := range selected[right].writerTarget {
					if !pathsOverlap(leftTarget, rightTarget) {
						continue
					}
					if !reportedNodeConflict[selected[right]] {
						reportedNodeConflict[selected[right]] = true
						blockers = append(blockers, lookupCandidate(selected[right].location,
							fmt.Sprintf("lookup target %q conflicts with target %q", rightTarget, leftTarget)))
					}
				}
			}
		}
	}
	analysis := analyzeRemainingRules(stepSpec, selectedSet, stepLocation+".spec")
	blockers = append(blockers, analysis.results...)
	otherWriters := append([]remainingWriter(nil), analysis.writers...)
	for _, node := range selected {
		for _, placeholder := range node.placeholders {
			otherWriters = append(otherWriters, remainingWriter{
				raw:      placeholder.writer,
				location: node.location,
				label:    "placeholder writer",
			})
		}
	}
	prefixCache := make(map[string]writerPrefix)
	reportedWriterConflict := make(map[string]bool)
	for _, node := range selected {
		for _, target := range node.writerTarget {
			targetParts, ok := plainPath(target)
			if !ok {
				continue
			}
			targetFull := append([]string{shiftRootKey}, targetParts...)
			for _, writer := range otherWriters {
				relation, _ := writerRelation(writer.raw, target, targetParts, targetFull, prefixCache)
				if relation == writerDisjoint {
					continue
				}
				dedupeKey := target + "\x00" + writer.raw + "\x00" + writer.label
				if reportedWriterConflict[dedupeKey] {
					continue
				}
				reportedWriterConflict[dedupeKey] = true
				switch relation {
				case writerConflicts:
					blockers = append(blockers, lookupCandidate(node.location,
						fmt.Sprintf("lookup target %q conflicts with %s %q", target, writer.label, writer.raw)))
				default:
					blockers = append(blockers, lookupCandidate(node.location,
						fmt.Sprintf("lookup target %q cannot be proven disjoint from %s %q", target, writer.label, writer.raw)))
				}
			}
		}
	}
	if len(blockers) > 0 {
		results = append(results, blockers...)
		return results, nil, false
	}

	selectedWithPlaceholders := 0
	for _, node := range selected {
		if len(node.placeholders) > 0 {
			selectedWithPlaceholders++
		}
	}
	selectedWithoutPlaceholders := len(selected) - selectedWithPlaceholders
	gather := buildGatherDocument(selected)
	dictionary := buildDictionaryDocument(selectedGroups)
	reduced := buildReducedSpec(stepSpec, selectedSet)
	scatter := buildScatterDocument(reduced)
	results = append(results, PassResult{
		Name:     "lookup-shape-dedupe",
		Version:  2,
		Status:   PassApplied,
		Location: stepLocation,
		Conditions: []string{
			"step is a shift step",
			fmt.Sprintf("%d of %d recognized lookup dispatch nodes share %d dictionaries with matching unknown policy", len(selected), len(nodes), len(selectedGroups)),
			"source paths and targets are plain literal paths",
			"dictionary entry keys and constants round-trip through the shift parser escaping",
			"each rewritten node writes its mapped code at its original position through an embedded transpose, preserving output member order for non-contiguous groups",
			fmt.Sprintf("stock placeholder children are preserved in %d nodes and %d legacy nodes without placeholders gain none", selectedWithPlaceholders, selectedWithoutPlaceholders),
			"ordinary rules and ineligible dispatch nodes stay in place",
			"rewritten targets do not overlap each other, any placeholder or any remaining writer path, and remaining rule references resolve to the same level",
		},
		Rewrite: fmt.Sprintf("replaced %d lookup dispatch nodes (%d stock, %d legacy) in %d dictionaries with gather, dictionary and scatter shift steps; left %d recognized nodes and all other rules in place",
			len(selected), selectedWithPlaceholders, selectedWithoutPlaceholders, len(selectedGroups), len(nodes)-len(selected)),
	})
	newSteps := []any{
		shiftStepSpec("shift", gather),
		shiftStepSpec("shift", dictionary),
		shiftStepSpec("shift", scatter),
	}
	return results, newSteps, true
}
