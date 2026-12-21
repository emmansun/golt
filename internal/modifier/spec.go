package modifier

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/emmansun/golt/internal/doc"
	"github.com/emmansun/golt/internal/pathelement"
	"github.com/emmansun/golt/internal/trace"
)

// rootKey is the member a context lookup starts with, and the key the root of
// the spec is built from. The reference implementation wraps the context as
// {"root": context} and anchors every lookup on it, so "^name" resolves the same
// way here.
const rootKey = "root"

// optional is the reference implementation's Optional, which has three states:
// a value, a present null, and nothing at all. The difference decides whether a
// write happens, so a plain any cannot stand in for it.
type optional struct {
	present bool
	value   any
}

// absent is "there was nothing here".
func absent() optional { return optional{} }

// present is "there was something here", which may be null.
func present(value any) optional { return optional{present: true, value: value} }

// Mode is which writes a modifier allows.
type Mode int

const (
	// Overwritr writes whether or not the key or index exists.
	Overwritr Mode = iota
	// Defaultr writes only when the value is missing or null.
	Defaultr
	// Definr writes only when the key or index does not exist at all.
	Definr
)

// name is the operation name the reference implementation puts in its spec
// errors.
func (m Mode) name() string {
	switch m {
	case Defaultr:
		return "DEFAULTR"
	case Definr:
		return "DEFINER"
	}
	return "OVERWRITR"
}

// opPrefix turns the "+", "~" or "_" a spec key may start with into the mode it
// asks for. Such a prefix overrides the mode of the transform for that one key,
// which is how a single spec can both default and overwrite.
func opPrefix(text string) (Mode, bool) {
	switch text {
	case "+":
		return Overwritr, true
	case "~":
		return Defaultr, true
	case "_":
		return Definr, true
	}
	return Overwritr, false
}

// applicableObject reports whether this mode may write key of source.
func (m Mode) applicableObject(source *doc.Object, key string) bool {
	switch m {
	case Defaultr:
		value, _ := source.Get(key)
		return value == nil
	case Definr:
		_, exists := source.Get(key)
		return !exists
	}
	return true
}

// applicableArray reports whether this mode may write index of source. A list
// has to be told how long it was when the walk entered it, otherwise an index
// the spec padded on cannot be told from one the input really had, which is the
// whole difference between defining and defaulting.
func (m Mode) applicableArray(source *doc.Array, index, origSize int) bool {
	if index < 0 || origSize < 0 {
		return false
	}
	switch m {
	case Defaultr:
		value, _ := source.At(index)
		return value == nil
	case Definr:
		value, _ := source.At(index)
		return index >= origSize && value == nil
	}
	return true
}

// spec is one node of a modifier spec: a key to match against the input, and
// either a value to write or children to walk.
type spec interface {
	// pathElement is the parsed left hand side of this node.
	pathElement() pathelement.Matchable
	// checksValue reports whether the key ended in "?", which asks this node to
	// leave a missing value alone instead of writing one in. The node still
	// claims the key, so nothing else gets it.
	checksValue() bool
	// apply matches key and reports whether this node took it.
	apply(inputKey string, input optional, walked *pathelement.WalkedPath, context *doc.Object) bool
}

// base is what a leaf and a composite share: the key they match and the writes
// they allow.
type base struct {
	element    pathelement.Matchable
	mode       Mode
	checkValue bool
}

// newBase parses the left hand side of a spec node: an optional mode prefix, an
// optional trailing "?", and the path element.
func newBase(rawKey string, mode Mode) (base, error) {
	if rawKey == "" {
		return base{}, errors.New("empty spec key")
	}
	// The suffix is taken before the prefix is stripped, which is what the
	// reference implementation does; a one character key has no suffix at all.
	suffix := ""
	if len(rawKey) > 1 {
		suffix = rawKey[len(rawKey)-1:]
	}
	if override, ok := opPrefix(rawKey[:1]); ok {
		mode = override
		rawKey = rawKey[1:]
	}
	checkValue := false
	if suffix == "?" && !strings.HasSuffix(rawKey, "\\?") {
		checkValue = true
		rawKey = rawKey[:len(rawKey)-1]
	}

	element, err := pathelement.ParseMatchable(rawKey)
	if err != nil {
		return base{}, err
	}
	switch element.(type) {
	case pathelement.Star, pathelement.Literal, pathelement.Indexed:
	default:
		return base{}, fmt.Errorf("%s cannot have the key %q on the right hand side; it has to be a literal, a star or an explicit array index", mode.name(), rawKey)
	}
	return base{element: element, mode: mode, checkValue: checkValue}, nil
}

