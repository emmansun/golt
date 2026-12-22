package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/errorreport"
	"github.com/emmansun/golt/verify"
)

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
	return path
}

type reportResult struct {
	Name        string          `json:"name"`
	Status      string          `json:"status"`
	Output      json.RawMessage `json:"output"`
	Differences []struct {
		Path   string `json:"path"`
		Kind   string `json:"kind"`
		Before string `json:"before"`
		After  string `json:"after"`
	} `json:"differences"`
	Error *struct {
		Side    string `json:"side"`
		Phase   string `json:"phase"`
		Message string `json:"message"`
	} `json:"error"`
	Errors []struct {
		Side    string `json:"side"`
		Phase   string `json:"phase"`
		Message string `json:"message"`
	} `json:"errors"`
	Trace *struct {
		Before *struct {
			Steps  int `json:"steps"`
			Writes int `json:"writes"`
		} `json:"before"`
		After *struct {
			Steps  int `json:"steps"`
			Writes int `json:"writes"`
		} `json:"after"`
	} `json:"trace"`
}

type comparisonReport struct {
	SchemaVersion int            `json:"schemaVersion"`
	Gate          string         `json:"gate"`
	BeforeHash    string         `json:"beforeHash"`
	AfterHash     string         `json:"afterHash"`
	FixturesHash  string         `json:"fixturesHash"`
	Fixtures      int            `json:"fixtures"`
	Results       []reportResult `json:"results"`
}

func decodeReport(t *testing.T, data []byte) comparisonReport {
	t.Helper()
	var report comparisonReport
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("decoding report %s: %v", data, err)
	}
	return report
}

func TestVerifyMismatchReport(t *testing.T) {
	dir := t.TempDir()
	before := writeFile(t, dir, "before.json", `[{"operation":"shift","spec":{"a":"a","b":"b"}}]`)
	after := writeFile(t, dir, "after.json", `[{"operation":"shift","spec":{"b":"b","a":"a"}}]`)
	fixtures := writeFile(t, dir, "fixtures.json", `[
		{"name": "zeta", "input": {"a": 1, "b": 2}},
		{"name": "alpha", "input": {"a": 3, "b": 4}}
	]`)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-before", before, "-after", after, "-fixtures", fixtures}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
	}
	report := decodeReport(t, stdout.Bytes())
	if report.SchemaVersion != 1 || report.Gate != "mismatch" || report.Fixtures != 2 {
		t.Fatalf("report is %+v, want version 1 mismatch with two fixtures", report)
	}
	if len(report.BeforeHash) != 64 || len(report.AfterHash) != 64 || len(report.FixturesHash) != 64 {
		t.Errorf("hashes are %q, %q, %q, want three SHA-256 hex strings", report.BeforeHash, report.AfterHash, report.FixturesHash)
	}
	if len(report.Results) != 2 || report.Results[0].Name != "alpha" || report.Results[1].Name != "zeta" {
		t.Fatalf("results are %+v, want alpha then zeta", report.Results)
	}
	result := report.Results[0]
	if result.Status != "different" || len(result.Differences) != 1 {
		t.Fatalf("result is %+v, want different with one difference", result)
	}
	difference := result.Differences[0]
	if difference.Path != "$" || difference.Kind != "order" || difference.Before != `["a","b"]` || difference.After != `["b","a"]` {
		t.Errorf("difference is %+v, want order at $", difference)
	}
	if result.Trace == nil || result.Trace.Before == nil || result.Trace.After == nil ||
		result.Trace.Before.Steps != 1 || result.Trace.Before.Writes != 2 {
		t.Errorf("trace is %+v, want one step with two writes per side", result.Trace)
	}

	var failingOut, failingErr bytes.Buffer
	if code := run([]string{"-before", before, "-after", after, "-fixtures", fixtures, "-fail-on-mismatch"}, &failingOut, &failingErr); code != 1 {
		t.Fatalf("-fail-on-mismatch exit is %d, want 1", code)
	}
	if failingOut.Len() == 0 {
		t.Error("-fail-on-mismatch did not write the report before exiting")
	}

	var textOut, textErr bytes.Buffer
	if code := run([]string{"-before", before, "-after", after, "-fixtures", fixtures, "-text"}, &textOut, &textErr); code != 0 {
		t.Fatalf("-text exit is %d, want 0: %s", code, textErr.String())
	}
	wantText := "gate: mismatch\n" +
		"fixtures: 2\n" +
		"  different \"alpha\"\n" +
		"    $: order before [\"a\",\"b\"] after [\"b\",\"a\"]\n" +
		"  different \"zeta\"\n" +
		"    $: order before [\"a\",\"b\"] after [\"b\",\"a\"]\n"
	if textOut.String() != wantText {
		t.Errorf("text output is:\n%s\nwant:\n%s", textOut.String(), wantText)
	}
}

