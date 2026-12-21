package golt

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"unicode/utf8"
)

// CanonicalJSON returns the canonical JSON encoding of value.
//
// Two values encode to the same bytes when they mean the same JSON: whitespace
// and comments are already gone once the input is decoded, object members keep
// the order the document lists them in, array elements keep their order,
// strings use one fixed escaping, and number literals are written as they were
// read so that 2 and 2.0 stay distinct. The bytes are compact, with no spaces
// or newlines.
//
// The document model decodes to *Object, *Array, string, bool, json.Number and
// nil. A map[string]any or []any is also accepted, because a caller may build
// one without going through Decode; map members are sorted by key because a Go
// map has no order of its own. Scalars outside the model are handed to
// encoding/json, which refuses what JSON cannot write.
func CanonicalJSON(value any) ([]byte, error) {
	return appendCanonical(make([]byte, 0, 64), value)
}

// CanonicalHash returns the lowercase hexadecimal SHA-256 of CanonicalJSON.
//
// It is the content hash callers store beside a compiled spec or use to group
// duplicate subtrees in a lint report.
func CanonicalHash(value any) (string, error) {
	encoded, err := CanonicalJSON(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

func appendCanonical(dst []byte, value any) ([]byte, error) {
	switch typed := value.(type) {
	case nil:
		return append(dst, "null"...), nil
	case *Object:
		if typed == nil {
			return append(dst, "null"...), nil
		}
		dst = append(dst, '{')
		for index, key := range typed.Keys() {
			if index > 0 {
				dst = append(dst, ',')
			}
			dst = appendCanonicalString(dst, key)
			dst = append(dst, ':')
			member, _ := typed.Get(key)
			var err error
			if dst, err = appendCanonical(dst, member); err != nil {
				return nil, err
			}
		}
		return append(dst, '}'), nil
	case *Array:
		if typed == nil {
			return append(dst, "null"...), nil
		}
		dst = append(dst, '[')
		for index, item := range typed.Items() {
			if index > 0 {
				dst = append(dst, ',')
			}
			var err error
			if dst, err = appendCanonical(dst, item); err != nil {
				return nil, err
			}
		}
		return append(dst, ']'), nil
	case string:
		return appendCanonicalString(dst, typed), nil
	case json.Number:
		// An empty literal is written as 0, matching what the document writer
		// does for json.Number's zero value.
		literal := string(typed)
		if literal == "" {
			literal = "0"
		}
		if !validNumber(literal) {
			return nil, fmt.Errorf("golt: invalid number literal %q", literal)
		}
		return append(dst, literal...), nil
	case bool:
		if typed {
			return append(dst, "true"...), nil
		}
		return append(dst, "false"...), nil
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		dst = append(dst, '{')
		for index, key := range keys {
			if index > 0 {
				dst = append(dst, ',')
			}
			dst = appendCanonicalString(dst, key)
			dst = append(dst, ':')
			var err error
			if dst, err = appendCanonical(dst, typed[key]); err != nil {
				return nil, err
			}
		}
		return append(dst, '}'), nil
	case []any:
		dst = append(dst, '[')
		for index, item := range typed {
			if index > 0 {
				dst = append(dst, ',')
			}
			var err error
			if dst, err = appendCanonical(dst, item); err != nil {
				return nil, err
			}
		}
		return append(dst, ']'), nil
	}
	// Other Go values, such as int or float64, are not part of the document
	// model. encoding/json knows how to write them and which ones JSON refuses,
	// so defer to it rather than inventing a second answer.
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return append(dst, encoded...), nil
}

// appendCanonicalString writes s as a JSON string using one fixed escaping:
// quote, backslash and the control characters below 0x20 are escaped, invalid
// UTF-8 becomes U+FFFD, and every other rune is written as its UTF-8 bytes.
// Unlike encoding/json it does not escape <, >, & or U+2028, because those are
// presentation choices rather than differences in the JSON value.
func appendCanonicalString(dst []byte, s string) []byte {
	const hexDigits = "0123456789abcdef"
	dst = append(dst, '"')
	start := 0
	for index := 0; index < len(s); {
		c := s[index]
		if c < utf8.RuneSelf {
			if c >= 0x20 && c != '"' && c != '\\' {
				index++
				continue
			}
			dst = append(dst, s[start:index]...)
			dst = append(dst, '\\')
			switch c {
			case '"', '\\':
				dst = append(dst, c)
			case '\b':
				dst = append(dst, 'b')
			case '\f':
				dst = append(dst, 'f')
			case '\n':
				dst = append(dst, 'n')
			case '\r':
				dst = append(dst, 'r')
			case '\t':
				dst = append(dst, 't')
			default:
				dst = append(dst, 'u', '0', '0', hexDigits[c>>4], hexDigits[c&0xf])
			}
			index++
			start = index
			continue
		}
		r, size := utf8.DecodeRuneInString(s[index:])
		if r == utf8.RuneError && size == 1 {
			dst = append(dst, s[start:index]...)
			dst = append(dst, `\ufffd`...)
			index++
			start = index
			continue
		}
		index += size
	}
	dst = append(dst, s[start:]...)
	return append(dst, '"')
}

// validNumber reports whether literal is a JSON number, with the grammar the
// reader and encoding/json share.
func validNumber(literal string) bool {
	index := 0
	if index < len(literal) && literal[index] == '-' {
		index++
	}
	switch {
	case index < len(literal) && literal[index] == '0':
		index++
	case index < len(literal) && literal[index] >= '1' && literal[index] <= '9':
		for index < len(literal) && literal[index] >= '0' && literal[index] <= '9' {
			index++
		}
	default:
		return false
	}
	if index < len(literal) && literal[index] == '.' {
		index++
		if index >= len(literal) || literal[index] < '0' || literal[index] > '9' {
			return false
		}
		for index < len(literal) && literal[index] >= '0' && literal[index] <= '9' {
			index++
		}
	}
	if index < len(literal) && (literal[index] == 'e' || literal[index] == 'E') {
		index++
		if index < len(literal) && (literal[index] == '+' || literal[index] == '-') {
			index++
		}
		if index >= len(literal) || literal[index] < '0' || literal[index] > '9' {
			return false
		}
		for index < len(literal) && literal[index] >= '0' && literal[index] <= '9' {
			index++
		}
	}
	return index == len(literal)
}
