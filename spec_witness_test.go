package golt

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// checkWitnessReport verifies the reportHash is the canonical hash of the report
// content and compares the rest of the report with want, without the hash.
func checkWitnessReport(t *testing.T, want string, report *SpecWitnessReport) {
	t.Helper()
	recomputed, err := specWitnessReportHash(report)
	if err != nil {
		t.Fatalf("recomputing the report hash: %v", err)
	}
	if report.ReportHash == "" || report.ReportHash != recomputed {
		t.Errorf("reportHash is %q, want %q", report.ReportHash, recomputed)
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("rendering the report: %v", err)
	}
	rendered, err := Decode(encoded)
	if err != nil {
		t.Fatalf("decoding the rendered report: %v", err)
	}
	object, ok := rendered.(*Object)
	if !ok {
		t.Fatalf("rendered report is %T, want an object", rendered)
	}
	if !object.Delete("reportHash") {
		t.Fatal("rendered report has no reportHash member")
	}
	checkDocument(t, want, object)
}

// TestSpecWitnessesFirstStepLiteralRules: with no fixtures every literal rule of
// the first step gets a traced minimal input, and a later step that reports no
// rules is listed as unmeasured without being called unreachable.
func TestSpecWitnessesFirstStepLiteralRules(t *testing.T) {
	spec := `[
		{"operation":"shift","spec":{"a":"x","b":"y","nested":{"deep":"out"}}},
		{"operation":"default","spec":{"z":0}}
	]`
	report, err := SpecWitnessesJSON([]byte(spec), nil)
	if err != nil {
		t.Fatalf("SpecWitnessesJSON failed: %v", err)
	}
	checkWitnessReport(t, `{
		"schemaVersion": 1,
		"witnesses": [
			{"step": 0, "operation": "shift", "rule": "$.a", "input": {"a": "x"}},
			{"step": 0, "operation": "shift", "rule": "$.b", "input": {"b": "x"}},
			{"step": 0, "operation": "shift", "rule": "$.nested.deep", "input": {"nested": {"deep": "x"}}}
		],
		"unmeasured": [
			{"step": 1, "operation": "default", "reason": "no-rule-attribution"}
		]
	}`, report)

	const wantText = "witnesses: 3\n" +
		"  step 0 shift $.a: {\"a\":\"x\"}\n" +
		"  step 0 shift $.b: {\"b\":\"x\"}\n" +
		"  step 0 shift $.nested.deep: {\"nested\":{\"deep\":\"x\"}}\n" +
		"unmeasured: 1\n" +
		"  step 1 default: no-rule-attribution\n"
	if text := report.Text(); text != wantText {
		t.Errorf("text is:\n%s\nwant:\n%s", text, wantText)
	}

	// The generated witnesses really cover their rules: tracing them leaves no
	// unused rule of the first step.
	chain := traceChain(t, spec)
	for _, witness := range report.Witnesses {
		trace, err := chain.Trace(witness.Input, nil)
		if err != nil {
			t.Fatalf("tracing witness %s failed: %v", witness.Rule, err)
		}
		if !traceCoversRule(trace, 0, witness.Rule) {
			t.Errorf("witness %s does not cover its rule", witness.Rule)
		}
	}
}

// TestSpecWitnessesSkipsCoveredRules: rules a supplied fixture already covers
// produce no witness, and when every rule is covered the witness list is empty
// rather than null.
func TestSpecWitnessesSkipsCoveredRules(t *testing.T) {
	const spec = `[{"operation":"shift","spec":{"a":"x","b":"y","nested":{"deep":"out"}}}]`

	partial, err := SpecWitnessesJSON([]byte(spec), []Fixture{
		{Name: "a", Input: decodeDocument(t, `{"a":"x"}`)},
	})
	if err != nil {
		t.Fatalf("SpecWitnessesJSON failed: %v", err)
	}
	checkWitnessReport(t, `{
		"schemaVersion": 1,
		"witnesses": [
			{"step": 0, "operation": "shift", "rule": "$.b", "input": {"b": "x"}},
			{"step": 0, "operation": "shift", "rule": "$.nested.deep", "input": {"nested": {"deep": "x"}}}
		]
	}`, partial)

	covered, err := SpecWitnessesJSON([]byte(spec), []Fixture{
		{Name: "all", Input: decodeDocument(t, `{"a":1,"b":2,"nested":{"deep":3}}`)},
	})
	if err != nil {
		t.Fatalf("SpecWitnessesJSON failed: %v", err)
	}
	if covered.Witnesses == nil || len(covered.Witnesses) != 0 {
		t.Errorf("witnesses is %+v, want an empty list", covered.Witnesses)
	}
	if len(covered.Gaps) != 0 || len(covered.Unmeasured) != 0 {
		t.Errorf("gaps %+v and unmeasured %+v, want none", covered.Gaps, covered.Unmeasured)
	}
	checkWitnessReport(t, `{"schemaVersion": 1, "witnesses": []}`, covered)
	if text := covered.Text(); text != "witnesses: none\n" {
		t.Errorf("text is %q, want witnesses: none", text)
	}
}