func TestVerifyVerifiedSpecAgainstTable(t *testing.T) {
	dir := t.TempDir()
	spec := writeFile(t, dir, "spec.json", `[{"operation":"shift","spec":{"a":"b"}}]`)
	table := writeFile(t, dir, "table.json", `{"rules":[{"from":"a","to":"b"}]}`)
	fixturesDir := filepath.Join(dir, "fixtures")
	if err := os.Mkdir(fixturesDir, 0o700); err != nil {
		t.Fatalf("creating fixture directory: %v", err)
	}
	writeFile(t, fixturesDir, "one.json", `{"a": 2.0}`)
	writeFile(t, fixturesDir, "two.json", `{"a": 5}`)
	writeFile(t, fixturesDir, "notes.txt", `ignored`)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-before", spec, "-after", table, "-fixtures", fixturesDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
	}
	report := decodeReport(t, stdout.Bytes())
	if report.Gate != "verified" || report.Fixtures != 2 {
		t.Fatalf("report is %+v, want verified with two fixtures", report)
	}
	if report.Results[0].Name != "one" || report.Results[1].Name != "two" {
		t.Fatalf("results are %+v, want one then two", report.Results)
	}
	if report.Results[0].Status != "equal" || report.Results[1].Status != "equal" {
		t.Fatalf("results are %+v, want equal", report.Results)
	}
	decoded, err := golt.Decode(report.Results[0].Output)
	if err != nil {
		t.Fatalf("decoding result output %s: %v", report.Results[0].Output, err)
	}
	object, ok := decoded.(*golt.Object)
	if !ok {
		t.Fatalf("output is %T, want an object", decoded)
	}
	member, present := object.Get("b")
	if !present {
		t.Fatalf("output %s has no member b", report.Results[0].Output)
	}
	if literal, ok := member.(json.Number); !ok || string(literal) != "2.0" {
		t.Errorf("output member b is %#v, want the number literal 2.0", member)
	}
}

func TestVerifyUnverifiedWithoutFixtures(t *testing.T) {
	dir := t.TempDir()
	spec := writeFile(t, dir, "spec.json", `[{"operation":"shift","spec":{"a":"b"}}]`)
	table := writeFile(t, dir, "table.json", `{"rules":[{"from":"a","to":"b"}]}`)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-before", spec, "-after", table}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
	}
	report := decodeReport(t, stdout.Bytes())
	if report.Gate != "unverified" || report.Fixtures != 0 || report.Results == nil || len(report.Results) != 0 {
		t.Errorf("report is %+v, want unverified with no fixtures", report)
	}

	var failingOut, failingErr bytes.Buffer
	if code := run([]string{"-before", spec, "-after", table, "-fail-on-mismatch"}, &failingOut, &failingErr); code != 1 {
		t.Fatalf("-fail-on-mismatch exit is %d, want 1", code)
	}
}

func TestVerifyOutWritesFile(t *testing.T) {
	dir := t.TempDir()
	spec := writeFile(t, dir, "spec.json", `[{"operation":"shift","spec":{"a":"b"}}]`)
	out := filepath.Join(dir, "report.json")
	textOut := filepath.Join(dir, "report.txt")

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-before", spec, "-after", spec, "-out", out}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout is %q, want empty", stdout.String())
	}
	written, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("reading report file: %v", err)
	}
	if report := decodeReport(t, written); report.Gate != "unverified" {
		t.Errorf("written gate is %q, want unverified", report.Gate)
	}

	var textStdout, textStderr bytes.Buffer
	if code := run([]string{"-before", spec, "-after", spec, "-text", "-out", textOut}, &textStdout, &textStderr); code != 0 {
		t.Fatalf("-text -out exit is %d, want 0: %s", code, textStderr.String())
	}
	if textStdout.Len() != 0 {
		t.Errorf("text stdout is %q, want empty", textStdout.String())
	}
	written, err = os.ReadFile(textOut)
	if err != nil {
		t.Fatalf("reading text report file: %v", err)
	}
	if got := string(written); got != "gate: unverified\nfixtures: 0\n" {
		t.Errorf("text report is %q, want gate unverified with no fixtures", got)
	}
}

