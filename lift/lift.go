package lift

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/doc"
	"github.com/emmansun/golt/internal/modifier"
	"github.com/emmansun/golt/mapping"
)

// Staging member names used between the steps of a deduped stock chain. They
// mirror the unexported constants of the mapping package.
const (
	dedupeInputKey  = "_golt_input"
	dedupeLookupKey = "_golt_dict"
	dedupeCodesKey  = "_golt_codes"
)

// ProposeJSON decodes a chainr spec from JSON text and proposes a mapping table
// for it. The original text is never modified.
func ProposeJSON(data []byte, opts Options) (*Proposal, error) {
	decoded, err := golt.Decode(data)
	if err != nil {
		return nil, &mapping.Error{Code: mapping.CodeDecode, Message: fmt.Sprintf("lift: decoding spec: %v", err)}
	}
	return Propose(decoded, opts)
}

// Propose proposes a mapping table for an existing chainr spec value, aimed at
// legacy specs and covering every spec mapping.Compile generated.
//
// The spec is compiled first so an invalid program is reported as an error
// rather than lifted. The recognizer accepts the exact step shapes the mapping
// compiler emits and rejects every other construct with a reason code; a
// single rejection makes the proposal non-liftable and Candidate stays nil.
func Propose(spec any, opts Options) (*Proposal, error) {
	entries, ok := spec.(*doc.Array)
	if !ok {
		return nil, &golt.SpecError{Reason: "lift expects a JSON array of chainr steps - Malformed spec."}
	}
	if _, err := golt.Chain(entries); err != nil {
		return nil, fmt.Errorf("lift: compiling spec: %w", err)
	}
	rec := newRecognizer(entries)
	rec.recognize()
	return rec.proposal(), nil
}

// stepInfo is one chainr step of the spec under analysis.
type stepInfo struct {
	index     int
	operation string
	spec      any
	path      string
}

// layout is the step layout the recognizer matched.
type layout struct {
	dedupe          bool
	gatherStep      int
	dictionaryStep  int
	mainShiftStep   int
	needsObjectStep int
	modifyStep      int
	defaultStep     int
	removeStep      int
}

// ruleCandidate is one rule of the table being reconstructed. During the shift
// pass a producer writer creates a candidate of kind "producer" that is turned
// into a copy rule or into the seed writer of a function rule once the modify
// step is read.
type ruleCandidate struct {
	id           int
	kind         string
	from         string
	to           string
	fn           string
	hasArgs      bool
	args         []candidateArg
	entries      []entryPair
	unknown      string
	defaultValue any
	lookupName   string
	writer       string
	dedupeGroup  int
	step         int
	seq          int
	path         string
	matched      bool
}

// candidateArg is one argument of a reconstructed function rule.
type candidateArg struct {
	isSource bool
	from     string
	value    any
}

// entryPair is one ordered entry of a lookup table.
type entryPair struct {
	key   string
	value string
}

// artifact is one writer or expression occurrence in the spec documents. It
// records the rule that owns it and its document order so candidate rule order
// can reproduce the key and writer order of the compiled spec.
type artifact struct {
	seq        int
	owner      *ruleCandidate
	hasRuleRef bool
	ruleRef    int
	step       int
	path       string
}

// orderEdge says the artifact on the left must belong to a rule that comes
// before the artifact on the right in the candidate table order.
type orderEdge struct {
	before *artifact
	after  *artifact
}

// stashKey identifies one function argument shift writer.
type stashKey struct {
	rule int
	arg  int
}

// stashRecord is one temporary shift writer that stashes a function source
// argument.
type stashRecord struct {
	key      stashKey
	writer   string
	from     tablePath
	suffix   []bracketToken
	seq      int
	step     int
	path     string
	consumed bool
}

// placeholderRecord is one temporary placeholder writer.
type placeholderRecord struct {
	rule     int
	writer   string
	from     tablePath
	match    tempWriterMatch
	seq      int
	step     int
	path     string
	resolved bool
}

// gatherSlot is one dedupe gather leaf slot, naming the lookup rule and its
// source path.
type gatherSlot struct {
	rule  int
	group int
	from  tablePath
	seq   int
	path  string
}

// dictGroup is one group of the dedupe dictionary shift.
type dictGroup struct {
	id           int
	entries      []entryPair
	unknown      string
	defaultValue string
	step         int
	path         string
}

// scatterSlot is one target of the dedupe scatter shift.
type scatterSlot struct {
	rule  int
	group int
	to    tablePath
	path  string
}

// removalPath is one path the remove step deletes.
type removalPath struct {
	tokens []string
	path   string
	seq    int
	step   int
}

// recognizer holds the state of one lift proposal.
type recognizer struct {
	steps          []stepInfo
	stepRejections [][]Rejection
	rejections     []Rejection
	layout         layout

	tempKey    string
	tempKeySet bool
	usedTemp   bool

	stepConstructs []int
	stepMapped     []int

	seq        int
	nextID     int
	candidates []*ruleCandidate
	producers  []*ruleCandidate
	byTarget   map[string][]*ruleCandidate

	artifacts  []*artifact
	orderEdges []orderEdge
	ruleEdges  [][2]int

	stashes      map[stashKey]*stashRecord
	placeholders map[int]*placeholderRecord
	ruleRefs     map[int]*ruleCandidate
	stockSources map[string]bool

	expectedRemovals [][]string
	removals         []removalPath

	gatherSlots   map[int]*gatherSlot
	gatherOrder   []int
	dictGroups    []*dictGroup
	scatterSlots  map[int]*scatterSlot
	scatterOrder  map[int][]*scatterSlot
	scatterGroups []int

	pendingRuleEdges [][2]int
	expectedChecks   map[string]bool

	hasCopy           bool
	hasDrop           bool
	hasDefault        bool
	hasFunction       bool
	hasLookup         bool
	hasDedupe         bool
	hasLegacyDispatch bool

	modifyCheckable    bool
	observedChecks     map[string]bool
	constOnlyFunctions int
}

func newRecognizer(entries *doc.Array) *recognizer {
	n := entries.Len()
	rec := &recognizer{
		steps:           make([]stepInfo, n),
		stepRejections:  make([][]Rejection, n),
		stepConstructs:  make([]int, n),
		stepMapped:      make([]int, n),
		byTarget:        make(map[string][]*ruleCandidate),
		stashes:         make(map[stashKey]*stashRecord),
		placeholders:    make(map[int]*placeholderRecord),
		ruleRefs:        make(map[int]*ruleCandidate),
		stockSources:    make(map[string]bool),
		gatherSlots:     make(map[int]*gatherSlot),
		scatterSlots:    make(map[int]*scatterSlot),
		scatterOrder:    make(map[int][]*scatterSlot),
		modifyCheckable: true,
		observedChecks:  make(map[string]bool),
		layout: layout{
			gatherStep:      -1,
			dictionaryStep:  -1,
			mainShiftStep:   -1,
			needsObjectStep: -1,
			modifyStep:      -1,
			defaultStep:     -1,
			removeStep:      -1,
		},
	}
	for index, item := range entries.Items() {
		path := fmt.Sprintf("$[%d]", index)
		rec.steps[index] = stepInfo{index: index, path: path}
		object, ok := item.(*doc.Object)
		if !ok {
			rec.reject(index, path, CodeUnsupportedOperation, "a chainr step must be an object with operation and spec")
			continue
		}
		if raw, present := object.Get("operation"); present {
			if operation, ok := raw.(string); ok {
				rec.steps[index].operation = operation
			}
		}
		if raw, present := object.Get("spec"); present {
			rec.steps[index].spec = raw
		} else {
			rec.reject(index, path, CodeUnsupportedOperation, "the step has no spec member")
		}
		for _, key := range object.Keys() {
			if key != "operation" && key != "spec" {
				rec.reject(index, jsonPathMember(path, key), CodeUnsupportedOperation,
					fmt.Sprintf("step member %q is not produced by mapping table compilation", key))
			}
		}
	}
	return rec
}

func (r *recognizer) recognize() {
	r.chooseLayout()
	if r.layout.removeStep >= 0 {
		r.parseRemove()
	}
	if r.layout.dedupe {
		r.parseDedupe()
	} else if r.layout.mainShiftStep >= 0 {
		r.parseSimpleMainShift()
	}
	r.parseModifyStep()
	r.parseDefaultStep()
	r.checkNeedsObject()
	r.checkLeftovers()
	r.validateRemove()
	r.checkModifyChecks()
}

// nextSeq returns the next global document order number.
func (r *recognizer) nextSeq() int {
	r.seq++
	return r.seq
}

// nextRuleID returns the next candidate identifier.
func (r *recognizer) nextRuleID() int {
	r.nextID++
	return r.nextID
}

// reject records one rejection on its step and in the aggregate list.
func (r *recognizer) reject(step int, path, code, reason string) {
	operation := ""
	if step >= 0 && step < len(r.steps) {
		operation = r.steps[step].operation
	}
	rejection := Rejection{
		Step:      step,
		Operation: operation,
		Path:      path,
		Code:      code,
		Reason:    reason,
	}
	if step >= 0 && step < len(r.stepRejections) {
		r.stepRejections[step] = append(r.stepRejections[step], rejection)
	}
	r.rejections = append(r.rejections, rejection)
}

// rejectErr records a rejection derived from a liftError.
func (r *recognizer) rejectErr(step int, path string, err error) {
	if structured, ok := err.(*liftError); ok {
		r.reject(step, path, structured.code, structured.reason)
		return
	}
	r.reject(step, path, CodeAmbiguousShape, err.Error())
}

// addConstruct counts one rule-bearing construct of a step.
func (r *recognizer) addConstruct(step int, mapped bool) {
	if step < 0 || step >= len(r.steps) {
		return
	}
	r.stepConstructs[step]++
	if mapped {
		r.stepMapped[step]++
	}
}

// noteTempKey records a temporary root prefix and rejects a spec that mixes
// more than one.
func (r *recognizer) noteTempKey(key string, step int, path string) {
	if key == "" {
		return
	}
	r.usedTemp = true
	if !r.tempKeySet {
		r.tempKey = key
		r.tempKeySet = true
		return
	}
	if r.tempKey != key {
		r.reject(step, path, CodeAmbiguousShape, fmt.Sprintf("temporary paths use both %q and %q as their root member", r.tempKey, key))
	}
}

// newArtifact creates an artifact in traversal order.
func (r *recognizer) newArtifact(step int, path string) *artifact {
	artifact := &artifact{seq: r.nextSeq(), step: step, path: path}
	r.artifacts = append(r.artifacts, artifact)
	return artifact
}

// bind attaches an artifact to its owning rule candidate.
func (r *recognizer) bind(artifact *artifact, candidate *ruleCandidate) {
	artifact.owner = candidate
	if candidate.seq < 0 || artifact.seq < candidate.seq {
		candidate.seq = artifact.seq
	}
}

// newCandidate registers a rule candidate.
func (r *recognizer) newCandidate(kind string, step int, path string) *ruleCandidate {
	candidate := &ruleCandidate{id: r.nextRuleID(), kind: kind, dedupeGroup: -1, step: step, seq: -1, path: path}
	r.candidates = append(r.candidates, candidate)
	return candidate
}

// registerRuleRef associates an original table rule number with its candidate.
func (r *recognizer) registerRuleRef(rule int, candidate *ruleCandidate, step int, path string) {
	if existing, exists := r.ruleRefs[rule]; exists && existing != candidate {
		r.reject(step, path, CodeAmbiguousShape, fmt.Sprintf("rule number %d appears in two different constructs", rule))
		return
	}
	r.ruleRefs[rule] = candidate
}

// addEdge records that the rule owning before must precede the one owning
// after.
func (r *recognizer) addEdge(before, after *artifact) {
	if before == nil || after == nil {
		return
	}
	r.orderEdges = append(r.orderEdges, orderEdge{before: before, after: after})
}

func (r *recognizer) addRuleEdge(before, after *ruleCandidate) {
	if before == nil || after == nil || before == after {
		return
	}
	r.ruleEdges = append(r.ruleEdges, [2]int{before.id, after.id})
}

