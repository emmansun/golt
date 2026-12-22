package main

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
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

// TestCompileWritesTheChainrSpec: a mapping table becomes the chainr spec the
// mapping package compiles it to, written as JSON to stdout.
func TestCompileWritesTheChainrSpec(t *testing.T) {
	dir := t.TempDir()
	table := writeFile(t, dir, "table.json", `{"rules": [{"from": "a", "to": "b"}]}`)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-table", table}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
	}
	checkDocument(t, `[{"operation": "shift", "spec": {"a": "b"}}]`, decodeDocument(t, stdout.Bytes()))
	if stderr.Len() != 0 {
		t.Errorf("stderr is %q, want empty", stderr.String())
	}
}

// TestInputTransformsTheDocument: with -input the table runs over a document
// and the transformed document is written instead of the spec.
func TestInputTransformsTheDocument(t *testing.T) {
	dir := t.TempDir()
	table := writeFile(t, dir, "table.json", `{"rules": [
		{"from": "a", "to": "a"},
		{"from": "n", "to": "n", "fn": "toInteger"},
		{"to": "currency", "default": "USD"}
	]}`)
	input := writeFile(t, dir, "input.json", `{"a": 1, "n": "2"}`)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-table", table, "-input", input}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
	}
	checkDocument(t, `{"a": 1, "n": 2, "currency": "USD"}`, decodeDocument(t, stdout.Bytes()))
}

// TestOutWritesAFile: -out redirects the result to a file and leaves stdout
// empty.
func TestOutWritesAFile(t *testing.T) {
	dir := t.TempDir()
	table := writeFile(t, dir, "table.json", `{"rules": [{"from": "a", "to": "b"}]}`)
	out := filepath.Join(dir, "spec.json")

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-table", table, "-out", out}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout is %q, want empty", stdout.String())
	}
	written, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("reading the output file: %v", err)
	}
	checkDocument(t, `[{"operation": "shift", "spec": {"a": "b"}}]`, decodeDocument(t, written))
}

// TestHashWritesCanonicalDigest: -hash writes only the lowercase SHA-256 of
// the canonical spec JSON and leaves stderr empty.
func TestHashWritesCanonicalDigest(t *testing.T) {
	dir := t.TempDir()
	table := writeFile(t, dir, "table.json", `{
		"lookups": {"country": {"entries": {"France": "FR"}}},
		"rules": [{"from": "country", "to": "code", "lookup": "country", "unknown": "drop"}]
	}`)

	var specOut, specErr bytes.Buffer
	if code := run([]string{"-table", table}, &specOut, &specErr); code != 0 {
		t.Fatalf("compiling exit is %d, want 0: %s", code, specErr.String())
	}
	want, err := golt.CanonicalHash(decodeDocument(t, specOut.Bytes()))
	if err != nil {
		t.Fatalf("CanonicalHash: %v", err)
	}

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-table", table, "-hash"}, &stdout, &stderr); code != 0 {
		t.Fatalf("hash exit is %d, want 0: %s", code, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr is %q, want empty", stderr.String())
	}
	digest := strings.TrimSpace(stdout.String())
	if digest != want {
		t.Errorf("digest is %s, want %s", digest, want)
	}
	if len(digest) != 64 {
		t.Errorf("digest has %d characters, want 64", len(digest))
	}
	if _, err := hex.DecodeString(digest); err != nil {
		t.Errorf("digest %s is not hexadecimal: %v", digest, err)
	}
	if !strings.HasSuffix(stdout.String(), "\n") {
		t.Errorf("stdout is %q, want a trailing newline", stdout.String())
	}
}

// TestComposeWritesSpecAndTransforms: -compose combines fragments into one
// chainr spec, runs the composed chain over -input, and hashes the same spec
// with -hash.
func TestComposeWritesSpecAndTransforms(t *testing.T) {
	dir := t.TempDir()
	fragments := writeFile(t, dir, "fragments.json", `[
		{"rules": [{"from": "a", "to": "b"}]},
		[{"operation": "default", "spec": {"seen": true}}]
	]`)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-compose", fragments}, &stdout, &stderr); code != 0 {
		t.Fatalf("compose exit is %d, want 0: %s", code, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr is %q, want empty", stderr.String())
	}
	spec := decodeDocument(t, stdout.Bytes())
	checkDocument(t, `[
		{"operation": "shift", "spec": {"a": "b"}},
		{"operation": "default", "spec": {"seen": true}}
	]`, spec)

	input := writeFile(t, dir, "input.json", `{"a": 1}`)
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"-compose", fragments, "-input", input}, &stdout, &stderr); code != 0 {
		t.Fatalf("compose transform exit is %d, want 0: %s", code, stderr.String())
	}
	checkDocument(t, `{"b": 1, "seen": true}`, decodeDocument(t, stdout.Bytes()))

	want, err := golt.CanonicalHash(spec)
	if err != nil {
		t.Fatalf("CanonicalHash: %v", err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"-compose", fragments, "-hash"}, &stdout, &stderr); code != 0 {
		t.Fatalf("compose hash exit is %d, want 0: %s", code, stderr.String())
	}
	if got := strings.TrimSpace(stdout.String()); got != want {
		t.Errorf("composed digest is %s, want %s", got, want)
	}
}

