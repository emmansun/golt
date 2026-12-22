package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/buildinfo"
	"github.com/emmansun/golt/internal/diff"
)

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
	return path
}

func decodeDocument(t *testing.T, raw []byte) any {
	t.Helper()
	value, err := golt.Decode(raw)
	if err != nil {
		t.Fatalf("decoding %s: %v", raw, err)
	}
	return value
}

func checkDocument(t *testing.T, want string, got any) {
	t.Helper()
	if differences := diff.Compare(decodeDocument(t, []byte(want)), got); len(differences) != 0 {
		t.Errorf("got %v, want %s: %+v", got, want, differences)
	}
}

// field returns the member key of a decoded object.
func field(t *testing.T, value any, key string) any {
	t.Helper()
	object, ok := value.(*golt.Object)
	if !ok {
		t.Fatalf("%v is %T, want an object", value, value)
	}
	member, present := object.Get(key)
	if !present {
		t.Fatalf("object has no member %q", key)
	}
	return member
}

// TestTraceSpecReportsAndSummarizes: the JSON report goes to stdout, the
// summary to stderr, and the summary names the unmatched input and unused
// rules.
func TestTraceSpecReportsAndSummarizes(t *testing.T) {
	dir := t.TempDir()
	spec := writeFile(t, dir, "spec.json", `[
		{"operation": "shift", "spec": {"a": "a"}},
		{"operation": "modify-overwrite-beta", "spec": {"b?": "=toInteger"}}
	]`)
	input := writeFile(t, dir, "input.json", `{"a": 1, "extra": {}}`)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-spec", spec, "-input", input}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
	}

	report := decodeDocument(t, stdout.Bytes())
	checkDocument(t, `{"a": 1}`, field(t, report, "output"))
	coverage := field(t, report, "coverage")
	checkDocument(t, `["$.extra"]`, field(t, coverage, "unmatchedInput"))
	checkDocument(t, `[
		{"step": 0, "operation": "shift", "rule": "$.a", "matches": 1, "writes": 1, "unresolved": 0},
		{"step": 1, "operation": "modify-overwrite-beta", "rule": "$.b", "matches": 0, "writes": 0, "unresolved": 0}
	]`, field(t, coverage, "rules"))

	wantSummary := "steps: 2, writes: 1, unresolved: 0\n" +
		"unmatched input (1):\n  $.extra\n" +
		"unused rules (1):\n  step 1 modify-overwrite-beta $.b\n"
	if stderr.String() != wantSummary {
		t.Errorf("stderr is:\n%s\nwant:\n%s", stderr.String(), wantSummary)
	}
}

// TestTraceTableCompilesFirst: -table traces the chain the mapping table
// compiles to, and a run with nothing left over is clean for -strict.
func TestTraceTableCompilesFirst(t *testing.T) {
	dir := t.TempDir()
	table := writeFile(t, dir, "table.json", `{"rules": [{"from": "a", "to": "b"}]}`)
	input := writeFile(t, dir, "input.json", `{"a": 1}`)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-table", table, "-input", input, "-strict"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
	}
	report := decodeDocument(t, stdout.Bytes())
	checkDocument(t, `{"b": 1}`, field(t, report, "output"))
	wantSummary := "steps: 1, writes: 1, unresolved: 0\n" +
		"unmatched input: none\n" +
		"unused rules: none\n"
	if stderr.String() != wantSummary {
		t.Errorf("stderr is:\n%s\nwant:\n%s", stderr.String(), wantSummary)
	}
}

// TestStrictFailsOnCoverageGaps: -strict exits 1 when input was unmatched or a
// rule was unused, and still writes the report and summary.
func TestStrictFailsOnCoverageGaps(t *testing.T) {
	dir := t.TempDir()
	spec := writeFile(t, dir, "spec.json", `[{"operation": "shift", "spec": {"a": "a", "missing": "missing"}}]`)
	input := writeFile(t, dir, "input.json", `{"a": 1, "extra": 2}`)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-spec", spec, "-input", input, "-strict"}, &stdout, &stderr); code != 1 {
		t.Fatalf("exit is %d, want 1", code)
	}
	if stdout.Len() == 0 {
		t.Error("the report was not written")
	}
	if !strings.Contains(stderr.String(), "unmatched input (1):\n  $.extra\n") {
		t.Errorf("stderr is %q, want the unmatched input path", stderr.String())
	}
	if !strings.Contains(stderr.String(), "unused rules (1):\n  step 0 shift $.missing\n") {
		t.Errorf("stderr is %q, want the unused rule", stderr.String())
	}
}

// TestSummaryWithoutCoverage: a chain whose first step reports no rules says
// that unmatched input was not reported rather than claiming there was none.
func TestSummaryWithoutCoverage(t *testing.T) {
	dir := t.TempDir()
	spec := writeFile(t, dir, "spec.json", `[{"operation": "default", "spec": {"a": 1}}]`)
	input := writeFile(t, dir, "input.json", `{}`)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-spec", spec, "-input", input}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "unmatched input: not reported") {
		t.Errorf("stderr is %q, want the not-reported note", stderr.String())
	}
}

