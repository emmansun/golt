package shift

import (
	"encoding/json"
	"testing"

	"github.com/emmansun/golt/internal/diff"
	"github.com/emmansun/golt/internal/doc"
)

// shiftOnce compiles specJSON and transforms inputJSON, failing on any error.
func shiftOnce(t *testing.T, specJSON, inputJSON string) any {
	t.Helper()
	specValue := decode(t, specJSON)
	transformer, err := New(specValue)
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

// TestShiftBehaviour covers the cases the reference implementation documents in
// Shiftr's own class comment, one per section: implicit array creation, "$",
// "#", array output and "$" over a map.
func TestShiftBehaviour(t *testing.T) {
	tests := []struct {
		name  string
		spec  string
		input string
		want  string
	}{
		{
			name:  "two values to one path make an array",
			spec:  `{"foo":"baz","tuna":"baz"}`,
			input: `{"foo":"bar","tuna":"marlin"}`,
			want:  `{"baz":["bar","marlin"]}`,
		},
		{
			name:  "dollar writes the keys of a level",
			spec:  `{"rating":{"*":{"$":"ratings"}}}`,
			input: `{"rating":{"primary":{"value":3},"quality":{"value":7}}}`,
			want:  `{"ratings":["primary","quality"]}`,
		},
		{
			name:  "hash turns a boolean into a word",
			spec:  `{"hidden":{"true":{"#disabled":"clients.clientId"}}}`,
			input: `{"hidden":true}`,
			want:  `{"clients":{"clientId":"disabled"}}`,
		},
		{
			name:  "a captured part of the key indexes an array",
			spec:  `{"photo-*-url":"Photos[&(0,1)].Url"}`,
			input: `{"photo-1-url":"http://bob.com/1.jpg"}`,
			want:  `{"Photos":[null,{"Url":"http://bob.com/1.jpg"}]}`,
		},
		{
			name:  "the members of an object keep their order",
			spec:  `{"foo":{"*":{"$":"keys"}}}`,
			input: `{"foo":{"z":1,"a":2}}`,
			want:  `{"keys":["z","a"]}`,
		},
		{
			name:  "a null right hand side matches and writes nothing",
			spec:  `{"foo":null}`,
			input: `{"foo":1}`,
			want:  `null`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := shiftOnce(t, test.spec, test.input)
			if differences := diff.Compare(decode(t, test.want), got); len(differences) != 0 {
				t.Errorf("shift produced %#v, want %s: %+v", got, test.want, differences)
			}
		})
	}
}

// TestShiftRejectsBadSpecs: a spec the reference implementation refuses has to
// be refused while it is compiled, not on the first document that arrives.
func TestShiftRejectsBadSpecs(t *testing.T) {
	tests := []struct {
		name string
		spec string
	}{
		{name: "a spec that is not an object", spec: `[1,2]`},
		{name: "a spec that is a string", spec: `"shift"`},
		{name: "a spec that is null", spec: `null`},
		{name: "an empty map", spec: `{}`},
		{name: "an empty child map", spec: `{"foo":{}}`},
		{name: "a right hand side that is a number", spec: `{"foo":1}`},
		{name: "a right hand side list holding a number", spec: `{"foo":["a",2]}`},
		{name: "children under @", spec: `{"@":{"foo":"bar"}}`},
		{name: "children under $", spec: `{"$":{"foo":"bar"}}`},
		{name: "an @ that is not first", spec: `{"a@b":"x"}`},
		{name: "a wildcard in a write path", spec: `{"foo":"a*b"}`},
		{name: "two keys that mean the same thing", spec: `{"a":"x","|a":"y"}`},
		{name: "the same key twice through the or sugar", spec: `{"a|a":"x"}`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := New(decode(t, test.spec)); err == nil {
				t.Fatalf("%s compiled, want a spec error", test.spec)
			}
		})
	}
}

// TestShiftRefusesToWriteAContainerIntoItself: a shift stores the container the
// input holds, not a copy, so one spec can write the same subtree twice and the
// second write can reach a member that already is that subtree. Appending it
// there would leave the output containing itself, which JSON cannot express and
// the reference implementation cannot serialise (S21), so the write is skipped
// and the member keeps what it had.
//
// The spec reaches one array twice: "*ta***" matches "states", "*" walks its
// items, "Ar*" matches the two item names that start with "Ar", and "@2" is the
// array itself two levels above each of them.
func TestShiftRefusesToWriteAContainerIntoItself(t *testing.T) {
	got := shiftOnce(t,
		`{"*ta***":{"*":{"Ar*":{"@2":""}}}}`,
		`{"states":["Alabama","Alaska","Arizona","Arkansas"]}`)

	want := `["Alabama","Alaska","Arizona","Arkansas"]`
	if differences := diff.Compare(decode(t, want), got); len(differences) != 0 {
		t.Errorf("shift produced %#v, want %s: %+v", got, want, differences)
	}
	if _, err := json.Marshal(got); err != nil {
		t.Errorf("the output cannot be written as JSON: %v", err)
	}
}

// TestShiftAcceptsTheOrSugar: "a|b" is two keys sharing one right hand side.
func TestShiftAcceptsTheOrSugar(t *testing.T) {
	got := shiftOnce(t, `{"rating|Rating":"rating-primary"}`, `{"Rating":3}`)
	if differences := diff.Compare(decode(t, `{"rating-primary":3}`), got); len(differences) != 0 {
		t.Errorf("shift produced %#v: %+v", got, differences)
	}
}
