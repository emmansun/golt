package verify

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/doc"
	"github.com/emmansun/golt/mapping"
)

// Statuses a fixture result can report.
const (
	// StatusEqual: both programs produced the same canonical output.
	StatusEqual = "equal"
	// StatusDifferent: both programs produced an output, and the canonical
	// outputs differ.
	StatusDifferent = "different"
	// StatusError: at least one side failed on this fixture.
	StatusError = "error"
)

// Gates a comparison can report.
const (
	// GateRejected: a side could not be compiled. Compare reports this as the
	// error of the call instead of as a comparison, so a returned comparison
	// never carries this gate.
	GateRejected = "rejected"
	// GateUnverified: no fixture failed with a difference, but at least one
	// fixture errored or no fixture was supplied.
	GateUnverified = "unverified"
	// GateMismatch: at least one fixture produced different outputs.
	GateMismatch = "mismatch"
	// GateVerified: every fixture produced equal outputs and at least one
	// fixture was supplied.
	GateVerified = "verified"
)

// Sides a failure can be attributed to.
const (
	SideBefore = "before"
	SideAfter  = "after"
)

// Phases a side failure can happen in.
const (
	// PhaseDecode: a document could not be decoded.
	PhaseDecode = "decode"
	// PhaseCompile: a program could not be compiled.
	PhaseCompile = "compile"
	// PhaseTransform: the compiled chain failed on the fixture input.
	PhaseTransform = "transform"
	// PhaseEncode: the output could not be encoded as canonical JSON.
	PhaseEncode = "encode"
)

// Fixture is one named input document, the same type the mapping package uses
// for fixture replay.
type Fixture = mapping.Fixture

// Compare runs both programs over every fixture and reports the strict
// comparison of their outputs.
//
// Fixture names must be non-empty and unique; a bad fixture list fails with
// the invalid-fixture code. Results are sorted by fixture name. Both sides run
// on independent copies of the input, so the fixtures passed in are not
// modified.
//
// The gate is mismatch when any fixture produced different outputs, verified
// when at least one fixture was supplied and every fixture produced equal
// outputs, and unverified otherwise (no fixtures, or at least one fixture
// errored on a side). Compilation failures are returned as errors, not as a
// comparison.
func Compare(before, after *Program, fixtures []Fixture) (*Comparison, error) {
	if before == nil || after == nil {
		return nil, &mapping.Error{Code: mapping.CodeInternal, Message: "verify: both programs are required"}
	}
	sorted, err := sortFixtures(fixtures)
	if err != nil {
		return nil, err
	}
	fixturesDigest, err := hashFixtures(sorted)
	if err != nil {
		return nil, &mapping.Error{Code: mapping.CodeInternal, Message: fmt.Sprintf("verify: hashing fixtures: %v", err)}
	}
	comparison := &Comparison{
		SchemaVersion: SchemaVersion,
		Gate:          GateUnverified,
		BeforeHash:    before.Hash(),
		AfterHash:     after.Hash(),
		FixturesHash:  fixturesDigest,
		Fixtures:      len(sorted),
		Results:       make([]Result, 0, len(sorted)),
	}
	for _, fixture := range sorted {
		comparison.Results = append(comparison.Results, compareFixture(before, after, fixture))
	}
	comparison.Gate = gateFor(comparison.Results)
	return comparison, nil
}

// CompareJSON decodes and compiles both sides and compares them with
// [Compare]. Each side is dispatched by JSON shape: an array is a chainr spec
// and an object is a mapping table, so a spec can be compared with a table as
// well as with another spec. A side that cannot be decoded or compiled fails
// the call.
func CompareJSON(before, after []byte, fixtures []Fixture) (*Comparison, error) {
	beforeProgram, err := compileJSON(before, SideBefore)
	if err != nil {
		return nil, err
	}
	afterProgram, err := compileJSON(after, SideAfter)
	if err != nil {
		return nil, err
	}
	return Compare(beforeProgram, afterProgram, fixtures)
}

// GateFor reports the gate a set of fixture results earns. It is exported for
// callers that build a comparison result from another runner; [Compare] uses
// it directly.
func GateFor(results []Result) string {
	return gateFor(results)
}

// SortFixtures returns a copy of fixtures sorted by name. It validates that
// every name is non-empty and unique, failing with the invalid-fixture code
// exactly as [Compare] does, so a caller can prepare and label the fixtures it
// passes to Compare without a second check.
func SortFixtures(fixtures []Fixture) ([]Fixture, error) {
	return sortFixtures(fixtures)
}

// HashFixtures returns the canonical SHA-256 of the sorted fixture list, using
// the same list layout and hash as the fixturesHash field of a [Comparison].
// Names must be non-empty and unique.
func HashFixtures(fixtures []Fixture) (string, error) {
	sorted, err := sortFixtures(fixtures)
	if err != nil {
		return "", err
	}
	return hashFixtures(sorted)
}

