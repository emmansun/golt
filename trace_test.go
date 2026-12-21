package golt

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/emmansun/golt/internal/diff"
)

// traceChain compiles a chainr spec for a trace test.
func traceChain(t *testing.T, spec string) *Chainr {
	t.Helper()
	chain, err := Chain(decodeChain(t, spec))
	if err != nil {
		t.Fatalf("compiling the chain: %v", err)
	}
	return chain
}

// checkDocument compares got with the JSON text want. got may be a document or
// a report struct such as a list of writes; it is rendered and decoded first so
// that both sides are compared as documents.
func checkDocument(t *testing.T, want string, got any) {
	t.Helper()
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("rendering %v: %v", got, err)
	}
	decoded, err := Decode(encoded)
	if err != nil {
		t.Fatalf("decoding the rendered %s: %v", encoded, err)
	}
	if differences := diff.Compare(decodeChain(t, want), decoded); len(differences) != 0 {
		t.Errorf("got %s, want %s: %+v", encoded, want, differences)
	}
}

// changeWant is one expected Change, with the before and after values as JSON
// text; "null" stands for none.
type changeWant struct {
	path   string
	kind   ChangeKind
	before string
	after  string
}

func checkChanges(t *testing.T, changes []Change, want []changeWant) {
	t.Helper()
	if len(changes) != len(want) {
		t.Errorf("got %d changes, want %d: %+v", len(changes), len(want), changes)
		return
	}
	for index, change := range changes {
		expected := want[index]
		if change.Path != expected.path || change.Kind != expected.kind {
			t.Errorf("change %d is %s %s, want %s %s", index, change.Kind, change.Path, expected.kind, expected.path)
			continue
		}
		if differences := diff.Compare(decodeChain(t, expected.before), change.Before); len(differences) != 0 {
			t.Errorf("change %s before is %s, want %s", change.Path, renderDocument(change.Before), expected.before)
		}
		if differences := diff.Compare(decodeChain(t, expected.after), change.After); len(differences) != 0 {
			t.Errorf("change %s after is %s, want %s", change.Path, renderDocument(change.After), expected.after)
		}
	}
}