func TestVerifyExitCodes(t *testing.T) {
	dir := t.TempDir()
	good := writeFile(t, dir, "good.json", `[{"operation":"shift","spec":{"a":"b"}}]`)
	badSpec := writeFile(t, dir, "bad-spec.json", `[{"operation":"nope","spec":{}}]`)
	badTable := writeFile(t, dir, "bad-table.json", `{"rules":[]}`)
	malformed := writeFile(t, dir, "malformed.json", `[`)
	badFixtures := writeFile(t, dir, "fixtures.json", `[{"name":"a"}]`)
	badFixtureDir := filepath.Join(dir, "bad-fixtures")
	if err := os.Mkdir(badFixtureDir, 0o700); err != nil {
		t.Fatalf("creating fixture directory: %v", err)
	}
	writeFile(t, badFixtureDir, "broken.json", `{`)

	tests := []struct {
		name string
		args []string
		code int
	}{
		{"no flags", nil, 2},
		{"missing after", []string{"-before", good}, 2},
		{"missing before", []string{"-after", good}, 2},
		{"unknown flag", []string{"-before", good, "-after", good, "-bogus"}, 2},
		{"unexpected argument", []string{"-before", good, "-after", good, "extra"}, 2},
		{"invalid error format", []string{"-before", good, "-after", good, "-error-format", "yaml"}, 2},
		{"unreadable before", []string{"-before", filepath.Join(dir, "absent.json"), "-after", good}, 2},
		{"unreadable after", []string{"-before", good, "-after", filepath.Join(dir, "absent.json")}, 2},
		{"unreadable fixtures", []string{"-before", good, "-after", good, "-fixtures", filepath.Join(dir, "absent.json")}, 2},
		{"malformed before", []string{"-before", malformed, "-after", good}, 1},
		{"rejected spec", []string{"-before", badSpec, "-after", good}, 1},
		{"rejected table", []string{"-before", good, "-after", badTable}, 1},
		{"malformed fixture file", []string{"-before", good, "-after", good, "-fixtures", badFixtures}, 1},
		{"malformed fixture directory", []string{"-before", good, "-after", good, "-fixtures", badFixtureDir}, 1},
		{"help", []string{"-h"}, 0},
		{"version", []string{"-version"}, 0},
		{"version before unknown flag", []string{"-bogus", "-version"}, 0},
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
	if code := run([]string{"-before", good, "-after", good}, &stdout, &stderr); code != 0 {
		t.Errorf("exit is %d, want 0", code)
	}
	if strings.TrimSpace(stdout.String()) == "" {
		t.Error("stdout is empty, want the report")
	}
}

type optimizeReportResult struct {
	SchemaVersion int `json:"schemaVersion"`
	Proposal      struct {
		SchemaVersion int `json:"schemaVersion"`
		Before        struct {
			Steps        int `json:"steps"`
			CompactBytes int `json:"compactBytes"`
			SourceBytes  int `json:"sourceBytes"`
		} `json:"before"`
		After struct {
			Steps        int `json:"steps"`
			CompactBytes int `json:"compactBytes"`
			SourceBytes  int `json:"sourceBytes"`
		} `json:"after"`
		Passes []struct {
			Name     string `json:"name"`
			Version  int    `json:"version"`
			Status   string `json:"status"`
			Location string `json:"location"`
			Rewrite  string `json:"rewrite"`
			Reason   string `json:"reason"`
		} `json:"passes"`
		Candidate json.RawMessage `json:"candidate"`
	} `json:"proposal"`
	Verification comparisonReport `json:"verification"`
}

func decodeOptimizeReport(t *testing.T, data []byte) optimizeReportResult {
	t.Helper()
	var report optimizeReportResult
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("decoding optimize report %s: %v", data, err)
	}
	return report
}

func TestVerifyOptimizeRewritesAndWritesCandidate(t *testing.T) {
	dir := t.TempDir()
	specText := `[{"operation":"remove","spec":{}},{"operation":"shift","spec":{"a":"b"}}]`
	spec := writeFile(t, dir, "spec.json", specText)
	fixtures := writeFile(t, dir, "fixtures.json", `[{"name":"one","input":{"a":1}},{"name":"two","input":{}}]`)
	candidate := filepath.Join(dir, "candidate.json")

	var stdout, stderr bytes.Buffer
	args := []string{"-optimize", "-spec", spec, "-fixtures", fixtures, "-out", candidate}
	if code := run(args, &stdout, &stderr); code != 0 {
		t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
	}
	report := decodeOptimizeReport(t, stdout.Bytes())
	if report.SchemaVersion != 1 || report.Proposal.SchemaVersion != 1 {
		t.Fatalf("schema versions are %d and %d, want 1", report.SchemaVersion, report.Proposal.SchemaVersion)
	}
	if report.Proposal.Before.Steps != 2 || report.Proposal.After.Steps != 1 || report.Proposal.Before.SourceBytes != len(specText) {
		t.Fatalf("stats are %+v -> %+v", report.Proposal.Before, report.Proposal.After)
	}
	if len(report.Proposal.Passes) == 0 || report.Proposal.Passes[0].Name != "empty-step" || report.Proposal.Passes[0].Status != "applied" {
		t.Fatalf("passes are %+v", report.Proposal.Passes)
	}
	if len(report.Proposal.Candidate) == 0 {
		t.Fatal("candidate is missing from the report")
	}
	if report.Verification.Gate != "verified" || report.Verification.Fixtures != 2 {
		t.Fatalf("verification is %+v, want verified on two fixtures", report.Verification)
	}
	written, err := os.ReadFile(candidate)
	if err != nil {
		t.Fatalf("reading candidate: %v", err)
	}
	decoded, err := golt.Decode(written)
	if err != nil {
		t.Fatalf("decoding candidate %s: %v", written, err)
	}
	steps := decoded.(*golt.Array)
	if steps.Len() != 1 {
		t.Fatalf("candidate has %d steps, want 1", steps.Len())
	}
	original, err := os.ReadFile(spec)
	if err != nil {
		t.Fatalf("reading input spec: %v", err)
	}
	if string(original) != specText {
		t.Fatalf("input spec changed to %q", original)
	}

	var textOut, textErr bytes.Buffer
	if code := run([]string{"-optimize", "-spec", spec, "-fixtures", fixtures, "-text"}, &textOut, &textErr); code != 0 {
		t.Fatalf("-text exit is %d, want 0: %s", code, textErr.String())
	}
	text := textOut.String()
	for _, needle := range []string{"steps: 2 -> 1\n", "empty-step v1 applied $[0]", "candidate: proposed\n", "gate: verified\nfixtures: 2\n"} {
		if !strings.Contains(text, needle) {
			t.Errorf("text output does not contain %q:\n%s", needle, text)
		}
	}
}

