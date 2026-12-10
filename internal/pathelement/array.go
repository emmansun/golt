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

// array is the "[...]" element. It is only meaningful on the right hand side:
// input arrays are matched by their index as if they were object keys.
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

// Match never matches, and that is faithful: the reference implementation only
// matches an array element when the level above it was itself matched as an
// array element, and that flag can never be set, because nothing sets it at the
// root. An index on the left is therefore dead spec, which the reference
// silently ignores rather than reporting.
func (a *array) Match(string, *WalkedPath) *MatchedElement { return nil }

// nonNegativeInteger returns the text of a non-negative integer, so that "007"
// survives as written, or false when the text is not one.
func nonNegativeInteger(text string) (string, bool) {
	value, err := strconv.Atoi(text)
	if err != nil || value < 0 {
		return "", false
	}
	return text, true
}
