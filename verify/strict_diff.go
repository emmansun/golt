package verify

import (
	"encoding/json"
	"fmt"
	"math/big"
	"strconv"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/doc"
)

// Kinds of difference the strict comparison reports.
const (
	// DifferenceAdded: the after document has a member or element the before
	// document does not.
	DifferenceAdded = "added"
	// DifferenceRemoved: the before document has a member or element the after
	// document does not.
	DifferenceRemoved = "removed"
	// DifferenceType: the two values have different JSON kinds.
	DifferenceType = "type"
	// DifferenceLength: two arrays have different lengths.
	DifferenceLength = "length"
	// DifferenceOrder: two objects share the same members but list them in a
	// different order, or an array's elements differ in order.
	DifferenceOrder = "order"
	// DifferenceLiteral: two numbers mean the same value but were written
	// with different literals, such as 2 and 2.0.
	DifferenceLiteral = "literal"
	// DifferenceValue: two scalar values differ.
	DifferenceValue = "value"
)

// Difference is one place where the strict comparison found the two outputs
// different. Path is the JSON path from the document root, Before and After
// are the canonical text of the two sides (a value is omitted when that side
// has nothing at the path, and an order difference lists the member names of
// each object in that side's order).
type Difference struct {
	Path   string `json:"path"`
	Kind   string `json:"kind"`
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
}

// strictDiff compares two decoded documents with the semantics of
// golt.CanonicalJSON: object member order and array order are significant,
// number literals are compared as written, and every other value is compared
// by its decoded meaning. It is called only after the canonical bytes were
// found unequal, so it explains a difference rather than deciding equality.
func strictDiff(before, after any) []Difference {
	differences := make([]Difference, 0)
	appendDifferences("$", before, after, &differences)
	return differences
}

func appendDifferences(path string, before, after any, out *[]Difference) {
	before = normalizeNil(before)
	after = normalizeNil(after)
	switch typed := before.(type) {
	case *doc.Object:
		other, ok := after.(*doc.Object)
		if !ok {
			appendTypeDifference(path, before, after, out)
			return
		}
		compareObjects(path, typed, other, out)
	case *doc.Array:
		other, ok := after.(*doc.Array)
		if !ok {
			appendTypeDifference(path, before, after, out)
			return
		}
		compareArrays(path, typed, other, out)
	case nil:
		if after != nil {
			appendTypeDifference(path, before, after, out)
		}
	case string:
		other, ok := after.(string)
		if !ok {
			appendTypeDifference(path, before, after, out)
			return
		}
		if typed != other {
			appendDifference(out, DifferenceValue, path, quoteString(typed), quoteString(other))
		}
	case bool:
		other, ok := after.(bool)
		if !ok {
			appendTypeDifference(path, before, after, out)
			return
		}
		if typed != other {
			appendDifference(out, DifferenceValue, path, renderValue(typed), renderValue(other))
		}
	case json.Number:
		other, ok := after.(json.Number)
		if !ok {
			appendTypeDifference(path, before, after, out)
			return
		}
		beforeLiteral, afterLiteral := numberLiteral(typed), numberLiteral(other)
		if beforeLiteral == afterLiteral {
			return
		}
		kind := DifferenceValue
		if sameNumberValue(beforeLiteral, afterLiteral) {
			kind = DifferenceLiteral
		}
		appendDifference(out, kind, path, beforeLiteral, afterLiteral)
	default:
		compareByCanonicalText(path, before, after, out)
	}
}

func compareObjects(path string, before, after *doc.Object, out *[]Difference) {
	beforeKeys := before.Keys()
	afterKeys := after.Keys()
	afterMembers := make(map[string]bool, len(afterKeys))
	for _, key := range afterKeys {
		afterMembers[key] = true
	}
	beforeMembers := make(map[string]bool, len(beforeKeys))
	for _, key := range beforeKeys {
		beforeMembers[key] = true
	}
	commonBefore := make([]string, 0, len(beforeKeys))
	for _, key := range beforeKeys {
		if afterMembers[key] {
			commonBefore = append(commonBefore, key)
		}
	}
	commonAfter := make([]string, 0, len(afterKeys))
	for _, key := range afterKeys {
		if beforeMembers[key] {
			commonAfter = append(commonAfter, key)
		}
	}
	if !stringSlicesEqual(commonBefore, commonAfter) {
		appendDifference(out, DifferenceOrder, path, renderStrings(commonBefore), renderStrings(commonAfter))
	}
	for _, key := range beforeKeys {
		beforeValue, _ := before.Get(key)
		if !afterMembers[key] {
			appendDifference(out, DifferenceRemoved, memberPath(path, key), renderValue(beforeValue), "")
			continue
		}
		afterValue, _ := after.Get(key)
		appendDifferences(memberPath(path, key), beforeValue, afterValue, out)
	}
	for _, key := range afterKeys {
		if beforeMembers[key] {
			continue
		}
		afterValue, _ := after.Get(key)
		appendDifference(out, DifferenceAdded, memberPath(path, key), "", renderValue(afterValue))
	}
}

