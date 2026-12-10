package sortr

import (
	"encoding/json"
	"testing"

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

// sortJSON sorts raw and returns the encoded result. The member order is the
// whole point of this operation, so the comparison is on the serialised form:
// the diff package deliberately ignores order because the other operations do
// not promise it.
func sortJSON(t *testing.T, raw string) string {
	t.Helper()
	encoded, err := json.Marshal(Sort(decode(t, raw)))
	if err != nil {
		t.Fatalf("encoding the sorted document: %v", err)
	}
	return string(encoded)
}

func TestSortsMembers(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "keys sort alphabetically",
			input: `{"b":1,"c":2,"a":3}`,
			want:  `{"a":3,"b":1,"c":2}`,
		},
		{
			name:  "a tilde key sorts before everything else",
			input: `{"b":1,"~z":2,"a":3,"~a":4}`,
			want:  `{"~a":4,"~z":2,"a":3,"b":1}`,
		},
		{
			name:  "the tilde rule applies before the empty key rather than after",
			input: `{"":1,"~":2,"a":3}`,
			want:  `{"~":2,"":1,"a":3}`,
		},
		{
			name:  "nested objects sort too",
			input: `{"b":{"d":1,"c":2},"a":1}`,
			want:  `{"a":1,"b":{"c":2,"d":1}}`,
		},
		{
			name:  "a list keeps its own order but its elements sort",
			input: `[3,{"y":1,"x":2},[{"b":1,"a":2}]]`,
			want:  `[3,{"x":2,"y":1},[{"a":2,"b":1}]]`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := sortJSON(t, test.input); got != test.want {
				t.Errorf("sorted %s as %s, want %s", test.input, got, test.want)
			}
		})
	}
}

// TestOrdersByUTF16 pins the collation to Java's String.compareTo, which orders
// strings by UTF-16 code unit. A supplementary character is a surrogate pair
// there, so it sorts before U+E000, while its UTF-8 bytes sort after. Comparing
// bytes would look right on ASCII and be wrong on exactly these keys.
func TestOrdersByUTF16(t *testing.T) {
	const (
		supplementary = "\U0001F600" // U+1F600, two UTF-16 code units: D83D DE00
		private       = "\uE000"     // one unit, E000
	)
	if got := sortJSON(t, `{"`+private+`":1,"`+supplementary+`":2}`); got != `{"`+supplementary+`":2,"`+private+`":1}` {
		t.Errorf("sorted as %s, want the supplementary character first", got)
	}
}

// TestSortWorksOnACopy: the reference implementation copies, so a caller that
// keeps the original document keeps its order.
func TestSortWorksOnACopy(t *testing.T) {
	input := decode(t, `{"b":1,"a":2}`)
	Sort(input)

	encoded, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	if string(encoded) != `{"b":1,"a":2}` {
		t.Errorf("the input was reordered to %s", encoded)
	}
}

func TestScalarsPassThrough(t *testing.T) {
	for _, value := range []any{nil, "x", json.Number("1"), true} {
		if got := Sort(value); got != value {
			t.Errorf("Sort(%v) = %v, want it unchanged", value, got)
		}
	}
}
