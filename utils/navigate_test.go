package utils_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/utils"
)

// The two documents are the ones JoltUtilsNavigateTest builds, so that a case
// asserted there and a case asserted here can be compared by eye.
const (
	jsonSource      = `{"a":{"b":[0,1,2,1.618]},"p":["m","n",{"1":1,"2":2,"pi":3.14159}],"x":"y"}`
	jsonSourceEmpty = `{"e":{"f":{},"g":[]},"h":[{},[]]}`
)

func mustDecode(t *testing.T, text string) any {
	t.Helper()
	document, err := golt.Decode([]byte(text))
	if err != nil {
		t.Fatalf("decode %s: %v", text, err)
	}
	return document
}

// jsonOf describes a value the way a failure message can be read: containers
// come out as their JSON, so a wrong branch of the document shows itself.
func jsonOf(t *testing.T, value any) string {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal %v: %v", value, err)
	}
	return string(encoded)
}

// TestNavigateOnAPathThatIsThere runs JoltUtilsNavigateTest's valid cases
// against all three entry points. A path that exists is not where they differ,
// so one table is enough for all of them.
func TestNavigateOnAPathThatIsThere(t *testing.T) {
	source := mustDecode(t, jsonSource)

	cases := []struct {
		path []any
		want string
	}{
		{[]any{"a", "b", 0}, `0`},
		{[]any{"a", "b", 1}, `1`},
		{[]any{"a", "b", 2}, `2`},
		{[]any{"a", "b", 3}, `1.618`},
		{[]any{"p", 0}, `"m"`},
		{[]any{"p", 1}, `"n"`},
		{[]any{"p", 2, "1"}, `1`},
		{[]any{"p", 2, "2"}, `2`},
		{[]any{"p", 2, "pi"}, `3.14159`},
		{[]any{"x"}, `"y"`},

		// The containers themselves: a path may stop before the leaves.
		{[]any{"a"}, `{"b":[0,1,2,1.618]}`},
		{[]any{"a", "b"}, `[0,1,2,1.618]`},
		{[]any{"p"}, `["m","n",{"1":1,"2":2,"pi":3.14159}]`},
		{[]any{"p", 2}, `{"1":1,"2":2,"pi":3.14159}`},
	}

	entryPoints := []struct {
		name     string
		navigate func(defaultValue any, source any, path ...any) (any, error)
	}{
		{"Navigate", func(_, source any, path ...any) (any, error) {
			return utils.Navigate(source, path...), nil
		}},
		{"NavigateStrict", func(_, source any, path ...any) (any, error) {
			return utils.NavigateStrict(source, path...)
		}},
		{"NavigateOrDefault", func(defaultValue, source any, path ...any) (any, error) {
			return utils.NavigateOrDefault(defaultValue, source, path...), nil
		}},
	}

	for _, entry := range entryPoints {
		for _, testCase := range cases {
			t.Run(fmt.Sprintf("%s/%v", entry.name, testCase.path), func(t *testing.T) {
				got, err := entry.navigate(nil, source, testCase.path...)
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if rendered := jsonOf(t, got); rendered != testCase.want {
					t.Fatalf("got %s, want %s", rendered, testCase.want)
				}
			})
		}
	}
}

// TestNavigateCannotTellAMissingMemberFromANull is the contract navigate's
// javadoc claims and cannot keep: Map.get answers null for both, and so does
// this.
func TestNavigateCannotTellAMissingMemberFromANull(t *testing.T) {
	source := mustDecode(t, `{"n":null,"x":"y"}`)

	for _, path := range [][]any{{"missing"}, {"missing", "deeper"}, {"n"}, {"x", "below-a-scalar"}} {
		if got := utils.Navigate(source, path...); got != nil {
			t.Fatalf("path %v: got %v, want nil", path, got)
		}
	}
}

// TestNavigateStrictReportsEveryWayAPathCanFail walks the branches of
// navigateStrict, whose whole reason to exist is that a bad path is reported
// instead of being answered as nil.
func TestNavigateStrictReportsEveryWayAPathCanFail(t *testing.T) {
	source := mustDecode(t, jsonSource)

	cases := []struct {
		name   string
		source any
		path   []any
		want   string
	}{
		{"nil path step", source, []any{nil}, "path is nil"},
		{"member that is not there", source, []any{"pants", "shoes"}, "no entry for 'pants'"},
		{"index past the end", source, []any{"a", "b", 4}, "outside the range of the array"},
		{"negative index", source, []any{"a", "b", -1}, "outside the range of the array"},
		{"int where an object member is wanted", source, []any{0}, "no entry for '0'"},
		{"member where an array index is wanted", source, []any{"a", "b", "0"}, "trying to be used as an array index"},
		{"a step below a scalar", source, []any{"x", "y"}, "object and array source types"},
		{"nil source", nil, []any{"a"}, "source is nil"},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got, err := utils.NavigateStrict(testCase.source, testCase.path...)
			if err == nil {
				t.Fatalf("got %s, want an error", jsonOf(t, got))
			}
			if !strings.Contains(err.Error(), testCase.want) {
				t.Fatalf("error %q does not mention %q", err, testCase.want)
			}
		})
	}
}

// TestNavigateStrictRefusesTheIndexJustPastTheEnd pins the one place where the
// reference's bounds check is off by one: it refuses an index outside the list
// but lets index == Len reach List.get, which fails there. Both are an error
// here, so the verdict agrees and only the kind of failure is ours to choose.
func TestNavigateStrictRefusesTheIndexJustPastTheEnd(t *testing.T) {
	source := mustDecode(t, jsonSourceEmpty)

	if _, err := utils.NavigateStrict(source, "h", 2); err == nil {
		t.Fatal("index == Len was accepted; the reference fails there too")
	}
}

// TestNavigateOrDefaultAnswersTheDefault runs the cases
// JoltUtilsNavigateTest.navigateOrDefault_testCases asserts, plus one more way
// to reach an empty object.
func TestNavigateOrDefaultAnswersTheDefault(t *testing.T) {
	source := mustDecode(t, jsonSourceEmpty)

	for _, path := range [][]any{
		{"a", "b"},         // two levels that do not exist at all
		{"h", -3},          // a negative index into an array that exists
		{"h", 4},           // an index past the end of an array that exists
		{"e", "f", "nope"}, // a member that is not in an empty object
	} {
		if got := utils.NavigateOrDefault("pants", source, path...); got != "pants" {
			t.Fatalf("path %v: got %v, want the default", path, got)
		}
	}
}

// TestNavigateOrDefaultKeepsANullItFound is the difference between checking a
// key and reading it: the reference's defaulting variant asks containsKey first,
// so a member that holds null is found, and what it found is null.
func TestNavigateOrDefaultKeepsANullItFound(t *testing.T) {
	source := mustDecode(t, `{"n":null}`)

	if got := utils.NavigateOrDefault("pants", source, "n"); got != nil {
		t.Fatalf("NavigateOrDefault: got %v, want nil", got)
	}
	// NavigateSafe is the deprecated name for the same function, and has to agree.
	if got := utils.NavigateSafe("pants", source, "n"); got != nil {
		t.Fatalf("NavigateSafe: got %v, want nil", got)
	}
}