// TestSpecWitnessesClassifiesUnsupportedPaths: first-step rules whose left hand
// side uses a star, an alternation or a constant are listed as unmeasured with
// reason unsupported-path, while the literal rule beside them still gets a
// witness.
func TestSpecWitnessesClassifiesUnsupportedPaths(t *testing.T) {
	const spec = `[{"operation":"shift","spec":{"*":"any","b|b2":"y","#(yes)":"lit","c":"w"}}]`
	report, err := SpecWitnessesJSON([]byte(spec), nil)
	if err != nil {
		t.Fatalf("SpecWitnessesJSON failed: %v", err)
	}
	checkWitnessReport(t, `{
		"schemaVersion": 1,
		"witnesses": [
			{"step": 0, "operation": "shift", "rule": "$.c", "input": {"c": "x"}}
		],
		"unmeasured": [
			{"step": 0, "operation": "shift", "rule": "$.*", "reason": "unsupported-path"},
			{"step": 0, "operation": "shift", "rule": "$.b", "reason": "unsupported-path"},
			{"step": 0, "operation": "shift", "rule": "$.b2", "reason": "unsupported-path"},
			{"step": 0, "operation": "shift", "rule": "$.#(yes)", "reason": "unsupported-path"}
		]
	}`, report)
}

// TestSpecWitnessesWildcardCandidateIsAGap: an "[]" segment is a supported
// candidate, but the generated input is still traced, and when it does not make
// the rule match the target is reported as a gap instead of a witness.
func TestSpecWitnessesWildcardCandidateIsAGap(t *testing.T) {
	const spec = `[{"operation":"shift","spec":{"arr":{"[]":"out"}}}]`
	report, err := SpecWitnessesJSON([]byte(spec), nil)
	if err != nil {
		t.Fatalf("SpecWitnessesJSON failed: %v", err)
	}
	if len(report.Witnesses) != 0 {
		t.Fatalf("witnesses is %+v, want none", report.Witnesses)
	}
	if len(report.Gaps) != 1 {
		t.Fatalf("gaps is %+v, want one", report.Gaps)
	}
	gap := report.Gaps[0]
	if gap.Step != 0 || gap.Operation != "shift" {
		t.Errorf("gap is %+v, want step 0 shift", gap)
	}
	if gap.Code != SpecWitnessNotCovered {
		t.Errorf("gap code is %q, want %q", gap.Code, SpecWitnessNotCovered)
	}
	if !strings.HasSuffix(gap.Rule, "[]") {
		t.Errorf("gap rule is %q, want it to end in []", gap.Rule)
	}
	if !strings.Contains(report.Text(), "gaps: 1\n") {
		t.Errorf("text does not report the gap:\n%s", report.Text())
	}
}

