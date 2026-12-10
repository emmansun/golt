package golt_test

import (
	"testing"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/golden"
	"github.com/emmansun/golt/internal/harness"
)

const corpusPath = "testdata/golden.jsonl"

func runCorpus(t *testing.T) *harness.Report {
	t.Helper()
	records, err := golden.Load(corpusPath)
	if err != nil {
		t.Fatal(err)
	}
	return harness.Run(records, harness.RegistryProducer(golt.StandardRegistry()), harness.Options{})
}

// TestShiftIsGreen is the exit criterion of the milestone that built shift: every
// fixture the reference implementation shifts has to come out the same, and
// nothing may mismatch. The unimplemented count is deliberately not asserted:
// it is the coverage figure, and it is expected to fall as operations land.
func TestShiftIsGreen(t *testing.T) {
	report := runCorpus(t)

	shift := report.ByOp["shift"]
	if shift == nil {
		t.Fatal("the corpus has no shift records")
	}
	if shift.Records != 63 {
		t.Errorf("ran %d shift records, want 63", shift.Records)
	}
	if shift.Pass != shift.Records {
		t.Errorf("shift: %d of %d pass", shift.Pass, shift.Records)
	}
	if report.Totals.Mismatch != 0 {
		t.Errorf("%d records mismatch across all operations", report.Totals.Mismatch)
	}
	for _, result := range report.Results {
		if result.Status == harness.Mismatch {
			t.Errorf("%s: %s", result.ID, result.Mismatch)
		}
	}
}