func TestVerifyOptimizeWithoutFixtures(t *testing.T) {
	dir := t.TempDir()
	spec := writeFile(t, dir, "spec.json", `[{"operation":"remove","spec":{}},{"operation":"shift","spec":{"a":"b"}}]`)
	fixtures := writeFile(t, dir, "fixtures.json", `[{"name":"one","input":{"a":1}}]`)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-optimize", "-spec", spec}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
	}
	report := decodeOptimizeReport(t, stdout.Bytes())
	if report.Verification.Gate != "unverified" || report.Verification.Fixtures != 0 {
		t.Fatalf("verification is %+v, want unverified with no fixtures", report.Verification)
	}

	var failingOut, failingErr bytes.Buffer
	if code := run([]string{"-optimize", "-spec", spec, "-fail-on-unverified"}, &failingOut, &failingErr); code != 1 {
		t.Fatalf("-fail-on-unverified exit is %d, want 1", code)
	}
	if failingOut.Len() == 0 {
		t.Error("-fail-on-unverified did not write the report before exiting")
	}
	if report := decodeOptimizeReport(t, failingOut.Bytes()); report.Verification.Gate != "unverified" {
		t.Fatalf("failing report verification is %+v", report.Verification)
	}

	var verifiedOut, verifiedErr bytes.Buffer
	if code := run([]string{"-optimize", "-spec", spec, "-fixtures", fixtures, "-fail-on-unverified"}, &verifiedOut, &verifiedErr); code != 0 {
		t.Fatalf("verified run exit is %d, want 0: %s", code, verifiedErr.String())
	}
}

func TestVerifyOptimizeNoCandidate(t *testing.T) {
	dir := t.TempDir()
	specText := `[{"operation":"shift","spec":{"a":"b"}}]`
	spec := writeFile(t, dir, "spec.json", specText)
	out := filepath.Join(dir, "candidate.json")

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-optimize", "-spec", spec, "-out", out, "-error-format", "json"}, &stdout, &stderr); code != 1 {
		t.Fatalf("exit is %d, want 1: %s", code, stderr.String())
	}
	report := decodeOptimizeReport(t, stdout.Bytes())
	if len(report.Proposal.Candidate) != 0 {
		t.Fatalf("candidate should be omitted: %s", report.Proposal.Candidate)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("-out wrote a file without a candidate: %v", err)
	}
	var payload struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(stderr.Bytes(), &payload); err != nil {
		t.Fatalf("stderr %q is not one JSON object: %v", stderr.String(), err)
	}
	if payload.Error.Code != "no-candidate" {
		t.Errorf("error code is %q, want no-candidate", payload.Error.Code)
	}

	var okOut, okErr bytes.Buffer
	if code := run([]string{"-optimize", "-spec", spec}, &okOut, &okErr); code != 0 {
		t.Fatalf("without -out exit is %d, want 0: %s", code, okErr.String())
	}
}

func TestVerifyOptimizeErrors(t *testing.T) {
	dir := t.TempDir()
	specText := `[{"operation":"remove","spec":{}},{"operation":"shift","spec":{"a":"b"}}]`
	spec := writeFile(t, dir, "spec.json", specText)
	badSpec := writeFile(t, dir, "bad-spec.json", `[{"operation":"nope","spec":{}}]`)
	malformed := writeFile(t, dir, "malformed.json", `[`)
	badFixtures := writeFile(t, dir, "bad-fixtures.json", `[{"name":"a"}]`)

	tests := []struct {
		name string
		args []string
		code int
	}{
		{"optimize without spec", []string{"-optimize"}, 2},
		{"spec without optimize", []string{"-spec", spec, "-before", spec, "-after", spec}, 2},
		{"optimize with before", []string{"-optimize", "-spec", spec, "-before", spec}, 2},
		{"optimize with after", []string{"-optimize", "-spec", spec, "-after", spec}, 2},
		{"optimize with fail-on-mismatch", []string{"-optimize", "-spec", spec, "-fail-on-mismatch"}, 2},
		{"fail-on-unverified without optimize", []string{"-before", spec, "-after", spec, "-fail-on-unverified"}, 2},
		{"optimize unexpected argument", []string{"-optimize", "-spec", spec, "extra"}, 2},
		{"optimize out names input", []string{"-optimize", "-spec", spec, "-out", spec}, 2},
		{"optimize unreadable spec", []string{"-optimize", "-spec", filepath.Join(dir, "absent.json")}, 2},
		{"optimize rejected spec", []string{"-optimize", "-spec", badSpec}, 1},
		{"optimize malformed spec", []string{"-optimize", "-spec", malformed}, 1},
		{"optimize malformed fixtures", []string{"-optimize", "-spec", spec, "-fixtures", badFixtures}, 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(test.args, &stdout, &stderr); code != test.code {
				t.Errorf("exit is %d, want %d: %s", code, test.code, stderr.String())
			}
		})
	}
	original, err := os.ReadFile(spec)
	if err != nil {
		t.Fatalf("reading input spec: %v", err)
	}
	if string(original) != specText {
		t.Fatalf("-out naming the input changed it to %q", original)
	}

	codeTests := []struct {
		name string
		args []string
		want string
	}{
		{"rejected spec", []string{"-optimize", "-spec", badSpec, "-error-format", "json"}, "invalid-spec"},
		{"malformed spec", []string{"-optimize", "-spec", malformed, "-error-format", "json"}, "decode-error"},
		{"out names input", []string{"-optimize", "-spec", spec, "-out", spec, "-error-format", "json"}, "usage"},
		{"missing spec flag", []string{"-optimize", "-error-format", "json"}, "usage"},
	}
	for _, test := range codeTests {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			run(test.args, &stdout, &stderr)
			var payload struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			if err := json.Unmarshal(stderr.Bytes(), &payload); err != nil {
				t.Fatalf("stderr %q is not one JSON object: %v", stderr.String(), err)
			}
			if payload.Error.Code != test.want {
				t.Errorf("error code is %q, want %q: %s", payload.Error.Code, test.want, stderr.String())
			}
		})
	}
}

