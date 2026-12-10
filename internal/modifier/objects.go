package modifier

import (
	"encoding/json"
	"strings"

	"github.com/emmansun/golt/internal/doc"
)

// The conversion and clean-up functions.

// newToInteger, newToLong and newToDouble convert each member of a list, and
// keep the members that cannot be converted.
func newToInteger() function {
	return singleFunction(func(arg any) optional {
		if value, ok := toInteger(arg); ok {
			return present(intNumber(value).literal())
		}
		return absent()
	})
}

func newToLong() function {
	return singleFunction(func(arg any) optional {
		if value, ok := toLong(arg); ok {
			return present(longNumber(value).literal())
		}
		return absent()
	})
}

func newToDouble() function {
	return singleFunction(func(arg any) optional {
		if value, ok := toDouble(arg); ok {
			return present(doubleNumber(value).literal())
		}
		return absent()
	})
}

// newToBoolean reads the words "true" and "false", in any case, as booleans.
func newToBoolean() function {
	return singleFunction(func(arg any) optional {
		switch typed := arg.(type) {
		case bool:
			return present(typed)
		case string:
			switch {
			case strings.EqualFold(typed, "true"):
				return present(true)
			case strings.EqualFold(typed, "false"):
				return present(false)
			}
		}
		return absent()
	})
}

// newToString writes the text of a value. It never fails, because every value
// has a text.
func newToString() function {
	return singleFunction(func(arg any) optional {
		if text, isText := arg.(string); isText {
			return present(text)
		}
		return present(javaString(arg))
	})
}

// newSize counts the members of a list or an object, or the characters of a
// string. Given several arguments it counts those instead.
func newSize() function {
	return func(args []any) optional {
		if len(args) == 0 {
			return absent()
		}
		if len(args) > 1 {
			return present(intNumber(int32(len(args))).literal())
		}
		switch typed := args[0].(type) {
		case nil:
			return absent()
		case *doc.Array:
			return present(intNumber(int32(typed.Len())).literal())
		case *doc.Object:
			return present(intNumber(int32(typed.Len())).literal())
		case string:
			return present(intNumber(int32(len(typed))).literal())
		}
		return absent()
	}
}

// newSquashNulls removes the null members of a list or an object, in place, and
// returns what it was given.
func newSquashNulls() function {
	return squashFunction(func(arg any) optional {
		squashNulls(arg)
		return present(arg)
	})
}

// newRecursivelySquashNulls is squashNulls, all the way down.
func newRecursivelySquashNulls() function {
	return squashFunction(func(arg any) optional {
		recursivelySquashNulls(arg)
		return present(arg)
	})
}

// newSquashDuplicates removes the repeated members of a list, keeping the first
// of each, and returns a new list rather than the one it was given.
func newSquashDuplicates() function {
	return squashFunction(func(arg any) optional {
		list, isList := arg.(*doc.Array)
		if !isList {
			return present(arg)
		}
		unique := doc.NewArray()
		for _, item := range list.Items() {
			repeated := false
			for _, kept := range unique.Items() {
				if javaEquals(kept, item) {
					repeated = true
					break
				}
			}
			if !repeated {
				unique.Append(item)
			}
		}
		return present(unique)
	})
}

// squashNulls is Objects.squashNulls: it edits the container it is given.
func squashNulls(input any) {
	switch typed := input.(type) {
	case *doc.Array:
		for index := typed.Len() - 1; index >= 0; index-- {
			if item, _ := typed.At(index); item == nil {
				typed.RemoveAt(index)
			}
		}
	case *doc.Object:
		for _, key := range typed.Keys() {
			if member, _ := typed.Get(key); member == nil {
				typed.Delete(key)
			}
		}
	}
}

func recursivelySquashNulls(input any) {
	squashNulls(input)
	switch typed := input.(type) {
	case *doc.Array:
		for _, item := range typed.Items() {
			recursivelySquashNulls(item)
		}
	case *doc.Object:
		for _, key := range typed.Keys() {
			member, _ := typed.Get(key)
			recursivelySquashNulls(member)
		}
	}
}

// javaEquals is equals as the JVM means it, which is what distinct() compares
// with. A number is equal to another number with the same text, which is as
// close as a document that keeps its literals can come to Integer.equals.
func javaEquals(left, right any) bool {
	switch typed := left.(type) {
	case nil:
		return right == nil
	case string:
		other, ok := right.(string)
		return ok && typed == other
	case bool:
		other, ok := right.(bool)
		return ok && typed == other
	case json.Number:
		other, ok := right.(json.Number)
		return ok && typed == other
	case *doc.Array:
		other, ok := right.(*doc.Array)
		if !ok || typed.Len() != other.Len() {
			return false
		}
		for index, item := range typed.Items() {
			member, _ := other.At(index)
			if !javaEquals(item, member) {
				return false
			}
		}
		return true
	case *doc.Object:
		other, ok := right.(*doc.Object)
		if !ok || typed.Len() != other.Len() {
			return false
		}
		for _, key := range typed.Keys() {
			member, _ := typed.Get(key)
			otherMember, exists := other.Get(key)
			if !exists || !javaEquals(member, otherMember) {
				return false
			}
		}
		return true
	}
	return left == right
}
