// Package defaultr fills in the values a spec declares and the input lacks.
//
// It walks the spec, not the input: "does this exist in the data, and if not,
// add it". Only literal keys create entries; the wildcards ("*" and "|") reach
// keys that are already there, either naturally or because a literal just
// defaulted them in. Everything else in the document is left alone, which is
// what "non-destructive" means here.
package defaultr

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/emmansun/golt/internal/doc"
)

// The three kinds of spec key, in the order they are applied: a literal first,
// then "|", then "*", so that a wildcard sees what the literals created.
const (
	opLiteral = iota
	opOr
	opStar
)

// notAnIndexError reports a key of an array spec that is not an array index.
// The reference implementation relies on Integer.parseInt throwing here to
// decide that a spec cannot take a top level array as input, so the distinction
// is a real one and not just a nicer message.
type notAnIndexError struct{ key string }

func (e *notAnIndexError) Error() string {
	return "defaultr key " + e.key + " is not an array index"
}

// key is one line of the spec tree.
//
// The reference implementation has two subclasses, MapKey and ArrayKey, which
// differ in one way: whether the value they are given is an object or an array.
// A single struct with an operation field covers both without a type switch at
// every call site.
type key struct {
	// raw is the key with any "[]" suffix removed: it is what the wildcard and
	// the defaulting operate on.
	raw string
	op  int
	// names holds the literal key, or the alternatives of a "|", or nothing for
	// a "*".
	names   []string
	orCount int

	// arrayOut marks a key whose value is a list, written "photos[]"; it makes
	// the key create a list instead of an object and pad it to fit its children.
	arrayOut   bool
	outputSize int

	// arrayKey marks a key that addresses an element of a list rather than a
	// member of an object. The two never apply to each other's containers: a
	// spec that describes an object says nothing about an array that happens to
	// sit in the document instead, and the document wins.
	arrayKey bool

	// indexes is the same as names for a key that addresses array elements.
	indexes []int

	children []*key
	literal  any
}

func newKey(rawKey string, spec any, parentIsArray bool) (*key, error) {
	k := &key{raw: rawKey, outputSize: -1}

	if strings.HasSuffix(rawKey, "[]") {
		k.arrayOut = true
		k.raw = strings.ReplaceAll(rawKey, "[]", "")
	}

	switch {
	case strings.Contains(k.raw, "*"):
		if k.raw != "*" {
			return nil, fmt.Errorf("Defaultr key %s is invalid.  * keys can only contain *, and no other characters.", k.raw)
		}
		k.op = opStar
	case strings.Contains(k.raw, "|"):
		k.op = opOr
		k.names = splitOr(k.raw)
		k.orCount = len(k.names)
	default:
		k.op = opLiteral
		k.names = []string{k.raw}
	}

	if parentIsArray {
		k.arrayKey = true
		switch k.op {
		case opOr:
			for _, name := range k.names {
				index, err := strconv.Atoi(name)
				if err != nil {
					return nil, &notAnIndexError{key: name}
				}
				k.indexes = append(k.indexes, index)
			}
		case opLiteral:
			index, err := strconv.Atoi(k.raw)
			if err != nil {
				return nil, &notAnIndexError{key: k.raw}
			}
			k.indexes = []int{index}
		}
	}

	object, isObject := spec.(*doc.Object)
	if !isObject {
		// A literal value: a string, a number, a boolean, an array, or null.
		k.literal = spec
		return k, nil
	}

	children, err := processSpec(k.arrayOut, object)
	if err != nil {
		return nil, err
	}
	k.children = children

	if k.arrayOut {
		// A list has to be long enough for every index the spec mentions.
		for _, child := range children {
			if index := child.literalIndex(); index > k.outputSize {
				k.outputSize = index
			}
		}
	}
	return k, nil
}

// literalIndex is the index this key names, or -1 when it names none. It is
// only asked of the children of an array key.
func (k *key) literalIndex() int {
	if k.op != opLiteral || len(k.indexes) == 0 {
		return -1
	}
	return k.indexes[0]
}

func processSpec(parentIsArray bool, spec *doc.Object) ([]*key, error) {
	children := make([]*key, 0, spec.Len())
	for _, rawKey := range spec.Keys() {
		value, _ := spec.Get(rawKey)
		child, err := newKey(rawKey, value, parentIsArray)
		if err != nil {
			return nil, err
		}
		children = append(children, child)
	}
	return children, nil
}

// splitOr splits "a|b|c". Java's String.split drops trailing empty strings, and
// a spec key with an empty alternative relies on that.
func splitOr(rawKey string) []string {
	parts := strings.Split(rawKey, "|")
	for len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}

// applyChildren applies this key's children to the value it points at.
func (k *key) applyChildren(defaultee any) error {
	if defaultee == nil {
		return fmt.Errorf("Defaultee should never be null when passed to the applyChildren method.")
	}

	// This is about this key being the parent of a list, not about being an
	// array element: the list has to be padded before its indexes are addressed.
	if k.arrayOut {
		if list, ok := defaultee.(*doc.Array); ok {
			for index := list.Len() - 1; index < k.outputSize; index++ {
				list.Append(nil)
			}
		}
	}

	children := make([]*key, len(k.children))
	copy(children, k.children)
	sort.SliceStable(children, func(i, j int) bool { return precedes(children[i], children[j]) })

	for _, child := range children {
		if err := child.applyChild(defaultee); err != nil {
			return err
		}
	}
	return nil
}

