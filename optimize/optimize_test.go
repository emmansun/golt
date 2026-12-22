package optimize_test

import (
	"encoding/json"
	"testing"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/golden"
	"github.com/emmansun/golt/mapping"
	"github.com/emmansun/golt/optimize"
	"github.com/emmansun/golt/verify"
)

func decodeString(t *testing.T, text string) any {
	t.Helper()
	value, err := golt.Decode([]byte(text))
	if err != nil {
		t.Fatalf("decode %q: %v", text, err)
	}
	return value
}

func fixturesFor(t *testing.T, inputs ...string) []mapping.Fixture {
	t.Helper()
	fixtures := make([]mapping.Fixture, 0, len(inputs))
	for index, input := range inputs {
		fixtures = append(fixtures, mapping.Fixture{
			Name:  "f" + string(rune('0'+index)),
			Input: decodeString(t, input),
		})
	}
	return fixtures
}

func candidateJSON(t *testing.T, proposal *optimize.Proposal) []byte {
	t.Helper()
	encoded, err := golt.CanonicalJSON(proposal.Candidate)
	if err != nil {
		t.Fatalf("encode candidate: %v", err)
	}
	return encoded
}

func requireVerified(t *testing.T, before, after []byte, fixtures []mapping.Fixture) {
	t.Helper()
	comparison, err := verify.CompareJSON(before, after, fixtures)
	if err != nil {
		t.Fatalf("compare: %v", err)
	}
	if comparison.Gate != verify.GateVerified {
		t.Fatalf("gate = %q, want verified:\n%s", comparison.Gate, comparison.Text())
	}
}

func passResult(t *testing.T, proposal *optimize.Proposal, name string) []optimize.PassResult {
	t.Helper()
	results := make([]optimize.PassResult, 0)
	for _, pass := range proposal.Passes {
		if pass.Name == name {
			results = append(results, pass)
		}
	}
	return results
}

func TestEmptyStepRemovesOnlyProvenIdentitySteps(t *testing.T) {
	spec := `[
		{"operation":"shift","spec":{"a":"b"}},
		{"operation":"modify-overwrite-beta","spec":{}},
		{"operation":"modify-default-beta","spec":{}},
		{"operation":"modify-define-beta","spec":{}},
		{"operation":"remove","spec":{}},
		{"operation":"default","spec":{}}
	]`
	input := []byte(spec)
	proposal, err := optimize.ProposeJSON(input, optimize.Options{})
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	if proposal.SchemaVersion != optimize.SchemaVersion {
		t.Fatalf("schemaVersion = %d", proposal.SchemaVersion)
	}
	if proposal.Before.SourceBytes != len(input) {
		t.Fatalf("before.sourceBytes = %d, want %d", proposal.Before.SourceBytes, len(input))
	}
	if proposal.After.SourceBytes != 0 {
		t.Fatalf("after.sourceBytes = %d, want omitted", proposal.After.SourceBytes)
	}
	if proposal.Before.Steps != 6 || proposal.After.Steps != 2 {
		t.Fatalf("steps %d -> %d, want 6 -> 2", proposal.Before.Steps, proposal.After.Steps)
	}
	if proposal.Candidate == nil {
		t.Fatal("expected a candidate")
	}
	applied := 0
	skipped := 0
	for _, result := range passResult(t, proposal, "empty-step") {
		switch result.Status {
		case optimize.PassApplied:
			applied++
		case optimize.PassSkipped:
			skipped++
			if result.Location != "$[5]" || result.Reason == "" {
				t.Fatalf("default empty step result = %+v", result)
			}
		default:
			t.Fatalf("unexpected status %q", result.Status)
		}
	}
	if applied != 4 || skipped != 1 {
		t.Fatalf("empty-step results applied=%d skipped=%d, want 4 and 1", applied, skipped)
	}
	after := candidateJSON(t, proposal)
	requireVerified(t, input, after, fixturesFor(t,
		`null`, `true`, `42`, `2.0`, `"text"`, `[]`, `[1,2]`, `{}`, `{"a":1}`, `{"a":{"c":[1]}}`))
	second, err := optimize.ProposeJSON(after, optimize.Options{})
	if err != nil {
		t.Fatalf("second propose: %v", err)
	}
	if second.Candidate != nil {
		t.Fatalf("second proposal changed the candidate again: %+v", second.Passes)
	}
}

