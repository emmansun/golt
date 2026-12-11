package doc

import (
	"encoding/json"
	"math"
	"testing"
)

// TestAppendStringMatchesJSONMarshal is the contract the writer's hand-written
// encoder has to keep: a caller that moves a document between *Object and
// map[string]any must not see the bytes change. Everything encoding/json
// escapes -- quotes, control characters, <, >, &, U+2028, U+2029, and a byte
// that is not valid UTF-8 -- is here, and so is the slash, which it does not.
func TestAppendStringMatchesJSONMarshal(t *testing.T) {
	texts := []string{
		"",
		"plain",
		"a/b",
		`say "hi"`,
		`back\slash`,
		"\n\r\t\b\f",
		"\x00\x01\x1f\x7f",
		"<script>&",
		"café",
		"\u2028\u2029",
		"\U0001F600",
		"\xff\xfe",
		"half \xc3",
	}
	for _, text := range texts {
		want, err := json.Marshal(text)
		if err != nil {
			t.Fatalf("json.Marshal(%q): %v", text, err)
		}
		if got := string(appendString(nil, text)); got != string(want) {
			t.Errorf("appendString(%q) = %s, want %s", text, got, want)
		}
	}
}

// FuzzAppendStringMatchesJSONMarshal holds the same claim down over the bytes a
// document may hold. What it compares is the string each spelling stands for
// rather than the bytes: a build with GOEXPERIMENT=jsonv1 writes \u0008 where Go
// 1.26 writes \b, and that difference is the experiment's, not golt's.
func FuzzAppendStringMatchesJSONMarshal(f *testing.F) {
	for _, seed := range []string{"", "a", `"`, `\`, "\n", "\x00", "\x7f", "<>&", "\u2028", "é", "\xff", "a/b"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) {
		want, err := json.Marshal(text)
		if err != nil {
			t.Fatalf("json.Marshal(%q): %v", text, err)
		}
		got := appendString(nil, text)
		if !json.Valid(got) {
			t.Fatalf("appendString(%q) = %s, which is not JSON", text, got)
		}
		var ours, theirs string
		if err := json.Unmarshal(got, &ours); err != nil {
			t.Fatalf("Unmarshal(%s): %v", got, err)
		}
		if err := json.Unmarshal(want, &theirs); err != nil {
			t.Fatalf("Unmarshal(%s): %v", want, err)
		}
		if ours != theirs {
			t.Fatalf("appendString(%q) = %s, which reads as %q; encoding/json wrote %s", text, got, ours, want)
		}
	})
}

// TestEncodingWritesKeysAndValues covers the two positions a string occupies,
// and the scalars the model holds as they came in: a number keeps its literal,
// and null, true and false are written without a call into encoding/json.
func TestEncodingWritesKeysAndValues(t *testing.T) {
	object := NewObject()
	object.Set("a<b", "c&d")
	object.Set("n", json.Number("2.0"))
	object.Set("nan", json.Number("-1e-3"))
	object.Set("yes", true)
	object.Set("no", false)
	object.Set("nothing", nil)

	got, err := json.Marshal(object)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	want := `{"a\u003cb":"c\u0026d","n":2.0,"nan":-1e-3,"yes":true,"no":false,"nothing":null}`
	if string(got) != want {
		t.Errorf("Marshal = %s, want %s", got, want)
	}
}

// TestEncodingRefusesWhatJSONRefuses: the writer is not more permissive than the
// marshaller it replaced. A json.Number that is not a number, and a float that
// JSON cannot spell, are both errors rather than output. The empty literal is not
// here even though it is not a number: encoding/json writes it as 0, which
// TestEncodingWritesTheZeroNumber covers.
func TestEncodingRefusesWhatJSONRefuses(t *testing.T) {
	cases := []struct {
		name  string
		value any
	}{
		{name: "a number that is not one", value: json.Number("0x1p-2")},
		{name: "not a number at all", value: json.Number("twelve")},
		{name: "a NaN", value: math.NaN()},
		{name: "an infinity", value: math.Inf(1)},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			object := NewObject()
			object.Set("v", test.value)
			if _, err := json.Marshal(object); err == nil {
				t.Errorf("Marshal(%#v) = nil error, want a refusal", test.value)
			}
		})
	}
}

// TestEncodingWritesTheZeroNumber: json.Number's zero value goes out as 0 rather
// than as an error. encoding/json has written it that way since Go 1.5, and the
// writer here replaced a path through json.Marshal, so a document holding one has
// to keep encoding the way it did; the marshaller is the oracle.
func TestEncodingWritesTheZeroNumber(t *testing.T) {
	object := NewObject()
	object.Set("n", json.Number(""))

	got, err := json.Marshal(object)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	want, err := json.Marshal(map[string]any{"n": json.Number("")})
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	if string(got) != string(want) {
		t.Errorf("Marshal = %s, want %s", got, want)
	}
}

// TestEncodingRoundTrips: what the writer produces, the reader reads back to the
// same document, which is the property the two changes to them both have to keep.
func TestEncodingRoundTrips(t *testing.T) {
	const source = `{"a":[1,2.0,true,null,"x"],"b":{"c":"d"},"e":{},"f":[]}`
	value, err := Decode([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if string(encoded) != source {
		t.Fatalf("Marshal = %s, want %s", encoded, source)
	}
	again, err := Decode(encoded)
	if err != nil {
		t.Fatalf("Decode(Marshal(x)): %v", err)
	}
	second, err := json.Marshal(again)
	if err != nil {
		t.Fatal(err)
	}
	if string(second) != string(encoded) {
		t.Errorf("second round trip = %s, want %s", second, encoded)
	}
}
