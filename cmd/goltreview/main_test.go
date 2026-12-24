package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/errorreport"
	"github.com/emmansun/golt/optimize"
	"github.com/emmansun/golt/review"
	"github.com/emmansun/golt/verify"
)

const shiftSpec = `[{"operation":"shift","spec":{"a":"b"}}]`

func writeTestFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
	return path
}

func runReview(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func decodeBundleFile(t *testing.T, path string) (*review.Bundle, []byte) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading bundle %s: %v", path, err)
	}
	if err := review.Validate(data); err != nil {
		t.Fatalf("generated bundle is invalid: %v\n%s", err, data)
	}
	var bundle review.Bundle
	if err := json.Unmarshal(data, &bundle); err != nil {
		t.Fatalf("decoding bundle: %v", err)
	}
	return &bundle, data
}

func decodeErrorPayload(t *testing.T, stderr string) errorreport.Detail {
	t.Helper()
	var payload struct {
		Error errorreport.Detail `json:"error"`
	}
	if err := json.Unmarshal([]byte(stderr), &payload); err != nil {
		t.Fatalf("stderr %q is not one JSON object: %v", stderr, err)
	}
	return payload.Error
}

func TestVersionAndErrorFormat(t *testing.T) {
	code, stdout, stderr := runReview(t, "-version")
	if code != 0 || !strings.HasPrefix(stdout, "goltreview ") || stderr != "" {
		t.Fatalf("-version gave exit %d stdout %q stderr %q", code, stdout, stderr)
	}
	code, stdout, stderr = runReview(t, "-version", "-bogus")
	if code != 0 || !strings.HasPrefix(stdout, "goltreview ") || stderr != "" {
		t.Fatalf("-version with an unknown flag gave exit %d stdout %q stderr %q", code, stdout, stderr)
	}

	code, stdout, stderr = runReview(t, "-error-format", "yaml")
	if code != 2 || stdout != "" || !strings.Contains(stderr, "-error-format must be text or json") {
		t.Fatalf("invalid -error-format gave exit %d stdout %q stderr %q", code, stdout, stderr)
	}

	code, stdout, stderr = runReview(t, "-error-format", "json", "-bogus")
	if code != 2 || stdout != "" {
		t.Fatalf("json flag error gave exit %d stdout %q stderr %q", code, stdout, stderr)
	}
	if detail := decodeErrorPayload(t, stderr); detail.Code != errorreport.CodeUsage {
		t.Errorf("flag error code is %q, want usage", detail.Code)
	}

	code, _, stderr = runReview(t, "-h")
	if code != 0 || stderr == "" {
		t.Errorf("-h gave exit %d stderr %q", code, stderr)
	}

	code, stdout, stderr = runReview(t, "-error-format", "json")
	if code != 2 || stdout != "" {
		t.Fatalf("missing source in json mode gave exit %d stdout %q stderr %q", code, stdout, stderr)
	}
	if detail := decodeErrorPayload(t, stderr); detail.Code != errorreport.CodeUsage || !strings.Contains(detail.Message, "-source is required") {
		t.Errorf("error detail is %+v, want usage for missing -source", detail)
	}
}

func TestGenerateBundleDeterministicAndValid(t *testing.T) {
	dir := t.TempDir()
	source := writeTestFile(t, dir, "source-name.json", shiftSpec)
	input := writeTestFile(t, dir, "input.json", `{"a": 1}`)
	before := writeTestFile(t, dir, "before-name.json", shiftSpec)
	after := writeTestFile(t, dir, "after-name.json", `[{"spec":{"a":"b"},"operation":"shift"}]`)
	fixtures := writeTestFile(t, dir, "fixtures.json", `[{"name":"fixture-secret-label","input":{"a": 1}}]`)
	out := filepath.Join(dir, "bundle.json")
	args := []string{
		"-source", source,
		"-input", input,
		"-before", before,
		"-after", after,
		"-fixtures", fixtures,
		"-bundle-out", out,
	}
	code, stdout, stderr := runReview(t, args...)
	if code != 0 {
		t.Fatalf("exit is %d: %s", code, stderr)
	}
	if stdout != "" {
		t.Errorf("stdout is %q, want empty", stdout)
	}
	bundle, first := decodeBundleFile(t, out)
	if stderr != "bundle: "+bundle.BundleHash+"\n" {
		t.Errorf("stderr is %q, want the bundle hash %s", stderr, bundle.BundleHash)
	}
	if bundle.SchemaVersion != review.SchemaVersion {
		t.Errorf("schemaVersion is %d", bundle.SchemaVersion)
	}
	if bundle.Generator.Command != review.Command || bundle.Generator.Version == "" {
		t.Errorf("generator is %+v", bundle.Generator)
	}
	if bundle.Tools.Goltlint == "" || bundle.Tools.Golttrace == "" || bundle.Tools.Goltverify == "" {
		t.Errorf("tools are %+v", bundle.Tools)
	}
	if bundle.Privacy != (review.Privacy{}) {
		t.Errorf("privacy defaults are %+v", bundle.Privacy)
	}
	if bundle.Source.Kind != review.KindSpec || bundle.Source.Name != "" || bundle.Source.Payload != nil {
		t.Errorf("source is %+v", bundle.Source)
	}
	if len(bundle.Source.Hash) != 64 {
		t.Errorf("source hash is %q", bundle.Source.Hash)
	}
	if bundle.Comparison == nil || bundle.Comparison.Before.Hash != bundle.Source.Hash {
		t.Errorf("comparison is %+v", bundle.Comparison)
	}
	if bundle.Fixtures == nil || bundle.Fixtures.Count != 1 || bundle.Fixtures.Items[0].ID != "fixture-001" || bundle.Fixtures.Items[0].Name != "" {
		t.Errorf("fixtures is %+v", bundle.Fixtures)
	}
	if bundle.Reports.Lint.Status != review.StatusRun || bundle.Reports.Trace.Status != review.StatusRun {
		t.Errorf("lint/trace slots are %+v / %+v", bundle.Reports.Lint, bundle.Reports.Trace)
	}
	if bundle.Reports.Verification.Status != review.StatusRun || bundle.Reports.Verification.Report.Gate != verify.GateVerified {
		t.Errorf("verification slot is %+v", bundle.Reports.Verification)
	}
	if bundle.Reports.Verification.Report.Results[0].Name != "fixture-001" {
		t.Errorf("result name is %q, want the generated fixture id", bundle.Reports.Verification.Report.Results[0].Name)
	}
	if output := bundle.Reports.Verification.Report.Results[0].Output; len(output) != 0 {
		t.Errorf("verification result carries output %s while payloads are excluded", output)
	}
	if traceReport := bundle.Reports.Trace.Report; traceReport == nil {
		t.Fatal("trace report is missing")
	} else {
		if traceReport.Input != nil || traceReport.Output != nil {
			t.Errorf("trace input/output are %v / %v, want nil while payloads are excluded", traceReport.Input, traceReport.Output)
		}
		for index, step := range traceReport.Steps {
			if step.Input != nil || step.Output != nil {
				t.Errorf("trace step %d input/output are %v / %v, want nil", index, step.Input, step.Output)
			}
			for changeIndex, change := range step.Changes {
				if change.Before != nil || change.After != nil {
					t.Errorf("trace step %d change %d before/after are %v / %v, want nil", index, changeIndex, change.Before, change.After)
				}
			}
		}
	}
	if bundle.Reports.Optimize.Status != review.StatusNotRun || bundle.Reports.Lift.Status != review.StatusNotRun {
		t.Errorf("optimize/lift slots are %+v / %+v", bundle.Reports.Optimize, bundle.Reports.Lift)
	}
	for _, forbidden := range []string{dir, "source-name", "before-name", "after-name", "fixture-secret-label"} {
		if bytes.Contains(first, []byte(forbidden)) {
			t.Errorf("default bundle leaks %q", forbidden)
		}
	}

	out2 := filepath.Join(dir, "bundle-2.json")
	args2 := append([]string(nil), args...)
	args2[len(args2)-1] = out2
	code, _, stderr2 := runReview(t, args2...)
	if code != 0 {
		t.Fatalf("second run exit is %d: %s", code, stderr2)
	}
	_, second := decodeBundleFile(t, out2)
	if !bytes.Equal(first, second) {
		t.Error("generating the same bundle twice produced different bytes")
	}
	if stderr2 != stderr {
		t.Errorf("second summary is %q, want %q", stderr2, stderr)
	}
}

