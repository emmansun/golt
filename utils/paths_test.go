package utils_test

import (
	"errors"
	"testing"

	"github.com/emmansun/golt/utils"
)

// TestListKeyChains runs JoltUtilsTest.testListKeyChains: the chains are in
// document order, and navigating each one lands on the next flattened value.
func TestListKeyChains(t *testing.T) {
	source := mustDecode(t, jsonSource)

	chains := utils.ListKeyChains(source)
	flattened := []string{`0`, `1`, `2`, `1.618`, `"m"`, `"n"`, `1`, `2`, `3.14159`, `"y"`}
	if len(chains) != len(flattened) {
		t.Fatalf("got %d chains, want %d", len(chains), len(flattened))
	}
	for index, chain := range chains {
		if got := jsonOf(t, utils.Navigate(source, chain...)); got != flattened[index] {
			t.Fatalf("chain %v: got %s, want %s", chain, got, flattened[index])
		}
	}
}

// TestListKeyChainsNamesEmptyContainersAsLeaves is the case the javadoc calls
// out: an empty object or array has nothing below it, so it is where the path
// stops rather than a level that is skipped.
func TestListKeyChainsNamesEmptyContainersAsLeaves(t *testing.T) {
	source := mustDecode(t, jsonSourceEmpty)

	want := [][]any{{"e", "f"}, {"e", "g"}, {"h", 0}, {"h", 1}}
	chains := utils.ListKeyChains(source)
	if len(chains) != len(want) {
		t.Fatalf("got %d chains, want %d: %v", len(chains), len(want), chains)
	}
	for index, chain := range chains {
		if len(chain) != len(want[index]) {
			t.Fatalf("chain %d is %v, want %v", index, chain, want[index])
		}
		for step := range chain {
			if chain[step] != want[index][step] {
				t.Fatalf("chain %d is %v, want %v", index, chain, want[index])
			}
		}
		if !utils.IsVacantJson(utils.Navigate(source, chain...)) {
			t.Fatalf("chain %v does not end on something vacant", chain)
		}
	}

	// A source with no leaves at all has no chains, and neither has a scalar.
	for _, document := range []any{mustDecode(t, `{}`), mustDecode(t, `[]`), mustDecode(t, `"y"`), nil} {
		if chains := utils.ListKeyChains(document); len(chains) != 0 {
			t.Fatalf("%v: got %v, want no chains", document, chains)
		}
	}
}

func TestListKeyChainsFromStartBelowOneMember(t *testing.T) {
	if got := utils.ListKeyChainsFrom("k", mustDecode(t, `{}`)); len(got) != 1 || len(got[0]) != 1 || got[0][0] != "k" {
		t.Fatalf("got %v, want one chain naming k", got)
	}

	chains := utils.ListKeyChainsFrom("k", mustDecode(t, `{"a":1,"b":[2]}`))
	if len(chains) != 2 {
		t.Fatalf("got %d chains, want 2", len(chains))
	}
	if chains[0][0] != "k" || chains[0][1] != "a" || chains[1][0] != "k" || chains[1][1] != "b" {
		t.Fatalf("got %v", chains)
	}
}

// TestToSimpleTraversrPath covers the spelling a SimpleTraversr spec reads back:
// member names stand alone, indices are bracketed, and a dot follows every step
// but the last — including an index, which is why a.b.[0] and not a.b[0].
func TestToSimpleTraversrPath(t *testing.T) {
	cases := []struct {
		path []any
		want string
	}{
		{[]any{"a", "b", 0}, "a.b.[0]"},
		{[]any{0, "b"}, "[0].b"},
		{[]any{"a", 2, "pi"}, "a.[2].pi"},
		{[]any{"x"}, "x"},
		{[]any{3}, "[3]"},
		{[]any{}, ""},
	}

	for _, testCase := range cases {
		got, err := utils.ToSimpleTraversrPath(testCase.path)
		if err != nil {
			t.Fatalf("%v: %v", testCase.path, err)
		}
		if got != testCase.want {
			t.Fatalf("%v: got %q, want %q", testCase.path, got, testCase.want)
		}
	}

	for _, path := range [][]any{{"a", 1.5}, {true}} {
		if _, err := utils.ToSimpleTraversrPath(path); !errors.Is(err, utils.ErrUnsupported) {
			t.Fatalf("%v: got %v, want ErrUnsupported", path, err)
		}
	}
}

// TestEveryChainSurvivesItsSpelling walks the whole document through the string
// form of each chain, which is what JoltUtilsTest.testE2E does with a
// SimpleTraversal: the spelling and the walk have to name the same place.
func TestEveryChainSurvivesItsSpelling(t *testing.T) {
	source := mustDecode(t, jsonSource)

	for _, chain := range utils.ListKeyChains(source) {
		spelling, err := utils.ToSimpleTraversrPath(chain)
		if err != nil {
			t.Fatalf("%v: %v", chain, err)
		}
		steps, err := parseSimpleTraversrPath(spelling)
		if err != nil {
			t.Fatalf("%q: %v", spelling, err)
		}
		if got, want := jsonOf(t, utils.Navigate(source, steps...)), jsonOf(t, utils.Navigate(source, chain...)); got != want {
			t.Fatalf("%q: got %s, want %s", spelling, got, want)
		}
	}
}

// parseSimpleTraversrPath is deliberately the small inverse of the spelling, so
// that a round trip cannot pass by both sides being wrong in the same way. It
// reads only what ToSimpleTraversrPath writes.
func parseSimpleTraversrPath(spelling string) ([]any, error) {
	steps := []any{}
	for start := 0; start < len(spelling); {
		if start < len(spelling) && spelling[start] == '[' {
			end := start + 1
			for end < len(spelling) && spelling[end] != ']' {
				end++
			}
			if end == len(spelling) {
				return nil, errors.New("unclosed index")
			}
			index := 0
			for _, digit := range spelling[start+1 : end] {
				index = index*10 + int(digit-'0')
			}
			steps = append(steps, index)
			start = end + 1
			if start < len(spelling) && spelling[start] == '.' {
				start++
			}
			continue
		}
		end := start
		for end < len(spelling) && spelling[end] != '.' && spelling[end] != '[' {
			end++
		}
		steps = append(steps, spelling[start:end])
		start = end + 1
	}
	return steps, nil
}
