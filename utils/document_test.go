package utils_test

import (
	"errors"
	"testing"

	"github.com/emmansun/golt/internal/doc"
	"github.com/emmansun/golt/utils"
)

// TestRemoveRecursive runs the shapes JoltUtilsRemoveTest asserts: a key that is
// there, a key that is not, and the same two below a list.
func TestRemoveRecursive(t *testing.T) {
	cases := []struct {
		document string
		key      string
		want     string
	}{
		{`{}`, "foo", `{}`},
		{`{"bar":"foo"}`, "foo", `{"bar":"foo"}`},
		{`{"foo":"bar"}`, "foo", `{}`},
		{`[]`, "foo", `[]`},
		{`[{"bar":"foo"}]`, "foo", `[{"bar":"foo"}]`},
		{`[{"foo":"bar"}]`, "foo", `[{}]`},

		// The key is removed at every depth, and only as a member name: a value
		// that spells the key is left alone.
		{`{"a":{"foo":1,"b":[{"foo":2},"foo",{"c":{"foo":3}}]}}`, "foo", `{"a":{"b":[{},"foo",{"c":{}}]}}`},
		{`{"a":{"b":{"c":1}}}`, "foo", `{"a":{"b":{"c":1}}}`},
	}

	for _, testCase := range cases {
		document := mustDecode(t, testCase.document)
		utils.RemoveRecursive(document, testCase.key)
		if got := jsonOf(t, document); got != testCase.want {
			t.Fatalf("%s minus %q: got %s, want %s", testCase.document, testCase.key, got, testCase.want)
		}
	}

	// A document that is not a container, and none at all, are not a reason to
	// fail: there is simply nothing below them to walk.
	utils.RemoveRecursive(nil, "foo")
	utils.RemoveRecursive("foo", "foo")
}

// TestIsVacantJsonAndIsBlankJson runs JoltUtilsTest.testIsEmptyJson, and adds the
// shapes where the two functions part ways.
func TestIsVacantJsonAndIsBlankJson(t *testing.T) {
	cases := []struct {
		document string
		vacant   bool
		blank    bool
	}{
		{jsonSource, false, false},
		{jsonSourceEmpty, true, false},
		{`{}`, true, true},
		{`[]`, true, true},

		// Layers of empty containers are vacant, but only the outermost being
		// empty is blank.
		{`{"a":{"b":{}}}`, true, false},
		{`[[[]]]`, true, false},

		// A null is not vacant — it holds a value, of sorts — so a container
		// holding one is occupied.
		{`{"a":null}`, false, false},
		{`[null]`, false, false},
	}

	for _, testCase := range cases {
		document := mustDecode(t, testCase.document)
		if got := utils.IsVacantJson(document); got != testCase.vacant {
			t.Fatalf("%s: IsVacantJson = %v, want %v", testCase.document, got, testCase.vacant)
		}
		got, err := utils.IsBlankJson(document)
		if err != nil {
			t.Fatalf("%s: IsBlankJson: %v", testCase.document, err)
		}
		if got != testCase.blank {
			t.Fatalf("%s: IsBlankJson = %v, want %v", testCase.document, got, testCase.blank)
		}
	}
}

// TestIsBlankJsonHasNoAnswerForAScalar pins where the reference throws rather
// than answering: neither a string nor a number is blank or occupied.
func TestIsBlankJsonHasNoAnswerForAScalar(t *testing.T) {
	for _, document := range []any{"y", "1"} {
		if _, err := utils.IsBlankJson(document); !errors.Is(err, utils.ErrUnsupported) {
			t.Fatalf("%v: got %v, want ErrUnsupported", document, err)
		}
	}
	if blank, err := utils.IsBlankJson(nil); err != nil || !blank {
		t.Fatalf("nil: got %v, %v, want true, nil", blank, err)
	}
}

// TestCompactJson pins the asymmetry: an object loses its nulls and its empty
// containers, an array loses only its nulls.
func TestCompactJson(t *testing.T) {
	document := mustDecode(t, `{"a":null,"b":{},"c":[],"d":1,"e":[1,null,2],"f":{"x":null},"g":[{}],"h":{"y":1}}`)
	compacted, err := utils.CompactJson(document)
	if err != nil {
		t.Fatalf("compact: %v", err)
	}
	// f is emptied on this walk, not removed by it: the parent decides what to
	// remove before its children are compacted, and does not look again.
	const want = `{"d":1,"e":[1,2],"f":{},"g":[{}],"h":{"y":1}}`
	if got := jsonOf(t, compacted); got != want {
		t.Fatalf("got %s, want %s", got, want)
	}

	array := mustDecode(t, `[null,{},[],1,[null],{"a":null}]`)
	compacted, err = utils.CompactJson(array)
	if err != nil {
		t.Fatalf("compact: %v", err)
	}
	if got, want := jsonOf(t, compacted), `[{},[],1,[],{}]`; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}

	if compacted, err := utils.CompactJson(nil); err != nil || compacted != nil {
		t.Fatalf("nil: got %v, %v, want nil, nil", compacted, err)
	}
	if _, err := utils.CompactJson("y"); !errors.Is(err, utils.ErrUnsupported) {
		t.Fatalf("scalar: got %v, want ErrUnsupported", err)
	}
}

// TestCompactJsonTreatsANilContainerAsNull: a *doc.Object or *doc.Array that is a
// nil pointer is written as null, so compaction has to read it as the null it
// stands for. Walking into one instead panics on the nil receiver, and leaving it
// in a list leaves a null the list was supposed to lose.
func TestCompactJsonTreatsANilContainerAsNull(t *testing.T) {
	nilObject, nilArray := (*doc.Object)(nil), (*doc.Array)(nil)

	object := doc.NewObject()
	object.Set("a", nilObject)
	object.Set("b", nilArray)
	object.Set("c", 1)
	compacted, err := utils.CompactJson(object)
	if err != nil {
		t.Fatalf("compact: %v", err)
	}
	if got, want := jsonOf(t, compacted), `{"c":1}`; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}

	array := doc.NewArray()
	array.Append(nilObject)
	array.Append(nilArray)
	array.Append("x")
	compacted, err = utils.CompactJson(array)
	if err != nil {
		t.Fatalf("compact: %v", err)
	}
	if got, want := jsonOf(t, compacted), `["x"]`; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}
