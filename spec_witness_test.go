package golt

import (
	"errors"
	"strings"
	"testing"
)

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
	checkDocument(t, `{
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
	checkDocument(t, `{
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
	checkDocument(t, `{"schemaVersion": 1, "witnesses": []}`, covered)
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
	checkDocument(t, `{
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

// TestSpecWitnessesRequiresEarlierSteps: uncovered rules of steps after the
// first are unmeasured because they run on earlier output; fixtures that cover
// them remove them from the report.
func TestSpecWitnessesRequiresEarlierSteps(t *testing.T) {
	const spec = `[
		{"operation":"shift","spec":{"a":"x"}},
		{"operation":"shift","spec":{"x":"y"}},
		{"operation":"modify-overwrite-beta","spec":{"y":"=toInteger"}}
	]`
	report, err := SpecWitnessesJSON([]byte(spec), nil)
	if err != nil {
		t.Fatalf("SpecWitnessesJSON failed: %v", err)
	}
	checkDocument(t, `{
		"schemaVersion": 1,
		"witnesses": [
			{"step": 0, "operation": "shift", "rule": "$.a", "input": {"a": "x"}}
		],
		"unmeasured": [
			{"step": 1, "operation": "shift", "rule": "$.x", "reason": "requires-earlier-steps"},
			{"step": 2, "operation": "modify-overwrite-beta", "rule": "$.y", "reason": "requires-earlier-steps"}
		]
	}`, report)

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
	checkDocument(t, `{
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
	checkDocument(t, `{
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