// chooseLayout matches the sequence of step operations against the shapes the
// mapping compiler emits.
func (r *recognizer) chooseLayout() {
	n := len(r.steps)
	if n == 0 {
		r.reject(0, "$", CodeUnsupportedOperation, "the spec has no steps")
		return
	}
	pos := 0
	switch {
	case r.steps[0].operation == "shift" && hasDedupeGatherSignature(r.steps[0].spec) &&
		n >= 3 && r.steps[1].operation == "shift" && r.steps[2].operation == "shift":
		r.layout.dedupe = true
		r.layout.gatherStep = 0
		r.layout.dictionaryStep = 1
		r.layout.mainShiftStep = 2
		pos = 3
	case r.steps[0].operation == "shift":
		r.layout.mainShiftStep = 0
		pos = 1
	default:
		for index := range r.steps {
			r.reject(index, r.steps[index].path, CodeUnsupportedOperation,
				fmt.Sprintf("step %d (%s) cannot appear here: a mapping table compiles to a spec that starts with a shift step", index, r.steps[index].operation))
		}
		return
	}
	index := pos
	if index < n && r.steps[index].operation == "default" && isEmptyObject(r.steps[index].spec) &&
		index+1 < n && r.steps[index+1].operation == "modify-overwrite-beta" {
		r.layout.needsObjectStep = index
		index++
	}
	if index < n && r.steps[index].operation == "modify-overwrite-beta" {
		r.layout.modifyStep = index
		index++
	}
	if index < n && r.steps[index].operation == "default" {
		r.layout.defaultStep = index
		index++
	}
	if index < n && r.steps[index].operation == "remove" {
		r.layout.removeStep = index
		index++
	}
	for ; index < n; index++ {
		r.reject(index, r.steps[index].path, CodeUnsupportedOperation,
			fmt.Sprintf("step %d (%s) cannot be produced by mapping table compilation at this position", index, r.steps[index].operation))
	}
}

func hasDedupeGatherSignature(spec any) bool {
	object, ok := spec.(*doc.Object)
	if !ok {
		return false
	}
	raw, present := object.Get("*")
	if !present {
		return false
	}
	writer, ok := raw.(string)
	return ok && writer == dedupeInputKey+".&"
}

func isEmptyObject(value any) bool {
	object, ok := value.(*doc.Object)
	return ok && object.Len() == 0
}

// parseRemove reads the remove step tree into removal paths and notes the root
// temporary member it deletes.
func (r *recognizer) parseRemove() {
	step := r.layout.removeStep
	spec := r.steps[step].spec
	object, ok := spec.(*doc.Object)
	if !ok {
		r.reject(step, stepPath(step, "spec"), CodeRemoveStep, "the remove step spec must be an object of paths")
		return
	}
	r.parseRemoveNode(object, nil, step, stepPath(step, "spec"))
	for _, removal := range r.removals {
		if len(removal.tokens) == 1 && isTempBase(removal.tokens[0]) {
			r.noteTempKey(removal.tokens[0], step, removal.path)
		}
	}
}

func (r *recognizer) parseRemoveNode(object *doc.Object, tokens []string, step int, path string) {
	if object.Len() == 0 {
		r.reject(step, path, CodeRemoveStep, "a remove step node has no members")
		return
	}
	for _, key := range object.Keys() {
		value, _ := object.Get(key)
		childPath := jsonPathMember(path, key)
		if key != "*" && !validPathKey(key) {
			r.reject(step, childPath, CodeRemoveStep, fmt.Sprintf("remove step member %q is not a table path segment", key))
			continue
		}
		next := make([]string, len(tokens)+1)
		copy(next, tokens)
		next[len(tokens)] = key
		switch typed := value.(type) {
		case *doc.Object:
			r.parseRemoveNode(typed, next, step, childPath)
		case string:
			if typed != "" {
				r.reject(step, childPath, CodeRemoveStep, fmt.Sprintf("remove step leaf value must be an empty string, got %q", typed))
				continue
			}
			r.removals = append(r.removals, removalPath{tokens: next, path: childPath, seq: r.nextSeq(), step: step})
		default:
			r.reject(step, childPath, CodeRemoveStep, "remove step leaf value must be an empty string")
		}
	}
}

func stepPath(step int, suffix string, rest ...string) string {
	path := fmt.Sprintf("$[%d]", step)
	if suffix != "" {
		path += "." + suffix
	}
	for _, part := range rest {
		path = appendPathPart(path, part)
	}
	return path
}

func appendPathPart(path, part string) string {
	if strings.HasPrefix(part, "[") {
		return path + part
	}
	if part == "" {
		return path
	}
	return path + "." + part
}

func jsonPathMember(path, key string) string {
	return path + "." + key
}

// parseSimpleMainShift reads the single shift step of a plain spec.
func (r *recognizer) parseSimpleMainShift() {
	step := r.layout.mainShiftStep
	spec := r.steps[step].spec
	if _, ok := spec.(*doc.Object); !ok {
		r.reject(step, stepPath(step, "spec"), CodeAmbiguousShape, "the shift step spec must be an object of source paths")
		return
	}
	r.parseShiftTree(spec, nil, step, stepPath(step, "spec"), nil)
}

// parseShiftTree parses one shift spec tree rooted at tokens.
func (r *recognizer) parseShiftTree(value any, tokens []string, step int, path string, dedupeRules map[int]bool) *artifact {
	switch typed := value.(type) {
	case nil:
		from, err := shiftTokensPath(tokens)
		if err != nil {
			r.rejectErr(step, path, err)
			return nil
		}
		artifact := r.newArtifact(step, path)
		candidate := r.newCandidate("drop", step, path)
		candidate.from = from.raw
		r.bind(artifact, candidate)
		r.hasDrop = true
		r.addConstruct(step, true)
		return artifact
	case string:
		return r.parseLeafWriters([]string{typed}, []string{path}, tokens, step, path)
	case *doc.Array:
		if typed.Len() == 0 {
			r.reject(step, path, CodeAmbiguousShape, "a shift leaf writer array is empty")
			return nil
		}
		writers := make([]string, 0, typed.Len())
		writerPaths := make([]string, 0, typed.Len())
		for index, item := range typed.Items() {
			writer, ok := item.(string)
			if !ok {
				r.reject(step, fmt.Sprintf("%s[%d]", path, index), CodeAmbiguousShape, "a shift writer must be a string")
				continue
			}
			writers = append(writers, writer)
			writerPaths = append(writerPaths, fmt.Sprintf("%s[%d]", path, index))
		}
		if len(writers) == 0 {
			return nil
		}
		return r.parseLeafWriters(writers, writerPaths, tokens, step, path)
	case *doc.Object:
		if typed.Len() == 0 {
			r.reject(step, path, CodeAmbiguousShape, "a shift node has no writers")
			return nil
		}
		if isExpansionObject(typed) {
			return r.parseExpansion(typed, tokens, step, path, dedupeRules)
		}
		if len(tokens) > 0 && dedupeRules == nil && isLegacyDispatchObject(typed) {
			return r.parseLegacyDispatch(typed, tokens, step, path)
		}
		var first, previous *artifact
		for _, key := range typed.Keys() {
			child, _ := typed.Get(key)
			childPath := jsonPathMember(path, key)
			if key != "*" && !validPathKey(key) {
				r.reject(step, childPath, CodeUnsupportedPath, fmt.Sprintf("shift key %q is not a table path segment", key))
				continue
			}
			next := appendToken(tokens, key)
			childArtifact := r.parseShiftTree(child, next, step, childPath, dedupeRules)
			if childArtifact == nil {
				continue
			}
			if previous != nil {
				r.addEdge(previous, childArtifact)
			}
			if first == nil {
				first = childArtifact
			}
			previous = childArtifact
		}
		if first == nil {
			r.reject(step, path, CodeAmbiguousShape, "a shift node has no rule writers")
		}
		return first
	default:
		r.reject(step, path, CodeAmbiguousShape, "a shift node must be an object, a writer string, a writer array or null")
		return nil
	}
}

func appendToken(tokens []string, token string) []string {
	next := make([]string, len(tokens)+1)
	copy(next, tokens)
	next[len(tokens)] = token
	return next
}

// parseLeafWriters classifies every writer of one shift leaf. Writers share one
// source path and are written to the same leaf in array order.
func (r *recognizer) parseLeafWriters(writers []string, writerPaths []string, tokens []string, step int, path string) *artifact {
	from, err := shiftTokensPath(tokens)
	if err != nil {
		r.rejectErr(step, path, err)
		return nil
	}
	var first, previous *artifact
	for index, writer := range writers {
		writerPath := writerPaths[index]
		artifact := r.classifyWriter(writer, from, 0, true, step, writerPath)
		if artifact == nil {
			continue
		}
		if previous != nil {
			r.addEdge(previous, artifact)
		}
		if first == nil {
			first = artifact
		}
		previous = artifact
	}
	return first
}

// classifyWriter classifies one shift writer string against the compiler
// shapes: a temporary stash, a temporary placeholder or a target writer.
func (r *recognizer) classifyWriter(writer string, from tablePath, offset int, allowAggregation bool, step int, path string) *artifact {
	match := matchTempWriter(writer)
	switch match.kind {
	case tempStash:
		r.noteTempKey(match.tempKey, step, path)
		key := stashKey{rule: match.rule, arg: match.arg}
		if existing := r.stashes[key]; existing != nil {
			r.reject(step, path, CodeAmbiguousShape, fmt.Sprintf("temporary stash %q is written more than once", writer))
			return nil
		}
		artifact := r.newArtifact(step, path)
		r.stashes[key] = &stashRecord{key: key, writer: writer, from: from, suffix: match.suffix, seq: artifact.seq, step: step, path: path}
		r.usedTemp = true
		artifact.hasRuleRef = true
		artifact.ruleRef = match.rule
		return artifact
	case tempPlaceholderTop, tempPlaceholderHolder:
		r.noteTempKey(match.tempKey, step, path)
		if existing := r.placeholders[match.rule]; existing != nil {
			r.reject(step, path, CodeAmbiguousShape, fmt.Sprintf("rule %d has more than one placeholder writer", match.rule))
			return nil
		}
		artifact := r.newArtifact(step, path)
		r.placeholders[match.rule] = &placeholderRecord{rule: match.rule, writer: writer, from: from, match: match, seq: artifact.seq, step: step, path: path}
		r.usedTemp = true
		artifact.hasRuleRef = true
		artifact.ruleRef = match.rule
		return artifact
	default:
		target, err := decodeWriter(writer, from, offset, allowAggregation)
		if err != nil {
			r.rejectErr(step, path, err)
			return nil
		}
		artifact := r.newArtifact(step, path)
		candidate := r.newCandidate("producer", step, path)
		candidate.from = from.raw
		candidate.to = target.raw
		candidate.writer = writer
		r.bind(artifact, candidate)
		r.producers = append(r.producers, candidate)
		r.byTarget[target.raw] = append(r.byTarget[target.raw], candidate)
		r.addConstruct(step, true)
		return artifact
	}
}

// isExpansionObject reports whether a shift node is a stock lookup dispatch.
// Every generated stock expansion carries at least one rule placeholder key.
func isExpansionObject(object *doc.Object) bool {
	for _, key := range object.Keys() {
		if _, ok := parsePlaceholderKey(key); ok {
			return true
		}
	}
	return false
}

// isLegacyDispatchObject reports whether a shift node is a legacy literal to
// constant dispatch: at least one member maps a literal key to an object whose
// only key is a "#" constant. The generated stock expansion has a placeholder
// member and is recognized before this check.
func isLegacyDispatchObject(object *doc.Object) bool {
	for _, key := range object.Keys() {
		if key == "*" {
			continue
		}
		value, _ := object.Get(key)
		entry, ok := value.(*doc.Object)
		if !ok || entry.Len() != 1 {
			continue
		}
		if _, ok := decodeLegacyLiteralKey(key); !ok {
			continue
		}
		for _, valueKey := range entry.Keys() {
			if _, ok := decodeLegacyHashKey(valueKey); ok {
				return true
			}
		}
	}
	return false
}

// parsePlaceholderKey parses a "#(_golt_pN)" placeholder key.
func parsePlaceholderKey(raw string) (int, bool) {
	if !strings.HasPrefix(raw, "#(") || !strings.HasSuffix(raw, ")") {
		return 0, false
	}
	inner := raw[2 : len(raw)-1]
	if !strings.HasPrefix(inner, "_golt_p") {
		return 0, false
	}
	rest := inner[len("_golt_p"):]
	trimmed := strings.TrimRight(rest, "_")
	if trimmed == "" || !digitsOnly(trimmed) {
		return 0, false
	}
	rule, err := strconv.Atoi(trimmed)
	if err != nil {
		return 0, false
	}
	return rule, true
}

// escapeStockLiteralKey escapes every ASCII byte of a lookup entry key the way
// the mapping compiler does.
func escapeStockLiteralKey(key string) string {
	var builder strings.Builder
	for index := 0; index < len(key); index++ {
		if key[index] < 0x80 {
			builder.WriteByte('\\')
		}
		builder.WriteByte(key[index])
	}
	return builder.String()
}

