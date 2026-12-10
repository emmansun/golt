package cardinality

import (
	"testing"

	"github.com/emmansun/golt/internal/diff"
	"github.com/emmansun/golt/internal/doc"
)

// cardOnce compiles specJSON and applies it to inputJSON.
func cardOnce(t *testing.T, specJSON, inputJSON string) (any, error) {
	t.Helper()
	transformer, err := New(decode(t, specJSON))
	if err != nil {
		t.Fatalf("compiling %s: %v", specJSON, err)
	}
	return transformer.Transform(decode(t, inputJSON))
}

func decode(t *testing.T, raw string) any {
	t.Helper()
	value, err := doc.Decode([]byte(raw))
	if err != nil {
		t.Fatalf("decoding %s: %v", raw, err)
	}
	return value
}

// TestRelationships covers what ONE and MANY do to the four kinds of value they
// can meet, including the "@" child, which replaces the level the other children
// then walk. Every expectation comes from running the reference implementation.
func TestRelationships(t *testing.T) {
	tests := []struct {
		name  string
		spec  string
		input string
		want  string
	}{
		{
			name:  "one takes the first element of a list",
			spec:  `{"a":"ONE"}`,
			input: `{"a":[1,2]}`,
			want:  `{"a":1}`,
		},
		{
			name:  "one leaves a single value alone",
			spec:  `{"a":"ONE"}`,
			input: `{"a":3}`,
			want:  `{"a":3}`,
		},
		{
			name:  "many wraps a single value",
			spec:  `{"a":"MANY"}`,
			input: `{"a":3}`,
			want:  `{"a":[3]}`,
		},
		{
			name:  "many turns null into an empty list",
			spec:  `{"a":"MANY"}`,
			input: `{"a":null}`,
			want:  `{"a":[]}`,
		},
		{
			name:  "many leaves a list alone",
			spec:  `{"a":"MANY"}`,
			input: `{"a":[1,2]}`,
			want:  `{"a":[1,2]}`,
		},
		{
			name:  "a star applies the relationship to every member",
			spec:  `{"*":"ONE"}`,
			input: `{"a":[1,2],"b":3}`,
			want:  `{"a":1,"b":3}`,
		},
		{
			name:  "at replaces the level with its first element",
			spec:  `{"a":{"@":"ONE"}}`,
			input: `{"a":[{"x":1}]}`,
			want:  `{"a":{"x":1}}`,
		},
		{
			name:  "at wraps the level it replaced",
			spec:  `{"a":{"@":"MANY"}}`,
			input: `{"a":{"x":1}}`,
			want:  `{"a":[{"x":1}]}`,
		},
		{
			name:  "the other children walk the replacement",
			spec:  `{"a":{"@":"ONE","*":"MANY"}}`,
			input: `{"a":[{"x":1,"y":2}]}`,
			want:  `{"a":{"x":[1],"y":[2]}}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := cardOnce(t, test.spec, test.input)
			if err != nil {
				t.Fatalf("transform failed: %v", err)
			}
			if differences := diff.Compare(decode(t, test.want), got); len(differences) != 0 {
				t.Errorf("cardinality produced %#v, want %s: %+v", got, test.want, differences)
			}
		})
	}
}

// TestLeavesFailInListContainers pins the reference implementation's failure, not
// a nicer behaviour: its leaf casts the parent container to a Map, so a leaf that
// matches inside a list throws whether or not it would have written anything.
// golt has to fail on the same documents — including the first case here, whose
// members are scalars and therefore need no write at all.
func TestLeavesFailInListContainers(t *testing.T) {
	tests := []struct {
		name  string
		spec  string
		input string
	}{
		{
			name:  "one over scalar members of a list",
			spec:  `{"payload":{"*":"ONE"}}`,
			input: `{"payload":[1,2]}`,
		},
		{
			name:  "one over list members of a list",
			spec:  `{"payload":{"*":"ONE"}}`,
			input: `{"payload":[[1,2],[3]]}`,
		},
		{
			name:  "many over members of a list",
			spec:  `{"payload":{"*":"MANY"}}`,
			input: `{"payload":[1,2]}`,
		},
		{
			name:  "a literal index into a list",
			spec:  `{"payload":{"0":"ONE"}}`,
			input: `{"payload":[[1,2]]}`,
		},
		{
			name:  "the document itself is a list",
			spec:  `{"*":"ONE"}`,
			input: `[1,2]`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := cardOnce(t, test.spec, test.input); err == nil {
				t.Fatalf("transformed %s with %s, want the failure the reference has", test.input, test.spec)
			}
		})
	}
}

// TestRejectsBadSpecs: a spec the reference implementation refuses has to be
// refused while it is compiled, not on the first document that arrives.
func TestRejectsBadSpecs(t *testing.T) {
	tests := []struct {
		name string
		spec string
	}{
		{"a spec has to be a map", `[1]`},
		{"a relationship is ONE or MANY, in capitals", `{"a":"one"}`},
		{"null is not a relationship", `{"a":null}`},
		{"an empty map names nothing", `{"a":{}}`},
		{"at cannot have children", `{"@":{"a":"ONE"}}`},
		{"at is only ever the whole key", `{"a@b":"ONE"}`},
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