// TestComposeAndHashUsage: conflicting flags exit 2 and rejected fragments
// exit 1.
func TestComposeAndHashUsage(t *testing.T) {
	dir := t.TempDir()
	table := writeFile(t, dir, "table.json", `{"rules": [{"from": "a", "to": "b"}]}`)
	fragments := writeFile(t, dir, "fragments.json", `[{"rules": [{"from": "a", "to": "b"}]}]`)
	input := writeFile(t, dir, "input.json", `{"a": 1}`)
	notArray := writeFile(t, dir, "notarray.json", `{}`)
	malformed := writeFile(t, dir, "broken.json", `[`)

	tests := []struct {
		name string
		args []string
		code int
	}{
		{"table and compose", []string{"-table", table, "-compose", fragments}, 2},
		{"hash with input", []string{"-table", table, "-hash", "-input", input}, 2},
		{"unreadable compose", []string{"-compose", filepath.Join(dir, "absent.json")}, 2},
		{"compose is not an array", []string{"-compose", notArray}, 1},
		{"malformed compose", []string{"-compose", malformed}, 1},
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

// TestDiffComparesTwoTables: -before and -after write the rule level diff as
// JSON or text, report no differences for identical tables, and
// -fail-on-diff exits 1 only when the tables differ, after writing the report.
func TestDiffComparesTwoTables(t *testing.T) {
	dir := t.TempDir()
	before := writeFile(t, dir, "before.json", `{"rules": [
		{"from": "a", "to": "x"},
		{"to": "currency", "default": "USD"}
	]}`)
	after := writeFile(t, dir, "after.json", `{"rules": [
		{"from": "a", "to": "x"},
		{"to": "currency", "default": "EUR"}
	]}`)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-before", before, "-after", after}, &stdout, &stderr); code != 0 {
		t.Fatalf("diff exit is %d, want 0: %s", code, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr is %q, want empty", stderr.String())
	}
	var report struct {
		Equal bool `json:"equal"`
		Rules []struct {
			Status      string `json:"status"`
			BeforeIndex *int   `json:"beforeIndex"`
			AfterIndex  *int   `json:"afterIndex"`
		} `json:"rules"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("decoding the diff report: %v", err)
	}
	if report.Equal {
		t.Error("equal is true, want false")
	}
	if len(report.Rules) != 1 || report.Rules[0].Status != "changed" ||
		report.Rules[0].BeforeIndex == nil || *report.Rules[0].BeforeIndex != 1 ||
		report.Rules[0].AfterIndex == nil || *report.Rules[0].AfterIndex != 1 {
		t.Errorf("rule summary is %+v, want one changed rule 1 -> 1", report.Rules)
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"-before", before, "-after", after, "-text"}, &stdout, &stderr); code != 0 {
		t.Fatalf("diff text exit is %d, want 0: %s", code, stderr.String())
	}
	if got := stdout.String(); !strings.Contains(got, `~ rule 1 -> 1: default "USD" -> "EUR"`) {
		t.Errorf("diff text is %q, want the default change", got)
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"-before", before, "-after", before, "-text"}, &stdout, &stderr); code != 0 {
		t.Fatalf("same table exit is %d, want 0: %s", code, stderr.String())
	}
	if got := stdout.String(); got != "no differences\n" {
		t.Errorf("same table output is %q, want no differences", got)
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"-before", before, "-after", after, "-fail-on-diff", "-text"}, &stdout, &stderr); code != 1 {
		t.Fatalf("fail-on-diff exit is %d, want 1: %s", code, stderr.String())
	}
	if stdout.Len() == 0 {
		t.Error("fail-on-diff wrote no report")
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"-before", before, "-after", before, "-fail-on-diff"}, &stdout, &stderr); code != 0 {
		t.Fatalf("fail-on-diff identical exit is %d, want 0: %s", code, stderr.String())
	}

	out := filepath.Join(dir, "diff.txt")
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"-before", before, "-after", after, "-text", "-out", out}, &stdout, &stderr); code != 0 {
		t.Fatalf("diff out exit is %d, want 0: %s", code, stderr.String())
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout is %q, want empty", stdout.String())
	}
	written, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("reading the diff file: %v", err)
	}
	if !strings.Contains(string(written), `default "USD" -> "EUR"`) {
		t.Errorf("diff file is %q", written)
	}
}

// TestDiffUsageAndErrors: diff flags reject conflicting or incomplete
// combinations with exit 2, unreadable files exit 2, and a rejected or
// malformed table exits 1 naming the side that failed.
func TestDiffUsageAndErrors(t *testing.T) {
	dir := t.TempDir()
	good := writeFile(t, dir, "good.json", `{"rules": [{"from": "a", "to": "b"}]}`)
	other := writeFile(t, dir, "other.json", `{"rules": [{"from": "a", "to": "c"}]}`)
	table := writeFile(t, dir, "table.json", `{"rules": [{"from": "a", "to": "b"}]}`)
	fragments := writeFile(t, dir, "fragments.json", `[{"rules": [{"from": "a", "to": "b"}]}]`)
	input := writeFile(t, dir, "input.json", `{"a": 1}`)
	badTable := writeFile(t, dir, "bad.json", `{"rules": []}`)
	malformed := writeFile(t, dir, "broken.json", `{`)

	tests := []struct {
		name string
		args []string
		code int
	}{
		{"only before", []string{"-before", good}, 2},
		{"only after", []string{"-after", good}, 2},
		{"diff with table", []string{"-before", good, "-after", other, "-table", table}, 2},
		{"diff with compose", []string{"-before", good, "-after", other, "-compose", fragments}, 2},
		{"diff with input", []string{"-before", good, "-after", other, "-input", input}, 2},
		{"diff with hash", []string{"-before", good, "-after", other, "-hash"}, 2},
		{"text without diff", []string{"-table", table, "-text"}, 2},
		{"fail on diff without diff", []string{"-table", table, "-fail-on-diff"}, 2},
		{"diff with extra argument", []string{"-before", good, "-after", other, "extra"}, 2},
		{"unreadable before", []string{"-before", filepath.Join(dir, "absent.json"), "-after", other}, 2},
		{"unreadable after", []string{"-before", good, "-after", filepath.Join(dir, "absent.json")}, 2},
		{"rejected before", []string{"-before", badTable, "-after", other}, 1},
		{"rejected after", []string{"-before", good, "-after", badTable}, 1},
		{"malformed before", []string{"-before", malformed, "-after", other}, 1},
		{"malformed after", []string{"-before", good, "-after", malformed}, 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(test.args, &stdout, &stderr); code != test.code {
				t.Errorf("exit is %d, want %d: %s", code, test.code, stderr.String())
			}
		})
	}

	cases := []struct {
		name string
		args []string
		want string
	}{
		{"rejected before names side", []string{"-before", badTable, "-after", other}, "in before table"},
		{"rejected after names side", []string{"-before", good, "-after", badTable}, "in after table"},
		{"malformed after names side", []string{"-before", good, "-after", malformed}, "decoding after table"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(test.args, &stdout, &stderr); code != 1 {
				t.Fatalf("exit is %d, want 1: %s", code, stderr.String())
			}
			if !strings.Contains(stderr.String(), "goltmap: mapping:") || !strings.Contains(stderr.String(), test.want) {
				t.Errorf("stderr is %q, want a mapping error containing %q", stderr.String(), test.want)
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout is %q, want empty", stdout.String())
			}
		})
	}
}

// TestExplainWritesExplanation: -explain writes the static rule projection as
// JSON or text, includes default fill markers and generated paths, and -out
// redirects it to a file.
func TestExplainWritesExplanation(t *testing.T) {
	dir := t.TempDir()
	table := writeFile(t, dir, "table.json", `{
		"lookups": {"country": {"entries": {"France": "FR"}}},
		"rules": [
			{"from": "country", "to": "code", "lookup": "country", "unknown": "drop"},
			{"to": "currency", "default": "USD"},
			{"from": "amount", "to": "currency"}
		]
	}`)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-table", table, "-explain"}, &stdout, &stderr); code != 0 {
		t.Fatalf("explain exit is %d, want 0: %s", code, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr is %q, want empty", stderr.String())
	}
	var report struct {
		Options struct {
			Mode   string `json:"mode"`
			Dedupe bool   `json:"dedupe"`
		} `json:"options"`
		Chain struct {
			Hash  string   `json:"hash"`
			Steps []string `json:"steps"`
		} `json:"chain"`
		Rules []struct {
			Index     int    `json:"index"`
			Kind      string `json:"kind"`
			Lookup    string `json:"lookup"`
			FillsRule *int   `json:"fillsRule"`
			Defaults  []int  `json:"defaults"`
			Generated []struct {
				Step      int    `json:"step"`
				Operation string `json:"operation"`
				Rule      string `json:"rule"`
				Kind      string `json:"kind"`
				Count     int    `json:"count"`
			} `json:"generated"`
		} `json:"rules"`
		Lookups []struct {
			Name    string `json:"name"`
			Entries []struct {
				Key   string `json:"key"`
				Value string `json:"value"`
			} `json:"entries"`
		} `json:"lookups"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("decoding the explanation: %v", err)
	}
	if report.Options.Mode != "runtime" || report.Options.Dedupe {
		t.Errorf("options are %+v", report.Options)
	}
	if report.Chain.Hash == "" || strings.Join(report.Chain.Steps, " ") != "shift modify-overwrite-beta default remove" {
		t.Errorf("chain is %+v", report.Chain)
	}
	if len(report.Rules) != 3 {
		t.Fatalf("rules are %+v, want three", report.Rules)
	}
	lookupRule := report.Rules[0]
	if lookupRule.Kind != "lookup" || lookupRule.Lookup != "country" || len(lookupRule.Generated) != 2 ||
		lookupRule.Generated[0].Step != 0 || lookupRule.Generated[0].Rule != "$.country" || lookupRule.Generated[0].Kind != "rule" ||
		lookupRule.Generated[1].Step != 1 || lookupRule.Generated[1].Operation != "modify-overwrite-beta" || lookupRule.Generated[1].Rule != "$.code" {
		t.Errorf("lookup rule is %+v", lookupRule)
	}
	defaultRule := report.Rules[1]
	if defaultRule.Kind != "default" || defaultRule.FillsRule == nil || *defaultRule.FillsRule != 2 {
		t.Errorf("default rule is %+v, want FillsRule 2", defaultRule)
	}
	producer := report.Rules[2]
	if producer.Kind != "copy" || len(producer.Defaults) != 1 || producer.Defaults[0] != 1 {
		t.Errorf("producer rule is %+v, want Defaults [1]", producer)
	}
	if len(report.Lookups) != 1 || report.Lookups[0].Name != "country" || len(report.Lookups[0].Entries) != 1 ||
		report.Lookups[0].Entries[0].Key != "France" || report.Lookups[0].Entries[0].Value != "FR" {
		t.Errorf("lookups are %+v", report.Lookups)
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"-table", table, "-explain", "-text"}, &stdout, &stderr); code != 0 {
		t.Fatalf("explain text exit is %d, want 0: %s", code, stderr.String())
	}
	text := stdout.String()
	for _, want := range []string{
		"options: mode runtime, dedupe false\n",
		"rules: 3\n",
		"  default currency = \"USD\" [fills rule 2]\n",
		"  copy amount -> currency [filled by default rule 1]\n",
		"    generated: step 0 shift $.country (rule, tables: country, count 1)\n",
		"  lookup \"country\": 1 entries, used by rules [0]\n",
		"    \"France\" -> \"FR\"\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("explain text is missing %q:\n%s", want, text)
		}
	}

	out := filepath.Join(dir, "explain.json")
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"-table", table, "-explain", "-out", out}, &stdout, &stderr); code != 0 {
		t.Fatalf("explain out exit is %d, want 0: %s", code, stderr.String())
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout is %q, want empty", stdout.String())
	}
	written, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("reading the explanation file: %v", err)
	}
	if !json.Valid(written) || !strings.Contains(string(written), `"fillsRule": 2`) {
		t.Errorf("explanation file is %q", written)
	}
}

