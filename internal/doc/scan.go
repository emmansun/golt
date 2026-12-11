package doc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"unicode/utf16"
	"unicode/utf8"
)

// maxDepth is encoding/json's nesting limit, for its two reasons: a document of
// nothing but '[' would otherwise recurse once per byte until the stack runs
// out, and the fuzz target compares this reader against encoding/json, so the
// two have to agree about how deep is too deep.
const maxDepth = 10000

// containerHint is how much room the scanner asks for when it opens an object
// or an array. It cannot know the count before it has read it, and a spec node
// holds a handful of members, so this is the size that saves a growth without
// reserving much for a document full of small containers.
const containerHint = 4

// scanner reads one JSON value into the document model.
//
// It exists because json.Decoder.Token was the slowest thing in the library: it
// calls Decode for every scalar it hands out, so a document paid one reflection
// call per token. Reading the bytes here costs the same walk without the
// reflection, and it lets a comment be skipped where it is met instead of in a
// copied-and-rewritten buffer first.
//
// The reader accepts exactly what encoding/json accepts, and comments on top;
// decode_fuzz_test.go is what holds that claim down.
type scanner struct {
	data  []byte
	pos   int
	depth int
}

// decode reads the whole document and refuses anything after it, so that two
// documents in one buffer are a mistake rather than a reading.
func (s *scanner) decode() (any, error) {
	if err := s.skipSpace(); err != nil {
		return nil, err
	}
	if s.pos >= len(s.data) {
		return nil, io.EOF
	}
	value, err := s.value()
	if err != nil {
		return nil, err
	}
	if err := s.skipSpace(); err != nil {
		return nil, err
	}
	if s.pos < len(s.data) {
		return nil, fmt.Errorf("doc: trailing data after the top level value at byte %d", s.pos)
	}
	return value, nil
}

// skipSpace moves past whitespace and comments. Comments are legal wherever
// whitespace is, and nowhere else, which is how Jackson reads a document with
// ALLOW_COMMENTS on. That is not a convenience of the test suite: the reference
// implementation's own JsonUtils turns the feature on, so a spec file written
// for JOLT may carry a note next to a member.
//
// Skipping rather than replacing keeps "1/*c*/2" two tokens, which is what
// Jackson sees and therefore a mistake the reader can name, instead of one
// number of twelve.
func (s *scanner) skipSpace() error {
	for s.pos < len(s.data) {
		switch s.data[s.pos] {
		case ' ', '\t', '\n', '\r':
			s.pos++
		case '/':
			if err := s.skipComment(); err != nil {
				return err
			}
		default:
			return nil
		}
	}
	return nil
}

func (s *scanner) skipComment() error {
	begin := s.pos
	if begin+1 >= len(s.data) {
		return fmt.Errorf("doc: invalid character %q at byte %d, which starts no comment", rune(s.data[begin]), begin)
	}
	switch s.data[begin+1] {
	case '/':
		s.pos += 2
		for s.pos < len(s.data) && s.data[s.pos] != '\n' && s.data[s.pos] != '\r' {
			s.pos++
		}
		return nil
	case '*':
		// The first "*/" closes the comment; a "/*" inside it is text, because
		// Jackson does not nest them.
		offset := bytes.Index(s.data[begin+2:], []byte("*/"))
		if offset < 0 {
			return fmt.Errorf("doc: comment opened at byte %d is never closed", begin)
		}
		s.pos = begin + 2 + offset + 2
		return nil
	}
	return fmt.Errorf("doc: invalid character %q at byte %d, which starts no comment", rune(s.data[begin+1]), begin+1)
}

// value reads one value. The caller has already seen that there is a byte here.
func (s *scanner) value() (any, error) {
	switch c := s.data[s.pos]; {
	case c == '{':
		return s.object()
	case c == '[':
		return s.array()
	case c == '"':
		text, err := s.text()
		if err != nil {
			return nil, err
		}
		return text, nil
	case c == 't':
		return s.literal("true", true)
	case c == 'f':
		return s.literal("false", false)
	case c == 'n':
		return s.literal("null", nil)
	case c == '-' || (c >= '0' && c <= '9'):
		return s.number()
	}
	return nil, fmt.Errorf("doc: invalid character %q looking for beginning of value at byte %d", rune(s.data[s.pos]), s.pos)
}

// literal reads true, false or null, which the first byte has already chosen.
func (s *scanner) literal(word string, value any) (any, error) {
	for offset := 0; offset < len(word); offset++ {
		at := s.pos + offset
		if at >= len(s.data) {
			return nil, io.ErrUnexpectedEOF
		}
		if s.data[at] != word[offset] {
			return nil, fmt.Errorf("doc: invalid character %q in literal %s at byte %d", rune(s.data[at]), word, at)
		}
	}
	s.pos += len(word)
	return value, nil
}

