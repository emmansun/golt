package mapping

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/doc"
)

// shiftNode is one node of the source tree the shift spec is built from. The
// tree is keyed by the source path of every rule: a node is either a leaf with
// the right hand side writers to run when the source matches, or a composite
// with children.
type shiftNode struct {
	keys     []string
	children map[string]*shiftNode

	// writers is the right hand side of this leaf: one entry per output path
	// the matched value goes to. An empty writers with dropped set is a drop
	// rule, whose right hand side is null so the shift claims the input and
	// writes nothing.
	writers      []string
	writerRules  []int
	writerTables []string
	dropped      bool

	// stock holds the literal expansion of the stock lookup rules that map
	// this source value. A node with a stock expansion is a leaf of the source
	// tree where the shift spec has a composite.
	stock *stockExpansion

	leafPath string
	leafRule int
	dropRule int
}

func (n *shiftNode) isLeaf() bool { return len(n.writers) > 0 || n.dropped || n.stock != nil }

// addStock records that a stock lookup rule maps the value matched at from.
func (t *shiftNode) addStock(from mappingPath, rule mappingRule) (*shiftNode, error) {
	node, err := t.locate(from, rule)
	if err != nil {
		return nil, err
	}
	if node.dropped {
		return nil, conflictError(rule, "rule %d: source %q is dropped by rule %d", rule.index, from.raw, node.dropRule)
	}
	if len(node.keys) > 0 {
		path, existingRule, _ := node.findLeaf()
		return nil, conflictError(rule, "rule %d: source %q is a prefix of rule %d's source %q", rule.index, from.raw, existingRule, path)
	}
	if node.stock == nil {
		node.stock = newStockExpansion(from.raw, rule)
	}
	if node.leafPath == "" {
		node.leafPath = from.raw
		node.leafRule = rule.index
	}
	return node, nil
}

// locate walks to the node of from, creating nodes on the way. A source path
// that would have to descend through an existing leaf is a conflict.
func (n *shiftNode) locate(from mappingPath, rule mappingRule) (*shiftNode, error) {
	node := n
	for _, seg := range from.segments {
		if node.isLeaf() {
			return nil, conflictError(rule, "rule %d: source %q is under rule %d's source %q; one source path cannot be both a value and an object",
				rule.index, from.raw, node.leafRule, node.leafPath)
		}
		key := seg.key
		if seg.wildcard {
			key = "*"
		}
		child := node.children[key]
		if child == nil {
			child = &shiftNode{children: make(map[string]*shiftNode)}
			node.keys = append(node.keys, key)
			node.children[key] = child
		}
		node = child
	}
	return node, nil
}

// findLeaf returns one leaf below this node, for error messages.
func (n *shiftNode) findLeaf() (string, int, bool) {
	if n.isLeaf() {
		return n.leafPath, n.leafRule, true
	}
	for _, key := range n.keys {
		if path, rule, ok := n.children[key].findLeaf(); ok {
			return path, rule, true
		}
	}
	return "", 0, false
}

// addWriter records that the value matched at from is also written to writer.
// table is the lookup table the rule reads, or empty when it reads none.
func (t *shiftNode) addWriter(from mappingPath, rule mappingRule, table, writer string) error {
	node, err := t.locate(from, rule)
	if err != nil {
		return err
	}
	if node.dropped {
		return conflictError(rule, "rule %d: source %q is dropped by rule %d", rule.index, from.raw, node.dropRule)
	}
	if len(node.keys) > 0 {
		path, existingRule, _ := node.findLeaf()
		return conflictError(rule, "rule %d: source %q is a prefix of rule %d's source %q", rule.index, from.raw, existingRule, path)
	}
	if len(node.writers) == 0 && node.stock == nil {
		node.leafPath = from.raw
		node.leafRule = rule.index
	}
	node.writers = append(node.writers, writer)
	node.writerRules = append(node.writerRules, rule.index)
	node.writerTables = append(node.writerTables, table)
	return nil
}

// addDrop records that the value matched at from is claimed and discarded.
func (t *shiftNode) addDrop(from mappingPath, rule mappingRule) error {
	node, err := t.locate(from, rule)
	if err != nil {
		return err
	}
	if node.dropped {
		return conflictError(rule, "rule %d: source %q is already dropped by rule %d", rule.index, from.raw, node.dropRule)
	}
	if len(node.writers) > 0 || node.stock != nil {
		return conflictError(rule, "rule %d: cannot drop source %q: rule %d maps it", rule.index, from.raw, node.leafRule)
	}
	if len(node.keys) > 0 {
		path, existingRule, _ := node.findLeaf()
		return conflictError(rule, "rule %d: source %q is a prefix of rule %d's source %q", rule.index, from.raw, existingRule, path)
	}
	node.dropped = true
	node.dropRule = rule.index
	node.leafPath = from.raw
	node.leafRule = rule.index
	return nil
}

// document builds the shift spec tree rooted at this node.
func (n *shiftNode) document() *doc.Object {
	object := doc.NewObject()
	for _, key := range n.keys {
		object.Set(key, n.children[key].documentValue())
	}
	return object
}

