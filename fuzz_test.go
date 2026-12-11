package golt_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/golden"
)

// fuzzOps is every operation a compiled spec can be asked for. The fuzz target
// runs one spec through all of them instead of having the fuzzer guess an
// operation name: a garbage name stops at ErrUnknownOp and measures nothing.
var fuzzOps = []string{
	"shift",
	"default",
	"remove",
	"sort",
	"cardinality",
	"modify-overwrite-beta",
	"modify-default-beta",
	"modify-define-beta",
	golt.ChainrOp,
}

// FuzzSpecAndDocument asserts the one property that a fixed corpus cannot,
// however many hand-written cases it holds: whatever bytes a caller hands over,
// the library either refuses the spec with a *SpecError (or an ErrUnknownOp for
// a step nobody registered) or produces a document. Never a panic, and never an
// error of a kind the caller cannot branch on.
//
// The corpus seeds it — 183 specs the reference implementation accepted and 65
// it refused — so the fuzzer starts from shapes that matter and mutates outwards
// from there. A mutation that stops being JSON costs one Decode and nothing
// else, which keeps the run near the valid inputs. The inputs that used to crash
// it are committed under testdata/fuzz, which every `go test` replays: the
// fuzzer found them once, and should not have to find them twice.
func FuzzSpecAndDocument(f *testing.F) {
	records, err := golden.Load(corpusPath)
	if err != nil {
		f.Fatalf("loading %s: %v", corpusPath, err)
	}
	for _, record := range records {
		f.Add(string(record.Spec), string(record.Input))
	}

	f.Fuzz(func(t *testing.T, specText, documentText string) {
		for _, op := range fuzzOps {
			fuzzOne(t, op, specText, documentText)
		}
	})
}

// fuzzOne compiles specText as op and, if it compiles, runs documentText
// through it. Each operation gets its own decode of both texts, because a
// transform is allowed to mutate the document it is handed: a shared copy would
// let one operation's edits decide what the next one sees.
func fuzzOne(t *testing.T, op, specText, documentText string) {
	t.Helper()

	spec, err := golt.Decode([]byte(specText))
	if err != nil {
		return // not a document; coping with that is the parser's business
	}

	transform, err := golt.StandardRegistry().New(op, spec)
	if err != nil {
		var specErr *golt.SpecError
		if !errors.As(err, &specErr) && !errors.Is(err, golt.ErrUnknownOp) {
			t.Fatalf("%s: compiling %s: %v is neither a *SpecError nor an ErrUnknownOp", op, specText, err)
		}
		return
	}

	document, err := golt.Decode([]byte(documentText))
	if err != nil {
		return
	}
	out, err := transform.Transform(document, nil)
	if err != nil {
		return
	}

	// Every documented caller marshals what came back, so the output has to be a
	// document. NaN and the infinities are the one lawful exception: they are
	// numbers the JVM produces ("=toDouble('NaN')") and JSON cannot spell, so
	// encoding/json refuses them on purpose rather than because the output is
	// malformed.
	if _, err := json.Marshal(out); err != nil {
		var unsupported *json.UnsupportedValueError
		if !errors.As(err, &unsupported) {
			t.Fatalf("%s: marshalling the output of %s: %v", op, specText, err)
		}
	}
}