func TestEmptyStepKeepsDefaultAndEmptyChain(t *testing.T) {
	defaultOnly := `[{"operation":"default","spec":{}},{"operation":"shift","spec":{"a":"b"}}]`
	proposal, err := optimize.ProposeJSON([]byte(defaultOnly), optimize.Options{})
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	if proposal.Candidate != nil {
		t.Fatalf("default empty spec must not be removed: %+v", proposal.Passes)
	}
	results := passResult(t, proposal, "empty-step")
	if len(results) != 1 || results[0].Status != optimize.PassSkipped || results[0].Reason == "" {
		t.Fatalf("default empty step results = %+v", results)
	}

	allEmpty := `[{"operation":"remove","spec":{}},{"operation":"modify-overwrite-beta","spec":{}}]`
	proposal, err = optimize.ProposeJSON([]byte(allEmpty), optimize.Options{})
	if err != nil {
		t.Fatalf("propose all empty: %v", err)
	}
	if proposal.Candidate != nil {
		t.Fatalf("candidate must be omitted when every step would be removed: %+v", proposal.Passes)
	}
	foundReason := false
	for _, result := range passResult(t, proposal, "empty-step") {
		if result.Status == optimize.PassSkipped && result.Reason == "removing every step would leave an empty chain" {
			foundReason = true
		}
	}
	if !foundReason {
		t.Fatalf("missing empty chain reason: %+v", proposal.Passes)
	}
}

func TestMergeStepsAppliesDisjointLiteralRuns(t *testing.T) {
	spec := `[
		{"operation":"remove","spec":{"a":""}},
		{"operation":"remove","spec":{"b":{"c":""}}},
		{"operation":"shift","spec":{"x":"y"}},
		{"operation":"default","spec":{"a":1,"nested":{"x":"v"}}},
		{"operation":"default","spec":{"b":true,"nested":{"y":[1,2]}}}
	]`
	input := []byte(spec)
	proposal, err := optimize.ProposeJSON(input, optimize.Options{})
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	if proposal.Candidate == nil {
		t.Fatalf("expected a candidate: %+v", proposal.Passes)
	}
	if proposal.After.Steps != 3 {
		t.Fatalf("after steps = %d, want 3", proposal.After.Steps)
	}
	results := passResult(t, proposal, "merge-steps")
	if len(results) != 2 {
		t.Fatalf("merge results = %+v", results)
	}
	for _, result := range results {
		if result.Status != optimize.PassApplied {
			t.Fatalf("merge result = %+v", result)
		}
	}
	after := candidateJSON(t, proposal)
	requireVerified(t, input, after, fixturesFor(t,
		`null`, `true`, `3`, `"x"`, `[]`, `{}`, `{"a":9,"b":null,"nested":{"x":5}}`,
		`{"nested":null}`, `{"nested":{"y":[9]}}`, `{"a":{"keep":1},"nested":{"x":0,"y":[]}}`))
	second, err := optimize.ProposeJSON(after, optimize.Options{})
	if err != nil {
		t.Fatalf("second propose: %v", err)
	}
	if second.Candidate != nil {
		t.Fatalf("second proposal changed the candidate again: %+v", second.Passes)
	}
	// The merged default keeps the first member order and appends new keys.
	decoded, err := golt.Decode(after)
	if err != nil {
		t.Fatalf("decode candidate: %v", err)
	}
	steps := decoded.(*golt.Array)
	mergedValue, _ := steps.At(2)
	mergedStep := mergedValue.(*golt.Object)
	defaultSpecValue, _ := mergedStep.Get("spec")
	defaultSpec := defaultSpecValue.(*golt.Object)
	if got := defaultSpec.Keys(); len(got) != 3 || got[0] != "a" || got[1] != "nested" || got[2] != "b" {
		t.Fatalf("merged default keys = %v", got)
	}
}

func TestMergeStepsRejectsUnprovenForms(t *testing.T) {
	cases := []struct {
		name   string
		spec   string
		reason string
	}{
		{
			name:   "overlap",
			spec:   `[{"operation":"default","spec":{"a":1}},{"operation":"default","spec":{"b":2,"a":3}}]`,
			reason: "target path a overlaps across adjacent steps",
		},
		{
			name:   "wildcard",
			spec:   `[{"operation":"remove","spec":{"*":""}},{"operation":"remove","spec":{"b":""}}]`,
			reason: `key "*" is not a plain literal key`,
		},
		{
			name:   "escape",
			spec:   `[{"operation":"remove","spec":{"a\\.b":""}},{"operation":"remove","spec":{"c":""}}]`,
			reason: `key "a\\.b" is not a plain literal key`,
		},
		{
			name:   "array index",
			spec:   `[{"operation":"remove","spec":{"0":""}},{"operation":"remove","spec":{"b":""}}]`,
			reason: `key "0" is not a plain literal key`,
		},
		{
			name:   "empty spec",
			spec:   `[{"operation":"default","spec":{}},{"operation":"default","spec":{"a":1}}]`,
			reason: "spec is an empty object",
		},
		{
			name:   "extra fields",
			spec:   `[{"operation":"remove","spec":{"a":""},"id":"x"},{"operation":"remove","spec":{"b":""}}]`,
			reason: "step has fields other than operation and spec",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			proposal, err := optimize.ProposeJSON([]byte(testCase.spec), optimize.Options{})
			if err != nil {
				t.Fatalf("propose: %v", err)
			}
			if proposal.Candidate != nil {
				t.Fatalf("candidate must be omitted: %+v", proposal.Passes)
			}
			results := passResult(t, proposal, "merge-steps")
			if len(results) != 1 || results[0].Status != optimize.PassSkipped || results[0].Reason != testCase.reason {
				t.Fatalf("results = %+v, want skipped %q", results, testCase.reason)
			}
		})
	}
}

