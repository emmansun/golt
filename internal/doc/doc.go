// Package doc holds the document model that golt transforms.
//
// A document is a tree of *Object, *Array, string, bool, nil and json.Number.
// Numbers stay json.Number so that the literal text survives: the reference
// implementation writes 2 for an Integer and 2.0 for a Double.
//
// Objects and arrays are pointers because a transform builds its output by
// mutating containers in place, the way the reference implementation mutates
// HashMaps and ArrayLists. Objects also remember the order their members were
// added in; see Object for why that is part of the contract.
package doc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
)

// Object is a JSON object that remembers its member order.
//
// encoding/json decodes an object into a map and loses that order, but JOLT
// depends on it:
//
//   - A wildcard key turns the members of an object into an array, in the order
//     the document lists them. $ both the keys and the values of an input object
//     can end up in an output array, and the reference implementation walks the
//     input in document order, because Jackson hands it a LinkedHashMap.
//   - The children of a spec are tried in the order the spec lists them, which
//     decides which of two overlapping wildcards wins, and the order of the
//     values a literal writes to one output path.
//
// So documents, specs and output all use Object rather than map[string]any.
type Object struct {
	keys   []string
	values map[string]any
}

// NewObject returns an empty object.
func NewObject() *Object { return &Object{values: make(map[string]any)} }

// Len returns the number of members.
func (o *Object) Len() int { return len(o.keys) }

// Keys returns the member names in order. The result is a copy the caller owns.
func (o *Object) Keys() []string {
	keys := make([]string, len(o.keys))
	copy(keys, o.keys)
	return keys
}

// Get returns the value of key and whether it is present. A member that is
// present with a null value reports true.
func (o *Object) Get(key string) (any, bool) {
	if o == nil {
		return nil, false
	}
	value, ok := o.values[key]
	return value, ok
}

// Set adds or replaces a member. Replacing one keeps its position.
func (o *Object) Set(key string, value any) {
	if o.values == nil {
		o.values = make(map[string]any)
	}
	if _, exists := o.values[key]; !exists {
		o.keys = append(o.keys, key)
	}
	o.values[key] = value
}

// Delete removes a member and reports whether it was there.
func (o *Object) Delete(key string) bool {
	if o == nil {
		return false
	}
	if _, exists := o.values[key]; !exists {
		return false
	}
	delete(o.values, key)
	for i, k := range o.keys {
		if k == key {
			o.keys = append(o.keys[:i], o.keys[i+1:]...)
			break
		}
	}
	return true
}

// Map returns an unordered copy of the members. It exists to hand a document to
// code that speaks map[string]any.
func (o *Object) Map() map[string]any {
	out := make(map[string]any, len(o.keys))
	for _, key := range o.keys {
		out[key] = o.values[key]
	}
	return out
}

// MarshalJSON writes the members in order.
func (o *Object) MarshalJSON() ([]byte, error) {
	if o == nil {
		return []byte("null"), nil
	}
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, key := range o.keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		name, err := json.Marshal(key)
		if err != nil {
			return nil, err
		}
		buf.Write(name)
		buf.WriteByte(':')
		value, err := json.Marshal(o.values[key])
		if err != nil {
			return nil, err
		}
		buf.Write(value)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// UnmarshalJSON reads an object, keeping the order of its members.
func (o *Object) UnmarshalJSON(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	value, err := decodeValue(dec)
	if err != nil {
		return err
	}
	object, ok := value.(*Object)
	if !ok {
		return fmt.Errorf("doc: expected an object, got %T", value)
	}
	*o = *object
	return nil
}

// Array is a JSON array.
//
// It is a struct rather than a []any so that a write can grow it in place: the
// reference implementation pads and extends an ArrayList, and a []any that is
// appended to would leave a stale copy in its parent.
type Array struct {
	items []any
}

// NewArray returns an empty array.
func NewArray() *Array { return &Array{} }

// Len returns the number of elements.
func (a *Array) Len() int {
	if a == nil {
		return 0
	}
	return len(a.items)
}

// At returns the element at index and whether the index is in range.
func (a *Array) At(index int) (any, bool) {
	if a == nil || index < 0 || index >= len(a.items) {
		return nil, false
	}
	return a.items[index], true
}

// SetAt stores value at index, padding with nulls up to it.
func (a *Array) SetAt(index int, value any) {
	for len(a.items) <= index {
		a.items = append(a.items, nil)
	}
	a.items[index] = value
}

// Append adds value at the end.
func (a *Array) Append(value any) { a.items = append(a.items, value) }

// RemoveAt takes the element at index out and reports it.
func (a *Array) RemoveAt(index int) (any, bool) {
	if a == nil || index < 0 || index >= len(a.items) {
		return nil, false
	}
	value := a.items[index]
	a.items = append(a.items[:index], a.items[index+1:]...)
	return value, true
}

// Items returns the elements. The result is a copy the caller owns.
func (a *Array) Items() []any {
	items := make([]any, len(a.items))
	copy(items, a.items)
	return items
}

// MarshalJSON writes the elements in order.
func (a *Array) MarshalJSON() ([]byte, error) {
	if a == nil {
		return []byte("null"), nil
	}
	var buf bytes.Buffer
	buf.WriteByte('[')
	for i, item := range a.items {
		if i > 0 {
			buf.WriteByte(',')
		}
		encoded, err := json.Marshal(item)
		if err != nil {
			return nil, err
		}
		buf.Write(encoded)
	}
	buf.WriteByte(']')
	return buf.Bytes(), nil
}

// UnmarshalJSON reads an array.
func (a *Array) UnmarshalJSON(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	value, err := decodeValue(dec)
	if err != nil {
		return err
	}
	array, ok := value.(*Array)
	if !ok {
		return fmt.Errorf("doc: expected an array, got %T", value)
	}
	*a = *array
	return nil
}

// Decode parses one JSON value into the document model. Numbers become
// json.Number, so no literal is rounded on the way in, and comments are
// dropped, so a spec file written for JOLT reads here too.
func Decode(data []byte) (any, error) {
	uncommented, err := stripComments(data)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(uncommented))
	dec.UseNumber()
	value, err := decodeValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("doc: trailing data after the top level value")
	}
	return value, nil
}