// escapeStockHashValue escapes a value written inside a "#(...)" key.
func escapeStockHashValue(value string) string {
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

// decodeEscapedLiteralKey inverts escapeStockLiteralKey and verifies the shape.
func decodeEscapedLiteralKey(raw string) (string, bool) {
	decoded := unescapeKey(raw)
	if decoded == "" || escapeStockLiteralKey(decoded) != raw {
		return "", false
	}
	return decoded, true
}

// decodeHashKey parses a "#(...)" constant key and returns the unescaped value.
func decodeHashKey(raw string) (string, bool) {
	if !strings.HasPrefix(raw, "#(") || !strings.HasSuffix(raw, ")") {
		return "", false
	}
	inner := raw[2 : len(raw)-1]
	var builder strings.Builder
	for index := 0; index < len(inner); index++ {
		if inner[index] == '\\' {
			if index+1 >= len(inner) {
				return "", false
			}
			index++
			builder.WriteByte(inner[index])
			continue
		}
		builder.WriteByte(inner[index])
	}
	decoded := builder.String()
	if escapeStockHashValue(decoded) != inner {
		return "", false
	}
	return decoded, true
}

// writersOf reads a writer string or an array of writer strings.
func writersOf(value any) ([]string, bool) {
	switch typed := value.(type) {
	case string:
		return []string{typed}, true
	case *doc.Array:
		writers := make([]string, 0, typed.Len())
		for _, item := range typed.Items() {
			text, ok := item.(string)
			if !ok {
				return nil, false
			}
			writers = append(writers, text)
		}
		return writers, len(writers) > 0
	}
	return nil, false
}

// parseExpansion reads one stock lookup dispatch node.
func (r *recognizer) parseExpansion(object *doc.Object, tokens []string, step int, path string, dedupeRules map[int]bool) *artifact {
	from, err := shiftTokensPath(tokens)
	if err != nil {
		r.rejectErr(step, path, err)
		return nil
	}
	r.stockSources[from.raw] = true
	r.usedTemp = true
	nodeOK := true
	var firstArtifact *artifact
	var previousOrdinary *artifact
	var placeholderArtifacts []*artifact
	var placeholderRules []int
	phase := 0
	var entries []entryPair
	sawEntry := make(map[string]bool)
	var toPath tablePath
	haveTarget := false
	fallbackPresent := false
	keepPresent := false
	defaultPresent := false
	defaultValue := ""

	setTarget := func(target tablePath, at string) bool {
		if !haveTarget {
			toPath = target
			haveTarget = true
			return true
		}
		if target.raw != toPath.raw {
			r.reject(step, at, CodeAmbiguousShape, fmt.Sprintf("stock lookup dispatch writes both %q and %q", toPath.raw, target.raw))
			nodeOK = false
			return false
		}
		return true
	}
	decodeDispatchWriter := func(writer string, at string) {
		if match := matchTempWriter(writer); match.kind != tempNone {
			r.reject(step, at, CodeAmbiguousShape, fmt.Sprintf("stock lookup entry writer %q is a temporary path", writer))
			nodeOK = false
			return
		}
		target, err := decodeWriter(writer, from, 2, false)
		if err != nil {
			r.rejectErr(step, at, err)
			nodeOK = false
			return
		}
		setTarget(target, at)
	}

	for _, key := range object.Keys() {
		value, _ := object.Get(key)
		childPath := jsonPathMember(path, key)
		switch {
		case key == "@" || key == "@(0)":
			if phase > 0 {
				r.reject(step, childPath, CodeAmbiguousShape, "the ordinary stock writer member must be the first key of a lookup dispatch")
				nodeOK = false
			}
			phase = 1
			writers, ok := writersOf(value)
			if !ok {
				r.reject(step, childPath, CodeAmbiguousShape, "the ordinary stock writer must be a string or an array of strings")
				nodeOK = false
				continue
			}
			for index, writer := range writers {
				writerPath := childPath
				if len(writers) > 1 {
					writerPath = fmt.Sprintf("%s[%d]", childPath, index)
				}
				artifact := r.classifyWriter(writer, from, 1, true, step, writerPath)
				if artifact == nil {
					continue
				}
				if previousOrdinary != nil {
					r.addEdge(previousOrdinary, artifact)
				}
				if firstArtifact == nil {
					firstArtifact = artifact
				}
				previousOrdinary = artifact
			}
		case func() bool { _, ok := parsePlaceholderKey(key); return ok }():
			if phase > 2 {
				r.reject(step, childPath, CodeAmbiguousShape, "a placeholder key must appear before the lookup entries")
				nodeOK = false
			}
			phase = 2
			rule, _ := parsePlaceholderKey(key)
			writer, ok := value.(string)
			if !ok {
				r.reject(step, childPath, CodeAmbiguousShape, "a placeholder writer must be a string")
				nodeOK = false
				continue
			}
			if existing := r.placeholders[rule]; existing != nil {
				r.reject(step, childPath, CodeAmbiguousShape, fmt.Sprintf("rule %d has more than one placeholder writer", rule))
				nodeOK = false
				continue
			}
			match := matchTempWriter(writer)
			if match.kind != tempPlaceholderTop && match.kind != tempPlaceholderHolder {
				r.reject(step, childPath, CodeAmbiguousShape, fmt.Sprintf("placeholder writer %q is not a compiler temporary placeholder path", writer))
				nodeOK = false
				continue
			}
			if match.rule != rule {
				r.reject(step, childPath, CodeAmbiguousShape, fmt.Sprintf("placeholder key names rule %d but writer %q names rule %d", rule, writer, match.rule))
				nodeOK = false
				continue
			}
			r.noteTempKey(match.tempKey, step, childPath)
			artifact := r.newArtifact(step, childPath)
			r.placeholders[rule] = &placeholderRecord{rule: rule, writer: writer, from: from, match: match, seq: artifact.seq, step: step, path: childPath}
			artifact.hasRuleRef = true
			artifact.ruleRef = rule
			if len(placeholderArtifacts) > 0 {
				r.addEdge(placeholderArtifacts[len(placeholderArtifacts)-1], artifact)
			}
			placeholderArtifacts = append(placeholderArtifacts, artifact)
			placeholderRules = append(placeholderRules, rule)
			if firstArtifact == nil {
				firstArtifact = artifact
			}
		case key == "*":
			if phase >= 4 {
				r.reject(step, childPath, CodeAmbiguousShape, "a lookup dispatch has more than one unknown fallback")
				nodeOK = false
				continue
			}
			phase = 4
			fallbackPresent = true
			fallback, ok := value.(*doc.Object)
			if !ok || fallback.Len() == 0 {
				r.reject(step, childPath, CodeAmbiguousShape, "the unknown fallback must be a non-empty object")
				nodeOK = false
				continue
			}
			for _, fbKey := range fallback.Keys() {
				fbValue, _ := fallback.Get(fbKey)
				fbPath := jsonPathMember(childPath, fbKey)
				writer, ok := fbValue.(string)
				if !ok {
					r.reject(step, fbPath, CodeAmbiguousShape, "a lookup fallback writer must be a single string")
					nodeOK = false
					continue
				}
				switch {
				case fbKey == "@(1)":
					keepPresent = true
					decodeDispatchWriter(writer, fbPath)
				case strings.HasPrefix(fbKey, "#("):
					decoded, ok := decodeHashKey(fbKey)
					if !ok {
						r.reject(step, fbPath, CodeAmbiguousShape, fmt.Sprintf("fallback key %q is not a valid #(...) default", fbKey))
						nodeOK = false
						continue
					}
					if defaultPresent {
						r.reject(step, fbPath, CodeAmbiguousShape, "the unknown fallback has more than one default value")
						nodeOK = false
						continue
					}
					defaultPresent = true
					defaultValue = decoded
					decodeDispatchWriter(writer, fbPath)
				default:
					r.reject(step, fbPath, CodeAmbiguousShape, fmt.Sprintf("fallback key %q is not @(1) or a #(...) default", fbKey))
					nodeOK = false
				}
			}
		default:
			if strings.HasPrefix(key, "#(") {
				r.reject(step, childPath, CodeAmbiguousShape, fmt.Sprintf("key %q is not a valid lookup placeholder", key))
				nodeOK = false
				continue
			}
			if phase > 3 {
				r.reject(step, childPath, CodeAmbiguousShape, "a lookup entry must appear before the unknown fallback")
				nodeOK = false
			}
			phase = 3
			decodedKey, ok := decodeEscapedLiteralKey(key)
			if !ok {
				r.reject(step, childPath, CodeAmbiguousShape, fmt.Sprintf("lookup entry key %q is not an escaped literal key", key))
				nodeOK = false
				continue
			}
			if sawEntry[decodedKey] {
				r.reject(step, childPath, CodeAmbiguousShape, fmt.Sprintf("lookup entry key %q appears twice", decodedKey))
				nodeOK = false
				continue
			}
			sawEntry[decodedKey] = true
			entryObject, ok := value.(*doc.Object)
			if !ok || entryObject.Len() != 1 {
				r.reject(step, childPath, CodeAmbiguousShape, "a lookup entry must map exactly one value key")
				nodeOK = false
				continue
			}
			for _, valueKey := range entryObject.Keys() {
				valueRaw, _ := entryObject.Get(valueKey)
				valuePath := jsonPathMember(childPath, valueKey)
				decodedValue, ok := decodeHashKey(valueKey)
				if !ok {
					r.reject(step, valuePath, CodeAmbiguousShape, fmt.Sprintf("lookup entry value key %q is not a valid #(...) value", valueKey))
					nodeOK = false
					continue
				}
				writer, ok := valueRaw.(string)
				if !ok {
					r.reject(step, valuePath, CodeAmbiguousShape, "a lookup entry writer must be a single string")
					nodeOK = false
					continue
				}
				decodeDispatchWriter(writer, valuePath)
				entries = append(entries, entryPair{key: decodedKey, value: decodedValue})
			}
		}
	}

	var inlineRules []int
	for _, rule := range placeholderRules {
		if dedupeRules != nil && dedupeRules[rule] {
			continue
		}
		inlineRules = append(inlineRules, rule)
	}
	if len(entries) > 0 {
		if !nodeOK || !haveTarget {
			r.suppressPlaceholders(placeholderRules)
			return firstArtifact
		}
		if len(inlineRules) != 1 {
			r.reject(step, path, CodeAmbiguousShape, fmt.Sprintf("stock lookup dispatch has %d rule placeholders; it must match exactly one lookup rule", len(inlineRules)))
			r.suppressPlaceholders(placeholderRules)
			return firstArtifact
		}
		if toPath.segments[len(toPath.segments)-1].wildcard {
			r.reject(step, path, CodeAmbiguousShape, fmt.Sprintf("lookup target %q must end in a literal key", toPath.raw))
			r.suppressPlaceholders(placeholderRules)
			return firstArtifact
		}
		if keepPresent && defaultPresent {
			r.reject(step, path, CodeAmbiguousShape, "a lookup fallback cannot be both keep and default")
			r.suppressPlaceholders(placeholderRules)
			return firstArtifact
		}
		unknown := "drop"
		var lookupDefault any
		if keepPresent {
			unknown = "keep"
		} else if defaultPresent {
			unknown = "default"
			lookupDefault = defaultValue
		}
		rule := inlineRules[0]
		candidate := r.newCandidate("lookup", step, path)
		candidate.from = from.raw
		candidate.to = toPath.raw
		candidate.entries = entries
		candidate.unknown = unknown
		if unknown == "default" {
			candidate.defaultValue = lookupDefault
		}
		r.hasLookup = true
		r.registerRuleRef(rule, candidate, step, path)
		for _, artifact := range placeholderArtifacts {
			if artifact.ruleRef == rule {
				r.bind(artifact, candidate)
			}
		}
		r.addConstruct(step, true)
		r.validatePlaceholder(rule, from, toPath, 1, step, path)
	} else {
		if fallbackPresent {
			r.reject(step, path, CodeAmbiguousShape, "a lookup dispatch has an unknown fallback but no entries")
			r.suppressPlaceholders(placeholderRules)
			return firstArtifact
		}
		if len(inlineRules) > 0 {
			r.reject(step, path, CodeAmbiguousShape, "a stock lookup dispatch has no entries")
			r.suppressPlaceholders(placeholderRules)
			return firstArtifact
		}
		if dedupeRules == nil {
			r.reject(step, path, CodeAmbiguousShape, "a lookup dispatch has no entries and is not a dedupe placeholder")
			r.suppressPlaceholders(placeholderRules)
			return firstArtifact
		}
	}
	return firstArtifact
}

// parseLegacyDispatch reads one legacy literal to constant dispatch node: every
// literal member maps exactly one "#" constant writer, all writers name the
// same target path, and an optional "*" member holds a single @(1) keep or "#"
// default writer. It becomes a stock lookup rule.
func (r *recognizer) parseLegacyDispatch(object *doc.Object, tokens []string, step int, path string) *artifact {
	from, err := shiftTokensPath(tokens)
	if err != nil {
		r.rejectErr(step, path, err)
		return nil
	}
	nodeOK := true
	var entries []entryPair
	sawEntry := make(map[string]bool)
	var toPath tablePath
	haveTarget := false
	keepPresent := false
	defaultPresent := false
	defaultValue := ""
	setTarget := func(target tablePath, at string) bool {
		if !haveTarget {
			toPath = target
			haveTarget = true
			return true
		}
		if target.raw != toPath.raw {
			r.reject(step, at, CodeAmbiguousShape, fmt.Sprintf("legacy constant dispatch writes both %q and %q", toPath.raw, target.raw))
			nodeOK = false
			return false
		}
		return true
	}
	decodeDispatchWriter := func(writer string, at string) {
		if match := matchTempWriter(writer); match.kind != tempNone {
			r.reject(step, at, CodeAmbiguousShape, fmt.Sprintf("legacy constant dispatch writer %q is a temporary path", writer))
			nodeOK = false
			return
		}
		target, err := decodeWriter(writer, from, 2, false)
		if err != nil {
			r.rejectErr(step, at, err)
			nodeOK = false
			return
		}
		setTarget(target, at)
	}
	for _, key := range object.Keys() {
		value, _ := object.Get(key)
		childPath := jsonPathMember(path, key)
		if key == "*" {
			fallback, ok := value.(*doc.Object)
			if !ok || fallback.Len() != 1 {
				r.reject(step, childPath, CodeAmbiguousShape, "a legacy dispatch fallback must be an object with one key")
				nodeOK = false
				continue
			}
			for _, fbKey := range fallback.Keys() {
				fbValue, _ := fallback.Get(fbKey)
				fbPath := jsonPathMember(childPath, fbKey)
				writer, ok := fbValue.(string)
				if !ok {
					r.reject(step, fbPath, CodeAmbiguousShape, "a legacy dispatch fallback writer must be a single string")
					nodeOK = false
					continue
				}
				switch {
				case fbKey == "@(1)":
					keepPresent = true
					decodeDispatchWriter(writer, fbPath)
				default:
					decoded, ok := decodeLegacyHashKey(fbKey)
					if !ok {
						r.reject(step, fbPath, CodeAmbiguousShape, fmt.Sprintf("legacy dispatch fallback key %q is not @(1) or a # constant", fbKey))
						nodeOK = false
						continue
					}
					if defaultPresent {
						r.reject(step, fbPath, CodeAmbiguousShape, "the legacy dispatch fallback has more than one default value")
						nodeOK = false
						continue
					}
					defaultPresent = true
					defaultValue = decoded
					decodeDispatchWriter(writer, fbPath)
				}
			}
			continue
		}
		decodedKey, ok := decodeLegacyLiteralKey(key)
		if !ok {
			r.reject(step, childPath, CodeAmbiguousShape, fmt.Sprintf("legacy constant dispatch key %q is not a literal key", key))
			nodeOK = false
			continue
		}
		if sawEntry[decodedKey] {
			r.reject(step, childPath, CodeAmbiguousShape, fmt.Sprintf("legacy constant dispatch key %q appears twice", decodedKey))
			nodeOK = false
			continue
		}
		entryObject, ok := value.(*doc.Object)
		if !ok || entryObject.Len() != 1 {
			r.reject(step, childPath, CodeAmbiguousShape, "a legacy constant dispatch entry must map exactly one # constant key")
			nodeOK = false
			continue
		}
		sawEntry[decodedKey] = true
		for _, valueKey := range entryObject.Keys() {
			valueRaw, _ := entryObject.Get(valueKey)
			valuePath := jsonPathMember(childPath, valueKey)
			decodedValue, ok := decodeLegacyHashKey(valueKey)
			if !ok {
				r.reject(step, valuePath, CodeAmbiguousShape, fmt.Sprintf("legacy constant dispatch value key %q is not a # constant", valueKey))
				nodeOK = false
				continue
			}
			writer, ok := valueRaw.(string)
			if !ok {
				r.reject(step, valuePath, CodeAmbiguousShape, "a legacy constant dispatch writer must be a single string")
				nodeOK = false
				continue
			}
			decodeDispatchWriter(writer, valuePath)
			entries = append(entries, entryPair{key: decodedKey, value: decodedValue})
		}
	}
	if len(entries) == 0 {
		r.reject(step, path, CodeAmbiguousShape, "a legacy constant dispatch has no entries")
		return nil
	}
	if !nodeOK || !haveTarget {
		return nil
	}
	if toPath.segments[len(toPath.segments)-1].wildcard {
		r.reject(step, path, CodeAmbiguousShape, fmt.Sprintf("lookup target %q must end in a literal key", toPath.raw))
		return nil
	}
	if keepPresent && defaultPresent {
		r.reject(step, path, CodeAmbiguousShape, "a lookup fallback cannot be both keep and default")
		return nil
	}
	unknown := "drop"
	var lookupDefault any
	if keepPresent {
		unknown = "keep"
	} else if defaultPresent {
		unknown = "default"
		lookupDefault = defaultValue
	}
	artifact := r.newArtifact(step, path)
	candidate := r.newCandidate("lookup", step, path)
	candidate.from = from.raw
	candidate.to = toPath.raw
	candidate.entries = entries
	candidate.unknown = unknown
	if unknown == "default" {
		candidate.defaultValue = lookupDefault
	}
	r.bind(artifact, candidate)
	r.hasLookup = true
	r.hasLegacyDispatch = true
	r.addConstruct(step, true)
	return artifact
}

// suppressPlaceholders marks the placeholder records of rejected rules resolved
// so one malformed dispatch does not report a second leftover rejection.
func (r *recognizer) suppressPlaceholders(rules []int) {
	for _, rule := range rules {
		if record := r.placeholders[rule]; record != nil && !record.resolved {
			record.resolved = true
		}
	}
}

// validatePlaceholder checks one placeholder record against the writer the
// compiler generates for from, to and offset, and records its holder removal.
func (r *recognizer) validatePlaceholder(rule int, from, to tablePath, offset, step int, path string) bool {
	record := r.placeholders[rule]
	if record == nil {
		r.reject(step, path, CodeAmbiguousShape, fmt.Sprintf("lookup rule %d has no placeholder writer", rule))
		return false
	}
	if record.resolved {
		r.reject(step, path, CodeAmbiguousShape, fmt.Sprintf("lookup rule %d has more than one placeholder writer", rule))
		return false
	}
	record.resolved = true
	expected, removal, err := placeholderWriterPath(r.tempKey, rule, from, to, offset)
	if err != nil {
		r.rejectErr(step, path, err)
		return false
	}
	if expected != record.writer {
		r.reject(record.step, record.path, CodeAmbiguousShape, fmt.Sprintf("placeholder writer %q does not match the generated placeholder %q", record.writer, expected))
		return false
	}
	if len(removal) > 0 {
		r.expectedRemovals = append(r.expectedRemovals, removal)
	}
	return true
}

// parseDedupe reads the three shift steps of a deduped stock chain and
// resolves the lookup rules they share.
func (r *recognizer) parseDedupe() {
	r.parseGather()
	r.parseDictionary()
	r.parseDedupeMainShift()
	r.resolveDedupe()
}

// parseGather reads the first dedupe shift: the root copy and the top-level
// branches that gather each deduplicated lookup source into its slot.
func (r *recognizer) parseGather() {
	step := r.layout.gatherStep
	root, ok := r.steps[step].spec.(*doc.Object)
	if !ok {
		r.reject(step, stepPath(step, "spec"), CodeAmbiguousShape, "the dedupe gather step spec must be an object of source paths")
		return
	}
	keys := root.Keys()
	if len(keys) == 0 || keys[0] != "*" {
		r.reject(step, stepPath(step, "spec"), CodeAmbiguousShape, "the dedupe gather step must start with the root \"*\" copy")
		return
	}
	rootPath := jsonPathMember(stepPath(step, "spec"), "*")
	raw, _ := root.Get("*")
	if writer, ok := raw.(string); !ok || writer != dedupeInputKey+".&" {
		r.reject(step, rootPath, CodeAmbiguousShape, fmt.Sprintf("the dedupe gather root writer must be %q", dedupeInputKey+".&"))
	} else {
		r.addConstruct(step, true)
	}
	previousFirst := -1
	for _, top := range keys[1:] {
		topPath := jsonPathMember(stepPath(step, "spec"), top)
		if top == "*" || !validPathKey(top) {
			r.reject(step, topPath, CodeAmbiguousShape, fmt.Sprintf("gather branch %q is not a literal source member", top))
			continue
		}
		branch, ok := objectMember(root, top)
		if !ok {
			r.reject(step, topPath, CodeAmbiguousShape, "a gather branch must be an object")
			continue
		}
		first := r.parseGatherBranch(branch, []string{top}, step, topPath)
		if first >= 0 {
			if previousFirst >= 0 {
				r.pendingRuleEdges = append(r.pendingRuleEdges, [2]int{previousFirst, first})
			}
			previousFirst = first
		}
	}
}

func objectMember(object *doc.Object, key string) (*doc.Object, bool) {
	raw, present := object.Get(key)
	if !present {
		return nil, false
	}
	typed, ok := raw.(*doc.Object)
	return typed, ok
}

func (r *recognizer) parseGatherBranch(branch *doc.Object, tokens []string, step int, path string) int {
	keys := branch.Keys()
	if len(keys) == 0 || keys[0] != "@" {
		r.reject(step, path, CodeAmbiguousShape, "a gather branch must start with its \"@\" copy")
		return -1
	}
	expectedCopy := dedupeInputKey + "." + strings.Join(tokens, ".")
	copyPath := jsonPathMember(path, "@")
	firstRule := -1
	copyRaw, _ := branch.Get("@")
	switch typed := copyRaw.(type) {
	case string:
		if typed != expectedCopy {
			r.reject(step, copyPath, CodeAmbiguousShape, fmt.Sprintf("gather copy writer %q does not match %q", typed, expectedCopy))
		} else {
			r.addConstruct(step, true)
		}
	case *doc.Array:
		items := typed.Items()
		if len(items) < 2 {
			r.reject(step, copyPath, CodeAmbiguousShape, "a gather writer array must hold the copy path and at least one slot")
			break
		}
		firstItem, ok := items[0].(string)
		if !ok || firstItem != expectedCopy {
			r.reject(step, copyPath, CodeAmbiguousShape, fmt.Sprintf("gather copy writer must be %q", expectedCopy))
		} else {
			r.addConstruct(step, true)
		}
		previous := -1
		for index := 1; index < len(items); index++ {
			writer, ok := items[index].(string)
			itemPath := fmt.Sprintf("%s[%d]", copyPath, index)
			if !ok {
				r.reject(step, itemPath, CodeAmbiguousShape, "a gather slot must be a string")
				continue
			}
			rule, ok := r.parseGatherSlotWriter(writer, tokens, step, itemPath)
			if !ok {
				continue
			}
			if previous >= 0 {
				r.pendingRuleEdges = append(r.pendingRuleEdges, [2]int{previous, rule})
			}
			if firstRule < 0 {
				firstRule = rule
			}
			previous = rule
		}
	default:
		r.reject(step, copyPath, CodeAmbiguousShape, "the gather \"@\" writer must be a string or an array of strings")
	}
	firstNested := -1
	previousNested := -1
	for _, key := range keys[1:] {
		childPath := jsonPathMember(path, key)
		if key == "*" || !validPathKey(key) {
			r.reject(step, childPath, CodeAmbiguousShape, fmt.Sprintf("gather branch member %q is not a literal source key", key))
			continue
		}
		next := appendToken(tokens, key)
		value, _ := branch.Get(key)
		childFirst := -1
		switch typed := value.(type) {
		case *doc.Object:
			childFirst = r.parseGatherNode(typed, next, step, childPath)
		case string:
			if rule, ok := r.parseGatherSlotWriter(typed, next, step, childPath); ok {
				childFirst = rule
			}
		case *doc.Array:
			childFirst, _ = r.parseGatherSlotArray(typed, next, step, childPath)
		default:
			r.reject(step, childPath, CodeAmbiguousShape, "a gather node must be an object, a slot string or a slot array")
		}
		if childFirst >= 0 {
			if previousNested >= 0 {
				r.pendingRuleEdges = append(r.pendingRuleEdges, [2]int{previousNested, childFirst})
			}
			if firstNested < 0 {
				firstNested = childFirst
			}
			previousNested = childFirst
		}
	}
	if firstRule < 0 {
		firstRule = firstNested
	}
	return firstRule
}

func (r *recognizer) parseGatherNode(object *doc.Object, tokens []string, step int, path string) int {
	if object.Len() == 0 {
		r.reject(step, path, CodeAmbiguousShape, "a gather node has no members")
		return -1
	}
	first := -1
	previous := -1
	for _, key := range object.Keys() {
		childPath := jsonPathMember(path, key)
		if key == "*" || !validPathKey(key) {
			r.reject(step, childPath, CodeAmbiguousShape, fmt.Sprintf("gather node member %q is not a literal source key", key))
			continue
		}
		next := appendToken(tokens, key)
		value, _ := object.Get(key)
		childFirst := -1
		switch typed := value.(type) {
		case *doc.Object:
			childFirst = r.parseGatherNode(typed, next, step, childPath)
		case string:
			if rule, ok := r.parseGatherSlotWriter(typed, next, step, childPath); ok {
				childFirst = rule
			}
		case *doc.Array:
			childFirst, _ = r.parseGatherSlotArray(typed, next, step, childPath)
		default:
			r.reject(step, childPath, CodeAmbiguousShape, "a gather node must be an object, a slot string or a slot array")
		}
		if childFirst >= 0 {
			if previous >= 0 {
				r.pendingRuleEdges = append(r.pendingRuleEdges, [2]int{previous, childFirst})
			}
			if first < 0 {
				first = childFirst
			}
			previous = childFirst
		}
	}
	return first
}

func (r *recognizer) parseGatherSlotArray(array *doc.Array, tokens []string, step int, path string) (int, bool) {
	items := array.Items()
	if len(items) == 0 {
		r.reject(step, path, CodeAmbiguousShape, "a gather slot array is empty")
		return -1, false
	}
	first := -1
	previous := -1
	for index, item := range items {
		writer, ok := item.(string)
		itemPath := fmt.Sprintf("%s[%d]", path, index)
		if !ok {
			r.reject(step, itemPath, CodeAmbiguousShape, "a gather slot must be a string")
			continue
		}
		rule, ok := r.parseGatherSlotWriter(writer, tokens, step, itemPath)
		if !ok {
			continue
		}
		if previous >= 0 {
			r.pendingRuleEdges = append(r.pendingRuleEdges, [2]int{previous, rule})
		}
		if first < 0 {
			first = rule
		}
		previous = rule
	}
	return first, first >= 0
}

func (r *recognizer) parseGatherSlotWriter(raw string, tokens []string, step int, path string) (int, bool) {
	from, err := shiftTokensPath(tokens)
	if err != nil {
		r.rejectErr(step, path, err)
		return 0, false
	}
	rule, group, err := parseGatherSlotRef(raw)
	if err != nil {
		r.rejectErr(step, path, err)
		return 0, false
	}
	if existing := r.gatherSlots[rule]; existing != nil {
		r.reject(step, path, CodeAmbiguousShape, fmt.Sprintf("rule %d is gathered more than once", rule))
		return 0, false
	}
	r.gatherSlots[rule] = &gatherSlot{rule: rule, group: group, from: from, path: path}
	r.gatherOrder = append(r.gatherOrder, rule)
	r.addConstruct(step, true)
	return rule, true
}

func parseGatherSlotRef(raw string) (int, int, error) {
	prefix := dedupeLookupKey + "."
	if !strings.HasPrefix(raw, prefix) {
		return 0, 0, errAt(CodeAmbiguousShape, "gather slot %q is not under %s", raw, dedupeLookupKey)
	}
	parts := strings.Split(raw[len(prefix):], ".")
	if len(parts) != 2 {
		return 0, 0, errAt(CodeAmbiguousShape, "gather slot %q is not <group>.<rule>", raw)
	}
	group, ok := parseIndexedName(parts[0], "g")
	if !ok {
		return 0, 0, errAt(CodeAmbiguousShape, "gather slot %q does not name a group g<number>", raw)
	}
	rule, ok := parseIndexedName(parts[1], "r")
	if !ok {
		return 0, 0, errAt(CodeAmbiguousShape, "gather slot %q does not name a rule r<number>", raw)
	}
	return rule, group, nil
}

func parseIndexedName(text, prefix string) (int, bool) {
	if !strings.HasPrefix(text, prefix) {
		return 0, false
	}
	digits := text[len(prefix):]
	if !digitsOnly(digits) {
		return 0, false
	}
	value, err := strconv.Atoi(digits)
	if err != nil || prefix+strconv.Itoa(value) != text {
		return 0, false
	}
	return value, true
}

// parseDictionary reads the shared dictionary shift that maps gathered slots to
// mapped codes.
func (r *recognizer) parseDictionary() {
	step := r.layout.dictionaryStep
	root, ok := r.steps[step].spec.(*doc.Object)
	if !ok {
		r.reject(step, stepPath(step, "spec"), CodeAmbiguousShape, "the dedupe dictionary step spec must be an object")
		return
	}
	keys := root.Keys()
	if len(keys) != 2 || keys[0] != "*" || keys[1] != dedupeLookupKey {
		r.reject(step, stepPath(step, "spec"), CodeAmbiguousShape,
			fmt.Sprintf("the dedupe dictionary shift must have the \"*\" copy and the %s member in that order", dedupeLookupKey))
		return
	}
	copyPath := jsonPathMember(stepPath(step, "spec"), "*")
	copyRaw, _ := root.Get("*")
	if writer, ok := copyRaw.(string); !ok || writer != "&" {
		r.reject(step, copyPath, CodeAmbiguousShape, "the dedupe dictionary copy writer must be \"&\"")
	} else {
		r.addConstruct(step, true)
	}
	lookupPath := jsonPathMember(stepPath(step, "spec"), dedupeLookupKey)
	lookupRaw, _ := root.Get(dedupeLookupKey)
	lookupObj, ok := lookupRaw.(*doc.Object)
	if !ok {
		r.reject(step, lookupPath, CodeAmbiguousShape, "the dictionary member must be an object of groups")
		return
	}
	for index, name := range lookupObj.Keys() {
		groupPath := jsonPathMember(lookupPath, name)
		groupID, ok := parseIndexedName(name, "g")
		if !ok || groupID != index {
			r.reject(step, groupPath, CodeAmbiguousShape, fmt.Sprintf("dictionary group %q must be named g%d", name, index))
			continue
		}
		groupRaw, _ := lookupObj.Get(name)
		groupObj, ok := groupRaw.(*doc.Object)
		if !ok {
			r.reject(step, groupPath, CodeAmbiguousShape, "a dictionary group must be an object")
			continue
		}
		r.parseDictionaryGroup(groupObj, groupID, step, groupPath)
	}
}

func (r *recognizer) parseDictionaryGroup(groupObj *doc.Object, groupID, step int, path string) {
	keys := groupObj.Keys()
	if len(keys) != 1 || keys[0] != "*" {
		r.reject(step, path, CodeAmbiguousShape, "a dictionary group must hold only its \"*\" matcher object")
		return
	}
	slotPath := jsonPathMember(path, "*")
	matchesRaw, _ := groupObj.Get("*")
	matches, ok := matchesRaw.(*doc.Object)
	if !ok {
		r.reject(step, slotPath, CodeAmbiguousShape, "the dictionary matcher must be an object")
		return
	}
	expectedWriter := dedupeCodesKey + ".g" + strconv.Itoa(groupID) + ".&2"
	group := &dictGroup{id: groupID, unknown: "drop", step: step, path: path}
	var entries []entryPair
	seen := make(map[string]bool)
	matchKeys := matches.Keys()
	for index, key := range matchKeys {
		value, _ := matches.Get(key)
		childPath := jsonPathMember(slotPath, key)
		if key == "*" {
			if index != len(matchKeys)-1 {
				r.reject(step, childPath, CodeAmbiguousShape, "a dictionary fallback must be the last matcher")
			}
			fallback, ok := value.(*doc.Object)
			if !ok || fallback.Len() != 1 {
				r.reject(step, childPath, CodeAmbiguousShape, "a dictionary fallback must be an object with one key")
				continue
			}
			for _, fbKey := range fallback.Keys() {
				fbRaw, _ := fallback.Get(fbKey)
				fbPath := jsonPathMember(childPath, fbKey)
				writer, ok := fbRaw.(string)
				if !ok || writer != expectedWriter {
					r.reject(step, fbPath, CodeAmbiguousShape, fmt.Sprintf("dictionary fallback writer must be %q", expectedWriter))
				}
				switch {
				case fbKey == "@(1)":
					group.unknown = "keep"
				case strings.HasPrefix(fbKey, "#("):
					decoded, ok := decodeHashKey(fbKey)
					if !ok {
						r.reject(step, fbPath, CodeAmbiguousShape, fmt.Sprintf("dictionary fallback key %q is not a valid #(...) default", fbKey))
						continue
					}
					group.unknown = "default"
					group.defaultValue = decoded
				default:
					r.reject(step, fbPath, CodeAmbiguousShape, fmt.Sprintf("dictionary fallback key %q is not @(1) or a #(...) default", fbKey))
				}
			}
			continue
		}
		decodedKey, ok := decodeEscapedLiteralKey(key)
		if !ok {
			r.reject(step, childPath, CodeAmbiguousShape, fmt.Sprintf("dictionary entry key %q is not an escaped literal key", key))
			continue
		}
		if seen[decodedKey] {
			r.reject(step, childPath, CodeAmbiguousShape, fmt.Sprintf("dictionary entry key %q appears twice", decodedKey))
			continue
		}
		seen[decodedKey] = true
		entryObj, ok := value.(*doc.Object)
		if !ok || entryObj.Len() != 1 {
			r.reject(step, childPath, CodeAmbiguousShape, "a dictionary entry must map exactly one value key")
			continue
		}
		for _, valueKey := range entryObj.Keys() {
			valueRaw, _ := entryObj.Get(valueKey)
			valuePath := jsonPathMember(childPath, valueKey)
			decodedValue, ok := decodeHashKey(valueKey)
			if !ok {
				r.reject(step, valuePath, CodeAmbiguousShape, fmt.Sprintf("dictionary entry value key %q is not a valid #(...) value", valueKey))
				continue
			}
			writer, ok := valueRaw.(string)
			if !ok || writer != expectedWriter {
				r.reject(step, valuePath, CodeAmbiguousShape, fmt.Sprintf("dictionary entry writer must be %q", expectedWriter))
			}
			entries = append(entries, entryPair{key: decodedKey, value: decodedValue})
		}
	}
	if len(entries) == 0 {
		r.reject(step, slotPath, CodeAmbiguousShape, fmt.Sprintf("dictionary group g%d has no entries", groupID))
	}
	group.entries = entries
	r.dictGroups = append(r.dictGroups, group)
	r.addConstruct(step, true)
}

// parseDedupeMainShift reads the main shift of a deduped chain: the business
// shift under _golt_input and the scatter targets under _golt_codes.
func (r *recognizer) parseDedupeMainShift() {
	step := r.layout.mainShiftStep
	root, ok := r.steps[step].spec.(*doc.Object)
	if !ok {
		r.reject(step, stepPath(step, "spec"), CodeAmbiguousShape, "the dedupe main shift spec must be an object")
		return
	}
	keys := root.Keys()
	if len(keys) != 2 || keys[0] != dedupeInputKey || keys[1] != dedupeCodesKey {
		r.reject(step, stepPath(step, "spec"), CodeAmbiguousShape,
			fmt.Sprintf("the dedupe main shift must have the %s and %s members in that order", dedupeInputKey, dedupeCodesKey))
		return
	}
	inputPath := jsonPathMember(stepPath(step, "spec"), dedupeInputKey)
	inputRaw, _ := root.Get(dedupeInputKey)
	dedupeRules := make(map[int]bool, len(r.gatherSlots))
	for rule := range r.gatherSlots {
		dedupeRules[rule] = true
	}
	if _, ok := inputRaw.(*doc.Object); !ok {
		r.reject(step, inputPath, CodeAmbiguousShape, "the dedupe main shift input member must be a shift object")
	} else {
		r.parseShiftTree(inputRaw, nil, step, inputPath, dedupeRules)
	}
	codesPath := jsonPathMember(stepPath(step, "spec"), dedupeCodesKey)
	codesRaw, _ := root.Get(dedupeCodesKey)
	codesObj, ok := codesRaw.(*doc.Object)
	if !ok {
		r.reject(step, codesPath, CodeAmbiguousShape, "the dedupe scatter member must be an object of groups")
		return
	}
	for index, groupName := range codesObj.Keys() {
		groupPath := jsonPathMember(codesPath, groupName)
		groupID, ok := parseIndexedName(groupName, "g")
		if !ok || groupID != index {
			r.reject(step, groupPath, CodeAmbiguousShape, fmt.Sprintf("scatter group %q must be named g%d", groupName, index))
			continue
		}
		groupRaw, _ := codesObj.Get(groupName)
		groupObj, ok := groupRaw.(*doc.Object)
		if !ok {
			r.reject(step, groupPath, CodeAmbiguousShape, "a scatter group must be an object of targets")
			continue
		}
		r.scatterGroups = append(r.scatterGroups, groupID)
		for _, ruleName := range groupObj.Keys() {
			rulePath := jsonPathMember(groupPath, ruleName)
			ruleNum, ok := parseIndexedName(ruleName, "r")
			if !ok {
				r.reject(step, rulePath, CodeAmbiguousShape, fmt.Sprintf("scatter rule key %q must be named r<rule>", ruleName))
				continue
			}
			targetRaw, _ := groupObj.Get(ruleName)
			targetText, ok := targetRaw.(string)
			if !ok {
				r.reject(step, rulePath, CodeAmbiguousShape, "a scatter target must be a string path")
				continue
			}
			to, err := parseRawPath(targetText)
			if err != nil {
				r.rejectErr(step, rulePath, err)
				continue
			}
			if to.wildcards != 0 {
				r.reject(step, rulePath, CodeAmbiguousShape, fmt.Sprintf("scatter target %q must be a literal path without array wildcards", targetText))
				continue
			}
			if existing := r.scatterSlots[ruleNum]; existing != nil {
				r.reject(step, rulePath, CodeAmbiguousShape, fmt.Sprintf("rule %d is scattered more than once", ruleNum))
				continue
			}
			artifact := r.newArtifact(step, rulePath)
			artifact.hasRuleRef = true
			artifact.ruleRef = ruleNum
			slot := &scatterSlot{rule: ruleNum, group: groupID, to: to, path: rulePath}
			r.scatterSlots[ruleNum] = slot
			r.scatterOrder[groupID] = append(r.scatterOrder[groupID], slot)
		}
	}
}

// resolveDedupe turns the dictionary groups and their scatter slots into
// lookup rule candidates and records the group ordering constraints.
func (r *recognizer) resolveDedupe() {
	if len(r.dictGroups) == 0 {
		if r.layout.dedupe {
			r.reject(r.layout.dictionaryStep, stepPath(r.layout.dictionaryStep, "spec"), CodeAmbiguousShape, "the dedupe chain has no dictionary groups")
		}
		return
	}
	for _, ruleNum := range r.gatherOrder {
		slot := r.gatherSlots[ruleNum]
		if slot == nil {
			continue
		}
		scatter := r.scatterSlots[ruleNum]
		if scatter == nil {
			r.reject(r.layout.mainShiftStep, stepPath(r.layout.mainShiftStep, "spec"), CodeAmbiguousShape,
				fmt.Sprintf("dedupe lookup rule %d has no scatter target", ruleNum))
			continue
		}
		if scatter.group != slot.group {
			r.reject(r.layout.mainShiftStep, scatter.path, CodeAmbiguousShape,
				fmt.Sprintf("rule %d is gathered for group g%d but scattered from group g%d", ruleNum, slot.group, scatter.group))
			continue
		}
		if slot.group < 0 || slot.group >= len(r.dictGroups) {
			r.reject(r.layout.gatherStep, slot.path, CodeAmbiguousShape,
				fmt.Sprintf("gather slot for rule %d names dictionary group g%d that the dictionary step does not define", ruleNum, slot.group))
			continue
		}
		group := r.dictGroups[slot.group]
		placeholder := r.placeholders[ruleNum]
		if placeholder == nil {
			r.reject(r.layout.mainShiftStep, scatter.path, CodeAmbiguousShape,
				fmt.Sprintf("dedupe lookup rule %d has no placeholder writer in %s", ruleNum, dedupeInputKey))
			continue
		}
		if placeholder.from.raw != slot.from.raw {
			r.reject(r.layout.gatherStep, slot.path, CodeAmbiguousShape,
				fmt.Sprintf("gather slot path %q does not match the source path %q of rule %d", slot.from.raw, placeholder.from.raw, ruleNum))
			continue
		}
		r.validatePlaceholder(ruleNum, placeholder.from, scatter.to, 1, placeholder.step, placeholder.path)
		candidate := r.newCandidate("lookup", placeholder.step, scatter.path)
		candidate.from = placeholder.from.raw
		candidate.to = scatter.to.raw
		candidate.entries = append([]entryPair(nil), group.entries...)
		candidate.unknown = group.unknown
		if group.unknown == "default" {
			candidate.defaultValue = group.defaultValue
		}
		candidate.dedupeGroup = group.id
		r.registerRuleRef(ruleNum, candidate, r.layout.mainShiftStep, scatter.path)
		r.hasLookup = true
		r.hasDedupe = true
		r.addConstruct(r.layout.mainShiftStep, true)
		r.bindArtifactsByRule(ruleNum, candidate)
	}
	for _, groupID := range r.scatterGroups {
		for _, slot := range r.scatterOrder[groupID] {
			if r.gatherSlots[slot.rule] == nil {
				r.reject(r.layout.mainShiftStep, slot.path, CodeAmbiguousShape,
					fmt.Sprintf("scatter target for rule %d has no gather slot", slot.rule))
			}
		}
	}
	if len(r.scatterGroups) != len(r.dictGroups) {
		r.reject(r.layout.mainShiftStep, stepPath(r.layout.mainShiftStep, "spec"), CodeAmbiguousShape,
			fmt.Sprintf("the dictionary step defines %d group(s) but the scatter member has %d", len(r.dictGroups), len(r.scatterGroups)))
	}
	var previousFirst *ruleCandidate
	for _, groupID := range r.scatterGroups {
		slots := r.scatterOrder[groupID]
		if len(slots) < 2 {
			path := stepPath(r.layout.mainShiftStep, "spec")
			if len(slots) > 0 {
				path = slots[0].path
			}
			r.reject(r.layout.mainShiftStep, path, CodeAmbiguousShape,
				fmt.Sprintf("dedupe group g%d serves %d rule(s); a shared dictionary needs at least two", groupID, len(slots)))
		}
		var first, previous *ruleCandidate
		for _, slot := range slots {
			candidate := r.ruleRefs[slot.rule]
			if candidate == nil {
				continue
			}
			if previous != nil {
				r.addRuleEdge(previous, candidate)
			}
			if first == nil {
				first = candidate
			}
			previous = candidate
		}
		if first != nil {
			if previousFirst != nil {
				r.addRuleEdge(previousFirst, first)
			}
			previousFirst = first
		}
	}
}

// bindArtifactsByRule attaches every artifact that names rule to candidate.
func (r *recognizer) bindArtifactsByRule(rule int, candidate *ruleCandidate) {
	for _, artifact := range r.artifacts {
		if artifact.hasRuleRef && artifact.ruleRef == rule {
			r.bind(artifact, candidate)
		}
	}
}

// decodeModifyKey decodes one modify-overwrite-beta member key into its table
// path segment and check marker.
func decodeModifyKey(raw string) (key string, wildcard, check, ok bool) {
	if strings.HasSuffix(raw, "?") {
		check = true
		raw = raw[:len(raw)-1]
	}
	if strings.HasPrefix(raw, "\\") {
		if len(raw) < 2 || (raw[1] != '+' && raw[1] != '~' && raw[1] != '_') {
			return "", false, false, false
		}
		raw = raw[1:]
	}
	if raw == "*" {
		return "*", true, check, true
	}
	if !validPathKey(raw) {
		return "", false, false, false
	}
	return raw, false, check, true
}

// modifyTokensPath converts decoded modify target tokens into a table path.
func modifyTokensPath(tokens []string) (tablePath, error) {
	segments := make([]pathSegment, 0, len(tokens))
	for _, token := range tokens {
		if token == "*" {
			segments = append(segments, pathSegment{wildcard: true})
			continue
		}
		if !validPathKey(token) {
			return tablePath{}, errAt(CodeUnsupportedPath, "path segment %q contains a reserved character or whitespace", token)
		}
		segments = append(segments, pathSegment{key: token})
	}
	return makePath(segments)
}

// formatProducerRHS renders the writer the mapping compiler emits for a copy
// or seed write from from to to, with offset added to every wildcard
// reference.
func formatProducerRHS(to, from tablePath, offset int) (string, error) {
	if to.wildcards > 0 && to.wildcards != from.wildcards {
		return "", errAt(CodeAmbiguousShape, "target %q has %d [] and source %q has %d", to.raw, to.wildcards, from.raw, from.wildcards)
	}
	refs := make([]int, len(from.refs))
	for index, ref := range from.refs {
		refs[index] = ref + offset
	}
	var builder strings.Builder
	wildcard := 0
	for _, seg := range to.segments {
		if seg.wildcard {
			if wildcard >= len(refs) {
				return "", errAt(CodeAmbiguousShape, "target %q has more [] than source %q", to.raw, from.raw)
			}
			builder.WriteString("[&")
			builder.WriteString(strconv.Itoa(refs[wildcard]))
			builder.WriteString("]")
			wildcard++
			continue
		}
		if builder.Len() > 0 {
			builder.WriteByte('.')
		}
		builder.WriteString(seg.key)
	}
	if from.wildcards > 0 && to.wildcards == 0 {
		builder.WriteString("[]")
	}
	return builder.String(), nil
}

// writerOffset is the wildcard reference shift for a source path that has a
// stock lookup expansion; an ordinary writer at that source sits one level
// below the source node.
func (r *recognizer) writerOffset(from string) int {
	if r.stockSources[from] {
		return 1
	}
	return 0
}

func (r *recognizer) producersForTarget(target string) []*ruleCandidate {
	var found []*ruleCandidate
	for _, producer := range r.producers {
		if producer.kind == "producer" && !producer.matched && producer.to == target {
			found = append(found, producer)
		}
	}
	return found
}

// parseModifyStep reads the modify-overwrite-beta step and turns every
// expression into a function rule candidate.
func (r *recognizer) parseModifyStep() {
	step := r.layout.modifyStep
	if step < 0 {
		return
	}
	object, ok := r.steps[step].spec.(*doc.Object)
	if !ok {
		r.reject(step, stepPath(step, "spec"), CodeAmbiguousShape, "the modify step spec must be an object of target paths")
		r.modifyCheckable = false
		return
	}
	if object.Len() == 0 {
		r.reject(step, stepPath(step, "spec"), CodeAmbiguousShape, "the modify step spec has no expressions")
		r.modifyCheckable = false
		return
	}
	r.expectedChecks = make(map[string]bool)
	r.parseModifyNode(object, nil, step, stepPath(step, "spec"))
}

func (r *recognizer) parseModifyNode(object *doc.Object, tokens []string, step int, path string) *artifact {
	if object.Len() == 0 {
		r.reject(step, path, CodeAmbiguousShape, "a modify node has no members")
		r.modifyCheckable = false
		return nil
	}
	var first, previous *artifact
	keys := object.Keys()
	for index, rawKey := range keys {
		value, _ := object.Get(rawKey)
		childPath := jsonPathMember(path, rawKey)
		decoded, wildcard, check, ok := decodeModifyKey(rawKey)
		if !ok {
			r.reject(step, childPath, CodeUnsupportedPath, fmt.Sprintf("modify key %q is not a table path segment", rawKey))
			r.modifyCheckable = false
			continue
		}
		if wildcard && index != len(keys)-1 {
			r.reject(step, childPath, CodeAmbiguousShape, "a modify wildcard must be the last member of its node")
			r.modifyCheckable = false
		}
		next := appendToken(tokens, decoded)
		r.observedChecks[strings.Join(next, ".")] = check
		var child *artifact
		switch typed := value.(type) {
		case *doc.Object:
			child = r.parseModifyNode(typed, next, step, childPath)
		case string:
			child = r.parseModifyLeaf(typed, next, step, childPath)
		default:
			r.reject(step, childPath, CodeAmbiguousShape, "a modify leaf must be a function expression string")
			r.modifyCheckable = false
		}
		if child == nil {
			continue
		}
		if previous != nil {
			r.addEdge(previous, child)
		}
		if first == nil {
			first = child
		}
		previous = child
	}
	return first
}

func (r *recognizer) parseModifyLeaf(text string, tokens []string, step int, path string) *artifact {
	toPath, err := modifyTokensPath(tokens)
	if err != nil {
		r.rejectErr(step, path, err)
		r.modifyCheckable = false
		return nil
	}
	expr, err := parseExpression(text, toPath)
	if err != nil {
		r.rejectErr(step, path, err)
		r.modifyCheckable = false
		return nil
	}
	if expr.runtime {
		r.reject(step, path, CodeLookupRuntime,
			"the expression calls the runtime lookup function; its lookup entries are not present in the spec")
		r.consumeRuntimeLookup(expr, toPath, step, path)
		r.modifyCheckable = false
		return nil
	}
	if !modifier.HasFunction(expr.fn) {
		r.reject(step, path, CodeUnsupportedExpression, fmt.Sprintf("function %q is not a registered modifier function", expr.fn))
		r.modifyCheckable = false
		return nil
	}
	artifact := r.newArtifact(step, path)
	switch {
	case expr.shorthand:
		producers := r.producersForTarget(toPath.raw)
		if len(producers) != 1 {
			r.reject(step, path, CodeAmbiguousShape,
				fmt.Sprintf("shorthand function at %q matches %d shift producer writers; it needs exactly one", toPath.raw, len(producers)))
			r.modifyCheckable = false
			return nil
		}
		producer := producers[0]
		from, err := parseRawPath(producer.from)
		if err != nil {
			r.rejectErr(step, path, err)
			r.modifyCheckable = false
			return nil
		}
		expected, err := formatProducerRHS(toPath, from, r.writerOffset(from.raw))
		if err != nil {
			r.rejectErr(step, path, err)
			r.modifyCheckable = false
			return nil
		}
		if producer.writer != expected {
			r.reject(step, path, CodeAmbiguousShape,
				fmt.Sprintf("shift producer %q from %q does not match the writer %q for shorthand function %q", producer.writer, producer.from, expected, expr.fn))
			r.modifyCheckable = false
			return nil
		}
		producer.kind = "function"
		producer.fn = expr.fn
		producer.hasArgs = false
		producer.matched = true
		r.hasFunction = true
		r.addConstruct(step, true)
		r.bind(artifact, producer)
		r.noteExpectedChecks(tokens, true)
		return artifact
	case expr.hasArgs:
		args := make([]candidateArg, 0, len(expr.arguments))
		var seedFrom tablePath
		seedFound := false
		for index, arg := range expr.arguments {
			if !arg.isSource {
				args = append(args, candidateArg{isSource: false, value: arg.value})
				continue
			}
			if arg.argIndex != index {
				r.reject(step, path, CodeAmbiguousShape,
					fmt.Sprintf("source argument at position %d reads temporary argument %d", index, arg.argIndex))
				r.modifyCheckable = false
				return nil
			}
			stash := r.stashes[stashKey{rule: arg.rule, arg: arg.argIndex}]
			if stash == nil || stash.consumed {
				r.reject(step, path, CodeAmbiguousShape,
					fmt.Sprintf("expression reads the temporary stash of rule %d argument %d that the shift step does not provide", arg.rule, arg.argIndex))
				r.modifyCheckable = false
				return nil
			}
			class, err := classifyArgument(stash.from, toPath)
			if err != nil {
				r.rejectErr(step, path, err)
				r.modifyCheckable = false
				return nil
			}
			expectedWriter := stashWriterPath(r.tempKey, arg.rule, arg.argIndex, stash.from, class, r.writerOffset(stash.from.raw))
			if expectedWriter != stash.writer {
				r.reject(stash.step, stash.path, CodeAmbiguousShape,
					fmt.Sprintf("stash writer %q does not match the generated writer %q", stash.writer, expectedWriter))
				r.modifyCheckable = false
				return nil
			}
			expectedRead := readWriterPath(r.tempKey, arg.rule, arg.argIndex, toPath, class)
			if expectedRead != arg.readPath {
				r.reject(step, path, CodeAmbiguousShape,
					fmt.Sprintf("source argument %q does not match the generated read path %q", arg.readPath, expectedRead))
				r.modifyCheckable = false
				return nil
			}
			stash.consumed = true
			if !seedFound && (toPath.wildcards == 0 || class == classAligned) {
				seedFrom = stash.from
				seedFound = true
			}
			args = append(args, candidateArg{isSource: true, from: stash.from.raw})
		}
		var candidate *ruleCandidate
		if expr.sourceCount > 0 {
			producers := r.producersForTarget(toPath.raw)
			if len(producers) != 1 {
				r.reject(step, path, CodeAmbiguousShape,
					fmt.Sprintf("function at %q matches %d shift producer writers; it needs exactly one", toPath.raw, len(producers)))
				r.modifyCheckable = false
				return nil
			}
			if !seedFound {
				r.reject(step, path, CodeAmbiguousShape,
					fmt.Sprintf("target %q has array wildcards but no aligned source argument seeds it", toPath.raw))
				r.modifyCheckable = false
				return nil
			}
			expected, err := formatProducerRHS(toPath, seedFrom, r.writerOffset(seedFrom.raw))
			if err != nil {
				r.rejectErr(step, path, err)
				r.modifyCheckable = false
				return nil
			}
			producer := producers[0]
			if producer.from != seedFrom.raw || producer.writer != expected {
				r.reject(step, path, CodeAmbiguousShape,
					fmt.Sprintf("shift producer %q from %q does not match the seed writer %q from %q", producer.writer, producer.from, expected, seedFrom.raw))
				r.modifyCheckable = false
				return nil
			}
			producer.kind = "function"
			producer.fn = expr.fn
			producer.hasArgs = true
			producer.args = args
			producer.to = toPath.raw
			producer.from = ""
			producer.matched = true
			r.registerRuleRef(expr.rule, producer, step, path)
			candidate = producer
		} else {
			if toPath.wildcards > 0 {
				r.reject(step, path, CodeAmbiguousShape,
					fmt.Sprintf("constant-only function target %q cannot contain array wildcards", toPath.raw))
				r.modifyCheckable = false
				return nil
			}
			if producers := r.producersForTarget(toPath.raw); len(producers) > 0 {
				r.reject(step, path, CodeAmbiguousShape,
					fmt.Sprintf("constant-only function target %q is also written by a shift producer", toPath.raw))
				r.modifyCheckable = false
				return nil
			}
			candidate = r.newCandidate("function", step, path)
			candidate.to = toPath.raw
			candidate.fn = expr.fn
			candidate.hasArgs = true
			candidate.args = args
			candidate.matched = true
			r.constOnlyFunctions++
		}
		r.hasFunction = true
		r.addConstruct(step, true)
		r.bind(artifact, candidate)
		r.noteExpectedChecks(tokens, expr.sourceCount > 0)
		return artifact
	}
	r.reject(step, path, CodeUnsupportedExpression, fmt.Sprintf("expression %q cannot be lifted", text))
	r.modifyCheckable = false
	return nil
}

// noteExpectedChecks records the check marker the compiler emits on every node
// along a modify target path.
func (r *recognizer) noteExpectedChecks(tokens []string, needsCheck bool) {
	if r.expectedChecks == nil {
		return
	}
	for index := 1; index <= len(tokens); index++ {
		key := strings.Join(tokens[:index], ".")
		if existing, ok := r.expectedChecks[key]; ok {
			r.expectedChecks[key] = existing && needsCheck
		} else {
			r.expectedChecks[key] = needsCheck
		}
	}
}

// consumeRuntimeLookup marks the runtime lookup stash and placeholder resolved
// so a rejected runtime lookup does not also report leftover temporary writers.
func (r *recognizer) consumeRuntimeLookup(expr *parsedExpr, to tablePath, step int, path string) {
	for _, arg := range expr.arguments {
		if !arg.isSource {
			continue
		}
		stash := r.stashes[stashKey{rule: arg.rule, arg: arg.argIndex}]
		if stash == nil {
			continue
		}
		stash.consumed = true
		r.validatePlaceholder(arg.rule, stash.from, to, 0, stash.step, stash.path)
	}
}

// parseDefaultStep reads the default step tree into default rule candidates.
func (r *recognizer) parseDefaultStep() {
	step := r.layout.defaultStep
	if step < 0 {
		return
	}
	object, ok := r.steps[step].spec.(*doc.Object)
	if !ok {
		r.reject(step, stepPath(step, "spec"), CodeAmbiguousShape, "the default step spec must be an object of target paths")
		return
	}
	if object.Len() == 0 {
		r.reject(step, stepPath(step, "spec"), CodeAmbiguousShape, "the default step spec has no leaves")
		return
	}
	r.parseDefaultNode(object, nil, step, stepPath(step, "spec"))
}

func (r *recognizer) parseDefaultNode(object *doc.Object, tokens []string, step int, path string) *artifact {
	if object.Len() == 0 {
		r.reject(step, path, CodeAmbiguousShape, "a default node has no members")
		return nil
	}
	var first, previous *artifact
	for _, key := range object.Keys() {
		value, _ := object.Get(key)
		childPath := jsonPathMember(path, key)
		if !validPathKey(key) {
			r.reject(step, childPath, CodeUnsupportedPath, fmt.Sprintf("default key %q is not a table path segment", key))
			continue
		}
		next := appendToken(tokens, key)
		child := (*artifact)(nil)
		switch typed := value.(type) {
		case *doc.Object:
			child = r.parseDefaultNode(typed, next, step, childPath)
		case string, bool, json.Number:
			target, err := shiftTokensPath(next)
			if err != nil {
				r.rejectErr(step, childPath, err)
				continue
			}
			artifact := r.newArtifact(step, childPath)
			candidate := r.newCandidate("default", step, childPath)
			candidate.to = target.raw
			candidate.defaultValue = typed
			r.bind(artifact, candidate)
			r.hasDefault = true
			r.addConstruct(step, true)
			child = artifact
		default:
			r.reject(step, childPath, CodeAmbiguousShape, "a default leaf must be a string, number or boolean")
		}
		if child == nil {
			continue
		}
		if previous != nil {
			r.addEdge(previous, child)
		}
		if first == nil {
			first = child
		}
		previous = child
	}
	return first
}

// checkNeedsObject checks that the empty default step exists exactly when a
// constant-only function rule needs it.
func (r *recognizer) checkNeedsObject() {
	observed := r.layout.needsObjectStep >= 0
	needed := r.constOnlyFunctions > 0
	if observed == needed {
		return
	}
	if observed {
		r.reject(r.layout.needsObjectStep, stepPath(r.layout.needsObjectStep, "spec"), CodeAmbiguousShape,
			"an empty default step appears without a constant-only function rule")
		return
	}
	r.reject(r.layout.modifyStep, stepPath(r.layout.modifyStep, "spec"), CodeAmbiguousShape,
		fmt.Sprintf("%d constant-only function rule(s) need an empty default step before the modify step", r.constOnlyFunctions))
}

// checkLeftovers rejects temporary writers no modify expression consumed and
// turns every unmatched shift producer into a copy rule.
func (r *recognizer) checkLeftovers() {
	stashes := make([]*stashRecord, 0, len(r.stashes))
	for _, record := range r.stashes {
		stashes = append(stashes, record)
	}
	sort.Slice(stashes, func(i, j int) bool { return stashes[i].seq < stashes[j].seq })
	for _, record := range stashes {
		if !record.consumed {
			r.reject(record.step, record.path, CodeAmbiguousShape,
				fmt.Sprintf("temporary stash %q is not read by any modify expression", record.writer))
		}
	}
	placeholders := make([]*placeholderRecord, 0, len(r.placeholders))
	for _, record := range r.placeholders {
		placeholders = append(placeholders, record)
	}
	sort.Slice(placeholders, func(i, j int) bool { return placeholders[i].seq < placeholders[j].seq })
	for _, record := range placeholders {
		if !record.resolved {
			r.reject(record.step, record.path, CodeAmbiguousShape,
				fmt.Sprintf("placeholder writer %q does not belong to any recovered lookup rule", record.writer))
		}
	}
	for _, candidate := range r.producers {
		if candidate.kind == "producer" && !candidate.matched {
			candidate.kind = "copy"
			r.hasCopy = true
		}
	}
}

// validateRemove checks that the remove step deletes exactly the temporary
// holders and temporary root the recovered rules create.
func (r *recognizer) validateRemove() {
	step := r.layout.removeStep
	if step < 0 {
		if r.usedTemp {
			targetStep := r.layout.mainShiftStep
			if targetStep < 0 {
				targetStep = 0
			}
			r.reject(targetStep, stepPath(targetStep, "spec"), CodeRemoveStep,
				"the spec writes temporary members but has no remove step to clean them up")
		}
		return
	}
	expected := make(map[string]int)
	addExpected := func(tokens []string) {
		expected[strings.Join(tokens, "\x00")]++
	}
	for _, tokens := range r.expectedRemovals {
		addExpected(tokens)
	}
	if r.usedTemp && r.tempKeySet {
		addExpected([]string{r.tempKey})
	}
	for _, removal := range r.removals {
		key := strings.Join(removal.tokens, "\x00")
		if expected[key] > 0 {
			expected[key]--
			r.addConstruct(step, true)
			continue
		}
		r.reject(step, removal.path, CodeRemoveStep,
			fmt.Sprintf("the remove step deletes %q, which is not a temporary member generated by table compilation", strings.Join(removal.tokens, ".")))
	}
	for _, tokens := range r.expectedRemovals {
		key := strings.Join(tokens, "\x00")
		if expected[key] > 0 {
			expected[key]--
			r.reject(step, stepPath(step, "spec"), CodeRemoveStep,
				fmt.Sprintf("the remove step does not delete temporary holder %q", strings.Join(tokens, ".")))
		}
	}
	if r.usedTemp && r.tempKeySet {
		key := strings.Join([]string{r.tempKey}, "\x00")
		if expected[key] > 0 {
			expected[key]--
			r.reject(step, stepPath(step, "spec"), CodeRemoveStep,
				fmt.Sprintf("the remove step does not delete temporary root %q", r.tempKey))
		}
	}
}

// checkModifyChecks verifies that the check markers of the modify step match
// the flags the recovered function rules generate.
func (r *recognizer) checkModifyChecks() {
	step := r.layout.modifyStep
	if step < 0 || !r.modifyCheckable || len(r.stepRejections[step]) > 0 {
		return
	}
	observedKeys := make([]string, 0, len(r.observedChecks))
	for key := range r.observedChecks {
		observedKeys = append(observedKeys, key)
	}
	sort.Strings(observedKeys)
	for _, key := range observedKeys {
		observed := r.observedChecks[key]
		expected, ok := r.expectedChecks[key]
		if !ok {
			r.reject(step, stepPath(step, "spec"), CodeAmbiguousShape,
				fmt.Sprintf("modify path %q is not generated by any recovered function rule", key))
			return
		}
		if expected != observed {
			r.reject(step, stepPath(step, "spec"), CodeAmbiguousShape,
				fmt.Sprintf("modify path %q has check marker %t where the recovered rule requires %t", key, observed, expected))
			return
		}
	}
	expectedKeys := make([]string, 0, len(r.expectedChecks))
	for key := range r.expectedChecks {
		expectedKeys = append(expectedKeys, key)
	}
	sort.Strings(expectedKeys)
	for _, key := range expectedKeys {
		if _, ok := r.observedChecks[key]; !ok {
			r.reject(step, stepPath(step, "spec"), CodeAmbiguousShape,
				fmt.Sprintf("modify path %q is missing from the modify step", key))
			return
		}
	}
}

// artifactOwner returns the recovered rule an artifact belongs to. Stash and
// placeholder artifacts name their rule number instead of an owner, so the
// rule is resolved once the modify step or the dedupe resolution registered it.
func (r *recognizer) artifactOwner(artifact *artifact) *ruleCandidate {
	if artifact == nil {
		return nil
	}
	if artifact.owner != nil {
		return artifact.owner
	}
	if artifact.hasRuleRef {
		return r.ruleRefs[artifact.ruleRef]
	}
	return nil
}

// candidateBefore orders candidates by their first artifact position, then by
// id, so the topological sort is deterministic.
func candidateBefore(a, b *ruleCandidate) bool {
	if a.seq != b.seq {
		return a.seq < b.seq
	}
	return a.id < b.id
}

// orderedCandidates reconstructs the table rule order. The compiled spec
// exposes the relative order of rules through its member and writer order, so
// the artifact edges of every step become precedence constraints. A
// topological sort with document position as tie-break recovers a rule order
// that compiles to the same document order. A cycle means the spec is not a
// compiler-generated shape and is rejected as ambiguous.
func (r *recognizer) orderedCandidates() []*ruleCandidate {
	if len(r.rejections) > 0 {
		return nil
	}
	rules := make([]*ruleCandidate, 0, len(r.candidates))
	byID := make(map[int]*ruleCandidate, len(r.candidates))
	for _, candidate := range r.candidates {
		if candidate.kind == "producer" {
			continue
		}
		if candidate.seq < 0 {
			r.reject(candidate.step, candidate.path, CodeAmbiguousShape, "the recovered rule has no position in the spec")
			return nil
		}
		rules = append(rules, candidate)
		byID[candidate.id] = candidate
	}
	successors := make(map[int][]int, len(rules))
	indegree := make(map[int]int, len(rules))
	addConstraint := func(before, after *ruleCandidate) {
		if before == nil || after == nil || before == after {
			return
		}
		if byID[before.id] == nil || byID[after.id] == nil {
			return
		}
		for _, existing := range successors[before.id] {
			if existing == after.id {
				return
			}
		}
		successors[before.id] = append(successors[before.id], after.id)
		indegree[after.id]++
	}
	for _, edge := range r.orderEdges {
		before := r.artifactOwner(edge.before)
		after := r.artifactOwner(edge.after)
		if before == nil || after == nil {
			offender := edge.before
			if before != nil {
				offender = edge.after
			}
			r.reject(offender.step, offender.path, CodeAmbiguousShape, "a spec writer does not belong to any recovered rule")
			return nil
		}
		addConstraint(before, after)
	}
	for _, edge := range r.ruleEdges {
		before, after := byID[edge[0]], byID[edge[1]]
		if before == nil || after == nil {
			r.reject(0, "$", CodeAmbiguousShape, "a recovered ordering constraint names a rule that does not exist")
			return nil
		}
		addConstraint(before, after)
	}
	for _, edge := range r.pendingRuleEdges {
		before, after := r.ruleRefs[edge[0]], r.ruleRefs[edge[1]]
		if before == nil || after == nil {
			step := r.layout.gatherStep
			path := "$"
			if step >= 0 {
				path = stepPath(step, "spec")
			}
			r.reject(step, path, CodeAmbiguousShape, "a gather slot names a lookup rule the rest of the chain does not define")
			return nil
		}
		addConstraint(before, after)
	}
	ready := make([]*ruleCandidate, 0, len(rules))
	for _, candidate := range rules {
		if indegree[candidate.id] == 0 {
			ready = append(ready, candidate)
		}
	}
	ordered := make([]*ruleCandidate, 0, len(rules))
	for len(ready) > 0 {
		pick := 0
		for index := 1; index < len(ready); index++ {
			if candidateBefore(ready[index], ready[pick]) {
				pick = index
			}
		}
		current := ready[pick]
		ready = append(ready[:pick], ready[pick+1:]...)
		ordered = append(ordered, current)
		for _, next := range successors[current.id] {
			indegree[next]--
			if indegree[next] == 0 {
				ready = append(ready, byID[next])
			}
		}
	}
	if len(ordered) != len(rules) {
		placed := make(map[int]bool, len(ordered))
		for _, candidate := range ordered {
			placed[candidate.id] = true
		}
		var culprit *ruleCandidate
		for _, candidate := range rules {
			if placed[candidate.id] {
				continue
			}
			if culprit == nil || candidateBefore(candidate, culprit) {
				culprit = candidate
			}
		}
		r.reject(culprit.step, culprit.path, CodeAmbiguousShape, "the recovered rules have cyclic ordering constraints")
		return nil
	}
	return ordered
}

// buildCandidate builds the mapping table for the ordered rules and checks it
// with mapping.Compile. A rebuilt table that does not compile is rejected as
// invalid-candidate, because a candidate table must express every recovered
// rule through the mapping table language.
func (r *recognizer) buildCandidate(ordered []*ruleCandidate) any {
	if len(ordered) == 0 {
		r.reject(0, "$", CodeInvalidCandidate, "the spec produces no mapping rules")
		return nil
	}
	lookups := doc.NewObject()
	lookupNames := make(map[int]string)
	nextLookup := 0
	lookupNameFor := func(candidate *ruleCandidate) string {
		if candidate.dedupeGroup >= 0 {
			if name, ok := lookupNames[candidate.dedupeGroup]; ok {
				return name
			}
		}
		nextLookup++
		name := "lookup" + strconv.Itoa(nextLookup)
		if candidate.dedupeGroup >= 0 {
			lookupNames[candidate.dedupeGroup] = name
		}
		return name
	}
	rules := doc.NewArray()
	for _, candidate := range ordered {
		rule := doc.NewObject()
		switch candidate.kind {
		case "copy":
			rule.Set("from", candidate.from)
			rule.Set("to", candidate.to)
		case "drop":
			rule.Set("from", candidate.from)
			rule.Set("drop", true)
		case "default":
			rule.Set("to", candidate.to)
			rule.Set("default", candidate.defaultValue)
		case "function":
			if candidate.hasArgs {
				rule.Set("to", candidate.to)
				rule.Set("fn", candidate.fn)
				args := doc.NewArray()
				for _, arg := range candidate.args {
					entry := doc.NewObject()
					if arg.isSource {
						entry.Set("from", arg.from)
					} else {
						entry.Set("value", arg.value)
					}
					args.Append(entry)
				}
				rule.Set("args", args)
			} else {
				rule.Set("from", candidate.from)
				rule.Set("to", candidate.to)
				rule.Set("fn", candidate.fn)
			}
		case "lookup":
			name := lookupNameFor(candidate)
			if _, exists := lookups.Get(name); !exists {
				definition := doc.NewObject()
				entries := doc.NewObject()
				for _, pair := range candidate.entries {
					entries.Set(pair.key, pair.value)
				}
				definition.Set("entries", entries)
				lookups.Set(name, definition)
			}
			rule.Set("from", candidate.from)
			rule.Set("to", candidate.to)
			rule.Set("lookup", name)
			rule.Set("unknown", candidate.unknown)
			if candidate.unknown == "default" {
				rule.Set("default", candidate.defaultValue)
			}
		default:
			r.reject(candidate.step, candidate.path, CodeAmbiguousShape,
				fmt.Sprintf("recovered rule kind %q cannot be written as a mapping rule", candidate.kind))
			return nil
		}
		rules.Append(rule)
	}
	table := doc.NewObject()
	if r.hasLookup || r.layout.dedupe {
		table.Set("mode", "stock")
	}
	if r.layout.dedupe {
		table.Set("dedupe", true)
	}
	if lookups.Len() > 0 {
		table.Set("lookups", lookups)
	}
	table.Set("rules", rules)
	if _, err := mapping.Compile(table); err != nil {
		r.reject(0, "$", CodeInvalidCandidate,
			fmt.Sprintf("the reconstructed mapping table did not compile: %v", err))
		return nil
	}
	return table
}

// recoverMetadata lists the facts a proposal recovers and the facts the
// mapping table language cannot carry. The lists state facts about the spec
// and the table language, never guesses about the author's intent.
func (r *recognizer) recoverMetadata() Metadata {
	recoverable := make([]string, 0, 8)
	if r.hasCopy {
		recoverable = append(recoverable, "copy rules: source and target paths")
	}
	if r.hasDrop {
		recoverable = append(recoverable, "drop rules from null shift writers")
	}
	if r.hasDefault {
		recoverable = append(recoverable, "default rules: target paths and scalar default values")
	}
	if r.hasFunction {
		recoverable = append(recoverable, "function rules: function names, source arguments and scalar constants")
	}
	if r.hasLookup {
		recoverable = append(recoverable, "stock lookup rules: ordered entries, unknown policy and default value")
	}
	if r.hasDedupe {
		recoverable = append(recoverable, "shared lookup groups: rules that read one dictionary")
	}
	if r.hasCopy || r.hasFunction || r.hasLookup {
		recoverable = append(recoverable, "array wildcard alignment and aggregation shapes")
	}
	unrecoverable := []string{
		"lookup table names: the spec embeds expanded entries, so candidate names are synthesized",
		"table metadata (title, description and intent) is not part of the compiled spec",
		"template definitions and expand rules are not part of the compiled spec",
		"original rule indices, template provenance and rule comments are not part of the compiled spec",
	}
	if r.hasLegacyDispatch {
		unrecoverable = append(unrecoverable, "placeholder container seeding: "+placeholderContainerSeedingReason)
	}
	return Metadata{Recoverable: recoverable, Unrecoverable: unrecoverable}
}

// proposal assembles the report after recognition. The candidate is built only
// when no rejection was recorded and every recovered rule could be ordered; a
// rebuilt table that fails mapping.Compile adds an invalid-candidate rejection.
func (r *recognizer) proposal() *Proposal {
	var candidate any
	if ordered := r.orderedCandidates(); ordered != nil {
		candidate = r.buildCandidate(ordered)
	}
	if candidate == nil && len(r.rejections) == 0 {
		r.reject(0, "$", CodeAmbiguousShape, "the spec produced no recoverable mapping table")
	}
	steps := make([]StepReport, len(r.steps))
	for index := range r.steps {
		report := StepReport{
			Step:        index,
			Operation:   r.steps[index].operation,
			Status:      StatusLifted,
			Rules:       r.stepConstructs[index] + len(r.stepRejections[index]),
			MappedRules: r.stepMapped[index],
		}
		if len(r.stepRejections[index]) > 0 {
			report.Status = StatusRejected
			report.Rejections = append([]Rejection(nil), r.stepRejections[index]...)
		}
		steps[index] = report
	}
	all := append([]Rejection(nil), r.rejections...)
	sort.SliceStable(all, func(i, j int) bool { return all[i].Step < all[j].Step })
	proposal := &Proposal{
		SchemaVersion: SchemaVersion,
		Steps:         steps,
		Metadata:      r.recoverMetadata(),
	}
	if len(all) == 0 && candidate != nil {
		proposal.Liftable = true
		proposal.Candidate = candidate
		if r.hasLegacyDispatch {
			proposal.AdoptionBlock = &AdoptionBlock{
				Code:   BlockPlaceholderContainerSeeding,
				Reason: placeholderContainerSeedingReason,
			}
		}
	} else {
		proposal.Rejections = all
	}
	return proposal
}
