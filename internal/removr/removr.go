// Package removr deletes the parts of a document a spec names.
//
// It walks the spec, not the input: "if this exists, remove it". Only the keys
// the spec names go; everything else is left where it was, including the order
// of the members around them.
//
// Arrays are where the operation is not a simple walk. A spec key may be a
// literal index ("0") or the lone star, and a composite may address an element
// of a list by index. Because deleting index 0 shifts index 1 down, the indices
// of one level are collected first, deduplicated, sorted descending, and only
// then removed — the alternative removes the wrong elements, silently.
package removr

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/emmansun/golt/internal/doc"
	"github.com/emmansun/golt/internal/pathelement"
)

// rootKey wraps the document so that the spec tree has a parent to start at,
// the same way cardinality does. The reference implementation puts the input
// into a temporary map to get the same effect.
const rootKey = "root"

// Transformer is a compiled removr spec.
type Transformer struct {
	root *composite
}

// New compiles a removr spec.
func New(specTree any) (*Transformer, error) {
	if specTree == nil {
		return nil, fmt.Errorf("Removr expected a spec of Map type, got 'null'.")
	}
	object, ok := specTree.(*doc.Object)
	if !ok {
		return nil, fmt.Errorf("Removr expected a spec of Map type, got %T", specTree)
	}
	root, err := newComposite(rootKey, object)
	if err != nil {
		return nil, err
	}
	return &Transformer{root: root}, nil
}

// Transform removes what the spec names and returns the same document, changed.
func (t *Transformer) Transform(input any) (any, error) {
	wrapped := doc.NewObject()
	wrapped.Set(rootKey, input)
	t.root.applyToObject(wrapped)
	return input, nil
}

// spec is one line of the spec tree. The two methods return what has to be
// removed from a container; neither of them removes anything itself, because a
// composite collects from all of its children before the container changes.
type spec interface {
	applyToObject(object *doc.Object) []string
	applyToIndices(array *doc.Array) []int
}

// composite is a spec line whose right hand side is a map of children.
type composite struct {
	element  pathelement.Matchable
	children []spec
}

func newComposite(rawKey string, specTree *doc.Object) (*composite, error) {
	element, err := pathelement.ParseRemovrKey(rawKey)
	if err != nil {
		return nil, err
	}
	children := make([]spec, 0, specTree.Len())
	for _, rawLHS := range specTree.Keys() {
		rhs, _ := specTree.Get(rawLHS)
		// One line may name several alternatives, "a|b", which is the same
		// shorthand the other operations use. Each alternative is its own child
		// so that it becomes its own key of the tree below.
		for _, key := range splitAlternatives(rawLHS) {
			child, err := newChild(key, rhs)
			if err != nil {
				return nil, err
			}
			children = append(children, child)
		}
	}
	return &composite{element: element, children: children}, nil
}

func newChild(rawKey string, rhs any) (spec, error) {
	if object, ok := rhs.(*doc.Object); ok {
		return newComposite(rawKey, object)
	}
	if text, ok := rhs.(string); ok && strings.TrimSpace(text) == "" {
		return newLeaf(rawKey)
	}
	return nil, fmt.Errorf("Invalid Removr spec RHS. Should be an empty string or Map")
}

// splitAlternatives splits a key on "|" the way String.split does: the
// separators go, and trailing empty strings go with them. A leading empty
// alternative survives, because an empty string is a key like any other.
func splitAlternatives(rawKey string) []string {
	if rawKey == "" {
		return []string{""}
	}
	parts := strings.Split(rawKey, "|")
	for len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}

func (c *composite) applyToObject(object *doc.Object) []string {
	if literal, ok := c.element.(pathelement.Literal); ok {
		c.descend(object, literal.RawKey())
		return nil
	}
	if star, ok := c.element.(pathelement.Star); ok {
		for _, key := range object.Keys() {
			if star.StringMatch(key) {
				c.descend(object, key)
			}
		}
	}
	return nil
}

func (c *composite) applyToIndices(array *doc.Array) []int {
	if literal, ok := c.element.(pathelement.Literal); ok {
		if index, ok := arrayIndex(literal.RawKey()); ok && index < array.Len() {
			if sub, _ := array.At(index); sub != nil {
				c.processChildren(sub)
			}
		}
		return nil
	}
	// Only the lone star addresses every element of a list; "tag-*" is a key
	// of an object and has nothing to say about a list.
	if _, ok := c.element.(pathelement.AnyKey); ok {
		for index := 0; index < array.Len(); index++ {
			if sub, _ := array.At(index); sub != nil {
				c.processChildren(sub)
			}
		}
	}
	return nil
}

// descend applies the children to the value of key. A key whose value is absent
// or nil has nothing below it, which is not an error: the spec describes a
// document, and this is not that document.
func (c *composite) descend(object *doc.Object, key string) {
	if sub, present := object.Get(key); present && sub != nil {
		c.processChildren(sub)
	}
}

// processChildren collects what every child removes from subInput and removes
// it. Indices are removed from the highest down, because each removal shifts
// everything after it.
func (c *composite) processChildren(subInput any) {
	switch value := subInput.(type) {
	case *doc.Array:
		collected := make(map[int]struct{}, len(c.children))
		for _, child := range c.children {
			for _, index := range child.applyToIndices(value) {
				collected[index] = struct{}{}
			}
		}
		indices := make([]int, 0, len(collected))
		for index := range collected {
			indices = append(indices, index)
		}
		sort.Sort(sort.Reverse(sort.IntSlice(indices)))
		for _, index := range indices {
			value.RemoveAt(index)
		}
	case *doc.Object:
		keys := make([]string, 0, value.Len())
		for _, child := range c.children {
			keys = append(keys, child.applyToObject(value)...)
		}
		for _, key := range keys {
			value.Delete(key)
		}
	}
}

// leaf is a spec line whose right hand side is an empty string.
type leaf struct {
	element pathelement.Matchable
}

func newLeaf(rawKey string) (*leaf, error) {
	element, err := pathelement.ParseRemovrKey(rawKey)
	if err != nil {
		return nil, err
	}
	return &leaf{element: element}, nil
}

func (l *leaf) applyToObject(object *doc.Object) []string {
	if literal, ok := l.element.(pathelement.Literal); ok {
		if _, present := object.Get(literal.RawKey()); present {
			return []string{literal.RawKey()}
		}
		return nil
	}
	star, ok := l.element.(pathelement.Star)
	if !ok {
		return nil
	}
	var keys []string
	for _, key := range object.Keys() {
		if star.StringMatch(key) {
			keys = append(keys, key)
		}
	}
	return keys
}

func (l *leaf) applyToIndices(array *doc.Array) []int {
	if literal, ok := l.element.(pathelement.Literal); ok {
		if index, ok := arrayIndex(literal.RawKey()); ok && index < array.Len() {
			return []int{index}
		}
		return nil
	}
	if _, ok := l.element.(pathelement.AnyKey); !ok {
		// A key such as "tuna*" makes no sense against a list.
		return nil
	}
	indices := make([]int, array.Len())
	for index := range indices {
		indices[index] = index
	}
	return indices
}

// arrayIndex reads a spec key as a non-negative index into an array.
func arrayIndex(rawKey string) (int, bool) {
	index, err := strconv.Atoi(rawKey)
	if err != nil || index < 0 {
		return 0, false
	}
	return index, true
}