func (n *shiftNode) documentValue() any {
	if len(n.keys) > 0 {
		return n.document()
	}
	if n.stock != nil {
		return n.stock.document(n.writers)
	}
	switch len(n.writers) {
	case 0:
		// A drop rule: null claims the input and writes nothing.
		return nil
	case 1:
		return n.writers[0]
	}
	array := doc.NewArray()
	for _, writer := range n.writers {
		array.Append(writer)
	}
	return array
}

// stockValueWriters groups the shift writers of one table value. Two rules
// that map the same entry to the same value share one KeyData leaf, because
// two leaves with the same value would have the same canonical spec key.
type stockValueWriters struct {
	values  []string
	writers map[string][]string
}

func newStockValueWriters() *stockValueWriters {
	return &stockValueWriters{writers: make(map[string][]string)}
}

func (s *stockValueWriters) add(value, writer string) {
	if _, exists := s.writers[value]; !exists {
		s.values = append(s.values, value)
	}
	s.writers[value] = append(s.writers[value], writer)
}

// stockPlaceholder is one placeholder writer of a stock lookup rule. The
// marker is chosen when the expansion is finalized so that it cannot collide
// with an entry key of the same source node.
type stockPlaceholder struct {
	rule   int
	table  string
	writer string
	key    string
}

// stockExpansion is the literal shift tree of the stock lookup rules that map
// one source value. Each entry key becomes a literal child of the source
// node; unknown keep and default policies add a wildcard child after the
// literals. Both entry writes and fallback writes are two shift levels below
// the source node, and a placeholder write is one level below it.
type stockExpansion struct {
	source       string
	origin       mappingRule
	entryKeys    []string
	entries      map[string]*stockValueWriters
	fallback     bool
	keepWriters  []string
	defaults     *stockValueWriters
	placeholders []stockPlaceholder
	ordinaryKey  string

	// entryMeta, keepMeta and defaultMeta record which business rules and
	// tables each generated entry and fallback rule came from.
	entryMeta   map[string]map[string]*originBuilder
	keepMeta    *originBuilder
	defaultMeta map[string]*originBuilder
}

func newStockExpansion(source string, rule mappingRule) *stockExpansion {
	return &stockExpansion{
		source:      source,
		origin:      rule,
		entries:     make(map[string]*stockValueWriters),
		defaults:    newStockValueWriters(),
		entryMeta:   make(map[string]map[string]*originBuilder),
		defaultMeta: make(map[string]*originBuilder),
	}
}

func (s *stockExpansion) addEntry(key, value, writer string, rule int, table string) {
	item := s.entries[key]
	if item == nil {
		item = newStockValueWriters()
		s.entries[key] = item
		s.entryKeys = append(s.entryKeys, key)
	}
	item.add(value, writer)
	if s.entryMeta[key] == nil {
		s.entryMeta[key] = make(map[string]*originBuilder)
	}
	builder := s.entryMeta[key][value]
	if builder == nil {
		builder = newOriginBuilder(golt.OriginTableEntry)
		s.entryMeta[key][value] = builder
	}
	builder.addRule(rule)
	builder.addTable(table)
	builder.addTableEntry(table, key)
}

func (s *stockExpansion) addKeep(writer string, rule int, table string) {
	s.fallback = true
	s.keepWriters = append(s.keepWriters, writer)
	if s.keepMeta == nil {
		s.keepMeta = newOriginBuilder(golt.OriginTableFallback)
	}
	s.keepMeta.addRule(rule)
	s.keepMeta.addTable(table)
}

func (s *stockExpansion) addDefault(value, writer string, rule int, table string) {
	s.fallback = true
	s.defaults.add(value, writer)
	builder := s.defaultMeta[value]
	if builder == nil {
		builder = newOriginBuilder(golt.OriginTableFallback)
		s.defaultMeta[value] = builder
	}
	builder.addRule(rule)
	builder.addTable(table)
}

// escapeStockLiteralKey escapes every ASCII character of a literal entry key
// so shift reads it as a literal even when the key is a path symbol. Non-ASCII
// bytes are UTF-8 continuation bytes and path symbols are all ASCII.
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

// escapeStockHashValue escapes a constant written as #(...). Key parsing
// removes an escape before the closing parenthesis, so a backslash has to be
// doubled to survive. The characters that make the single key parser choose
// another path element (@, $, [, ], & and *) are escaped too, so the key is
// still inspected as a hash when a parser looks for them anywhere in the key.
// A vertical bar is rejected before expansion because the shift parser splits
// the left hand side key on it.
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

// stockLiteralCanonical is the canonical spec key of an escaped literal.
func stockLiteralCanonical(key string) string {
	return strings.ReplaceAll(key, ".", "\\.")
}

func stockWritersValue(writers []string) any {
	if len(writers) == 1 {
		return writers[0]
	}
	array := doc.NewArray()
	for _, writer := range writers {
		array.Append(writer)
	}
	return array
}