type liftReportResult struct {
	SchemaVersion int `json:"schemaVersion"`
	Proposal      struct {
		SchemaVersion int  `json:"schemaVersion"`
		Liftable      bool `json:"liftable"`
		Steps         []struct {
			Step        int    `json:"step"`
			Operation   string `json:"operation"`
			Status      string `json:"status"`
			Rules       int    `json:"rules"`
			MappedRules int    `json:"mappedRules"`
		} `json:"steps"`
		Rejections []struct {
			Step      int    `json:"step"`
			Operation string `json:"operation"`
			Path      string `json:"path"`
			Code      string `json:"code"`
			Reason    string `json:"reason"`
		} `json:"rejections"`
		Candidate json.RawMessage `json:"candidate"`
		Metadata  struct {
			Recoverable   []string `json:"recoverable"`
			Unrecoverable []string `json:"unrecoverable"`
		} `json:"metadata"`
		AdoptionBlock *struct {
			Code   string `json:"code"`
			Reason string `json:"reason"`
		} `json:"adoptionBlock"`
	} `json:"proposal"`
	Verification comparisonReport `json:"verification"`
}

func decodeLiftReport(t *testing.T, data []byte) liftReportResult {
	t.Helper()
	var report liftReportResult
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("decoding lift report %s: %v", data, err)
	}
	return report
}

func TestVerifyLiftWritesCandidateAndVerifies(t *testing.T) {
	dir := t.TempDir()
	specText := `[{"operation":"shift","spec":{"a":"b"}}]`
	spec := writeFile(t, dir, "spec.json", specText)
	fixtures := writeFile(t, dir, "fixtures.json", `[{"name":"one","input":{"a":1}}]`)
	candidate := filepath.Join(dir, "table.json")

	var stdout, stderr bytes.Buffer
	args := []string{"-lift", "-spec", spec, "-fixtures", fixtures, "-out", candidate}
	if code := run(args, &stdout, &stderr); code != 0 {
		t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
	}
	report := decodeLiftReport(t, stdout.Bytes())
	if report.SchemaVersion != 1 || report.Proposal.SchemaVersion != 1 {
		t.Fatalf("schema versions are %d and %d, want 1", report.SchemaVersion, report.Proposal.SchemaVersion)
	}
	if !report.Proposal.Liftable {
		t.Fatalf("proposal is not liftable: %+v", report.Proposal)
	}
	if len(report.Proposal.Candidate) == 0 {
		t.Fatal("candidate is missing from the report")
	}
	if len(report.Proposal.Rejections) != 0 {
		t.Fatalf("liftable proposal carries rejections: %+v", report.Proposal.Rejections)
	}
	if len(report.Proposal.Metadata.Recoverable) == 0 || len(report.Proposal.Metadata.Unrecoverable) == 0 {
		t.Fatalf("metadata lists are incomplete: %+v", report.Proposal.Metadata)
	}
	if report.Verification.Gate != "verified" || report.Verification.Fixtures != 1 {
		t.Fatalf("verification is %+v, want verified on one fixture", report.Verification)
	}
	written, err := os.ReadFile(candidate)
	if err != nil {
		t.Fatalf("reading candidate: %v", err)
	}
	decoded, err := golt.Decode(written)
	if err != nil {
		t.Fatalf("decoding candidate %s: %v", written, err)
	}
	table, ok := decoded.(*golt.Object)
	if !ok {
		t.Fatalf("candidate is %T, want a table object", decoded)
	}
	if _, present := table.Get("rules"); !present {
		t.Fatalf("candidate table has no rules: %s", written)
	}
	original, err := os.ReadFile(spec)
	if err != nil {
		t.Fatalf("reading input spec: %v", err)
	}
	if string(original) != specText {
		t.Fatalf("input spec changed to %q", original)
	}

	var textOut, textErr bytes.Buffer
	if code := run([]string{"-lift", "-spec", spec, "-fixtures", fixtures, "-text"}, &textOut, &textErr); code != 0 {
		t.Fatalf("-text exit is %d, want 0: %s", code, textErr.String())
	}
	text := textOut.String()
	for _, needle := range []string{"liftable: true\n", "candidate: table\n", "gate: verified\nfixtures: 1\n"} {
		if !strings.Contains(text, needle) {
			t.Errorf("text output does not contain %q:\n%s", needle, text)
		}
	}
}

