package harness

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/diff"
	"github.com/emmansun/golt/internal/golden"
)

const corpusPath = "../../testdata/golden.jsonl"

func corpus(t *testing.T) []*golden.Record {
	t.Helper()
	records, err := golden.Load(corpusPath)
	if err != nil {
		t.Fatal(err)
	}
	return records
}

// echoProducer produces what the reference produced, which must therefore pass.
func echoProducer(record *golden.Record) (any, error) {
	if record.ExpectError {
		if record.Error.Phase == "spec" {
			return nil, &golt.SpecError{Reason: record.Error.Message}
		}
		return nil, errors.New(record.Error.Message)
	}
	return record.ExpectedValue()
}

// TestCorpusIsSelfConsistent runs the whole corpus through the comparison and
// expects no differences. It is the end-to-end check of the reader, the number
// rules and the report: if the corpus can disagree with itself, nothing measured
// against it means anything.
func TestCorpusIsSelfConsistent(t *testing.T) {
	report := Run(corpus(t), echoProducer, Options{})

	if report.Totals.Records != 250 {
		t.Fatalf("ran %d records, want 250", report.Totals.Records)
	}
	if report.Totals.Pass != 250 || report.Totals.Mismatch != 0 {
		t.Fatalf("totals = %+v, want everything to pass", report.Totals)
	}
}

// TestNothingIsImplementedYet records the starting position honestly: with no
// factory registered, every record is unimplemented except the two that name a
// Java class as their operation, where an unregistered name is already the answer
// the reference gives and therefore a pass rather than a gap.
func TestNothingIsImplementedYet(t *testing.T) {
	records := corpus(t)
	report := Run(records, RegistryProducer(golt.NewRegistry()), Options{})

	reflected := 0
	for _, record := range records {
		if record.Reflection {
			reflected++
		}
	}
	if reflected == 0 {
		t.Fatal("no reflection records: the corpus no longer marks the S11 boundary")
	}
	if report.Totals.Unimplemented+reflected != report.Totals.Records || report.Totals.Pass != reflected {
		t.Fatalf("totals = %+v, want every record unimplemented except the %d reflection records", report.Totals, reflected)
	}
	if report.Totals.Mismatch != 0 {
		t.Fatalf("an unimplemented operation is not a failure, got %+v", report.Totals)
	}
}

// TestLostPrecisionIsCaught reproduces the failure a float64 port would have on
// the one record where the reference implementation's exact decimal matters.
func TestLostPrecisionIsCaught(t *testing.T) {
	var target *golden.Record
	for _, record := range corpus(t) {
		if record.ID == "modifier/functions/mathTests.overwrite" {
			target = record
		}
	}
	if target == nil {
		t.Fatal("no mathTests.overwrite record")
	}

	produce := func(record *golden.Record) (any, error) {
		value, err := record.ExpectedValue()
		if err != nil {
			return nil, err
		}
		// Round the BigDecimal the way a double would.
		data7, _ := value.(*golt.Object).Get("data7")
		data7.(*golt.Object).Set("bigIntMulBigDec", json.Number("1.5241578753238838E58"))
		return value, nil
	}

	report := Run([]*golden.Record{target}, produce, Options{})
	if report.Totals.Mismatch != 1 {
		t.Fatalf("totals = %+v, want one mismatch", report.Totals)
	}
	result := report.Results[0]
	if result.Mismatch != Output {
		t.Errorf("mismatch kind = %q, want %q", result.Mismatch, Output)
	}
	if len(result.Diffs) != 1 {
		t.Fatalf("diffs = %+v, want exactly one", result.Diffs)
	}
	if result.Diffs[0].Path != "$.data7.bigIntMulBigDec" || result.Diffs[0].Kind != diff.KindNumber {
		t.Errorf("diff = %+v, want the number at $.data7.bigIntMulBigDec", result.Diffs[0])
	}
}

func TestDifferencesAreTruncated(t *testing.T) {
	record := record(t, `{"id":"a","op":"shift","fixture":"f","input":{},"spec":{},"expected":{"a":1,"b":2,"c":3}}`)
	report := Run([]*golden.Record{record}, func(*golden.Record) (any, error) {
		return golt.NewObject(), nil
	}, Options{MaxDiffs: 2})

	result := report.Results[0]
	if len(result.Diffs) != 2 {
		t.Fatalf("got %d diffs, want the cap of 2", len(result.Diffs))
	}
	if !result.DiffsTruncated {
		t.Error("want the report to say that differences were dropped")
	}
}