func (b *base) pathElement() pathelement.Matchable { return b.element }

func (b *base) checksValue() bool { return b.checkValue }

// leaf is a spec that writes one value, taken from the first of its right hand
// side entries that produces one.
type leaf struct {
	base
	evaluators []evaluator

	// path names the left hand side of the rule in the spec; ruleIndex is the
	// rule's slot in the trace table of the transformer.
	path      string
	ruleIndex int
}

// newLeaf compiles the right hand side of one key. A string is an expression, a
// non-empty array is a list of expressions tried in order, and anything else is
// written as it stands.
func newLeaf(rawKey string, rhs any, mode Mode, parentPath string, rules *[]string) (*leaf, error) {
	parsed, err := newBase(rawKey, mode)
	if err != nil {
		return nil, err
	}
	path := nodePath(parentPath, rawKey, parsed.element)
	rules_ := *rules
	index := len(rules_)
	*rules = append(rules_, path)
	node := &leaf{base: parsed, path: path, ruleIndex: index}

	if list, isList := rhs.(*doc.Array); isList && list.Len() > 0 {
		for _, item := range list.Items() {
			text, isString := item.(string)
			if !isString {
				node.evaluators = append(node.evaluators, literalEvaluator(item))
				continue
			}
			expression, err := newEvaluator(text)
			if err != nil {
				return nil, err
			}
			node.evaluators = append(node.evaluators, expression)
		}
		return node, nil
	}

	if text, isString := rhs.(string); isString {
		expression, err := newEvaluator(text)
		if err != nil {
			return nil, err
		}
		node.evaluators = append(node.evaluators, expression)
		return node, nil
	}

	// An empty array, an empty object, a number, a boolean or null: whatever
	// the spec says is the value.
	node.evaluators = append(node.evaluators, literalEvaluator(rhs))
	return node, nil
}

func (l *leaf) apply(inputKey string, input optional, walked *pathelement.WalkedPath, context *doc.Object) bool {
	thisLevel := l.element.Match(inputKey, walked)
	if thisLevel == nil {
		return false
	}
	// A trailing "?" only asks for the value to be there; the key is still
	// claimed, so a computed sibling does not get a second go at it.
	if !l.checkValue || input.present {
		l.applyElement(input, thisLevel, walked, context)
	}
	return true
}

// nodePath names a node of the spec by the path of its left hand side. The
// root node sits at the root of the spec rather than adding a segment of its
// own.
func nodePath(parentPath, rawKey string, element pathelement.Matchable) string {
	if parentPath == "" && rawKey == rootKey {
		return trace.Root
	}
	return trace.JoinSpecPath(parentPath, element.CanonicalForm())
}

func (l *leaf) applyElement(input optional, thisLevel *pathelement.MatchedElement, walked *pathelement.WalkedPath, context *doc.Object) {
	parent, found := walked.Last()
	if !found {
		return
	}
	walked.Add(input.value, thisLevel)

	recorder := walked.Recorder()
	path := ""
	if recorder != nil {
		path = walked.DocumentPath(2)
		recorder.Match(l.ruleIndex, path)
	}

	value := l.firstAvailable(input, walked, context)
	if value.present {
		if setData(parent.TreeRef, thisLevel, value.value, l.mode) && recorder != nil {
			recorder.Write(l.ruleIndex, "", path)
		}
	}

	walked.RemoveLast()
}

