package pathelement

import (
	"fmt"
	"strconv"
)

// arrayKind is what an "[...]" element does when it is evaluated.
type arrayKind int

const (
	// "[]" appends to the array.
	arrayAutoExpand arrayKind = iota
	// "[3]" writes a fixed index.
	arrayExplicit
	// "[&1]" uses the key matched one level up.
	arrayReference
	// "[#2]" uses how many children have matched two levels up.
	arrayHash
	// "[@(1,index)]" looks up a value and uses it as the index.
	arrayTranspose
)

// array is the "[...]" element. Shift only uses it on the right hand side,
// where an input array is matched by its index as if the index were an object
// key; a modifier may also use one on the left, which is the only spec that can
// name an index it wants to write.
type array struct {
	raw       string
	canonical string
	kind      arrayKind
	ref       reference
	transpose *transpose
	index     string
}

func newArray(key string) (*array, error) {
	if len(key) < 2 || key[0] != '[' || key[len(key)-1] != ']' {
		return nil, specError("invalid array element key: " + key)
	}
	if len(key) == 2 {
		return &array{raw: key, canonical: "[]", kind: arrayAutoExpand}, nil
	}
	meat := key[1 : len(key)-1]
	switch meat[0] {
	case '&':
		ref, err := parseReference('&', meat)
		if err != nil {
			return nil, err
		}
		return &array{raw: key, canonical: "[" + ref.canonical() + "]", kind: arrayReference, ref: ref}, nil
	case '#':
		ref, err := parsePathReference('#', meat)
		if err != nil {
			return nil, err
		}
		return &array{raw: key, canonical: "[" + ref.canonicalPath() + "]", kind: arrayHash, ref: ref}, nil
	case '@':
		transpose, err := ParseTranspose(meat)
		if err != nil {
			return nil, err
		}
		return &array{raw: key, canonical: "[" + transpose.CanonicalForm() + "]", kind: arrayTranspose, transpose: transpose}, nil
	default:
		index, ok := nonNegativeInteger(meat)
		if !ok {
			return nil, specError(fmt.Sprintf("bad explicit array index:%s from key:%s", meat, key))
		}
		return &array{raw: key, canonical: "[" + index + "]", kind: arrayExplicit, index: index}, nil
	}
}

func (a *array) RawKey() string        { return a.raw }
func (a *array) CanonicalForm() string { return a.canonical }

func (a *array) Evaluate(walked *WalkedPath) (string, bool) {
	switch a.kind {
	case arrayAutoExpand:
		return "[]", true
	case arrayExplicit:
		return a.index, true
	case arrayHash:
		step, ok := walked.FromEnd(a.ref.pathIndex)
		if !ok {
			return "", false
		}
		return strconv.Itoa(step.Matched.HashCount()), true
	case arrayTranspose:
		key, ok := a.transpose.Evaluate(walked)
		if !ok {
			return "", false
		}
		return nonNegativeInteger(key)
	default:
		step, ok := walked.FromEnd(a.ref.pathIndex)
		if !ok {
			return "", false
		}
		part, ok := step.Matched.SubKeyRef(a.ref.keyGroup)
		if !ok {
			return "", false
		}
		return nonNegativeInteger(part)
	}
}

// IsExplicitIndex reports whether the element names one index, as "[3]" does.
// A modifier rejects "[&1]" and "[]" on the left hand side.
func (a *array) IsExplicitIndex() bool { return a.kind == arrayExplicit }

// ExplicitIndex returns the index an explicit element names.
func (a *array) ExplicitIndex() (int, bool) {
	if a.kind != arrayExplicit {
		return 0, false
	}
	index, err := strconv.Atoi(a.index)
	if err != nil {
		return 0, false
	}
	return index, true
}

// Match matches one index of an array. It only succeeds when the level above was
// itself matched as an array index, because that is the only level that knows
// how many elements the array had on entry, and a modifier cannot write past
// that size without knowing it.
func (a *array) Match(key string, walked *WalkedPath) *MatchedElement {
	evaluated, ok := a.Evaluate(walked)
	if !ok || evaluated != key {
		return nil
	}
	last, ok := walked.Last()
	if !ok {
		return nil
	}
	origSize, ok := last.Matched.OrigSize()
	if !ok {
		return nil
	}
	return NewArrayMatched(evaluated, origSize)
}

// nonNegativeInteger returns the text of a non-negative integer, so that "007"
// survives as written, or false when the text is not one.
func nonNegativeInteger(text string) (string, bool) {
	value, err := strconv.Atoi(text)
	if err != nil || value < 0 {
		return "", false
	}
	return text, true
}
