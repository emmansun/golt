package doc

import (
	"encoding/json"
	"fmt"
	"unicode/utf8"
)

// The document model's writer appends straight into one buffer and has its own
// string encoder, for two reasons. The old one built a bytes.Buffer and called
// json.Marshal for every key and every member, which allocated once per key,
// once per scalar and once more per nested container, and a document is mostly
// keys and scalars. And json.Marshal renders a string the way encoding/json
// does, HTML escapes included, which appendString copies on purpose: a caller
// that switches between a *Object and a map[string]any should not see the bytes
// change. encode_test.go pins that claim against json.Marshal itself.
//
// What is not written by hand is anything that is not part of the model. A
// caller may have stored a float64 or an int, and json.Marshal both knows how to
// write it and is where NaN and the two infinities are refused -- a refusal
// worth keeping exactly as it is.

// appendJSON appends the JSON encoding of value to dst.
func appendJSON(dst []byte, value any) ([]byte, error) {
	switch typed := value.(type) {
	case nil:
		return append(dst, "null"...), nil
	case *Object:
		if typed == nil {
			return append(dst, "null"...), nil
		}
		dst = append(dst, '{')
		for index, key := range typed.keys {
			if index > 0 {
				dst = append(dst, ',')
			}
			dst = appendString(dst, key)
			dst = append(dst, ':')
			var err error
			if dst, err = appendJSON(dst, typed.values[key]); err != nil {
				return nil, err
			}
		}
		return append(dst, '}'), nil
	case *Array:
		if typed == nil {
			return append(dst, "null"...), nil
		}
		dst = append(dst, '[')
		for index, item := range typed.items {
			if index > 0 {
				dst = append(dst, ',')
			}
			var err error
			if dst, err = appendJSON(dst, item); err != nil {
				return nil, err
			}
		}
		return append(dst, ']'), nil
	case string:
		return appendString(dst, typed), nil
	case json.Number:
		// The literal is what goes out, unchanged (S1), so it has to be a
		// number before it can be written as one. The zero value is the
		// exception: encoding/json has written it as 0 since Go 1.5, and the
		// writer this one replaced went through json.Marshal, so refusing the
		// empty literal would be a change in what a document encodes to.
		literal := string(typed)
		if literal == "" {
			literal = "0"
		}
		if !validNumber(literal) {
			return nil, fmt.Errorf("doc: invalid number literal %q", literal)
		}
		return append(dst, literal...), nil
	case bool:
		if typed {
			return append(dst, "true"...), nil
		}
		return append(dst, "false"...), nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return append(dst, encoded...), nil
}

// appendString appends s as a JSON string, spelled the way encoding/json spells
// one: <, > and & are escaped because a document may be served as HTML, U+2028
// and U+2029 because they are line breaks to a JavaScript reader, and a byte
// that is not valid UTF-8 becomes \ufffd rather than an error. DEL is left alone,
// and \b and \f have short escapes, which is what the encoder Go 1.26 ships by
// default writes; a build with GOEXPERIMENT=jsonv1 spells those two differently.
func appendString(dst []byte, s string) []byte {
	const hex = "0123456789abcdef"
	dst = append(dst, '"')
	start := 0
	for index := 0; index < len(s); {
		if c := s[index]; c < utf8.RuneSelf {
			if c >= 0x20 && c != '"' && c != '\\' && c != '<' && c != '>' && c != '&' {
				index++
				continue
			}
			dst = append(dst, s[start:index]...)
			dst = append(dst, '\\')
			switch c {
			case '\\', '"':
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
				dst = append(dst, 'u', '0', '0', hex[c>>4], hex[c&0xf])
			}
			index++
			start = index
			continue
		}
		r, size := utf8.DecodeRuneInString(s[index:])
		if r == utf8.RuneError && size == 1 {
			dst = append(dst, s[start:index]...)
			dst = append(dst, `\ufffd`...)
			index += size
			start = index
			continue
		}
		if r == '\u2028' || r == '\u2029' {
			dst = append(dst, s[start:index]...)
			dst = append(dst, '\\', 'u', '2', '0', '2', hex[r&0xf])
			index += size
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
		for index < len(literal) && isDigit(literal[index]) {
			index++
		}
	default:
		return false
	}
	if index < len(literal) && literal[index] == '.' {
		index++
		if index >= len(literal) || !isDigit(literal[index]) {
			return false
		}
		for index < len(literal) && isDigit(literal[index]) {
			index++
		}
	}
	if index < len(literal) && (literal[index] == 'e' || literal[index] == 'E') {
		index++
		if index < len(literal) && (literal[index] == '+' || literal[index] == '-') {
			index++
		}
		if index >= len(literal) || !isDigit(literal[index]) {
			return false
		}
		for index < len(literal) && isDigit(literal[index]) {
			index++
		}
	}
	return index == len(literal)
}