// TestSpecWitnessesLaterStepsReachThroughEarlierShifts: a later shift rule is
// reached by inverting the literal output path of an earlier shift rule, and a
// later modify rule is reached through the earlier steps that feed it. Every
// witness is still traced through the compiled chain.
func TestSpecWitnessesLaterStepsReachThroughEarlierShifts(t *testing.T) {
	const spec = `[
		{"operation":"shift","spec":{"a":"x"}},
		{"operation":"shift","spec":{"x":"y"}},
		{"operation":"modify-overwrite-beta","spec":{"y":"=toInteger"}}
	]`
	report, err := SpecWitnessesJSON([]byte(spec), nil)
	if err != nil {
		t.Fatalf("SpecWitnessesJSON failed: %v", err)
	}
	checkWitnessReport(t, `{
		"schemaVersion": 1,
		"witnesses": [
			{"step": 0, "operation": "shift", "rule": "$.a", "input": {"a": "x"}},
			{"step": 1, "operation": "shift", "rule": "$.x", "input": {"a": "x"}},
			{"step": 2, "operation": "modify-overwrite-beta", "rule": "$.y", "input": {"a": "x"}}
		]
	}`, report)

	chain := traceChain(t, spec)
	for _, witness := range report.Witnesses {
		trace, err := chain.Trace(witness.Input, nil)
		if err != nil {
			t.Fatalf("tracing witness %s (step %d) failed: %v", witness.Rule, witness.Step, err)
		}
		if !traceCoversRule(trace, witness.Step, witness.Rule) {
			t.Errorf("witness %s (step %d) does not cover its rule", witness.Rule, witness.Step)
		}
	}

	covered, err := SpecWitnessesJSON([]byte(spec), []Fixture{
		{Name: "one", Input: decodeDocument(t, `{"a":"2"}`)},
	})
	if err != nil {
		t.Fatalf("SpecWitnessesJSON failed: %v", err)
	}
	if len(covered.Witnesses) != 0 || len(covered.Gaps) != 0 || len(covered.Unmeasured) != 0 {
		t.Errorf("covered report is %+v, want no witnesses, gaps or unmeasured targets", covered)
	}
}

// TestSpecWitnessesLaterStepUnsupportedPath: when the only earlier rule that
// could produce the required path is itself unsupported, the later rule is
// listed as unmeasured with reason unsupported-path rather than guessed.
func TestSpecWitnessesLaterStepUnsupportedPath(t *testing.T) {
	const spec = `[
		{"operation":"shift","spec":{"*":"tmp"}},
		{"operation":"shift","spec":{"tmp":"out"}}
	]`
	report, err := SpecWitnessesJSON([]byte(spec), nil)
	if err != nil {
		t.Fatalf("SpecWitnessesJSON failed: %v", err)
	}
	checkWitnessReport(t, `{
		"schemaVersion": 1,
		"witnesses": [],
		"unmeasured": [
			{"step": 0, "operation": "shift", "rule": "$.*", "reason": "unsupported-path"},
			{"step": 1, "operation": "shift", "rule": "$.tmp", "reason": "unsupported-path"}
		]
	}`, report)
}

// TestSpecWitnessesLaterStepNotCoveredGap: when no earlier rule produces the
// required path, the pass-through guess is still traced and a rule the guess
// does not cover becomes a gap with code not-covered.
func TestSpecWitnessesLaterStepNotCoveredGap(t *testing.T) {
	const spec = `[
		{"operation":"shift","spec":{"a":"b"}},
		{"operation":"shift","spec":{"missing":"out"}}
	]`
	report, err := SpecWitnessesJSON([]byte(spec), nil)
	if err != nil {
		t.Fatalf("SpecWitnessesJSON failed: %v", err)
	}
	checkWitnessReport(t, `{
		"schemaVersion": 1,
		"witnesses": [
			{"step": 0, "operation": "shift", "rule": "$.a", "input": {"a": "x"}}
		],
		"gaps": [
			{"step": 1, "operation": "shift", "rule": "$.missing", "code": "not-covered", "reason": "generated input did not cover the target when traced"}
		]
	}`, report)
}

