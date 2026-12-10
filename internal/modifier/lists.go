package modifier

import (
	"encoding/json"
	"math"
	"sort"
)

// The list functions.

// newFirstElement and newLastElement take an end of a list. The member may be
// null, and then null is what gets written.
func newFirstElement() function {
	return listFunction(func(args []any) optional {
		if len(args) == 0 {
			return absent()
		}
		return present(args[0])
	})
}

func newLastElement() function {
	return listFunction(func(args []any) optional {
		if len(args) == 0 {
			return absent()
		}
		return present(args[len(args)-1])
	})
}

// newElementAt takes the element at the index the first argument names.
func newElementAt() function {
	return argDrivenListFunction(isInteger, func(index any, args []any) optional {
		position, _ := integerArgument(index)
		if position < 0 || position >= len(args) {
			return absent()
		}
		return present(args[position])
	})
}

// newToList wraps a single value in a list, and passes a list through.
func newToList() function {
	return baseFunction(
		func(args []any) optional { return present(arrayOf(args)) },
		func(arg any) optional { return present(arrayOf([]any{arg})) },
	)
}

// newSort sorts a list. Only members that can be compared with each other can
// be sorted, so a list of mixed types is refused rather than given an arbitrary
// order.
func newSort() function {
	return baseFunction(
		func(args []any) optional {
			sorted, ok := sortedItems(args)
			if !ok {
				return absent()
			}
			return present(arrayOf(sorted))
		},
		func(arg any) optional { return present(arg) },
	)
}

// The kinds of value a sort can work with. Java compares within one Comparable
// type and throws when two of them do not agree, so a list has to be uniform.
const (
	sortNone = iota
	sortString
	sortBoolean
	sortInteger
	sortDouble
)

// sortKind classifies one member, or reports that it cannot be sorted at all.
func sortKind(value any) int {
	switch typed := value.(type) {
	case string:
		return sortString
	case bool:
		return sortBoolean
	case json.Number:
		parsed, ok := numberOfLiteral(string(typed))
		if !ok {
			return sortNone
		}
		if parsed.kind == numDouble || parsed.kind == numDecimal {
			return sortDouble
		}
		return sortInteger
	}
	return sortNone
}

func sortedItems(items []any) ([]any, bool) {
	category := sortNone
	for _, item := range items {
		kind := sortKind(item)
		if kind == sortNone || (category != sortNone && kind != category) {
			return nil, false
		}
		category = kind
	}

	sorted := make([]any, len(items))
	copy(sorted, items)
	sort.SliceStable(sorted, func(i, j int) bool { return less(sorted[i], sorted[j], category) })
	return sorted, true
}

func less(left, right any, category int) bool {
	switch category {
	case sortString:
		return left.(string) < right.(string)
	case sortBoolean:
		return !left.(bool) && right.(bool)
	case sortInteger:
		return compareIntegers(left, right) < 0
	case sortDouble:
		leftValue, _ := toDouble(left)
		rightValue, _ := toDouble(right)
		return compareDoubles(leftValue, rightValue) < 0
	}
	return false
}

// compareIntegers compares two whole numbers without going through a float, so
// that two values that differ in the last digit still compare as different.
func compareIntegers(left, right any) int {
	leftValue, _ := toNumber(left)
	rightValue, _ := toNumber(right)
	if leftValue.kind == numBigInt || rightValue.kind == numBigInt {
		return asBigInt(leftValue).Cmp(asBigInt(rightValue))
	}
	leftLong, rightLong := leftValue.longValue(), rightValue.longValue()
	switch {
	case leftLong < rightLong:
		return -1
	case leftLong > rightLong:
		return 1
	}
	return 0
}

// compareDoubles is Double.compare: NaN is greater than everything, and the two
// zeros are ordered.
func compareDoubles(left, right float64) int {
	switch {
	case left < right:
		return -1
	case left > right:
		return 1
	case left == right:
		if left == 0 {
			switch {
			case math.Signbit(left) && !math.Signbit(right):
				return -1
			case !math.Signbit(left) && math.Signbit(right):
				return 1
			}
		}
		return 0
	}
	// At least one of them is NaN.
	switch {
	case math.IsNaN(left) && math.IsNaN(right):
		return 0
	case math.IsNaN(left):
		return 1
	}
	return -1
}