func TestVerifyLiftUnverifiedWithoutFixtures(t *testing.T) {
	dir := t.TempDir()
	spec := writeFile(t, dir, "spec.json", `[{"operation":"shift","spec":{"a":"b"}}]`)
	fixtures := writeFile(t, dir, "fixtures.json", `[{"name":"one","input":{"a":1}}]`)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-lift", "-spec", spec}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
	}
	report := decodeLiftReport(t, stdout.Bytes())
	if !report.Proposal.Liftable {
		t.Fatalf("proposal is not liftable: %+v", report.Proposal)
	}
	if report.Verification.Gate != "unverified" || report.Verification.Fixtures != 0 {
		t.Fatalf("verification is %+v, want unverified with no fixtures", report.Verification)
	}

	var failingOut, failingErr bytes.Buffer
	if code := run([]string{"-lift", "-spec", spec, "-fail-on-unverified"}, &failingOut, &failingErr); code != 1 {
		t.Fatalf("-fail-on-unverified exit is %d, want 1", code)
	}
	if failingOut.Len() == 0 {
		t.Error("-fail-on-unverified did not write the report before exiting")
	}
	if report := decodeLiftReport(t, failingOut.Bytes()); report.Verification.Gate != "unverified" {
		t.Fatalf("failing report verification is %+v", report.Verification)
	}

	var verifiedOut, verifiedErr bytes.Buffer
	if code := run([]string{"-lift", "-spec", spec, "-fixtures", fixtures, "-fail-on-unverified"}, &verifiedOut, &verifiedErr); code != 0 {
		t.Fatalf("verified run exit is %d, want 0: %s", code, verifiedErr.String())
	}
}

func TestVerifyLiftRejectsNonLiftableSpec(t *testing.T) {
	dir := t.TempDir()
	specText := `[{"operation":"shift","spec":{"a":"b"}},{"operation":"remove","spec":{"b":""}}]`
	spec := writeFile(t, dir, "spec.json", specText)
	fixtures := writeFile(t, dir, "fixtures.json", `[{"name":"one","input":{"a":1}}]`)
	out := filepath.Join(dir, "table.json")

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-lift", "-spec", spec, "-fixtures", fixtures}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
	}
	report := decodeLiftReport(t, stdout.Bytes())
	if report.Proposal.Liftable {
		t.Fatalf("proposal unexpectedly liftable: %+v", report.Proposal)
	}
	if len(report.Proposal.Candidate) != 0 {
		t.Fatalf("non-liftable proposal carries a candidate: %s", report.Proposal.Candidate)
	}
	if len(report.Proposal.Rejections) == 0 || report.Proposal.Rejections[0].Code != "remove-step" {
		t.Fatalf("rejections are %+v, want remove-step", report.Proposal.Rejections)
	}
	if report.Verification.Gate != "unverified" {
		t.Fatalf("verification is %+v, want unverified without a candidate", report.Verification)
	}

	var failingOut, failingErr bytes.Buffer
	if code := run([]string{"-lift", "-spec", spec, "-fixtures", fixtures, "-out", out, "-error-format", "json", "-fail-on-unverified"}, &failingOut, &failingErr); code != 1 {
		t.Fatalf("-out exit is %d, want 1", code)
	}
	if failingOut.Len() == 0 {
		t.Error("the report was not written before exiting")
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("-out wrote a file without a candidate: %v", err)
	}
	var payload struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(failingErr.Bytes(), &payload); err != nil {
		t.Fatalf("stderr %q is not one JSON object: %v", failingErr.String(), err)
	}
	if payload.Error.Code != "no-candidate" {
		t.Errorf("error code is %q, want no-candidate", payload.Error.Code)
	}

	original, err := os.ReadFile(spec)
	if err != nil {
		t.Fatalf("reading input spec: %v", err)
	}
	if string(original) != specText {
		t.Fatalf("input spec changed to %q", original)
	}
}

func TestVerifyLiftErrors(t *testing.T) {
	dir := t.TempDir()
	specText := `[{"operation":"shift","spec":{"a":"b"}}]`
	spec := writeFile(t, dir, "spec.json", specText)
	badSpec := writeFile(t, dir, "bad-spec.json", `[{"operation":"nope","spec":{}}]`)
	malformed := writeFile(t, dir, "malformed.json", `[`)
	badFixtures := writeFile(t, dir, "bad-fixtures.json", `[{"name":"a"}]`)

	tests := []struct {
		name string
		args []string
		code int
	}{
		{"lift without spec", []string{"-lift"}, 2},
		{"lift with optimize", []string{"-lift", "-optimize", "-spec", spec}, 2},
		{"lift with before", []string{"-lift", "-spec", spec, "-before", spec}, 2},
		{"lift with after", []string{"-lift", "-spec", spec, "-after", spec}, 2},
		{"lift with fail-on-mismatch", []string{"-lift", "-spec", spec, "-fail-on-mismatch"}, 2},
		{"lift unexpected argument", []string{"-lift", "-spec", spec, "extra"}, 2},
		{"lift out names input", []string{"-lift", "-spec", spec, "-out", spec}, 2},
		{"lift unreadable spec", []string{"-lift", "-spec", filepath.Join(dir, "absent.json")}, 2},
		{"lift rejected spec", []string{"-lift", "-spec", badSpec}, 1},
		{"lift malformed spec", []string{"-lift", "-spec", malformed}, 1},
		{"lift malformed fixtures", []string{"-lift", "-spec", spec, "-fixtures", badFixtures}, 1},
		{"spec without lift or optimize", []string{"-spec", spec, "-before", spec, "-after", spec}, 2},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(test.args, &stdout, &stderr); code != test.code {
				t.Errorf("exit is %d, want %d: %s", code, test.code, stderr.String())
			}
		})
	}
	original, err := os.ReadFile(spec)
	if err != nil {
		t.Fatalf("reading input spec: %v", err)
	}
	if string(original) != specText {
		t.Fatalf("-out naming the input changed it to %q", original)
	}

	codeTests := []struct {
		name string
		args []string
		want string
	}{
		{"rejected spec", []string{"-lift", "-spec", badSpec, "-error-format", "json"}, "invalid-spec"},
		{"malformed spec", []string{"-lift", "-spec", malformed, "-error-format", "json"}, "decode-error"},
		{"out names input", []string{"-lift", "-spec", spec, "-out", spec, "-error-format", "json"}, "usage"},
		{"missing spec flag", []string{"-lift", "-error-format", "json"}, "usage"},
		{"lift with optimize", []string{"-lift", "-optimize", "-error-format", "json"}, "usage"},
	}
	for _, test := range codeTests {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			run(test.args, &stdout, &stderr)
			var payload struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			if err := json.Unmarshal(stderr.Bytes(), &payload); err != nil {
				t.Fatalf("stderr %q is not one JSON object: %v", stderr.String(), err)
			}
			if payload.Error.Code != test.want {
				t.Errorf("error code is %q, want %q: %s", payload.Error.Code, test.want, stderr.String())
			}
		})
	}
}

