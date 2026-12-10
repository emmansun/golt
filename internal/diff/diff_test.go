package diff

import (
	"encoding/json"
	"strings"
	"testing"
)

func decode(t *testing.T, raw string) any {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		t.Fatalf("decoding %s: %v", raw, err)
	}
	return value
}

func TestCompareDocuments(t *testing.T) {
	tests := []struct {
		name  string
		want  string
		got   string
		path  string // empty means no differences are expected
		kind  Kind
		count int // how many differences; zero means one
	}{
		{
			name: "object member order is not part of the contract",
			want: `{"a":1,"b":2}`,
			got:  `{"b":2,"a":1}`,
		},
		{
			name: "identical documents",
			want: `{"a":[1,{"b":null}],"c":true}`,
			got:  `{"a":[1,{"b":null}],"c":true}`,
		},
		{
			name: "missing member",
			want: `{"a":1,"b":2}`,
			got:  `{"a":1}`,
			path: "$.b",
			kind: KindMissing,
		},
		{
			name: "extra member",
			want: `{"a":1}`,
			got:  `{"a":1,"b":2}`,
			path: "$.b",
			kind: KindExtra,
		},
		{
			name: "difference deep inside",
			want: `{"a":{"b":[1,2,3]}}`,
			got:  `{"a":{"b":[1,9,3]}}`,
			path: "$.a.b[1]",
			kind: KindNumber,
		},
		{
			name: "array length",
			want: `[1,2]`,
			got:  `[1,2,3]`,
			path: "$",
			kind: KindLength,
		},
		{
			name:  "array order is significant",
			want:  `[1,2]`,
			got:   `[2,1]`,
			path:  "$[0]",
			kind:  KindNumber,
			count: 2,
		},
		{
			name: "object where an array was expected",
			want: `{}`,
			got:  `[]`,
			path: "$",
			kind: KindType,
		},
		{
			name: "null is not an empty object",
			want: `{"a":null}`,
			got:  `{"a":{}}`,
			path: "$.a",
			kind: KindValue,
		},
		{
			name: "scalar type",
			want: `{"a":"1"}`,
			got:  `{"a":1}`,
			path: "$.a",
			kind: KindType,
		},
		{
			name: "key that is not a plain identifier",
			want: `{"a.b":1}`,
			got:  `{"a.b":2}`,
			path: `$["a.b"]`,
			kind: KindNumber,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			diffs := Compare(decode(t, test.want), decode(t, test.got))
			if test.path == "" {
				if len(diffs) != 0 {
					t.Fatalf("want no differences, got %+v", diffs)
				}
				return
			}
			count := test.count
			if count == 0 {
				count = 1
			}
			if len(diffs) != count {
				t.Fatalf("want %d differences, got %+v", count, diffs)
			}
			if diffs[0].Path != test.path || diffs[0].Kind != test.kind {
				t.Errorf("got %s %s, want %s %s", diffs[0].Path, diffs[0].Kind, test.path, test.kind)
			}
		})
	}
}

// TestCompareNumbers pins down the rule that matters most for a port: an integer
// and a floating point number of the same value are not interchangeable, because
// the reference implementation writes them differently.
func TestCompareNumbers(t *testing.T) {
	tests := []struct {
		name string
		want string // the literal the reference produced
		got  any
		diff bool
	}{
		{name: "integer carried by int64", want: "2", got: int64(2)},
		{name: "integer carried by int", want: "2", got: 2},
		{name: "integer carried by json.Number", want: "2", got: json.Number("2")},
		{name: "floating point carried by float64", want: "2.0", got: float64(2)},
		{name: "same value, different exponent spelling", want: "1.5E58", got: json.Number("1.5e58")},
		{name: "trailing zeros do not change the value", want: "2.0", got: json.Number("2.00")},
		{
			name: "Integer where a Double was produced",
			want: "2",
			got:  float64(2),
			diff: true,
		},
		{
			name: "Double where an Integer was produced",
			want: "2.0",
			got:  int64(2),
			diff: true,
		},
		{
			name: "exponent makes it floating point",
			want: "100",
			got:  json.Number("1e2"),
			diff: true,
		},
		{
			name: "a float64 does not have to spell out the decimal point",
			want: "1.5241578753238838E58",
			got:  float64(1.5241578753238838e58),
		},
		{
			name: "the full decimal expansion is not the double",
			want: "1.5241578753238838E58",
			got:  json.Number("1.52415787532388368861454036885992987901082152E+58"),
			diff: true,
		},
		{
			name: "negative zero is not zero",
			want: "0",
			got:  json.Number("-0.0"),
			diff: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			diffs := Compare(decode(t, test.want), test.got)
			if test.diff {
				if len(diffs) != 1 || diffs[0].Kind != KindNumber {
					t.Fatalf("want one number difference, got %+v", diffs)
				}
				return
			}
			if len(diffs) != 0 {
				t.Fatalf("want no differences, got %+v", diffs)
			}
		})
	}
}

func TestCompareNumberTellsTheReaderWhichIsWhich(t *testing.T) {
	diffs := Compare(decode(t, "2"), float64(2))
	if len(diffs) != 1 {
		t.Fatalf("got %+v", diffs)
	}
	if diffs[0].Want != "2 (integer)" || diffs[0].Got != "2 (floating point)" {
		t.Errorf("want the integral/floating distinction spelled out, got %q and %q",
			diffs[0].Want, diffs[0].Got)
	}
}

func TestCompareTruncatesLongRenderings(t *testing.T) {
	long := `"` + strings.Repeat("x", 200) + `"`
	diffs := Compare(decode(t, long), decode(t, `"short"`))
	if len(diffs) != 1 {
		t.Fatalf("got %+v", diffs)
	}
	if len(diffs[0].Want) > maxRendered+len("…") {
		t.Errorf("want the rendering capped at %d bytes, got %d", maxRendered, len(diffs[0].Want))
	}
}

// TestCompareIsDeterministic guards the report against map iteration order.
func TestCompareIsDeterministic(t *testing.T) {
	want := decode(t, `{"a":1,"b":2,"c":3,"d":4}`)
	got := decode(t, `{}`)
	first := Compare(want, got)
	for i := 0; i < 20; i++ {
		next := Compare(want, got)
		for j := range first {
			if first[j].Path != next[j].Path {
				t.Fatalf("run %d ordered %s before %s", i, next[j].Path, first[j].Path)
			}
		}
	}
}