// TestSpecWitnessesLaterStepTraceFailedGap: a later rule whose candidate input
// fails to trace is a gap with code trace-failed, not a witness.
func TestSpecWitnessesLaterStepTraceFailedGap(t *testing.T) {
	const spec = `[
		{"operation":"default","spec":{"other":0}},
		{"operation":"shift","spec":{"arr":"arr[]"}},
		{"operation":"cardinality","spec":{"arr":{"*":"ONE"}}}
	]`
	report, err := SpecWitnessesJSON([]byte(spec), nil)
	if err != nil {
		t.Fatalf("SpecWitnessesJSON failed: %v", err)
	}
	if len(report.Witnesses) != 0 {
		t.Fatalf("witnesses is %+v, want none", report.Witnesses)
	}
	if len(report.Gaps) != 1 || report.Gaps[0].Step != 1 || report.Gaps[0].Rule != "$.arr" || report.Gaps[0].Code != SpecWitnessTraceFailed {
		t.Fatalf("gaps is %+v, want a trace-failed gap for step 1 $.arr", report.Gaps)
	}
	if len(report.Unmeasured) != 2 {
		t.Fatalf("unmeasured is %+v, want the default and cardinality steps", report.Unmeasured)
	}
	for _, target := range report.Unmeasured {
		if target.Reason != UnmeasuredNoRuleAttribution {
			t.Errorf("unmeasured target is %+v, want no-rule-attribution", target)
		}
	}
}

// TestSpecWitnessesChainDepthBudget: a rule deeper than the chain-depth budget
// is listed as unmeasured with reason budget-exhausted instead of being called
// unreachable.
func TestSpecWitnessesChainDepthBudget(t *testing.T) {
	steps := make([]string, 0, specWitnessMaxChainDepth+2)
	for range specWitnessMaxChainDepth + 1 {
		steps = append(steps, `{"operation":"shift","spec":{"a":"a"}}`)
	}
	steps = append(steps, `{"operation":"shift","spec":{"late":"out"}}`)
	spec := "[" + strings.Join(steps, ",") + "]"
	report, err := SpecWitnessesJSON([]byte(spec), nil)
	if err != nil {
		t.Fatalf("SpecWitnessesJSON failed: %v", err)
	}
	if len(report.Gaps) != 0 {
		t.Errorf("gaps is %+v, want none", report.Gaps)
	}
	if len(report.Witnesses) != specWitnessMaxChainDepth+1 {
		t.Errorf("witnesses has %d entries, want %d", len(report.Witnesses), specWitnessMaxChainDepth+1)
	}
	deep := specWitnessMaxChainDepth + 1
	if len(report.Unmeasured) != 1 {
		t.Fatalf("unmeasured is %+v, want the deep rule only", report.Unmeasured)
	}
	target := report.Unmeasured[0]
	if target.Step != deep || target.Rule != "$.late" || target.Reason != UnmeasuredBudgetExhausted {
		t.Errorf("unmeasured target is %+v, want step %d $.late budget-exhausted", target, deep)
	}
}

// TestSpecWitnessesCandidateBudget: when the backward search generates more
// candidates than its budget for one target, the target is listed as unmeasured
// with reason budget-exhausted and no gap is emitted for the candidates tried.
func TestSpecWitnessesCandidateBudget(t *testing.T) {
	rules := make([]string, 0, specWitnessMaxSearchCandidates+1)
	for index := 0; index <= specWitnessMaxSearchCandidates; index++ {
		rules = append(rules, fmt.Sprintf(`"k%d":"tmp"`, index))
	}
	spec := `[{"operation":"shift","spec":{` + strings.Join(rules, ",") + `}},` +
		`{"operation":"shift","spec":{"tmp":"other"}},` +
		`{"operation":"shift","spec":{"tmp":"out"}}]`
	report, err := SpecWitnessesJSON([]byte(spec), nil)
	if err != nil {
		t.Fatalf("SpecWitnessesJSON failed: %v", err)
	}
	if len(report.Gaps) != 0 {
		t.Errorf("gaps is %+v, want none", report.Gaps)
	}
	if len(report.Witnesses) != specWitnessMaxSearchCandidates+2 {
		t.Errorf("witnesses has %d entries, want %d", len(report.Witnesses), specWitnessMaxSearchCandidates+2)
	}
	if len(report.Unmeasured) != 1 {
		t.Fatalf("unmeasured is %+v, want the unreachable third step only", report.Unmeasured)
	}
	target := report.Unmeasured[0]
	if target.Step != 2 || target.Rule != "$.tmp" || target.Reason != UnmeasuredBudgetExhausted {
		t.Errorf("unmeasured target is %+v, want step 2 $.tmp budget-exhausted", target)
	}
}

