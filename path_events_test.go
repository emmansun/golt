package golt

import (
	"testing"
)

// pathChain is the chain the path observation tests trace: a shift that
// rewrites two members, a modify that converts one, a default that adds one and
// a remove that drops one.
func pathChain(t *testing.T) *Chainr {
	t.Helper()
	return traceChain(t, `[
		{"operation":"shift","spec":{"a":"x","b":"y"}},
		{"operation":"modify-overwrite-beta","spec":{"x":"=toInteger"}},
		{"operation":"default","spec":{"z":0}},
		{"operation":"remove","spec":{"y":""}}
	]`)
}

// tracePath traces the path test chain with the given input and observes one
// path of it.
func tracePath(t *testing.T, chain *Chainr, input, path string) *PathReport {
	t.Helper()
	trace, err := chain.Trace(decodeDocument(t, input), nil)
	if err != nil {
		t.Fatalf("Trace failed: %v", err)
	}
	return trace.ObservePath(path)
}

// TestObservePathRuleWritesAndStepChanges: a path written by a shift rule and
// then changed by a modify rule reports both writes with attribution and their
// changes; a path a remove step drops reports the shift write and the remove
// step change without attribution; a path only a default step adds reports the
// step change alone.
func TestObservePathRuleWritesAndStepChanges(t *testing.T) {
	chain := pathChain(t)

	written := tracePath(t, chain, `{"a":"2","b":"keep"}`, "$.x")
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
	}`, written)
	for index, event := range written.Events {
		if !event.Attributed {
			t.Errorf("event %d is not attributed: %+v", index, event)
		}
		if event.Kind != PathEventRuleWrite {
			t.Errorf("event %d kind is %q, want %q", index, event.Kind, PathEventRuleWrite)
		}
	}

	removed := tracePath(t, chain, `{"a":"2","b":"keep"}`, "$.y")
	checkDocument(t, `{
		"schemaVersion": 1,
		"path": "$.y",
		"events": [
			{
				"step": 0, "operation": "shift", "kind": "rule-write",
				"rule": "$.b", "from": "$.b", "to": "$.y", "relation": "exact",
				"change": {"path": "$.y", "kind": "added", "before": null, "after": "keep"},
				"attributed": true
			},
			{
				"step": 3, "operation": "remove", "kind": "step-change",
				"relation": "exact",
				"change": {"path": "$.y", "kind": "removed", "before": "keep", "after": null},
				"attributed": false
			}
		]
	}`, removed)
	if removed.Events[1].Attributed {
		t.Error("the remove step-change is attributed, want false")
	}
	if removed.Events[1].Rule != "" {
		t.Errorf("the remove step-change names rule %q, want none", removed.Events[1].Rule)
	}

	added := tracePath(t, chain, `{"a":"2","b":"keep"}`, "$.z")
	checkDocument(t, `{
		"schemaVersion": 1,
		"path": "$.z",
		"events": [
			{
				"step": 2, "operation": "default", "kind": "step-change",
				"relation": "exact",
				"change": {"path": "$.z", "kind": "added", "before": null, "after": 0},
				"attributed": false
			}
		]
	}`, added)

	// A shift rule that read the path reports the consumption too, matched
	// through its read side when the write target does not relate.
	consumed := tracePath(t, chain, `{"a":"2","b":"keep"}`, "$.a")
	checkDocument(t, `{
		"schemaVersion": 1,
		"path": "$.a",
		"events": [
			{
				"step": 0, "operation": "shift", "kind": "rule-write",
				"rule": "$.a", "from": "$.a", "to": "$.x", "relation": "exact",
				"change": {"path": "$.a", "kind": "removed", "before": "2", "after": null},
				"attributed": true
			}
		]
	}`, consumed)
}

// TestObservePathParentAndChildPaths: observing a container reports the rules
// that wrote its children and attaches the change of the whole container when
// the container itself was added; observing a child of a removed subtree
// attaches the change of the subtree that was removed.
func TestObservePathParentAndChildPaths(t *testing.T) {
	chain := traceChain(t, `[{"operation":"shift","spec":{"items":{"*":{"sku":"codes[]"}}}}]`)
	const input = `{"items":[{"sku":"A"},{"sku":"B"}]}`

	parent := tracePath(t, chain, input, "$.codes")
	checkDocument(t, `{
		"schemaVersion": 1,
		"path": "$.codes",
		"events": [
			{
				"step": 0, "operation": "shift", "kind": "rule-write",
				"rule": "$.items.*.sku", "from": "$.items[0].sku", "to": "$.codes[0]",
				"relation": "descendant",
				"change": {"path": "$.codes", "kind": "added", "before": null, "after": ["A", "B"]},
				"attributed": true
			},
			{
				"step": 0, "operation": "shift", "kind": "rule-write",
				"rule": "$.items.*.sku", "from": "$.items[1].sku", "to": "$.codes[1]",
				"relation": "descendant",
				"change": {"path": "$.codes", "kind": "added", "before": null, "after": ["A", "B"]},
				"attributed": true
			}
		]
	}`, parent)

	element := tracePath(t, chain, input, "$.codes[0]")
	checkDocument(t, `{
		"schemaVersion": 1,
		"path": "$.codes[0]",
		"events": [
			{
				"step": 0, "operation": "shift", "kind": "rule-write",
				"rule": "$.items.*.sku", "from": "$.items[0].sku", "to": "$.codes[0]",
				"relation": "exact",
				"change": {"path": "$.codes", "kind": "added", "before": null, "after": ["A", "B"]},
				"attributed": true
			}
		]
	}`, element)

	source := tracePath(t, chain, input, "$.items[0].sku")
	checkDocument(t, `{
		"schemaVersion": 1,
		"path": "$.items[0].sku",
		"events": [
			{
				"step": 0, "operation": "shift", "kind": "rule-write",
				"rule": "$.items.*.sku", "from": "$.items[0].sku", "to": "$.codes[0]",
				"relation": "exact",
				"change": {"path": "$.items", "kind": "removed", "before": [{"sku": "A"}, {"sku": "B"}], "after": null},
				"attributed": true
			}
		]
	}`, source)

	// Everything is below the root, so the root sees every write of the step.
	root := tracePath(t, chain, input, "$")
	if len(root.Events) != 2 {
		t.Fatalf("the root report has %d events, want 2: %+v", len(root.Events), root.Events)
	}
	for index, event := range root.Events {
		if event.Relation != PathRelationDescendant {
			t.Errorf("root event %d relation is %q, want %q", index, event.Relation, PathRelationDescendant)
		}
	}
}

// TestObservePathUnresolvedWrite: a rule that matched but could not resolve its
// output path is reported as an unresolved write with no change, and a path the
// rule did not touch stays empty.
func TestObservePathUnresolvedWrite(t *testing.T) {
	chain := traceChain(t, `[{"operation":"shift","spec":{"a":"x[&5]"}}]`)

	matched := tracePath(t, chain, `{"a":1}`, "$.a")
	checkDocument(t, `{
		"schemaVersion": 1,
		"path": "$.a",
		"events": [
			{
				"step": 0, "operation": "shift", "kind": "unresolved-write",
				"rule": "$.a", "from": "$.a", "relation": "exact",
				"attributed": true
			}
		]
	}`, matched)
	if matched.Events[0].Change != nil {
		t.Errorf("the unresolved write carries change %+v, want none", matched.Events[0].Change)
	}

	root := tracePath(t, chain, `{"a":1}`, "$")
	if len(root.Events) != 1 || root.Events[0].Kind != PathEventUnresolvedWrite {
		t.Fatalf("root report is %+v, want one unresolved write", root.Events)
	}
	if root.Events[0].Relation != PathRelationDescendant {
		t.Errorf("root relation is %q, want %q", root.Events[0].Relation, PathRelationDescendant)
	}

	untouched := tracePath(t, chain, `{"a":1}`, "$.x")
	if untouched.Events == nil || len(untouched.Events) != 0 {
		t.Errorf("the untouched path has events %+v, want an empty list", untouched.Events)
	}
}

// TestObservePathEmptyAndNilTrace: an untouched path encodes an empty event
// list, not null, and a path whose name only shares a prefix with a written
// path is not a match. A nil trace yields an empty report.
func TestObservePathEmptyAndNilTrace(t *testing.T) {
	chain := traceChain(t, `[{"operation":"shift","spec":{"items":{"*":{"sku":"codes[]"}}}}]`)
	prefix := tracePath(t, chain, `{"items":[{"sku":"A"}]}`, "$.codesX")
	if prefix.Events == nil || len(prefix.Events) != 0 {
		t.Errorf("prefix-named path has events %+v, want an empty list", prefix.Events)
	}
	checkDocument(t, `{"schemaVersion": 1, "path": "$.codesX", "events": []}`, prefix)

	var nilTrace *Trace
	report := nilTrace.ObservePath("$.a")
	if report == nil {
		t.Fatal("ObservePath on a nil trace returned nil")
	}
	if report.SchemaVersion != PathSchemaVersion {
		t.Errorf("SchemaVersion is %d, want %d", report.SchemaVersion, PathSchemaVersion)
	}
	if report.Path != "$.a" {
		t.Errorf("Path is %q, want $.a", report.Path)
	}
	if report.Events == nil || len(report.Events) != 0 {
		t.Errorf("Events is %+v, want an empty list", report.Events)
	}
}

// TestObservePathChangeCopies: the changes a path report carries are copies, so
// rewriting one report does not reach another report or the trace it came from.
func TestObservePathChangeCopies(t *testing.T) {
	chain := traceChain(t, `[{"operation":"shift","spec":{"items":{"*":{"sku":"codes[]"}}}}]`)
	trace, err := chain.Trace(decodeDocument(t, `{"items":[{"sku":"A"},{"sku":"B"}]}`), nil)
	if err != nil {
		t.Fatalf("Trace failed: %v", err)
	}
	first := trace.ObservePath("$.codes[0]")
	second := trace.ObservePath("$.codes[0]")

	change := first.Events[0].Change
	if change == nil {
		t.Fatal("the event carries no change")
	}
	array, ok := change.After.(*Array)
	if !ok {
		t.Fatalf("the change after is %T, want an array", change.After)
	}
	array.Append("mutated")

	other, ok := second.Events[0].Change.After.(*Array)
	if !ok {
		t.Fatalf("the second change after is %T, want an array", second.Events[0].Change.After)
	}
	if other.Len() != 2 {
		t.Errorf("the second report's change after has %d items, want 2", other.Len())
	}
	var original any
	for _, stepChange := range trace.Steps[0].Changes {
		if stepChange.Path == "$.codes" {
			original = stepChange.After
		}
	}
	originalArray, ok := original.(*Array)
	if !ok || originalArray.Len() != 2 {
		t.Errorf("the trace's own change after is %v, want two items", original)
	}
}

// TestObservePathText: the text rendering groups events by step and names the
// relation and the change kind of each event.
func TestObservePathText(t *testing.T) {
	chain := pathChain(t)
	written := tracePath(t, chain, `{"a":"2","b":"keep"}`, "$.x")
	const wantWritten = "path: $.x\n" +
		"events: 2\n" +
		"  step 0 shift\n" +
		"    rule-write $.a: $.a -> $.x (exact, added)\n" +
		"  step 1 modify-overwrite-beta\n" +
		"    rule-write $.x: $.x (exact, changed)\n"
	if text := written.Text(); text != wantWritten {
		t.Errorf("text is:\n%s\nwant:\n%s", text, wantWritten)
	}

	added := tracePath(t, chain, `{"a":"2","b":"keep"}`, "$.z")
	const wantAdded = "path: $.z\n" +
		"events: 1\n" +
		"  step 2 default\n" +
		"    step-change $.z (exact, added)\n"
	if text := added.Text(); text != wantAdded {
		t.Errorf("text is:\n%s\nwant:\n%s", text, wantAdded)
	}

	untouched := tracePath(t, chain, `{"a":"2","b":"keep"}`, "$.missing")
	if text, want := untouched.Text(), "path: $.missing\nevents: none\n"; text != want {
		t.Errorf("text is %q, want %q", text, want)
	}

	unresolvedChain := traceChain(t, `[{"operation":"shift","spec":{"a":"x[&5]"}}]`)
	unresolved := tracePath(t, unresolvedChain, `{"a":1}`, "$.a")
	const wantUnresolved = "path: $.a\n" +
		"events: 1\n" +
		"  step 0 shift\n" +
		"    unresolved-write $.a from $.a (exact)\n"
	if text := unresolved.Text(); text != wantUnresolved {
		t.Errorf("text is:\n%s\nwant:\n%s", text, wantUnresolved)
	}
}
