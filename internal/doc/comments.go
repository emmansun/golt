package doc

import (
	"bytes"
	"fmt"
)

// stripComments replaces // and /* */ comments with a single space, which is
// how Jackson reads a document once ALLOW_COMMENTS is on. That is not a
// convenience of the test suite: the reference implementation's own JsonUtils
// turns the feature on, 63 of its 164 fixtures carry comments, and a spec file
// written for JOLT therefore may too.
//
// A comment is replaced rather than deleted so that "1/*c*/2" stays the two
// tokens Jackson sees, and the decoder refuses it, instead of becoming the
// number 12. What is inside a string is copied untouched, escapes included, so
// "http://example.com" is a value and not a comment.
func stripComments(data []byte) ([]byte, error) {
	out := make([]byte, 0, len(data))
	for index := 0; index < len(data); {
		switch {
		case data[index] == '"':
			end, ok := stringEnd(data, index)
			if !ok {
				// An unterminated string is a syntax error, and the decoder says
				// so with a better message than this pass could. Copy the rest.
				out = append(out, data[index:]...)
				return out, nil
			}
			out = append(out, data[index:end]...)
			index = end
		case data[index] == '/' && index+1 < len(data) && data[index+1] == '/':
			index += 2
			for index < len(data) && data[index] != '\n' && data[index] != '\r' {
				index++
			}
			out = append(out, ' ')
		case data[index] == '/' && index+1 < len(data) && data[index+1] == '*':
			// The first "*/" closes the comment; a "/*" inside it is text, the way
			// Jackson reads a block comment, because Jackson does not nest them.
			end := bytes.Index(data[index+2:], []byte("*/"))
			if end < 0 {
				return nil, fmt.Errorf("doc: comment opened at byte %d is never closed", index)
			}
			index += 2 + end + 2
			out = append(out, ' ')
		default:
			out = append(out, data[index])
			index++
		}
	}
	return out, nil
}

// stringEnd returns the offset just past the quote that closes the string
// starting at index, or false when the string never closes.
func stringEnd(data []byte, index int) (int, bool) {
	for at := index + 1; at < len(data); at++ {
		switch data[at] {
		case '\\':
			at++
		case '"':
			return at + 1, true
		}
	}
	return 0, false
}