func (s *stockExpansion) document(ordinaryWriters []string) *doc.Object {
	object := doc.NewObject()
	if len(ordinaryWriters) > 0 {
		object.Set(s.ordinaryKey, stockWritersValue(ordinaryWriters))
	}
	for _, placeholder := range s.placeholders {
		object.Set(placeholder.key, placeholder.writer)
	}
	for _, key := range s.entryKeys {
		item := s.entries[key]
		entryObject := doc.NewObject()
		for _, value := range item.values {
			entryObject.Set("#("+escapeStockHashValue(value)+")", stockWritersValue(item.writers[value]))
		}
		object.Set(escapeStockLiteralKey(key), entryObject)
	}
	if s.fallback {
		fallback := doc.NewObject()
		if len(s.keepWriters) > 0 {
			fallback.Set("@(1)", stockWritersValue(s.keepWriters))
		}
		for _, value := range s.defaults.values {
			fallback.Set("#("+escapeStockHashValue(value)+")", stockWritersValue(s.defaults.writers[value]))
		}
		object.Set("*", fallback)
	}
	return object
}

// finalize chooses the special keys of a source node and refuses a combination
// of entry keys and special keys the shift spec cannot give distinct
// canonical forms.
func (s *stockExpansion) finalize(hasOrdinary bool) error {
	used := make(map[string]string, len(s.entryKeys)+len(s.placeholders)+2)
	for _, key := range s.entryKeys {
		used[stockLiteralCanonical(key)] = fmt.Sprintf("entry key %q", key)
	}
	if hasOrdinary {
		switch {
		case used["@"] == "":
			s.ordinaryKey = "@"
			used["@"] = "the ordinary writer"
		case used["@(0,)"] == "":
			s.ordinaryKey = "@(0)"
			used["@(0,)"] = "the ordinary writer"
		default:
			return conflictError(s.origin, "stock lookup at source %q cannot copy the source value beside entry keys \"@\" and \"@(0,)\"; use \"mode\": \"runtime\"", s.source)
		}
	}
	if s.fallback {
		if name, exists := used["*"]; exists {
			return conflictError(s.origin, "stock lookup at source %q cannot use %s beside the unknown fallback; use \"mode\": \"runtime\"", s.source, name)
		}
		used["*"] = "the unknown fallback"
	}
	for index := range s.placeholders {
		marker := "_golt_p" + strconv.Itoa(s.placeholders[index].rule)
		key := "#(" + marker + ")"
		for used[key] != "" {
			marker += "_"
			key = "#(" + marker + ")"
		}
		used[key] = "a placeholder"
		s.placeholders[index].key = key
	}
	return nil
}

func (n *shiftNode) finalizeStock() error {
	if n.stock != nil {
		if err := n.stock.finalize(len(n.writers) > 0); err != nil {
			return err
		}
	}
	for _, key := range n.keys {
		if err := n.children[key].finalizeStock(); err != nil {
			return err
		}
	}
	return nil
}

// targetNode is one node of the output shape, shared by every rule with a
// target. It is what rejects two rules that would write the same place, a
// target that is both a value and an object, and an object member beside an
// array wildcard.
type targetNode struct {
	keys     []string
	children map[string]*targetNode
	wildcard *targetNode

	produce     bool
	produceRule int
	producePath string

	hasDefault   bool
	defaultRule  int
	defaultPath  string
	defaultValue any
}

func (n *targetNode) leafPathRule() (string, int) {
	if n.produce {
		return n.producePath, n.produceRule
	}
	if n.hasDefault {
		return n.defaultPath, n.defaultRule
	}
	return "", 0
}

func (n *targetNode) findLeaf() (string, int, bool) {
	if path, rule := n.leafPathRule(); path != "" {
		return path, rule, true
	}
	for _, key := range n.keys {
		if path, rule, ok := n.children[key].findLeaf(); ok {
			return path, rule, true
		}
	}
	if n.wildcard != nil {
		return n.wildcard.findLeaf()
	}
	return "", 0, false
}

// addProduce records that rule writes the target path to.
func (n *targetNode) addProduce(to mappingPath, rule mappingRule) error {
	node := n
	for _, seg := range to.segments {
		if existingPath, existingRule := node.leafPathRule(); existingPath != "" {
			return conflictError(rule, "rule %d: target %q is under rule %d's target %q; a target cannot be both a value and an object",
				rule.index, to.raw, existingRule, existingPath)
		}
		if seg.wildcard {
			if len(node.keys) > 0 {
				return conflictError(rule, "rule %d: target %q uses [] where another rule targets object member %q", rule.index, to.raw, node.keys[0])
			}
			if node.wildcard == nil {
				node.wildcard = &targetNode{children: make(map[string]*targetNode)}
			}
			node = node.wildcard
			continue
		}
		if node.wildcard != nil {
			return conflictError(rule, "rule %d: target %q uses object member %q where another rule targets []", rule.index, to.raw, seg.key)
		}
		child := node.children[seg.key]
		if child == nil {
			child = &targetNode{children: make(map[string]*targetNode)}
			node.keys = append(node.keys, seg.key)
			node.children[seg.key] = child
		}
		node = child
	}
	if node.produce {
		return conflictError(rule, "rule %d: target %q is already written by rule %d", rule.index, to.raw, node.produceRule)
	}
	if len(node.keys) > 0 || node.wildcard != nil {
		existingPath, existingRule, _ := node.findLeaf()
		return conflictError(rule, "rule %d: target %q is a prefix of rule %d's target %q", rule.index, to.raw, existingRule, existingPath)
	}
	node.produce = true
	node.produceRule = rule.index
	node.producePath = to.raw
	return nil
}

