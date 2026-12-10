// Package cardinality forces the input to have the cardinality a spec declares.
//
// It is the only operation that walks the spec instead of the input, and the
// only one that rewrites in place: the reference implementation hands back the
// very object it was given. Where shift answers "where does this value go",
// cardinality answers "this key should be a list, or a single value", and
// leaves everything the spec does not mention untouched.
package cardinality

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"

	"github.com/emmansun/golt/internal/doc"
	"github.com/emmansun/golt/internal/pathelement"
)

// rootKey is the key the root of the spec is built from. It never reaches the
// input: the root only exists so that the spec tree has a parent to start at.
const rootKey = "root"

// relationship is the right hand side of a leaf: "ONE" or "MANY".
type relationship int

const (
	one relationship = iota + 1
	many
)

func parseRelationship(value any) (relationship, error) {
	if value != nil {
		switch text := scalarText(value); text {
		case "ONE":
			return one, nil
		case "MANY":
			return many, nil
		}
	}
	return 0, fmt.Errorf("Invalid Cardinality type :%s", scalarText(value))
}

// scalarText renders a right hand side the way Java's toString would, which is
// how the reference implementation recognises "ONE" and "MANY".
func scalarText(value any) string {
	switch typed := value.(type) {
	case nil:
		return "null"
	case string:
		return typed
	case json.Number:
		return typed.String()
	case bool:
		return strconv.FormatBool(typed)
	case *doc.Object:
		return fmt.Sprint(typed.Map())
	case *doc.Array:
		return fmt.Sprint(typed.Items())
	}
	return fmt.Sprint(value)
}

// spec is one line of the spec tree.
type spec interface {
	pathElement() pathelement.Matchable
	// apply reports whether this spec handled the key, so that no sibling has
	// to look at it. parent is the container the value lives in: a leaf has to
	// replace the value in it, and the reference implementation passes it down
	// as an Object.
	apply(inputKey string, input any, walked *pathelement.WalkedPath, parent any) (bool, error)
}

// Transformer is a compiled cardinality spec.
type Transformer struct {
	root *composite
}

// New compiles a cardinality spec.
func New(specTree any) (*Transformer, error) {
	if specTree == nil {
		return nil, fmt.Errorf("CardinalityTransform expected a spec of Map type, got 'null'.")
	}
	object, ok := specTree.(*doc.Object)
	if !ok {
		return nil, fmt.Errorf("CardinalityTransform expected a spec of Map type, got %T", specTree)
	}
	root, err := newComposite(rootKey, object)
	if err != nil {
		return nil, err
	}
	return &Transformer{root: root}, nil
}

// Transform applies the spec to input and returns the same document, changed.
func (t *Transformer) Transform(input any) (any, error) {
	walked := &pathelement.WalkedPath{}
	if _, err := t.root.apply(rootKey, input, walked, nil); err != nil {
		return nil, err
	}
	return input, nil
}

// composite is a spec line whose right hand side is a map of children.
//
// The reference implementation buckets its children three ways, and the buckets
// are not interchangeable: "@" is applied before the others and may replace the
// data the others see, a literal is looked up by key, and a wildcard is tried
// in order until one matches.
type composite struct {
	element  pathelement.Matchable
	special  *leaf
	literals map[string]spec
	computed []spec
}

func newComposite(rawKey string, specTree *doc.Object) (*composite, error) {
	element, err := pathelement.ParseCardinalityKey(rawKey)
	if err != nil {
		return nil, err
	}
	if _, isAt := element.(pathelement.ParentData); isAt {
		return nil, fmt.Errorf("@ CardinalityTransform key, can not have children.")
	}

	result := &composite{element: element, literals: make(map[string]spec)}
	children, err := newChildren(specTree)
	if err != nil {
		return nil, err
	}
	if len(children) == 0 {
		return nil, fmt.Errorf("Shift CardinalitySpec format error : CardinalitySpec line with empty {} as value is not valid.")
	}

	for _, child := range children {
		current := child.pathElement()
		switch {
		case isLiteral(current):
			result.literals[current.RawKey()] = child
		case isParentData(current):
			leaf, ok := child.(*leaf)
			if !ok {
				return nil, fmt.Errorf("@ CardinalityTransform key, can not have children.")
			}
			result.special = leaf
		default:
			result.computed = append(result.computed, child)
		}
	}
	sortComputed(result.computed)
	return result, nil
}

func (c *composite) pathElement() pathelement.Matchable { return c.element }

func (c *composite) apply(inputKey string, input any, walked *pathelement.WalkedPath, parent any) (bool, error) {
	thisLevel := c.element.Match(inputKey, walked)
	if thisLevel == nil {
		return false, nil
	}
	walked.Add(input, thisLevel)

	// A special child may replace the data this level points at: "@" is how a
	// spec says "the list I just matched should be replaced by its first
	// element, and then my other children apply to that".
	if c.special != nil {
		specialLevel := c.special.element.Match(inputKey, walked)
		if specialLevel != nil {
			replacement, err := c.special.adjustToParent(inputKey, input, specialLevel, walked, parent)
			if err != nil {
				return false, err
			}
			input = replacement
		}
	}

	err := c.process(input, walked)
	walked.RemoveLast()
	return true, err
}

func (c *composite) process(input any, walked *pathelement.WalkedPath) error {
	switch value := input.(type) {
	case *doc.Object:
		for _, key := range value.Keys() {
			child, _ := value.Get(key)
			if err := c.applyToKey(key, child, walked, value); err != nil {
				return err
			}
		}
	case *doc.Array:
		for index := 0; index < value.Len(); index++ {
			child, _ := value.At(index)
			if err := c.applyToKey(strconv.Itoa(index), child, walked, value); err != nil {
				return err
			}
		}
	}
	// A scalar has no keys to offer a spec that is looking for children of a
	// container: there is nothing to do, and that is not an error.
	return nil
}

