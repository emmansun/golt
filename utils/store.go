package utils

import (
	"fmt"

	"github.com/emmansun/golt/internal/doc"
)

// Store writes value at path and answers the value that was there, or nil.
//
// A level that is not in the document yet is created to suit the step after it:
// a member name creates an object, an index creates an array and pads it with
// nulls. That is how a path can be longer than the document it writes into.
//
// Writing nil is not a removal here: the member stays, holding null, which keeps
// its place in the object. The reference's remove is the call that changes the
// shape; this one is documented as the way to keep it.
func Store(source, value any, path ...any) (any, error) {
	last := len(path) - 1
	if last < 0 {
		return nil, ErrNoPath
	}
	if source == nil {
		return nil, ErrNilSource
	}

	current := source
	for index := 0; index < last; index++ {
		next, err := getOrCreateNextObject(current, path[index], path[index+1])
		if err != nil {
			return nil, err
		}
		current = next
	}

	step := path[last]
	switch typed := current.(type) {
	case *doc.Object:
		if typed == nil {
			return nil, ErrNilSource
		}
		key, ok := step.(string)
		if !ok {
			return nil, fmt.Errorf("%w: a member of an object is named by a string, and the last step is a %T", ErrUnsupported, step)
		}
		previous, _ := typed.Get(key)
		typed.Set(key, value)
		return previous, nil
	case *doc.Array:
		if typed == nil {
			return nil, ErrNilSource
		}
		index, ok := step.(int)
		if !ok {
			return nil, fmt.Errorf("%w: an element of an array is named by an int, and the last step is a %T", ErrUnsupported, step)
		}
		if index < 0 {
			// The reference pads up to the index and then writes, so a negative
			// one reaches List.set and throws there.
			return nil, fmt.Errorf("%w: an index cannot be negative, and the last step is %d", ErrUnsupported, index)
		}
		previous, _ := typed.At(index)
		typed.SetAt(index, value)
		return previous, nil
	}
	return nil, fmt.Errorf("%w: a value is stored under a member name or an index, and the document here is a %T", ErrUnsupported, current)
}

// Remove takes the value at path out of the document and answers it, or nil.
//
// It creates the levels it walks through the same way Store does, so removing
// from a path that is not there leaves the empty containers it made behind. And
// like the reference, removing an element from an array shifts the ones after it.
func Remove(source any, path ...any) (any, error) {
	last := len(path) - 1
	if last < 0 {
		return nil, ErrNoPath
	}
	if source == nil {
		return nil, ErrNilSource
	}

	current := source
	for index := 0; index < last; index++ {
		next, err := getOrCreateNextObject(current, path[index], path[index+1])
		if err != nil {
			return nil, err
		}
		current = next
	}

	step := path[last]
	switch typed := current.(type) {
	case *doc.Object:
		if typed == nil {
			return nil, ErrNilSource
		}
		key, ok := step.(string)
		if !ok {
			return nil, fmt.Errorf("%w: a member of an object is named by a string, and the last step is a %T", ErrUnsupported, step)
		}
		previous, _ := typed.Get(key)
		typed.Delete(key)
		return previous, nil
	case *doc.Array:
		if typed == nil {
			return nil, ErrNilSource
		}
		index, ok := step.(int)
		if !ok {
			return nil, fmt.Errorf("%w: an element of an array is named by an int, and the last step is a %T", ErrUnsupported, step)
		}
		if index < 0 {
			return nil, fmt.Errorf("%w: an index cannot be negative, and the last step is %d", ErrUnsupported, index)
		}
		// The reference pads the array up to the index before removing, so a removal
		// past the end does not leave the array alone: it leaves index nulls there,
		// having taken away the last of the nulls it just added.
		for typed.Len() <= index {
			typed.Append(nil)
		}
		previous, _ := typed.At(index)
		typed.RemoveAt(index)
		return previous, nil
	}
	return nil, fmt.Errorf("%w: a value is removed by member name or by index, and the document here is a %T", ErrUnsupported, current)
}

// getOrCreateNextObject walks one step down and answers the container below it,
// making that container when the document has nothing there.
func getOrCreateNextObject(source, key, nextKey any) (any, error) {
	if source == nil || key == nil {
		return nil, fmt.Errorf("%w: a step and the document it reads cannot be nil", ErrNilSource)
	}

	var value any
	switch typed := source.(type) {
	case *doc.Object:
		if typed == nil {
			return nil, ErrNilSource
		}
		name, ok := key.(string)
		if !ok {
			return nil, fmt.Errorf("%w: a member of an object is named by a string, and this step is a %T", ErrUnsupported, key)
		}
		value, _ = typed.Get(name)
		if isNilDocument(value) {
			created, err := newContainerFor(nextKey)
			if err != nil {
				return nil, err
			}
			typed.Set(name, created)
			value = created
		}
	case *doc.Array:
		if typed == nil {
			return nil, ErrNilSource
		}
		index, ok := key.(int)
		if !ok {
			return nil, fmt.Errorf("%w: an element of an array is named by an int, and this step is a %T", ErrUnsupported, key)
		}
		if index < 0 {
			return nil, fmt.Errorf("%w: an index cannot be negative, and this step is %d", ErrUnsupported, index)
		}
		value, _ = typed.At(index)
		if isNilDocument(value) {
			created, err := newContainerFor(nextKey)
			if err != nil {
				return nil, err
			}
			typed.SetAt(index, created)
			value = created
		}
	default:
		return nil, fmt.Errorf("%w: a step is taken through an object or an array, and the document here is a %T", ErrUnsupported, source)
	}

	// The container that was found or made has to be the kind the next step can
	// be taken through, or the walk would fail on the step after this one.
	switch nextKey.(type) {
	case string:
		if _, ok := value.(*doc.Object); !ok {
			return nil, fmt.Errorf("%w: the next step names an object member, and this level is a %T", ErrUnsupported, value)
		}
	case int:
		if _, ok := value.(*doc.Array); !ok {
			return nil, fmt.Errorf("%w: the next step is an array index, and this level is a %T", ErrUnsupported, value)
		}
	default:
		return nil, fmt.Errorf("%w: a step is a string member name or an int index, and the next one is a %T", ErrUnsupported, nextKey)
	}
	return value, nil
}

// newContainerFor makes the empty container that suits the step that will be
// taken through it.
func newContainerFor(nextKey any) (any, error) {
	switch nextKey.(type) {
	case string:
		return doc.NewObject(), nil
	case int:
		return doc.NewArray(), nil
	}
	return nil, fmt.Errorf("%w: a missing level is an object when the next step is a member name and an array when it is an index, and the next one is a %T", ErrUnsupported, nextKey)
}

// isNilDocument treats a typed nil container as the null it is written as. A
// document cannot hold a *doc.Object that is nil, but a caller can hand one in,
// and the reference has no such state to copy: for it, the level is simply null.
func isNilDocument(value any) bool {
	switch typed := value.(type) {
	case nil:
		return true
	case *doc.Object:
		return typed == nil
	case *doc.Array:
		return typed == nil
	}
	return false
}