func TestGenerateNotRunReports(t *testing.T) {
	dir := t.TempDir()
	source := writeTestFile(t, dir, "spec.json", shiftSpec)
	input := writeTestFile(t, dir, "input.json", `{"a": 1}`)
	fixtures := writeTestFile(t, dir, "fixtures.json", `[{"name":"one","input":{"a":1}}]`)

	t.Run("lintOnly", func(t *testing.T) {
		out := filepath.Join(dir, "lint-only.json")
		code, _, stderr := runReview(t, "-source", source, "-bundle-out", out)
		if code != 0 {
			t.Fatalf("exit is %d: %s", code, stderr)
		}
		bundle, _ := decodeBundleFile(t, out)
		checkNotRun(t, "trace", bundle.Reports.Trace.Status, bundle.Reports.Trace.Reason, bundle.Reports.Trace.Report, review.ReasonNoInput)
		checkNotRun(t, "verification", bundle.Reports.Verification.Status, bundle.Reports.Verification.Reason, bundle.Reports.Verification.Report, review.ReasonNoVerification)
		checkNotRun(t, "optimize", bundle.Reports.Optimize.Status, bundle.Reports.Optimize.Reason, bundle.Reports.Optimize.Report, review.ReasonNotRequested)
		checkNotRun(t, "lift", bundle.Reports.Lift.Status, bundle.Reports.Lift.Reason, bundle.Reports.Lift.Report, review.ReasonNotRequested)
		if bundle.Comparison != nil || bundle.Fixtures != nil {
			t.Errorf("comparison/fixtures are %+v / %+v, want absent", bundle.Comparison, bundle.Fixtures)
		}
		if bundle.Coverage.Trace.Status != review.StatusNotRun || bundle.Coverage.Verification.Status != review.StatusNotRun {
			t.Errorf("coverage is %+v", bundle.Coverage)
		}
	})

	t.Run("traceOnly", func(t *testing.T) {
		out := filepath.Join(dir, "trace-only.json")
		code, _, stderr := runReview(t, "-source", source, "-input", input, "-bundle-out", out)
		if code != 0 {
			t.Fatalf("exit is %d: %s", code, stderr)
		}
		bundle, _ := decodeBundleFile(t, out)
		if bundle.Reports.Trace.Status != review.StatusRun || bundle.Reports.Trace.Report == nil {
			t.Errorf("trace slot is %+v", bundle.Reports.Trace)
		}
		checkNotRun(t, "verification", bundle.Reports.Verification.Status, bundle.Reports.Verification.Reason, bundle.Reports.Verification.Report, review.ReasonNoVerification)
		checkNotRun(t, "optimize", bundle.Reports.Optimize.Status, bundle.Reports.Optimize.Reason, bundle.Reports.Optimize.Report, review.ReasonNotRequested)
		checkNotRun(t, "lift", bundle.Reports.Lift.Status, bundle.Reports.Lift.Reason, bundle.Reports.Lift.Report, review.ReasonNotRequested)
	})

	t.Run("optimize", func(t *testing.T) {
		out := filepath.Join(dir, "optimize.json")
		code, _, stderr := runReview(t, "-source", source, "-fixtures", fixtures, "-optimize", "-bundle-out", out)
		if code != 0 {
			t.Fatalf("exit is %d: %s", code, stderr)
		}
		bundle, _ := decodeBundleFile(t, out)
		if bundle.Reports.Optimize.Status != review.StatusRun || bundle.Reports.Optimize.Report == nil {
			t.Errorf("optimize slot is %+v", bundle.Reports.Optimize)
		}
		checkNotRun(t, "lift", bundle.Reports.Lift.Status, bundle.Reports.Lift.Reason, bundle.Reports.Lift.Report, review.ReasonOtherProposal)
		if bundle.Reports.Verification.Status != review.StatusRun {
			t.Errorf("verification slot is %+v", bundle.Reports.Verification)
		}
	})

	t.Run("lift", func(t *testing.T) {
		out := filepath.Join(dir, "lift.json")
		code, _, stderr := runReview(t, "-source", source, "-fixtures", fixtures, "-lift", "-bundle-out", out)
		if code != 0 {
			t.Fatalf("exit is %d: %s", code, stderr)
		}
		bundle, _ := decodeBundleFile(t, out)
		if bundle.Reports.Lift.Status != review.StatusRun || bundle.Reports.Lift.Report == nil {
			t.Errorf("lift slot is %+v", bundle.Reports.Lift)
		}
		checkNotRun(t, "optimize", bundle.Reports.Optimize.Status, bundle.Reports.Optimize.Reason, bundle.Reports.Optimize.Report, review.ReasonOtherProposal)
	})
}

func checkNotRun(t *testing.T, name, status, reason string, report any, wantReason string) {
	t.Helper()
	present := false
	if report != nil {
		value := reflect.ValueOf(report)
		present = !(value.Kind() == reflect.Ptr && value.IsNil())
	}
	if status != review.StatusNotRun || present || reason != wantReason {
		t.Errorf("%s slot is status=%q reason=%q report=%v, want notRun with reason %q", name, status, reason, report, wantReason)
	}
}

func TestGenerateProposals(t *testing.T) {
	dir := t.TempDir()

	t.Run("optimizeCandidate", func(t *testing.T) {
		source := writeTestFile(t, dir, "optimize-spec.json", `[{"operation":"remove","spec":{}},{"operation":"shift","spec":{"a":"b"}}]`)
		fixtures := writeTestFile(t, dir, "optimize-fixtures.json", `[{"name":"one","input":{"a":1}},{"name":"two","input":{}}]`)
		out := filepath.Join(dir, "optimize.json")
		code, _, stderr := runReview(t, "-source", source, "-fixtures", fixtures, "-optimize", "-bundle-out", out)
		if code != 0 {
			t.Fatalf("exit is %d: %s", code, stderr)
		}
		bundle, data := decodeBundleFile(t, out)
		proposal := bundle.Reports.Optimize.Report
		if proposal == nil {
			t.Fatal("optimize report is missing")
		}
		if proposal.Candidate != nil {
			t.Errorf("optimize candidate is %v, want omitted while payloads are excluded", proposal.Candidate)
		}
		applied := false
		for _, pass := range proposal.Passes {
			if pass.Status == optimize.PassApplied {
				applied = true
			}
		}
		if !applied {
			t.Errorf("passes are %+v, want an applied rewrite", proposal.Passes)
		}
		if proposal.Before.Steps != 2 || proposal.After.Steps != 1 {
			t.Errorf("stats are %+v -> %+v", proposal.Before, proposal.After)
		}
		root := decodeObject(t, data)
		optimizeReport := objectMember(t, objectMember(t, objectMember(t, root, "reports"), "optimize"), "report")
		if _, present := optimizeReport.Get("candidate"); present {
			t.Error("default bundle embeds an optimize candidate without payload consent")
		}
		report := bundle.Reports.Verification.Report
		if report == nil || report.Gate != verify.GateVerified || report.Fixtures != 2 {
			t.Fatalf("verification report is %+v", report)
		}
		if report.BeforeHash != bundle.Source.Hash || report.AfterHash == bundle.Source.Hash {
			t.Errorf("verification hashes are %s -> %s, want source %s and a distinct candidate hash", report.BeforeHash, report.AfterHash, bundle.Source.Hash)
		}
	})

	t.Run("optimizeCandidateWithPayloads", func(t *testing.T) {
		source := writeTestFile(t, dir, "optimize-spec-payloads.json", `[{"operation":"remove","spec":{}},{"operation":"shift","spec":{"a":"b"}}]`)
		fixtures := writeTestFile(t, dir, "optimize-fixtures-payloads.json", `[{"name":"one","input":{"a":1}},{"name":"two","input":{}}]`)
		out := filepath.Join(dir, "optimize-payloads.json")
		code, _, stderr := runReview(t, "-source", source, "-fixtures", fixtures, "-optimize", "-include-payloads", "-bundle-out", out)
		if code != 0 {
			t.Fatalf("exit is %d: %s", code, stderr)
		}
		bundle, data := decodeBundleFile(t, out)
		root := decodeObject(t, data)
		candidate, present := objectMember(t, objectMember(t, objectMember(t, root, "reports"), "optimize"), "report").Get("candidate")
		if !present {
			t.Fatal("payload-included optimize report has no candidate")
		}
		hash, err := golt.CanonicalHash(candidate)
		if err != nil {
			t.Fatalf("hashing candidate: %v", err)
		}
		report := bundle.Reports.Verification.Report
		if report == nil || report.Gate != verify.GateVerified || report.BeforeHash != bundle.Source.Hash || report.AfterHash != hash {
			t.Errorf("verification report is %+v, want source %s -> candidate %s", report, bundle.Source.Hash, hash)
		}
	})

	t.Run("liftAdoptionBlock", func(t *testing.T) {
		source := writeTestFile(t, dir, "legacy-spec.json", `[{"operation":"shift","spec":{"status":{"Issued":{"#NEW":"action"}}}}]`)
		fixtures := writeTestFile(t, dir, "legacy-fixtures.json", `[{"name":"matched","input":{"status":"Issued"}}]`)
		out := filepath.Join(dir, "legacy.json")
		code, _, stderr := runReview(t, "-source", source, "-fixtures", fixtures, "-lift", "-bundle-out", out)
		if code != 0 {
			t.Fatalf("exit is %d: %s", code, stderr)
		}
		bundle, data := decodeBundleFile(t, out)
		proposal := bundle.Reports.Lift.Report
		if proposal == nil || !proposal.Liftable || proposal.Candidate != nil || proposal.AdoptionBlock == nil {
			t.Fatalf("lift report is %+v, want liftable without candidate and with an adoptionBlock", proposal)
		}
		if proposal.AdoptionBlock.Code != "placeholder-container-seeding" || proposal.AdoptionBlock.Reason == "" {
			t.Errorf("adoptionBlock is %+v", proposal.AdoptionBlock)
		}
		root := decodeObject(t, data)
		liftReport := objectMember(t, objectMember(t, objectMember(t, root, "reports"), "lift"), "report")
		if _, present := liftReport.Get("candidate"); present {
			t.Error("default bundle embeds a lift candidate without payload consent")
		}
		verification := bundle.Reports.Verification.Report
		if verification == nil || verification.Gate != verify.GateVerified || verification.AfterHash == bundle.Source.Hash {
			t.Errorf("verification report is %+v, want verified against a distinct candidate hash", verification)
		}
	})

	t.Run("liftNotLiftable", func(t *testing.T) {
		source := writeTestFile(t, dir, "mixed-spec.json", `[{"operation":"shift","spec":{"a":"b"}},{"operation":"remove","spec":{"b":""}}]`)
		fixtures := writeTestFile(t, dir, "mixed-fixtures.json", `[{"name":"one","input":{"a":1}}]`)
		out := filepath.Join(dir, "mixed.json")
		code, _, stderr := runReview(t, "-source", source, "-fixtures", fixtures, "-lift", "-bundle-out", out)
		if code != 0 {
			t.Fatalf("exit is %d: %s", code, stderr)
		}
		bundle, _ := decodeBundleFile(t, out)
		proposal := bundle.Reports.Lift.Report
		if proposal == nil || proposal.Liftable || proposal.Candidate != nil || len(proposal.Rejections) == 0 {
			t.Fatalf("lift report is %+v, want non-liftable with rejections", proposal)
		}
		report := bundle.Reports.Verification.Report
		if report == nil || report.Gate != verify.GateUnverified || report.Fixtures != 0 || len(report.Results) != 0 {
			t.Fatalf("verification report is %+v, want unverified with no fixtures", report)
		}
		if bundle.Coverage.Verification.Gate != verify.GateUnverified || bundle.Coverage.Verification.Fixtures == nil || *bundle.Coverage.Verification.Fixtures != 0 {
			t.Errorf("verification coverage is %+v", bundle.Coverage.Verification)
		}
		if bundle.Fixtures == nil || bundle.Fixtures.Count != 1 {
			t.Errorf("fixtures block is %+v, want the supplied fixture recorded", bundle.Fixtures)
		}
	})
}

