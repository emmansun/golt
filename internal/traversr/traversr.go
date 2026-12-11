// Package traversr walks a JSON tree along a path, and writes into it.
//
// A path is parsed once into a linked list of steps, one per level. The steps
// know nothing about the keys in advance: a caller supplies them at walk time,
// which is what lets one parsed output path such as "Photos[&1].Url" be reused
// for every match, with &1 resolved afresh each time.
//
// Where the reference implementation has subclasses of Traversr, this package
// has a Strategy, which decides what happens when a write reaches the end of the
// path and when the walk needs a container that is not there.
package traversr

import (
	"strconv"

	"github.com/emmansun/golt/internal/doc"
)

// Operation is what a walk does at the end of the path.
type Operation int

const (
	// Set writes data, using the strategy's rules for what is already there.
	Set Operation = iota
	// Get reads a value.
	Get
	// Remove takes a value out.
	Remove
)

// Strategy decides the two points where implementations of the reference
// traverser differ from each other.
type Strategy interface {
	// FinalSet stores data at the last step of the path.
	FinalSet(step Step, tree any, key string, data any)
	// IntermediateGet returns the container to walk into. A present nil means
	// the member is there and is null, which ends the walk.
	IntermediateGet(step Step, tree any, key string, op Operation) (any, bool)
}

// Step is one level of a path: an object member or an array index.
type Step interface {
	Child() Step
	NewContainer() any
	Accept(tree any) bool
	Get(tree any, key string) (any, bool)
	Remove(tree any, key string) (any, bool)
	OverwriteSet(tree any, key string, data any)
}

// Traversr is a parsed path.
type Traversr struct {
	root     Step
	length   int
	strategy Strategy
}

// New builds a traverser from the canonical text of each step of the path.
//
// A step written as "[...]" is an array index, "[]" appends to an array, and
// anything else is an object member. The keys supplied to Get, Set and Remove
// are the evaluated forms, so "Photos" and "3" and "[]".
func New(steps []string, strategy Strategy) *Traversr {
	var root Step
	for i := len(steps) - 1; i >= 0; i-- {
		root = newStep(steps[i], root)
	}
	return &Traversr{root: root, length: len(steps), strategy: strategy}
}

func newStep(step string, child Step) Step {
	switch {
	case step == "[]":
		return &autoExpandArrayStep{&arrayStep{child: child}}
	case len(step) > 1 && step[0] == '[' && step[len(step)-1] == ']':
		return &arrayStep{child: child}
	default:
		return &mapStep{child: child}
	}
}

// Get reads the value at the end of the path.
func (t *Traversr) Get(tree any, keys []string) (any, bool) {
	return t.walk(Get, tree, keys, nil)
}

// Set writes data at the end of the path.
func (t *Traversr) Set(tree any, keys []string, data any) (any, bool) {
	return t.walk(Set, tree, keys, data)
}

// Remove takes the value at the end of the path out of the tree.
func (t *Traversr) Remove(tree any, keys []string) (any, bool) {
	return t.walk(Remove, tree, keys, nil)
}

func (t *Traversr) walk(op Operation, tree any, keys []string, data any) (any, bool) {
	if len(keys) != t.length {
		// The caller evaluated the path; a mismatch means the path and the keys
		// came from different places, which is a bug rather than bad input.
		panic("traversr: path has " + strconv.Itoa(t.length) + " steps, got " + strconv.Itoa(len(keys)) + " keys")
	}
	return t.traverse(t.root, tree, op, keys, data, 0)
}

func (t *Traversr) traverse(step Step, tree any, op Operation, keys []string, data any, depth int) (any, bool) {
	if tree == nil || !step.Accept(tree) {
		return nil, false
	}
	key := keys[depth]
	if child := step.Child(); child != nil {
		sub, ok := t.strategy.IntermediateGet(step, tree, key, op)
		if !ok {
			return nil, false
		}
		return t.traverse(child, sub, op, keys, data, depth+1)
	}
	switch op {
	case Get:
		return step.Get(tree, key)
	case Remove:
		return step.Remove(tree, key)
	default:
		t.strategy.FinalSet(step, tree, key, data)
		return data, true
	}
}

// Shift stores data without discarding what is already there, which is how a
// spec that writes two values to one output path produces an array.
type Shift struct{ Simple }