// firstAvailable is the first entry of the right hand side that produces a
// value. A list is a list of alternatives: "=toInteger" that cannot make an
// integer leaves the key to the literal that follows it.
func (l *leaf) firstAvailable(input optional, walked *pathelement.WalkedPath, context *doc.Object) optional {
	for _, expression := range l.evaluators {
		value := expression.evaluate(input, walked, context, l.ruleIndex)
		if value.present && writeable(value.value, walked) {
			return value
		}
	}
	return absent()
}

// writeable reports whether value can be stored in the level above the one just
// walked.
//
// A function result can contain the document itself. BaseFunction turns two or
// more arguments into the list of those arguments, so "=toLower(@2, 'x')" is a
// list whose first element is whatever "@2" resolved to, and at a shallow enough
// level that is the whole document; a leaf then writes the document into itself.
// The reference implementation builds that value too and only fails later, with a
// StackOverflowError when something tries to serialise it, so there is no output
// to match. Such a result is treated as no result — the way every other value a
// function cannot produce is treated — and the key keeps what it had. See
// semantics S21.
func writeable(value any, walked *pathelement.WalkedPath) bool {
	parent, found := walked.FromEnd(1)
	if !found {
		return true
	}
	return !doc.Contains(value, parent.TreeRef)
}

// setData writes value into parent, the level above the one that matched, and
// reports whether the write happened. A mode that does not allow the write
// leaves the document alone, which a trace reports as a match without a write.
//
// The reference implementation throws when the parent is neither an object nor
// an array. A spec that was built through a level always has one, so the case is
// treated as nothing to write rather than as a failure.
func setData(parent any, matched *pathelement.MatchedElement, value any, mode Mode) bool {
	switch container := parent.(type) {
	case *doc.Object:
		if mode.applicableObject(container, matched.Key()) {
			container.Set(matched.Key(), value)
			return true
		}
	case *doc.Array:
		origSize, isIndex := matched.OrigSize()
		if !isIndex {
			return false
		}
		index, err := strconv.Atoi(matched.Key())
		if err != nil {
			return false
		}
		if mode.applicableArray(container, index, origSize) {
			container.SetAt(index, value)
			return true
		}
	}
	return false
}

// composite is a spec whose right hand side is a map of children.
type composite struct {
	base

	// literalKeys are the children that address one member, in the order the
	// spec lists them. An array index sits here too: it addresses one element
	// of the list, which is the same thing seen from the other side.
	literalKeys []string
	literals    map[string]spec

	// computed are the children that have to be tried against a key. They are
	// kept in precedence order, not spec order.
	computed []spec

	// dataType is what the input has to be, and what to build when it is null.
	dataType dataType
	strategy strategy
}

// newComposite compiles one map of the spec, deciding as it goes what shape the
// input is allowed to have and how the children are applied to it.
func newComposite(rawKey string, specTree *doc.Object, mode Mode, parentPath string, rules *[]string) (*composite, error) {
	parsed, err := newBase(rawKey, mode)
	if err != nil {
		return nil, err
	}
	children, err := newChildren(specTree, mode, nodePath(parentPath, rawKey, parsed.element), rules)
	if err != nil {
		return nil, err
	}

	node := &composite{base: parsed, literals: make(map[string]spec, len(children))}

	// The widest index the spec names is how far the input list has to be
	// padded before its children are applied. A key that ends in "?" is left
	// out of that, because it refuses to create anything.
	maxExplicitIndex := -1
	confirmedMap, confirmedArray := -1, -1

	for position, child := range children {
		element := child.pathElement()
		switch typed := element.(type) {
		case pathelement.Literal:
			confirmedMap = position
			node.addLiteral(element.RawKey(), child)
		case pathelement.Indexed:
			confirmedArray = position
			if !typed.IsExplicitIndex() {
				return nil, fmt.Errorf("%s right hand side only supports an explicit array index, not %q", mode.name(), element.RawKey())
			}
			index, ok := typed.ExplicitIndex()
			if !ok {
				return nil, fmt.Errorf("bad explicit array index in %q", element.RawKey())
			}
			if !child.checksValue() && index > maxExplicitIndex {
				maxExplicitIndex = index
			}
			node.addLiteral(strconv.Itoa(index), child)
		default:
			// A star other than the lone "*" evaluates to a member name, so it
			// confirms an object; "*" itself fits either shape.
			if _, anyKey := element.(pathelement.AnyKey); !anyKey {
				confirmedMap = position
			}
			node.computed = append(node.computed, child)
		}

		if confirmedMap > -1 && confirmedArray > -1 {
			return nil, fmt.Errorf("%s right hand side cannot mix an array index and a map key: %s in %q conflicts with %s",
				mode.name(),
				children[confirmedMap].pathElement().CanonicalForm(),
				rawKey,
				children[confirmedArray].pathElement().CanonicalForm())
		}
	}

	node.dataType = determineDataType(confirmedArray, confirmedMap, maxExplicitIndex)
	sortComputed(node.computed)
	node.strategy = node.determineStrategy()
	return node, nil
}