func TestGenerateDefaultBundleRedactsReportPayloads(t *testing.T) {
	dir := t.TempDir()

	t.Run("trace", func(t *testing.T) {
		source := writeTestFile(t, dir, "trace-spec.json", shiftSpec)
		input := writeTestFile(t, dir, "trace-input.json", `{"a":"trace-secret-value","trace-key-sentinel":2}`)
		defaultOut := filepath.Join(dir, "trace-default.json")
		code, _, stderr := runReview(t, "-source", source, "-input", input, "-bundle-out", defaultOut)
		if code != 0 {
			t.Fatalf("exit is %d: %s", code, stderr)
		}
		bundle, data := decodeBundleFile(t, defaultOut)
		if bytes.Contains(data, []byte("trace-secret-value")) {
			t.Error("default bundle leaks the traced input payload")
		}
		if bytes.Contains(data, []byte("trace-key-sentinel")) {
			t.Error("default bundle leaks an unmatched input key")
		}
		if paths := bundle.Coverage.Trace.UnmatchedPaths; len(paths) != 1 || paths[0] != "" {
			t.Errorf("unmatchedPaths are %q, want one empty path", paths)
		}
		traceReport := bundle.Reports.Trace.Report
		if traceReport == nil || traceReport.Input != nil || traceReport.Output != nil {
			t.Fatalf("trace report is %+v, want nil input and output", traceReport)
		}
		for index, step := range traceReport.Steps {
			if step.Input != nil || step.Output != nil {
				t.Errorf("trace step %d input/output are %v / %v, want nil", index, step.Input, step.Output)
			}
			for changeIndex, change := range step.Changes {
				if change.Before != nil || change.After != nil {
					t.Errorf("trace step %d change %d before/after are %v / %v, want nil", index, changeIndex, change.Before, change.After)
				}
			}
		}
		payloadOut := filepath.Join(dir, "trace-payloads.json")
		code, _, stderr = runReview(t, "-source", source, "-input", input, "-include-payloads", "-bundle-out", payloadOut)
		if code != 0 {
			t.Fatalf("payload exit is %d: %s", code, stderr)
		}
		_, payloadData := decodeBundleFile(t, payloadOut)
		if !bytes.Contains(payloadData, []byte("trace-secret-value")) {
			t.Error("payload bundle omits the traced input payload")
		}
		if !bytes.Contains(payloadData, []byte("trace-key-sentinel")) {
			t.Error("payload bundle omits the unmatched input key")
		}
	})

	t.Run("wildcardTracePath", func(t *testing.T) {
		source := writeTestFile(t, dir, "wildcard-spec.json", `[{"operation":"shift","spec":{"*":"out.&"}}]`)
		input := writeTestFile(t, dir, "wildcard-input.json", `{"dynamic-key-sentinel":1}`)
		defaultOut := filepath.Join(dir, "wildcard-default.json")
		code, _, stderr := runReview(t, "-source", source, "-input", input, "-bundle-out", defaultOut)
		if code != 0 {
			t.Fatalf("exit is %d: %s", code, stderr)
		}
		_, data := decodeBundleFile(t, defaultOut)
		if bytes.Contains(data, []byte("dynamic-key-sentinel")) {
			t.Error("default bundle leaks a wildcard input key")
		}
		payloadOut := filepath.Join(dir, "wildcard-payloads.json")
		code, _, stderr = runReview(t, "-source", source, "-input", input, "-include-payloads", "-bundle-out", payloadOut)
		if code != 0 {
			t.Fatalf("payload exit is %d: %s", code, stderr)
		}
		_, payloadData := decodeBundleFile(t, payloadOut)
		if !bytes.Contains(payloadData, []byte("dynamic-key-sentinel")) {
			t.Error("payload bundle omits the wildcard input key")
		}
	})

	t.Run("verificationEqual", func(t *testing.T) {
		source := writeTestFile(t, dir, "equal-spec.json", shiftSpec)
		fixtures := writeTestFile(t, dir, "equal-fixtures.json", `[{"name":"one","input":{"a":"fixture-secret-value"}}]`)
		defaultOut := filepath.Join(dir, "equal-default.json")
		code, _, stderr := runReview(t, "-source", source, "-before", source, "-after", source, "-fixtures", fixtures, "-bundle-out", defaultOut)
		if code != 0 {
			t.Fatalf("exit is %d: %s", code, stderr)
		}
		bundle, data := decodeBundleFile(t, defaultOut)
		if bytes.Contains(data, []byte("fixture-secret-value")) {
			t.Error("default bundle leaks the fixture output payload")
		}
		result := bundle.Reports.Verification.Report.Results[0]
		if result.Status != verify.StatusEqual || len(result.Output) != 0 {
			t.Errorf("result is %+v, want an equal result without output", result)
		}
		payloadOut := filepath.Join(dir, "equal-payloads.json")
		code, _, stderr = runReview(t, "-source", source, "-before", source, "-after", source, "-fixtures", fixtures, "-include-payloads", "-bundle-out", payloadOut)
		if code != 0 {
			t.Fatalf("payload exit is %d: %s", code, stderr)
		}
		_, payloadData := decodeBundleFile(t, payloadOut)
		if !bytes.Contains(payloadData, []byte("fixture-secret-value")) {
			t.Error("payload bundle omits the fixture output payload")
		}
	})

	t.Run("verificationMismatch", func(t *testing.T) {
		source := writeTestFile(t, dir, "mismatch-spec.json", shiftSpec)
		after := writeTestFile(t, dir, "mismatch-after.json", `[{"operation":"shift","spec":{"a":"c"}}]`)
		fixtures := writeTestFile(t, dir, "mismatch-fixtures.json", `[{"name":"one","input":{"a":"difference-secret-value"}}]`)
		defaultOut := filepath.Join(dir, "mismatch-default.json")
		code, _, stderr := runReview(t, "-source", source, "-before", source, "-after", after, "-fixtures", fixtures, "-bundle-out", defaultOut)
		if code != 0 {
			t.Fatalf("exit is %d: %s", code, stderr)
		}
		bundle, data := decodeBundleFile(t, defaultOut)
		if bytes.Contains(data, []byte("difference-secret-value")) {
			t.Error("default bundle leaks a fixture difference value")
		}
		result := bundle.Reports.Verification.Report.Results[0]
		if result.Status != verify.StatusDifferent || len(result.Differences) == 0 {
			t.Fatalf("result is %+v, want a different result with differences", result)
		}
		for index, difference := range result.Differences {
			if difference.Path != "" {
				t.Errorf("difference %d carries path %q while payloads are excluded", index, difference.Path)
			}
			if difference.Kind == "" {
				t.Errorf("difference %d carries no kind", index)
			}
			if difference.Before != "" || difference.After != "" {
				t.Errorf("difference %d carries values %q / %q while payloads are excluded", index, difference.Before, difference.After)
			}
		}
		payloadOut := filepath.Join(dir, "mismatch-payloads.json")
		code, _, stderr = runReview(t, "-source", source, "-before", source, "-after", after, "-fixtures", fixtures, "-include-payloads", "-bundle-out", payloadOut)
		if code != 0 {
			t.Fatalf("payload exit is %d: %s", code, stderr)
		}
		payloadBundle, payloadData := decodeBundleFile(t, payloadOut)
		if !bytes.Contains(payloadData, []byte("difference-secret-value")) {
			t.Error("payload bundle omits the fixture difference value")
		}
		payloadResult := payloadBundle.Reports.Verification.Report.Results[0]
		if len(payloadResult.Differences) == 0 {
			t.Fatalf("payload result is %+v, want differences", payloadResult)
		}
		for index, difference := range payloadResult.Differences {
			if difference.Path == "" || difference.Kind == "" {
				t.Errorf("payload difference %d is %+v, want path and kind", index, difference)
			}
		}
	})

	t.Run("optimizeCandidate", func(t *testing.T) {
		source := writeTestFile(t, dir, "candidate-spec.json", `[{"operation":"remove","spec":{}},{"operation":"shift","spec":{"a":"candidate-secret"}}]`)
		fixtures := writeTestFile(t, dir, "candidate-fixtures.json", `[{"name":"one","input":{}}]`)
		defaultOut := filepath.Join(dir, "candidate-default.json")
		code, _, stderr := runReview(t, "-source", source, "-fixtures", fixtures, "-optimize", "-bundle-out", defaultOut)
		if code != 0 {
			t.Fatalf("exit is %d: %s", code, stderr)
		}
		bundle, data := decodeBundleFile(t, defaultOut)
		if bytes.Contains(data, []byte("candidate-secret")) {
			t.Error("default bundle leaks the optimize candidate spec")
		}
		if bundle.Reports.Optimize.Report == nil || bundle.Reports.Optimize.Report.Candidate != nil {
			t.Errorf("optimize report is %+v, want no candidate", bundle.Reports.Optimize.Report)
		}
		payloadOut := filepath.Join(dir, "candidate-payloads.json")
		code, _, stderr = runReview(t, "-source", source, "-fixtures", fixtures, "-optimize", "-include-payloads", "-bundle-out", payloadOut)
		if code != 0 {
			t.Fatalf("payload exit is %d: %s", code, stderr)
		}
		_, payloadData := decodeBundleFile(t, payloadOut)
		if !bytes.Contains(payloadData, []byte("candidate-secret")) {
			t.Error("payload bundle omits the optimize candidate spec")
		}
		root := decodeObject(t, payloadData)
		optimizeReport := objectMember(t, objectMember(t, objectMember(t, root, "reports"), "optimize"), "report")
		if _, present := optimizeReport.Get("candidate"); !present {
			t.Error("payload bundle has no optimize candidate")
		}
	})

	t.Run("liftRejection", func(t *testing.T) {
		source := writeTestFile(t, dir, "lift-spec.json", `[
			{"operation":"shift","spec":{"a":"b"}},
			{"operation":"modify-overwrite-beta","spec":{"b?":"=1liftExpressionSentinel"}}
		]`)
		fixtures := writeTestFile(t, dir, "lift-fixtures.json", `[{"name":"one","input":{"a":1}}]`)
		defaultOut := filepath.Join(dir, "lift-default.json")
		code, _, stderr := runReview(t, "-source", source, "-fixtures", fixtures, "-lift", "-bundle-out", defaultOut)
		if code != 0 {
			t.Fatalf("exit is %d: %s", code, stderr)
		}
		bundle, data := decodeBundleFile(t, defaultOut)
		if bytes.Contains(data, []byte("liftExpressionSentinel")) {
			t.Error("default bundle leaks the rejected lift expression")
		}
		report := bundle.Reports.Lift.Report
		if report == nil || report.Liftable || len(report.Rejections) == 0 {
			t.Fatalf("lift report is %+v, want a non-liftable proposal with rejections", report)
		}
		if report.Rejections[0].Reason != "modify expression is not liftable" {
			t.Errorf("rejection reason is %q, want the fixed wording", report.Rejections[0].Reason)
		}
		payloadOut := filepath.Join(dir, "lift-payloads.json")
		code, _, stderr = runReview(t, "-source", source, "-fixtures", fixtures, "-lift", "-include-payloads", "-bundle-out", payloadOut)
		if code != 0 {
			t.Fatalf("payload exit is %d: %s", code, stderr)
		}
		_, payloadData := decodeBundleFile(t, payloadOut)
		if !bytes.Contains(payloadData, []byte("liftExpressionSentinel")) {
			t.Error("payload bundle omits the rejected lift expression")
		}
	})

	t.Run("lintDiagnosticPaths", func(t *testing.T) {
		long := strings.Repeat("x", 300)
		source := writeTestFile(t, dir, "lint-paths-spec.json", `[
			{"operation":"shift","spec":{"#(lint-path-sentinel)":{"k":"`+long+`"},"other":{"k":"`+long+`"}}},
			{"operation":"modify-overwrite-beta","spec":{"#(lint-path-sentinel)":"=toStrin(@(1,a))"}}
		]`)
		defaultOut := filepath.Join(dir, "lint-paths-default.json")
		code, _, stderr := runReview(t, "-source", source, "-bundle-out", defaultOut)
		if code != 0 {
			t.Fatalf("exit is %d: %s", code, stderr)
		}
		bundle, data := decodeBundleFile(t, defaultOut)
		if bytes.Contains(data, []byte("lint-path-sentinel")) || bytes.Contains(data, []byte("toStrin")) {
			t.Error("default bundle leaks lint diagnostic path content")
		}
		report := bundle.Reports.Lint.Report
		if report == nil || len(report.Duplicates) == 0 || len(report.Largest) == 0 {
			t.Fatalf("lint report is %+v, want duplicates and largest evidence", report)
		}
		for index, finding := range report.Findings {
			if finding.Path != "" {
				t.Errorf("finding %d path is %q while payloads are excluded", index, finding.Path)
			}
			for relatedIndex, related := range finding.Related {
				if related.Path != "" {
					t.Errorf("finding %d related %d path is %q while payloads are excluded", index, relatedIndex, related.Path)
				}
			}
			for suggestionIndex, suggestion := range finding.Suggestions {
				if suggestion.Path != "" {
					t.Errorf("finding %d suggestion %d path is %q while payloads are excluded", index, suggestionIndex, suggestion.Path)
				}
			}
		}
		for index, duplicate := range report.Duplicates {
			for pathIndex, path := range duplicate.Paths {
				if path.Path != "" {
					t.Errorf("duplicate %d path %d is %q while payloads are excluded", index, pathIndex, path.Path)
				}
			}
		}
		for index, entry := range report.Largest {
			if entry.Path != "" {
				t.Errorf("largest %d path is %q while payloads are excluded", index, entry.Path)
			}
		}
		payloadOut := filepath.Join(dir, "lint-paths-payloads.json")
		code, _, stderr = runReview(t, "-source", source, "-include-payloads", "-bundle-out", payloadOut)
		if code != 0 {
			t.Fatalf("payload exit is %d: %s", code, stderr)
		}
		_, payloadData := decodeBundleFile(t, payloadOut)
		if !bytes.Contains(payloadData, []byte("lint-path-sentinel")) {
			t.Error("payload bundle omits lint diagnostic path content")
		}
	})

	t.Run("liftRejectionPath", func(t *testing.T) {
		source := writeTestFile(t, dir, "lift-path-spec.json", `[{"operation":"shift","spec":{"#(PRIVATE_8642)":"b"}}]`)
		fixtures := writeTestFile(t, dir, "lift-path-fixtures.json", `[{"name":"one","input":{"a":1}}]`)
		defaultOut := filepath.Join(dir, "lift-path-default.json")
		code, _, stderr := runReview(t, "-source", source, "-fixtures", fixtures, "-lift", "-bundle-out", defaultOut)
		if code != 0 {
			t.Fatalf("exit is %d: %s", code, stderr)
		}
		bundle, data := decodeBundleFile(t, defaultOut)
		if bytes.Contains(data, []byte("PRIVATE_8642")) {
			t.Error("default bundle leaks a spec key through a lift rejection path")
		}
		report := bundle.Reports.Lift.Report
		if report == nil || len(report.Rejections) == 0 {
			t.Fatalf("lift report is %+v, want rejections", report)
		}
		for index, rejection := range report.Rejections {
			if rejection.Path != "" {
				t.Errorf("rejection %d path is %q while payloads are excluded", index, rejection.Path)
			}
		}
		for _, step := range report.Steps {
			for _, rejection := range step.Rejections {
				if rejection.Path != "" {
					t.Errorf("step rejection carries path %q while payloads are excluded", rejection.Path)
				}
			}
		}
		payloadOut := filepath.Join(dir, "lift-path-payloads.json")
		code, _, stderr = runReview(t, "-source", source, "-fixtures", fixtures, "-lift", "-include-payloads", "-bundle-out", payloadOut)
		if code != 0 {
			t.Fatalf("payload exit is %d: %s", code, stderr)
		}
		payloadBundle, payloadData := decodeBundleFile(t, payloadOut)
		if !bytes.Contains(payloadData, []byte("PRIVATE_8642")) {
			t.Error("payload bundle omits the spec key")
		}
		found := false
		for _, rejection := range payloadBundle.Reports.Lift.Report.Rejections {
			if strings.Contains(rejection.Path, "PRIVATE_8642") {
				found = true
			}
		}
		if !found {
			t.Errorf("payload rejections are %+v, want the spec key in a path", payloadBundle.Reports.Lift.Report.Rejections)
		}
	})

	t.Run("optimizePassLocation", func(t *testing.T) {
		source := writeTestFile(t, dir, "location-spec.json", `[{"operation":"shift","spec":{"optimize-location-sentinel-86420":{"\\U\\S":{"#(X)":"b"},"*":{"@(1)":"b"}}}}]`)
		fixtures := writeTestFile(t, dir, "location-fixtures.json", `[{"name":"one","input":{"a":1}}]`)
		defaultOut := filepath.Join(dir, "location-default.json")
		code, _, stderr := runReview(t, "-source", source, "-fixtures", fixtures, "-optimize", "-bundle-out", defaultOut)
		if code != 0 {
			t.Fatalf("exit is %d: %s", code, stderr)
		}
		bundle, data := decodeBundleFile(t, defaultOut)
		if bytes.Contains(data, []byte("optimize-location-sentinel-86420")) {
			t.Error("default bundle leaks a source key through a pass location")
		}
		report := bundle.Reports.Optimize.Report
		if report == nil || len(report.Passes) == 0 {
			t.Fatalf("optimize report is %+v, want passes", report)
		}
		for index, pass := range report.Passes {
			if pass.Location != "" {
				t.Errorf("pass %d location is %q while payloads are excluded", index, pass.Location)
			}
		}
		payloadOut := filepath.Join(dir, "location-payloads.json")
		code, _, stderr = runReview(t, "-source", source, "-fixtures", fixtures, "-optimize", "-include-payloads", "-bundle-out", payloadOut)
		if code != 0 {
			t.Fatalf("payload exit is %d: %s", code, stderr)
		}
		payloadBundle, payloadData := decodeBundleFile(t, payloadOut)
		if !bytes.Contains(payloadData, []byte("optimize-location-sentinel-86420")) {
			t.Error("payload bundle omits the optimize source key")
		}
		found := false
		for _, pass := range payloadBundle.Reports.Optimize.Report.Passes {
			if strings.Contains(pass.Location, "optimize-location-sentinel-86420") {
				found = true
			}
		}
		if !found {
			t.Errorf("payload passes are %+v, want the source key in a pass location", payloadBundle.Reports.Optimize.Report.Passes)
		}
	})
}

