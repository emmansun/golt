package optimize

import (
	"bytes"
	"fmt"
	"sort"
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

// lookupShapeDedupePass replaces a shift step made only of repeated literal
// lookup dispatch nodes with a gather, dictionary and scatter chain.
//
// The recognized shape is the one the mapping compiler's stockExpansion
// produces: a source node whose members are placeholder keys, literal entry
// keys mapping to one "#(value)" writer each, and an optional "*" fallback
// with "@(1)" (keep) or "#(default)" (default). Only nodes that share a
// dictionary and unknown policy, with plain literal source and target paths
// and no wildcard or target conflict, are rewritten; everything else is
// reported as a candidate with the reason it was left alone.
func lookupDedupePass() pass {
	return pass{
		name:    "lookup-shape-dedupe",
		version: 1,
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
	rawKey     string
	key        string
	rawValue   string
	value      string
	writerRaw  any
	writerText string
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

func isHashKey(key string) bool {
	return len(key) >= 3 && key[0] == '#' && key[1] == '(' && key[len(key)-1] == ')' && !isPlaceholderKey(key)
}

// unescapeLiteralKey removes one level of shift key escaping. It mirrors
// removeEscapeChars in the shift parser: a backslash drops itself and keeps
// the character it escaped.
func unescapeLiteralKey(raw string) string {
	var builder strings.Builder
	escaped := false
	for index := 0; index < len(raw); index++ {
		c := raw[index]
		if c == '\\' {
			if escaped {
				builder.WriteByte(c)
				escaped = false
			} else {
				escaped = true
			}
			continue
		}
		builder.WriteByte(c)
		escaped = false
	}
	return builder.String()
}

func hashKeyValue(key string) string {
	return unescapeLiteralKey(key[2 : len(key)-1])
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

// recognizeLookupNode reports whether object has the literal dispatch shape
// of a stock lookup expansion.
func recognizeLookupNode(object *doc.Object) (*lookupNode, bool) {
	if object == nil || object.Len() == 0 {
		return nil, false
	}
	node := &lookupNode{object: object}
	writers := make([]any, 0)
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
			case isHashKey(fallbackKey):
				node.fallbackKind = "default"
				node.fallbackVal = hashKeyValue(fallbackKey)
			default:
				return nil, false
			}
			node.fallbackRaw = fallbackValue
			writers = append(writers, fallbackValue)
			continue
		}
		element, err := pathelement.ParseMatchable(key)
		if err != nil {
			return nil, false
		}
		if _, ok := element.(pathelement.Literal); !ok {
			return nil, false
		}
		if strings.Contains(key, "|") {
			return nil, false
		}
		entryObject, ok := raw.(*doc.Object)
		if !ok || entryObject.Len() != 1 {
			return nil, false
		}
		valueKey := entryObject.Keys()[0]
		writerValue, _ := entryObject.Get(valueKey)
		if !isHashKey(valueKey) {
			return nil, false
		}
		if _, ok := lookupWriterTargets(writerValue); !ok {
			return nil, false
		}
		node.entries = append(node.entries, lookupEntry{
			rawKey:    key,
			key:       element.RawKey(),
			rawValue:  valueKey,
			value:     hashKeyValue(valueKey),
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

// validateLookupNode checks the static conditions a lookup node must satisfy
// to be rewritten. It returns an empty string when the node is eligible.
func validateLookupNode(node *lookupNode) string {
	if len(node.sourcePath) == 0 {
		return "lookup dispatch is the root of the shift step"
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
	return ""
}

func dictionarySignature(node *lookupNode) string {
	pairs := make([]string, 0, len(node.entries))
	for _, entry := range node.entries {
		pairs = append(pairs, fmt.Sprintf("%d:%s=%d:%s", len(entry.key), entry.key, len(entry.value), entry.value))
	}
	sort.Strings(pairs)
	var builder strings.Builder
	for _, pair := range pairs {
		builder.WriteString(pair)
		builder.WriteByte(';')
	}
	builder.WriteByte('|')
	builder.WriteString(node.fallbackKind)
	builder.WriteByte(':')
	builder.WriteString(node.fallbackVal)
	return builder.String()
}

// buildReducedSpec rebuilds a shift spec with every lookup node replaced by
// its placeholder children (or by a write-nothing wildcard when it has none),
// keeping every ancestor and member order intact.
func buildReducedSpec(object *doc.Object, nodeSet map[*doc.Object]*lookupNode) (*doc.Object, bool) {
	if node, ok := nodeSet[object]; ok {
		reduced := doc.NewObject()
		if len(node.placeholders) == 0 {
			reduced.Set("*", nil)
			return reduced, true
		}
		for _, placeholder := range node.placeholders {
			reduced.Set(placeholder.key, placeholder.writer)
		}
		return reduced, true
	}
	if object.Len() == 0 {
		return nil, false
	}
	reduced := doc.NewObjectSize(object.Len())
	for _, key := range object.Keys() {
		if !plainSegment(key) {
			return nil, false
		}
		raw, _ := object.Get(key)
		child, ok := raw.(*doc.Object)
		if !ok {
			return nil, false
		}
		childReduced, ok := buildReducedSpec(child, nodeSet)
		if !ok {
			return nil, false
		}
		reduced.Set(key, childReduced)
	}
	return reduced, true
}

func shiftStepSpec(operation string, spec any) *doc.Object {
	step := doc.NewObject()
	step.Set("operation", operation)
	step.Set("spec", spec)
	return step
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
		nodeSet := make(map[*doc.Object]*lookupNode, len(nodes))
		for _, node := range nodes {
			nodeSet[node.object] = node
		}
		found, newSteps, applied := analyzeLookupStep(index, stepSpec, nodes, nodeSet)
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

func analyzeLookupStep(index int, stepSpec *doc.Object, nodes []*lookupNode, nodeSet map[*doc.Object]*lookupNode) ([]PassResult, []any, bool) {
	stepLocation := fmt.Sprintf("$[%d]", index)
	candidate := func(location, reason string) PassResult {
		return PassResult{
			Name:     "lookup-shape-dedupe",
			Version:  1,
			Status:   PassCandidate,
			Location: location,
			Reason:   reason,
		}
	}
	reduced, ok := buildReducedSpec(stepSpec, nodeSet)
	if !ok {
		return []PassResult{candidate(stepLocation, "step contains rules outside lookup dispatch nodes")}, nil, false
	}
	results := make([]PassResult, 0)
	invalid := false
	for _, node := range nodes {
		if reason := validateLookupNode(node); reason != "" {
			results = append(results, candidate(node.location, reason))
			invalid = true
		}
	}
	if invalid {
		return results, nil, false
	}
	groups := make([]*lookupGroup, 0)
	bySignature := make(map[string]*lookupGroup)
	for order, node := range nodes {
		node.slotID = order
		signature := dictionarySignature(node)
		group := bySignature[signature]
		if group == nil {
			group = &lookupGroup{id: len(groups), sig: signature, rep: node}
			bySignature[signature] = group
			groups = append(groups, group)
		}
		node.groupID = group.id
		group.nodes = append(group.nodes, node)
	}
	small := false
	for _, group := range groups {
		if len(group.nodes) < 2 {
			for _, node := range group.nodes {
				results = append(results, candidate(node.location, "lookup dispatch is not repeated with the same dictionary and unknown policy"))
			}
			small = true
		}
	}
	if small {
		return results, nil, false
	}
	seenGroup := make([]bool, len(groups))
	currentGroup := -1
	interleaved := false
	for _, node := range nodes {
		if node.groupID == currentGroup {
			continue
		}
		if seenGroup[node.groupID] {
			interleaved = true
			break
		}
		seenGroup[node.groupID] = true
		currentGroup = node.groupID
	}
	if interleaved {
		return []PassResult{candidate(stepLocation, "lookup dispatch groups are interleaved so output member order could change")}, nil, false
	}
	reported := make(map[*lookupNode]bool)
	conflict := false
	for left := 0; left < len(nodes); left++ {
		for right := left + 1; right < len(nodes); right++ {
			for _, leftTarget := range nodes[left].writerTarget {
				for _, rightTarget := range nodes[right].writerTarget {
					if !pathsOverlap(leftTarget, rightTarget) {
						continue
					}
					conflict = true
					if !reported[nodes[right]] {
						reported[nodes[right]] = true
						results = append(results, candidate(nodes[right].location, fmt.Sprintf("lookup target %q conflicts with target %q", rightTarget, leftTarget)))
					}
				}
			}
		}
	}
	if conflict {
		return results, nil, false
	}
	gather := buildGatherDocument(nodes)
	dictionary := buildDictionaryDocument(groups)
	scatter := buildScatterDocument(reduced, groups)
	results = append(results, PassResult{
		Name:     "lookup-shape-dedupe",
		Version:  1,
		Status:   PassApplied,
		Location: stepLocation,
		Conditions: []string{
			"step is a shift step",
			"every rule is a literal lookup dispatch node",
			fmt.Sprintf("%d lookup nodes share %d dictionary shapes with matching unknown policy", len(nodes), len(groups)),
			"source paths and targets are plain literal paths",
			"groups are contiguous so output member order is unchanged",
		},
		Rewrite: fmt.Sprintf("replaced lookup dispatch shift with gather, dictionary and scatter shift steps (%d lookup nodes, %d dictionaries)", len(nodes), len(groups)),
	})
	newSteps := []any{
		shiftStepSpec("shift", gather),
		shiftStepSpec("shift", dictionary),
		shiftStepSpec("shift", scatter),
	}
	return results, newSteps, true
}

func gatherSlotPath(node *lookupNode) string {
	return fmt.Sprintf("%s.g%d.r%d", stagingLookupKey, node.groupID, node.slotID)
}

type gatherTree struct {
	keys     []string
	children map[string]*gatherTree
	slots    []string
}

func newGatherTree() *gatherTree {
	return &gatherTree{children: make(map[string]*gatherTree)}
}

func (t *gatherTree) add(path []string, slot string) {
	node := t
	for _, key := range path {
		child := node.children[key]
		if child == nil {
			child = newGatherTree()
			node.keys = append(node.keys, key)
			node.children[key] = child
		}
		node = child
	}
	node.slots = append(node.slots, slot)
}

func gatherTreeValue(node *gatherTree) any {
	if len(node.keys) == 0 {
		if len(node.slots) == 1 {
			return node.slots[0]
		}
		array := doc.NewArraySize(len(node.slots))
		for _, slot := range node.slots {
			array.Append(slot)
		}
		return array
	}
	object := doc.NewObjectSize(len(node.keys))
	for _, key := range node.keys {
		object.Set(key, gatherTreeValue(node.children[key]))
	}
	return object
}

// buildGatherDocument copies every top-level input member under the staging
// input member and gathers every lookup source value into its dictionary slot.
func buildGatherDocument(nodes []*lookupNode) *doc.Object {
	gather := doc.NewObject()
	gather.Set("*", stagingInputKey+".&")
	tops := make([]string, 0)
	byTop := make(map[string][]*lookupNode)
	trees := make(map[string]*gatherTree)
	for _, node := range nodes {
		top := node.sourcePath[0]
		if _, exists := byTop[top]; !exists {
			tops = append(tops, top)
			trees[top] = newGatherTree()
		}
		byTop[top] = append(byTop[top], node)
		if len(node.sourcePath) > 1 {
			trees[top].add(node.sourcePath[1:], gatherSlotPath(node))
		}
	}
	for _, top := range tops {
		branch := doc.NewObject()
		copyPath := stagingInputKey + "." + top
		directSlots := make([]string, 0)
		for _, node := range byTop[top] {
			if len(node.sourcePath) == 1 {
				directSlots = append(directSlots, gatherSlotPath(node))
			}
		}
		if len(directSlots) > 0 {
			rhs := doc.NewArraySize(1 + len(directSlots))
			rhs.Append(copyPath)
			for _, slot := range directSlots {
				rhs.Append(slot)
			}
			branch.Set("@", rhs)
		} else {
			branch.Set("@", copyPath)
		}
		for _, key := range trees[top].keys {
			branch.Set(key, gatherTreeValue(trees[top].children[key]))
		}
		gather.Set(top, branch)
	}
	return gather
}

// buildDictionaryDocument duplicates each shared dictionary once and maps
// every gathered slot through the dictionary of its group into the codes
// staging member, using the slot member name as the write key.
func buildDictionaryDocument(groups []*lookupGroup) *doc.Object {
	dictionary := doc.NewObject()
	dictionary.Set("*", "&")
	dictRoot := doc.NewObjectSize(len(groups))
	for _, group := range groups {
		writer := fmt.Sprintf("%s.g%d.&2", stagingCodesKey, group.id)
		matches := doc.NewObject()
		rep := group.rep
		for _, entry := range rep.entries {
			entryObject := doc.NewObject()
			entryObject.Set("#("+escapeLookupHashValue(entry.value)+")", writer)
			matches.Set(escapeLookupLiteralKey(entry.key), entryObject)
		}
		switch rep.fallbackKind {
		case "keep":
			fallback := doc.NewObject()
			fallback.Set("@(1)", writer)
			matches.Set("*", fallback)
		case "default":
			fallback := doc.NewObject()
			fallback.Set("#("+escapeLookupHashValue(rep.fallbackVal)+")", writer)
			matches.Set("*", fallback)
		}
		slots := doc.NewObject()
		slots.Set("*", matches)
		dictRoot.Set(fmt.Sprintf("g%d", group.id), slots)
	}
	dictionary.Set(stagingLookupKey, dictRoot)
	return dictionary
}

// buildScatterDocument copies the reduced original spec over the staged input
// and writes every mapped code to the target of the lookup node that read it.
func buildScatterDocument(reduced *doc.Object, groups []*lookupGroup) *doc.Object {
	scatter := doc.NewObject()
	scatter.Set(stagingInputKey, reduced)
	codes := doc.NewObjectSize(len(groups))
	for _, group := range groups {
		groupCodes := doc.NewObjectSize(len(group.nodes))
		for _, node := range group.nodes {
			groupCodes.Set(fmt.Sprintf("r%d", node.slotID), doc.Clone(node.writerRaw))
		}
		codes.Set(fmt.Sprintf("g%d", group.id), groupCodes)
	}
	scatter.Set(stagingCodesKey, codes)
	return scatter
}