func gateFor(results []Result) string {
	if len(results) == 0 {
		return GateUnverified
	}
	errored := false
	for _, result := range results {
		switch result.Status {
		case StatusDifferent:
			return GateMismatch
		case StatusError:
			errored = true
		}
	}
	if errored {
		return GateUnverified
	}
	return GateVerified
}

func sortFixtures(fixtures []Fixture) ([]Fixture, error) {
	seen := make(map[string]bool, len(fixtures))
	for _, fixture := range fixtures {
		if fixture.Name == "" {
			return nil, &mapping.Error{Code: mapping.CodeInvalidFixture, Message: "verify: fixture name must not be empty"}
		}
		if seen[fixture.Name] {
			return nil, &mapping.Error{
				Code:    mapping.CodeInvalidFixture,
				Message: fmt.Sprintf("verify: duplicate fixture name %q", fixture.Name),
				Fixture: fixture.Name,
			}
		}
		seen[fixture.Name] = true
	}
	sorted := append([]Fixture(nil), fixtures...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
	return sorted, nil
}

func hashFixtures(fixtures []Fixture) (string, error) {
	list := doc.NewArraySize(len(fixtures))
	for _, fixture := range fixtures {
		object := doc.NewObjectSize(2)
		object.Set("name", fixture.Name)
		object.Set("input", fixture.Input)
		list.Append(object)
	}
	return golt.CanonicalHash(list)
}

type sideRun struct {
	output    any
	canonical []byte
	trace     *TraceSummary
	err       *SideError
}

func runSide(program *Program, input any, side string) sideRun {
	trace, err := program.chain.Trace(input, nil)
	if err != nil {
		return sideRun{err: &SideError{Side: side, Phase: PhaseTransform, Message: err.Error()}}
	}
	summary := summarizeTrace(trace)
	encoded, err := golt.CanonicalJSON(trace.Output)
	if err != nil {
		return sideRun{trace: summary, err: &SideError{Side: side, Phase: PhaseEncode, Message: err.Error()}}
	}
	return sideRun{output: trace.Output, canonical: encoded, trace: summary}
}

func compareFixture(before, after *Program, fixture Fixture) Result {
	result := Result{Name: fixture.Name}
	beforeRun := runSide(before, fixture.Input, SideBefore)
	afterRun := runSide(after, fixture.Input, SideAfter)
	if beforeRun.trace != nil || afterRun.trace != nil {
		result.Trace = &TraceReport{Before: beforeRun.trace, After: afterRun.trace}
	}
	switch {
	case beforeRun.err != nil && afterRun.err != nil:
		result.Status = StatusError
		result.Error = beforeRun.err
		result.Errors = []SideError{*beforeRun.err, *afterRun.err}
		return result
	case beforeRun.err != nil:
		result.Status = StatusError
		result.Error = beforeRun.err
		return result
	case afterRun.err != nil:
		result.Status = StatusError
		result.Error = afterRun.err
		return result
	}
	if bytes.Equal(beforeRun.canonical, afterRun.canonical) {
		result.Status = StatusEqual
		result.Output = json.RawMessage(beforeRun.canonical)
		return result
	}
	result.Status = StatusDifferent
	result.Differences = strictDiff(beforeRun.output, afterRun.output)
	if len(result.Differences) == 0 {
		// The canonical bytes differed, so report the rendering even if the
		// value-level walk found nothing to attribute it to.
		result.Differences = []Difference{{
			Path:   "$",
			Kind:   DifferenceValue,
			Before: string(beforeRun.canonical),
			After:  string(afterRun.canonical),
		}}
	}
	return result
}

func summarizeTrace(trace *golt.Trace) *TraceSummary {
	if trace == nil {
		return nil
	}
	summary := &TraceSummary{Steps: len(trace.Steps)}
	for _, step := range trace.Steps {
		summary.Writes += len(step.Writes)
		summary.Unresolved += len(step.Unresolved)
		summary.Changes += len(step.Changes)
		for _, write := range step.Writes {
			summary.RuleWrites = append(summary.RuleWrites, RuleWrite{
				Step:      step.Index,
				Operation: step.Operation,
				Rule:      write.Rule,
				From:      write.From,
				To:        write.To,
			})
		}
		for _, unresolved := range step.Unresolved {
			summary.UnresolvedWrites = append(summary.UnresolvedWrites, UnresolvedWrite{
				Step:      step.Index,
				Operation: step.Operation,
				Rule:      unresolved.Rule,
				From:      unresolved.From,
			})
		}
	}
	return summary
}