// TestTraceReportsStepsChangesAndRules: a traced run lists every step with its
// snapshots and changes, the writes of the steps that report rules, and the
// rule statistics; the caller's document is left untouched because the trace
// runs on a copy.
func TestTraceReportsStepsChangesAndRules(t *testing.T) {
	chain := traceChain(t, `[
		{"operation":"shift","spec":{"a":"x","b":"y"}},
		{"operation":"modify-overwrite-beta","spec":{"x":"=toInteger"}},
		{"operation":"default","spec":{"z":0}},
		{"operation":"remove","spec":{"y":""}}
	]`)
	const inputText = `{"a":"2","b":"keep"}`
	input := decodeDocument(t, inputText)
	report, err := chain.Trace(input, nil)
	if err != nil {
		t.Fatalf("Trace failed: %v", err)
	}

	checkDocument(t, `{"x":2,"z":0}`, report.Output)
	checkDocument(t, inputText, report.Input)
	// The trace ran on a copy, so the caller's document is still what it was.
	checkDocument(t, inputText, input)

	// The traced run produces what an ordinary run produces.
	plain, err := chain.Transform(decodeDocument(t, inputText), nil)
	if err != nil {
		t.Fatalf("transform failed: %v", err)
	}
	checkDocument(t, renderDocument(plain), report.Output)

	wantOperations := []string{"shift", "modify-overwrite-beta", "default", "remove"}
	if len(report.Steps) != len(wantOperations) {
		t.Fatalf("got %d steps, want %d", len(report.Steps), len(wantOperations))
	}
	for index, operation := range wantOperations {
		step := report.Steps[index]
		if step.Index != index {
			t.Errorf("step %d reports index %d", index, step.Index)
		}
		if step.Operation != operation {
			t.Errorf("step %d is %q, want %q", index, step.Operation, operation)
		}
	}

	checkDocument(t, inputText, report.Steps[0].Input)
	checkDocument(t, `{"x":"2","y":"keep"}`, report.Steps[0].Output)
	checkDocument(t, `{"x":"2","y":"keep"}`, report.Steps[1].Input)
	checkDocument(t, `{"x":2,"y":"keep"}`, report.Steps[1].Output)
	checkDocument(t, `{"x":2,"y":"keep"}`, report.Steps[2].Input)
	checkDocument(t, `{"x":2,"y":"keep","z":0}`, report.Steps[2].Output)
	checkDocument(t, `{"x":2,"y":"keep","z":0}`, report.Steps[3].Input)
	checkDocument(t, `{"x":2,"z":0}`, report.Steps[3].Output)

	checkChanges(t, report.Steps[0].Changes, []changeWant{
		{path: "$.a", kind: ChangeRemoved, before: `"2"`, after: `null`},
		{path: "$.b", kind: ChangeRemoved, before: `"keep"`, after: `null`},
		{path: "$.x", kind: ChangeAdded, before: `null`, after: `"2"`},
		{path: "$.y", kind: ChangeAdded, before: `null`, after: `"keep"`},
	})
	checkChanges(t, report.Steps[1].Changes, []changeWant{
		{path: "$.x", kind: ChangeChanged, before: `"2"`, after: `2`},
	})
	checkChanges(t, report.Steps[2].Changes, []changeWant{
		{path: "$.z", kind: ChangeAdded, before: `null`, after: `0`},
	})
	checkChanges(t, report.Steps[3].Changes, []changeWant{
		{path: "$.y", kind: ChangeRemoved, before: `"keep"`, after: `null`},
	})

	// Only shift and modify-* report rules; the default and remove steps have
	// changes but no rules and no writes.
	wantRules := []RuleCoverage{
		{Step: 0, Operation: "shift", Rule: "$.a", Matches: 1, Writes: 1},
		{Step: 0, Operation: "shift", Rule: "$.b", Matches: 1, Writes: 1},
		{Step: 1, Operation: "modify-overwrite-beta", Rule: "$.x", Matches: 1, Writes: 1},
	}
	if !reflect.DeepEqual(report.Coverage.Rules, wantRules) {
		t.Errorf("Coverage.Rules is %+v, want %+v", report.Coverage.Rules, wantRules)
	}
	if report.Coverage.UnmatchedInput == nil {
		t.Error("UnmatchedInput is nil for a shift-first chain")
	}
	if len(report.Coverage.UnmatchedInput) != 0 {
		t.Errorf("UnmatchedInput is %v, want none", report.Coverage.UnmatchedInput)
	}
	if unused := report.Coverage.UnusedRules(); len(unused) != 0 {
		t.Errorf("UnusedRules is %+v, want none", unused)
	}

	checkDocument(t, `[{"rule":"$.a","from":"$.a","to":"$.x"},{"rule":"$.b","from":"$.b","to":"$.y"}]`,
		report.Steps[0].Writes)
	checkDocument(t, `[{"rule":"$.x","to":"$.x"}]`, report.Steps[1].Writes)
	if len(report.Steps[2].Writes) != 0 || len(report.Steps[3].Writes) != 0 {
		t.Errorf("the default and remove steps reported writes: %+v / %+v", report.Steps[2].Writes, report.Steps[3].Writes)
	}
	if len(report.Steps[1].Unresolved) != 0 {
		t.Errorf("the modify step reported unresolved writes: %+v", report.Steps[1].Unresolved)
	}

	// A snapshot rewritten by the caller does not reach any other snapshot,
	// the output, or the document passed in.
	stepOutput, ok := report.Steps[0].Output.(*Object)
	if !ok {
		t.Fatalf("Steps[0].Output is %T, want an object", report.Steps[0].Output)
	}
	stepOutput.Set("x", "mutated")
	checkDocument(t, `{"x":"2","y":"keep"}`, report.Steps[1].Input)

	reportInput, ok := report.Input.(*Object)
	if !ok {
		t.Fatalf("Input is %T, want an object", report.Input)
	}
	reportInput.Set("a", "mutated")
	checkDocument(t, inputText, input)
	checkDocument(t, inputText, report.Steps[0].Input)
}

