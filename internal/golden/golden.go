// Package golden reads testdata/golden.jsonl: the differential corpus produced by
// tools/goldengen from the reference implementation's own test fixtures.
//
// The corpus is committed, so reading it needs no JVM. This package knows how a
// case is written down and nothing about how it is transformed.
package golden

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"

	"github.com/emmansun/golt/internal/doc"
)

// Failure is the error the reference implementation produced for a case that was
// expected to fail.
type Failure struct {
	Phase   string `json:"phase"` // "spec" or "transform"
	Type    string `json:"type"`  // the Java exception, for triage only
	Message string `json:"message"`
}

// Record is one case: a spec, the document it was given, and what came out.
type Record struct {
	ID      string `json:"id"`
	Op      string `json:"op"`
	Fixture string `json:"fixture"`

	// Raw messages rather than decoded values, so that every run gets its own
	// copy: a transform is allowed to mutate its input.
	Input   json.RawMessage `json:"input"`
	Spec    json.RawMessage `json:"spec"`
	Context json.RawMessage `json:"context,omitempty"`

	// Expected is what the reference produced. It is absent when the spec was
	// supposed to be rejected.
	Expected json.RawMessage `json:"expected"`

	ExpectError bool     `json:"expectError,omitempty"`
	Error       *Failure `json:"error,omitempty"`

	// ReferenceCrashed marks a record where the reference implementation did not refuse
	// the spec but died, with an exception that names no rule: a NullPointerException, a
	// ClassCastException. A port that recognises the malformed spec and refuses it while
	// the chain is built is refusing earlier, which is the outcome the caller wants; the
	// harness therefore accepts a spec-phase refusal here, and only here.
	ReferenceCrashed bool `json:"referenceCrashed,omitempty"`

	// Reflection marks a record whose operation name is a Java class name. The reference
	// implementation resolves such a name by reflection; golt has none, so an unregistered
	// name is its answer: the caller hears that the chain cannot be built, at the same
	// phase, rather than that the operation is missing from the port. The harness
	// therefore reads ErrUnknownOp here as agreement instead of as unimplemented, and only
	// here. S11 is where the boundary is published; these records are what keeps it
	// measured.
	Reflection bool `json:"reflection,omitempty"`

	// Where the fixture's own stated expectation and the reference disagreed when
	// the corpus was generated. Informational: a port is measured against
	// Expected, not against the fixture.
	TypeDiff  bool     `json:"typeDiff,omitempty"`
	ValueDiff bool     `json:"valueDiff,omitempty"`
	Diffs     []string `json:"diffs,omitempty"`
}

// HasExpected reports whether the record carries an output document.
func (r *Record) HasExpected() bool { return len(bytes.TrimSpace(r.Expected)) > 0 }

// InputValue decodes the input document. Each call returns an independent value.
func (r *Record) InputValue() (any, error) { return Decode(r.Input) }

// SpecValue decodes the spec.
func (r *Record) SpecValue() (any, error) { return Decode(r.Spec) }

// ExpectedValue decodes the output the reference produced.
func (r *Record) ExpectedValue() (any, error) { return Decode(r.Expected) }

// ContextValue decodes the modifier context, which is absent on most records.
func (r *Record) ContextValue() (map[string]any, error) {
	value, err := Decode(r.Context)
	if err != nil || value == nil {
		return nil, err
	}
	ctx, ok := value.(*doc.Object)
	if !ok {
		return nil, fmt.Errorf("golden: %s: context is %T, not an object", r.ID, value)
	}
	return ctx.Map(), nil
}

// Decode turns raw JSON into the document shape the rest of the module uses:
// numbers become json.Number so that no literal is rounded on the way in.
func Decode(raw json.RawMessage) (any, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}
	value, err := doc.Decode(raw)
	if err != nil {
		return nil, fmt.Errorf("golden: %w", err)
	}
	return value, nil
}

// Load reads every record in path.
//
// It fails on a malformed line, a duplicate id, or a record that neither expects
// an error nor records an output: each of those means the corpus and its reader
// have drifted apart, and a silent pass would hide whatever caused it.
func Load(path string) ([]*Record, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var records []*Record
	seen := make(map[string]struct{})
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64<<10), 8<<20)
	for line := 1; scanner.Scan(); line++ {
		data := bytes.TrimSpace(scanner.Bytes())
		if len(data) == 0 {
			continue
		}
		record := new(Record)
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		if err := dec.Decode(record); err != nil {
			return nil, fmt.Errorf("golden: %s:%d: %w", path, line, err)
		}
		if err := record.validate(); err != nil {
			return nil, fmt.Errorf("golden: %s:%d: %w", path, line, err)
		}
		if _, duplicate := seen[record.ID]; duplicate {
			return nil, fmt.Errorf("golden: %s:%d: duplicate id %q", path, line, record.ID)
		}
		seen[record.ID] = struct{}{}
		records = append(records, record)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("golden: %s: %w", path, err)
	}
	return records, nil
}

var phases = map[string]bool{"spec": true, "transform": true}

func (r *Record) validate() error {
	switch {
	case r.ID == "":
		return fmt.Errorf("record without an id")
	case r.Op == "":
		return fmt.Errorf("%s: record without an op", r.ID)
	}
	switch {
	case r.ExpectError && r.Error == nil:
		return fmt.Errorf("%s: expectError without an error", r.ID)
	case r.ExpectError && !phases[r.Error.Phase]:
		return fmt.Errorf("%s: error phase %q is neither spec nor transform", r.ID, r.Error.Phase)
	case !r.ExpectError && r.Error != nil:
		return fmt.Errorf("%s: error recorded without expectError", r.ID)
	case !r.ExpectError && r.ReferenceCrashed:
		return fmt.Errorf("%s: referenceCrashed without expectError", r.ID)
	case !r.ExpectError && r.Reflection:
		return fmt.Errorf("%s: reflection without expectError", r.ID)
	case !r.ExpectError && !r.HasExpected():
		return fmt.Errorf("%s: neither an expected output nor an expected failure", r.ID)
	}
	return nil
}