func TestFailures(t *testing.T) {
	rejectSpec := `{"id":"a","op":"shift","fixture":"f","input":{},"spec":{},"expectError":true,"error":{"phase":"spec","type":"SpecException","message":"bad RHS"}}`
	rejectTransform := `{"id":"a","op":"shift","fixture":"f","input":{},"spec":{},"expectError":true,"error":{"phase":"transform","type":"TransformException","message":"bad input"}}`
	referenceCrash := `{"id":"a","op":"default","fixture":"f","input":{},"spec":null,"expectError":true,"error":{"phase":"transform","type":"NullPointerException","message":"c is null"},"referenceCrashed":true}`
	reflection := `{"id":"a","op":"chainr","fixture":"f","input":{},"spec":[{"operation":"java.lang.String"}],"expectError":true,"error":{"phase":"spec","type":"SpecException","message":"no such transform"},"reflection":true}`
	accept := `{"id":"a","op":"shift","fixture":"f","input":{},"spec":{},"expected":{}}`

	specFailure := func(*golden.Record) (any, error) { return nil, &golt.SpecError{Reason: "bad RHS"} }
	transformFailure := func(*golden.Record) (any, error) { return nil, errors.New("boom") }
	succeeds := func(*golden.Record) (any, error) { return golt.NewObject(), nil }

	tests := []struct {
		name      string
		line      string
		produce   Producer
		want      Status
		wantKind  MismatchKind
		wantPhase string // the phase reported for golt's own error, if any
	}{
		{
			name: "a rejected spec is a pass when it was supposed to be rejected",
			line: rejectSpec, produce: specFailure, want: Pass,
		},
		{
			name: "rejecting at the wrong point",
			line: rejectSpec, produce: transformFailure, want: Mismatch, wantKind: WrongPhase, wantPhase: "transform",
		},
		{
			name: "accepting a spec the reference refuses",
			line: rejectSpec, produce: succeeds, want: Mismatch, wantKind: MissingError,
		},
		{
			name: "failing where the reference succeeded",
			line: accept, produce: specFailure, want: Mismatch, wantKind: UnexpectedError, wantPhase: "spec",
		},
		{
			name: "a transform failure where the reference succeeded",
			line: accept, produce: transformFailure, want: Mismatch, wantKind: UnexpectedError, wantPhase: "transform",
		},
		{
			name: "an unimplemented operation is not a failure",
			line: accept,
			produce: func(*golden.Record) (any, error) {
				return nil, golt.ErrUnknownOp
			},
			want: Unimplemented,
		},
		{
			// The record names a Java class, so an unregistered name is golt's answer
			// rather than a gap: the reference refuses the same spec at the same phase.
			name: "an unknown name on a reflection record is the answer",
			line: reflection,
			produce: func(*golden.Record) (any, error) {
				return nil, golt.ErrUnknownOp
			},
			want: Pass,
		},
		{
			name: "the reference failure mirrors into the report",
			line: rejectTransform, produce: transformFailure, want: Pass,
		},
		{
			// A crash names no rule, so refusing the same spec while the chain is built is
			// the same verdict one step earlier rather than a disagreement.
			name: "refusing earlier than a reference crash is a pass",
			line: referenceCrash, produce: specFailure, want: Pass,
		},
		{
			name: "accepting a spec the reference crashed on is still a miss",
			line: referenceCrash, produce: succeeds, want: Mismatch, wantKind: MissingError,
		},
		{
			// The mark is what excuses the early refusal; a refusal the reference made
			// deliberately does not get it.
			name: "a reference refusal is not excused at the wrong phase",
			line: rejectTransform, produce: specFailure, want: Mismatch, wantKind: WrongPhase,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			report := Run([]*golden.Record{record(t, test.line)}, test.produce, Options{})
			result := report.Results[0]
			if result.Status != test.want {
				t.Fatalf("status = %q, want %q (%+v)", result.Status, test.want, result)
			}
			if test.wantKind != "" && result.Mismatch != test.wantKind {
				t.Errorf("mismatch kind = %q, want %q", result.Mismatch, test.wantKind)
			}
			if test.wantPhase != "" {
				if result.Error == nil || result.Error.Phase != test.wantPhase {
					t.Errorf("error = %+v, want phase %q", result.Error, test.wantPhase)
				}
			}
		})
	}
}

func TestReportIsMachineReadable(t *testing.T) {
	report := Run(corpus(t), echoProducer, Options{})
	report.Golden = corpusPath

	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"golden", "totals", "byOp", "results"} {
		if _, ok := decoded[key]; !ok {
			t.Errorf("report has no %q", key)
		}
	}
	byOp := decoded["byOp"].(map[string]any)
	shift := byOp["shift"].(map[string]any)
	if shift["records"] == nil || shift["pass"] == nil {
		t.Errorf("byOp entries do not carry counts: %v", shift)
	}
}

func TestTotalsAreCountedPerOperation(t *testing.T) {
	records := []*golden.Record{
		record(t, `{"id":"a","op":"shift","fixture":"f","input":{},"spec":{},"expected":{}}`),
		record(t, `{"id":"b","op":"sort","fixture":"f","input":{},"spec":null,"expected":{}}`),
	}
	report := Run(records, echoProducer, Options{})

	if got := report.ByOp["shift"]; got == nil || got.Records != 1 || got.Pass != 1 {
		t.Errorf("shift totals = %+v", got)
	}
	if got := report.ByOp["sort"]; got == nil || got.Records != 1 || got.Pass != 1 {
		t.Errorf("sort totals = %+v", got)
	}
	if report.Totals.Records != 2 || report.Totals.Pass != 2 {
		t.Errorf("totals = %+v", report.Totals)
	}
}

// record builds a golden.Record through the real loader, so that the tests share
// the corpus's own validation instead of hand-building a struct that could drift.
func record(t *testing.T, line string) *golden.Record {
	t.Helper()
	path := filepath.Join(t.TempDir(), "one.jsonl")
	if err := os.WriteFile(path, []byte(line+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	records, err := golden.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return records[0]
}