// TestTraceUnmatchedInput: the leaves of the input no rule of the first step
// claimed are listed, an empty container counting as a leaf, and a rule that
// matched nothing is reported as unused.
func TestTraceUnmatchedInput(t *testing.T) {
	chain := traceChain(t, `[
		{"operation":"shift","spec":{"a":"a"}},
		{"operation":"modify-overwrite-beta","spec":{"b?":"=toInteger"}}
	]`)
	report, err := chain.Trace(decodeDocument(t, `{"a":1,"extra":{"deep":[1,2]},"empty":{}}`), nil)
	if err != nil {
		t.Fatalf("Trace failed: %v", err)
	}
	checkDocument(t, `{"a":1}`, report.Output)

	wantUnmatched := []string{"$.extra.deep[0]", "$.extra.deep[1]", "$.empty"}
	if !reflect.DeepEqual(report.Coverage.UnmatchedInput, wantUnmatched) {
		t.Errorf("UnmatchedInput is %v, want %v", report.Coverage.UnmatchedInput, wantUnmatched)
	}

	// The modify rule names a member the document does not have, so it matched
	// nothing and wrote nothing.
	unused := report.Coverage.UnusedRules()
	wantUnused := []RuleCoverage{
		{Step: 1, Operation: "modify-overwrite-beta", Rule: "$.b", Matches: 0, Writes: 0},
	}
	if !reflect.DeepEqual(unused, wantUnused) {
		t.Errorf("UnusedRules is %+v, want %+v", unused, wantUnused)
	}
}

// TestTraceFirstStepNotInstrumented: when the first step does not report rules
// there is nothing to say about which input leaves were claimed, so
// UnmatchedInput stays nil even though a later step is instrumented.
func TestTraceFirstStepNotInstrumented(t *testing.T) {
	chain := traceChain(t, `[
		{"operation":"default","spec":{"a":1}},
		{"operation":"shift","spec":{"a":"b"}}
	]`)
	report, err := chain.Trace(decodeDocument(t, `{}`), nil)
	if err != nil {
		t.Fatalf("Trace failed: %v", err)
	}
	checkDocument(t, `{"b":1}`, report.Output)

	if len(report.Steps) != 2 {
		t.Fatalf("got %d steps, want 2", len(report.Steps))
	}
	checkChanges(t, report.Steps[0].Changes, []changeWant{
		{path: "$.a", kind: ChangeAdded, before: `null`, after: `1`},
	})
	checkChanges(t, report.Steps[1].Changes, []changeWant{
		{path: "$.a", kind: ChangeRemoved, before: `1`, after: `null`},
		{path: "$.b", kind: ChangeAdded, before: `null`, after: `1`},
	})
	checkDocument(t, `[{"rule":"$.a","from":"$.a","to":"$.b"}]`, report.Steps[1].Writes)

	if report.Coverage.UnmatchedInput != nil {
		t.Errorf("UnmatchedInput is %v, want nil when the first step is not instrumented", report.Coverage.UnmatchedInput)
	}
	wantRules := []RuleCoverage{
		{Step: 1, Operation: "shift", Rule: "$.a", Matches: 1, Writes: 1},
	}
	if !reflect.DeepEqual(report.Coverage.Rules, wantRules) {
		t.Errorf("Coverage.Rules is %+v, want %+v", report.Coverage.Rules, wantRules)
	}
}