// number reads a number and keeps its text: the reference implementation writes
// 2 for an Integer and 2.0 for a Double, so no literal may be rounded in
// passing.
func (s *scanner) number() (any, error) {
	begin := s.pos
	if s.data[s.pos] == '-' {
		s.pos++
		if s.pos >= len(s.data) {
			return nil, io.ErrUnexpectedEOF
		}
	}
	switch c := s.data[s.pos]; {
	case c == '0':
		s.pos++
	case c >= '1' && c <= '9':
		s.pos++
		for s.pos < len(s.data) && isDigit(s.data[s.pos]) {
			s.pos++
		}
	default:
		return nil, fmt.Errorf("doc: invalid character %q in numeric literal at byte %d", rune(c), s.pos)
	}
	if s.pos < len(s.data) && s.data[s.pos] == '.' {
		s.pos++
		if s.pos >= len(s.data) {
			return nil, io.ErrUnexpectedEOF
		}
		if !isDigit(s.data[s.pos]) {
			return nil, fmt.Errorf("doc: invalid character %q after decimal point in numeric literal at byte %d", rune(s.data[s.pos]), s.pos)
		}
		for s.pos < len(s.data) && isDigit(s.data[s.pos]) {
			s.pos++
		}
	}
	if s.pos < len(s.data) && (s.data[s.pos] == 'e' || s.data[s.pos] == 'E') {
		s.pos++
		if s.pos < len(s.data) && (s.data[s.pos] == '+' || s.data[s.pos] == '-') {
			s.pos++
		}
		if s.pos >= len(s.data) {
			return nil, io.ErrUnexpectedEOF
		}
		if !isDigit(s.data[s.pos]) {
			return nil, fmt.Errorf("doc: invalid character %q in exponent of numeric literal at byte %d", rune(s.data[s.pos]), s.pos)
		}
		for s.pos < len(s.data) && isDigit(s.data[s.pos]) {
			s.pos++
		}
	}
	return json.Number(s.data[begin:s.pos]), nil
}

func (s *scanner) object() (any, error) {
	if err := s.enter(); err != nil {
		return nil, err
	}
	defer s.leave()

	s.pos++ // the opening '{'
	object := NewObjectSize(containerHint)
	if err := s.skipSpace(); err != nil {
		return nil, err
	}
	if s.pos < len(s.data) && s.data[s.pos] == '}' {
		s.pos++
		return object, nil
	}
	for {
		if s.pos >= len(s.data) {
			return nil, io.ErrUnexpectedEOF
		}
		if s.data[s.pos] != '"' {
			return nil, fmt.Errorf("doc: invalid character %q looking for beginning of object key string at byte %d", rune(s.data[s.pos]), s.pos)
		}
		name, err := s.text()
		if err != nil {
			return nil, err
		}
		if err := s.expect(':', "after object key"); err != nil {
			return nil, err
		}
		if err := s.skipSpace(); err != nil {
			return nil, err
		}
		if s.pos >= len(s.data) {
			return nil, io.ErrUnexpectedEOF
		}
		value, err := s.value()
		if err != nil {
			return nil, err
		}
		object.Set(name, value)
		if err := s.skipSpace(); err != nil {
			return nil, err
		}
		if s.pos >= len(s.data) {
			return nil, io.ErrUnexpectedEOF
		}
		switch s.data[s.pos] {
		case '}':
			s.pos++
			return object, nil
		case ',':
			s.pos++
			if err := s.skipSpace(); err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("doc: invalid character %q after object key:value pair at byte %d", rune(s.data[s.pos]), s.pos)
		}
	}
}

func (s *scanner) array() (any, error) {
	if err := s.enter(); err != nil {
		return nil, err
	}
	defer s.leave()

	s.pos++ // the opening '['
	array := NewArraySize(containerHint)
	if err := s.skipSpace(); err != nil {
		return nil, err
	}
	if s.pos < len(s.data) && s.data[s.pos] == ']' {
		s.pos++
		return array, nil
	}
	for {
		if s.pos >= len(s.data) {
			return nil, io.ErrUnexpectedEOF
		}
		value, err := s.value()
		if err != nil {
			return nil, err
		}
		array.Append(value)
		if err := s.skipSpace(); err != nil {
			return nil, err
		}
		if s.pos >= len(s.data) {
			return nil, io.ErrUnexpectedEOF
		}
		switch s.data[s.pos] {
		case ']':
			s.pos++
			return array, nil
		case ',':
			s.pos++
			if err := s.skipSpace(); err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("doc: invalid character %q after array element at byte %d", rune(s.data[s.pos]), s.pos)
		}
	}
}

// expect skips space and requires one particular byte, which is how the two
// places that want a colon or a closing bracket say so.
func (s *scanner) expect(want byte, where string) error {
	if err := s.skipSpace(); err != nil {
		return err
	}
	if s.pos >= len(s.data) {
		return io.ErrUnexpectedEOF
	}
	if s.data[s.pos] != want {
		return fmt.Errorf("doc: invalid character %q %s at byte %d", rune(s.data[s.pos]), where, s.pos)
	}
	s.pos++
	return nil
}