func TestProposeReportsAndErrors(t *testing.T) {
	proposal, err := optimize.ProposeJSON([]byte(`[{"operation":"shift","spec":{"a":"b"}}]`), optimize.Options{})
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	if proposal.Candidate != nil {
		t.Fatalf("candidate must be omitted for a spec with no rewrite")
	}
	for _, pass := range proposal.Passes {
		if pass.Status != optimize.PassSkipped || pass.Reason != "no matching steps" || pass.Location != "$" {
			t.Fatalf("pass = %+v", pass)
		}
	}
	if proposal.Before.Steps != 1 || proposal.After.Steps != 1 || proposal.Before.SourceBytes == 0 {
		t.Fatalf("stats = %+v -> %+v", proposal.Before, proposal.After)
	}
	if proposal.Text() == "" {
		t.Fatal("expected text summary")
	}

	if _, err := optimize.ProposeJSON([]byte(`{"not":"a spec"}`), optimize.Options{}); err == nil {
		t.Fatal("expected error for a non-spec value")
	}
	if _, err := optimize.ProposeJSON([]byte(`[{`), optimize.Options{}); err == nil {
		t.Fatal("expected decode error")
	} else if _, ok := mapping.AsError(err); !ok {
		t.Fatalf("decode error should carry a structured code: %v", err)
	}
	if _, err := optimize.ProposeJSON([]byte(`[{"operation":"missing","spec":{}}]`), optimize.Options{}); err == nil {
		t.Fatal("expected compile error")
	}
}

func TestProposalJSONShape(t *testing.T) {
	proposal, err := optimize.ProposeJSON([]byte(`[{"operation":"remove","spec":{}}]`), optimize.Options{})
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	encoded, err := json.Marshal(proposal)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded["schemaVersion"] != float64(optimize.SchemaVersion) {
		t.Fatalf("schemaVersion missing: %s", encoded)
	}
	if _, present := decoded["candidate"]; present {
		t.Fatalf("candidate must be omitted: %s", encoded)
	}
	passes, ok := decoded["passes"].([]any)
	if !ok || len(passes) == 0 {
		t.Fatalf("passes missing: %s", encoded)
	}
}

func TestGoldenCorpusCandidatesStayEquivalent(t *testing.T) {
	records, err := golden.Load("../testdata/golden.jsonl")
	if err != nil {
		t.Fatalf("load golden: %v", err)
	}
	// Every non-error record is prefixed with an empty remove step so that
	// each record yields an applied rewrite and the strict comparison runs on
	// the corpus input. chainr records already carry a chain array.
	const prefix = `{"operation":"remove","spec":{}},`
	checked := 0
	for _, record := range records {
		if record.ExpectError || len(record.Context) > 0 {
			continue
		}
		var chain []byte
		if record.Op == "chainr" {
			if len(record.Spec) == 0 || record.Spec[0] != '[' {
				t.Fatalf("%s: chainr spec is not an array: %s", record.ID, record.Spec)
			}
			chain = append([]byte("["+prefix), record.Spec[1:]...)
		} else {
			chain = []byte("[{\"operation\":" + string(mustJSONString(t, record.Op)) + ",\"spec\":" + string(record.Spec) + "}]")
			chain = append([]byte("["+prefix), chain[1:]...)
		}
		proposal, err := optimize.ProposeJSON(chain, optimize.Options{})
		if err != nil {
			t.Fatalf("%s: propose: %v", record.ID, err)
		}
		if proposal.Candidate == nil {
			t.Fatalf("%s: expected the empty step to be removed: %+v", record.ID, proposal.Passes)
		}
		input, err := record.InputValue()
		if err != nil {
			t.Fatalf("%s: decode input: %v", record.ID, err)
		}
		after := candidateJSON(t, proposal)
		comparison, err := verify.CompareJSON(chain, after, []mapping.Fixture{{Name: record.ID, Input: input}})
		if err != nil {
			t.Fatalf("%s: compare: %v", record.ID, err)
		}
		if comparison.Gate != verify.GateVerified {
			t.Fatalf("%s: candidate differs:\n%s", record.ID, comparison.Text())
		}
		checked++
	}
	if checked == 0 {
		t.Fatal("golden corpus produced no optimized candidates to check")
	}
}

func mustJSONString(t *testing.T, value string) []byte {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal string: %v", err)
	}
	return encoded
}