func TestGeneratePrivacyFlags(t *testing.T) {
	dir := t.TempDir()
	source := writeTestFile(t, dir, "secret-source.json", `[{"operation":"default","spec":{"secret":"source-payload-secret"}}]`)
	before := writeTestFile(t, dir, "secret-before.json", shiftSpec)
	after := writeTestFile(t, dir, "secret-after.json", shiftSpec)
	fixtures := writeTestFile(t, dir, "fixtures.json", `[{"name":"fixture-secret-label","input":{"secret":"fixture-payload-secret"}}]`)
	base := []string{"-source", source, "-before", before, "-after", after, "-fixtures", fixtures}

	t.Run("default", func(t *testing.T) {
		out := filepath.Join(dir, "default.json")
		code, _, stderr := runReview(t, append(append([]string(nil), base...), "-bundle-out", out)...)
		if code != 0 {
			t.Fatalf("exit is %d: %s", code, stderr)
		}
		bundle, data := decodeBundleFile(t, out)
		if bundle.Privacy != (review.Privacy{}) {
			t.Errorf("privacy is %+v", bundle.Privacy)
		}
		for _, forbidden := range []string{dir, "secret-source", "secret-before", "secret-after", "fixture-secret-label", "source-payload-secret", "fixture-payload-secret"} {
			if bytes.Contains(data, []byte(forbidden)) {
				t.Errorf("default bundle leaks %q", forbidden)
			}
		}
	})

	t.Run("payloadsOnlyKeepNamesRedacted", func(t *testing.T) {
		out := filepath.Join(dir, "payloads.json")
		args := append(append([]string(nil), base...), "-include-payloads", "-bundle-out", out)
		code, _, stderr := runReview(t, args...)
		if code != 0 {
			t.Fatalf("exit is %d: %s", code, stderr)
		}
		bundle, data := decodeBundleFile(t, out)
		if bundle.Privacy != (review.Privacy{PayloadIncluded: true}) {
			t.Errorf("privacy is %+v", bundle.Privacy)
		}
		if len(bundle.Source.Payload) == 0 || bundle.Source.Name != "" {
			t.Errorf("source is %+v, want payload without name", bundle.Source)
		}
		if bundle.Fixtures.Items[0].Name != "" || len(bundle.Fixtures.Items[0].Input) == 0 {
			t.Errorf("fixture item is %+v, want payload without name", bundle.Fixtures.Items[0])
		}
		if bundle.Reports.Verification.Report.Results[0].Name != "fixture-001" {
			t.Errorf("result name is %q, want fixture-001", bundle.Reports.Verification.Report.Results[0].Name)
		}
		if bytes.Contains(data, []byte("fixture-secret-label")) || bytes.Contains(data, []byte("secret-source")) {
			t.Error("payload-only bundle leaks a redacted name")
		}
		for _, want := range []string{"source-payload-secret", "fixture-payload-secret"} {
			if !bytes.Contains(data, []byte(want)) {
				t.Errorf("payload-only bundle does not contain %q", want)
			}
		}
	})

	t.Run("allChoicesExplicit", func(t *testing.T) {
		out := filepath.Join(dir, "all.json")
		args := append(append([]string(nil), base...), "-include-source-names", "-include-fixture-names", "-include-payloads", "-bundle-out", out)
		code, _, stderr := runReview(t, args...)
		if code != 0 {
			t.Fatalf("exit is %d: %s", code, stderr)
		}
		bundle, data := decodeBundleFile(t, out)
		if bundle.Privacy != (review.Privacy{SourceNamesIncluded: true, FixtureNamesIncluded: true, PayloadIncluded: true}) {
			t.Errorf("privacy is %+v", bundle.Privacy)
		}
		if bundle.Source.Name != "secret-source.json" {
			t.Errorf("source name is %q", bundle.Source.Name)
		}
		if bundle.Comparison.Before.Name != "secret-before.json" || bundle.Comparison.After.Name != "secret-after.json" {
			t.Errorf("comparison names are %q and %q", bundle.Comparison.Before.Name, bundle.Comparison.After.Name)
		}
		if bundle.Fixtures.Items[0].Name != "fixture-secret-label" || len(bundle.Fixtures.Items[0].Input) == 0 {
			t.Errorf("fixture item is %+v", bundle.Fixtures.Items[0])
		}
		if bytes.Contains(data, []byte(dir)) {
			t.Errorf("bundle contains the input directory %q", dir)
		}
	})
}