// TestSpecWitnessesRepeatedBranchesConverge: repeated branches that reach the
// same earlier states and inputs share one search sub-tree instead of
// multiplying combinatorially across every step.
func TestSpecWitnessesRepeatedBranchesConverge(t *testing.T) {
	keys := []string{"a0", "a1", "a2", "a3", "a4", "a5", "a6", "a7"}
	outputs := make([]string, 0, len(keys))
	for _, key := range keys {
		outputs = append(outputs, `"`+key+`"`)
	}
	rules := make([]string, 0, len(keys))
	for _, key := range keys {
		rules = append(rules, fmt.Sprintf(`"%s":[%s]`, key, strings.Join(outputs, ",")))
	}
	branch := `{"operation":"shift","spec":{` + strings.Join(rules, ",") + `}}`
	steps := make([]string, 0, specWitnessMaxChainDepth+1)
	for range specWitnessMaxChainDepth {
		steps = append(steps, branch)
	}
	steps = append(steps, `{"operation":"shift","spec":{"a0":"final"}}`)
	report, err := SpecWitnessesJSON([]byte("["+strings.Join(steps, ",")+"]"), nil)
	if err != nil {
		t.Fatalf("SpecWitnessesJSON failed: %v", err)
	}
	if len(report.Unmeasured) != 0 {
		t.Errorf("unmeasured is %+v, want none", report.Unmeasured)
	}
	found := false
	for _, witness := range report.Witnesses {
		if witness.Step == specWitnessMaxChainDepth && witness.Rule == "$.a0" {
			found = true
			checkDocument(t, `{"a0": "x"}`, witness.Input)
		}
	}
	if !found {
		t.Errorf("witnesses are %+v, want a witness for step %d $.a0", report.Witnesses, specWitnessMaxChainDepth)
	}
	if want := specWitnessMaxChainDepth*len(keys) + 1; len(report.Witnesses) != want {
		t.Errorf("witnesses has %d entries, want %d", len(report.Witnesses), want)
	}
}

// TestSpecWitnessesTraceFailedGap: a candidate whose trace fails on a later
// step is reported as a gap with code trace-failed, not as a witness and not as
// an error of the call.
func TestSpecWitnessesTraceFailedGap(t *testing.T) {
	const spec = `[
		{"operation":"shift","spec":{"a":"arr[]"}},
		{"operation":"cardinality","spec":{"arr":{"*":"ONE"}}}
	]`
	report, err := SpecWitnessesJSON([]byte(spec), nil)
	if err != nil {
		t.Fatalf("SpecWitnessesJSON failed: %v", err)
	}
	if len(report.Witnesses) != 0 {
		t.Fatalf("witnesses is %+v, want none", report.Witnesses)
	}
	if len(report.Gaps) != 1 {
		t.Fatalf("gaps is %+v, want one", report.Gaps)
	}
	gap := report.Gaps[0]
	if gap.Rule != "$.a" || gap.Code != SpecWitnessTraceFailed {
		t.Errorf("gap is %+v, want rule $.a code %s", gap, SpecWitnessTraceFailed)
	}
	if !strings.Contains(gap.Reason, "cardinality") {
		t.Errorf("gap reason is %q, want the cardinality failure", gap.Reason)
	}
	if len(report.Unmeasured) != 1 || report.Unmeasured[0].Operation != "cardinality" ||
		report.Unmeasured[0].Reason != UnmeasuredNoRuleAttribution {
		t.Errorf("unmeasured is %+v, want the cardinality step as no-rule-attribution", report.Unmeasured)
	}
}

