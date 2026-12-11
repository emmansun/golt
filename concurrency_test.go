package golt

import (
	"encoding/json"
	"fmt"
	"sync"
	"testing"

	"github.com/emmansun/golt/internal/doc"
)

// renderDocument is the JSON text of a document, for comparing two runs. It is
// safe to call from a goroutine owned by the test, so it does not fail the test
// itself.
func renderDocument(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprintf("%v", value)
	}
	return string(encoded)
}

// decodeDocument is decodeChain for a document, for the tests that need a fresh
// container on every call.
func decodeDocument(t *testing.T, raw string) any {
	t.Helper()
	value, err := doc.Decode([]byte(raw))
	if err != nil {
		t.Fatalf("decoding %s: %v", raw, err)
	}
	return value
}

// TestOneChainServesManyDocuments: a chain compiled once is run by many
// goroutines at the same time, each with a document of its own, and every run
// produces what the single-threaded run produced. Run under -race, this is the
// evidence for the concurrency paragraph of the Transform documentation.
func TestOneChainServesManyDocuments(t *testing.T) {
	spec := decodeChain(t, `[
		{"operation":"shift","spec":{"a":"a","b":"b","n":"n"}},
		{"operation":"modify-overwrite-beta","spec":{"n":"=toInteger","s":"=concat('x',@(1,b))"}},
		{"operation":"default","spec":{"d":1}},
		{"operation":"cardinality","spec":{"d":"ONE"}},
		{"operation":"remove","spec":{"drop":""}},
		{"operation":"sort"}
	]`)
	chain, err := Chain(spec)
	if err != nil {
		t.Fatalf("compiling the chain: %v", err)
	}

	const document = `{"a":"aa","b":"bb","n":"7","drop":true}`
	first, err := chain.Transform(decodeDocument(t, document), nil)
	if err != nil {
		t.Fatalf("transform failed: %v", err)
	}
	want := renderDocument(first)

	const workers, rounds = 8, 100
	var group sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		group.Add(1)
		go func() {
			defer group.Done()
			for round := 0; round < rounds; round++ {
				got, err := chain.Transform(decodeDocument(t, document), nil)
				if err != nil {
					t.Error(err)
					return
				}
				if text := renderDocument(got); text != want {
					t.Errorf("got %s, want %s", text, want)
					return
				}
			}
		}()
	}
	group.Wait()
}