func TestGeneratePayloadBundlePreservesLargeNumbers(t *testing.T) {
	dir := t.TempDir()
	source := writeTestFile(t, dir, "spec.json", shiftSpec)
	input := writeTestFile(t, dir, "input.json", `{"a": 1e400, "big": 9007199254740993, "scale": 1.0}`)
	out := filepath.Join(dir, "bundle.json")
	code, _, stderr := runReview(t, "-source", source, "-input", input, "-include-payloads", "-bundle-out", out)
	if code != 0 {
		t.Fatalf("exit is %d: %s", code, stderr)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("reading bundle %s: %v", out, err)
	}
	if err := review.Validate(data); err != nil {
		t.Fatalf("generated bundle is invalid: %v\n%s", err, data)
	}
	for _, want := range []string{"1e400", "9007199254740993", "1.0"} {
		if !bytes.Contains(data, []byte(want)) {
			t.Errorf("payload bundle omits the number literal %q", want)
		}
	}
}

func TestGenerateErrors(t *testing.T) {
	dir := t.TempDir()
	source := writeTestFile(t, dir, "spec.json", shiftSpec)
	table := writeTestFile(t, dir, "table.json", `{"rules": [{"from": "a", "to": "b"}]}`)
	input := writeTestFile(t, dir, "input.json", `{"a": 1}`)
	before := writeTestFile(t, dir, "before.json", shiftSpec)
	after := writeTestFile(t, dir, "after.json", shiftSpec)
	fixtures := writeTestFile(t, dir, "fixtures.json", `[{"name":"one","input":{"a":1}}]`)
	malformed := writeTestFile(t, dir, "malformed.json", `[`)
	badFixtures := writeTestFile(t, dir, "bad-fixtures.json", `[{"name":"a"}]`)
	emptyFixtures := writeTestFile(t, dir, "empty-fixtures.json", `[]`)
	duplicateFixtures := writeTestFile(t, dir, "duplicate-fixtures.json", `[{"name":"one","input":{"a":1}},{"name":"one","input":{"a":2}}]`)
	badSpec := writeTestFile(t, dir, "bad-spec.json", `[{"operation":"unknown-operation","spec":{}}]`)
	scalar := writeTestFile(t, dir, "scalar.json", `"not-a-program"`)
	absent := filepath.Join(dir, "absent.json")

	tests := []struct {
		name     string
		args     func(out string) []string
		code     int
		errCode  string
		contains string
	}{
		{
			name: "missing source",
			args: func(out string) []string { return []string{"-bundle-out", out} },
			code: 2, errCode: errorreport.CodeUsage, contains: "-source is required",
		},
		{
			name: "missing bundle-out",
			args: func(string) []string { return []string{"-source", source} },
			code: 2, errCode: errorreport.CodeUsage, contains: "-bundle-out is required",
		},
		{
			name: "before without after",
			args: func(out string) []string {
				return []string{"-source", source, "-before", before, "-fixtures", fixtures, "-bundle-out", out}
			},
			code: 2, errCode: errorreport.CodeUsage, contains: "-before and -after must be supplied together",
		},
		{
			name: "after without before",
			args: func(out string) []string {
				return []string{"-source", source, "-after", after, "-fixtures", fixtures, "-bundle-out", out}
			},
			code: 2, errCode: errorreport.CodeUsage, contains: "-before and -after must be supplied together",
		},
		{
			name: "before after without fixtures",
			args: func(out string) []string {
				return []string{"-source", source, "-before", before, "-after", after, "-bundle-out", out}
			},
			code: 2, errCode: errorreport.CodeUsage, contains: "require a non-empty -fixtures",
		},
		{
			name: "optimize without fixtures",
			args: func(out string) []string { return []string{"-source", source, "-optimize", "-bundle-out", out} },
			code: 2, errCode: errorreport.CodeUsage, contains: "require a non-empty -fixtures",
		},
		{
			name: "lift without fixtures",
			args: func(out string) []string { return []string{"-source", source, "-lift", "-bundle-out", out} },
			code: 2, errCode: errorreport.CodeUsage, contains: "require a non-empty -fixtures",
		},
		{
			name: "fixtures without verification",
			args: func(out string) []string {
				return []string{"-source", source, "-input", input, "-fixtures", fixtures, "-bundle-out", out}
			},
			code: 2, errCode: errorreport.CodeUsage, contains: "-fixtures requires -before and -after, -optimize or -lift",
		},
		{
			name: "optimize and lift",
			args: func(out string) []string {
				return []string{"-source", source, "-fixtures", fixtures, "-optimize", "-lift", "-bundle-out", out}
			},
			code: 2, errCode: errorreport.CodeUsage, contains: "-lift cannot be combined with -optimize",
		},
		{
			name: "optimize with before after",
			args: func(out string) []string {
				return []string{"-source", source, "-before", before, "-after", after, "-fixtures", fixtures, "-optimize", "-bundle-out", out}
			},
			code: 2, errCode: errorreport.CodeUsage, contains: "cannot be combined with -before or -after",
		},
		{
			name: "lift with before after",
			args: func(out string) []string {
				return []string{"-source", source, "-before", before, "-after", after, "-fixtures", fixtures, "-lift", "-bundle-out", out}
			},
			code: 2, errCode: errorreport.CodeUsage, contains: "cannot be combined with -before or -after",
		},
		{
			name: "unexpected argument",
			args: func(out string) []string { return []string{"-source", source, "-bundle-out", out, "extra"} },
			code: 2, errCode: errorreport.CodeUsage, contains: "unexpected argument",
		},
		{
			name: "absent source",
			args: func(out string) []string { return []string{"-source", absent, "-bundle-out", out} },
			code: 2, errCode: errorreport.CodeIO,
		},
		{
			name: "absent input",
			args: func(out string) []string {
				return []string{"-source", source, "-input", absent, "-bundle-out", out}
			},
			code: 2, errCode: errorreport.CodeIO,
		},
		{
			name: "absent fixtures",
			args: func(out string) []string {
				return []string{"-source", source, "-fixtures", absent, "-optimize", "-bundle-out", out}
			},
			code: 2, errCode: errorreport.CodeIO,
		},
		{
			name: "malformed source",
			args: func(out string) []string { return []string{"-source", malformed, "-bundle-out", out} },
			code: 1, errCode: errorreport.CodeDecode,
		},
		{
			name: "malformed input",
			args: func(out string) []string {
				return []string{"-source", source, "-input", malformed, "-bundle-out", out}
			},
			code: 1, errCode: errorreport.CodeDecode,
		},
		{
			name: "malformed fixtures",
			args: func(out string) []string {
				return []string{"-source", source, "-fixtures", badFixtures, "-before", before, "-after", after, "-bundle-out", out}
			},
			code: 1, errCode: errorreport.CodeDecode,
		},
		{
			name: "empty fixtures",
			args: func(out string) []string {
				return []string{"-source", source, "-fixtures", emptyFixtures, "-before", before, "-after", after, "-bundle-out", out}
			},
			code: 2, errCode: errorreport.CodeUsage, contains: "require a non-empty -fixtures",
		},
		{
			name: "duplicate fixture names",
			args: func(out string) []string {
				return []string{"-source", source, "-fixtures", duplicateFixtures, "-before", before, "-after", after, "-bundle-out", out}
			},
			code: 1, errCode: "invalid-fixture",
		},
		{
			name: "invalid spec while tracing",
			args: func(out string) []string {
				return []string{"-source", badSpec, "-input", input, "-bundle-out", out}
			},
			code: 1, errCode: errorreport.CodeInvalidSpec,
		},
		{
			name: "optimize table source",
			args: func(out string) []string {
				return []string{"-source", table, "-fixtures", fixtures, "-optimize", "-bundle-out", out}
			},
			code: 2, errCode: errorreport.CodeUsage, contains: "requires -source to be a chainr spec",
		},
		{
			name: "lift scalar source",
			args: func(out string) []string {
				return []string{"-source", scalar, "-bundle-out", out}
			},
			code: 1, errCode: errorreport.CodeInvalidSpec,
		},
		{
			name: "scalar before",
			args: func(out string) []string {
				return []string{"-source", source, "-before", scalar, "-after", after, "-fixtures", fixtures, "-bundle-out", out}
			},
			code: 1, errCode: errorreport.CodeInvalidSpec,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			slug := strings.ReplaceAll(test.name, " ", "-")
			out := filepath.Join(dir, "error-out-"+slug+".json")
			code, stdout, stderr := runReview(t, test.args(out)...)
			if code != test.code {
				t.Fatalf("exit is %d, want %d: %s", code, test.code, stderr)
			}
			if stdout != "" {
				t.Errorf("stdout is %q, want empty", stdout)
			}
			if test.contains != "" && !strings.Contains(stderr, test.contains) {
				t.Errorf("stderr %q does not contain %q", stderr, test.contains)
			}
			if _, err := os.Stat(out); !os.IsNotExist(err) {
				t.Errorf("failed run created the bundle target: %v", err)
			}
			outJSON := filepath.Join(dir, "error-json-"+slug+".json")
			jsonArgs := append([]string{"-error-format", "json"}, test.args(outJSON)...)
			code, _, jsonErr := runReview(t, jsonArgs...)
			if code != test.code {
				t.Fatalf("json exit is %d, want %d: %s", code, test.code, jsonErr)
			}
			detail := decodeErrorPayload(t, jsonErr)
			if detail.Code != test.errCode {
				t.Errorf("json error code is %q, want %q", detail.Code, test.errCode)
			}
			if _, err := os.Stat(outJSON); !os.IsNotExist(err) {
				t.Errorf("failed json run created the bundle target: %v", err)
			}
		})
	}
}

