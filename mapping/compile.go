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
	writers []string
	dropped bool

	leafPath string
	leafRule int
	dropRule int
}

func (n *shiftNode) isLeaf() bool { return len(n.writers) > 0 || n.dropped }

// locate walks to the node of from, creating nodes on the way. A source path
// that would have to descend through an existing leaf is a conflict.
func (n *shiftNode) locate(from mappingPath, rule int) (*shiftNode, error) {
	node := n
	for _, seg := range from.segments {
		if node.isLeaf() {
			return nil, fmt.Errorf("rule %d: source %q is under rule %d's source %q; one source path cannot be both a value and an object",
				rule, from.raw, node.leafRule, node.leafPath)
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
func (t *shiftNode) addWriter(from mappingPath, rule int, writer string) error {
	node, err := t.locate(from, rule)
	if err != nil {
		return err
	}
	if node.dropped {
		return fmt.Errorf("rule %d: source %q is dropped by rule %d", rule, from.raw, node.dropRule)
	}
	if len(node.keys) > 0 {
		path, existingRule, _ := node.findLeaf()
		return fmt.Errorf("rule %d: source %q is a prefix of rule %d's source %q", rule, from.raw, existingRule, path)
	}
	if len(node.writers) == 0 {
		node.leafPath = from.raw
		node.leafRule = rule
	}
	node.writers = append(node.writers, writer)
	return nil
}

// addDrop records that the value matched at from is claimed and discarded.
func (t *shiftNode) addDrop(from mappingPath, rule int) error {
	node, err := t.locate(from, rule)
	if err != nil {
		return err
	}
	if node.dropped {
		return fmt.Errorf("rule %d: source %q is already dropped by rule %d", rule, from.raw, node.dropRule)
	}
	if len(node.writers) > 0 {
		return fmt.Errorf("rule %d: cannot drop source %q: rule %d maps it", rule, from.raw, node.leafRule)
	}
	if len(node.keys) > 0 {
		path, existingRule, _ := node.findLeaf()
		return fmt.Errorf("rule %d: source %q is a prefix of rule %d's source %q", rule, from.raw, existingRule, path)
	}
	node.dropped = true
	node.dropRule = rule
	node.leafPath = from.raw
	node.leafRule = rule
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
func (n *targetNode) addProduce(to mappingPath, rule int) error {
	node := n
	for _, seg := range to.segments {
		if existingPath, existingRule := node.leafPathRule(); existingPath != "" {
			return fmt.Errorf("rule %d: target %q is under rule %d's target %q; a target cannot be both a value and an object",
				rule, to.raw, existingRule, existingPath)
		}
		if seg.wildcard {
			if len(node.keys) > 0 {
				return fmt.Errorf("rule %d: target %q uses [] where another rule targets object member %q", rule, to.raw, node.keys[0])
			}
			if node.wildcard == nil {
				node.wildcard = &targetNode{children: make(map[string]*targetNode)}
			}
			node = node.wildcard
			continue
		}
		if node.wildcard != nil {
			return fmt.Errorf("rule %d: target %q uses object member %q where another rule targets []", rule, to.raw, seg.key)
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
		return fmt.Errorf("rule %d: target %q is already written by rule %d", rule, to.raw, node.produceRule)
	}
	if len(node.keys) > 0 || node.wildcard != nil {
		existingPath, existingRule, _ := node.findLeaf()
		return fmt.Errorf("rule %d: target %q is a prefix of rule %d's target %q", rule, to.raw, existingRule, existingPath)
	}
	node.produce = true
	node.produceRule = rule
	node.producePath = to.raw
	return nil
}

// addDefault records that rule fills the target path to with value when it is
// missing. A default may share a leaf with a producing rule, because it then
// fills in a leaf that was not produced, but it may not collide with any other
// shape.
func (n *targetNode) addDefault(to mappingPath, rule int, value any) error {
	node := n
	for _, seg := range to.segments {
		if existingPath, existingRule := node.leafPathRule(); existingPath != "" {
			return fmt.Errorf("rule %d: target %q is under rule %d's target %q; a target cannot be both a value and an object",
				rule, to.raw, existingRule, existingPath)
		}
		if node.wildcard != nil {
			return fmt.Errorf("rule %d: target %q uses object member %q where another rule targets []", rule, to.raw, seg.key)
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
		return fmt.Errorf("rule %d: target %q already has a default from rule %d", rule, to.raw, node.defaultRule)
	}
	if len(node.keys) > 0 || node.wildcard != nil {
		existingPath, existingRule, _ := node.findLeaf()
		return fmt.Errorf("rule %d: target %q is a prefix of rule %d's target %q", rule, to.raw, existingRule, existingPath)
	}
	node.hasDefault = true
	node.defaultRule = rule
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
}

// addFunction adds the target path of one function rule and its expression.
func (n *modifyNode) addFunction(rule mappingRule, expression string) {
	node := n
	for _, seg := range rule.to.segments {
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
		if !node.seen {
			node.seen = true
			node.checkValue = rule.needsCheck
		} else {
			node.checkValue = node.checkValue && rule.needsCheck
		}
	}
	node.isLeaf = true
	node.expression = expression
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

// compiler holds the trees being built for one table.
type compiler struct {
	shift    *shiftNode
	target   *targetNode
	modify   *modifyNode
	defaults *defaultNode
	tempKey  string
	usedTemp bool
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
// list.
func formatProducerRHS(to, from mappingPath) (string, error) {
	if to.wildcards > 0 && to.wildcards != from.wildcards {
		return "", fmt.Errorf("target %q has %d [] and source %q has %d", to.raw, to.wildcards, from.raw, from.wildcards)
	}
	refs := leafWildcardRefs(from)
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
func tempStashPath(tempKey string, rule, arg int, from mappingPath, class wildcardClass) string {
	path := tempBase(tempKey, rule, arg)
	switch class {
	case aligned:
		if from.wildcards > 0 {
			for _, ref := range leafWildcardRefs(from) {
				path += "[&" + strconv.Itoa(ref) + "]"
			}
		}
	case collect:
		// Always an array, so a list function sees a list even when one value
		// matched.
		path += "[]"
	}
	return path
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
		writer, err := formatProducerRHS(rule.to, rule.from)
		if err != nil {
			return "", fmt.Errorf("rule %d: %v", rule.index, err)
		}
		if err := c.shift.addWriter(rule.from, rule.index, writer); err != nil {
			return "", err
		}
		return "=" + rule.fn, nil
	}
	texts := make([]string, 0, len(rule.args))
	placeholder := false
	for argIndex, arg := range rule.args {
		if !arg.isSource {
			text, err := formatConstant(arg.value)
			if err != nil {
				return "", fmt.Errorf("rule %d: argument %d: %v", rule.index, argIndex, err)
			}
			texts = append(texts, text)
			continue
		}
		c.usedTemp = true
		stash := tempStashPath(c.tempKey, rule.index, argIndex, arg.from, arg.class)
		if err := c.shift.addWriter(arg.from, rule.index, stash); err != nil {
			return "", err
		}
		// The target is created by the shift step from one of the source
		// arguments, so that the modify step only has to overwrite a level
		// that is already there. The argument whose value seeds it is the
		// first one that fits the target's shape.
		if !placeholder && (rule.to.wildcards == 0 || arg.class == aligned) {
			writer, err := formatProducerRHS(rule.to, arg.from)
			if err != nil {
				return "", fmt.Errorf("rule %d: %v", rule.index, err)
			}
			if err := c.shift.addWriter(arg.from, rule.index, writer); err != nil {
				return "", err
			}
			placeholder = true
		}
		readPath := tempReadPath(c.tempKey, rule.index, argIndex, rule.to, arg.class)
		texts = append(texts, "@("+strconv.Itoa(len(rule.to.segments))+","+readPath+")")
	}
	return "=" + rule.fn + "(" + strings.Join(texts, ",") + ")", nil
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
	rules, err := parseTable(table)
	if err != nil {
		return nil, nil, fmt.Errorf("mapping: %w", err)
	}

	producing := 0
	reserved := make(map[string]bool)
	for _, rule := range rules {
		if rule.kind != ruleDrop {
			reserved[rule.to.segments[0].key] = true
		}
		switch rule.kind {
		case ruleCopy:
			producing++
		case ruleFunction:
			if rule.needsCheck {
				producing++
			}
		}
	}
	if producing == 0 {
		return nil, nil, fmt.Errorf("mapping: the table needs at least one rule that maps the input to an output: a copy, a function with \"from\", or a function with a source argument")
	}

	tempKey := "_golt_mapping"
	for reserved[tempKey] {
		tempKey += "_"
	}

	c := &compiler{
		shift:    &shiftNode{children: make(map[string]*shiftNode)},
		target:   &targetNode{children: make(map[string]*targetNode)},
		modify:   &modifyNode{children: make(map[string]*modifyNode)},
		defaults: &defaultNode{children: make(map[string]*defaultNode)},
		tempKey:  tempKey,
	}
	hasFunctions := false
	hasDefaults := false
	needsObject := false
	for _, rule := range rules {
		switch rule.kind {
		case ruleDrop:
			if err := c.shift.addDrop(rule.from, rule.index); err != nil {
				return nil, nil, fmt.Errorf("mapping: %w", err)
			}
		case ruleDefault:
			if err := c.target.addDefault(rule.to, rule.index, rule.defaultValue); err != nil {
				return nil, nil, fmt.Errorf("mapping: %w", err)
			}
			c.defaults.add(rule.to, rule.defaultValue)
			hasDefaults = true
		case ruleCopy:
			if err := c.target.addProduce(rule.to, rule.index); err != nil {
				return nil, nil, fmt.Errorf("mapping: %w", err)
			}
			writer, err := formatProducerRHS(rule.to, rule.from)
			if err != nil {
				return nil, nil, fmt.Errorf("mapping: rule %d: %v", rule.index, err)
			}
			if err := c.shift.addWriter(rule.from, rule.index, writer); err != nil {
				return nil, nil, fmt.Errorf("mapping: %w", err)
			}
		case ruleFunction:
			if err := c.target.addProduce(rule.to, rule.index); err != nil {
				return nil, nil, fmt.Errorf("mapping: %w", err)
			}
			expression, err := c.buildFunction(rule)
			if err != nil {
				return nil, nil, fmt.Errorf("mapping: %w", err)
			}
			c.modify.addFunction(rule, expression)
			hasFunctions = true
			if !rule.needsCheck {
				needsObject = true
			}
		}
	}

	steps := doc.NewArray()
	steps.Append(chainEntry("shift", c.shift.document()))
	if needsObject {
		// A function rule whose arguments are all constants has nothing in the
		// shift output to build its target from, so the modify step creates it.
		// When the shift step matched nothing its output is null, which the
		// modify step cannot walk, so an empty default step makes it an object
		// first.
		steps.Append(chainEntry("default", doc.NewObject()))
	}
	if hasFunctions {
		steps.Append(chainEntry("modify-overwrite-beta", c.modify.document()))
	}
	if hasDefaults {
		steps.Append(chainEntry("default", c.defaults.document()))
	}
	if c.usedTemp {
		remove := doc.NewObject()
		remove.Set(c.tempKey, "")
		steps.Append(chainEntry("remove", remove))
	}

	chain, err := golt.Chain(steps)
	if err != nil {
		return nil, nil, fmt.Errorf("mapping: generated spec could not be compiled: %w", err)
	}
	return steps, chain, nil
}