// addDefault records that rule fills the target path to with value when it is
// missing. A default may share a leaf with a producing rule, because it then
// fills in a leaf that was not produced, but it may not collide with any other
// shape.
func (n *targetNode) addDefault(to mappingPath, rule mappingRule, value any) error {
	node := n
	for _, seg := range to.segments {
		if existingPath, existingRule := node.leafPathRule(); existingPath != "" {
			return conflictError(rule, "rule %d: target %q is under rule %d's target %q; a target cannot be both a value and an object",
				rule.index, to.raw, existingRule, existingPath)
		}
		if node.wildcard != nil {
			return conflictError(rule, "rule %d: target %q uses object member %q where another rule targets []", rule.index, to.raw, seg.key)
		}
		child := node.children[seg.key]
		if child == nil {
			child = &targetNode{children: make(map[string]*targetNode)}
			node.keys = append(node.keys, seg.key)
			node.children[seg.key] = child
		}
		node = child
	}
	if node.hasDefault {
		return conflictError(rule, "rule %d: target %q already has a default from rule %d", rule.index, to.raw, node.defaultRule)
	}
	if len(node.keys) > 0 || node.wildcard != nil {
		existingPath, existingRule, _ := node.findLeaf()
		return conflictError(rule, "rule %d: target %q is a prefix of rule %d's target %q", rule.index, to.raw, existingRule, existingPath)
	}
	node.hasDefault = true
	node.defaultRule = rule.index
	node.defaultPath = to.raw
	node.defaultValue = value
	return nil
}

// modifyNode is one node of the modify spec tree. Every node the target path
// of a function rule passes through has checkValue set to the conjunction of
// the needsCheck flags of the rules through it: a node only refuses to be
// created when everything below it is driven by the shift output.
type modifyNode struct {
	keys     []string
	children map[string]*modifyNode
	wildcard *modifyNode

	seen       bool
	checkValue bool
	isLeaf     bool
	expression string
	origin     *originBuilder
}

// addFunction adds the target path of one rule and its expression. Every
// ancestor checks that it was created by the shift step, while leafCheck says
// whether the leaf itself only applies when the shift placed something there.
// A lookup leaf is evaluated without that check so a found value can be written
// into an ancestor the shift created, while an unmatched lookup writes nothing
// because its function returns no value.
func (n *modifyNode) addFunction(rule mappingRule, expression string, leafCheck bool) {
	node := n
	last := len(rule.to.segments) - 1
	for position, seg := range rule.to.segments {
		if seg.wildcard {
			if node.wildcard == nil {
				node.wildcard = &modifyNode{children: make(map[string]*modifyNode)}
			}
			node = node.wildcard
		} else {
			child := node.children[seg.key]
			if child == nil {
				child = &modifyNode{children: make(map[string]*modifyNode)}
				node.keys = append(node.keys, seg.key)
				node.children[seg.key] = child
			}
			node = child
		}
		check := rule.needsCheck
		if position == last {
			check = leafCheck
		}
		if !node.seen {
			node.seen = true
			node.checkValue = check
		} else {
			node.checkValue = node.checkValue && check
		}
	}
	node.isLeaf = true
	node.expression = expression
	if node.origin == nil {
		node.origin = newOriginBuilder(golt.OriginRule)
	}
	node.origin.addRule(rule.index)
	if rule.kind == ruleLookup {
		node.origin.addTable(rule.lookupName)
	}
}

func (n *modifyNode) document() *doc.Object {
	object := doc.NewObject()
	for _, key := range n.keys {
		child := n.children[key]
		object.Set(modifyKey(key, child.checkValue), child.content())
	}
	if n.wildcard != nil {
		object.Set(modifyKey("*", n.wildcard.checkValue), n.wildcard.content())
	}
	return object
}

func (n *modifyNode) content() any {
	if n.isLeaf {
		return n.expression
	}
	return n.document()
}

// modifyKey renders one modify spec key. A leading "+", "~" or "_" would be
// read as a write mode prefix, so a literal beginning with one of them is
// escaped. The "?" suffix asks the modify step to skip a level that is not
// there instead of creating it.
func modifyKey(key string, checkValue bool) string {
	if key != "" && (key[0] == '+' || key[0] == '~' || key[0] == '_') {
		key = "\\" + key
	}
	if checkValue {
		key += "?"
	}
	return key
}

// defaultNode is one node of the default spec tree. Only default rules appear
// in it; producing rules contribute nothing here.
type defaultNode struct {
	keys     []string
	children map[string]*defaultNode
	isLeaf   bool
	value    any
}

func (n *defaultNode) add(to mappingPath, value any) {
	node := n
	for _, seg := range to.segments {
		child := node.children[seg.key]
		if child == nil {
			child = &defaultNode{children: make(map[string]*defaultNode)}
			node.keys = append(node.keys, seg.key)
			node.children[seg.key] = child
		}
		node = child
	}
	node.isLeaf = true
	node.value = value
}

