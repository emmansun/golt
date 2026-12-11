package utils

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/emmansun/golt/internal/doc"
)

// ListKeyChains returns the path to every leaf of source, as the reference's
// listKeyChains does.
//
// A leaf is a member that is not a container, and also an empty container: it
// holds nothing below it, so the path stops there. The paths come back in
// document order. A source that is neither an object nor an array has no leaves
// to name and answers an empty list.
func ListKeyChains(source any) [][]any {
	chains := [][]any{}
	switch typed := source.(type) {
	case *doc.Object:
		if typed == nil {
			return chains
		}
		for _, key := range typed.Keys() {
			member, _ := typed.Get(key)
			chains = append(chains, ListKeyChainsFrom(key, member)...)
		}
	case *doc.Array:
		if typed == nil {
			return chains
		}
		for index, item := range typed.Items() {
			chains = append(chains, ListKeyChainsFrom(index, item)...)
		}
	}
	return chains
}

// ListKeyChainsFrom is ListKeyChains with the first step already taken: it names
// the paths below one member, each starting with key.
//
// The reference declares it as a second listKeyChains, which Java allows and Go
// does not. Its behaviour is the one to notice: when value has no leaves of its
// own — a scalar, null, or an empty container — the path is just key, so the
// empty container is named as a leaf rather than disappearing.
func ListKeyChainsFrom(key, value any) [][]any {
	children := ListKeyChains(value)
	if len(children) == 0 {
		return [][]any{{key}}
	}
	chains := make([][]any, 0, len(children))
	for _, child := range children {
		chain := make([]any, len(child)+1)
		chain[0] = key
		copy(chain[1:], child)
		chains = append(chains, chain)
	}
	return chains
}

// ToSimpleTraversrPath writes a path the way a SimpleTraversr spec reads it: a
// member name stands alone, an index is written in brackets, and every step but
// the last is followed by a dot.
//
// The dot comes after an index as well, so the path to the first element of the
// array under b is spelled "a.b.[0]" and not "a.b[0]". That is what the
// reference writes, and the spec language reads it back; the round trip in the
// test checks that reading, rather than tidying the spelling into a shape the
// reference does not produce.
//
// Only strings and ints are path elements, which is what the reference accepts;
// anything else is reported rather than rendered, since there is no syntax for it
// that the spec language would read back.
func ToSimpleTraversrPath(path []any) (string, error) {
	var builder strings.Builder
	for index, step := range path {
		switch typed := step.(type) {
		case string:
			builder.WriteString(typed)
		case int:
			builder.WriteByte('[')
			builder.WriteString(strconv.Itoa(typed))
			builder.WriteByte(']')
		default:
			return "", fmt.Errorf("%w: a path element is a %T, and only a string member name or an int index has a spelling", ErrUnsupported, step)
		}
		if index+1 < len(path) {
			builder.WriteByte('.')
		}
	}
	return builder.String(), nil
}