// TestExplainUsageAndErrors: explain flags reject conflicting or incomplete
// combinations with exit 2, unreadable files exit 2, and a rejected or
// malformed table exits 1.
func TestExplainUsageAndErrors(t *testing.T) {
	dir := t.TempDir()
	good := writeFile(t, dir, "good.json", `{"rules": [{"from": "a", "to": "b"}]}`)
	other := writeFile(t, dir, "other.json", `{"rules": [{"from": "a", "to": "c"}]}`)
	fragments := writeFile(t, dir, "fragments.json", `[{"rules": [{"from": "a", "to": "b"}]}]`)
	input := writeFile(t, dir, "input.json", `{"a": 1}`)
	badTable := writeFile(t, dir, "bad.json", `{"rules": []}`)
	malformed := writeFile(t, dir, "broken.json", `{`)

	tests := []struct {
		name string
		args []string
		code int
	}{
		{"explain without table", []string{"-explain"}, 2},
		{"explain with compose", []string{"-compose", fragments, "-explain"}, 2},
		{"explain with table and compose", []string{"-table", good, "-compose", fragments, "-explain"}, 2},
		{"explain with input", []string{"-table", good, "-explain", "-input", input}, 2},
		{"explain with hash", []string{"-table", good, "-explain", "-hash"}, 2},
		{"explain with fail on diff", []string{"-table", good, "-explain", "-fail-on-diff"}, 2},
		{"explain with diff", []string{"-before", good, "-after", other, "-explain"}, 2},
		{"explain with extra argument", []string{"-table", good, "-explain", "extra"}, 2},
		{"unreadable explain table", []string{"-table", filepath.Join(dir, "absent.json"), "-explain"}, 2},
		{"rejected explain table", []string{"-table", badTable, "-explain"}, 1},
		{"malformed explain table", []string{"-table", malformed, "-explain"}, 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(test.args, &stdout, &stderr); code != test.code {
				t.Errorf("exit is %d, want %d: %s", code, test.code, stderr.String())
			}
		})
	}

	for _, test := range []struct {
		name string
		args []string
		want string
	}{
		{"rejected table names mapping error", []string{"-table", badTable, "-explain"}, `"rules" must not be empty`},
		{"malformed table names decode error", []string{"-table", malformed, "-explain"}, "decoding table"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(test.args, &stdout, &stderr); code != 1 {
				t.Fatalf("exit is %d, want 1: %s", code, stderr.String())
			}
			if !strings.Contains(stderr.String(), "goltmap: mapping:") || !strings.Contains(stderr.String(), test.want) {
				t.Errorf("stderr is %q, want a mapping error containing %q", stderr.String(), test.want)
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout is %q, want empty", stdout.String())
			}
		})
	}
}

