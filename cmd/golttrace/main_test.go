package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/buildinfo"
	"github.com/emmansun/golt/internal/diff"
	"github.com/emmansun/golt/internal/errorreport"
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
// uncovered first-step rules in JSON or text form, takes fixtures from a file
// or a directory, and writes the report to -out on request.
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
		checkDocument(t, `{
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
