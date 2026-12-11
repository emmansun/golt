package golt

import (
	"strings"
	"testing"

	"github.com/emmansun/golt/internal/diff"
)

// incrementsSpec is the reference's chainr/increments fixture: four default
// steps, one key each.
const incrementsSpec = `[
	{"operation":"default","spec":{"0":"0"}},
	{"operation":"default","spec":{"1":"1"}},
	{"operation":"default","spec":{"2":"2"}},
	{"operation":"default","spec":{"3":"3"}}
]`

// TestChainrRunsASubset: TransformRange runs [start, end) the way the
// reference's transform(from, to, input, context) does. Its transform(to, input)
// overload is TransformRange(0, to, input, nil), so these four ranges cover both.
// The expected documents are the fixture files the reference compares against.
func TestChainrRunsASubset(t *testing.T) {
	chain, err := Chain(decodeChain(t, incrementsSpec))
	if err != nil {
		t.Fatalf("compiling the chain: %v", err)
	}

	tests := []struct {
		name       string
		start, end int
		want       string
	}{
		{"0 to 1", 0, 1, `{"0":"0"}`},
		{"0 to 3", 0, 3, `{"0":"0","1":"1","2":"2"}`},
		{"1 to 3", 1, 3, `{"1":"1","2":"2"}`},
		{"1 to 4", 1, 4, `{"1":"1","2":"2","3":"3"}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := chain.TransformRange(test.start, test.end, NewObject(), nil)
			if err != nil {
				t.Fatalf("transform range: %v", err)
			}
			want := decodeDocument(t, test.want)
			if differences := diff.Compare(want, got); len(differences) != 0 {
				t.Errorf("range gave %v, want %s: %+v", got, test.want, differences)
			}
		})
	}
}

// TestChainrRefusesBadRanges: the four ranges the reference's failTests expects
// a TransformException for, refused with the same words.
func TestChainrRefusesBadRanges(t *testing.T) {
	chain, err := Chain(decodeChain(t, incrementsSpec))
	if err != nil {
		t.Fatalf("compiling the chain: %v", err)
	}
	for _, test := range []struct{ start, end int }{{0, 0}, {-2, 2}, {0, -2}, {1, 10000}} {
		_, err := chain.TransformRange(test.start, test.end, NewObject(), nil)
		if err == nil {
			t.Errorf("range %d to %d was accepted", test.start, test.end)
			continue
		}
		if !strings.Contains(err.Error(), "invalid from and to parameters") {
			t.Errorf("range %d to %d failed with %q", test.start, test.end, err)
		}
	}
}