// TestTraceAutoExpandWrite: a shift write to an auto-expanding array reports the
// index the element landed at, not the spec's "[]" marker.
func TestTraceAutoExpandWrite(t *testing.T) {
	chain := traceChain(t, `[{"operation":"shift","spec":{"items":{"*":{"sku":"codes[]"}}}}]`)
	report, err := chain.Trace(decodeDocument(t, `{"items":[{"sku":"X"},{"sku":"Y"}]}`), nil)
	if err != nil {
		t.Fatalf("Trace failed: %v", err)
	}
	checkDocument(t, `{"codes":["X","Y"]}`, report.Output)
	if len(report.Steps) != 1 {
		t.Fatalf("got %d steps, want 1", len(report.Steps))
	}
	checkDocument(t, `[
		{"rule":"$.items.*.sku","from":"$.items[0].sku","to":"$.codes[0]"},
		{"rule":"$.items.*.sku","from":"$.items[1].sku","to":"$.codes[1]"}
	]`, report.Steps[0].Writes)
}

// TestTraceUnresolvedWrite: a matched rule whose output path cannot be
// resolved is reported as an unresolved write rather than a write, and the
// step's output shows that nothing was written.
func TestTraceUnresolvedWrite(t *testing.T) {
	chain := traceChain(t, `[{"operation":"shift","spec":{"a":"x[&5]"}}]`)
	report, err := chain.Trace(decodeDocument(t, `{"a":1}`), nil)
	if err != nil {
		t.Fatalf("Trace failed: %v", err)
	}
	checkDocument(t, `null`, report.Output)

	if len(report.Steps) != 1 {
		t.Fatalf("got %d steps, want 1", len(report.Steps))
	}
	step := report.Steps[0]
	checkDocument(t, `null`, step.Output)
	checkChanges(t, step.Changes, []changeWant{
		{path: "$", kind: ChangeChanged, before: `{"a":1}`, after: `null`},
	})
	if len(step.Writes) != 0 {
		t.Errorf("Writes is %+v, want none", step.Writes)
	}
	wantUnresolved := []UnresolvedWrite{{Rule: "$.a", From: "$.a"}}
	if !reflect.DeepEqual(step.Unresolved, wantUnresolved) {
		t.Errorf("Unresolved is %+v, want %+v", step.Unresolved, wantUnresolved)
	}
	wantRules := []RuleCoverage{
		{Step: 0, Operation: "shift", Rule: "$.a", Matches: 1, Writes: 0, Unresolved: 1},
	}
	if !reflect.DeepEqual(report.Coverage.Rules, wantRules) {
		t.Errorf("Coverage.Rules is %+v, want %+v", report.Coverage.Rules, wantRules)
	}
	// The rule did claim the input member, even though it could not write.
	if report.Coverage.UnmatchedInput == nil || len(report.Coverage.UnmatchedInput) != 0 {
		t.Errorf("UnmatchedInput is %v, want an empty list", report.Coverage.UnmatchedInput)
	}
}

// TestTracePassesTheContextToModify: a traced modify step sees the same
// context an ordinary run passes it.
func TestTracePassesTheContextToModify(t *testing.T) {
	chain := traceChain(t, `[{"operation":"modify-overwrite-beta","spec":{"a":"=concat(^prefix,@(1,a))"}}]`)
	report, err := chain.Trace(decodeDocument(t, `{"a":"x"}`), Context{"prefix": "pre-"})
	if err != nil {
		t.Fatalf("Trace failed: %v", err)
	}
	checkDocument(t, `{"a":"pre-x"}`, report.Output)
	checkChanges(t, report.Steps[0].Changes, []changeWant{
		{path: "$.a", kind: ChangeChanged, before: `"x"`, after: `"pre-x"`},
	})
	wantRules := []RuleCoverage{
		{Step: 0, Operation: "modify-overwrite-beta", Rule: "$.a", Matches: 1, Writes: 1},
	}
	if !reflect.DeepEqual(report.Coverage.Rules, wantRules) {
		t.Errorf("Coverage.Rules is %+v, want %+v", report.Coverage.Rules, wantRules)
	}
}