// TestExitCodes: usage and I/O failures exit 2, a rejected table or a bad
// document exits 1, and -h exits 0.
func TestExitCodes(t *testing.T) {
	dir := t.TempDir()
	goodTable := writeFile(t, dir, "good.json", `{"rules": [{"from": "a", "to": "b"}]}`)
	badTable := writeFile(t, dir, "bad.json", `{"rules": []}`)
	badInput := writeFile(t, dir, "broken.json", `{"a":`)

	tests := []struct {
		name string
		args []string
		code int
	}{
		{"missing table flag", nil, 2},
		{"unknown argument", []string{"-table", goodTable, "extra"}, 2},
		{"unreadable table", []string{"-table", filepath.Join(dir, "absent.json")}, 2},
		{"unreadable input", []string{"-table", goodTable, "-input", filepath.Join(dir, "absent.json")}, 2},
		{"rejected table", []string{"-table", badTable}, 1},
		{"malformed table", []string{"-table", writeFile(t, dir, "syntax.json", `{`)}, 1},
		{"malformed input", []string{"-table", goodTable, "-input", badInput}, 1},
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
	if code := run([]string{"-table", badTable}, &stdout, &stderr); code != 1 {
		t.Fatalf("exit is %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "goltmap: mapping:") {
		t.Errorf("stderr is %q, want a mapping error", stderr.String())
	}
}

// TestWitnessWritesWitnesses: -witness writes witness inputs for uncovered
// rules and lookup entries, honors fixtures from a directory or a fixture
// file, and renders text with -text.
func TestWitnessWritesWitnesses(t *testing.T) {
	dir := t.TempDir()
	table := writeFile(t, dir, "table.json", `{
		"lookups": {"country": {"entries": {"France": "FR", "Spain": "ES"}}},
		"rules": [
			{"from": "a", "to": "x"},
			{"from": "country", "to": "code", "lookup": "country", "unknown": "drop"}
		]
	}`)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-table", table, "-witness"}, &stdout, &stderr); code != 0 {
		t.Fatalf("witness exit is %d, want 0: %s", code, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr is %q, want empty", stderr.String())
	}
	var report struct {
		Witnesses []struct {
			Kind  string          `json:"kind"`
			Rule  *int            `json:"rule"`
			Table string          `json:"table"`
			Entry string          `json:"entry"`
			Input json.RawMessage `json:"input"`
		} `json:"witnesses"`
		Gaps []json.RawMessage `json:"gaps"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("decoding the witness report: %v", err)
	}
	if len(report.Gaps) != 0 {
		t.Errorf("gaps are %+v, want none", report.Gaps)
	}
	if len(report.Witnesses) != 4 {
		t.Fatalf("witnesses are %+v, want 4", report.Witnesses)
	}
	first := report.Witnesses[0]
	if first.Kind != "rule" || first.Rule == nil || *first.Rule != 0 {
		t.Errorf("first witness is %+v, want rule 0", first)
	}
	checkDocument(t, `{"a":"x"}`, decodeDocument(t, first.Input))
	entry := report.Witnesses[2]
	if entry.Kind != "table-entry" || entry.Table != "country" || entry.Entry != "France" {
		t.Errorf("third witness is %+v, want table entry country/France", entry)
	}
	checkDocument(t, `{"country":"France"}`, decodeDocument(t, entry.Input))

	fixturesDir := filepath.Join(dir, "fixtures")
	if err := os.MkdirAll(fixturesDir, 0o700); err != nil {
		t.Fatalf("creating fixture directory: %v", err)
	}
	writeFile(t, fixturesDir, "one.json", `{"a": 1}`)
	writeFile(t, fixturesDir, "two.json", `{"country": "France"}`)
	writeFile(t, fixturesDir, "notes.txt", `not a fixture`)
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"-table", table, "-witness", "-fixtures", fixturesDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("witness with fixtures exit is %d, want 0: %s", code, stderr.String())
	}
	report.Witnesses = nil
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("decoding the witness report with fixtures: %v", err)
	}
	if len(report.Witnesses) != 1 || report.Witnesses[0].Kind != "table-entry" ||
		report.Witnesses[0].Table != "country" || report.Witnesses[0].Entry != "Spain" {
		t.Errorf("witnesses with directory fixtures are %+v, want only country/Spain", report.Witnesses)
	}

	fixtureFile := writeFile(t, dir, "fixtures.json",
		`[{"name": "all", "input": {"a": 1, "country": "Spain"}}]`)
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"-table", table, "-witness", "-fixtures", fixtureFile}, &stdout, &stderr); code != 0 {
		t.Fatalf("witness with fixture file exit is %d, want 0: %s", code, stderr.String())
	}
	report.Witnesses = nil
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("decoding the witness report with fixture file: %v", err)
	}
	if len(report.Witnesses) != 1 || report.Witnesses[0].Entry != "France" {
		t.Errorf("witnesses with fixture file are %+v, want only country/France", report.Witnesses)
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"-table", table, "-witness", "-fixtures", fixturesDir, "-text"}, &stdout, &stderr); code != 0 {
		t.Fatalf("witness text exit is %d, want 0: %s", code, stderr.String())
	}
	wantText := "witnesses: 1\n  table entry \"country\" \"Spain\": {\"country\":\"Spain\"}\n"
	if got := stdout.String(); got != wantText {
		t.Errorf("witness text is %q, want %q", got, wantText)
	}

	out := filepath.Join(dir, "witnesses.json")
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"-table", table, "-witness", "-out", out}, &stdout, &stderr); code != 0 {
		t.Fatalf("witness out exit is %d, want 0: %s", code, stderr.String())
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout is %q, want empty", stdout.String())
	}
	written, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("reading the witness file: %v", err)
	}
	if !json.Valid(written) || !strings.Contains(string(written), `"table": "country"`) {
		t.Errorf("witness file is %q", written)
	}
}

// TestAffectedFixturesCommand: -before and -after with -fixtures replay the
// fixtures through both tables, show each fixture status and matches as JSON or
// text, and -fail-on-diff exits 1 only when the tables differ.
func TestAffectedFixturesCommand(t *testing.T) {
	dir := t.TempDir()
	before := writeFile(t, dir, "before.json", `{
		"lookups": {"country": {"entries": {"France": "FR"}}},
		"rules": [
			{"from": "a", "to": "x"},
			{"from": "country", "to": "code", "lookup": "country", "unknown": "keep"}
		]
	}`)
	after := writeFile(t, dir, "after.json", `{
		"lookups": {"country": {"entries": {"France": "FRANCE"}}},
		"rules": [
			{"from": "a", "to": "x"},
			{"from": "country", "to": "code", "lookup": "country", "unknown": "keep"}
		]
	}`)
	fixtures := writeFile(t, dir, "fixtures.json",
		`[{"name": "hit", "input": {"country": "France"}}, {"name": "miss", "input": {"a": 1}}]`)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-before", before, "-after", after, "-fixtures", fixtures}, &stdout, &stderr); code != 0 {
		t.Fatalf("affected exit is %d, want 0: %s", code, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr is %q, want empty", stderr.String())
	}
	var report struct {
		Equal    bool `json:"equal"`
		Fixtures []struct {
			Name    string `json:"name"`
			Status  string `json:"status"`
			Matches []struct {
				Kind  string `json:"kind"`
				Side  string `json:"side"`
				Table string `json:"table"`
				Entry string `json:"entry"`
			} `json:"matches"`
		} `json:"fixtures"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("decoding the fixture report: %v", err)
	}
	if report.Equal {
		t.Error("equal is true, want false")
	}
	if len(report.Fixtures) != 2 || report.Fixtures[0].Name != "hit" || report.Fixtures[1].Name != "miss" {
		t.Fatalf("fixtures are %+v, want hit then miss", report.Fixtures)
	}
	if report.Fixtures[0].Status != "changed" || len(report.Fixtures[0].Matches) != 2 ||
		report.Fixtures[0].Matches[0].Kind != "table-entry" ||
		report.Fixtures[0].Matches[0].Side != "before" ||
		report.Fixtures[0].Matches[0].Table != "country" ||
		report.Fixtures[0].Matches[0].Entry != "France" {
		t.Errorf("hit fixture is %+v", report.Fixtures[0])
	}
	if report.Fixtures[1].Status != "unaffected" || len(report.Fixtures[1].Matches) != 0 {
		t.Errorf("miss fixture is %+v", report.Fixtures[1])
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"-before", before, "-after", after, "-fixtures", fixtures, "-text"}, &stdout, &stderr); code != 0 {
		t.Fatalf("affected text exit is %d, want 0: %s", code, stderr.String())
	}
	wantText := "tables: differ\n" +
		"fixtures: 2\n" +
		"  changed \"hit\": changed table entry \"country\" \"France\" (before), changed table entry \"country\" \"France\" (after)\n" +
		"  unaffected \"miss\"\n"
	if got := stdout.String(); got != wantText {
		t.Errorf("affected text is %q, want %q", got, wantText)
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"-before", before, "-after", after, "-fixtures", fixtures, "-fail-on-diff"}, &stdout, &stderr); code != 1 {
		t.Fatalf("affected fail-on-diff exit is %d, want 1: %s", code, stderr.String())
	}
	if stdout.Len() == 0 {
		t.Error("affected fail-on-diff wrote no report")
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"-before", before, "-after", before, "-fixtures", fixtures, "-fail-on-diff"}, &stdout, &stderr); code != 0 {
		t.Fatalf("affected equal fail-on-diff exit is %d, want 0: %s", code, stderr.String())
	}
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("decoding the equal fixture report: %v", err)
	}
	if !report.Equal {
		t.Error("equal is false for identical tables")
	}
}