func compareArrays(path string, before, after *doc.Array, out *[]Difference) {
	beforeLen, afterLen := before.Len(), after.Len()
	if beforeLen != afterLen {
		appendDifference(out, DifferenceLength, path, strconv.Itoa(beforeLen), strconv.Itoa(afterLen))
	}
	common := beforeLen
	if afterLen < common {
		common = afterLen
	}
	for index := 0; index < common; index++ {
		beforeItem, _ := before.At(index)
		afterItem, _ := after.At(index)
		appendDifferences(indexPath(path, index), beforeItem, afterItem, out)
	}
	for index := common; index < beforeLen; index++ {
		item, _ := before.At(index)
		appendDifference(out, DifferenceRemoved, indexPath(path, index), renderValue(item), "")
	}
	for index := common; index < afterLen; index++ {
		item, _ := after.At(index)
		appendDifference(out, DifferenceAdded, indexPath(path, index), "", renderValue(item))
	}
}

func appendTypeDifference(path string, before, after any, out *[]Difference) {
	appendDifference(out, DifferenceType, path, renderValue(before), renderValue(after))
}

func appendDifference(out *[]Difference, kind, path, before, after string) {
	*out = append(*out, Difference{Path: path, Kind: kind, Before: before, After: after})
}

func compareByCanonicalText(path string, before, after any, out *[]Difference) {
	beforeText, beforeErr := golt.CanonicalJSON(before)
	afterText, afterErr := golt.CanonicalJSON(after)
	if beforeErr != nil || afterErr != nil {
		if renderFallback(before) != renderFallback(after) {
			appendDifference(out, DifferenceValue, path, renderFallback(before), renderFallback(after))
		}
		return
	}
	if string(beforeText) != string(afterText) {
		appendDifference(out, DifferenceValue, path, string(beforeText), string(afterText))
	}
}

func normalizeNil(value any) any {
	switch typed := value.(type) {
	case *doc.Object:
		if typed == nil {
			return nil
		}
	case *doc.Array:
		if typed == nil {
			return nil
		}
	}
	return value
}

func renderValue(value any) string {
	encoded, err := golt.CanonicalJSON(value)
	if err != nil {
		return renderFallback(value)
	}
	return string(encoded)
}

func renderFallback(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprint(value)
	}
	return string(encoded)
}

func quoteString(value string) string {
	encoded, err := golt.CanonicalJSON(value)
	if err != nil {
		return strconv.Quote(value)
	}
	return string(encoded)
}

func renderStrings(values []string) string {
	items := make([]any, len(values))
	for index, value := range values {
		items[index] = value
	}
	encoded, err := golt.CanonicalJSON(items)
	if err != nil {
		encoded, _ = json.Marshal(values)
	}
	return string(encoded)
}

func numberLiteral(number json.Number) string {
	if number == "" {
		return "0"
	}
	return string(number)
}

func sameNumberValue(before, after string) bool {
	beforeRat, okBefore := new(big.Rat).SetString(before)
	afterRat, okAfter := new(big.Rat).SetString(after)
	return okBefore && okAfter && beforeRat.Cmp(afterRat) == 0
}

func memberPath(parent, key string) string {
	if isPlainPathKey(key) {
		return parent + "." + key
	}
	return parent + "[" + strconv.Quote(key) + "]"
}

func indexPath(parent string, index int) string {
	return parent + "[" + strconv.Itoa(index) + "]"
}

func isPlainPathKey(key string) bool {
	if key == "" {
		return false
	}
	for _, r := range key {
		switch {
		case r == '_' || r == '$':
			continue
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			continue
		default:
			return false
		}
	}
	return true
}

func stringSlicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for index := range a {
		if a[index] != b[index] {
			return false
		}
	}
	return true
}
