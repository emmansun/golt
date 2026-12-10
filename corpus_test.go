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
	// One fixture calls functions its own Java test installs, so the run
	// installs them too; nothing else in the corpus needs them.
	harness.InstallFixtureFunctions()
	return harness.Run(records, harness.RegistryProducer(golt.StandardRegistry()), harness.Options{})
}

// checkOp asserts that one operation ran the expected number of fixtures and
// agreed on every one of them.
func checkOp(t *testing.T, report *harness.Report, op string, records int) {
	t.Helper()
	totals := report.ByOp[op]
	if totals == nil {
		t.Fatalf("the corpus has no %s records", op)
	}
	if totals.Records != records {
		t.Errorf("%s: ran %d records, want %d", op, totals.Records, records)
	}
	if totals.Pass != totals.Records {
		t.Errorf("%s: %d of %d pass", op, totals.Pass, totals.Records)
	}
}

// checkNoMismatch asserts that no operation disagreed anywhere, and names the
// records that did.
func checkNoMismatch(t *testing.T, report *harness.Report) {
	t.Helper()
	if report.Totals.Mismatch != 0 {
		t.Errorf("%d records mismatch across all operations", report.Totals.Mismatch)
	}
	for _, result := range report.Results {
		if result.Status == harness.Mismatch {
			t.Errorf("%s: %s", result.ID, result.Mismatch)
		}
	}
}

// TestShiftIsGreen is the exit criterion of the milestone that built shift: every
// fixture the reference implementation shifts has to come out the same, and
// nothing may mismatch. The unimplemented count is deliberately not asserted:
// it is the coverage figure, and it is expected to fall as operations land.
func TestShiftIsGreen(t *testing.T) {
	report := runCorpus(t)

	checkOp(t, report, "shift", 63)
	checkNoMismatch(t, report)
}

// TestModifyIsGreen is the exit criterion of the three modify modes. They share
// one implementation, so the aliases are counted together: 36 overwrite, 22
// default and 21 define fixtures.
func TestModifyIsGreen(t *testing.T) {
	report := runCorpus(t)

	for op, records := range map[string]int{
		"modify-overwrite-beta": 36,
		"modify-default-beta":   22,
		"modify-define-beta":    21,
	} {
		checkOp(t, report, op, records)
	}
	checkNoMismatch(t, report)
}

// TestDefaultAndCardinalityAreGreen covers the two operations that landed
// beside the modifier and share its path elements.
func TestDefaultAndCardinalityAreGreen(t *testing.T) {
	report := runCorpus(t)

	checkOp(t, report, "default", 13)
	checkOp(t, report, "cardinality", 9)
	checkNoMismatch(t, report)
}

// TestEveryOperationIsGreen is the exit criterion of the last milestone: the
// whole corpus passes and nothing is left unimplemented. The earlier milestone
// tests only had to hold their own operation still; this one holds all of them.
func TestEveryOperationIsGreen(t *testing.T) {
	report := runCorpus(t)

	checkOp(t, report, "remove", 11)
	checkOp(t, report, "sort", 1)
	checkOp(t, report, "chainr", 7)
	checkNoMismatch(t, report)

	if report.Totals.Unimplemented != 0 {
		t.Errorf("%d of %d records are unimplemented", report.Totals.Unimplemented, report.Totals.Records)
	}
	if report.Totals.Pass != report.Totals.Records {
		t.Errorf("%d of %d records pass", report.Totals.Pass, report.Totals.Records)
	}
}