// TestFixtureRunCommand: -table with -fixtures replays every fixture through
// the compiled chain, writes one result per fixture in input order with the
// schema version, and renders text with -text and -out.
func TestFixtureRunCommand(t *testing.T) {
	dir := t.TempDir()
	table := writeFile(t, dir, "table.json", `{
		"lookups": {"country": {"entries": {"France": "FR"}}},
		"rules": [
			{"from": "a", "to": "x"},
			{"from": "country", "to": "code", "lookup": "country", "unknown": "keep"}
		]
	}`)
	fixturesDir := filepath.Join(dir, "fixtures")
	if err := os.MkdirAll(fixturesDir, 0o700); err != nil {
		t.Fatalf("creating fixture directory: %v", err)
	}
	writeFile(t, fixturesDir, "beta.json", `{"a": 2, "country": "France"}`)
	writeFile(t, fixturesDir, "alpha.json", `{"a": 1}`)
	writeFile(t, fixturesDir, "notes.txt", `not a fixture`)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-table", table, "-fixtures", fixturesDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("fixture run exit is %d, want 0: %s", code, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr is %q, want empty", stderr.String())
	}
	var report mapping.FixtureRunReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("decoding the fixture run report: %v", err)
	}
	if report.SchemaVersion != mapping.SchemaVersion {
		t.Errorf("schemaVersion is %d, want %d", report.SchemaVersion, mapping.SchemaVersion)
	}
	if len(report.Results) != 2 || report.Results[0].Name != "alpha" || report.Results[1].Name != "beta" {
		t.Fatalf("results are %+v, want alpha then beta", report.Results)
	}
	if !report.Results[0].OK || report.Results[0].Out != `{"x":1}` {
		t.Errorf("alpha result is %+v", report.Results[0])
	}
	if !report.Results[1].OK || report.Results[1].Out != `{"x":2,"code":"FR"}` {
		t.Errorf("beta result is %+v", report.Results[1])
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"-table", table, "-fixtures", fixturesDir, "-text"}, &stdout, &stderr); code != 0 {
		t.Fatalf("fixture text exit is %d, want 0: %s", code, stderr.String())
	}
	wantText := "fixtures: 2\n" +
		"  ok \"alpha\": {\"x\":1}\n" +
		"  ok \"beta\": {\"x\":2,\"code\":\"FR\"}\n"
	if got := stdout.String(); got != wantText {
		t.Errorf("fixture text is %q, want %q", got, wantText)
	}

	out := filepath.Join(dir, "run.json")
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"-table", table, "-fixtures", fixturesDir, "-out", out}, &stdout, &stderr); code != 0 {
		t.Fatalf("fixture out exit is %d, want 0: %s", code, stderr.String())
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout is %q, want empty", stdout.String())
	}
	written, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("reading the fixture run file: %v", err)
	}
	if !json.Valid(written) || !strings.Contains(string(written), `"schemaVersion": 1`) {
		t.Errorf("fixture run file is %q", written)
	}
}