func TestVerifyOptimizeOutRequiresVerifiedGate(t *testing.T) {
	dir := t.TempDir()
	spec := writeFile(t, dir, "spec.json", `[{"operation":"remove","spec":{}},{"operation":"shift","spec":{"a":"b"}}]`)
	fixtures := writeFile(t, dir, "fixtures.json", `[{"name":"one","input":{"a":1}}]`)
	out := filepath.Join(dir, "candidate.json")

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-optimize", "-spec", spec, "-out", out, "-error-format", "json"}, &stdout, &stderr); code != 1 {
		t.Fatalf("unverified -out exit is %d, want 1: %s", code, stderr.String())
	}
	report := decodeOptimizeReport(t, stdout.Bytes())
	if len(report.Proposal.Candidate) == 0 {
		t.Fatal("candidate is missing from the report")
	}
	if report.Verification.Gate != "unverified" || report.Verification.Fixtures != 0 {
		t.Fatalf("verification is %+v, want unverified with no fixtures", report.Verification)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("-out wrote a candidate without a verified gate: %v", err)
	}
	var payload struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(stderr.Bytes(), &payload); err != nil {
		t.Fatalf("stderr %q is not one JSON object: %v", stderr.String(), err)
	}
	if payload.Error.Code != "unverified-candidate" {
		t.Errorf("error code is %q, want unverified-candidate", payload.Error.Code)
	}

	var verifiedOut, verifiedErr bytes.Buffer
	if code := run([]string{"-optimize", "-spec", spec, "-fixtures", fixtures, "-out", out}, &verifiedOut, &verifiedErr); code != 0 {
		t.Fatalf("verified -out exit is %d, want 0: %s", code, verifiedErr.String())
	}
	if report := decodeOptimizeReport(t, verifiedOut.Bytes()); report.Verification.Gate != "verified" {
		t.Fatalf("verification is %+v, want verified", report.Verification)
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatalf("-out did not write a verified candidate: %v", err)
	}
}

func TestVerifyLiftOutRequiresVerifiedGate(t *testing.T) {
	dir := t.TempDir()
	spec := writeFile(t, dir, "spec.json", `[{"operation":"shift","spec":{"a":"b"}}]`)
	fixtures := writeFile(t, dir, "fixtures.json", `[{"name":"one","input":{"a":1}}]`)
	out := filepath.Join(dir, "table.json")

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-lift", "-spec", spec, "-out", out, "-error-format", "json"}, &stdout, &stderr); code != 1 {
		t.Fatalf("unverified -out exit is %d, want 1: %s", code, stderr.String())
	}
	report := decodeLiftReport(t, stdout.Bytes())
	if !report.Proposal.Liftable || len(report.Proposal.Candidate) == 0 {
		t.Fatalf("proposal is %+v, want liftable with a candidate", report.Proposal)
	}
	if report.Verification.Gate != "unverified" || report.Verification.Fixtures != 0 {
		t.Fatalf("verification is %+v, want unverified with no fixtures", report.Verification)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("-out wrote a table without a verified gate: %v", err)
	}
	var payload struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(stderr.Bytes(), &payload); err != nil {
		t.Fatalf("stderr %q is not one JSON object: %v", stderr.String(), err)
	}
	if payload.Error.Code != "unverified-candidate" {
		t.Errorf("error code is %q, want unverified-candidate", payload.Error.Code)
	}

	var verifiedOut, verifiedErr bytes.Buffer
	if code := run([]string{"-lift", "-spec", spec, "-fixtures", fixtures, "-out", out}, &verifiedOut, &verifiedErr); code != 0 {
		t.Fatalf("verified -out exit is %d, want 0: %s", code, verifiedErr.String())
	}
	if report := decodeLiftReport(t, verifiedOut.Bytes()); report.Verification.Gate != "verified" {
		t.Fatalf("verification is %+v, want verified", report.Verification)
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatalf("-out did not write a verified table: %v", err)
	}
}

