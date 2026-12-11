package utils_test

import (
	"errors"
	"testing"

	"github.com/emmansun/golt/utils"
)

// TestStore runs the shape of JoltUtilsTest.testStoreRemoveCompact: store a
// value, get back what was there, and see the document that results.
func TestStore(t *testing.T) {
	cases := []struct {
		document string
		path     []any
		value    string
		want     string
		previous string
	}{
		// Replacing keeps the member where it is and answers its old value.
		{`{"a":1,"b":2}`, []any{"a"}, `9`, `{"a":9,"b":2}`, `1`},
		{`["a","b"]`, []any{1}, `"c"`, `["a","c"]`, `"b"`},

		// A member or an index that is not there is added, and nothing was
		// there to answer.
		{`{"a":1}`, []any{"b"}, `9`, `{"a":1,"b":9}`, `null`},
		{`["a"]`, []any{1}, `"b"`, `["a","b"]`, `null`},
		{`["a"]`, []any{2}, `"c"`, `["a",null,"c"]`, `null`},

		// Levels are created to suit the step after them, so a path can be
		// longer than the document.
		{`{}`, []any{"a", 0, "b"}, `1`, `{"a":[{"b":1}]}`, `null`},
		{`{"a":null}`, []any{"a", "b"}, `1`, `{"a":{"b":1}}`, `null`},
		{`{"a":{"b":1}}`, []any{"a", "b"}, `2`, `{"a":{"b":2}}`, `1`},

		// Writing nil is not a removal: the member keeps its place.
		{`{"a":1,"b":2}`, []any{"a"}, `null`, `{"a":null,"b":2}`, `1`},
	}

	for _, testCase := range cases {
		document := mustDecode(t, testCase.document)
		value := mustDecode(t, testCase.value)
		previous, err := utils.Store(document, value, testCase.path...)
		if err != nil {
			t.Fatalf("%s at %v: %v", testCase.document, testCase.path, err)
		}
		if got := jsonOf(t, previous); got != testCase.previous {
			t.Fatalf("%s at %v: previous %s, want %s", testCase.document, testCase.path, got, testCase.previous)
		}
		if got := jsonOf(t, document); got != testCase.want {
			t.Fatalf("%s at %v: got %s, want %s", testCase.document, testCase.path, got, testCase.want)
		}
	}
}

// TestRemove covers the other half of the fixture: what is taken out, and what
// the document looks like afterwards.
func TestRemove(t *testing.T) {
	cases := []struct {
		document string
		path     []any
		want     string
		removed  string
	}{
		{`{"a":1,"b":2}`, []any{"a"}, `{"b":2}`, `1`},
		{`{"a":1}`, []any{"b"}, `{"a":1}`, `null`},
		{`["a","b","c"]`, []any{1}, `["a","c"]`, `"b"`},
		{`{"a":{"b":1}}`, []any{"a", "b"}, `{"a":{}}`, `1`},

		// Removing past the end pads the array up to the index before removing, so
		// the walk adds the nulls and the removal takes the last one back: what is
		// left is index nulls.
		{`["a"]`, []any{3}, `["a",null,null]`, `null`},

		// The levels are created before the removal, as the reference does, so
		// removing from a path that is not there leaves them behind.
		{`{}`, []any{"a", "b"}, `{"a":{}}`, `null`},
	}

	for _, testCase := range cases {
		document := mustDecode(t, testCase.document)
		removed, err := utils.Remove(document, testCase.path...)
		if err != nil {
			t.Fatalf("%s at %v: %v", testCase.document, testCase.path, err)
		}
		if got := jsonOf(t, removed); got != testCase.removed {
			t.Fatalf("%s at %v: removed %s, want %s", testCase.document, testCase.path, got, testCase.removed)
		}
		if got := jsonOf(t, document); got != testCase.want {
			t.Fatalf("%s at %v: got %s, want %s", testCase.document, testCase.path, got, testCase.want)
		}
	}
}

// TestStoreAndRemoveReportThePathsTheyCannotWalk pins the branches that throw in
// the reference. One of them is a negative index, which the reference lets
// through its padding loop and which fails in List.set: here it has to be an
// error rather than a panic either way.
func TestStoreAndRemoveReportThePathsTheyCannotWalk(t *testing.T) {
	cases := []struct {
		name     string
		document string
		path     []any
		want     error
	}{
		{"no path", `{"a":1}`, nil, utils.ErrNoPath},
		{"a level that is a scalar", `{"a":1}`, []any{"a", "b"}, utils.ErrUnsupported},
		{"a member name into an array", `["a"]`, []any{"b"}, utils.ErrUnsupported},
		{"an index into an object", `{"a":1}`, []any{0}, utils.ErrUnsupported},
		{"a negative index", `["a"]`, []any{-1}, utils.ErrUnsupported},
		{"a negative index below a null", `{}`, []any{"a", -1}, utils.ErrUnsupported},
	}

	for _, testCase := range cases {
		document := mustDecode(t, testCase.document)
		if _, err := utils.Store(document, "x", testCase.path...); !errors.Is(err, testCase.want) {
			t.Fatalf("%s: Store got %v, want %v", testCase.name, err, testCase.want)
		}
		document = mustDecode(t, testCase.document)
		if _, err := utils.Remove(document, testCase.path...); !errors.Is(err, testCase.want) {
			t.Fatalf("%s: Remove got %v, want %v", testCase.name, err, testCase.want)
		}
	}

	if _, err := utils.Store(nil, "x", "a"); !errors.Is(err, utils.ErrNilSource) {
		t.Fatalf("Store(nil): got %v, want ErrNilSource", err)
	}
	if _, err := utils.Remove(nil, "a"); !errors.Is(err, utils.ErrNilSource) {
		t.Fatalf("Remove(nil): got %v, want ErrNilSource", err)
	}
}