func (c *composite) applyToKey(key string, value any, walked *pathelement.WalkedPath, parent any) error {
	if literal, ok := c.literals[key]; ok {
		_, err := literal.apply(key, value, walked, parent)
		return err
	}
	for _, computed := range c.computed {
		handled, err := computed.apply(key, value, walked, parent)
		if err != nil {
			return err
		}
		if handled {
			break
		}
	}
	return nil
}

// sortComputed orders the wildcards of one level. The reference implementation
// sorts on a class precedence map that, for cardinality, maps every star to the
// same rank, so what is left is the shared tie break: the longest canonical form
// first, then alphabetical.
func sortComputed(children []spec) {
	sort.SliceStable(children, func(i, j int) bool {
		first, second := children[i].pathElement().CanonicalForm(), children[j].pathElement().CanonicalForm()
		if len(first) != len(second) {
			return len(first) > len(second)
		}
		return first < second
	})
}

func newChildren(specTree *doc.Object) ([]spec, error) {
	children := make([]spec, 0, specTree.Len())
	seen := make(map[string]bool, specTree.Len())
	for _, key := range specTree.Keys() {
		rhs, _ := specTree.Get(key)
		var child spec
		if object, ok := rhs.(*doc.Object); ok {
			nested, err := newComposite(key, object)
			if err != nil {
				return nil, err
			}
			child = nested
		} else {
			leaf, err := newLeaf(key, rhs)
			if err != nil {
				return nil, err
			}
			child = leaf
		}
		canonical := child.pathElement().CanonicalForm()
		if seen[canonical] {
			return nil, fmt.Errorf("Duplicate canonical CardinalityTransform key found : %s", canonical)
		}
		seen[canonical] = true
		children = append(children, child)
	}
	return children, nil
}

// leaf is a spec line whose right hand side is "ONE" or "MANY".
type leaf struct {
	element      pathelement.Matchable
	relationship relationship
}

func newLeaf(rawKey string, rhs any) (*leaf, error) {
	element, err := pathelement.ParseCardinalityKey(rawKey)
	if err != nil {
		return nil, err
	}
	relationship, err := parseRelationship(rhs)
	if err != nil {
		return nil, err
	}
	return &leaf{element: element, relationship: relationship}, nil
}

func (l *leaf) pathElement() pathelement.Matchable { return l.element }

func (l *leaf) apply(inputKey string, input any, walked *pathelement.WalkedPath, parent any) (bool, error) {
	thisLevel := l.element.Match(inputKey, walked)
	if thisLevel == nil {
		return false, nil
	}
	if _, err := l.adjustToParent(inputKey, input, thisLevel, walked, parent); err != nil {
		return false, err
	}
	return true, nil
}

// adjustToParent performs the adjustment and reports what the value became: the
// caller needs to know, because a composite with an "@" child keeps walking the
// replacement rather than the value it came in with.
func (l *leaf) adjustToParent(inputKey string, input any, thisLevel *pathelement.MatchedElement, walked *pathelement.WalkedPath, parent any) (any, error) {
	// The container is checked before the adjustment is worked out, because the
	// reference implementation hands it to the leaf as a Map and fails the cast
	// there. A leaf that matches inside a list therefore fails even when it
	// would have written nothing; accepting that document would be a way of
	// being more tolerant than the implementation golt is measured against.
	if err := checkContainer(inputKey, parent); err != nil {
		return nil, err
	}

	// The level is on the walked path while the adjustment happens, the same way
	// shift keeps the level it is writing, so that nothing downstream sees a
	// level that was never completed.
	walked.Add(input, thisLevel)
	defer walked.RemoveLast()

	switch l.relationship {
	case many:
		return l.makeMany(inputKey, input, parent)
	case one:
		return l.makeOne(inputKey, input, parent)
	}
	return nil, nil
}

func (l *leaf) makeMany(inputKey string, input any, parent any) (any, error) {
	result := doc.NewArray()
	// A list is already what it should be; anything else, null included, becomes
	// a list that holds it (null becomes the empty list).
	if array, ok := input.(*doc.Array); ok {
		result = array
	} else if input != nil {
		result.Append(input)
	}
	return result, replace(inputKey, parent, result)
}

func (l *leaf) makeOne(inputKey string, input any, parent any) (any, error) {
	array, ok := input.(*doc.Array)
	if !ok {
		// Every other type is already a single value: no-op, and no write.
		return nil, nil
	}
	var first any
	if array.Len() > 0 {
		first, _ = array.At(0)
	}
	return first, replace(inputKey, parent, first)
}

// checkContainer reports why parent cannot be written to, and nil when it can.
//
// A nil parent is the root of the walk: the reference implementation passes
// null there, which casts cleanly, and any failure comes later when there is a
// value to write. Anything that is not an object has no key to write to, which
// is why the reference implementation crashes on a list rather than adjusting
// the element in place.
func checkContainer(inputKey string, parent any) error {
	switch parent.(type) {
	case nil, *doc.Object:
		return nil
	}
	return fmt.Errorf("cardinality: cannot adjust %q, its container is %T and not an object", inputKey, parent)
}

// replace writes value back into the container the key came from.
func replace(inputKey string, parent any, value any) error {
	object, ok := parent.(*doc.Object)
	if !ok {
		return fmt.Errorf("cardinality: cannot replace %q, its container is %T and not an object", inputKey, parent)
	}
	object.Set(inputKey, value)
	return nil
}

func isLiteral(element pathelement.Element) bool {
	_, ok := element.(pathelement.Literal)
	return ok
}

func isParentData(element pathelement.Element) bool {
	_, ok := element.(pathelement.ParentData)
	return ok
}