// TestBundleOutProtectsFixtureInputs: -bundle-out never writes to the -fixtures
// file, a file inside the -fixtures directory or a fixture entry, including
// through a symlink or hard link, so a bundle cannot overwrite or pollute the
// fixture inputs of later runs.
func TestBundleOutProtectsFixtureInputs(t *testing.T) {
	dir := t.TempDir()
	const specContent = `[{"operation":"shift","spec":{"a":"x"}}]`
	const fixturesContent = `[{"name":"a","input":{"a":"x"}}]`
	source := writeTestFile(t, dir, "spec.json", specContent)
	fixtures := writeTestFile(t, dir, "fixtures.json", fixturesContent)

	runProtected := func(t *testing.T, args []string, want string) {
		t.Helper()
		args = append(append([]string(nil), args...), "-error-format", "json")
		code, stdout, stderr := runReview(t, args...)
		if code != 2 {
			t.Fatalf("exit is %d, want 2: %s", code, stderr)
		}
		detail := decodeErrorPayload(t, stderr)
		if detail.Code != errorreport.CodeUsage || !strings.Contains(detail.Message, want) {
			t.Errorf("detail is %+v, want usage containing %q", detail, want)
		}
		if stdout != "" {
			t.Errorf("stdout is %q, want empty", stdout)
		}
	}
	checkFixturesUnchanged := func(t *testing.T) {
		t.Helper()
		if written, err := os.ReadFile(fixtures); err != nil || string(written) != fixturesContent {
			t.Errorf("fixtures is %q (%v), want it unchanged", written, err)
		}
	}
	beforeAfter := func(fixturesPath, out string) []string {
		return []string{"-source", source, "-before", source, "-after", source, "-fixtures", fixturesPath, "-bundle-out", out}
	}

	t.Run("bundle over the fixtures file", func(t *testing.T) {
		runProtected(t, beforeAfter(fixtures, fixtures), "-bundle-out must not resolve to the same target as -fixtures")
		checkFixturesUnchanged(t)
	})

	t.Run("bundle through a hard link to the fixtures file", func(t *testing.T) {
		alias := filepath.Join(dir, "fixtures-alias.json")
		if err := os.Link(fixtures, alias); err != nil {
			t.Skipf("hard links are unavailable: %v", err)
		}
		runProtected(t, beforeAfter(fixtures, alias), "-bundle-out must not resolve to the same target as -fixtures")
		checkFixturesUnchanged(t)
	})

	t.Run("bundle through a symlink to the fixtures file", func(t *testing.T) {
		alias := filepath.Join(dir, "fixtures-symlink.json")
		if err := os.Symlink(fixtures, alias); err != nil {
			t.Skipf("symlinks are unavailable: %v", err)
		}
		runProtected(t, beforeAfter(fixtures, alias), "-bundle-out must not resolve to the same target as -fixtures")
		checkFixturesUnchanged(t)
	})

	t.Run("bundle over the fixtures directory", func(t *testing.T) {
		fixturesDir := filepath.Join(dir, "fixtures-target")
		if err := os.Mkdir(fixturesDir, 0o700); err != nil {
			t.Fatalf("creating the fixtures directory: %v", err)
		}
		writeTestFile(t, fixturesDir, "case.json", `{"a":"x"}`)
		runProtected(t, beforeAfter(fixturesDir, fixturesDir), "-bundle-out must not resolve to the same target as -fixtures")
	})

	t.Run("bundle inside the fixtures directory", func(t *testing.T) {
		fixturesDir := filepath.Join(dir, "fixtures-dir")
		if err := os.Mkdir(fixturesDir, 0o700); err != nil {
			t.Fatalf("creating the fixtures directory: %v", err)
		}
		caseFile := writeTestFile(t, fixturesDir, "case.json", `{"a":"x"}`)
		reportPath := filepath.Join(fixturesDir, "bundle.json")
		runProtected(t, beforeAfter(fixturesDir, reportPath), "-bundle-out must not be inside the -fixtures directory")
		if _, err := os.Lstat(reportPath); !os.IsNotExist(err) {
			t.Errorf("bundle target stat returned %v, want not exist", err)
		}
		if written, err := os.ReadFile(caseFile); err != nil || string(written) != `{"a":"x"}` {
			t.Errorf("fixture case is %q (%v), want it unchanged", written, err)
		}
		out := filepath.Join(dir, "pollution-check.json")
		code, _, stderr := runReview(t, beforeAfter(fixturesDir, out)...)
		if code != 0 {
			t.Fatalf("clean run exit is %d: %s", code, stderr)
		}
		bundle, _ := decodeBundleFile(t, out)
		if bundle.Fixtures == nil || bundle.Fixtures.Count != 1 {
			t.Errorf("fixtures block is %+v, want the one fixture in the directory", bundle.Fixtures)
		}
		entries, err := os.ReadDir(fixturesDir)
		if err != nil {
			t.Fatalf("reading the fixtures directory: %v", err)
		}
		if len(entries) != 1 || entries[0].Name() != "case.json" {
			t.Errorf("fixtures directory entries are %v, want only case.json", entries)
		}
	})

	t.Run("bundle inside the fixtures directory through a symlink", func(t *testing.T) {
		fixturesDir := filepath.Join(dir, "fixtures-real")
		if err := os.Mkdir(fixturesDir, 0o700); err != nil {
			t.Fatalf("creating the fixtures directory: %v", err)
		}
		writeTestFile(t, fixturesDir, "case.json", `{"a":"x"}`)
		linkDir := filepath.Join(dir, "fixtures-link-dir")
		if err := os.Symlink(fixturesDir, linkDir); err != nil {
			t.Skipf("symlinks are unavailable: %v", err)
		}
		reportPath := filepath.Join(fixturesDir, "bundle.json")
		runProtected(t, beforeAfter(linkDir, reportPath), "-bundle-out must not be inside the -fixtures directory")
		if _, err := os.Lstat(reportPath); !os.IsNotExist(err) {
			t.Errorf("bundle target stat returned %v, want not exist", err)
		}
	})

	t.Run("bundle through a hard link to a fixture entry", func(t *testing.T) {
		fixturesDir := filepath.Join(dir, "fixtures-hardlink")
		if err := os.Mkdir(fixturesDir, 0o700); err != nil {
			t.Fatalf("creating the fixtures directory: %v", err)
		}
		caseFile := writeTestFile(t, fixturesDir, "case.json", `{"a":"x"}`)
		alias := filepath.Join(dir, "bundle-alias.json")
		if err := os.Link(caseFile, alias); err != nil {
			t.Skipf("hard links are unavailable: %v", err)
		}
		runProtected(t, beforeAfter(fixturesDir, alias), "-bundle-out must not resolve to the same file as -fixtures entry \"case.json\"")
		if written, err := os.ReadFile(caseFile); err != nil || string(written) != `{"a":"x"}` {
			t.Errorf("fixture case is %q (%v), want it unchanged", written, err)
		}
		if written, err := os.ReadFile(alias); err != nil || string(written) != `{"a":"x"}` {
			t.Errorf("bundle alias is %q (%v), want it unchanged", written, err)
		}
	})

	t.Run("bundle through a symlink inside the fixtures directory to an outside path", func(t *testing.T) {
		fixturesDir := filepath.Join(dir, "fixtures-entry-link")
		if err := os.Mkdir(fixturesDir, 0o700); err != nil {
			t.Fatalf("creating the fixtures directory: %v", err)
		}
		writeTestFile(t, fixturesDir, "case.json", `{"a":"x"}`)
		target := writeTestFile(t, dir, "outside-bundle.json", "keep")
		if err := os.Symlink(target, filepath.Join(fixturesDir, "linked.json")); err != nil {
			t.Skipf("symlinks are unavailable: %v", err)
		}
		runProtected(t, beforeAfter(fixturesDir, target), "-bundle-out must not resolve to the same file as -fixtures entry \"linked.json\"")
		if written, err := os.ReadFile(target); err != nil || string(written) != "keep" {
			t.Errorf("outside bundle target is %q (%v), want it unchanged", written, err)
		}
	})
}

