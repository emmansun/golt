// Package diff compares two decoded JSON documents and reports where they differ.
//
// It carries no knowledge of JOLT. The rules below are what a port has to
// satisfy, derived from what the reference implementation actually does.
package diff

import (
	"encoding/json"
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/emmansun/golt/internal/doc"
)

// Kind classifies a difference.
type Kind string

const (
	// KindMissing: the reference produced a member or element the port did not.
	KindMissing Kind = "missing"
	// KindExtra: the port produced something the reference did not.
	KindExtra Kind = "extra"
	// KindType: the two values are not the same JSON type.
	KindType Kind = "type"
	// KindLength: both are arrays, with different lengths.
	KindLength Kind = "length"
	// KindNumber: both are numbers that are not interchangeable.
	KindNumber Kind = "number"
	// KindValue: scalars of the same JSON type holding different values.
	KindValue Kind = "value"
)

// Difference is one place where got disagrees with want.
type Difference struct {
	// Path locates the value, rooted at "$", for example
	// $.data7.bigIntMulBigDec or $.list[2].
	Path string `json:"path"`
	Kind Kind   `json:"kind"`
	Want string `json:"want,omitempty"`
	Got  string `json:"got,omitempty"`
}

// Compare returns every place where got differs from want.
//
// The rules a port has to satisfy:
//
//   - Object member order is ignored. The reference implementation does not
//     guarantee it, so neither does this comparison.
//   - Array order is significant, as is length. A length difference is reported
//     once at the array rather than element by element, because the elements
//     have usually all moved.
//   - Numbers compare by exact value, not by the Go type carrying them:
//     json.Number("2"), int(2) and int64(2) are the same number. Exponent
//     spelling does not matter either, so a Java literal such as
//     1.5241578753238838E58 equals 1.5241578753238838e+58.
//   - Numbers must also agree on being integral or not. Integer 2 and Double 2.0
//     are equal in value but not interchangeable: the reference writes "2" for
//     one and "2.0" for the other, and a port that loses the distinction has
//     lost part of the contract.
//   - A document produced as nil is not the same as an empty object.
func Compare(want, got any) []Difference {
	var out []Difference
	compare("$", want, got, &out)
	return out
}

func compare(path string, want, got any, out *[]Difference) {
	switch w := want.(type) {
	case *doc.Object:
		g, ok := got.(*doc.Object)
		if !ok {
			add(out, path, KindType, "object", typeName(got))
			return
		}
		compareObjects(path, w, g, out)
	case *doc.Array:
		g, ok := got.(*doc.Array)
		if !ok {
			add(out, path, KindType, "array", typeName(got))
			return
		}
		if w.Len() != g.Len() {
			add(out, path, KindLength, strconv.Itoa(w.Len()), strconv.Itoa(g.Len()))
			return
		}
		for i := 0; i < w.Len(); i++ {
			elementWant, _ := w.At(i)
			elementGot, _ := g.At(i)
			compare(element(path, i), elementWant, elementGot, out)
		}
	case string:
		g, ok := got.(string)
		if !ok {
			add(out, path, KindType, typeName(want), typeName(got))
			return
		}
		if w != g {
			add(out, path, KindValue, describe(w), describe(g))
		}
	case bool:
		g, ok := got.(bool)
		if !ok {
			add(out, path, KindType, typeName(want), typeName(got))
			return
		}
		if w != g {
			add(out, path, KindValue, describe(w), describe(g))
		}
	case nil:
		if got != nil {
			add(out, path, KindValue, "null", describe(got))
		}
	default:
		n, ok := asNumber(want)
		if !ok {
			add(out, path, KindType, typeName(want), typeName(got))
			return
		}
		m, ok := asNumber(got)
		if !ok {
			add(out, path, KindType, n.describe(), typeName(got))
			return
		}
		if !n.equal(m) {
			add(out, path, KindNumber, n.describe(), m.describe())
		}
	}
}