func (s *scanner) enter() error {
	s.depth++
	if s.depth > maxDepth {
		return fmt.Errorf("doc: exceeded max depth of %d", maxDepth)
	}
	return nil
}

func (s *scanner) leave() { s.depth-- }

// text reads a string. Escapes must be spelled the way JSON spells them, and a
// control character is refused, while invalid UTF-8 is not an error: it is
// repaired to U+FFFD, which is what encoding/json stores and therefore what the
// model has to hold for the two readings to agree.
func (s *scanner) text() (string, error) {
	begin := s.pos + 1
	end, plain, err := s.scanString(begin)
	if err != nil {
		return "", err
	}
	raw := s.data[begin:end]
	if plain {
		return string(raw), nil
	}
	return unescape(raw), nil
}

// scanString walks from just past the opening quote to the closing one, and
// reports whether the bytes in between are already the value. Anything that
// would have to be rewritten — an escape, or a byte that is not valid UTF-8 —
// makes the answer no, and unescape takes over.
func (s *scanner) scanString(start int) (end int, plain bool, err error) {
	plain = true
	for index := start; index < len(s.data); {
		c := s.data[index]
		switch {
		case c == '"':
			s.pos = index + 1
			return index, plain, nil
		case c == '\\':
			plain = false
			index++
			if index >= len(s.data) {
				return 0, false, io.ErrUnexpectedEOF
			}
			switch s.data[index] {
			case '"', '\\', '/', 'b', 'f', 'n', 'r', 't':
				index++
			case 'u':
				if len(s.data)-index < 5 {
					return 0, false, io.ErrUnexpectedEOF
				}
				for offset := 1; offset <= 4; offset++ {
					if !isHex(s.data[index+offset]) {
						return 0, false, fmt.Errorf("doc: invalid character %q in \\u escape at byte %d", rune(s.data[index+offset]), index+offset)
					}
				}
				index += 5
			default:
				return 0, false, fmt.Errorf("doc: invalid character %q in string escape code at byte %d", rune(s.data[index]), index)
			}
		default:
			if c < 0x20 {
				return 0, false, fmt.Errorf("doc: invalid character %q in string literal at byte %d", rune(c), index)
			}
			if c < utf8.RuneSelf {
				index++
				continue
			}
			r, size := utf8.DecodeRune(s.data[index:])
			if r == utf8.RuneError && size == 1 {
				// A byte that is not part of any rune. The value still reads,
				// as U+FFFD, so the slow path is wanted rather than an error.
				plain = false
			}
			index += size
		}
	}
	return 0, false, io.ErrUnexpectedEOF
}

// unescape turns the bytes between two quotes into the value they spell. The
// escapes have already been checked; what is left is to write the characters
// they stand for, and to replace malformed UTF-8 the way encoding/json does.
func unescape(raw []byte) string {
	out := make([]byte, 0, len(raw))
	for index := 0; index < len(raw); {
		c := raw[index]
		switch {
		case c == '\\':
			index++
			switch raw[index] {
			case '"':
				out = append(out, '"')
				index++
			case '\\':
				out = append(out, '\\')
				index++
			case '/':
				out = append(out, '/')
				index++
			case 'b':
				out = append(out, '\b')
				index++
			case 'f':
				out = append(out, '\f')
				index++
			case 'n':
				out = append(out, '\n')
				index++
			case 'r':
				out = append(out, '\r')
				index++
			case 't':
				out = append(out, '\t')
				index++
			case 'u':
				r := hex4(raw[index+1 : index+5])
				index += 5
				if utf16.IsSurrogate(r) {
					// A pair is one character; a lone surrogate is not a
					// character at all and becomes U+FFFD, and the escape that
					// follows a bad one is read on its own terms.
					if index+6 <= len(raw) && raw[index] == '\\' && raw[index+1] == 'u' {
						if pair := utf16.DecodeRune(r, hex4(raw[index+2:index+6])); pair != utf8.RuneError {
							out = utf8.AppendRune(out, pair)
							index += 6
							continue
						}
					}
					r = utf8.RuneError
				}
				out = utf8.AppendRune(out, r)
			}
		case c < utf8.RuneSelf:
			out = append(out, c)
			index++
		default:
			r, size := utf8.DecodeRune(raw[index:])
			out = utf8.AppendRune(out, r)
			index += size
		}
	}
	return string(out)
}

// hex4 reads four hexadecimal digits, which the caller has checked.
func hex4(digits []byte) rune {
	var r rune
	for _, digit := range digits {
		r <<= 4
		switch {
		case digit >= '0' && digit <= '9':
			r |= rune(digit - '0')
		case digit >= 'a' && digit <= 'f':
			r |= rune(digit-'a') + 10
		default:
			r |= rune(digit-'A') + 10
		}
	}
	return r
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isHex(c byte) bool {
	return isDigit(c) || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}
