package removr

import (
	"encoding/json"
	"testing"

	"github.com/emmansun/golt/internal/diff"
	"github.com/emmansun/golt/internal/doc"
)

func decode(t *testing.T, raw string) any {
	t.Helper()
	value, err := doc.Decode([]byte(raw))
	if err != nil {
		t.Fatalf("decoding %s: %v", raw, err)
	}
	return value
}

// removeOnce compiles specJSON and applies it to inputJSON.
func removeOnce(t *testing.T, specJSON, inputJSON string) (any, error) {
	t.Helper()
	transformer, err := New(decode(t, specJSON))
	if err != nil {
		t.Fatalf("compiling %s: %v", specJSON, err)
	}
	return transformer.Transform(decode(t, inputJSON))
}

// TestObjectRemoval covers the keys a spec can name in an object: literals,
// alternatives and the star, at any depth.
func TestObjectRemoval(t *testing.T) {
	tests := []struct {
		name  string
		spec  string
		input string
		want  string
	}{
		{
			name:  "a literal key goes and the rest keeps its order",
			spec:  `{"b":""}`,
			input: `{"a":1,"b":2,"c":3}`,
			want:  `{"a":1,"c":3}`,
		},
		{
			name:  "a key that is not there removes nothing",
			spec:  `{"z":""}`,
			input: `{"a":1}`,
			want:  `{"a":1}`,
		},
		{
			name:  "alternatives name several keys",
			spec:  `{"a|c":""}`,
			input: `{"a":1,"b":2,"c":3}`,
			want:  `{"b":2}`,
		},
		{
			name:  "the star removes every key",
			spec:  `{"*":""}`,
			input: `{"a":1,"b":2}`,
			want:  `{}`,
		},
		{
			name:  "a partial star matches on prefix and suffix",
			spec:  `{"tag-*":""}`,
			input: `{"tag-a":1,"tag-b":2,"other":3}`,
			want:  `{"other":3}`,
		},
		{
			name:  "a composite descends before removing",
			spec:  `{"a":{"b":""}}`,
			input: `{"a":{"b":1,"c":2}}`,
			want:  `{"a":{"c":2}}`,
		},
		{
			name:  "a star walks into every member",
			spec:  `{"*":{"b":""}}`,
			input: `{"one":{"a":1,"b":2},"two":{"b":3}}`,
			want:  `{"one":{"a":1},"two":{}}`,
		},
		{
			name:  "a null member has nothing below it",
			spec:  `{"a":{"b":""}}`,
			input: `{"a":null,"c":1}`,
			want:  `{"a":null,"c":1}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := removeOnce(t, test.spec, test.input)
			if err != nil {
				t.Fatalf("transform failed: %v", err)
			}
			if differences := diff.Compare(decode(t, test.want), got); len(differences) != 0 {
				t.Errorf("remove produced %s, want %s: %+v", marshal(t, got), test.want, differences)
			}
		})
	}
}

// TestArrayRemoval covers what a spec can say about a list. The indices of one
// level are removed from the highest down: removing 0 first would turn the
// second removal into the wrong one.
func TestArrayRemoval(t *testing.T) {
	tests := []struct {
		name  string
		spec  string
		input string
		want  string
	}{
		{
			name:  "one index goes and the ones after it shift down",
			spec:  `{"a":{"0":""}}`,
			input: `{"a":[1,2,3]}`,
			want:  `{"a":[2,3]}`,
		},
		{
			name:  "two indices go in one pass",
			spec:  `{"a":{"0":"","2":""}}`,
			input: `{"a":["x","y","z"]}`,
			want:  `{"a":["y"]}`,
		},
		{
			name:  "an index past the end removes nothing",
			spec:  `{"a":{"9":""}}`,
			input: `{"a":[1,2]}`,
			want:  `{"a":[1,2]}`,
		},
		{
			name:  "the star empties the list",
			spec:  `{"a":{"*":""}}`,
			input: `{"a":[1,2]}`,
			want:  `{"a":[]}`,
		},
		{
			name:  "a partial star says nothing about a list",
			spec:  `{"a":{"tag-*":""}}`,
			input: `{"a":[1,2]}`,
			want:  `{"a":[1,2]}`,
		},
		{
			name:  "a star walks into every element",
			spec:  `{"a":{"*":{"b":""}}}`,
			input: `{"a":[{"b":1},{"b":2,"c":3}]}`,
			want:  `{"a":[{},{"c":3}]}`,
		},
		{
			name:  "the document itself may be a list",
			spec:  `{"0":""}`,
			input: `[1,2]`,
			want:  `[2]`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := removeOnce(t, test.spec, test.input)
			if err != nil {
				t.Fatalf("transform failed: %v", err)
			}
			if differences := diff.Compare(decode(t, test.want), got); len(differences) != 0 {
				t.Errorf("remove produced %s, want %s: %+v", marshal(t, got), test.want, differences)
			}
		})
	}
}

// TestRejectsBadSpecs: the right hand side is either an empty string or a map,
// and the spec itself is a map.
func TestRejectsBadSpecs(t *testing.T) {
	tests := []struct {
		name string
		spec string
	}{
		{"the spec has to be a map", `[1]`},
		{"a number says nothing about what to remove", `{"a":1}`},
		{"a non-empty string is not a leaf", `{"a":"x"}`},
		{"a nested line is checked too", `{"a":{"b":true}}`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := New(decode(t, test.spec)); err == nil {
				t.Fatalf("compiled %s, want an error", test.spec)
			}
		})
	}

	if _, err := New(nil); err == nil {
		t.Error("a nil spec was accepted")
	}
}

// TestWhitespaceIsALeaf pins the trim: the reference implementation accepts a
// right hand side that is only spaces, because that is what it tests for, so a
// spec written with a stray space still removes.
func TestWhitespaceIsALeaf(t *testing.T) {
	got, err := removeOnce(t, `{"a":" "}`, `{"a":1,"b":2}`)
	if err != nil {
		t.Fatalf("transform failed: %v", err)
	}
	if differences := diff.Compare(decode(t, `{"b":2}`), got); len(differences) != 0 {
		t.Errorf("remove produced %s: %+v", marshal(t, got), differences)
	}
}

func marshal(t *testing.T, value any) string {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("encoding %v: %v", value, err)
	}
	return string(encoded)
}