func compareObjects(path string, want, got *doc.Object, out *[]Difference) {
	seen := make(map[string]struct{}, want.Len())
	keys := make([]string, 0, want.Len()+got.Len())
	for _, key := range want.Keys() {
		keys = append(keys, key)
		seen[key] = struct{}{}
	}
	for _, key := range got.Keys() {
		if _, ok := seen[key]; !ok {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)

	for _, key := range keys {
		w, inWant := want.Get(key)
		g, inGot := got.Get(key)
		switch {
		case !inGot:
			add(out, member(path, key), KindMissing, describe(w), "")
		case !inWant:
			add(out, member(path, key), KindExtra, "", describe(g))
		default:
			compare(member(path, key), w, g, out)
		}
	}
}

func add(out *[]Difference, path string, kind Kind, want, got string) {
	*out = append(*out, Difference{Path: path, Kind: kind, Want: want, Got: got})
}

// element appends an array index to a path: $.list[2].
func element(parent string, i int) string {
	return parent + "[" + strconv.Itoa(i) + "]"
}

// member appends an object key to a path, quoting it when it is not a plain
// identifier: $.foo, but $["a.b"].
func member(parent, key string) string {
	if plainIdentifier(key) {
		return parent + "." + key
	}
	return parent + "[" + strconv.Quote(key) + "]"
}

func plainIdentifier(key string) bool {
	if key == "" {
		return false
	}
	for _, r := range key {
		if r != '_' && r != '$' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// number is a JSON number reduced to what the comparison needs: an exact value,
// and whether it was written as an integer.
type number struct {
	text  string
	value *big.Rat // nil when the literal could not be parsed
	float bool
}

// asNumber reduces any of the number types a Go port is likely to carry.
//
// The integral/floating distinction comes from the Go type where there is one,
// because the literal alone is ambiguous: formatting float64(2) gives "2", which
// is exactly how an Integer is written.
func asNumber(v any) (number, bool) {
	var n number
	switch t := v.(type) {
	case json.Number:
		n.text = string(t)
		n.float = strings.ContainsAny(n.text, ".eE")
	case int:
		n.text = strconv.Itoa(t)
	case int32:
		n.text = strconv.FormatInt(int64(t), 10)
	case int64:
		n.text = strconv.FormatInt(t, 10)
	case uint:
		n.text = strconv.FormatUint(uint64(t), 10)
	case uint64:
		n.text = strconv.FormatUint(t, 10)
	case float32:
		n.text = strconv.FormatFloat(float64(t), 'g', -1, 32)
		n.float = true
	case float64:
		n.text = strconv.FormatFloat(t, 'g', -1, 64)
		n.float = true
	case *big.Int:
		if t == nil {
			return number{}, false
		}
		n.text = t.String()
	default:
		return number{}, false
	}
	if rat, ok := new(big.Rat).SetString(n.text); ok {
		n.value = rat
	}
	return n, true
}

func (n number) equal(o number) bool {
	if n.float != o.float {
		return false
	}
	if n.value != nil && o.value != nil {
		return n.value.Cmp(o.value) == 0
	}
	return n.text == o.text
}

// describe renders a number for the report, naming which side of the
// integral/floating line it falls on: "2 (integer)".
func (n number) describe() string {
	kind := "integer"
	if n.float {
		kind = "floating point"
	}
	return n.text + " (" + kind + ")"
}

const maxRendered = 96

// describe renders any value compactly for a report.
func describe(v any) string {
	if n, ok := asNumber(v); ok {
		return n.describe()
	}
	if v == nil {
		return "null"
	}
	encoded, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return truncate(string(encoded))
}

// typeName is describe without the value, used where only the shape matters.
func typeName(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case *doc.Object:
		return "object"
	case *doc.Array:
		return "array"
	case string:
		return "string"
	case bool:
		return "boolean"
	}
	if _, ok := asNumber(v); ok {
		return "number"
	}
	return fmt.Sprintf("%T", v)
}

func truncate(s string) string {
	if len(s) <= maxRendered {
		return s
	}
	return s[:maxRendered] + "…"
}