// TestWitnessAndFixturesUsageAndErrors: witness and fixture flags reject
// conflicting combinations with exit 2, unreadable files and empty fixture
// directories exit 2, and malformed fixtures or rejected tables exit 1.
func TestWitnessAndFixturesUsageAndErrors(t *testing.T) {
	dir := t.TempDir()
	good := writeFile(t, dir, "good.json", `{"rules": [{"from": "a", "to": "b"}]}`)
	other := writeFile(t, dir, "other.json", `{"rules": [{"from": "a", "to": "c"}]}`)
	fragments := writeFile(t, dir, "fragments.json", `[{"rules": [{"from": "a", "to": "b"}]}]`)
	input := writeFile(t, dir, "input.json", `{"a": 1}`)
	badTable := writeFile(t, dir, "bad.json", `{"rules": []}`)
	malformed := writeFile(t, dir, "broken.json", `{`)
	fixtures := writeFile(t, dir, "fixtures.json", `[{"name": "one", "input": {"a": 1}}]`)
	malformedFixtures := writeFile(t, dir, "bad-fixtures.json", `{`)
	wrongShapeFixtures := writeFile(t, dir, "wrong-fixtures.json", `{"name": "one"}`)
	missingInput := writeFile(t, dir, "missing-input.json", `[{"name": "one"}]`)
	duplicateFixtures := writeFile(t, dir, "duplicate-fixtures.json",
		`[{"name": "one", "input": {}}, {"name": "one", "input": {}}]`)
	emptyNameFixtures := writeFile(t, dir, "empty-name-fixtures.json", `[{"name": "", "input": {}}]`)

	emptyDir := filepath.Join(dir, "empty")
	if err := os.MkdirAll(emptyDir, 0o700); err != nil {
		t.Fatalf("creating empty fixture directory: %v", err)
	}
	badDir := filepath.Join(dir, "bad-dir")
	if err := os.MkdirAll(badDir, 0o700); err != nil {
		t.Fatalf("creating bad fixture directory: %v", err)
	}
	writeFile(t, badDir, "broken.json", `{`)
	absent := filepath.Join(dir, "absent.json")

	tests := []struct {
		name string
		args []string
		code int
	}{
		{"witness without table", []string{"-witness"}, 2},
		{"witness with compose", []string{"-compose", fragments, "-witness"}, 2},
		{"witness with input", []string{"-table", good, "-witness", "-input", input}, 2},
		{"witness with hash", []string{"-table", good, "-witness", "-hash"}, 2},
		{"witness with fail on diff", []string{"-table", good, "-witness", "-fail-on-diff"}, 2},
		{"witness with diff", []string{"-before", good, "-after", other, "-witness"}, 2},
		{"witness with explain", []string{"-table", good, "-witness", "-explain"}, 2},
		{"witness with extra argument", []string{"-table", good, "-witness", "extra"}, 2},
		{"unreadable witness table", []string{"-table", absent, "-witness"}, 2},
		{"fixtures without table", []string{"-fixtures", fixtures}, 2},
		{"fixtures with compose", []string{"-compose", fragments, "-fixtures", fixtures}, 2},
		{"fixtures with input", []string{"-table", good, "-fixtures", fixtures, "-input", input}, 2},
		{"fixtures with hash", []string{"-table", good, "-fixtures", fixtures, "-hash"}, 2},
		{"fixtures with fail on diff", []string{"-table", good, "-fixtures", fixtures, "-fail-on-diff"}, 2},
		{"fixtures with graph", []string{"-table", good, "-graph", "json", "-fixtures", fixtures}, 2},
		{"explain with fixtures", []string{"-table", good, "-explain", "-fixtures", fixtures}, 2},
		{"fixtures with extra argument", []string{"-table", good, "-fixtures", fixtures, "extra"}, 2},
		{"unreadable fixture run table", []string{"-table", absent, "-fixtures", fixtures}, 2},
		{"unreadable fixture run fixtures", []string{"-table", good, "-fixtures", absent}, 2},
		{"empty fixture run directory", []string{"-table", good, "-fixtures", emptyDir}, 2},
		{"rejected fixture run table", []string{"-table", badTable, "-fixtures", fixtures}, 1},
		{"malformed fixture run table", []string{"-table", malformed, "-fixtures", fixtures}, 1},
		{"malformed fixture run fixtures", []string{"-table", good, "-fixtures", malformedFixtures}, 1},
		{"duplicate fixture run names", []string{"-table", good, "-fixtures", duplicateFixtures}, 1},
		{"empty fixture run name", []string{"-table", good, "-fixtures", emptyNameFixtures}, 1},
		{"unreadable fixtures", []string{"-table", good, "-witness", "-fixtures", absent}, 2},
		{"empty fixtures directory", []string{"-table", good, "-witness", "-fixtures", emptyDir}, 2},
		{"diff unreadable fixtures", []string{"-before", good, "-after", other, "-fixtures", absent}, 2},
		{"malformed fixtures", []string{"-table", good, "-witness", "-fixtures", malformedFixtures}, 1},
		{"wrong fixture shape", []string{"-table", good, "-witness", "-fixtures", wrongShapeFixtures}, 1},
		{"fixture missing input", []string{"-table", good, "-witness", "-fixtures", missingInput}, 1},
		{"malformed fixture in directory", []string{"-table", good, "-witness", "-fixtures", badDir}, 1},
		{"duplicate fixture names", []string{"-table", good, "-witness", "-fixtures", duplicateFixtures}, 1},
		{"empty fixture name", []string{"-table", good, "-witness", "-fixtures", emptyNameFixtures}, 1},
		{"rejected witness table", []string{"-table", badTable, "-witness"}, 1},
		{"malformed witness table", []string{"-table", malformed, "-witness"}, 1},
		{"diff malformed fixtures", []string{"-before", good, "-after", other, "-fixtures", malformedFixtures}, 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(test.args, &stdout, &stderr); code != test.code {
				t.Errorf("exit is %d, want %d: %s", code, test.code, stderr.String())
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout is %q, want empty", stdout.String())
			}
		})
	}
}