// addLiteral records a child that addresses one key. Two children can name the
// same key (a "3" and a "[3]"), and then the second one wins, as it does in the
// map the reference implementation keeps them in.
func (c *composite) addLiteral(key string, child spec) {
	if _, exists := c.literals[key]; !exists {
		c.literalKeys = append(c.literalKeys, key)
	}
	c.literals[key] = child
}

func (c *composite) apply(inputKey string, input optional, walked *pathelement.WalkedPath, context *doc.Object) bool {
	thisLevel := c.element.Match(inputKey, walked)
	if thisLevel == nil {
		return false
	}
	if !c.checkValue || input.present {
		c.applyElement(inputKey, input, thisLevel, walked, context)
	}
	return true
}

func (c *composite) applyElement(inputKey string, input optional, thisLevel *pathelement.MatchedElement, walked *pathelement.WalkedPath, context *doc.Object) {
	value := input.value
	if !c.dataType.compatible(value) {
		// A spec that describes a list says nothing about an object that
		// happens to be there, and the document wins.
		return
	}

	if value == nil {
		// A missing level is filled in when the mode allows it, which is how a
		// modifier adds a whole subtree rather than just a leaf.
		created := c.create(inputKey, walked)
		if created == nil {
			return
		}
		value = created
		input = present(created)
	}

	if array, isArray := value.(*doc.Array); isArray {
		// An index can only be told from padding if the list remembers how long
		// it was when the walk entered it, so the level itself has to carry it.
		origin := array.Len()
		if list, isList := c.dataType.(*listType); isList {
			origin = list.expand(array)
		}
		thisLevel = pathelement.NewArrayMatched(thisLevel.Key(), origin)
	}

	walked.Add(value, thisLevel)
	c.strategy.process(c, input, walked, context)
	walked.RemoveLast()
}

// create writes the empty container this spec needs into the level above, when
// the mode allows that write, and returns it.
func (c *composite) create(inputKey string, walked *pathelement.WalkedPath) any {
	parent, found := walked.Last()
	if !found {
		return nil
	}
	origSize, isIndex := parent.Matched.OrigSize()
	if !isIndex {
		origSize = -1
	}
	index, err := strconv.Atoi(inputKey)
	if err != nil {
		index = -1
	}

	switch container := parent.TreeRef.(type) {
	case *doc.Object:
		if c.mode.applicableObject(container, inputKey) {
			value := c.dataType.newValue()
			container.Set(inputKey, value)
			return value
		}
	case *doc.Array:
		if c.mode.applicableArray(container, index, origSize) {
			value := c.dataType.newValue()
			container.SetAt(index, value)
			return value
		}
	}
	return nil
}

// dataType is what shape of input a composite walks, and what it builds when
// the input is null.
//
// The reference implementation derives it from the spec keys: indices mean a
// list, members mean an object, and a lone "*" means either, decided at runtime.
type dataType interface {
	// compatible reports whether input has the shape this spec can walk.
	compatible(input any) bool
	// newValue returns the empty container to write in place of a null input,
	// or nil when this kind of spec cannot create one.
	newValue() any
}

