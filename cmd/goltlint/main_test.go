package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/emmansun/golt/internal/buildinfo"
	"github.com/emmansun/golt/lint"
)

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
	return path
}

func decodeReport(t *testing.T, raw []byte) lint.Report {
	t.Helper()
	var report lint.Report
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatalf("decoding the report %s: %v", raw, err)
	}
	return report
}

// TestCleanSpecPasses: a clean spec exits 0, writes a report with empty slices
// to stdout and prints the summary to stderr.
func TestCleanSpecPasses(t *testing.T) {
	dir := t.TempDir()
	spec := writeFile(t, dir, "spec.json", `[{"operation": "shift", "spec": {"a": "b"}}]`)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-spec", spec}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
	}
	report := decodeReport(t, stdout.Bytes())
	if len(report.Findings) != 0 || len(report.Duplicates) != 0 {
		t.Errorf("report is %+v, want no findings and no duplicates", report)
	}
	if !strings.Contains(stdout.String(), `"findings": []`) {
		t.Errorf("stdout is %s, want an empty findings array", stdout.String())
	}
	if !strings.HasPrefix(stderr.String(), "findings: 0 error(s), 0 warning(s)\n") {
		t.Errorf("stderr is %q", stderr.String())
	}
}

// TestFindingsAndDuplicatesExitOne: error findings and unintentional duplicate
// groups make the command exit 1 while still writing the report and summary.
func TestFindingsAndDuplicatesExitOne(t *testing.T) {
	dir := t.TempDir()
	spec := writeFile(t, dir, "spec.json", `[{"operation": "nope", "spec": {}}]`)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-spec", spec}, &stdout, &stderr); code != 1 {
		t.Fatalf("exit is %d, want 1", code)
	}
	report := decodeReport(t, stdout.Bytes())
	if len(report.Findings) != 1 || report.Findings[0].Code != lint.CodeUnknownOperation {
		t.Errorf("findings are %v, want one unknown operation", report.Findings)
	}
	if !strings.Contains(stderr.String(), "findings: 1 error(s), 0 warning(s)") {
		t.Errorf("stderr is %q", stderr.String())
	}

	document := writeFile(t, dir, "document.json", `{"a": {"x": 1, "y": 2}, "b": {"x": 1, "y": 2}}`)
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"-json", document, "-min-duplicate-bytes", "1"}, &stdout, &stderr); code != 1 {
		t.Fatalf("duplicate exit is %d, want 1: %s", code, stderr.String())
	}
	report = decodeReport(t, stdout.Bytes())
	if len(report.Duplicates) != 1 || report.Duplicates[0].Intentional {
		t.Fatalf("duplicates are %v, want one unintentional duplicate", report.Duplicates)
	}
	if !strings.Contains(stderr.String(), "duplicates: 1 (0 intentional)") {
		t.Errorf("stderr is %q", stderr.String())
	}

	hash := report.Duplicates[0].Hash
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"-json", document, "-min-duplicate-bytes", "1", "-intentional", hash}, &stdout, &stderr); code != 0 {
		t.Fatalf("intentional duplicate exit is %d, want 0: %s", code, stderr.String())
	}
	report = decodeReport(t, stdout.Bytes())
	if len(report.Duplicates) != 1 || !report.Duplicates[0].Intentional {
		t.Errorf("duplicates with -intentional are %v, want the group marked intentional", report.Duplicates)
	}
}

// TestReportIncludesSuggestions: a misspelled operation with a near known name
// carries a replace suggestion in the JSON report, and the input file is left
// untouched because lint never applies a suggestion.
func TestReportIncludesSuggestions(t *testing.T) {
	dir := t.TempDir()
	const specText = `[{"operation": "shif", "spec": {"a": "b"}}]`
	spec := writeFile(t, dir, "spec.json", specText)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-spec", spec}, &stdout, &stderr); code != 1 {
		t.Fatalf("exit is %d, want 1", code)
	}
	report := decodeReport(t, stdout.Bytes())
	if len(report.Findings) != 1 || len(report.Findings[0].Suggestions) != 1 {
		t.Fatalf("findings are %+v, want one with one suggestion", report.Findings)
	}
	suggestion := report.Findings[0].Suggestions[0]
	if suggestion.Kind != lint.SuggestionReplace || suggestion.Path != "$[0].operation" || suggestion.Value != "shift" {
		t.Errorf("suggestion is %+v, want a replace of $[0].operation with shift", suggestion)
	}
	raw, err := os.ReadFile(spec)
	if err != nil {
		t.Fatalf("reading the spec back: %v", err)
	}
	if string(raw) != specText {
		t.Errorf("spec file changed to %q; lint must not apply suggestions", raw)
	}
}

// TestWarningsDoNotFail: a warning about escaped JSON does not make the command
// exit 1 when the decoded spec is otherwise clean.
func TestWarningsDoNotFail(t *testing.T) {
	dir := t.TempDir()
	document := writeFile(t, dir, "config.json",
		`{"config": {"rules": "[{\"operation\":\"shift\",\"spec\":{\"a\":\"b\"}}]"}}`)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-json", document}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
	}
	report := decodeReport(t, stdout.Bytes())
	if len(report.Findings) != 1 || report.Findings[0].Code != lint.CodeEscapedJSON ||
		report.Findings[0].Severity != lint.SeverityWarning {
		t.Errorf("findings are %v, want one escaped-json warning", report.Findings)
	}
	if !strings.Contains(stderr.String(), "findings: 0 error(s), 1 warning(s)") {
		t.Errorf("stderr is %q", stderr.String())
	}
}

// TestOutWritesReportFile: -out redirects the report to a file and leaves
// stdout empty.
func TestOutWritesReportFile(t *testing.T) {
	dir := t.TempDir()
	table := writeFile(t, dir, "table.json", `{"rules": [{"from": "a", "to": "b"}]}`)
	out := filepath.Join(dir, "report.json")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-table", table, "-out", out}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout is %q, want empty", stdout.String())
	}
	written, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("reading the report: %v", err)
	}
	if report := decodeReport(t, written); len(report.Findings) != 0 {
		t.Errorf("report findings are %v, want none", report.Findings)
	}
}

// TestExitCodes: usage and read failures exit 2, malformed input exits 1 and
// -h exits 0.
func TestExitCodes(t *testing.T) {
	dir := t.TempDir()
	good := writeFile(t, dir, "good.json", `[{"operation": "shift", "spec": {"a": "b"}}]`)
	malformed := writeFile(t, dir, "bad.json", `{`)

	tests := []struct {
		name string
		args []string
		code int
	}{
		{"no inputs", nil, 2},
		{"unknown argument", []string{"-spec", good, "extra"}, 2},
		{"unreadable input", []string{"-spec", filepath.Join(dir, "absent.json")}, 2},
		{"malformed input", []string{"-spec", malformed}, 1},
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
}

// TestVersionFlag: -version answers without any input file and prints the
// command name and build version to stdout, even when another argument would
// fail flag parsing.
func TestVersionFlag(t *testing.T) {
	for _, args := range [][]string{{"-version"}, {"--version"}, {"-bogus", "-version"}} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 0 {
			t.Fatalf("%q exit is %d, want 0: %s", args, code, stderr.String())
		}
		want := "goltlint " + buildinfo.String() + "\n"
		if stdout.String() != want {
			t.Errorf("%q stdout is %q, want %q", args, stdout.String(), want)
		}
		if stderr.Len() != 0 {
			t.Errorf("%q stderr is %q, want empty", args, stderr.String())
		}
	}
}