// TestGraphWritesRelations: -graph writes the rule relation graph as JSON by
// default or as Mermaid or DOT text, and -out redirects it to a file.
func TestGraphWritesRelations(t *testing.T) {
	dir := t.TempDir()
	table := writeFile(t, dir, "table.json", `{
		"lookups": {
			"country": {"entries": {"France": "FR"}},
			"code": {"reverseOf": "country"}
		},
		"rules": [
			{"from": "a", "to": "x"},
			{"from": "country", "to": "code", "lookup": "country", "unknown": "drop"},
			{"from": "code", "to": "name", "lookup": "code", "unknown": "keep"},
			{"to": "x", "default": "fallback"}
		]
	}`)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-table", table, "-graph", "json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("graph exit is %d, want 0: %s", code, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr is %q, want empty", stderr.String())
	}
	var graph mapping.RuleGraph
	if err := json.Unmarshal(stdout.Bytes(), &graph); err != nil {
		t.Fatalf("decoding the graph: %v", err)
	}
	if len(graph.Nodes) != 12 {
		t.Fatalf("nodes are %+v, want 12", graph.Nodes)
	}
	if first := graph.Nodes[0]; first.ID != "input:a" || first.Kind != "input" || first.Path != "a" || first.Label != "a" {
		t.Errorf("first node is %+v", first)
	}
	wantEdges := []mapping.GraphEdge{
		{From: "input:a", To: "rule:0", Kind: "reads"},
		{From: "input:code", To: "rule:2", Kind: "reads"},
		{From: "input:country", To: "rule:1", Kind: "reads"},
		{From: "rule:0", To: "output:x", Kind: "writes"},
		{From: "rule:1", To: "output:code", Kind: "writes"},
		{From: "rule:1", To: "lookup:country", Kind: "lookup"},
		{From: "rule:2", To: "output:name", Kind: "writes"},
		{From: "rule:2", To: "lookup:code", Kind: "lookup"},
		{From: "rule:3", To: "output:x", Kind: "writes"},
		{From: "rule:3", To: "rule:0", Kind: "fills"},
		{From: "lookup:code", To: "lookup:country", Kind: "reverseOf"},
	}
	if !reflect.DeepEqual(graph.Edges, wantEdges) {
		t.Errorf("edges are %+v, want %+v", graph.Edges, wantEdges)
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"-table", table, "-graph", "mermaid"}, &stdout, &stderr); code != 0 {
		t.Fatalf("mermaid exit is %d, want 0: %s", code, stderr.String())
	}
	mermaid := stdout.String()
	for _, want := range []string{
		"flowchart LR\n",
		"n0([\"a\"])\n",
		"-->|reads| ",
		"-->|lookup| ",
		"-->|reverseOf| ",
		"-->|fills| ",
	} {
		if !strings.Contains(mermaid, want) {
			t.Errorf("mermaid is missing %q:\n%s", want, mermaid)
		}
	}
	if !strings.HasSuffix(mermaid, "\n") {
		t.Errorf("mermaid is %q, want a trailing newline", mermaid)
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"-table", table, "-graph", "dot"}, &stdout, &stderr); code != 0 {
		t.Fatalf("dot exit is %d, want 0: %s", code, stderr.String())
	}
	dot := stdout.String()
	for _, want := range []string{
		"digraph mapping {\n",
		"rankdir=LR;\n",
		"shape=diamond];\n",
		"[label=\"reverseOf\"];\n",
	} {
		if !strings.Contains(dot, want) {
			t.Errorf("dot is missing %q:\n%s", want, dot)
		}
	}

	out := filepath.Join(dir, "graph.json")
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"-table", table, "-graph", "json", "-out", out}, &stdout, &stderr); code != 0 {
		t.Fatalf("graph out exit is %d, want 0: %s", code, stderr.String())
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout is %q, want empty", stdout.String())
	}
	written, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("reading the graph file: %v", err)
	}
	if !json.Valid(written) || !strings.Contains(string(written), `"reverseOf"`) {
		t.Errorf("graph file is %q", written)
	}
}

// TestGraphUsageAndErrors: graph flags reject conflicting, incomplete or
// unknown formats with exit 2, unreadable files exit 2, and a rejected or
// malformed table exits 1.
func TestGraphUsageAndErrors(t *testing.T) {
	dir := t.TempDir()
	good := writeFile(t, dir, "good.json", `{"rules": [{"from": "a", "to": "b"}]}`)
	other := writeFile(t, dir, "other.json", `{"rules": [{"from": "a", "to": "c"}]}`)
	fragments := writeFile(t, dir, "fragments.json", `[{"rules": [{"from": "a", "to": "b"}]}]`)
	input := writeFile(t, dir, "input.json", `{"a": 1}`)
	fixtures := writeFile(t, dir, "fixtures.json", `[{"name": "one", "input": {"a": 1}}]`)
	badTable := writeFile(t, dir, "bad.json", `{"rules": []}`)
	malformed := writeFile(t, dir, "broken.json", `{`)
	absent := filepath.Join(dir, "absent.json")

	tests := []struct {
		name string
		args []string
		code int
	}{
		{"graph without table", []string{"-graph", "json"}, 2},
		{"graph without value", []string{"-table", good, "-graph"}, 2},
		{"graph with unknown format", []string{"-table", good, "-graph", "svg"}, 2},
		{"graph with compose", []string{"-compose", fragments, "-graph", "json"}, 2},
		{"graph with table and compose", []string{"-table", good, "-compose", fragments, "-graph", "json"}, 2},
		{"graph with input", []string{"-table", good, "-graph", "json", "-input", input}, 2},
		{"graph with hash", []string{"-table", good, "-graph", "json", "-hash"}, 2},
		{"graph with fail on diff", []string{"-table", good, "-graph", "json", "-fail-on-diff"}, 2},
		{"graph with text", []string{"-table", good, "-graph", "json", "-text"}, 2},
		{"graph with fixtures", []string{"-table", good, "-graph", "json", "-fixtures", fixtures}, 2},
		{"graph with explain", []string{"-table", good, "-graph", "json", "-explain"}, 2},
		{"graph with witness", []string{"-table", good, "-graph", "json", "-witness"}, 2},
		{"graph with diff", []string{"-before", good, "-after", other, "-graph", "json"}, 2},
		{"graph with extra argument", []string{"-table", good, "-graph", "json", "extra"}, 2},
		{"unreadable graph table", []string{"-table", absent, "-graph", "json"}, 2},
		{"rejected graph table", []string{"-table", badTable, "-graph", "json"}, 1},
		{"malformed graph table", []string{"-table", malformed, "-graph", "mermaid"}, 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(test.args, &stdout, &stderr); code != test.code {
				t.Errorf("exit is %d, want %d: %s", code, test.code, stderr.String())
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout is %q, want empty", stdout.String())
			}
		})
	}

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-table", good, "-graph", "svg"}, &stdout, &stderr); code != 2 {
		t.Fatalf("bad format exit is %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "-graph must be json, mermaid or dot") {
		t.Errorf("bad format stderr is %q", stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"-table", badTable, "-graph", "dot"}, &stdout, &stderr); code != 1 {
		t.Fatalf("rejected table exit is %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "goltmap: mapping:") {
		t.Errorf("rejected table stderr is %q, want a mapping error", stderr.String())
	}
}

