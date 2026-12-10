package javaregex

import (
	"fmt"
	"strings"
)

// Replacement translates a java.util.regex replacement string into the template
// Go's regexp package reads.
//
// The two spell the same thing differently, and the difference bites: Java's
// "$1abc" is group one followed by "abc", while Go reads the longest name it
// can, which here is a group called "1abc" and therefore nothing at all. A
// backslash escapes the character after it in Java; in Go it is a literal
// backslash. So "$g" becomes "${g}", a backslash goes away, and a "$" that
// starts neither is refused, because Java refuses it too.
func Replacement(text string) (string, error) {
	var builder strings.Builder
	for index := 0; index < len(text); index++ {
		switch text[index] {
		case '\\':
			if index+1 == len(text) {
				return "", fmt.Errorf("javaregex: %w: a replacement cannot end with a backslash", ErrOutsideSubset)
			}
			index++
			writeLiteral(&builder, text[index])
		case '$':
			next := index + 1
			if next == len(text) {
				return "", fmt.Errorf("javaregex: %w: a replacement cannot end with a $", ErrOutsideSubset)
			}
			if text[next] == '{' {
				end := strings.IndexByte(text[next:], '}')
				if end < 0 {
					return "", fmt.Errorf("javaregex: %w: a named group reference has to be closed with }", ErrOutsideSubset)
				}
				builder.WriteString(text[index : next+end+1])
				index = next + end
				continue
			}
			if !isDigit(text[next]) {
				return "", fmt.Errorf("javaregex: %w: $%c is neither a group number nor a named group", ErrOutsideSubset, text[next])
			}
			end := next
			for end < len(text) && isDigit(text[end]) {
				end++
			}
			builder.WriteString("${" + text[next:end] + "}")
			index = end - 1
		default:
			writeLiteral(&builder, text[index])
		}
	}
	return builder.String(), nil
}

// writeLiteral writes one character of a replacement for Go's template reader,
// which treats a "$" as the start of a reference.
func writeLiteral(builder *strings.Builder, char byte) {
	if char == '$' {
		builder.WriteString("$$")
		return
	}
	builder.WriteByte(char)
}

func isDigit(char byte) bool { return char >= '0' && char <= '9' }