// TestSpecWitnessesModifierPaths: a modify-* first step enumerates its rules the
// way the modifier compiles them: nested members, a trailing "?" stripped, and
// an empty object treated as a value rather than a composite.
func TestSpecWitnessesModifierPaths(t *testing.T) {
	const spec = `[
		{"operation":"modify-overwrite-beta","spec":{"a":"=toInteger","nested":{"b":"=toString"},"c?":"=toInteger","empty":{}}}
	]`
	report, err := SpecWitnessesJSON([]byte(spec), nil)
	if err != nil {
		t.Fatalf("SpecWitnessesJSON failed: %v", err)
	}
	checkWitnessReport(t, `{
		"schemaVersion": 1,
		"witnesses": [
			{"step": 0, "operation": "modify-overwrite-beta", "rule": "$.a", "input": {"a": "x"}},
			{"step": 0, "operation": "modify-overwrite-beta", "rule": "$.nested.b", "input": {"nested": {"b": "x"}}},
			{"step": 0, "operation": "modify-overwrite-beta", "rule": "$.c", "input": {"c": "x"}},
			{"step": 0, "operation": "modify-overwrite-beta", "rule": "$.empty", "input": {"empty": "x"}}
		]
	}`, report)
}

// TestSpecWitnessesEscapedLiteralKey: an escaped dot in a spec key names a
// member whose key contains a dot; the witness spells that member and matches
// the rule.
func TestSpecWitnessesEscapedLiteralKey(t *testing.T) {
	const spec = `[{"operation":"shift","spec":{"a\\.b":"out"}}]`
	report, err := SpecWitnessesJSON([]byte(spec), nil)
	if err != nil {
		t.Fatalf("SpecWitnessesJSON failed: %v", err)
	}
	checkWitnessReport(t, `{
		"schemaVersion": 1,
		"witnesses": [
			{"step": 0, "operation": "shift", "rule": "$.a\\.b", "input": {"a.b": "x"}}
		]
	}`, report)
}

// TestSpecWitnessesInvalidFixtures: fixture names must be non-empty and unique,
// and a fixture whose trace fails is refused with a FixtureError that carries
// the fixture name and the underlying failure.
func TestSpecWitnessesInvalidFixtures(t *testing.T) {
	const spec = `[{"operation":"shift","spec":{"a":"x"}}]`

	_, err := SpecWitnessesJSON([]byte(spec), []Fixture{{Name: "", Input: decodeDocument(t, `{}`)}})
	var fixtureErr *FixtureError
	if !errors.As(err, &fixtureErr) {
		t.Fatalf("empty fixture name returned %v, want a *FixtureError", err)
	}
	if !strings.HasPrefix(fixtureErr.Message, "invalid-fixture: ") {
		t.Errorf("message is %q, want the invalid-fixture prefix", fixtureErr.Message)
	}

	_, err = SpecWitnessesJSON([]byte(spec), []Fixture{
		{Name: "dup", Input: decodeDocument(t, `{"a":1}`)},
		{Name: "dup", Input: decodeDocument(t, `{"a":2}`)},
	})
	fixtureErr = nil
	if !errors.As(err, &fixtureErr) {
		t.Fatalf("duplicate fixture names returned %v, want a *FixtureError", err)
	}
	if fixtureErr.Fixture != "dup" || !strings.Contains(fixtureErr.Message, `duplicate fixture name "dup"`) {
		t.Errorf("error is %+v, want a duplicate fixture named dup", fixtureErr)
	}

	const failing = `[
		{"operation":"shift","spec":{"a":"arr[]"}},
		{"operation":"cardinality","spec":{"arr":{"*":"ONE"}}}
	]`
	_, err = SpecWitnessesJSON([]byte(failing), []Fixture{
		{Name: "boom", Input: decodeDocument(t, `{"a":"x"}`)},
	})
	fixtureErr = nil
	if !errors.As(err, &fixtureErr) {
		t.Fatalf("failing fixture returned %v, want a *FixtureError", err)
	}
	if fixtureErr.Fixture != "boom" || fixtureErr.Err == nil {
		t.Errorf("error is %+v, want fixture boom with an underlying error", fixtureErr)
	}
	if !strings.Contains(fixtureErr.Message, `invalid-fixture: fixture "boom":`) {
		t.Errorf("message is %q, want the invalid-fixture prefix naming boom", fixtureErr.Message)
	}
}