func TestBundleOutRefusesExistingTarget(t *testing.T) {
	dir := t.TempDir()
	source := writeTestFile(t, dir, "spec.json", shiftSpec)
	out := writeTestFile(t, dir, "bundle.json", "existing content")
	code, stdout, stderr := runReview(t, "-source", source, "-bundle-out", out, "-error-format", "json")
	if code != 2 {
		t.Fatalf("exit is %d, want 2: %s", code, stderr)
	}
	if stdout != "" {
		t.Errorf("stdout is %q, want empty", stdout)
	}
	detail := decodeErrorPayload(t, stderr)
	if detail.Code != errorreport.CodeOutputExists || !strings.Contains(detail.Message, "already exists") {
		t.Errorf("error detail is %+v, want output-exists", detail)
	}
	written, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("reading existing target: %v", err)
	}
	if string(written) != "existing content" {
		t.Errorf("existing target changed to %q", written)
	}

	dirTarget := filepath.Join(dir, "existing-dir")
	if err := os.Mkdir(dirTarget, 0o700); err != nil {
		t.Fatalf("creating directory target: %v", err)
	}
	code, _, stderr = runReview(t, "-source", source, "-bundle-out", dirTarget)
	if code != 2 || !strings.Contains(stderr, "already exists") {
		t.Errorf("existing directory target gave exit %d stderr %q", code, stderr)
	}
}