// FinalSet applies the shift rules of the reference implementation:
//
//  1. nothing is there, so store the data;
//  2. an array is there, so append to it;
//  3. anything else is there, so make it the first element of a new array.
//
// A shift never copies: what it stores is the container the input document
// holds, so the output ends up sharing it with the input. A later write can then
// point that container at itself — store this array in the array it already is. A
// cycle has no JSON form, and the reference implementation dies serialising one,
// so the write is not performed and the member keeps what it had. That is the
// same rule a modifier applies to a function result that cannot be stored; see
// semantics S21.
func (Shift) FinalSet(step Step, tree any, key string, data any) {
	existing, present := step.Get(tree, key)
	switch {
	case !present || existing == nil:
		if !storable(tree, data) {
			return
		}
		step.OverwriteSet(tree, key, data)
	case isArray(existing):
		if !storable(existing, data) {
			return
		}
		existing.(*doc.Array).Append(data)
	default:
		array := doc.NewArray()
		array.Append(existing)
		array.Append(data)
		step.OverwriteSet(tree, key, array)
	}
}

// storable reports whether data can be stored in container without the document
// ending up containing itself. A container that has not been written yet is
// always storable: nothing can point back at it.
func storable(container, data any) bool {
	return !doc.Contains(data, container)
}

func isArray(value any) bool {
	_, ok := value.(*doc.Array)
	return ok
}

// Simple overwrites at the end of the path, and creates containers only while
// setting. Reads therefore never modify the tree.
type Simple struct{}

// FinalSet overwrites whatever is there, unless the value would make the
// document contain itself; see Shift.FinalSet for why that cannot be stored.
func (Simple) FinalSet(step Step, tree any, key string, data any) {
	if !storable(tree, data) {
		return
	}
	step.OverwriteSet(tree, key, data)
}

// IntermediateGet returns the container for the next step, creating it when it
// is missing and the walk is a Set.
func (Simple) IntermediateGet(step Step, tree any, key string, op Operation) (any, bool) {
	sub, _ := step.Get(tree, key)
	if sub == nil && op == Set {
		sub = step.Child().NewContainer()
		step.OverwriteSet(tree, key, sub)
	}
	// A missing member reads as null, which the next step rejects; the reference
	// implementation reports the same thing as a present null.
	return sub, true
}

// mapStep walks an object.
type mapStep struct {
	child Step
}

func (m *mapStep) Child() Step          { return m.child }
func (m *mapStep) NewContainer() any    { return doc.NewObject() }
func (m *mapStep) Accept(tree any) bool { _, ok := tree.(*doc.Object); return ok }

func (m *mapStep) Get(tree any, key string) (any, bool) {
	return tree.(*doc.Object).Get(key)
}

func (m *mapStep) Remove(tree any, key string) (any, bool) {
	object := tree.(*doc.Object)
	value, present := object.Get(key)
	if !present {
		return nil, false
	}
	object.Delete(key)
	return value, true
}

func (m *mapStep) OverwriteSet(tree any, key string, data any) {
	tree.(*doc.Object).Set(key, data)
}

// arrayStep walks an array by index.
type arrayStep struct {
	child Step
}

func (a *arrayStep) Child() Step          { return a.child }
func (a *arrayStep) NewContainer() any    { return doc.NewArray() }
func (a *arrayStep) Accept(tree any) bool { _, ok := tree.(*doc.Array); return ok }

func (a *arrayStep) Get(tree any, key string) (any, bool) {
	index, ok := arrayIndex(key)
	if !ok {
		return nil, false
	}
	return tree.(*doc.Array).At(index)
}

func (a *arrayStep) Remove(tree any, key string) (any, bool) {
	index, ok := arrayIndex(key)
	if !ok {
		return nil, false
	}
	return tree.(*doc.Array).RemoveAt(index)
}

func (a *arrayStep) OverwriteSet(tree any, key string, data any) {
	index, ok := arrayIndex(key)
	if !ok {
		return
	}
	tree.(*doc.Array).SetAt(index, data)
}

// autoExpandArrayStep appends on every write, whatever the key says.
type autoExpandArrayStep struct {
	*arrayStep
}

func (a *autoExpandArrayStep) Get(tree any, key string) (any, bool) {
	a.requireExpand(key)
	return nil, false
}

func (a *autoExpandArrayStep) Remove(tree any, key string) (any, bool) {
	a.requireExpand(key)
	return nil, false
}

func (a *autoExpandArrayStep) OverwriteSet(tree any, key string, data any) {
	a.requireExpand(key)
	tree.(*doc.Array).Append(data)
}

func (a *autoExpandArrayStep) requireExpand(key string) {
	if key != "[]" {
		panic("traversr: an auto-expanding array step needs the key [] , got " + strconv.Quote(key))
	}
}

func arrayIndex(key string) (int, bool) {
	index, err := strconv.Atoi(key)
	if err != nil || index < 0 {
		return 0, false
	}
	return index, true
}