// TestSpecWitnessesJSONErrors: malformed JSON and a spec that does not compile
// are errors, and fixture problems keep their FixtureError type.
func TestSpecWitnessesJSONErrors(t *testing.T) {
	_, err := SpecWitnessesJSON([]byte(`[`), nil)
	if err == nil || !strings.HasPrefix(err.Error(), "golt: decoding spec: ") {
		t.Errorf("malformed JSON returned %v, want a decoding error", err)
	}
	var fixtureErr *FixtureError
	if errors.As(err, &fixtureErr) {
		t.Errorf("malformed JSON returned a *FixtureError: %v", err)
	}

	_, err = SpecWitnessesJSON([]byte(`[{"operation":"nope","spec":{}}]`), nil)
	if err == nil {
		t.Fatal("an unknown operation compiled, want an error")
	}
	if errors.As(err, &fixtureErr) {
		t.Errorf("unknown operation returned a *FixtureError: %v", err)
	}
}

// TestSpecWitnessesReportHash: the report carries a deterministic canonical
// hash of its content that changes when the witnesses, gaps or unmeasured
// targets change and does not depend on fixture names.
func TestSpecWitnessesReportHash(t *testing.T) {
	const spec = `[{"operation":"shift","spec":{"a":"x","b":"y"}}]`
	first, err := SpecWitnessesJSON([]byte(spec), nil)
	if err != nil {
		t.Fatalf("SpecWitnessesJSON failed: %v", err)
	}
	second, err := SpecWitnessesJSON([]byte(spec), nil)
	if err != nil {
		t.Fatalf("SpecWitnessesJSON failed again: %v", err)
	}
	if len(first.ReportHash) != 64 || strings.Trim(first.ReportHash, "0123456789abcdef") != "" {
		t.Fatalf("reportHash is %q, want 64 lowercase hex characters", first.ReportHash)
	}
	if first.ReportHash != second.ReportHash {
		t.Errorf("reportHash is not deterministic: %q then %q", first.ReportHash, second.ReportHash)
	}
	recomputed, err := specWitnessReportHash(first)
	if err != nil {
		t.Fatalf("recomputing the report hash: %v", err)
	}
	if recomputed != first.ReportHash {
		t.Errorf("reportHash is %q, recomputed %q", first.ReportHash, recomputed)
	}

	covered, err := SpecWitnessesJSON([]byte(spec), []Fixture{{Name: "a", Input: decodeDocument(t, `{"a":"x"}`)}})
	if err != nil {
		t.Fatalf("SpecWitnessesJSON with fixtures failed: %v", err)
	}
	if covered.ReportHash == first.ReportHash {
		t.Errorf("reportHash did not change when the witnesses changed: %q", covered.ReportHash)
	}
	renamed, err := SpecWitnessesJSON([]byte(spec), []Fixture{{Name: "renamed", Input: decodeDocument(t, `{"a":"x"}`)}})
	if err != nil {
		t.Fatalf("SpecWitnessesJSON with a renamed fixture failed: %v", err)
	}
	if renamed.ReportHash != covered.ReportHash {
		t.Errorf("reportHash depends on fixture names: %q vs %q", renamed.ReportHash, covered.ReportHash)
	}
}

// TestSpecWitnessesLeavesTheSpecAlone: finding witnesses neither rewrites the
// spec value nor shares containers with it.
func TestSpecWitnessesLeavesTheSpecAlone(t *testing.T) {
	spec, err := Decode([]byte(`[{"operation":"shift","spec":{"a":"x","nested":{"b":"y"}}}]`))
	if err != nil {
		t.Fatalf("decoding the spec: %v", err)
	}
	before := renderDocument(spec)
	report, err := SpecWitnesses(spec, nil)
	if err != nil {
		t.Fatalf("SpecWitnesses failed: %v", err)
	}
	if after := renderDocument(spec); after != before {
		t.Errorf("spec changed from %s to %s", before, after)
	}
	if report.SchemaVersion != SpecWitnessSchemaVersion {
		t.Errorf("SchemaVersion is %d, want %d", report.SchemaVersion, SpecWitnessSchemaVersion)
	}
	for _, witness := range report.Witnesses {
		object, ok := witness.Input.(*Object)
		if !ok {
			t.Errorf("witness %s input is %T, want an object", witness.Rule, witness.Input)
			continue
		}
		object.Set("mutated", true)
	}
	if after := renderDocument(spec); after != before {
		t.Errorf("mutating a witness changed the spec to %s", after)
	}
}