// precedes orders the children of one level: literals, then "|" from the most
// specific to the least, then "*".
//
// Two literals compare equal, and so do two stars; the reference implementation
// leaves their order to the set it keeps them in. That is safe because neither
// pair can write to the same place: a literal only touches its own key, and two
// stars cannot both be "*" in one object.
func precedes(a, b *key) bool {
	if a.op != b.op {
		return a.op < b.op
	}
	if a.op != opOr {
		return false
	}
	if a.orCount != b.orCount {
		return a.orCount < b.orCount
	}
	return a.raw < b.raw
}

// applyChild applies this one key, which may reach many entries when it is a
// wildcard.
func (k *key) applyChild(container any) error {
	if k.arrayKey {
		list, ok := container.(*doc.Array)
		if !ok {
			return nil
		}
		for _, index := range k.matchingIndexes(list) {
			if err := k.applyIndex(index, list); err != nil {
				return err
			}
		}
		return nil
	}

	object, ok := container.(*doc.Object)
	if !ok {
		return nil
	}
	for _, name := range k.matchingKeys(object) {
		if err := k.applyKey(name, object); err != nil {
			return err
		}
	}
	return nil
}

func (k *key) matchingKeys(container *doc.Object) []string {
	switch k.op {
	case opLiteral:
		return k.names
	case opOr:
		matched := make([]string, 0, len(k.names))
		for _, name := range k.names {
			if _, present := container.Get(name); present {
				matched = append(matched, name)
			}
		}
		return matched
	default: // opStar
		return container.Keys()
	}
}

func (k *key) matchingIndexes(container *doc.Array) []int {
	switch k.op {
	case opLiteral:
		return k.indexes
	case opOr:
		matched := make([]int, 0, len(k.indexes))
		for _, index := range k.indexes {
			if index < container.Len() {
				matched = append(matched, index)
			}
		}
		return matched
	default: // opStar
		indexes := make([]int, container.Len())
		for index := range indexes {
			indexes[index] = index
		}
		return indexes
	}
}

func (k *key) applyKey(name string, container *doc.Object) error {
	value, _ := container.Get(name)

	if k.children == nil {
		if value == nil {
			container.Set(name, doc.Clone(k.literal))
		}
		return nil
	}

	if value == nil {
		value = k.newContainer()
		container.Set(name, value)
	}
	return k.applyChildren(value)
}

func (k *key) applyIndex(index int, container *doc.Array) error {
	value, _ := container.At(index)

	if k.children == nil {
		if value == nil {
			container.SetAt(index, doc.Clone(k.literal))
		}
		return nil
	}

	if value == nil {
		value = k.newContainer()
		container.SetAt(index, value)
	}
	return k.applyChildren(value)
}

// newContainer builds the empty container this key should default in.
func (k *key) newContainer() any {
	if k.arrayOut {
		return doc.NewArray()
	}
	return doc.NewObject()
}

// Transformer is a compiled default spec.
type Transformer struct {
	mapRoot   *key
	arrayRoot *key
}

// New compiles a default spec.
//
// It compiles the spec twice: once for an input whose top level is an object and
// once for one whose top level is an array. Defaultr's array syntax cannot
// express "the document itself is an array", so which of the two applies is only
// known when a document arrives.
func New(specTree any) (*Transformer, error) {
	// The reference implementation does not check this. It wraps whatever it was given
	// under a root key, builds a spec that matches nothing, and then dies inside
	// transform with a NullPointerException -- so a caller learns about a spec of the
	// wrong shape only when the first document arrives. Refusing it here is the same
	// verdict one step earlier, which is what the corpus accepts (see
	// docs/semantics.md, S20), and no working spec is affected: every one of them is a
	// map.
	if specTree == nil {
		return nil, fmt.Errorf("Defaultr expected a spec of Map type, got 'null'.")
	}
	if _, ok := specTree.(*doc.Object); !ok {
		return nil, fmt.Errorf("Defaultr expected a spec of Map type, got %T", specTree)
	}

	mapRoot, err := rootKey("root", specTree)
	if err != nil {
		return nil, err
	}

	arrayRoot, err := rootKey("root[]", specTree)
	if err != nil {
		var notAnIndex *notAnIndexError
		if !errors.As(err, &notAnIndex) {
			return nil, err
		}
		// The spec has non numeric keys, so it can never apply to a top level
		// array. A document that turns out to be one gets an error then.
		arrayRoot = nil
	}
	return &Transformer{mapRoot: mapRoot, arrayRoot: arrayRoot}, nil
}

func rootKey(rawKey string, specTree any) (*key, error) {
	rootSpec := doc.NewObject()
	rootSpec.Set(rawKey, specTree)
	children, err := processSpec(false, rootSpec)
	if err != nil {
		return nil, err
	}
	return children[0], nil
}

// Transform applies the defaults to input and returns the same document.
func (t *Transformer) Transform(input any) (any, error) {
	if input == nil {
		// A null document is treated as an empty object rather than refused:
		// every default is then a default that has to be added.
		input = doc.NewObject()
	}

	if list, isList := input.(*doc.Array); isList {
		if t.arrayRoot == nil {
			return nil, fmt.Errorf("The Spec provided can not handle input that is a top level Json Array.")
		}
		if err := t.arrayRoot.applyChildren(list); err != nil {
			return nil, err
		}
		return input, nil
	}

	if err := t.mapRoot.applyChildren(input); err != nil {
		return nil, err
	}
	return input, nil
}
