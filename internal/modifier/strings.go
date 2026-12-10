package modifier

import (
	"strings"
	"unicode/utf8"

	"github.com/emmansun/golt/internal/javaregex"
)

// The string functions. Each one converts what it can and reports nothing when
// it cannot, because a modifier treats "could not convert" as "do not write".

// newToLower lower cases a string.
func newToLower() function {
	return singleFunction(func(arg any) optional {
		text, ok := arg.(string)
		if !ok {
			return absent()
		}
		return present(strings.ToLower(text))
	})
}

// newToUpper upper cases a string.
func newToUpper() function {
	return singleFunction(func(arg any) optional {
		text, ok := arg.(string)
		if !ok {
			return absent()
		}
		return present(strings.ToUpper(text))
	})
}

// newTrim strips the characters a Java String.trim strips: everything up to and
// including the space, which is narrower than the Unicode whitespace a Go
// TrimSpace would take.
func newTrim() function {
	return singleFunction(func(arg any) optional {
		text, ok := arg.(string)
		if !ok {
			return absent()
		}
		return present(strings.TrimFunc(text, func(r rune) bool { return r <= ' ' }))
	})
}

// newConcat appends the text of every argument.
func newConcat() function {
	return listFunction(func(args []any) optional {
		var builder strings.Builder
		for _, arg := range args {
			if arg != nil {
				builder.WriteString(javaString(arg))
			}
		}
		return present(builder.String())
	})
}

// newJoin is concat with a separator, which is the first argument. An empty
// member does not get a separator of its own, so a list with a hole in it does
// not produce two separators in a row.
func newJoin() function {
	return argDrivenListFunction(isString, func(separator any, args []any) optional {
		text := separator.(string)
		var builder strings.Builder
		for index, arg := range args {
			if arg == nil {
				continue
			}
			member := javaString(arg)
			if member == "" {
				continue
			}
			builder.WriteString(member)
			if index < len(args)-1 {
				builder.WriteString(text)
			}
		}
		return present(builder.String())
	})
}

// newSplit splits a string on a separator, which is a regular expression, the
// way String.split reads it. Trailing empty parts are dropped, as that method
// drops them.
func newSplit() function {
	return argDrivenSingleFunction(isString, func(separator, source any) optional {
		text, ok := source.(string)
		if !ok {
			return absent()
		}
		parts, ok := splitText(text, separator.(string))
		if !ok {
			return absent()
		}
		items := make([]any, len(parts))
		for i, part := range parts {
			items[i] = part
		}
		return present(arrayOf(items))
	})
}

func splitText(text, separator string) ([]string, bool) {
	if text == "" {
		// The one case where the empty trailing parts are not dropped.
		return []string{""}, true
	}
	pattern, err := javaregex.Compile(separator)
	if err != nil {
		return nil, false
	}
	parts := pattern.Split(text, -1)
	for len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts, true
}

// newSubstring takes the characters from start up to, but not including, end.
func newSubstring() function {
	return listFunction(func(args []any) optional {
		if len(args) != 3 {
			return absent()
		}
		text, ok := args[0].(string)
		if !ok {
			return absent()
		}
		start, ok := integerArgument(args[1])
		if !ok {
			return absent()
		}
		end, ok := integerArgument(args[2])
		if !ok {
			return absent()
		}
		if start >= end || start < 0 || end < 1 || end > len(text) {
			return absent()
		}
		return present(text[start:end])
	})
}

// newLeftPad and newRightPad pad a string out to a width with one filler
// character. The width is capped, because a spec that asks for a million
// characters is a mistake rather than an instruction.
func newLeftPad() function  { return newPad(true) }
func newRightPad() function { return newPad(false) }

func newPad(left bool) function {
	return argDrivenListFunction(isString, func(source any, args []any) optional {
		if len(args) < 2 {
			return absent()
		}
		width, ok := integerArgument(args[0])
		if !ok {
			return absent()
		}
		filler, ok := args[1].(string)
		if !ok || utf8.RuneCountInString(filler) != 1 {
			return absent()
		}
		if width <= 0 || width > 500 {
			return absent()
		}
		text := source.(string)
		if int(width) <= utf8.RuneCountInString(text) {
			return present(text)
		}
		padding := strings.Repeat(filler, int(width)-utf8.RuneCountInString(text))
		if left {
			return present(padding + text)
		}
		return present(text + padding)
	})
}

// newReplace replaces every occurrence of one literal with another.
func newReplace() function {
	return listFunction(func(args []any) optional {
		if len(args) != 3 {
			return absent()
		}
		source, ok := args[0].(string)
		if !ok {
			return absent()
		}
		target, ok := args[1].(string)
		if !ok {
			return absent()
		}
		replacement, ok := args[2].(string)
		if !ok {
			return absent()
		}
		return present(strings.ReplaceAll(source, target, replacement))
	})
}

// newReplaceAll replaces every match of a regular expression, in the replacement
// syntax String.replaceAll uses.
func newReplaceAll() function {
	return listFunction(func(args []any) optional {
		if len(args) != 3 {
			return absent()
		}
		source, ok := args[0].(string)
		if !ok {
			return absent()
		}
		pattern, ok := args[1].(string)
		if !ok {
			return absent()
		}
		replacement, ok := args[2].(string)
		if !ok {
			return absent()
		}
		compiled, err := javaregex.Compile(pattern)
		if err != nil {
			return absent()
		}
		template, err := javaregex.Replacement(replacement)
		if err != nil {
			return absent()
		}
		return present(compiled.ReplaceAllString(source, template))
	})
}