// TestErrorFormat: -error-format json writes one compact JSON object to
// stderr with a stable code and the location of the problem, so an editor can
// highlight it, while text output stays the "goltmap: message" line. Invalid
// formats are usage errors.
func TestErrorFormat(t *testing.T) {
	dir := t.TempDir()
	unknownFn := writeFile(t, dir, "unknown-fn.json", `{"rules": [{"to": "b", "fn": "nope", "from": "a"}]}`)
	conflict := writeFile(t, dir, "conflict.json", `{"rules": [{"from": "a", "to": "x"}, {"from": "b", "to": "x"}]}`)
	valid := writeFile(t, dir, "valid.json", `{"rules": [{"from": "a", "to": "b"}]}`)
	malformed := writeFile(t, dir, "broken.json", `{`)
	duplicateFixtures := writeFile(t, dir, "duplicates.json",
		`[{"name": "one", "input": {}}, {"name": "one", "input": {}}]`)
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
		if code := run([]string{"-table", unknownFn, "-error-format", "json"}, &stdout, &stderr); code != 1 {
			t.Fatalf("exit is %d, want 1: %s", code, stderr.String())
		}
		if stdout.Len() != 0 {
			t.Errorf("stdout is %q, want empty", stdout.String())
		}
		detail := decodeError(t, stderr.String())
		if detail.Code != mapping.CodeInvalidRule || detail.Rule == nil || *detail.Rule != 0 || detail.Path != "$.rules[0].fn" {
			t.Errorf("detail is %+v, want invalid-rule rule 0 at $.rules[0].fn", detail)
		}
		if !strings.Contains(detail.Message, `unknown function "nope"`) {
			t.Errorf("message is %q, want the unknown function text", detail.Message)
		}
	})

	t.Run("structured fixture error", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-table", valid, "-fixtures", duplicateFixtures, "-error-format=json"}, &stdout, &stderr); code != 1 {
			t.Fatalf("exit is %d, want 1: %s", code, stderr.String())
		}
		detail := decodeError(t, stderr.String())
		if detail.Code != mapping.CodeInvalidFixture || detail.Fixture != "one" {
			t.Errorf("detail is %+v, want invalid-fixture for fixture one", detail)
		}
	})

	t.Run("diff names the table side", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-before", conflict, "-after", valid, "-error-format", "json"}, &stdout, &stderr); code != 1 {
			t.Fatalf("exit is %d, want 1: %s", code, stderr.String())
		}
		detail := decodeError(t, stderr.String())
		if detail.Code != mapping.CodeRuleConflict || detail.Rule == nil || *detail.Rule != 1 || detail.Path != "$.rules[1]" {
			t.Errorf("detail is %+v, want rule-conflict rule 1 at $.rules[1]", detail)
		}
		if !strings.HasSuffix(detail.Message, " (in before table)") {
			t.Errorf("message is %q, want the before table suffix", detail.Message)
		}
	})

	t.Run("decode error", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-table", malformed, "-error-format", "json"}, &stdout, &stderr); code != 1 {
			t.Fatalf("exit is %d, want 1: %s", code, stderr.String())
		}
		detail := decodeError(t, stderr.String())
		if detail.Code != mapping.CodeDecode || detail.Rule != nil || detail.Path != "" {
			t.Errorf("detail is %+v, want decode-error", detail)
		}
	})

	t.Run("io error falls back", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-table", missing, "-error-format", "json"}, &stdout, &stderr); code != 2 {
			t.Fatalf("exit is %d, want 2: %s", code, stderr.String())
		}
		detail := decodeError(t, stderr.String())
		if detail.Code != errorreport.CodeIO || detail.Message == "" {
			t.Errorf("detail is %+v, want io-error", detail)
		}
	})

	t.Run("usage error", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-error-format", "json"}, &stdout, &stderr); code != 2 {
			t.Fatalf("exit is %d, want 2: %s", code, stderr.String())
		}
		detail := decodeError(t, stderr.String())
		if detail.Code != errorreport.CodeUsage || !strings.Contains(detail.Message, "give exactly one of -table and -compose") {
			t.Errorf("detail is %+v, want usage error", detail)
		}
	})

	t.Run("unknown flag in json mode", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-table", valid, "-bogus", "-error-format=json"}, &stdout, &stderr); code != 2 {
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
			!strings.Contains(stderr.String(), "Usage of goltmap:") {
			t.Errorf("stderr is %q, want the flag error and usage", stderr.String())
		}
	})

	t.Run("invalid format is a usage error", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-table", valid, "-error-format", "xml"}, &stdout, &stderr); code != 2 {
			t.Fatalf("exit is %d, want 2: %s", code, stderr.String())
		}
		if got, want := stderr.String(), "goltmap: -error-format must be text or json\n"; got != want {
			t.Errorf("stderr is %q, want %q", got, want)
		}
	})

	t.Run("text output is unchanged", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-table", unknownFn, "-error-format", "text"}, &stdout, &stderr); code != 1 {
			t.Fatalf("exit is %d, want 1: %s", code, stderr.String())
		}
		if got, want := stderr.String(), "goltmap: mapping: rule 0: unknown function \"nope\"\n"; got != want {
			t.Errorf("stderr is %q, want %q", got, want)
		}
	})

	t.Run("json format does not change success", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-table", valid, "-error-format", "json"}, &stdout, &stderr); code != 0 {
			t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
		}
		if stderr.Len() != 0 {
			t.Errorf("stderr is %q, want empty", stderr.String())
		}
		checkDocument(t, `[{"operation": "shift", "spec": {"a": "b"}}]`, decodeDocument(t, stdout.Bytes()))
	})
}

// TestVersionFlag: -version prints the command name and build version to
// stdout and exits 0 without requiring a table or input, even when another
// argument would fail flag parsing.
func TestVersionFlag(t *testing.T) {
	for _, args := range [][]string{{"-version"}, {"--version"}, {"-bogus", "-version"}} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 0 {
			t.Fatalf("%q exit is %d, want 0: %s", args, code, stderr.String())
		}
		want := "goltmap " + buildinfo.String() + "\n"
		if stdout.String() != want {
			t.Errorf("%q stdout is %q, want %q", args, stdout.String(), want)
		}
		if stderr.Len() != 0 {
			t.Errorf("%q stderr is %q, want empty", args, stderr.String())
		}
	}
}