func (n *defaultNode) document() *doc.Object {
	object := doc.NewObject()
	for _, key := range n.keys {
		child := n.children[key]
		if child.isLeaf {
			object.Set(key, child.value)
		} else {
			object.Set(key, child.document())
		}
	}
	return object
}

// removeNode is one node of the remove spec tree that deletes temporary
// members. A leaf removes its key; a composite walks into its children. The
// target tree already refuses a value and an object at the same path, so a node
// never has both.
type removeNode struct {
	keys     []string
	children map[string]*removeNode
	leaf     bool
}

func (n *removeNode) add(path []string) {
	node := n
	for _, key := range path {
		child := node.children[key]
		if child == nil {
			child = &removeNode{children: make(map[string]*removeNode)}
			node.keys = append(node.keys, key)
			node.children[key] = child
		}
		node = child
	}
	node.leaf = true
}

func (n *removeNode) document() *doc.Object {
	object := doc.NewObject()
	for _, key := range n.keys {
		child := n.children[key]
		if child.leaf {
			object.Set(key, "")
		} else {
			object.Set(key, child.document())
		}
	}
	return object
}

// compiler holds the trees being built for one table.
type compiler struct {
	shift    *shiftNode
	target   *targetNode
	modify   *modifyNode
	defaults *defaultNode
	removals *removeNode
	tempKey  string
	usedTemp bool

	// stockSources names the source paths that have a stock lookup expansion.
	// An ordinary writer sharing such a source is attached as a special child
	// one level below the source node, so its wildcard references shift by one.
	stockSources map[string]bool
}

func (c *compiler) writerOffset(from mappingPath) int {
	if c.stockSources[from.raw] {
		return 1
	}
	return 0
}

// leafWildcardRefs returns the "&" reference of every wildcard of path when
// path is the leaf of a shift rule or a modify rule. The reference counts the
// walked levels from the leaf: the leaf itself is 0, its parent is 1, and the
// wildcard at segment position p is len(segments)-1-p levels up.
func leafWildcardRefs(path mappingPath) []int {
	refs := make([]int, len(path.wildPositions))
	for index, position := range path.wildPositions {
		refs[index] = len(path.segments) - 1 - position
	}
	return refs
}