// DecodeReader is Decode for a reader that already holds the whole document.
func DecodeReader(r io.Reader) (any, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	return Decode(data)
}

// Clone returns a deep copy. Scalars are immutable and are returned as they
// are; objects and arrays are copied so that the same value from a spec can be
// written in more than one place without the places becoming one.
func Clone(value any) any {
	switch typed := value.(type) {
	case *Object:
		if typed == nil {
			return typed
		}
		cloned := NewObject()
		for _, key := range typed.keys {
			cloned.Set(key, Clone(typed.values[key]))
		}
		return cloned
	case *Array:
		if typed == nil {
			return typed
		}
		cloned := NewArray()
		for _, item := range typed.items {
			cloned.Append(Clone(item))
		}
		return cloned
	}
	return value
}

// Contains reports whether target is value itself or one of the objects and
// arrays reachable from it.
//
// It exists so that a write can refuse to make a document contain itself. JSON
// has no syntax for a cycle, so a document that contains itself cannot be
// written out: the marshaller recurses until the stack runs out, and in Go that
// is a fatal error rather than an error a caller can handle. The reference
// implementation builds such a document in the same places and then dies while
// serialising it, which is why there is no behaviour to copy; see semantics S21.
//
// Scalars are never containers, so a scalar target is never contained.
func Contains(value, target any) bool {
	if !isContainer(value) {
		return false
	}
	return reachable(value, target, make(map[any]bool))
}

func reachable(value, target any, visited map[any]bool) bool {
	switch typed := value.(type) {
	case *Object:
		if typed == nil {
			// A typed nil is written as null, so it holds nothing. Without this
			// guard Keys would dereference it.
			return false
		}
		if other, ok := target.(*Object); ok && typed == other {
			return true
		}
		if visited[typed] {
			// Not a tree. The answer is already known from the members that
			// were searched before this container was met again.
			return false
		}
		visited[typed] = true
		for _, key := range typed.keys {
			if reachable(typed.values[key], target, visited) {
				return true
			}
		}
	case *Array:
		if typed == nil {
			return false
		}
		if other, ok := target.(*Array); ok && typed == other {
			return true
		}
		if visited[typed] {
			return false
		}
		visited[typed] = true
		for _, item := range typed.items {
			if reachable(item, target, visited) {
				return true
			}
		}
	}
	return false
}

func isContainer(value any) bool {
	switch value.(type) {
	case *Object, *Array:
		return true
	}
	return false
}

// decodeValue reads one value, building Objects and Arrays rather than maps and
// slices so that member order survives.
func decodeValue(dec *json.Decoder) (any, error) {
	token, err := dec.Token()
	if err != nil {
		return nil, err
	}
	delim, isDelim := token.(json.Delim)
	if !isDelim {
		// string, json.Number, bool, nil
		return token, nil
	}
	switch delim {
	case '{':
		object := NewObject()
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return nil, err
			}
			name, ok := key.(string)
			if !ok {
				return nil, fmt.Errorf("doc: object key is %T, not a string", key)
			}
			value, err := decodeValue(dec)
			if err != nil {
				return nil, err
			}
			object.Set(name, value)
		}
		if _, err := dec.Token(); err != nil { // the closing '}'
			return nil, err
		}
		return object, nil
	case '[':
		array := NewArray()
		for dec.More() {
			value, err := decodeValue(dec)
			if err != nil {
				return nil, err
			}
			array.Append(value)
		}
		if _, err := dec.Token(); err != nil { // the closing ']'
			return nil, err
		}
		return array, nil
	}
	return nil, fmt.Errorf("doc: unexpected %q", delim)
}