// listType is a spec that names array indices.
type listType struct {
	// maxIndex is the widest index the spec names without a "?".
	maxIndex int
}

func (t *listType) compatible(input any) bool {
	if input == nil {
		return true
	}
	_, isArray := input.(*doc.Array)
	return isArray
}

func (t *listType) newValue() any { return doc.NewArray() }

// expand pads the list out to the widest index the spec names, and returns the
// size it had on entry: the indices beyond that are the ones the spec created.
func (t *listType) expand(input *doc.Array) int {
	origin := input.Len()
	for input.Len() <= t.maxIndex {
		input.Append(nil)
	}
	return origin
}

// mapType is a spec that names object members.
type mapType struct{}

func (mapType) compatible(input any) bool {
	if input == nil {
		return true
	}
	_, isObject := input.(*doc.Object)
	return isObject
}

func (mapType) newValue() any { return doc.NewObject() }

// runtimeType is a spec that names neither indices nor members: it is a lone
// "*", so only the document can say what it walks.
type runtimeType struct{}

func (runtimeType) compatible(input any) bool { return input != nil }

// newValue is never reached: an incompatible null input is refused before
// anything is created.
func (runtimeType) newValue() any { return nil }

// determineDataType reads the shape of the spec from the children it confirmed.
func determineDataType(confirmedArray, confirmedMap, maxExplicitIndex int) dataType {
	switch {
	case confirmedArray > -1:
		return &listType{maxIndex: maxExplicitIndex}
	case confirmedMap > -1:
		return mapType{}
	}
	return runtimeType{}
}

// newChildren compiles one map of the spec into its children, having split the
// "|" keys and rejected two keys that mean the same thing.
func newChildren(specTree *doc.Object, mode Mode, parentPath string, rules *[]string) ([]spec, error) {
	children := make([]spec, 0, specTree.Len())
	seen := make(map[string]bool, specTree.Len())
	for _, rawLhs := range specTree.Keys() {
		rawRhs, _ := specTree.Get(rawLhs)
		for _, key := range splitOr(rawLhs) {
			child, err := newSpec(key, rawRhs, mode, parentPath, rules)
			if err != nil {
				return nil, err
			}
			canonical := child.pathElement().CanonicalForm()
			if seen[canonical] {
				return nil, errors.New("Duplicate canonical key found : " + canonical)
			}
			seen[canonical] = true
			children = append(children, child)
		}
	}
	return children, nil
}

// newSpec builds the spec for one key and its right hand side. Only a non-empty
// map becomes a composite: an empty one is a value to write.
func newSpec(key string, rhs any, mode Mode, parentPath string, rules *[]string) (spec, error) {
	if specTree, isMap := rhs.(*doc.Object); isMap && specTree.Len() > 0 {
		return newComposite(key, specTree, mode, parentPath, rules)
	}
	return newLeaf(key, rhs, mode, parentPath, rules)
}

// splitOr splits the "or" sugar "rating|Rating" into its keys. Trailing empty
// keys are dropped, as a split of a string always does.
func splitOr(key string) []string {
	parts := strings.Split(key, "|")
	for len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}

// sortComputed puts the more specific computed children first, so that the first
// one to match a key is also the one that deserves it. The sort is stable, so
// two children that tie keep the order of the spec.
func sortComputed(children []spec) {
	sort.SliceStable(children, func(i, j int) bool {
		left, right := children[i].pathElement(), children[j].pathElement()
		leftRank, rightRank := pathelement.Precedence(left), pathelement.Precedence(right)
		if leftRank != rightRank {
			return leftRank < rightRank
		}
		leftCanonical, rightCanonical := left.CanonicalForm(), right.CanonicalForm()
		if len(leftCanonical) != len(rightCanonical) {
			return len(leftCanonical) > len(rightCanonical)
		}
		return leftCanonical < rightCanonical
	})
}

// scalarText renders an input scalar as a key, which is what matching a scalar
// against a spec means.
func scalarText(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case json.Number:
		return typed.String()
	case bool:
		return strconv.FormatBool(typed)
	}
	return fmt.Sprint(value)
}
