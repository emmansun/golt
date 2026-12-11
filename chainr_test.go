package golt

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/emmansun/golt/internal/diff"
	"github.com/emmansun/golt/internal/doc"
)

func decodeChain(t *testing.T, raw string) any {
	t.Helper()
	value, err := doc.Decode([]byte(raw))
	if err != nil {
		t.Fatalf("decoding %s: %v", raw, err)
	}
	return value
}

// TestChainRunsStepsInOrder: each step receives what the previous one produced,
// so a default after a shift fills in a document the shift created rather than
// the one that came in.
func TestChainRunsStepsInOrder(t *testing.T) {
	spec := decodeChain(t, `[
		{"operation":"shift","spec":{"a":"b"}},
		{"operation":"default","spec":{"c":3}}
	]`)
	transform, err := StandardRegistry().New("chainr", spec)
	if err != nil {
		t.Fatalf("compiling the chain: %v", err)
	}
	got, err := transform.Transform(decodeChain(t, `{"a":1,"c":"not mine"}`), nil)
	if err != nil {
		t.Fatalf("transform failed: %v", err)
	}
	want := decodeChain(t, `{"b":1,"c":3}`)
	if differences := diff.Compare(want, got); len(differences) != 0 {
		t.Errorf("chain produced %v, want %s: %+v", got, `{"b":1,"c":3}`, differences)
	}
}

// TestChainOfOneSort: a chain with a single step still works, and the sort step
// needs no spec at all.
func TestChainOfOneSort(t *testing.T) {
	transform, err := StandardRegistry().New("chainr", decodeChain(t, `[{"operation":"sort"}]`))
	if err != nil {
		t.Fatalf("compiling the chain: %v", err)
	}
	got, err := transform.Transform(decodeChain(t, `{"b":1,"a":2}`), nil)
	if err != nil {
		t.Fatalf("transform failed: %v", err)
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if string(encoded) != `{"a":2,"b":1}` {
		t.Errorf("chain produced %s, want the members sorted", encoded)
	}
}

// TestChainNeedsOnlyWhatItsStepsNeed: the chain is compiled by whatever registry
// is asked, so a registry holding one operation can run a chain of one.
func TestChainNeedsOnlyWhatItsStepsNeed(t *testing.T) {
	reg := NewRegistry()
	reg.RegisterNoSpec("sort", newSort)

	transform, err := reg.Chain(decodeChain(t, `[{"operation":"sort"}]`))
	if err != nil {
		t.Fatalf("compiling the chain: %v", err)
	}
	if _, err := transform.Transform(decodeChain(t, `[2,1]`), nil); err != nil {
		t.Fatalf("transform failed: %v", err)
	}
}

// TestChainRejectsBadSpecs covers the syntax the reference implementation
// validates while the chain is built, rather than when the first document
// arrives.
func TestChainRejectsBadSpecs(t *testing.T) {
	tests := []struct {
		name string
		spec string
	}{
		{"the spec has to be an array", `{}`},
		{"an empty array is not a chain", `[]`},
		{"an entry has to be an object", `[[{"operation":"shift"}]]`},
		{"an entry needs an operation", `[{"spec":{}}]`},
		{"an operation is a string", `[{"operation":1}]`},
		{"a blank operation is not a name", `[{"operation":"  "}]`},
		{"a chain cannot contain itself", `[{"operation":"chainr","spec":[]}]`},
		{"shift needs a spec", `[{"operation":"shift"}]`},
		{"a null spec is refused by the operation", `[{"operation":"shift","spec":null}]`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := StandardRegistry().New("chainr", decodeChain(t, test.spec))
			var specErr *SpecError
			if !errors.As(err, &specErr) {
				t.Fatalf("compiling %s: got %v, want a *SpecError", test.spec, err)
			}
		})
	}
}

// TestChainReportsAnUnknownStep: an operation nobody registered is not a
// malformed spec, so it stays distinguishable from one.
func TestChainReportsAnUnknownStep(t *testing.T) {
	_, err := StandardRegistry().New("chainr", decodeChain(t, `[{"operation":"nope","spec":{}}]`))
	if !errors.Is(err, ErrUnknownOp) {
		t.Fatalf("got %v, want an ErrUnknownOp", err)
	}
}

// TestChainIsTheStandardRegistry: the package level entry point compiles a spec
// of stock operations, and refuses a bad one the same way New does.
func TestChainIsTheStandardRegistry(t *testing.T) {
	chain, err := Chain(decodeChain(t, `[{"operation":"default","spec":{"a":1}}]`))
	if err != nil {
		t.Fatalf("compiling the chain: %v", err)
	}
	got, err := chain.Transform(decodeDocument(t, `{}`), nil)
	if err != nil {
		t.Fatalf("transform failed: %v", err)
	}
	if differences := diff.Compare(decodeChain(t, `{"a":1}`), got); len(differences) != 0 {
		t.Errorf("chain produced %v, want {\"a\":1}: %+v", got, differences)
	}

	_, err = Chain(decodeChain(t, `[]`))
	var specErr *SpecError
	if !errors.As(err, &specErr) {
		t.Fatalf("compiling an empty array: got %v, want a *SpecError", err)
	}
}
