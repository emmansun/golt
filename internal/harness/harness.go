// Package harness runs the golden corpus against golt and turns the outcome into
// a machine-readable report.
//
// It knows nothing about any individual operation: a Producer supplies the value
// golt produced for a record, and the harness decides whether that matches what
// the reference implementation produced.
package harness

import (
	"errors"
	"fmt"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/diff"
	"github.com/emmansun/golt/internal/golden"
)

// Status is the outcome for one corpus record.
type Status string

const (
	// Pass: golt agreed with the reference implementation.
	Pass Status = "pass"
	// Mismatch: golt disagreed. See Result.Mismatch for how.
	Mismatch Status = "mismatch"
	// Unimplemented: golt does not claim to implement the operation yet. Not a
	// failure, but not coverage either.
	Unimplemented Status = "unimplemented"
)

// MismatchKind says how golt disagreed with the reference implementation.
type MismatchKind string

const (
	// Output: both produced a document, and the documents differ.
	Output MismatchKind = "output"
	// UnexpectedError: the reference produced a document, golt failed.
	UnexpectedError MismatchKind = "unexpected-error"
	// MissingError: the reference rejected the spec, golt accepted it.
	MissingError MismatchKind = "missing-error"
	// WrongPhase: both rejected the spec, but at different points. A spec the
	// reference refuses to compile must not be accepted and then fail later: the
	// caller who wrote it needs to hear about it when the chain is built.
	WrongPhase MismatchKind = "wrong-phase"
)

// ErrorInfo is an error reduced to what belongs in a report.
type ErrorInfo struct {
	// Phase is "spec" when the spec could not be compiled, "transform" when the
	// transformation itself failed.
	Phase   string `json:"phase"`
	Message string `json:"message"`
}

func errorInfo(err error) *ErrorInfo {
	phase := "transform"
	var specErr *golt.SpecError
	if errors.As(err, &specErr) {
		phase = "spec"
	}
	return &ErrorInfo{Phase: phase, Message: err.Error()}
}

// Result is the outcome for one record.
type Result struct {
	ID       string            `json:"id"`
	Op       string            `json:"op"`
	Status   Status            `json:"status"`
	Mismatch MismatchKind      `json:"mismatch,omitempty"`
	Diffs    []diff.Difference `json:"diffs,omitempty"`
	// DiffsTruncated reports that further differences were dropped, so that a
	// large diff does not bury the first few.
	DiffsTruncated bool       `json:"diffsTruncated,omitempty"`
	Error          *ErrorInfo `json:"error,omitempty"`
	Want           *ErrorInfo `json:"wantError,omitempty"`
}

// Totals counts records by status.
type Totals struct {
	Records       int `json:"records"`
	Pass          int `json:"pass"`
	Mismatch      int `json:"mismatch"`
	Unimplemented int `json:"unimplemented"`
}

// Report is the whole run. It is the contract with anything reading the output,
// so field names are part of the interface.
type Report struct {
	Golden  string             `json:"golden"`
	Totals  Totals             `json:"totals"`
	ByOp    map[string]*Totals `json:"byOp"`
	Results []*Result          `json:"results"`
}

// Options tunes a run.
type Options struct {
	// MaxDiffs caps the differences recorded per record. Zero means 20.
	MaxDiffs int
}

// Producer returns the document golt produced for a record, or the error it
// failed with. Returning an error wrapping golt.ErrUnknownOp marks the record
// unimplemented rather than failed.
type Producer func(record *golden.Record) (any, error)

// RegistryProducer runs records through a registry: compile the spec, then
// transform a fresh copy of the input.
func RegistryProducer(registry *golt.Registry) Producer {
	return func(record *golden.Record) (any, error) {
		spec, err := record.SpecValue()
		if err != nil {
			return nil, err
		}
		transform, err := registry.New(record.Op, spec)
		if err != nil {
			return nil, err
		}
		input, err := record.InputValue()
		if err != nil {
			return nil, err
		}
		ctx, err := record.ContextValue()
		if err != nil {
			return nil, err
		}
		return transform.Transform(input, golt.Context(ctx))
	}
}

// Run measures every record and returns the report. Records are reported in the
// order given.
func Run(records []*golden.Record, produce Producer, opts Options) *Report {
	maxDiffs := opts.MaxDiffs
	if maxDiffs <= 0 {
		maxDiffs = 20
	}
	report := &Report{
		ByOp:    make(map[string]*Totals, 8),
		Results: make([]*Result, 0, len(records)),
	}
	for _, record := range records {
		result := run(record, produce, maxDiffs)
		report.Results = append(report.Results, result)
		count(report, record.Op, result.Status)
	}
	return report
}

func run(record *golden.Record, produce Producer, maxDiffs int) *Result {
	result := &Result{ID: record.ID, Op: record.Op}
	got, err := produce(record)

	switch {
	// A reflection record names a Java class as its operation, which the reference
	// resolves and golt cannot: the name is unknown on purpose, and refusing to build
	// the chain is the same verdict the reference reaches with the same spec. Every
	// other unknown name still means the operation has not been built yet.
	case errors.Is(err, golt.ErrUnknownOp) && record.Reflection:
		result.Status = Pass
	case errors.Is(err, golt.ErrUnknownOp):
		result.Status = Unimplemented
	case err != nil && record.ExpectError:
		info := errorInfo(err)
		if info.Phase == record.Error.Phase {
			result.Status = Pass
			break
		}
		// The reference implementation dies here rather than refusing, and only a port that
		// refuses the same malformed spec at build time can do better: the caller hears
		// about the mistake before the first document arrives, and no document is at stake
		// because the reference produced none.
		if record.ReferenceCrashed && info.Phase == "spec" {
			result.Status = Pass
			break
		}
		result.Status = Mismatch
		result.Mismatch = WrongPhase
		result.Error = info
		result.Want = &ErrorInfo{Phase: record.Error.Phase, Message: record.Error.Message}
	case err != nil:
		result.Status = Mismatch
		result.Mismatch = UnexpectedError
		result.Error = errorInfo(err)
	case record.ExpectError:
		result.Status = Mismatch
		result.Mismatch = MissingError
		result.Want = &ErrorInfo{Phase: record.Error.Phase, Message: record.Error.Message}
	default:
		want, err := record.ExpectedValue()
		if err != nil {
			result.Status = Mismatch
			result.Mismatch = UnexpectedError
			result.Error = errorInfo(fmt.Errorf("reading the corpus: %w", err))
			break
		}
		diffs := diff.Compare(want, got)
		if len(diffs) == 0 {
			result.Status = Pass
			break
		}
		result.Status = Mismatch
		result.Mismatch = Output
		if len(diffs) > maxDiffs {
			diffs = diffs[:maxDiffs]
			result.DiffsTruncated = true
		}
		result.Diffs = diffs
	}
	return result
}

func count(report *Report, op string, status Status) {
	opTotals, ok := report.ByOp[op]
	if !ok {
		opTotals = &Totals{}
		report.ByOp[op] = opTotals
	}
	for _, totals := range []*Totals{&report.Totals, opTotals} {
		totals.Records++
		switch status {
		case Pass:
			totals.Pass++
		case Mismatch:
			totals.Mismatch++
		case Unimplemented:
			totals.Unimplemented++
		}
	}
}
