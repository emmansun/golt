package doc

import (
	"encoding/json"
	"strings"
	"testing"
)

// The inputs below are the shapes a JOLT spec file uses when it carries a note
// next to a member, and the shapes the stripper must not mistake for one.
func TestDecodeReadsComments(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "line comment between members",
			in:   "{\n  \"a\": 1, // the first\n  \"b\": 2\n}",
			want: `{"a":1,"b":2}`,
		},
		{
			name: "line comment after the last member without a newline",
			in:   "{\"a\": 1}// done",
			want: `{"a":1}`,
		},
		{
			name: "line comment ended by a carriage return",
			in:   "{\"a\": 1, // one\r\n\"b\": 2}",
			want: `{"a":1,"b":2}`,
		},
		{
			name: "block comment between members",
			in:   "{\"a\": /* first */ 1, \"b\": 2}",
			want: `{"a":1,"b":2}`,
		},
		{
			name: "block comment over several lines",
			in:   "[\n1,\n/* one\n   two\n   three */2\n]",
			want: `[1,2]`,
		},
		{
			name: "a second opener inside a block comment is text",
			in:   "{\"a\": 1 /* one /* still one */}",
			want: `{"a":1}`,
		},
		{
			name: "a slash inside a string is not a comment",
			in:   `{"url": "http://example.com/a//b", "x": "/* not a comment */"}`,
			want: `{"url":"http://example.com/a//b","x":"/* not a comment */"}`,
		},
		{
			name: "an escaped quote does not end the string",
			in:   `{"a": "say \"//no\" twice"}`,
			want: `{"a":"say \"//no\" twice"}`,
		},
		{
			name: "an escaped backslash before a quote still ends the string",
			in:   "{\"a\": \"back\\\\\", // gone\n\"b\": 2}",
			want: `{"a":"back\\","b":2}`,
		},
		{
			name: "a comment directly after a scalar keeps the two tokens apart",
			in:   "{\"a\": 1/* one */}",
			want: `{"a":1}`,
		},
		{
			name: "comments where whitespace may appear, and nowhere else",
			in:   "/* head */ { \"a\" /* k */ : /* v */ [ 1 , // one\n 2 ] } /* tail */",
			want: `{"a":[1,2]}`,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			value, err := Decode([]byte(c.in))
			if err != nil {
				t.Fatalf("Decode(%q) = %v", c.in, err)
			}
			got, err := json.Marshal(value)
			if err != nil {
				t.Fatalf("Marshal: %v", err)
			}
			if string(got) != c.want {
				t.Errorf("Decode(%q) = %s, want %s", c.in, got, c.want)
			}
		})
	}
}

func TestDecodeRefusesWhatJacksonRefuses(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "a block comment that never closes",
			in:   "{\"a\": 1 /* nope",
			want: "never closed",
		},
		{
			name: "a comment that is only opened",
			in:   "/*/",
			want: "never closed",
		},
		{
			name: "a scalar stitched together across a comment",
			in:   "{\"a\": 1/* one */2}",
			want: "invalid character",
		},
		{
			name: "a string that never closes",
			in:   "{\"a\": \"open // nope",
			want: "unexpected EOF",
		},
		{
			name: "nothing but a comment",
			in:   "// nothing here",
			want: "EOF",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := Decode([]byte(c.in))
			if err == nil {
				t.Fatalf("Decode(%q) = nil error, want %q", c.in, c.want)
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Errorf("Decode(%q) = %v, want an error mentioning %q", c.in, err, c.want)
			}
		})
	}
}

func TestDecodeReaderReadsComments(t *testing.T) {
	value, err := DecodeReader(strings.NewReader("{\n\"a\": 1 // one\n}"))
	if err != nil {
		t.Fatalf("DecodeReader: %v", err)
	}
	got, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if string(got) != `{"a":1}` {
		t.Errorf("DecodeReader = %s, want {\"a\":1}", got)
	}
}