// formatProducerRHS renders the shift right hand side that writes the value
// read at from to the target path to. Each target wildcard takes the index the
// matching wildcard of from captured. When from walks an array and to does not,
// the path ends in an auto expanding array so the collected values are always a
// list. Offset is added to every wildcard reference: a stock lookup expansion
// writes one or two levels below the normal shift leaf.
func formatProducerRHS(to, from mappingPath, offset int) (string, error) {
	if to.wildcards > 0 && to.wildcards != from.wildcards {
		return "", fmt.Errorf("target %q has %d [] and source %q has %d", to.raw, to.wildcards, from.raw, from.wildcards)
	}
	refs := leafWildcardRefs(from)
	for index := range refs {
		refs[index] += offset
	}
	var builder strings.Builder
	wildcard := 0
	for _, seg := range to.segments {
		if seg.wildcard {
			if wildcard >= len(refs) {
				return "", fmt.Errorf("target %q has more [] than source %q", to.raw, from.raw)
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

// tempBase names the temp member one function argument is stashed in. The rule
// and argument index make every stash unique, and the leading key is chosen by
// the compiler not to collide with any output member.
func tempBase(tempKey string, rule, arg int) string {
	return tempKey + ".r" + strconv.Itoa(rule) + ".a" + strconv.Itoa(arg)
}

// tempStashPath is the path the shift step writes a source argument to.
func tempStashPath(tempKey string, rule, arg int, from mappingPath, class wildcardClass, offset int) string {
	path := tempBase(tempKey, rule, arg)
	switch class {
	case aligned:
		if from.wildcards > 0 {
			for _, ref := range leafWildcardRefs(from) {
				path += "[&" + strconv.Itoa(ref+offset) + "]"
			}
		}
	case collect:
		// Always an array, so a list function sees a list even when one value
		// matched.
		path += "[]"
	}
	return path
}

// placeholderPath builds the shift writer that creates the target's ancestors
// without writing the target leaf itself. A runtime lookup writes its result
// from the modify step, so seeding the leaf with the source value would leave
// that value behind when the unknown policy is drop. The placeholder lives
// under a temporary key inside the target's parent and is removed afterwards;
// for a top-level target no ancestor has to be created, so the placeholder can
// sit inside the root temporary member. The second result is the path the
// remove step walks, or nil when removing the root temporary member covers it.
func (c *compiler) placeholderPathAt(rule mappingRule, offset int) (string, []string, error) {
	parent := rule.to.segments[:len(rule.to.segments)-1]
	if len(parent) == 0 {
		return c.tempKey + ".p" + strconv.Itoa(rule.index), nil, nil
	}
	holder := c.tempKey + "_p" + strconv.Itoa(rule.index)
	refs := leafWildcardRefs(rule.from)
	for index := range refs {
		refs[index] += offset
	}
	var builder strings.Builder
	removal := make([]string, 0, len(parent)+1)
	wildcard := 0
	for _, seg := range parent {
		if seg.wildcard {
			if wildcard >= len(refs) {
				return "", nil, fmt.Errorf("target %q has more [] than source %q", rule.to.raw, rule.from.raw)
			}
			builder.WriteString("[&")
			builder.WriteString(strconv.Itoa(refs[wildcard]))
			builder.WriteString("]")
			wildcard++
			removal = append(removal, "*")
			continue
		}
		if builder.Len() > 0 {
			builder.WriteByte('.')
		}
		builder.WriteString(seg.key)
		removal = append(removal, seg.key)
	}
	builder.WriteByte('.')
	builder.WriteString(holder)
	removal = append(removal, holder)
	return builder.String(), removal, nil
}

// tempReadPath is the path the modify step reads a source argument from. The
// wildcard references count the levels of the modify leaf, which is what the
// "@(depth, path)" transposer resolves them against.
func tempReadPath(tempKey string, rule, arg int, to mappingPath, class wildcardClass) string {
	path := tempBase(tempKey, rule, arg)
	if class == aligned && to.wildcards > 0 {
		for _, ref := range leafWildcardRefs(to) {
			path += "[&" + strconv.Itoa(ref) + "]"
		}
	}
	return path
}

// formatConstant renders one constant function argument as the modifier
// expression literal it stands for.
func formatConstant(value any) (string, error) {
	switch typed := value.(type) {
	case nil:
		// An empty argument is null. A call whose only argument is null is
		// written "fn()", which the modifier parses as one null argument.
		return "", nil
	case string:
		if strings.ContainsRune(typed, '\'') {
			return "", fmt.Errorf("a string constant may not contain a single quote: %q", typed)
		}
		return "'" + typed + "'", nil
	case bool:
		if typed {
			return "true", nil
		}
		return "false", nil
	case json.Number:
		return string(typed), nil
	}
	return "", fmt.Errorf("unsupported constant %s", describeValue(value))
}

// buildFunction compiles one function rule into the shift stash writers and
// the modifier expression that calls the function.
func (c *compiler) buildFunction(rule mappingRule) (string, error) {
	if !rule.hasArgs {
		// "=fn" calls the function with the value being modified, which is the
		// source value the shift step placed at the target.
		writer, err := formatProducerRHS(rule.to, rule.from, c.writerOffset(rule.from))
		if err != nil {
			return "", ruleFailure(CodeInvalidRule, rule, err, "rule %d: %v", rule.index, err)
		}
		if err := c.shift.addWriter(rule.from, rule, "", writer); err != nil {
			return "", err
		}
		return "=" + rule.fn, nil
	}
	texts := make([]string, 0, len(rule.args))
	placeholder := false
	for argIndex, arg := range rule.args {
		argPath := jsonPathIndex(jsonPathMember(rule.sourcePath, "args"), argIndex)
		if !arg.isSource {
			text, err := formatConstant(arg.value)
			if err != nil {
				return "", ruleFailure(CodeInvalidRule, rule, err, "rule %d: argument %d: %v", rule.index, argIndex, err).atPath(jsonPathMember(argPath, "value"))
			}
			texts = append(texts, text)
			continue
		}
		c.usedTemp = true
		stash := tempStashPath(c.tempKey, rule.index, argIndex, arg.from, arg.class, c.writerOffset(arg.from))
		if err := c.shift.addWriter(arg.from, rule, "", stash); err != nil {
			return "", err
		}
		// The target is created by the shift step from one of the source
		// arguments, so that the modify step only has to overwrite a level
		// that is already there. The argument whose value seeds it is the
		// first one that fits the target's shape.
		if !placeholder && (rule.to.wildcards == 0 || arg.class == aligned) {
			writer, err := formatProducerRHS(rule.to, arg.from, c.writerOffset(arg.from))
			if err != nil {
				return "", ruleFailure(CodeInvalidRule, rule, err, "rule %d: %v", rule.index, err).atPath(jsonPathMember(argPath, "from"))
			}
			if err := c.shift.addWriter(arg.from, rule, "", writer); err != nil {
				return "", err
			}
			placeholder = true
		}
		readPath := tempReadPath(c.tempKey, rule.index, argIndex, rule.to, arg.class)
		texts = append(texts, "@("+strconv.Itoa(len(rule.to.segments))+","+readPath+")")
	}
	return "=" + rule.fn + "(" + strings.Join(texts, ",") + ")", nil
}

// expandStockLookup adds one stock lookup rule to the source tree at rule.from.
// Every entry key becomes a literal child writing its value one writer level
// below the source node, the placeholder child creates the target's ancestors,
// and the unknown policy adds a wildcard child after the literals.
func (c *compiler) expandStockLookup(rule mappingRule) error {
	node, err := c.shift.addStock(rule.from, rule)
	if err != nil {
		return err
	}
	writer, err := formatProducerRHS(rule.to, rule.from, 2)
	if err != nil {
		return ruleFailure(CodeInvalidRule, rule, err, "rule %d: %v", rule.index, err)
	}
	for _, key := range rule.lookup.order {
		node.stock.addEntry(key, rule.lookup.entries[key].(string), writer, rule.index, rule.lookupName)
	}
	c.usedTemp = true
	placeholder, removal, err := c.placeholderPathAt(rule, 1)
	if err != nil {
		return ruleFailure(CodeInvalidRule, rule, err, "rule %d: %v", rule.index, err)
	}
	node.stock.placeholders = append(node.stock.placeholders, stockPlaceholder{rule: rule.index, table: rule.lookupName, writer: placeholder})
	if len(removal) > 0 {
		c.removals.add(removal)
	}
	switch rule.unknown {
	case "keep":
		node.stock.addKeep(writer, rule.index, rule.lookupName)
	case "default":
		node.stock.addDefault(rule.lookupDefault.(string), writer, rule.index, rule.lookupName)
	}
	return nil
}

// expandDedupePlaceholder adds a lookup rule whose dictionary is shared in the
// dictionary step to the main shift. Only the placeholder child is emitted, so
// the main shift still creates the target containers when the source member is
// present, while the mapped value itself is written by the scatter rule.
func (c *compiler) expandDedupePlaceholder(rule mappingRule) error {
	node, err := c.shift.addStock(rule.from, rule)
	if err != nil {
		return err
	}
	c.usedTemp = true
	placeholder, removal, err := c.placeholderPathAt(rule, 1)
	if err != nil {
		return ruleFailure(CodeInvalidRule, rule, err, "rule %d: %v", rule.index, err)
	}
	node.stock.placeholders = append(node.stock.placeholders, stockPlaceholder{rule: rule.index, table: rule.lookupName, writer: placeholder})
	if len(removal) > 0 {
		c.removals.add(removal)
	}
	return nil
}

// chainEntry builds one step of the chainr spec.
func chainEntry(operation string, spec any) *doc.Object {
	entry := doc.NewObject()
	entry.Set("operation", operation)
	entry.Set("spec", spec)
	return entry
}

// build compiles table into the chainr spec and the chain it compiles to.
func build(table any) (*golt.Array, *golt.Chainr, error) {
	parsed, err := parseTable(table)
	if err != nil {
		return nil, nil, enrich(CodeInvalidTable, err, "mapping: %v", err)
	}
	rules := parsed.rules

	producing := 0
	reserved := make(map[string]bool)
	for _, rule := range rules {
		if rule.kind != ruleDrop {
			for _, seg := range rule.to.segments {
				if !seg.wildcard {
					reserved[seg.key] = true
				}
			}
		}
		switch rule.kind {
		case ruleCopy, ruleLookup:
			producing++
		case ruleFunction:
			if rule.needsCheck {
				producing++
			}
		}
	}
	if producing == 0 {
		return nil, nil, newError(CodeInvalidTable, "mapping: the table needs at least one rule that maps the input to an output: a copy, a lookup, a function with \"from\", or a function with a source argument").atPath("$.rules")
	}

	tempKey := "_golt_mapping"
	for conflictsWithTemporary(tempKey, reserved) {
		tempKey += "_"
	}

	plan := planDedupe(parsed)

	stockSources := make(map[string]bool)
	if parsed.mode == modeStock {
		for _, rule := range rules {
			if rule.kind == ruleLookup {
				stockSources[rule.from.raw] = true
			}
		}
	}
	c := &compiler{
		shift:        &shiftNode{children: make(map[string]*shiftNode)},
		target:       &targetNode{children: make(map[string]*targetNode)},
		modify:       &modifyNode{children: make(map[string]*modifyNode)},
		defaults:     &defaultNode{children: make(map[string]*defaultNode)},
		removals:     &removeNode{children: make(map[string]*removeNode)},
		tempKey:      tempKey,
		stockSources: stockSources,
	}
	lookupTargets := make(map[string]string)
	hasFunctions := false
	hasDefaults := false
	needsObject := false
	for _, rule := range rules {
		switch rule.kind {
		case ruleDrop:
			if err := c.shift.addDrop(rule.from, rule); err != nil {
				return nil, nil, enrich(CodeRuleConflict, err, "mapping: %v", err)
			}
		case ruleDefault:
			if err := c.target.addDefault(rule.to, rule, rule.defaultValue); err != nil {
				return nil, nil, enrich(CodeRuleConflict, err, "mapping: %v", err)
			}
			c.defaults.add(rule.to, rule.defaultValue)
			hasDefaults = true
		case ruleCopy:
			if err := c.target.addProduce(rule.to, rule); err != nil {
				return nil, nil, enrich(CodeRuleConflict, err, "mapping: %v", err)
			}
			writer, err := formatProducerRHS(rule.to, rule.from, c.writerOffset(rule.from))
			if err != nil {
				return nil, nil, ruleFailure(CodeInvalidRule, rule, err, "mapping: rule %d: %v", rule.index, err)
			}
			if err := c.shift.addWriter(rule.from, rule, "", writer); err != nil {
				return nil, nil, enrich(CodeRuleConflict, err, "mapping: %v", err)
			}
		case ruleFunction:
			if err := c.target.addProduce(rule.to, rule); err != nil {
				return nil, nil, enrich(CodeRuleConflict, err, "mapping: %v", err)
			}
			expression, err := c.buildFunction(rule)
			if err != nil {
				return nil, nil, enrich(CodeInvalidRule, err, "mapping: %v", err)
			}
			c.modify.addFunction(rule, expression, rule.needsCheck)
			hasFunctions = true
			if !rule.needsCheck {
				needsObject = true
			}
		case ruleLookup:
			if err := c.target.addProduce(rule.to, rule); err != nil {
				return nil, nil, enrich(CodeRuleConflict, err, "mapping: %v", err)
			}
			if parsed.mode == modeStock {
				if plan.active {
					if _, shared := plan.ruleGroup[rule.index]; shared {
						if err := c.expandDedupePlaceholder(rule); err != nil {
							return nil, nil, enrich(CodeRuleConflict, err, "mapping: %v", err)
						}
						break
					}
				}
				if err := c.expandStockLookup(rule); err != nil {
					return nil, nil, enrich(CodeRuleConflict, err, "mapping: %v", err)
				}
				break
			}
			c.usedTemp = true
			stash := tempStashPath(c.tempKey, rule.index, 0, rule.from, aligned, 0)
			if err := c.shift.addWriter(rule.from, rule, rule.lookupName, stash); err != nil {
				return nil, nil, enrich(CodeRuleConflict, err, "mapping: %v", err)
			}
			placeholder, removal, err := c.placeholderPathAt(rule, 0)
			if err != nil {
				return nil, nil, ruleFailure(CodeInvalidRule, rule, err, "mapping: rule %d: %v", rule.index, err)
			}
			if err := c.shift.addWriter(rule.from, rule, rule.lookupName, placeholder); err != nil {
				return nil, nil, enrich(CodeRuleConflict, err, "mapping: %v", err)
			}
			lookupTargets[mappingPathCanonical(rule.to.segments)] = rule.lookupName
			if len(removal) > 0 {
				c.removals.add(removal)
			}
			id := registerLookup(rule)
			readPath := tempReadPath(c.tempKey, rule.index, 0, rule.to, aligned)
			expression := "=" + LookupFunctionName + "('" + id + "',@(" + strconv.Itoa(len(rule.to.segments)) + "," + readPath + "))"
			c.modify.addFunction(rule, expression, false)
			hasFunctions = true
		}
	}

	if err := c.shift.finalizeStock(); err != nil {
		return nil, nil, enrich(CodeRuleConflict, err, "mapping: %v", err)
	}
	if c.usedTemp {
		c.removals.add([]string{tempKey})
	}

	var gather *gatherPlan
	if plan.active {
		gather = buildGather(plan, 0)
	}

	steps := doc.NewArray()
	nextStep := 0
	gatherStep := -1
	dictionaryStep := -1
	mainShiftStep := 0
	if plan.active {
		gatherStep = nextStep
		steps.Append(chainEntry("shift", gather.document))
		nextStep++
		dictionaryStep = nextStep
		steps.Append(chainEntry("shift", buildDictionaryDocument(plan)))
		nextStep++
		mainShiftStep = nextStep
		mainSpec := doc.NewObject()
		mainSpec.Set(dedupeInputKey, c.shift.document())
		mainSpec.Set(dedupeCodesKey, scatterCodeTargets(plan))
		steps.Append(chainEntry("shift", mainSpec))
		nextStep++
	} else {
		mainShiftStep = nextStep
		steps.Append(chainEntry("shift", c.shift.document()))
		nextStep++
	}
	if needsObject {
		// A function rule whose arguments are all constants has nothing in the
		// shift output to build its target from, so the modify step creates it.
		// When the shift step matched nothing its output is null, which the
		// modify step cannot walk, so an empty default step makes it an object
		// first.
		steps.Append(chainEntry("default", doc.NewObject()))
		nextStep++
	}
	modifyStep := -1
	if hasFunctions {
		modifyStep = nextStep
		steps.Append(chainEntry("modify-overwrite-beta", c.modify.document()))
		nextStep++
	}
	if hasDefaults {
		steps.Append(chainEntry("default", c.defaults.document()))
	}
	if len(c.removals.keys) > 0 {
		steps.Append(chainEntry("remove", c.removals.document()))
	}

	chain, err := golt.Chain(steps)
	if err != nil {
		return nil, nil, enrich(CodeInternal, err, "mapping: generated spec could not be compiled: %v", err)
	}
	layout := provenanceLayout{
		mainShiftStep: mainShiftStep,
		modifyStep:    modifyStep,
		lookupTargets: lookupTargets,
	}
	if plan.active {
		layout.dedupe = plan
		layout.gather = gather
		layout.gatherStep = gatherStep
		layout.dictionaryStep = dictionaryStep
	}
	chain.SetProvenance(c.buildProvenance(parsed, layout))
	return steps, chain, nil
}

// conflictsWithTemporary reports whether a candidate temporary member name
// could collide with an output key or prefix a generated placeholder key.
func conflictsWithTemporary(tempKey string, reserved map[string]bool) bool {
	for key := range reserved {
		if strings.HasPrefix(key, tempKey) {
			return true
		}
	}
	return false
}