func TestValidateBundleMode(t *testing.T) {
	dir := t.TempDir()
	source := writeTestFile(t, dir, "spec.json", shiftSpec)
	fixtures := writeTestFile(t, dir, "fixtures.json", `[{"name":"one","input":{"a":1}}]`)
	bundlePath := filepath.Join(dir, "bundle.json")
	code, _, stderr := runReview(t, "-source", source, "-fixtures", fixtures, "-before", source, "-after", source, "-bundle-out", bundlePath)
	if code != 0 {
		t.Fatalf("generation exit is %d: %s", code, stderr)
	}
	original, err := os.ReadFile(bundlePath)
	if err != nil {
		t.Fatalf("reading bundle: %v", err)
	}

	t.Run("valid", func(t *testing.T) {
		code, stdout, stderr := runReview(t, "-validate-bundle", bundlePath)
		if code != 0 {
			t.Fatalf("exit is %d: %s", code, stderr)
		}
		if stdout != string(original) {
			t.Error("validate-bundle did not write the validated bundle bytes to stdout")
		}
		if !json.Valid([]byte(stdout)) {
			t.Error("validated bundle bytes are not strict JSON")
		}
		if stderr != "" {
			t.Errorf("stderr is %q, want empty", stderr)
		}
	})

	t.Run("gateMismatch", func(t *testing.T) {
		tampered := resealBundle(t, original, func(root *golt.Object) {
			report := objectMember(t, objectMember(t, objectMember(t, root, "reports"), "verification"), "report")
			report.Set("gate", verify.GateUnverified)
		})
		badPath := writeTestFile(t, dir, "gate-tampered.json", string(tampered))
		code, stdout, stderr := runReview(t, "-validate-bundle", badPath)
		if code != 1 || stdout != "" {
			t.Fatalf("exit is %d stdout %q stderr %q", code, stdout, stderr)
		}
		if !strings.Contains(stderr, "goltreview: review: invalid bundle:") || !strings.Contains(stderr, "gate") {
			t.Errorf("stderr is %q, want a text invalid-bundle error about the gate", stderr)
		}
		code, _, stderr = runReview(t, "-validate-bundle", badPath, "-error-format", "json")
		if code != 1 {
			t.Fatalf("json exit is %d, want 1", code)
		}
		detail := decodeErrorPayload(t, stderr)
		if detail.Code != errorreport.CodeInvalidBundle || !strings.Contains(detail.Message, "gate") {
			t.Errorf("error detail is %+v, want invalid-bundle about the gate", detail)
		}
	})

	t.Run("malformed", func(t *testing.T) {
		badPath := writeTestFile(t, dir, "malformed-bundle.json", `{`)
		code, _, stderr := runReview(t, "-validate-bundle", badPath, "-error-format", "json")
		if code != 1 {
			t.Fatalf("exit is %d, want 1", code)
		}
		detail := decodeErrorPayload(t, stderr)
		if detail.Code != errorreport.CodeInvalidBundle || !strings.Contains(detail.Message, "decoding JSON") {
			t.Errorf("error detail is %+v, want invalid-bundle decoding JSON", detail)
		}
	})

	t.Run("rejectsNonStrictJSON", func(t *testing.T) {
		cases := []struct {
			name string
			data []byte
		}{
			{"leading line comment", append([]byte("// leading comment\n"), original...)},
			{"leading block comment", append([]byte("/* leading comment */\n"), original...)},
			{"leading byte order mark", append([]byte{0xEF, 0xBB, 0xBF}, original...)},
			{"trailing line comment", append(append([]byte(nil), original...), []byte("// trailing comment\n")...)},
		}
		for _, test := range cases {
			t.Run(test.name, func(t *testing.T) {
				name := strings.ReplaceAll(test.name, " ", "-") + ".json"
				badPath := writeTestFile(t, dir, "non-strict-"+name, string(test.data))
				code, stdout, stderr := runReview(t, "-validate-bundle", badPath, "-error-format", "json")
				if code != 1 || stdout != "" {
					t.Fatalf("exit is %d stdout %q stderr %q", code, stdout, stderr)
				}
				detail := decodeErrorPayload(t, stderr)
				if detail.Code != errorreport.CodeInvalidBundle || !strings.Contains(detail.Message, "decoding JSON") {
					t.Errorf("error detail is %+v, want invalid-bundle decoding JSON", detail)
				}
			})
		}
	})

	t.Run("acceptsNoGenerationInputs", func(t *testing.T) {
		tests := []struct {
			name string
			args []string
		}{
			{"source", []string{"-source", source}},
			{"bundle-out", []string{"-bundle-out", filepath.Join(dir, "new.json")}},
			{"input", []string{"-input", source}},
			{"before", []string{"-before", source}},
			{"after", []string{"-after", source}},
			{"fixtures", []string{"-fixtures", fixtures}},
			{"optimize", []string{"-optimize"}},
			{"lift", []string{"-lift"}},
			{"include-source-names", []string{"-include-source-names"}},
			{"include-fixture-names", []string{"-include-fixture-names"}},
			{"include-payloads", []string{"-include-payloads"}},
		}
		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				args := append([]string{"-validate-bundle", bundlePath}, test.args...)
				code, stdout, stderr := runReview(t, args...)
				if code != 2 || stdout != "" {
					t.Fatalf("exit is %d stdout %q stderr %q", code, stdout, stderr)
				}
				if !strings.Contains(stderr, "-validate-bundle cannot be combined with -"+test.name) {
					t.Errorf("stderr is %q, want the refusal naming -%s", stderr, test.name)
				}
			})
		}
	})

	t.Run("missingPath", func(t *testing.T) {
		code, _, stderr := runReview(t, "-validate-bundle", "")
		if code != 2 || !strings.Contains(stderr, "-validate-bundle requires a path") {
			t.Fatalf("empty path gave exit %d stderr %q", code, stderr)
		}
		code, _, stderr = runReview(t, "-validate-bundle", filepath.Join(dir, "absent.json"), "-error-format", "json")
		if code != 2 {
			t.Fatalf("absent path gave exit %d stderr %q", code, stderr)
		}
		if detail := decodeErrorPayload(t, stderr); detail.Code != errorreport.CodeIO {
			t.Errorf("error code is %q, want io-error", detail.Code)
		}
		code, _, stderr = runReview(t, "-validate-bundle", bundlePath, "extra")
		if code != 2 || !strings.Contains(stderr, "unexpected argument") {
			t.Fatalf("positional argument gave exit %d stderr %q", code, stderr)
		}
	})
}

func resealBundle(t *testing.T, data []byte, change func(*golt.Object)) []byte {
	t.Helper()
	value, err := golt.Decode(data)
	if err != nil {
		t.Fatalf("decoding bundle: %v", err)
	}
	root, ok := value.(*golt.Object)
	if !ok {
		t.Fatalf("bundle is %T, want an object", value)
	}
	change(root)
	root.Delete("bundleHash")
	hash, err := golt.CanonicalHash(root)
	if err != nil {
		t.Fatalf("hashing bundle: %v", err)
	}
	root.Set("bundleHash", hash)
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(root); err != nil {
		t.Fatalf("encoding bundle: %v", err)
	}
	return buffer.Bytes()
}

func decodeObject(t *testing.T, data []byte) *golt.Object {
	t.Helper()
	value, err := golt.Decode(data)
	if err != nil {
		t.Fatalf("decoding object: %v", err)
	}
	root, ok := value.(*golt.Object)
	if !ok {
		t.Fatalf("value is %T, want an object", value)
	}
	return root
}

func objectMember(t *testing.T, parent *golt.Object, key string) *golt.Object {
	t.Helper()
	value, present := parent.Get(key)
	if !present {
		t.Fatalf("member %q is missing", key)
	}
	nested, ok := value.(*golt.Object)
	if !ok {
		t.Fatalf("member %q is %T, want an object", key, value)
	}
	return nested
}
