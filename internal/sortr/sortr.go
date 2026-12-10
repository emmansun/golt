// Package sortr sorts a document so that its serialised form is deterministic.
//
// The reference implementation sorts every object it meets into a new map and
// leaves lists in their order, because sorting a list would change what it
// means. It works on a copy: the document that arrives is not touched.
package sortr

import (
	"sort"
	"strings"
	"unicode/utf16"

	"github.com/emmansun/golt/internal/doc"
)

// Sort returns a copy of value with every object's members in sorted order.
func Sort(value any) any {
	switch typed := value.(type) {
	case *doc.Object:
		keys := typed.Keys()
		sort.SliceStable(keys, func(i, j int) bool { return less(keys[i], keys[j]) })
		ordered := doc.NewObject()
		for _, key := range keys {
			sub, _ := typed.Get(key)
			ordered.Set(key, Sort(sub))
		}
		return ordered
	case *doc.Array:
		ordered := doc.NewArray()
		for index := 0; index < typed.Len(); index++ {
			sub, _ := typed.At(index)
			ordered.Append(Sort(sub))
		}
		return ordered
	}
	return value
}

// less is the order the reference implementation uses: a key that starts with
// "~" sorts before one that does not, and otherwise the keys compare as Java's
// String.compareTo compares them.
//
// That last part is not the same as comparing bytes. Java orders strings by
// UTF-16 code unit, so a supplementary character (a surrogate pair) sorts before
// U+E000..U+FFFF, whereas its UTF-8 bytes sort after them.
func less(a, b string) bool {
	aTilde := strings.HasPrefix(a, "~")
	bTilde := strings.HasPrefix(b, "~")
	if aTilde != bTilde {
		return aTilde
	}
	return compareUTF16(a, b) < 0
}

func compareUTF16(a, b string) int {
	left := utf16.Encode([]rune(a))
	right := utf16.Encode([]rune(b))
	for i := 0; i < len(left) && i < len(right); i++ {
		switch {
		case left[i] < right[i]:
			return -1
		case left[i] > right[i]:
			return 1
		}
	}
	switch {
	case len(left) < len(right):
		return -1
	case len(left) > len(right):
		return 1
	}
	return 0
}