// TestTraceTableReportsEntryCoverage: tracing a mapping table reports which
// entries of its lookup tables the run used, both in the JSON coverage and in
// the stderr summary.
func TestTraceTableReportsEntryCoverage(t *testing.T) {
	dir := t.TempDir()
	runtimeTable := writeFile(t, dir, "runtime.json", `{
		"lookups": {"country": {"entries": {"United States": "US", "France": "FR"}}},
		"rules": [{"from": "country", "to": "code", "lookup": "country", "unknown": "drop"}]
	}`)
	stockTable := writeFile(t, dir, "stock.json", `{
		"mode": "stock",
		"lookups": {"country": {"entries": {"United States": "US", "France": "FR"}}},
		"rules": [{"from": "country", "to": "code", "lookup": "country", "unknown": "drop"}]
	}`)
	france := writeFile(t, dir, "france.json", `{"country": "France"}`)
	unitedStates := writeFile(t, dir, "united-states.json", `{"country": "United States"}`)

	tests := []struct {
		name      string
		table     string
		input     string
		output    string
		mode      string
		covered   string
		uncovered string
	}{
		{"runtime", runtimeTable, france, `{"code": "FR"}`, "runtime", `["France"]`, `["United States"]`},
		{"stock", stockTable, unitedStates, `{"code": "US"}`, "stock", `["United States"]`, `["France"]`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run([]string{"-table", test.table, "-input", test.input}, &stdout, &stderr); code != 0 {
				t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
			}
			report := decodeDocument(t, stdout.Bytes())
			checkDocument(t, test.output, field(t, report, "output"))
			coverage := field(t, report, "coverage")
			checkDocument(t, `[{
				"name": "country",
				"mode": "`+test.mode+`",
				"businessRules": [0],
				"totalEntries": 2,
				"usedEntries": 1,
				"coveredEntries": `+test.covered+`,
				"uncoveredEntries": `+test.uncovered+`
			}]`, field(t, coverage, "tables"))
			wantSummary := "tables:\n  country (" + test.mode + "): 1/2 entries used\n"
			if !strings.HasSuffix(stderr.String(), wantSummary) {
				t.Errorf("stderr is:\n%s\nwant suffix:\n%s", stderr.String(), wantSummary)
			}
			if !strings.Contains(stderr.String(), "unused rules: none\n") {
				t.Errorf("stderr is %q, want no unused rules", stderr.String())
			}
		})
	}
}

// TestTraceOutWritesAFile: -out redirects the report to a file, leaving stdout
// empty, while the summary still goes to stderr.
func TestTraceOutWritesAFile(t *testing.T) {
	dir := t.TempDir()
	spec := writeFile(t, dir, "spec.json", `[{"operation": "shift", "spec": {"a": "b"}}]`)
	input := writeFile(t, dir, "input.json", `{"a": 1}`)
	out := filepath.Join(dir, "report.json")

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-spec", spec, "-input", input, "-out", out}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout is %q, want empty", stdout.String())
	}
	if stderr.Len() == 0 {
		t.Error("stderr is empty, want the summary")
	}
	written, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("reading the report file: %v", err)
	}
	checkDocument(t, `{"b": 1}`, field(t, decodeDocument(t, written), "output"))
}

// TestExitCodes: usage and I/O failures exit 2, a rejected spec or bad
// document exits 1, and -h exits 0.
func TestExitCodes(t *testing.T) {
	dir := t.TempDir()
	spec := writeFile(t, dir, "spec.json", `[{"operation": "shift", "spec": {"a": "b"}}]`)
	table := writeFile(t, dir, "table.json", `{"rules": [{"from": "a", "to": "b"}]}`)
	input := writeFile(t, dir, "input.json", `{"a": 1}`)
	badTable := writeFile(t, dir, "badtable.json", `{"rules": []}`)

	existingSpec := filepath.Join(dir, "spec.json")
	existingTable := filepath.Join(dir, "table.json")

	tests := []struct {
		name string
		args []string
		code int
	}{
		{"neither spec nor table", []string{"-input", input}, 2},
		{"both spec and table", []string{"-spec", existingSpec, "-table", existingTable, "-input", input}, 2},
		{"missing input", []string{"-spec", spec}, 2},
		{"unknown argument", []string{"-spec", spec, "-input", input, "extra"}, 2},
		{"unreadable spec", []string{"-spec", filepath.Join(dir, "absent.json"), "-input", input}, 2},
		{"unreadable table", []string{"-table", filepath.Join(dir, "absent.json"), "-input", input}, 2},
		{"unreadable input", []string{"-spec", spec, "-input", filepath.Join(dir, "absent.json")}, 2},
		{"malformed spec", []string{"-spec", writeFile(t, dir, "syntax.json", `[`), "-input", input}, 1},
		{"unknown operation", []string{"-spec", writeFile(t, dir, "op.json", `[{"operation": "nope"}]`), "-input", input}, 1},
		{"rejected table", []string{"-table", badTable, "-input", input}, 1},
		{"malformed input", []string{"-spec", spec, "-input", writeFile(t, dir, "broken.json", `{`)}, 1},
		{"help", []string{"-h"}, 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(test.args, &stdout, &stderr); code != test.code {
				t.Errorf("exit is %d, want %d: %s", code, test.code, stderr.String())
			}
		})
	}

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-table", table}, &stdout, &stderr); code != 2 {
		t.Fatalf("exit is %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "golttrace: -input is required") {
		t.Errorf("stderr is %q, want the missing input message", stderr.String())
	}
}

// TestVersionFlag: -version answers without a spec or input and prints the
// command name and build version to stdout.
func TestVersionFlag(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-version"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
	}
	want := "golttrace " + buildinfo.String() + "\n"
	if stdout.String() != want {
		t.Errorf("stdout is %q, want %q", stdout.String(), want)
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr is %q, want empty", stderr.String())
	}
}
