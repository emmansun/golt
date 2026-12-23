package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/buildinfo"
	"github.com/emmansun/golt/internal/diff"
	"github.com/emmansun/golt/internal/errorreport"
	"github.com/emmansun/golt/internal/fixtureio"
	"github.com/emmansun/golt/mapping"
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

// checkWitnessReportDocument checks the reportHash member is a canonical hash
// and compares the rest of a decoded witness report with want.
func checkWitnessReportDocument(t *testing.T, want string, report any) {
	t.Helper()
	object, ok := report.(*golt.Object)
	if !ok {
		t.Fatalf("witness report is %T, want an object", report)
	}
	hash, present := object.Get("reportHash")
	if !present {
		t.Fatal("witness report has no reportHash")
	}
	text, ok := hash.(string)
	if !ok || len(text) != 64 || strings.Trim(text, "0123456789abcdef") != "" {
		t.Fatalf("reportHash is %v, want 64 lowercase hex characters", hash)
	}
	object.Delete("reportHash")
	checkDocument(t, want, object)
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

// TestErrorFormat: -error-format json writes one compact JSON object to
// stderr with a stable code and, for a mapping table, the location of the
// problem, while the text format keeps the "golttrace: message" line and
// success output is unchanged.
func TestErrorFormat(t *testing.T) {
	dir := t.TempDir()
	unknownFn := writeFile(t, dir, "unknown-fn.json", `{"rules": [{"to": "b", "fn": "nope", "from": "a"}]}`)
	badTable := writeFile(t, dir, "broken-table.json", `{`)
	goodSpec := writeFile(t, dir, "spec.json", `[{"operation": "shift", "spec": {"a": "b"}}]`)
	badSpec := writeFile(t, dir, "broken-spec.json", `[`)
	unknownOp := writeFile(t, dir, "unknown-op.json", `[{"operation": "nope"}]`)
	defaultSpec := writeFile(t, dir, "default-spec.json", `[{"operation": "default", "spec": {"y": "fallback"}}]`)
	arrayInput := writeFile(t, dir, "array.json", `[1, 2]`)
	brokenInput := writeFile(t, dir, "broken-input.json", `{`)
	input := writeFile(t, dir, "input.json", `{"a": 1}`)
	missing := filepath.Join(dir, "absent.json")

	decodeError := func(t *testing.T, raw string) errorreport.Detail {
		t.Helper()
		if got := strings.Count(raw, "\n"); got != 1 {
			t.Errorf("stderr is %q, want one line of JSON", raw)
		}
		var payload struct {
			Error errorreport.Detail `json:"error"`
		}
		if err := json.Unmarshal([]byte(raw), &payload); err != nil {
			t.Fatalf("decoding stderr %q: %v", raw, err)
		}
		return payload.Error
	}

	t.Run("mapping error carries rule and path", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-table", unknownFn, "-input", input, "-error-format", "json"}, &stdout, &stderr); code != 1 {
			t.Fatalf("exit is %d, want 1: %s", code, stderr.String())
		}
		detail := decodeError(t, stderr.String())
		if detail.Code != mapping.CodeInvalidRule || detail.Rule == nil || *detail.Rule != 0 || detail.Path != "$.rules[0].fn" {
			t.Errorf("detail is %+v, want invalid-rule rule 0 at $.rules[0].fn", detail)
		}
	})

	t.Run("malformed table is a decode error", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-table", badTable, "-input", input, "-error-format", "json"}, &stdout, &stderr); code != 1 {
			t.Fatalf("exit is %d, want 1: %s", code, stderr.String())
		}
		detail := decodeError(t, stderr.String())
		if detail.Code != mapping.CodeDecode || detail.Path != "" {
			t.Errorf("detail is %+v, want decode-error", detail)
		}
	})

	t.Run("malformed spec is a decode error", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-spec", badSpec, "-input", input, "-error-format", "json"}, &stdout, &stderr); code != 1 {
			t.Fatalf("exit is %d, want 1: %s", code, stderr.String())
		}
		detail := decodeError(t, stderr.String())
		if detail.Code != errorreport.CodeDecode {
			t.Errorf("detail is %+v, want decode-error", detail)
		}
	})

	t.Run("unknown operation is an invalid spec", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-spec", unknownOp, "-input", input, "-error-format", "json"}, &stdout, &stderr); code != 1 {
			t.Fatalf("exit is %d, want 1: %s", code, stderr.String())
		}
		detail := decodeError(t, stderr.String())
		if detail.Code != errorreport.CodeInvalidSpec || detail.Message == "" {
			t.Errorf("detail is %+v, want invalid-spec", detail)
		}
	})

	t.Run("malformed input is a decode error", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-spec", goodSpec, "-input", brokenInput, "-error-format", "json"}, &stdout, &stderr); code != 1 {
			t.Fatalf("exit is %d, want 1: %s", code, stderr.String())
		}
		detail := decodeError(t, stderr.String())
		if detail.Code != errorreport.CodeDecode {
			t.Errorf("detail is %+v, want decode-error", detail)
		}
	})

	t.Run("transform failure falls back", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-spec", defaultSpec, "-input", arrayInput, "-error-format", "json"}, &stdout, &stderr); code != 1 {
			t.Fatalf("exit is %d, want 1: %s", code, stderr.String())
		}
		detail := decodeError(t, stderr.String())
		if detail.Code != errorreport.CodeTransform || detail.Message == "" {
			t.Errorf("detail is %+v, want transform-error", detail)
		}
	})

	t.Run("io error falls back", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-spec", goodSpec, "-input", missing, "-error-format", "json"}, &stdout, &stderr); code != 2 {
			t.Fatalf("exit is %d, want 2: %s", code, stderr.String())
		}
		detail := decodeError(t, stderr.String())
		if detail.Code != errorreport.CodeIO || detail.Message == "" {
			t.Errorf("detail is %+v, want io-error", detail)
		}
	})

	t.Run("usage error", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-input", input, "-error-format", "json"}, &stdout, &stderr); code != 2 {
			t.Fatalf("exit is %d, want 2: %s", code, stderr.String())
		}
		detail := decodeError(t, stderr.String())
		if detail.Code != errorreport.CodeUsage || !strings.Contains(detail.Message, "give exactly one of -spec and -table") {
			t.Errorf("detail is %+v, want usage error", detail)
		}
	})

	t.Run("unknown flag in json mode", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-bogus", "-error-format", "json"}, &stdout, &stderr); code != 2 {
			t.Fatalf("exit is %d, want 2: %s", code, stderr.String())
		}
		detail := decodeError(t, stderr.String())
		if detail.Code != errorreport.CodeUsage || !strings.Contains(detail.Message, "-bogus") {
			t.Errorf("detail is %+v, want usage error naming -bogus", detail)
		}
	})

	t.Run("unknown flag in text mode keeps the usage output", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-bogus"}, &stdout, &stderr); code != 2 {
			t.Fatalf("exit is %d, want 2: %s", code, stderr.String())
		}
		if stdout.Len() != 0 {
			t.Errorf("stdout is %q, want empty", stdout.String())
		}
		if !strings.Contains(stderr.String(), "flag provided but not defined: -bogus") ||
			!strings.Contains(stderr.String(), "Usage of golttrace:") {
			t.Errorf("stderr is %q, want the flag error and usage", stderr.String())
		}
	})

	t.Run("invalid format is a usage error", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-spec", goodSpec, "-input", input, "-error-format", "xml"}, &stdout, &stderr); code != 2 {
			t.Fatalf("exit is %d, want 2: %s", code, stderr.String())
		}
		if got, want := stderr.String(), "golttrace: -error-format must be text or json\n"; got != want {
			t.Errorf("stderr is %q, want %q", got, want)
		}
	})

	t.Run("text output is unchanged", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-table", unknownFn, "-input", input, "-error-format", "text"}, &stdout, &stderr); code != 1 {
			t.Fatalf("exit is %d, want 1: %s", code, stderr.String())
		}
		if got, want := stderr.String(), "golttrace: mapping: rule 0: unknown function \"nope\"\n"; got != want {
			t.Errorf("stderr is %q, want %q", got, want)
		}
	})

	t.Run("json format does not change success", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-spec", goodSpec, "-input", input, "-error-format", "json"}, &stdout, &stderr); code != 0 {
			t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
		}
		checkDocument(t, `{"b": 1}`, field(t, decodeDocument(t, stdout.Bytes()), "output"))
		if !strings.Contains(stderr.String(), "steps: 1") {
			t.Errorf("stderr is %q, want the summary", stderr.String())
		}
	})
}

