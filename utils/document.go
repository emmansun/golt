package utils

import (
	"fmt"

	"github.com/emmansun/golt/internal/doc"
)

// RemoveRecursive deletes every member named key, at any depth, and mutates the
// document the way the reference implementation does.
//
// The reference looks the key up before removing it, so that it does not die on
// an immutable map. Go's documents are never immutable, and Delete already
// reports a key that is not there, so there is nothing to protect against and
// the lookup is not repeated.
func RemoveRecursive(document any, key string) {
	switch typed := document.(type) {
	case *doc.Object:
		if typed == nil {
			return
		}
		typed.Delete(key)
		// The keys are read after the delete, so the member that was just
		// removed is not walked, which is also the order the reference walks.
		for _, name := range typed.Keys() {
			member, _ := typed.Get(name)
			RemoveRecursive(member, key)
		}
	case *doc.Array:
		if typed == nil {
			return
		}
		for _, item := range typed.Items() {
			RemoveRecursive(item, key)
		}
	}
}

// IsVacantJson reports whether a document is a placeholder tree: an empty object
// or array, or containers whose every member is itself vacant.
//
// A scalar is not vacant, and neither is null — which is why a container holding
// a null counts as occupied. That is the reference's answer, not an oversight to
// correct here: { "a": null } is not vacant, while { "a": {} } is.
func IsVacantJson(value any) bool {
	switch typed := value.(type) {
	case *doc.Object:
		if typed == nil {
			return false
		}
		if typed.Len() == 0 {
			return true
		}
		for _, key := range typed.Keys() {
			member, _ := typed.Get(key)
			if !IsVacantJson(member) {
				return false
			}
		}
		return true
	case *doc.Array:
		if typed == nil {
			return false
		}
		if typed.Len() == 0 {
			return true
		}
		for _, item := range typed.Items() {
			if !IsVacantJson(item) {
				return false
			}
		}
		return true
	}
	return false
}

// IsBlankJson reports whether a document is an empty object, an empty array, or
// null.
//
// The difference from IsVacantJson is the depth: a blank document holds nothing
// at all, where a vacant one may hold layers of empty containers. This one also
// has no answer for a scalar — the reference throws from it, and the error says
// so here.
func IsBlankJson(value any) (bool, error) {
	switch typed := value.(type) {
	case nil:
		return true, nil
	case *doc.Object:
		if typed == nil {
			return true, nil
		}
		return typed.Len() == 0, nil
	case *doc.Array:
		return typed.Len() == 0, nil
	}
	return false, fmt.Errorf("%w: blank means an object, an array or nil, not a %T", ErrUnsupported, value)
}

// CompactJson removes the nulls and the empty containers from a document and
// returns it. It mutates its input the way the reference does.
//
// The rules are not symmetric, and the difference survives because a caller
// depends on it: in an object, a member whose value is null, an empty object or
// an empty array is deleted, while in an array only nulls are — an empty object
// that is an array element stays where it is. Removing an element shifts the ones
// after it, so the indices of a compacted array change; that is the reference's
// warning about destroying array order.
func CompactJson(source any) (any, error) {
	switch typed := source.(type) {
	case nil:
		return nil, nil
	case *doc.Object:
		if typed == nil {
			return typed, nil
		}
		compact(typed)
		return typed, nil
	case *doc.Array:
		if typed == nil {
			return typed, nil
		}
		compact(typed)
		return typed, nil
	}
	return nil, fmt.Errorf("%w: compaction walks an object or an array, not a %T", ErrUnsupported, source)
}

func compact(source any) {
	switch typed := source.(type) {
	case *doc.Object:
		for _, key := range typed.Keys() {
			value, _ := typed.Get(key)
			switch member := value.(type) {
			case *doc.Array:
				if member == nil || member.Len() == 0 {
					typed.Delete(key)
				} else {
					compact(member)
				}
			case *doc.Object:
				if member == nil || member.Len() == 0 {
					typed.Delete(key)
				} else {
					compact(member)
				}
			case nil:
				typed.Delete(key)
			}
		}
	case *doc.Array:
		for _, item := range typed.Items() {
			// A container that is a nil pointer writes as null, so it is not
			// walked; the loop below treats it as the null it stands for.
			switch item.(type) {
			case *doc.Array, *doc.Object:
				if !isNull(item) {
					compact(item)
				}
			}
		}
		// Backwards, so that removing one element does not move the ones that
		// are still to be looked at.
		for index := typed.Len() - 1; index >= 0; index-- {
			if item, _ := typed.At(index); isNull(item) {
				typed.RemoveAt(index)
			}
		}
	}
}

// isNull reports whether value is written as null: the nil interface, or a
// *doc.Object or *doc.Array that is a nil pointer. The two are the same thing in
// a document -- MarshalJSON writes both as null -- so anything that treats null
// as an absence has to treat them alike.
func isNull(value any) bool {
	switch typed := value.(type) {
	case *doc.Object:
		return typed == nil
	case *doc.Array:
		return typed == nil
	}
	return value == nil
}