func TestVerifyLiftAdoptionBlockPreventsWrite(t *testing.T) {
	dir := t.TempDir()
	spec := writeFile(t, dir, "spec.json", `[{"operation":"shift","spec":{"status":{"Issued":{"#NEW":"action"}}}}]`)
	matched := writeFile(t, dir, "matched.json", `[{"name":"matched","input":{"status":"Issued"}}]`)
	mismatch := writeFile(t, dir, "mismatch.json", `[{"name":"null","input":{"status":null}}]`)
	out := filepath.Join(dir, "table.json")

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-lift", "-spec", spec, "-fixtures", matched}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
	}
	report := decodeLiftReport(t, stdout.Bytes())
	if !report.Proposal.Liftable || len(report.Proposal.Candidate) == 0 {
		t.Fatalf("proposal is %+v, want liftable with a candidate", report.Proposal)
	}
	if report.Verification.Gate != "verified" {
		t.Fatalf("verification is %+v, want verified on the matched fixture", report.Verification)
	}
	if report.Proposal.AdoptionBlock == nil || report.Proposal.AdoptionBlock.Code != "placeholder-container-seeding" || report.Proposal.AdoptionBlock.Reason == "" {
		t.Fatalf("adoption block is %+v, want placeholder-container-seeding with a reason", report.Proposal.AdoptionBlock)
	}

	var blockedOut, blockedErr bytes.Buffer
	if code := run([]string{"-lift", "-spec", spec, "-fixtures", matched, "-out", out, "-error-format", "json"}, &blockedOut, &blockedErr); code != 1 {
		t.Fatalf("blocked -out exit is %d, want 1: %s", code, blockedErr.String())
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("-out wrote a candidate with an adoption block: %v", err)
	}
	var payload struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(blockedErr.Bytes(), &payload); err != nil {
		t.Fatalf("stderr %q is not one JSON object: %v", blockedErr.String(), err)
	}
	if payload.Error.Code != "blocked-candidate" {
		t.Errorf("error code is %q, want blocked-candidate", payload.Error.Code)
	}

	var mismatchOut, mismatchErr bytes.Buffer
	if code := run([]string{"-lift", "-spec", spec, "-fixtures", mismatch, "-out", out, "-error-format", "json"}, &mismatchOut, &mismatchErr); code != 1 {
		t.Fatalf("mismatch -out exit is %d, want 1: %s", code, mismatchErr.String())
	}
	if report := decodeLiftReport(t, mismatchOut.Bytes()); report.Verification.Gate != "mismatch" {
		t.Fatalf("verification is %+v, want mismatch on the null fixture", report.Verification)
	}
	if err := json.Unmarshal(mismatchErr.Bytes(), &payload); err != nil {
		t.Fatalf("stderr %q is not one JSON object: %v", mismatchErr.String(), err)
	}
	if payload.Error.Code != "unverified-candidate" {
		t.Errorf("mismatch error code is %q, want unverified-candidate", payload.Error.Code)
	}
}

func TestWriteVerifiedCandidateRequiresVerifiedGate(t *testing.T) {
	dir := t.TempDir()
	for _, gate := range []string{verify.GateUnverified, verify.GateMismatch, verify.GateRejected} {
		out := filepath.Join(dir, gate+".json")
		code, err, status := writeVerifiedCandidate(out, []byte(`{"rules":[]}`), gate)
		if code != errorreport.CodeUnverifiedCandidate || status != 1 || err == nil {
			t.Fatalf("gate %q returned code %q status %d err %v, want %s with status 1", gate, code, status, err, errorreport.CodeUnverifiedCandidate)
		}
		if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
			t.Fatalf("gate %q wrote a candidate: %v", gate, statErr)
		}
	}

	out := filepath.Join(dir, "verified.json")
	code, err, status := writeVerifiedCandidate(out, []byte(`{"rules":[]}`), verify.GateVerified)
	if code != "" || err != nil || status != 0 {
		t.Fatalf("verified gate returned code %q status %d err %v, want a clean write", code, status, err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("reading the written candidate: %v", err)
	}
	if string(data) != "{\"rules\":[]}\n" {
		t.Errorf("written candidate is %q, want the bytes plus a newline", data)
	}
}

func TestVerifyErrorFormatJSON(t *testing.T) {
	dir := t.TempDir()
	good := writeFile(t, dir, "good.json", `[{"operation":"shift","spec":{"a":"b"}}]`)
	badTable := writeFile(t, dir, "bad-table.json", `{"rules":[]}`)
	malformed := writeFile(t, dir, "malformed.json", `[`)

	tests := []struct {
		name string
		args []string
		code int
		want string
		msg  string
	}{
		{
			"rejected table",
			[]string{"-before", good, "-after", badTable, "-error-format", "json"},
			1,
			"invalid-table",
			"after program",
		},
		{
			"malformed spec",
			[]string{"-before", malformed, "-after", good, "-error-format", "json"},
			1,
			"decode-error",
			"before",
		},
		{
			"unreadable before",
			[]string{"-before", filepath.Join(dir, "absent.json"), "-after", good, "-error-format", "json"},
			2,
			"io-error",
			"",
		},
		{
			"missing flags",
			[]string{"-error-format", "json"},
			2,
			"usage",
			"-before and -after are required",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(test.args, &stdout, &stderr); code != test.code {
				t.Fatalf("exit is %d, want %d: %s", code, test.code, stderr.String())
			}
			var payload struct {
				Error struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			if err := json.Unmarshal(stderr.Bytes(), &payload); err != nil {
				t.Fatalf("stderr %q is not one JSON object: %v", stderr.String(), err)
			}
			if payload.Error.Code != test.want {
				t.Errorf("error code is %q, want %q: %s", payload.Error.Code, test.want, stderr.String())
			}
			if test.msg != "" && !strings.Contains(payload.Error.Message, test.msg) {
				t.Errorf("error message %q does not contain %q", payload.Error.Message, test.msg)
			}
		})
	}
}