// TestVersionFlag: -version answers without a spec or input and prints the
// command name and build version to stdout, even when another argument would
// fail flag parsing.
func TestVersionFlag(t *testing.T) {
	for _, args := range [][]string{{"-version"}, {"--version"}, {"-bogus", "-version"}} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 0 {
			t.Fatalf("%q exit is %d, want 0: %s", args, code, stderr.String())
		}
		want := "golttrace " + buildinfo.String() + "\n"
		if stdout.String() != want {
			t.Errorf("%q stdout is %q, want %q", args, stdout.String(), want)
		}
		if stderr.Len() != 0 {
			t.Errorf("%q stderr is %q, want empty", args, stderr.String())
		}
	}
}

// traceDetail decodes the one-line JSON error a command wrote to stderr.
func traceDetail(t *testing.T, raw string) errorreport.Detail {
	t.Helper()
	var payload struct {
		Error errorreport.Detail `json:"error"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatalf("decoding stderr %q: %v", raw, err)
	}
	return payload.Error
}

// TestTracePathReports: -path replaces the trace report with the path report,
// in JSON or -text form, and keeps the trace summary on stderr with a path
// line; an untouched path reports an empty event list.
func TestTracePathReports(t *testing.T) {
	dir := t.TempDir()
	spec := writeFile(t, dir, "spec.json", `[
		{"operation": "shift", "spec": {"a": "x", "b": "y"}},
		{"operation": "modify-overwrite-beta", "spec": {"x": "=toInteger"}},
		{"operation": "default", "spec": {"z": 0}},
		{"operation": "remove", "spec": {"y": ""}}
	]`)
	input := writeFile(t, dir, "input.json", `{"a": "2", "b": "keep"}`)

	t.Run("json report", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-spec", spec, "-input", input, "-path", "$.x"}, &stdout, &stderr); code != 0 {
			t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
		}
		report := decodeDocument(t, stdout.Bytes())
		checkDocument(t, `{
			"schemaVersion": 1,
			"path": "$.x",
			"events": [
				{
					"step": 0, "operation": "shift", "kind": "rule-write",
					"rule": "$.a", "from": "$.a", "to": "$.x", "relation": "exact",
					"change": {"path": "$.x", "kind": "added", "before": null, "after": "2"},
					"attributed": true
				},
				{
					"step": 1, "operation": "modify-overwrite-beta", "kind": "rule-write",
					"rule": "$.x", "to": "$.x", "relation": "exact",
					"change": {"path": "$.x", "kind": "changed", "before": "2", "after": 2},
					"attributed": true
				}
			]
		}`, report)
		if !strings.Contains(stderr.String(), "steps: 4") {
			t.Errorf("stderr is %q, want the trace summary", stderr.String())
		}
		if !strings.HasSuffix(stderr.String(), "path: $.x, events: 2\n") {
			t.Errorf("stderr is %q, want the path summary", stderr.String())
		}
	})

	t.Run("text report", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-spec", spec, "-input", input, "-path", "$.z", "-text"}, &stdout, &stderr); code != 0 {
			t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
		}
		want := "path: $.z\n" +
			"events: 1\n" +
			"  step 2 default\n" +
			"    step-change $.z (exact, added)\n"
		if got := stdout.String(); got != want {
			t.Errorf("stdout is:\n%s\nwant:\n%s", got, want)
		}
		if !strings.HasSuffix(stderr.String(), "path: $.z, events: 1\n") {
			t.Errorf("stderr is %q, want the path summary", stderr.String())
		}
	})

	t.Run("out writes a file", func(t *testing.T) {
		out := filepath.Join(dir, "path.json")
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-spec", spec, "-input", input, "-path", "$.x", "-out", out}, &stdout, &stderr); code != 0 {
			t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
		}
		if stdout.Len() != 0 {
			t.Errorf("stdout is %q, want empty", stdout.String())
		}
		written, err := os.ReadFile(out)
		if err != nil {
			t.Fatalf("reading the path report: %v", err)
		}
		checkDocument(t, `{"schemaVersion": 1, "path": "$.x", "events": [
			{"step": 0, "operation": "shift", "kind": "rule-write", "rule": "$.a", "from": "$.a", "to": "$.x", "relation": "exact",
				"change": {"path": "$.x", "kind": "added", "before": null, "after": "2"}, "attributed": true},
			{"step": 1, "operation": "modify-overwrite-beta", "kind": "rule-write", "rule": "$.x", "to": "$.x", "relation": "exact",
				"change": {"path": "$.x", "kind": "changed", "before": "2", "after": 2}, "attributed": true}
		]}`, decodeDocument(t, written))
	})

	t.Run("untouched path", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-spec", spec, "-input", input, "-path", "$.missing"}, &stdout, &stderr); code != 0 {
			t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
		}
		checkDocument(t, `{"schemaVersion": 1, "path": "$.missing", "events": []}`, decodeDocument(t, stdout.Bytes()))
		if !strings.HasSuffix(stderr.String(), "path: $.missing, events: 0\n") {
			t.Errorf("stderr is %q, want the empty path summary", stderr.String())
		}
	})

	t.Run("strict still applies", func(t *testing.T) {
		gappy := writeFile(t, dir, "gappy-spec.json", `[{"operation": "shift", "spec": {"a": "a", "missing": "missing"}}]`)
		gappyInput := writeFile(t, dir, "gappy-input.json", `{"a": 1, "extra": 2}`)
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-spec", gappy, "-input", gappyInput, "-path", "$.a", "-strict"}, &stdout, &stderr); code != 1 {
			t.Fatalf("exit is %d, want 1: %s", code, stderr.String())
		}
		if stdout.Len() == 0 {
			t.Error("the path report was not written")
		}
		if !strings.Contains(stderr.String(), "unused rules (1):\n  step 0 shift $.missing\n") {
			t.Errorf("stderr is %q, want the unused rule", stderr.String())
		}
	})

	t.Run("mapping table", func(t *testing.T) {
		table := writeFile(t, dir, "table.json", `{"rules": [{"from": "a", "to": "b"}]}`)
		tableInput := writeFile(t, dir, "table-input.json", `{"a": 1}`)
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-table", table, "-input", tableInput, "-path", "$.b"}, &stdout, &stderr); code != 0 {
			t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
		}
		report := decodeDocument(t, stdout.Bytes())
		events, ok := field(t, report, "events").(*golt.Array)
		if !ok || events.Len() != 1 {
			t.Fatalf("events is %v, want one event", field(t, report, "events"))
		}
		event, ok := events.At(0)
		if !ok {
			t.Fatal("the event is missing")
		}
		if kind := field(t, event, "kind"); kind != "rule-write" {
			t.Errorf("event kind is %v, want rule-write", kind)
		}
		if to := field(t, event, "to"); to != "$.b" {
			t.Errorf("event to is %v, want $.b", to)
		}
	})
}

// TestTraceWitnessReports: -spec with -witness reports the minimal inputs of
// uncovered rules in JSON or text form, takes fixtures from a file or a
// directory, keeps budget exhaustion under unmeasured with its reason, and
// writes the report to -out on request.
func TestTraceWitnessReports(t *testing.T) {
	dir := t.TempDir()
	spec := writeFile(t, dir, "spec.json", `[
		{"operation": "shift", "spec": {"a": "x", "b": "y"}},
		{"operation": "default", "spec": {"z": 0}}
	]`)
	fixtures := writeFile(t, dir, "fixtures.json", `[{"name": "a", "input": {"a": "x"}}]`)
	fixtureDir := filepath.Join(dir, "cases")
	if err := os.MkdirAll(fixtureDir, 0o700); err != nil {
		t.Fatalf("creating the fixture directory: %v", err)
	}
	writeFile(t, fixtureDir, "a.json", `{"a": "x"}`)
	writeFile(t, fixtureDir, "b.json", `{"b": "y"}`)

	t.Run("without fixtures", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-spec", spec, "-witness"}, &stdout, &stderr); code != 0 {
			t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
		}
		checkWitnessReportDocument(t, `{
			"schemaVersion": 1,
			"witnesses": [
				{"step": 0, "operation": "shift", "rule": "$.a", "input": {"a": "x"}},
				{"step": 0, "operation": "shift", "rule": "$.b", "input": {"b": "x"}}
			],
			"unmeasured": [
				{"step": 1, "operation": "default", "reason": "no-rule-attribution"}
			]
		}`, decodeDocument(t, stdout.Bytes()))
		if got, want := stderr.String(), "witnesses: 2, gaps: 0, unmeasured: 1\n"; got != want {
			t.Errorf("stderr is %q, want %q", got, want)
		}
	})

	t.Run("fixture file covers a rule", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-spec", spec, "-witness", "-fixtures", fixtures}, &stdout, &stderr); code != 0 {
			t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
		}
		report := decodeDocument(t, stdout.Bytes())
		checkDocument(t, `[{"step": 0, "operation": "shift", "rule": "$.b", "input": {"b": "x"}}]`, field(t, report, "witnesses"))
		if got, want := stderr.String(), "witnesses: 1, gaps: 0, unmeasured: 1\n"; got != want {
			t.Errorf("stderr is %q, want %q", got, want)
		}
	})

	t.Run("fixture directory covers every rule", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-spec", spec, "-witness", "-fixtures", fixtureDir}, &stdout, &stderr); code != 0 {
			t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
		}
		report := decodeDocument(t, stdout.Bytes())
		checkDocument(t, `[]`, field(t, report, "witnesses"))
		if got, want := stderr.String(), "witnesses: 0, gaps: 0, unmeasured: 1\n"; got != want {
			t.Errorf("stderr is %q, want %q", got, want)
		}
	})

	t.Run("budget exhausted on a deep chain", func(t *testing.T) {
		steps := make([]string, 10)
		for index := range steps {
			steps[index] = `{"operation": "shift", "spec": {"a": "a"}}`
		}
		deepSpec := writeFile(t, dir, "deep.json", "["+strings.Join(steps, ",")+"]")
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-spec", deepSpec, "-witness", "-error-format", "json"}, &stdout, &stderr); code != 0 {
			t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
		}
		report := decodeDocument(t, stdout.Bytes())
		witnesses, ok := field(t, report, "witnesses").(*golt.Array)
		if !ok || witnesses.Len() != 9 {
			t.Errorf("witnesses is %v, want nine", field(t, report, "witnesses"))
		}
		checkDocument(t, `[{"step": 9, "operation": "shift", "rule": "$.a", "reason": "budget-exhausted"}]`, field(t, report, "unmeasured"))
		if got, want := stderr.String(), "witnesses: 9, gaps: 0, unmeasured: 1\n"; got != want {
			t.Errorf("stderr is %q, want %q", got, want)
		}
	})

	t.Run("text report", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-spec", spec, "-witness", "-text"}, &stdout, &stderr); code != 0 {
			t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
		}
		want := "witnesses: 2\n" +
			"  step 0 shift $.a: {\"a\":\"x\"}\n" +
			"  step 0 shift $.b: {\"b\":\"x\"}\n" +
			"unmeasured: 1\n" +
			"  step 1 default: no-rule-attribution\n"
		if got := stdout.String(); got != want {
			t.Errorf("stdout is:\n%s\nwant:\n%s", got, want)
		}
		if got, want := stderr.String(), "witnesses: 2, gaps: 0, unmeasured: 1\n"; got != want {
			t.Errorf("stderr is %q, want %q", got, want)
		}
	})

	t.Run("out writes a file", func(t *testing.T) {
		out := filepath.Join(dir, "witnesses.json")
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-spec", spec, "-witness", "-out", out}, &stdout, &stderr); code != 0 {
			t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
		}
		if stdout.Len() != 0 {
			t.Errorf("stdout is %q, want empty", stdout.String())
		}
		written, err := os.ReadFile(out)
		if err != nil {
			t.Fatalf("reading the witness report: %v", err)
		}
		report := decodeDocument(t, written)
		if witnesses, ok := field(t, report, "witnesses").(*golt.Array); !ok || witnesses.Len() != 2 {
			t.Errorf("witnesses is %v, want two", field(t, report, "witnesses"))
		}
	})
}

// TestTracePathAndWitnessUsage: flags that do not belong to a mode are usage
// errors, and -error-format json still reports them as one JSON object.
func TestTracePathAndWitnessUsage(t *testing.T) {
	dir := t.TempDir()
	spec := writeFile(t, dir, "spec.json", `[{"operation": "shift", "spec": {"a": "b"}}]`)
	table := writeFile(t, dir, "table.json", `{"rules": [{"from": "a", "to": "b"}]}`)
	input := writeFile(t, dir, "input.json", `{"a": 1}`)
	fixtures := writeFile(t, dir, "fixtures.json", `[{"name": "a", "input": {"a": 1}}]`)

	tests := []struct {
		name string
		args []string
		want string
	}{
		{"witness without spec", []string{"-witness"}, "-witness requires -spec"},
		{"witness with table", []string{"-witness", "-spec", spec, "-table", table}, "-witness only works with -spec, not -table"},
		{"witness with path", []string{"-witness", "-spec", spec, "-path", "$.b"}, "-witness cannot be combined with -path"},
		{"witness with input", []string{"-witness", "-spec", spec, "-input", input}, "-witness does not take -input"},
		{"witness with strict", []string{"-witness", "-spec", spec, "-strict"}, "-witness cannot be combined with -strict"},
		{"witness with argument", []string{"-witness", "-spec", spec, "extra"}, "unexpected argument \"extra\""},
		{"fixtures without witness", []string{"-spec", spec, "-input", input, "-fixtures", fixtures}, "-fixtures requires -witness"},
		{"text without path or witness", []string{"-spec", spec, "-input", input, "-text"}, "-text requires -path or -witness"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(test.args, &stdout, &stderr); code != 2 {
				t.Fatalf("exit is %d, want 2: %s", code, stderr.String())
			}
			if !strings.Contains(stderr.String(), test.want) {
				t.Errorf("stderr is %q, want %q", stderr.String(), test.want)
			}
		})
	}

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-witness", "-spec", spec, "-strict", "-error-format", "json"}, &stdout, &stderr); code != 2 {
		t.Fatalf("exit is %d, want 2: %s", code, stderr.String())
	}
	detail := traceDetail(t, stderr.String())
	if detail.Code != errorreport.CodeUsage || !strings.Contains(detail.Message, "-witness cannot be combined with -strict") {
		t.Errorf("detail is %+v, want a usage error about -strict", detail)
	}
}

// TestTraceWitnessErrors: malformed specs and fixture sources, invalid fixture
// names and fixtures that fail to trace are reported with the established
// codes and exit statuses.
func TestTraceWitnessErrors(t *testing.T) {
	dir := t.TempDir()
	goodSpec := writeFile(t, dir, "spec.json", `[{"operation": "shift", "spec": {"a": "x"}}]`)
	malformedSpec := writeFile(t, dir, "broken.json", `[`)
	unknownOp := writeFile(t, dir, "op.json", `[{"operation": "nope"}]`)
	malformedFixtures := writeFile(t, dir, "broken-fixtures.json", `{`)
	duplicateFixtures := writeFile(t, dir, "duplicate-fixtures.json", `[
		{"name": "dup", "input": {"a": 1}},
		{"name": "dup", "input": {"a": 2}}
	]`)
	missing := filepath.Join(dir, "absent.json")

	tests := []struct {
		name     string
		args     []string
		code     int
		wantCode string
		wantText string
	}{
		{"malformed spec", []string{"-witness", "-spec", malformedSpec}, 1, errorreport.CodeDecode, "unexpected EOF"},
		{"unknown operation", []string{"-witness", "-spec", unknownOp}, 1, errorreport.CodeInvalidSpec, "nope"},
		{"malformed fixtures", []string{"-witness", "-spec", goodSpec, "-fixtures", malformedFixtures}, 1, errorreport.CodeDecode, "fixtures"},
		{"duplicate fixtures", []string{"-witness", "-spec", goodSpec, "-fixtures", duplicateFixtures}, 1, mapping.CodeInvalidFixture, "duplicate fixture name"},
		{"missing fixtures", []string{"-witness", "-spec", goodSpec, "-fixtures", missing}, 2, errorreport.CodeIO, "absent.json"},
		{"missing spec", []string{"-witness", "-spec", missing}, 2, errorreport.CodeIO, "absent.json"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			args := append(append([]string(nil), test.args...), "-error-format", "json")
			if code := run(args, &stdout, &stderr); code != test.code {
				t.Fatalf("exit is %d, want %d: %s", code, test.code, stderr.String())
			}
			detail := traceDetail(t, stderr.String())
			if detail.Code != test.wantCode {
				t.Errorf("detail code is %q, want %q: %+v", detail.Code, test.wantCode, detail)
			}
			if !strings.Contains(detail.Message, test.wantText) {
				t.Errorf("detail message is %q, want it to contain %q", detail.Message, test.wantText)
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout is %q, want empty on failure", stdout.String())
			}
		})
	}

	t.Run("fixture that fails to trace", func(t *testing.T) {
		failing := writeFile(t, dir, "failing.json", `[
			{"operation": "shift", "spec": {"a": "arr[]"}},
			{"operation": "cardinality", "spec": {"arr": {"*": "ONE"}}}
		]`)
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-witness", "-spec", failing, "-fixtures", writeFile(t, dir, "boom.json", `[{"name": "boom", "input": {"a": "x"}}]`), "-error-format", "json"}, &stdout, &stderr); code != 1 {
			t.Fatalf("exit is %d, want 1: %s", code, stderr.String())
		}
		detail := traceDetail(t, stderr.String())
		if detail.Code != mapping.CodeInvalidFixture || !strings.Contains(detail.Message, "fixture \"boom\"") {
			t.Errorf("detail is %+v, want an invalid-fixture error naming boom", detail)
		}
	})

	t.Run("text format of an invalid fixture", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-witness", "-spec", goodSpec, "-fixtures", duplicateFixtures}, &stdout, &stderr); code != 1 {
			t.Fatalf("exit is %d, want 1: %s", code, stderr.String())
		}
		if !strings.HasPrefix(stderr.String(), "golttrace: invalid-fixture: duplicate fixture name \"dup\"") {
			t.Errorf("stderr is %q, want the invalid-fixture message", stderr.String())
		}
	})
}

// TestTraceWitnessFixtureExport: -witness-fixtures-out writes only the reported
// witnesses as a fixture array with deterministic unique names, leaves gaps out,
// can coexist with -out for the report, and confirms the file with the same
// loader goltverify uses.
func TestTraceWitnessFixtureExport(t *testing.T) {
	dir := t.TempDir()
	spec := writeFile(t, dir, "spec.json", `[{"operation":"shift","spec":{"a":"x","b":"y","arr":{"[]":"out"},"*":"any"}}]`)
	multiStep := writeFile(t, dir, "multi.json", `[
		{"operation":"shift","spec":{"a":"x"}},
		{"operation":"shift","spec":{"x":"y"}}
	]`)

	t.Run("witnesses only with names in stable order", func(t *testing.T) {
		fixturesOut := filepath.Join(dir, "export.witnesses.json")
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-spec", spec, "-witness", "-witness-fixtures-out", fixturesOut}, &stdout, &stderr); code != 0 {
			t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
		}
		report := decodeDocument(t, stdout.Bytes())
		if witnesses, ok := field(t, report, "witnesses").(*golt.Array); !ok || witnesses.Len() != 2 {
			t.Errorf("witnesses is %v, want two", field(t, report, "witnesses"))
		}
		if gaps, ok := field(t, report, "gaps").(*golt.Array); !ok || gaps.Len() != 1 {
			t.Errorf("gaps is %v, want one", field(t, report, "gaps"))
		}
		written, err := os.ReadFile(fixturesOut)
		if err != nil {
			t.Fatalf("reading the exported fixtures: %v", err)
		}
		checkDocument(t, `[
			{"name": "witness-001", "input": {"a": "x"}},
			{"name": "witness-002", "input": {"b": "x"}}
		]`, decodeDocument(t, written))
		loaded, err := fixtureio.Load(fixturesOut)
		if err != nil {
			t.Fatalf("loading the exported fixtures: %v", err)
		}
		if len(loaded) != 2 || loaded[0].Name != "witness-001" || loaded[1].Name != "witness-002" {
			t.Errorf("loaded fixtures are %+v, want witness-001 and witness-002", loaded)
		}
		if got, want := stderr.String(), "witnesses: 2, gaps: 1, unmeasured: 1\n"; got != want {
			t.Errorf("stderr is %q, want %q", got, want)
		}
	})

	t.Run("later step witness exported with unique name", func(t *testing.T) {
		fixturesOut := filepath.Join(dir, "multi.witnesses.json")
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-spec", multiStep, "-witness", "-witness-fixtures-out", fixturesOut}, &stdout, &stderr); code != 0 {
			t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
		}
		written, err := os.ReadFile(fixturesOut)
		if err != nil {
			t.Fatalf("reading the exported fixtures: %v", err)
		}
		checkDocument(t, `[
			{"name": "witness-001", "input": {"a": "x"}},
			{"name": "witness-002", "input": {"a": "x"}}
		]`, decodeDocument(t, written))
	})

	t.Run("coexists with -out report", func(t *testing.T) {
		reportPath := filepath.Join(dir, "report.json")
		fixturesOut := filepath.Join(dir, "with-out.witnesses.json")
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-spec", spec, "-witness", "-out", reportPath, "-witness-fixtures-out", fixturesOut}, &stdout, &stderr); code != 0 {
			t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
		}
		if stdout.Len() != 0 {
			t.Errorf("stdout is %q, want empty", stdout.String())
		}
		reportBytes, err := os.ReadFile(reportPath)
		if err != nil {
			t.Fatalf("reading the witness report: %v", err)
		}
		if witnesses, ok := field(t, decodeDocument(t, reportBytes), "witnesses").(*golt.Array); !ok || witnesses.Len() != 2 {
			t.Errorf("witnesses is %v, want two", field(t, decodeDocument(t, reportBytes), "witnesses"))
		}
		fx, err := os.ReadFile(fixturesOut)
		if err != nil {
			t.Fatalf("reading the exported fixtures: %v", err)
		}
		if loaded, err := fixtureio.Load(fixturesOut); err != nil || len(loaded) != 2 {
			t.Errorf("exported fixtures loaded as %+v, %v; want two fixtures", loaded, err)
		}
		if strings.TrimSpace(string(fx)) == "" {
			t.Error("exported fixtures file is empty")
		}
	})

	t.Run("existing fixtures are not modified", func(t *testing.T) {
		inputFixtures := writeFile(t, dir, "input-fixtures.json", `[{"name": "a", "input": {"a": "x"}}]`)
		before, err := os.ReadFile(inputFixtures)
		if err != nil {
			t.Fatalf("reading the input fixtures: %v", err)
		}
		fixturesOut := filepath.Join(dir, "from-existing.witnesses.json")
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-spec", spec, "-witness", "-fixtures", inputFixtures, "-witness-fixtures-out", fixturesOut}, &stdout, &stderr); code != 0 {
			t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
		}
		after, err := os.ReadFile(inputFixtures)
		if err != nil {
			t.Fatalf("reading the input fixtures again: %v", err)
		}
		if string(after) != string(before) {
			t.Errorf("input fixtures changed to %q, want %q", after, before)
		}
		written, err := os.ReadFile(fixturesOut)
		if err != nil {
			t.Fatalf("reading the exported fixtures: %v", err)
		}
		checkDocument(t, `[{"name": "witness-001", "input": {"b": "x"}}]`, decodeDocument(t, written))
	})
}

// TestTraceWitnessFixtureExportNoWitnesses: a report without witnesses creates no
// fixture file, still writes the witness report to stdout or -out, and fails
// with no-witnesses and exit 1 in text and JSON error formats.
func TestTraceWitnessFixtureExportNoWitnesses(t *testing.T) {
	dir := t.TempDir()
	gapSpec := writeFile(t, dir, "gap.json", `[{"operation":"shift","spec":{"arr":{"[]":"out"}}}]`)
	coveredSpec := writeFile(t, dir, "covered.json", `[{"operation":"shift","spec":{"a":"x"}}]`)
	coveringFixtures := writeFile(t, dir, "cover.json", `[{"name": "a", "input": {"a": "x"}}]`)

	t.Run("all gaps stays a report and creates no file", func(t *testing.T) {
		fixturesOut := filepath.Join(dir, "gaps.witnesses.json")
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-spec", gapSpec, "-witness", "-witness-fixtures-out", fixturesOut, "-error-format", "json"}, &stdout, &stderr); code != 1 {
			t.Fatalf("exit is %d, want 1: %s", code, stderr.String())
		}
		if witnesses, ok := field(t, decodeDocument(t, stdout.Bytes()), "witnesses").(*golt.Array); !ok || witnesses.Len() != 0 {
			t.Errorf("witnesses is %v, want an empty list", field(t, decodeDocument(t, stdout.Bytes()), "witnesses"))
		}
		detail := traceDetail(t, stderr.String())
		if detail.Code != errorreport.CodeNoWitnesses || !strings.Contains(detail.Message, fixturesOut) {
			t.Errorf("detail is %+v, want no-witnesses naming the target", detail)
		}
		if _, err := os.Lstat(fixturesOut); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("fixture target stat returned %v, want not exist", err)
		}
	})

	t.Run("covered rules create no file and keep -out report", func(t *testing.T) {
		reportPath := filepath.Join(dir, "covered-report.json")
		fixturesOut := filepath.Join(dir, "covered.witnesses.json")
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-spec", coveredSpec, "-witness", "-fixtures", coveringFixtures, "-out", reportPath, "-witness-fixtures-out", fixturesOut}, &stdout, &stderr); code != 1 {
			t.Fatalf("exit is %d, want 1: %s", code, stderr.String())
		}
		if stdout.Len() != 0 {
			t.Errorf("stdout is %q, want empty when -out is used", stdout.String())
		}
		written, err := os.ReadFile(reportPath)
		if err != nil {
			t.Fatalf("reading the witness report: %v", err)
		}
		checkWitnessReportDocument(t, `{"schemaVersion": 1, "witnesses": []}`, decodeDocument(t, written))
		if !strings.HasPrefix(stderr.String(), "golttrace: ") || !strings.Contains(stderr.String(), "no witnesses") {
			t.Errorf("stderr is %q, want a text no-witnesses error", stderr.String())
		}
		if _, err := os.Lstat(fixturesOut); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("fixture target stat returned %v, want not exist", err)
		}
	})
}

// TestTraceWitnessFixtureExportRefusesExistingTargets: an existing file,
// directory, hard link or symlink destination is refused with output-exists and
// exit 2, leaving the existing target unchanged and writing no report.
func TestTraceWitnessFixtureExportRefusesExistingTargets(t *testing.T) {
	dir := t.TempDir()
	spec := writeFile(t, dir, "spec.json", `[{"operation":"shift","spec":{"a":"x"}}]`)

	t.Run("existing file in json mode", func(t *testing.T) {
		existing := writeFile(t, dir, "existing.json", `[{"name": "keep", "input": {}}]`)
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-spec", spec, "-witness", "-witness-fixtures-out", existing, "-error-format", "json"}, &stdout, &stderr); code != 2 {
			t.Fatalf("exit is %d, want 2: %s", code, stderr.String())
		}
		detail := traceDetail(t, stderr.String())
		if detail.Code != errorreport.CodeOutputExists || !strings.Contains(detail.Message, "already exists") {
			t.Errorf("detail is %+v, want output-exists", detail)
		}
		if stdout.Len() != 0 {
			t.Errorf("stdout is %q, want empty", stdout.String())
		}
		kept, err := os.ReadFile(existing)
		if err != nil {
			t.Fatalf("reading the existing target: %v", err)
		}
		if got, want := string(kept), `[{"name": "keep", "input": {}}]`; got != want {
			t.Errorf("existing target changed to %q, want %q", got, want)
		}
	})

	t.Run("existing directory in text mode", func(t *testing.T) {
		folder := filepath.Join(dir, "folder")
		if err := os.Mkdir(folder, 0o700); err != nil {
			t.Fatalf("creating the folder: %v", err)
		}
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-spec", spec, "-witness", "-witness-fixtures-out", folder}, &stdout, &stderr); code != 2 {
			t.Fatalf("exit is %d, want 2: %s", code, stderr.String())
		}
		if !strings.HasPrefix(stderr.String(), "golttrace: ") || !strings.Contains(stderr.String(), "already exists") {
			t.Errorf("stderr is %q, want a text output-exists error", stderr.String())
		}
		if stdout.Len() != 0 {
			t.Errorf("stdout is %q, want empty", stdout.String())
		}
	})

	t.Run("hard link to existing file", func(t *testing.T) {
		existing := writeFile(t, dir, "hard-base.json", "keep")
		link := filepath.Join(dir, "hard-link.json")
		if err := os.Link(existing, link); err != nil {
			t.Skipf("hard links are unavailable: %v", err)
		}
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-spec", spec, "-witness", "-witness-fixtures-out", link, "-error-format", "json"}, &stdout, &stderr); code != 2 {
			t.Fatalf("exit is %d, want 2: %s", code, stderr.String())
		}
		if detail := traceDetail(t, stderr.String()); detail.Code != errorreport.CodeOutputExists {
			t.Errorf("detail is %+v, want output-exists", detail)
		}
		if kept, err := os.ReadFile(existing); err != nil || string(kept) != "keep" {
			t.Errorf("existing target is %q (%v), want it unchanged", kept, err)
		}
	})

	t.Run("symlink to existing file", func(t *testing.T) {
		existing := writeFile(t, dir, "sym-base.json", "keep")
		link := filepath.Join(dir, "sym-link.json")
		if err := os.Symlink(existing, link); err != nil {
			t.Skipf("symlinks are unavailable: %v", err)
		}
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-spec", spec, "-witness", "-witness-fixtures-out", link, "-error-format", "json"}, &stdout, &stderr); code != 2 {
			t.Fatalf("exit is %d, want 2: %s", code, stderr.String())
		}
		if detail := traceDetail(t, stderr.String()); detail.Code != errorreport.CodeOutputExists {
			t.Errorf("detail is %+v, want output-exists", detail)
		}
		if kept, err := os.ReadFile(existing); err != nil || string(kept) != "keep" {
			t.Errorf("existing target is %q (%v), want it unchanged", kept, err)
		}
	})

	t.Run("exclusive write refuses a raced target", func(t *testing.T) {
		existing := writeFile(t, dir, "raced.json", "keep")
		err := writeWitnessFixtures(existing, []golt.SpecWitness{{Input: decodeDocument(t, []byte(`{"a": 1}`))}})
		if !errors.Is(err, os.ErrExist) {
			t.Errorf("writeWitnessFixtures returned %v, want an ErrExist error", err)
		}
		if kept, err := os.ReadFile(existing); err != nil || string(kept) != "keep" {
			t.Errorf("existing target is %q (%v), want it unchanged", kept, err)
		}
	})
}

// TestTraceWitnessFixtureExportUsage: invalid flag combinations and report
// destinations that resolve to the fixture destination are usage errors (exit
// 2), including in JSON error mode.
func TestTraceWitnessFixtureExportUsage(t *testing.T) {
	dir := t.TempDir()
	spec := writeFile(t, dir, "spec.json", `[{"operation":"shift","spec":{"a":"x"}}]`)
	table := writeFile(t, dir, "table.json", `{"rules": [{"from": "a", "to": "b"}]}`)
	input := writeFile(t, dir, "input.json", `{"a": 1}`)
	target := filepath.Join(dir, "target.witnesses.json")

	tests := []struct {
		name string
		args []string
		want string
	}{
		{"without witness", []string{"-spec", spec, "-witness-fixtures-out", target}, "-witness-fixtures-out requires -witness"},
		{"with table", []string{"-witness", "-spec", spec, "-table", table, "-witness-fixtures-out", target}, "-witness only works with -spec, not -table"},
		{"with input", []string{"-witness", "-spec", spec, "-input", input, "-witness-fixtures-out", target}, "-witness does not take -input"},
		{"with path", []string{"-witness", "-spec", spec, "-path", "$.b", "-witness-fixtures-out", target}, "-witness cannot be combined with -path"},
		{"with strict", []string{"-witness", "-spec", spec, "-strict", "-witness-fixtures-out", target}, "-witness cannot be combined with -strict"},
		{"same target as -out", []string{"-witness", "-spec", spec, "-out", target, "-witness-fixtures-out", target}, "must not resolve to the same target"},
		{"expect report hash without fixtures out", []string{"-witness", "-spec", spec, "-expect-report-hash", "abc"}, "-expect-report-hash requires -witness-fixtures-out"},
		{"expect report hash empty", []string{"-witness", "-spec", spec, "-witness-fixtures-out", target, "-expect-report-hash", ""}, "-expect-report-hash must not be empty"},
		{"expect report hash without witness", []string{"-spec", spec, "-input", input, "-expect-report-hash", "abc"}, "-expect-report-hash requires -witness-fixtures-out"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			args := append(append([]string(nil), test.args...), "-error-format", "json")
			if code := run(args, &stdout, &stderr); code != 2 {
				t.Fatalf("exit is %d, want 2: %s", code, stderr.String())
			}
			detail := traceDetail(t, stderr.String())
			if detail.Code != errorreport.CodeUsage || !strings.Contains(detail.Message, test.want) {
				t.Errorf("detail is %+v, want usage containing %q", detail, test.want)
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout is %q, want empty", stdout.String())
			}
			if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("target stat returned %v, want not exist", err)
			}
		})
	}

	t.Run("same target through a symlinked directory", func(t *testing.T) {
		realDir := filepath.Join(dir, "real")
		if err := os.Mkdir(realDir, 0o700); err != nil {
			t.Fatalf("creating the real directory: %v", err)
		}
		linkDir := filepath.Join(dir, "link")
		if err := os.Symlink(realDir, linkDir); err != nil {
			t.Skipf("symlinks are unavailable: %v", err)
		}
		var stdout, stderr bytes.Buffer
		args := []string{"-witness", "-spec", spec, "-out", filepath.Join(realDir, "same.json"), "-witness-fixtures-out", filepath.Join(linkDir, "same.json"), "-error-format", "json"}
		if code := run(args, &stdout, &stderr); code != 2 {
			t.Fatalf("exit is %d, want 2: %s", code, stderr.String())
		}
		if detail := traceDetail(t, stderr.String()); detail.Code != errorreport.CodeUsage {
			t.Errorf("detail is %+v, want usage", detail)
		}
	})

	t.Run("same target through a hard link", func(t *testing.T) {
		existing := writeFile(t, dir, "alias-base.json", "keep")
		alias := filepath.Join(dir, "alias-link.json")
		if err := os.Link(existing, alias); err != nil {
			t.Skipf("hard links are unavailable: %v", err)
		}
		var stdout, stderr bytes.Buffer
		args := []string{"-witness", "-spec", spec, "-out", existing, "-witness-fixtures-out", alias, "-error-format", "json"}
		if code := run(args, &stdout, &stderr); code != 2 {
			t.Fatalf("exit is %d, want 2: %s", code, stderr.String())
		}
		if detail := traceDetail(t, stderr.String()); detail.Code != errorreport.CodeUsage {
			t.Errorf("detail is %+v, want usage", detail)
		}
	})

	t.Run("target inside fixtures directory", func(t *testing.T) {
		fixturesDir := filepath.Join(dir, "fixtures-dir")
		if err := os.Mkdir(fixturesDir, 0o700); err != nil {
			t.Fatalf("creating the fixtures directory: %v", err)
		}
		writeFile(t, fixturesDir, "one.json", `{"a": "x"}`)
		fixturesOut := filepath.Join(fixturesDir, "saved.witnesses.json")
		var stdout, stderr bytes.Buffer
		args := []string{"-witness", "-spec", spec, "-fixtures", fixturesDir, "-witness-fixtures-out", fixturesOut, "-error-format", "json"}
		if code := run(args, &stdout, &stderr); code != 2 {
			t.Fatalf("exit is %d, want 2: %s", code, stderr.String())
		}
		detail := traceDetail(t, stderr.String())
		if detail.Code != errorreport.CodeUsage || !strings.Contains(detail.Message, "must not be inside the -fixtures directory") {
			t.Errorf("detail is %+v, want usage refusing a fixtures directory target", detail)
		}
		if stdout.Len() != 0 {
			t.Errorf("stdout is %q, want empty", stdout.String())
		}
		if _, err := os.Lstat(fixturesOut); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("fixture target stat returned %v, want not exist", err)
		}
	})

	t.Run("target inside fixtures directory through a symlink", func(t *testing.T) {
		fixturesDir := filepath.Join(dir, "fixtures-real")
		if err := os.Mkdir(fixturesDir, 0o700); err != nil {
			t.Fatalf("creating the fixtures directory: %v", err)
		}
		writeFile(t, fixturesDir, "one.json", `{"a": "x"}`)
		linkDir := filepath.Join(dir, "fixtures-link")
		if err := os.Symlink(fixturesDir, linkDir); err != nil {
			t.Skipf("symlinks are unavailable: %v", err)
		}
		fixturesOut := filepath.Join(linkDir, "saved.witnesses.json")
		var stdout, stderr bytes.Buffer
		args := []string{"-witness", "-spec", spec, "-fixtures", fixturesDir, "-witness-fixtures-out", fixturesOut, "-error-format", "json"}
		if code := run(args, &stdout, &stderr); code != 2 {
			t.Fatalf("exit is %d, want 2: %s", code, stderr.String())
		}
		if detail := traceDetail(t, stderr.String()); detail.Code != errorreport.CodeUsage {
			t.Errorf("detail is %+v, want usage", detail)
		}
		if _, err := os.Lstat(filepath.Join(fixturesDir, "saved.witnesses.json")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("fixture target stat returned %v, want not exist", err)
		}
	})
}

// TestTraceWitnessExpectReportHash: -expect-report-hash guards the fixture
// write with the reportHash a caller confirmed. A matching hash writes the
// fixtures; a changed spec or fixture list returns stale-preview (exit 1),
// creates no fixture file and still reports the current witness report.
func TestTraceWitnessExpectReportHash(t *testing.T) {
	dir := t.TempDir()
	spec := writeFile(t, dir, "spec.json", `[{"operation":"shift","spec":{"a":"x","b":"y"}}]`)
	confirmed := func(t *testing.T, specPath, fixturesPath string) string {
		t.Helper()
		args := []string{"-spec", specPath, "-witness"}
		if fixturesPath != "" {
			args = append(args, "-fixtures", fixturesPath)
		}
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 0 {
			t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
		}
		hash, ok := field(t, decodeDocument(t, stdout.Bytes()), "reportHash").(string)
		if !ok || hash == "" {
			t.Fatalf("reportHash is %v, want a non-empty string", hash)
		}
		return hash
	}

	t.Run("matching hash writes fixtures", func(t *testing.T) {
		hash := confirmed(t, spec, "")
		fixturesOut := filepath.Join(dir, "matched.witnesses.json")
		var stdout, stderr bytes.Buffer
		args := []string{"-spec", spec, "-witness", "-witness-fixtures-out", fixturesOut, "-expect-report-hash", hash}
		if code := run(args, &stdout, &stderr); code != 0 {
			t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
		}
		written, err := os.ReadFile(fixturesOut)
		if err != nil {
			t.Fatalf("reading the exported fixtures: %v", err)
		}
		checkDocument(t, `[
			{"name": "witness-001", "input": {"a": "x"}},
			{"name": "witness-002", "input": {"b": "x"}}
		]`, decodeDocument(t, written))
	})

	t.Run("stale hash after the spec changes writes nothing", func(t *testing.T) {
		hash := confirmed(t, spec, "")
		changedSpec := writeFile(t, dir, "changed.json", `[{"operation":"shift","spec":{"a":"x","b":"y","c":"z"}}]`)
		fixturesOut := filepath.Join(dir, "stale.witnesses.json")
		reportOut := filepath.Join(dir, "stale-report.json")
		var stdout, stderr bytes.Buffer
		args := []string{"-spec", changedSpec, "-witness", "-out", reportOut, "-witness-fixtures-out", fixturesOut, "-expect-report-hash", hash, "-error-format", "json"}
		if code := run(args, &stdout, &stderr); code != 1 {
			t.Fatalf("exit is %d, want 1: %s", code, stderr.String())
		}
		detail := traceDetail(t, stderr.String())
		if detail.Code != errorreport.CodeStalePreview || !strings.Contains(detail.Message, "stale preview") {
			t.Errorf("detail is %+v, want a stale-preview error", detail)
		}
		if stdout.Len() != 0 {
			t.Errorf("stdout is %q, want empty when -out is used", stdout.String())
		}
		if _, err := os.Lstat(fixturesOut); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("fixture target stat returned %v, want not exist", err)
		}
		reportBytes, err := os.ReadFile(reportOut)
		if err != nil {
			t.Fatalf("reading the witness report: %v", err)
		}
		report := decodeDocument(t, reportBytes)
		if witnesses, ok := field(t, report, "witnesses").(*golt.Array); !ok || witnesses.Len() != 3 {
			t.Errorf("witnesses is %v, want three", field(t, report, "witnesses"))
		}
		if current, _ := field(t, report, "reportHash").(string); current == hash {
			t.Errorf("changed report kept reportHash %q", hash)
		}
	})

	t.Run("stale hash after the fixtures change writes nothing", func(t *testing.T) {
		hash := confirmed(t, spec, "")
		coveringFixtures := writeFile(t, dir, "covering.json", `[{"name":"a","input":{"a":"x"}}]`)
		fixturesOut := filepath.Join(dir, "stale-fixtures.witnesses.json")
		var stdout, stderr bytes.Buffer
		args := []string{"-spec", spec, "-witness", "-fixtures", coveringFixtures, "-witness-fixtures-out", fixturesOut, "-expect-report-hash", hash, "-error-format", "json"}
		if code := run(args, &stdout, &stderr); code != 1 {
			t.Fatalf("exit is %d, want 1: %s", code, stderr.String())
		}
		if detail := traceDetail(t, stderr.String()); detail.Code != errorreport.CodeStalePreview {
			t.Errorf("detail is %+v, want stale-preview", detail)
		}
		if _, err := os.Lstat(fixturesOut); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("fixture target stat returned %v, want not exist", err)
		}

		updated := confirmed(t, spec, coveringFixtures)
		stdout.Reset()
		stderr.Reset()
		args = []string{"-spec", spec, "-witness", "-fixtures", coveringFixtures, "-witness-fixtures-out", fixturesOut, "-expect-report-hash", updated}
		if code := run(args, &stdout, &stderr); code != 0 {
			t.Fatalf("exit is %d, want 0 with the current hash: %s", code, stderr.String())
		}
		written, err := os.ReadFile(fixturesOut)
		if err != nil {
			t.Fatalf("reading the exported fixtures: %v", err)
		}
		checkDocument(t, `[{"name": "witness-001", "input": {"b": "x"}}]`, decodeDocument(t, written))
	})

	t.Run("stale hash wins over no witnesses and writes nothing", func(t *testing.T) {
		hash := confirmed(t, spec, "")
		coveringFixtures := writeFile(t, dir, "all-covering.json", `[{"name":"all","input":{"a":"x","b":"y"}}]`)
		fixturesOut := filepath.Join(dir, "none.witnesses.json")
		var stdout, stderr bytes.Buffer
		args := []string{"-spec", spec, "-witness", "-fixtures", coveringFixtures, "-witness-fixtures-out", fixturesOut, "-expect-report-hash", hash, "-error-format", "json"}
		if code := run(args, &stdout, &stderr); code != 1 {
			t.Fatalf("exit is %d, want 1: %s", code, stderr.String())
		}
		if detail := traceDetail(t, stderr.String()); detail.Code != errorreport.CodeStalePreview {
			t.Errorf("detail is %+v, want stale-preview", detail)
		}
		if _, err := os.Lstat(fixturesOut); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("fixture target stat returned %v, want not exist", err)
		}
	})
}

// TestTraceWitnessReportOutProtection: -out never overwrites the -spec, the
// -fixtures file or a file inside the -fixtures directory, including through a
// symlink or hard link, and leaves every protected input unchanged.
func TestTraceWitnessReportOutProtection(t *testing.T) {
	dir := t.TempDir()
	const specContent = `[{"operation":"shift","spec":{"a":"x"}}]`
	const fixturesContent = `[{"name":"a","input":{"a":"x"}}]`
	spec := writeFile(t, dir, "spec.json", specContent)
	fixtures := writeFile(t, dir, "fixtures.json", fixturesContent)

	runProtected := func(t *testing.T, args []string, want string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		args = append(append([]string(nil), args...), "-error-format", "json")
		if code := run(args, &stdout, &stderr); code != 2 {
			t.Fatalf("exit is %d, want 2: %s", code, stderr.String())
		}
		detail := traceDetail(t, stderr.String())
		if detail.Code != errorreport.CodeUsage || !strings.Contains(detail.Message, want) {
			t.Errorf("detail is %+v, want usage containing %q", detail, want)
		}
		if stdout.Len() != 0 {
			t.Errorf("stdout is %q, want empty", stdout.String())
		}
	}
	checkFixturesUnchanged := func(t *testing.T) {
		t.Helper()
		written, err := os.ReadFile(fixtures)
		if err != nil || string(written) != fixturesContent {
			t.Errorf("fixtures is %q (%v), want it unchanged", written, err)
		}
	}

	t.Run("report over the fixtures file", func(t *testing.T) {
		runProtected(t, []string{"-spec", spec, "-witness", "-fixtures", fixtures, "-out", fixtures}, "-out must not resolve to the same target as -fixtures")
		checkFixturesUnchanged(t)
	})

	t.Run("report over the fixtures file while exporting", func(t *testing.T) {
		target := filepath.Join(dir, "export.witnesses.json")
		runProtected(t, []string{"-spec", spec, "-witness", "-fixtures", fixtures, "-out", fixtures, "-witness-fixtures-out", target}, "-out must not resolve to the same target as -fixtures")
		checkFixturesUnchanged(t)
		if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("fixture target stat returned %v, want not exist", err)
		}
	})

	t.Run("report over the spec", func(t *testing.T) {
		runProtected(t, []string{"-spec", spec, "-witness", "-out", spec}, "-out must not resolve to the same target as -spec")
		if written, err := os.ReadFile(spec); err != nil || string(written) != specContent {
			t.Errorf("spec is %q (%v), want it unchanged", written, err)
		}
	})

	t.Run("report through a hard link to fixtures", func(t *testing.T) {
		alias := filepath.Join(dir, "fixtures-alias.json")
		if err := os.Link(fixtures, alias); err != nil {
			t.Skipf("hard links are unavailable: %v", err)
		}
		runProtected(t, []string{"-spec", spec, "-witness", "-fixtures", fixtures, "-out", alias}, "-out must not resolve to the same target as -fixtures")
		checkFixturesUnchanged(t)
	})

	t.Run("report through a symlink to fixtures", func(t *testing.T) {
		alias := filepath.Join(dir, "fixtures-symlink.json")
		if err := os.Symlink(fixtures, alias); err != nil {
			t.Skipf("symlinks are unavailable: %v", err)
		}
		runProtected(t, []string{"-spec", spec, "-witness", "-fixtures", fixtures, "-out", alias}, "-out must not resolve to the same target as -fixtures")
		checkFixturesUnchanged(t)
	})

	t.Run("report inside the fixtures directory", func(t *testing.T) {
		fixturesDir := filepath.Join(dir, "fixtures-dir")
		if err := os.Mkdir(fixturesDir, 0o700); err != nil {
			t.Fatalf("creating the fixtures directory: %v", err)
		}
		caseFile := writeFile(t, fixturesDir, "case.json", `{"a":"x"}`)
		reportPath := filepath.Join(fixturesDir, "report.json")
		runProtected(t, []string{"-spec", spec, "-witness", "-fixtures", fixturesDir, "-out", reportPath}, "-out must not be inside the -fixtures directory")
		if _, err := os.Lstat(reportPath); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("report target stat returned %v, want not exist", err)
		}
		if written, err := os.ReadFile(caseFile); err != nil || string(written) != `{"a":"x"}` {
			t.Errorf("fixture case is %q (%v), want it unchanged", written, err)
		}
	})

	t.Run("report inside the fixtures directory through a symlink", func(t *testing.T) {
		fixturesDir := filepath.Join(dir, "fixtures-real")
		if err := os.Mkdir(fixturesDir, 0o700); err != nil {
			t.Fatalf("creating the fixtures directory: %v", err)
		}
		writeFile(t, fixturesDir, "case.json", `{"a":"x"}`)
		linkDir := filepath.Join(dir, "fixtures-link-dir")
		if err := os.Symlink(fixturesDir, linkDir); err != nil {
			t.Skipf("symlinks are unavailable: %v", err)
		}
		reportPath := filepath.Join(fixturesDir, "report.json")
		runProtected(t, []string{"-spec", spec, "-witness", "-fixtures", linkDir, "-out", reportPath}, "-out must not be inside the -fixtures directory")
		if _, err := os.Lstat(reportPath); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("report target stat returned %v, want not exist", err)
		}
	})

	t.Run("report through a hard link outside the fixtures directory", func(t *testing.T) {
		fixturesDir := filepath.Join(dir, "fixtures-hardlink")
		if err := os.Mkdir(fixturesDir, 0o700); err != nil {
			t.Fatalf("creating the fixtures directory: %v", err)
		}
		caseFile := writeFile(t, fixturesDir, "case.json", `{"a":"x"}`)
		alias := filepath.Join(dir, "report-alias.json")
		if err := os.Link(caseFile, alias); err != nil {
			t.Skipf("hard links are unavailable: %v", err)
		}
		runProtected(t, []string{"-spec", spec, "-witness", "-fixtures", fixturesDir, "-out", alias}, "-out must not resolve to the same file as -fixtures entry \"case.json\"")
		if written, err := os.ReadFile(caseFile); err != nil || string(written) != `{"a":"x"}` {
			t.Errorf("fixture case is %q (%v), want it unchanged", written, err)
		}
		if written, err := os.ReadFile(alias); err != nil || string(written) != `{"a":"x"}` {
			t.Errorf("report alias is %q (%v), want it unchanged", written, err)
		}
	})

	t.Run("report through a symlink inside the fixtures directory to an outside path", func(t *testing.T) {
		fixturesDir := filepath.Join(dir, "fixtures-entry-link")
		if err := os.Mkdir(fixturesDir, 0o700); err != nil {
			t.Fatalf("creating the fixtures directory: %v", err)
		}
		writeFile(t, fixturesDir, "case.json", `{"a":"x"}`)
		target := writeFile(t, dir, "outside-report.json", "keep")
		if err := os.Symlink(target, filepath.Join(fixturesDir, "linked.json")); err != nil {
			t.Skipf("symlinks are unavailable: %v", err)
		}
		runProtected(t, []string{"-spec", spec, "-witness", "-fixtures", fixturesDir, "-out", target}, "-out must not resolve to the same file as -fixtures entry \"linked.json\"")
		if written, err := os.ReadFile(target); err != nil || string(written) != "keep" {
			t.Errorf("outside report target is %q (%v), want it unchanged", written, err)
		}
	})
}
