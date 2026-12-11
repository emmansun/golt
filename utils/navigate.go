// Package utils holds the helpers JOLT publishes beside its transformers, so that a
// caller porting from Java finds them where JoltUtils put them.
//
// They operate on the documents golt.Decode produces — golt.Object and golt.Array —
// and a path step is a string for an object member and an int for an array index,
// which is what Java's Map and List keys are.
package utils

import (
	"errors"
	"fmt"

	"github.com/emmansun/golt/internal/doc"
)

// Navigate walks a document and answers the value at the end of path, or nil when
// the walk cannot be made.
//
// It never fails: a member that is not there, an index that is not an int or is
// outside the array, a path step that is nil, and a document that is neither an
// object nor an array all answer nil. That is JoltUtils.navigate's contract, and it
// is why the caller cannot tell a missing member from one that holds null — the
// reference implementation cannot either.
func Navigate(source any, path ...any) any {
	destination := source
	for _, step := range path {
		if step == nil || destination == nil {
			return nil
		}
		switch typed := destination.(type) {
		case *doc.Object:
			if typed == nil {
				return nil
			}
			// A JSON member is a string key; Java's Map.get with anything else
			// finds nothing, and so does this.
			key, ok := step.(string)
			if !ok {
				return nil
			}
			destination, _ = typed.Get(key)
		case *doc.Array:
			if typed == nil {
				return nil
			}
			index, ok := step.(int)
			if !ok || index < 0 || index >= typed.Len() {
				return nil
			}
			destination, _ = typed.At(index)
		default:
			// The level being read is a scalar, so there is nothing below it.
			return nil
		}
	}
	return destination
}

// NavigateStrict is Navigate with the failures reported rather than answered as
// nil. The reference implementation throws UnsupportedOperationException from every
// one of them, which is what makes a wrong path show up in a stack trace instead of
// as a null value further down.
//
// Its array bounds check is off by one — it refuses an index outside the list but
// lets index == Len through to List.get, which fails there — and both arrive here as
// an error, so the difference is the kind of failure and not the verdict.
func NavigateStrict(source any, path ...any) (any, error) {
	destination := source
	for _, step := range path {
		if step == nil {
			return nil, errors.New("path is nil")
		}
		if destination == nil {
			return nil, errors.New("source is nil")
		}
		switch typed := destination.(type) {
		case *doc.Object:
			if typed == nil {
				return nil, errors.New("source is nil")
			}
			key, ok := step.(string)
			if !ok {
				// Java looks the key up as it stands and reports the miss; a path
				// element that is not a string cannot name a member of a JSON object.
				return nil, fmt.Errorf("no entry for '%v' found while traversing the document", step)
			}
			value, found := typed.Get(key)
			if !found {
				return nil, fmt.Errorf("no entry for '%v' found while traversing the document", step)
			}
			destination = value
		case *doc.Array:
			if typed == nil {
				return nil, errors.New("source is nil")
			}
			index, ok := step.(int)
			if !ok {
				return nil, fmt.Errorf("path '%v' is trying to be used as an array index", step)
			}
			if index < 0 || index >= typed.Len() {
				return nil, fmt.Errorf("path '%v' is negative or outside the range of the array", step)
			}
			destination, _ = typed.At(index)
		default:
			return nil, errors.New("navigation supports only object and array source types and non-nil string and int path types")
		}
	}
	return destination, nil
}

// NavigateOrDefault is Navigate with a value to answer instead of nil. It also
// refuses to read a member that is not there, where Navigate would answer nil and
// carry on: the reference implementation checks the key first in this variant and
// nowhere else.
func NavigateOrDefault(defaultValue, source any, path ...any) any {
	destination := source
	for _, step := range path {
		if step == nil || destination == nil {
			return defaultValue
		}
		switch typed := destination.(type) {
		case *doc.Object:
			if typed == nil {
				return defaultValue
			}
			key, ok := step.(string)
			if !ok {
				return defaultValue
			}
			value, found := typed.Get(key)
			if !found {
				return defaultValue
			}
			destination = value
		case *doc.Array:
			if typed == nil {
				return defaultValue
			}
			index, ok := step.(int)
			if !ok || index < 0 || index >= typed.Len() {
				return defaultValue
			}
			destination, _ = typed.At(index)
		default:
			return defaultValue
		}
	}
	return destination
}

// NavigateSafe is NavigateOrDefault under the name it had before that one.
//
// Deprecated: JoltUtils marks it so; use NavigateOrDefault.
func NavigateSafe(defaultValue, source any, path ...any) any {
	return NavigateOrDefault(defaultValue, source, path...)
}
