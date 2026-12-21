package mapping

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/emmansun/golt"
)

func mustTableDiff(t *testing.T, before, after string) *TableDiff {
	t.Helper()
	result, err := DiffJSON([]byte(before), []byte(after))
	if err != nil {
		t.Fatalf("DiffJSON: %v", err)
	}
	return result
}

func fieldNames(changes []FieldChange) []string {
	names := make([]string, len(changes))
	for index, change := range changes {
		names[index] = change.Field
	}
	return names
}

func findFieldChange(t *testing.T, changes []FieldChange, field string) FieldChange {
	t.Helper()
	for _, change := range changes {
		if change.Field == field {
			return change
		}
	}
	t.Fatalf("no change for field %q in %+v", field, changes)
	return FieldChange{}
}

// TestRuleInfosDescribeEveryRuleKind: the readable rule snapshot keeps the
// spelling differences that change meaning, including the null argument and
// the lookup policy and default.
func TestRuleInfosDescribeEveryRuleKind(t *testing.T) {
	raw := `{
		"lookups": {"country": {"entries": {"France": "FR"}}},
		"rules": [
			{"from": "a", "to": "b"},
			{"from": "n", "to": "m", "fn": "toInteger"},
			{"to": "joined", "fn": "concat", "args": [
				{"from": "a"}, {"value": "x"}, {"value": null}
			]},
			{"to": "currency", "default": "USD"},
			{"from": "secret", "drop": true},
			{"from": "c", "to": "cc", "lookup": "country", "unknown": "default", "default": "UNK"}
		]
	}`
	document, err := golt.Decode([]byte(raw))
	if err != nil {
		t.Fatalf("decoding: %v", err)
	}
	parsed, err := parseTable(document)
	if err != nil {
		t.Fatalf("parseTable: %v", err)
	}
	infos := ruleInfos(parsed.rules)
	if len(infos) != 6 {
		t.Fatalf("rule count is %d, want 6", len(infos))
	}
	if got := infos[0]; got.Index != 0 || got.Kind != RuleCopy || got.From != "a" || got.To != "b" {
		t.Errorf("copy rule is %+v", got)
	}
	if got := infos[1]; got.Kind != RuleFunction || got.From != "n" || got.To != "m" || got.Fn != "toInteger" || got.Args != nil {
		t.Errorf("shorthand function rule is %+v", got)
	}
	if got := infos[2]; got.Kind != RuleFunction || got.From != "" || got.Fn != "concat" ||
		!reflect.DeepEqual(got.Args, []RuleArgument{
			{From: "a"},
			{Value: "x"},
			{Null: true},
		}) {
		t.Errorf("argument function rule is %+v", got)
	}
	if got := infos[3]; got.Kind != RuleDefault || got.To != "currency" || got.Default != "USD" {
		t.Errorf("default rule is %+v", got)
	}
	if got := infos[4]; got.Kind != RuleDrop || got.From != "secret" || got.To != "" {
		t.Errorf("drop rule is %+v", got)
	}
	if got := infos[5]; got.Kind != RuleLookup || got.Lookup != "country" || got.Unknown != "default" || got.Default != "UNK" {
		t.Errorf("lookup rule is %+v", got)
	}
	for _, quote := range []string{`"value":"x"`, `"null":true`} {
		if !strings.Contains(canonicalKey(infos[2]), quote) {
			t.Errorf("canonical rule %s does not contain %s", canonicalKey(infos[2]), quote)
		}
	}
	if strings.Contains(canonicalKey(infos[2]), `"value":null`) {
		t.Errorf("canonical rule %s writes a null value", canonicalKey(infos[2]))
	}
}

// TestDiffEqualTables: the same table in different formatting and member order
// has no differences, keeps deterministic hashes and steps, and renders as a
// JSON document with empty change arrays.
func TestDiffEqualTables(t *testing.T) {
	before := `{
		"lookups": {"country": {"entries": {"United States": "US"}}},
		"templates": {"tag": {"params": ["name"], "rules": [{"to": "{name}.tag", "default": "x"}]}},
		"rules": [
			{"from": "a", "to": "b"},
			{"expand": "tag", "with": {"name": "meta"}},
			{"from": "country", "to": "code", "lookup": "country", "unknown": "drop"}
		]
	}`
	after := `{"rules": [
		{"to": "b", "from": "a"},
		{"expand": "tag", "with": {"name": "meta"}},
		{"unknown": "drop", "lookup": "country", "to": "code", "from": "country"}
	], "templates": {"tag": {"params": ["name"], "rules": [{"to": "{name}.tag", "default": "x"}]}},
	"lookups": {"country": {"entries": {"United States": "US"}}}}`
	diff := mustTableDiff(t, before, after)
	if !diff.Equal {
		t.Errorf("Equal is false: %+v", diff)
	}
	if diff.OptionsChanged || diff.Chain.SpecChanged || diff.Chain.GeneratedOnly {
		t.Errorf("unexpected difference flags: %+v", diff)
	}
	if len(diff.Rules) != 0 || len(diff.Lookups) != 0 || len(diff.Templates) != 0 {
		t.Errorf("unexpected changes: rules=%+v lookups=%+v templates=%+v", diff.Rules, diff.Lookups, diff.Templates)
	}
	if diff.BeforeOptions != (TableOptions{Mode: "runtime", Dedupe: false}) {
		t.Errorf("BeforeOptions is %+v", diff.BeforeOptions)
	}
	if diff.Chain.BeforeHash == "" || diff.Chain.BeforeHash != diff.Chain.AfterHash || len(diff.Chain.BeforeHash) != 64 {
		t.Errorf("hashes are %q and %q", diff.Chain.BeforeHash, diff.Chain.AfterHash)
	}
	if len(diff.Chain.BeforeSteps) == 0 || !reflect.DeepEqual(diff.Chain.BeforeSteps, diff.Chain.AfterSteps) {
		t.Errorf("steps are %v and %v", diff.Chain.BeforeSteps, diff.Chain.AfterSteps)
	}
	if text := diff.Text(); text != "no differences\n" {
		t.Errorf("Text is %q, want no differences", text)
	}

	encoded, err := json.Marshal(diff)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	for _, want := range []string{`"equal":true`, `"rules":[]`, `"lookups":[]`, `"templates":[]`, `"beforeOptions":{"mode":"runtime","dedupe":false}`} {
		if !strings.Contains(string(encoded), want) {
			t.Errorf("JSON %s does not contain %s", encoded, want)
		}
	}
}

// TestDiffRuleInsertionAndRemoval: inserting a rule at the front reports only
// that rule as added and keeps the shifted rules anchored, and removing it
// reports only the removal.
func TestDiffRuleInsertionAndRemoval(t *testing.T) {
	plain := `{"rules": [{"from": "a", "to": "x"}, {"from": "b", "to": "y"}]}`
	inserted := `{"rules": [{"from": "new", "to": "n"}, {"from": "a", "to": "x"}, {"from": "b", "to": "y"}]}`

	diff := mustTableDiff(t, plain, inserted)
	if len(diff.Rules) != 1 {
		t.Fatalf("rules are %+v, want one entry", diff.Rules)
	}
	added := diff.Rules[0]
	if added.Status != DiffAdded || added.AfterIndex == nil || *added.AfterIndex != 0 || added.BeforeIndex != nil {
		t.Errorf("added rule is %+v", added)
	}
	if added.Before != nil || added.After == nil || added.After.Kind != RuleCopy || added.After.From != "new" || added.After.To != "n" {
		t.Errorf("added rule snapshot is %+v", added)
	}
	if added.After.Index != 0 {
		t.Errorf("added rule index is %d, want 0", added.After.Index)
	}

	reverse := mustTableDiff(t, inserted, plain)
	if len(reverse.Rules) != 1 {
		t.Fatalf("reverse rules are %+v, want one entry", reverse.Rules)
	}
	removed := reverse.Rules[0]
	if removed.Status != DiffRemoved || removed.BeforeIndex == nil || *removed.BeforeIndex != 0 || removed.AfterIndex != nil {
		t.Errorf("removed rule is %+v", removed)
	}
	if removed.Before == nil || removed.Before.From != "new" || removed.After != nil {
		t.Errorf("removed rule snapshot is %+v", removed)
	}
}

// TestDiffRuleFieldChanges: an anchored rule whose arguments, default, lookup
// policy or function arguments change is reported once as changed with the
// differing fields, and unchanged rules stay out of the result.
func TestDiffRuleFieldChanges(t *testing.T) {
	before := `{
		"lookups": {"country": {"entries": {"France": "FR"}}},
		"rules": [
			{"from": "n", "to": "m", "fn": "toInteger"},
			{"to": "currency", "default": "USD"},
			{"from": "country", "to": "code", "lookup": "country", "unknown": "drop"},
			{"to": "joined", "fn": "concat", "args": [{"from": "a"}, {"value": "-"}, {"from": "b"}]},
			{"from": "secret", "drop": true}
		]
	}`
	after := `{
		"lookups": {"country": {"entries": {"France": "FR"}}},
		"rules": [
			{"from": "n", "to": "m", "fn": "toInteger"},
			{"to": "currency", "default": "EUR"},
			{"from": "country", "to": "code", "lookup": "country", "unknown": "default", "default": "UNK"},
			{"to": "joined", "fn": "concat", "args": [{"from": "a"}, {"value": "+"}, {"from": "b"}]},
			{"from": "secret", "drop": true}
		]
	}`
	diff := mustTableDiff(t, before, after)
	if len(diff.Rules) != 3 {
		t.Fatalf("rules are %+v, want three changes", diff.Rules)
	}
	byBefore := make(map[int]RuleDiff, len(diff.Rules))
	for _, rule := range diff.Rules {
		if rule.Status != DiffChanged {
			t.Errorf("rule status is %q, want changed", rule.Status)
		}
		if rule.BeforeIndex == nil || rule.AfterIndex == nil || rule.Before == nil || rule.After == nil {
			t.Fatalf("changed rule is missing snapshots: %+v", rule)
		}
		byBefore[*rule.BeforeIndex] = rule
	}

	defaultRule := byBefore[1]
	if *defaultRule.AfterIndex != 1 || !reflect.DeepEqual(fieldNames(defaultRule.Changes), []string{"default"}) {
		t.Errorf("default rule diff is %+v", defaultRule)
	}
	if change := defaultRule.Changes[0]; change.Before != "USD" || change.After != "EUR" {
		t.Errorf("default change is %+v", change)
	}

	lookupRule := byBefore[2]
	if !reflect.DeepEqual(fieldNames(lookupRule.Changes), []string{"unknown", "default"}) {
		t.Errorf("lookup rule fields are %v", fieldNames(lookupRule.Changes))
	}
	if change := findFieldChange(t, lookupRule.Changes, "unknown"); change.Before != "drop" || change.After != "default" {
		t.Errorf("unknown change is %+v", change)
	}
	if change := findFieldChange(t, lookupRule.Changes, "default"); change.Before != nil || change.After != "UNK" {
		t.Errorf("default change is %+v", change)
	}

	functionRule := byBefore[3]
	if !reflect.DeepEqual(fieldNames(functionRule.Changes), []string{"args"}) {
		t.Errorf("function rule fields are %v", fieldNames(functionRule.Changes))
	}
	change := functionRule.Changes[0]
	beforeArgs, ok := change.Before.([]RuleArgument)
	if !ok {
		t.Fatalf("before args are %T", change.Before)
	}
	afterArgs, ok := change.After.([]RuleArgument)
	if !ok {
		t.Fatalf("after args are %T", change.After)
	}
	if len(beforeArgs) != 3 || beforeArgs[1].Value != "-" || len(afterArgs) != 3 || afterArgs[1].Value != "+" {
		t.Errorf("args changed from %+v to %+v", beforeArgs, afterArgs)
	}
}

// TestDiffRuleKindChangePairedInGap: replacing a rule in place pairs the old
// and new rule as one changed entry naming the fields that differ.
func TestDiffRuleKindChangePairedInGap(t *testing.T) {
	diff := mustTableDiff(t,
		`{"rules": [{"from": "a", "to": "x"}, {"from": "b", "to": "y"}]}`,
		`{"rules": [{"from": "a", "to": "x"}, {"to": "b", "default": "d"}]}`)
	if len(diff.Rules) != 1 {
		t.Fatalf("rules are %+v, want one entry", diff.Rules)
	}
	rule := diff.Rules[0]
	if rule.Status != DiffChanged || *rule.BeforeIndex != 1 || *rule.AfterIndex != 1 {
		t.Errorf("rule is %+v", rule)
	}
	if got := fieldNames(rule.Changes); !reflect.DeepEqual(got, []string{"kind", "from", "to", "default"}) {
		t.Errorf("fields are %v", got)
	}
	from := findFieldChange(t, rule.Changes, "from")
	if from.Before != "b" || from.After != "" {
		t.Errorf("from change is %+v", from)
	}
	if change := findFieldChange(t, rule.Changes, "kind"); change.Before != RuleCopy || change.After != RuleDefault {
		t.Errorf("kind change is %+v", change)
	}
	if change := findFieldChange(t, rule.Changes, "default"); change.Before != nil || change.After != "d" {
		t.Errorf("default change is %+v", change)
	}
}

// TestDiffRuleLooseMatching: a copy whose target changed stays matched by its
// source even when an unrelated rule is inserted in the same gap, so the
// result is one change and one addition instead of two changes.
func TestDiffRuleLooseMatching(t *testing.T) {
	before := `{"rules": [
		{"from": "a", "to": "x"},
		{"from": "slow", "to": "late"},
		{"from": "b", "to": "y"}
	]}`
	after := `{"rules": [
		{"from": "inserted", "to": "i"},
		{"from": "a", "to": "z"},
		{"from": "slow", "to": "late"},
		{"from": "b", "to": "y"}
	]}`
	diff := mustTableDiff(t, before, after)
	if len(diff.Rules) != 2 {
		t.Fatalf("rules are %+v, want two entries", diff.Rules)
	}
	var changed, added *RuleDiff
	for index := range diff.Rules {
		switch diff.Rules[index].Status {
		case DiffChanged:
			changed = &diff.Rules[index]
		case DiffAdded:
			added = &diff.Rules[index]
		}
	}
	if changed == nil || added == nil {
		t.Fatalf("rules are %+v, want one changed and one added", diff.Rules)
	}
	if *changed.BeforeIndex != 0 || *changed.AfterIndex != 1 {
		t.Errorf("changed indexes are %v -> %v", *changed.BeforeIndex, *changed.AfterIndex)
	}
	if got := fieldNames(changed.Changes); !reflect.DeepEqual(got, []string{"to"}) {
		t.Errorf("changed fields are %v", got)
	}
	if change := changed.Changes[0]; change.Before != "x" || change.After != "z" {
		t.Errorf("to change is %+v", change)
	}
	if added.AfterIndex == nil || *added.AfterIndex != 0 || added.After.From != "inserted" {
		t.Errorf("added rule is %+v", added)
	}
}

// TestDiffRuleMove: swapping two rules anchors one and reports the other as
// moved, with the old and new positions.
func TestDiffRuleMove(t *testing.T) {
	before := `{"rules": [
		{"from": "a", "to": "x"},
		{"from": "b", "to": "y"},
		{"from": "c", "to": "z"}
	]}`
	after := `{"rules": [
		{"from": "b", "to": "y"},
		{"from": "a", "to": "x"},
		{"from": "c", "to": "z"}
	]}`
	diff := mustTableDiff(t, before, after)
	if len(diff.Rules) != 1 {
		t.Fatalf("rules are %+v, want one entry", diff.Rules)
	}
	moved := diff.Rules[0]
	if moved.Status != DiffMoved || *moved.BeforeIndex != 1 || *moved.AfterIndex != 0 {
		t.Errorf("moved rule is %+v", moved)
	}
	if moved.Before == nil || moved.After == nil || moved.Before.From != "b" || moved.After.From != "b" || len(moved.Changes) != 0 {
		t.Errorf("moved snapshots are %+v", moved)
	}
}

// TestDiffLookupEntries: lookup entry changes cover a value change, a rename
// with a unique value, an ambiguous value reported as removal and addition,
// and a pure reorder.
func TestDiffLookupEntries(t *testing.T) {
	rules := `"rules": [{"from": "c", "to": "code", "lookup": "country", "unknown": "drop"}]`
	before := `{
		"lookups": {"country": {"entries": {"a": "A", "b": "B", "gone": "G", "old": "X", "z": "K"}}},
		` + rules + `
	}`
	after := `{
		"lookups": {"country": {"entries": {"a": "A", "b": "B2", "kept": "G", "moved": "X", "z": "K", "new": "N"}}},
		` + rules + `
	}`
	diff := mustTableDiff(t, before, after)
	if len(diff.Lookups) != 1 {
		t.Fatalf("lookups are %+v, want one entry", diff.Lookups)
	}
	lookup := diff.Lookups[0]
	if lookup.Name != "country" || lookup.Status != DiffChanged || lookup.OrderChanged || len(lookup.Changes) != 0 {
		t.Errorf("lookup diff is %+v", lookup)
	}
	statuses := make([]string, len(lookup.Entries))
	for index, entry := range lookup.Entries {
		statuses[index] = entry.Status + ":" + entry.Key
	}
	want := []string{"changed:b", "renamed:gone", "renamed:old", "added:new"}
	if !reflect.DeepEqual(statuses, want) {
		t.Errorf("entry statuses are %v, want %v", statuses, want)
	}
	if entry := lookup.Entries[0]; entry.Before != "B" || entry.After != "B2" {
		t.Errorf("changed entry is %+v", entry)
	}
	if entry := lookup.Entries[1]; entry.NewKey != "kept" || entry.Before != "G" || entry.After != "G" {
		t.Errorf("renamed entry is %+v", entry)
	}
	if entry := lookup.Entries[2]; entry.Key != "old" || entry.NewKey != "moved" || entry.Before != "X" || entry.After != "X" {
		t.Errorf("renamed entry is %+v", entry)
	}
	if entry := lookup.Entries[3]; entry.Key != "new" || entry.NewKey != "" || entry.Before != nil || entry.After != "N" {
		t.Errorf("added entry is %+v", entry)
	}

	ambiguous := mustTableDiff(t,
		`{"lookups": {"t": {"entries": {"a": "X", "b": "Y", "c": "Z", "d": "Z"}}},
		"rules": [{"from": "c", "to": "code", "lookup": "t", "unknown": "drop"}]}`,
		`{"lookups": {"t": {"entries": {"e": "X", "f": "X", "g": "Z"}}},
		"rules": [{"from": "c", "to": "code", "lookup": "t", "unknown": "drop"}]}`)
	if len(ambiguous.Lookups) != 1 {
		t.Fatalf("ambiguous lookups are %+v", ambiguous.Lookups)
	}
	ambiguousStatuses := make([]string, len(ambiguous.Lookups[0].Entries))
	for index, entry := range ambiguous.Lookups[0].Entries {
		ambiguousStatuses[index] = entry.Status + ":" + entry.Key
	}
	wantAmbiguous := []string{"added:e", "added:f", "added:g", "removed:a", "removed:b", "removed:c", "removed:d"}
	if !reflect.DeepEqual(ambiguousStatuses, wantAmbiguous) {
		t.Errorf("ambiguous entry statuses are %v, want %v", ambiguousStatuses, wantAmbiguous)
	}

	reordered := mustTableDiff(t,
		`{"lookups": {"t": {"entries": {"a": "A", "b": "B"}}},
		"rules": [{"from": "c", "to": "code", "lookup": "t", "unknown": "drop"}]}`,
		`{"lookups": {"t": {"entries": {"b": "B", "a": "A"}}},
		"rules": [{"from": "c", "to": "code", "lookup": "t", "unknown": "drop"}]}`)
	if len(reordered.Lookups) != 1 {
		t.Fatalf("reordered lookups are %+v", reordered.Lookups)
	}
	if lookup := reordered.Lookups[0]; !lookup.OrderChanged || len(lookup.Entries) != 0 || len(lookup.Changes) != 0 || lookup.Status != DiffChanged {
		t.Errorf("reordered lookup is %+v", lookup)
	}
}

// TestDiffLookupDefinitions: a normalize change is a definition change, and
// replacing one lookup table with another reports the removed and added tables
// while the rule that names them is one changed rule.
func TestDiffLookupDefinitions(t *testing.T) {
	normalized := mustTableDiff(t,
		`{"lookups": {"t": {"entries": {"a": "A"}, "normalize": ["trim"]}},
		"rules": [{"from": "c", "to": "code", "lookup": "t", "unknown": "drop"}]}`,
		`{"lookups": {"t": {"entries": {"a": "A"}, "normalize": ["trim", "lower"]}},
		"rules": [{"from": "c", "to": "code", "lookup": "t", "unknown": "drop"}]}`)
	if len(normalized.Lookups) != 1 {
		t.Fatalf("normalized lookups are %+v", normalized.Lookups)
	}
	lookup := normalized.Lookups[0]
	if lookup.Status != DiffChanged || !reflect.DeepEqual(fieldNames(lookup.Changes), []string{"normalize"}) || len(lookup.Entries) != 0 {
		t.Errorf("normalize lookup diff is %+v", lookup)
	}
	if change := lookup.Changes[0]; !reflect.DeepEqual(change.Before, []string{"trim"}) || !reflect.DeepEqual(change.After, []string{"trim", "lower"}) {
		t.Errorf("normalize change is %+v", change)
	}

	replaced := mustTableDiff(t,
		`{"lookups": {"old": {"entries": {"a": "A"}}},
		"rules": [{"from": "x", "to": "y", "lookup": "old", "unknown": "drop"}]}`,
		`{"lookups": {"new": {"entries": {"a": "A", "b": "B"}}},
		"rules": [{"from": "x", "to": "y", "lookup": "new", "unknown": "drop"}]}`)
	if len(replaced.Lookups) != 2 {
		t.Fatalf("replaced lookups are %+v, want two entries", replaced.Lookups)
	}
	if got := replaced.Lookups[0]; got.Name != "old" || got.Status != DiffRemoved ||
		len(got.Entries) != 1 || got.Entries[0].Status != DiffRemoved || got.Entries[0].Key != "a" || got.Entries[0].Before != "A" {
		t.Errorf("removed lookup is %+v", got)
	}
	if got := replaced.Lookups[1]; got.Name != "new" || got.Status != DiffAdded || len(got.Entries) != 2 {
		t.Errorf("added lookup is %+v", got)
	}
	if len(replaced.Rules) != 1 {
		t.Fatalf("replaced rules are %+v, want one change", replaced.Rules)
	}
	rule := replaced.Rules[0]
	if rule.Status != DiffChanged || *rule.BeforeIndex != 0 || *rule.AfterIndex != 0 {
		t.Errorf("replaced rule is %+v", rule)
	}
	if got := fieldNames(rule.Changes); !reflect.DeepEqual(got, []string{"lookup"}) {
		t.Errorf("replaced rule fields are %v", got)
	}
	if change := rule.Changes[0]; change.Before != "old" || change.After != "new" {
		t.Errorf("lookup change is %+v", change)
	}
}

// TestDiffReverseOfLookupReportsSourceOnly: a reverseOf table's entries are
// derived, so changing the source table reports the source entry change once
// and leaves the reverse table out of the diff.
func TestDiffReverseOfLookupReportsSourceOnly(t *testing.T) {
	before := `{
		"lookups": {
			"code": {"entries": {"US": "United States", "FR": "France"}},
			"name": {"reverseOf": "code"}
		},
		"rules": [
			{"from": "country", "to": "code", "lookup": "code", "unknown": "drop"},
			{"from": "code", "to": "name", "lookup": "name", "unknown": "drop"}
		]
	}`
	after := strings.Replace(before, `"US": "United States"`, `"US": "USA"`, 1)
	diff := mustTableDiff(t, before, after)
	if len(diff.Rules) != 0 {
		t.Errorf("rules changed: %+v", diff.Rules)
	}
	if len(diff.Lookups) != 1 {
		t.Fatalf("lookups are %+v, want only the source table", diff.Lookups)
	}
	lookup := diff.Lookups[0]
	if lookup.Name != "code" || lookup.Status != DiffChanged || len(lookup.Entries) != 1 {
		t.Fatalf("lookup diff is %+v", lookup)
	}
	entry := lookup.Entries[0]
	if entry.Status != DiffChanged || entry.Key != "US" || entry.Before != "United States" || entry.After != "USA" {
		t.Errorf("entry diff is %+v", entry)
	}
}

// TestDiffTemplates: a template definition change reports the template and the
// expanded rule that changed, carries the template call metadata on the rule,
// and a changed argument reports the argument change on each expanded rule.
func TestDiffTemplates(t *testing.T) {
	before := `{
		"templates": {"line": {"params": ["source", "target"], "rules": [
			{"from": "{source}.sku", "to": "{target}.code"},
			{"to": "{target}.label", "default": "old"}
		]}},
		"rules": [
			{"from": "order.id", "to": "orderId"},
			{"expand": "line", "with": {"source": "main", "target": "primary"}}
		]
	}`
	afterDefinition := strings.Replace(before, `"default": "old"`, `"default": "new"`, 1)
	definition := mustTableDiff(t, before, afterDefinition)
	if len(definition.Templates) != 1 {
		t.Fatalf("templates are %+v", definition.Templates)
	}
	templateDiff := definition.Templates[0]
	if templateDiff.Name != "line" || templateDiff.Status != DiffChanged ||
		!reflect.DeepEqual(fieldNames(templateDiff.Changes), []string{"rules"}) ||
		templateDiff.Before == nil || templateDiff.After == nil || len(templateDiff.Before.Rules) != 2 {
		t.Errorf("template diff is %+v", templateDiff)
	}
	if len(definition.Rules) != 1 {
		t.Fatalf("rules are %+v, want only the expanded default change", definition.Rules)
	}
	rule := definition.Rules[0]
	if rule.Status != DiffChanged || *rule.BeforeIndex != 2 || *rule.AfterIndex != 2 {
		t.Errorf("rule diff is %+v", rule)
	}
	if got := fieldNames(rule.Changes); !reflect.DeepEqual(got, []string{"default"}) {
		t.Errorf("rule fields are %v", got)
	}
	if rule.Before == nil || rule.Before.Template != "line" || !reflect.DeepEqual(rule.Before.With, map[string]string{"source": "main", "target": "primary"}) {
		t.Errorf("rule snapshot lost template metadata: %+v", rule.Before)
	}

	afterArgument := strings.Replace(before, `"target": "primary"`, `"target": "secondary"`, 1)
	argument := mustTableDiff(t, before, afterArgument)
	if len(argument.Templates) != 0 {
		t.Errorf("templates changed: %+v", argument.Templates)
	}
	if len(argument.Rules) != 2 {
		t.Fatalf("rules are %+v, want two expanded changes", argument.Rules)
	}
	first := argument.Rules[0]
	if first.Status != DiffChanged || *first.BeforeIndex != 1 || *first.AfterIndex != 1 ||
		!reflect.DeepEqual(fieldNames(first.Changes), []string{"to", "with"}) {
		t.Errorf("first expanded rule diff is %+v", first)
	}
	withChange := findFieldChange(t, first.Changes, "with")
	if !reflect.DeepEqual(withChange.Before, map[string]string{"source": "main", "target": "primary"}) ||
		!reflect.DeepEqual(withChange.After, map[string]string{"source": "main", "target": "secondary"}) {
		t.Errorf("with change is %+v", withChange)
	}
	second := argument.Rules[1]
	if second.Status != DiffChanged || *second.BeforeIndex != 2 || *second.AfterIndex != 2 {
		t.Errorf("second expanded rule diff is %+v", second)
	}
	secondTo := findFieldChange(t, second.Changes, "to")
	if secondTo.Before != "primary.label" || secondTo.After != "secondary.label" {
		t.Errorf("second to change is %+v", secondTo)
	}

	addedTemplate := strings.Replace(before, `"templates": {"line": {`, `"templates": {"stamp": {"rules": [{"to": "stamp", "default": "x"}]}, "line": {`, 1)
	addedTemplate = strings.Replace(addedTemplate, `{"expand": "line", "with": {"source": "main", "target": "primary"}}`,
		`{"expand": "line", "with": {"source": "main", "target": "primary"}}, {"expand": "stamp"}`, 1)
	added := mustTableDiff(t, before, addedTemplate)
	if len(added.Templates) != 1 || added.Templates[0].Name != "stamp" || added.Templates[0].Status != DiffAdded ||
		added.Templates[0].After == nil || len(added.Templates[0].After.Rules) != 1 {
		t.Errorf("templates are %+v, want added stamp", added.Templates)
	}
	if len(added.Rules) != 1 || added.Rules[0].Status != DiffAdded || added.Rules[0].After.Template != "stamp" || len(added.Rules[0].After.With) != 0 {
		t.Errorf("rules are %+v, want the added expanded rule", added.Rules)
	}
}

// TestDiffOptionsAndGeneratedOnly: enabling dedupe changes only the generated
// chain, so the difference is marked generated only while options changed;
// changing mode changes options without touching the business rule list.
func TestDiffOptionsAndGeneratedOnly(t *testing.T) {
	before := `{
		"mode": "stock",
		"dedupe": false,
		"lookups": {"country": {"entries": {"US": "United States"}}},
		"rules": [
			{"from": "a", "to": "x", "lookup": "country", "unknown": "drop"},
			{"from": "b", "to": "y", "lookup": "country", "unknown": "drop"}
		]
	}`
	after := strings.Replace(before, `"dedupe": false`, `"dedupe": true`, 1)
	diff := mustTableDiff(t, before, after)
	if !diff.OptionsChanged || diff.Equal || diff.BeforeOptions.Dedupe || !diff.AfterOptions.Dedupe {
		t.Errorf("options diff is %+v", diff)
	}
	if len(diff.Rules) != 0 || len(diff.Lookups) != 0 || len(diff.Templates) != 0 {
		t.Errorf("business changes present: rules=%+v lookups=%+v templates=%+v", diff.Rules, diff.Lookups, diff.Templates)
	}
	if !diff.Chain.SpecChanged || !diff.Chain.GeneratedOnly {
		t.Errorf("chain diff is %+v, want spec changed and generated only", diff.Chain)
	}
	if diff.Chain.BeforeHash == diff.Chain.AfterHash {
		t.Errorf("hashes are equal: %q", diff.Chain.BeforeHash)
	}

	mode := mustTableDiff(t,
		`{"mode": "runtime", "rules": [{"from": "a", "to": "b"}]}`,
		`{"mode": "stock", "rules": [{"from": "a", "to": "b"}]}`)
	if !mode.OptionsChanged || mode.Equal || mode.BeforeOptions.Mode != "runtime" || mode.AfterOptions.Mode != "stock" {
		t.Errorf("mode diff is %+v", mode)
	}
	if len(mode.Rules) != 0 {
		t.Errorf("mode change reported rules: %+v", mode.Rules)
	}
	if !strings.Contains(mode.Text(), `options: mode "runtime" -> "stock", dedupe false -> false`) {
		t.Errorf("mode text is %q", mode.Text())
	}
}

// TestDiffInvalidTables: both tables must compile, and errors name the side
// that was rejected; malformed JSON fails with the decoding side.
func TestDiffInvalidTables(t *testing.T) {
	decode := func(raw string) any {
		t.Helper()
		document, err := golt.Decode([]byte(raw))
		if err != nil {
			t.Fatalf("decoding %s: %v", raw, err)
		}
		return document
	}
	valid := decode(`{"rules": [{"from": "a", "to": "b"}]}`)
	invalid := decode(`{"rules": []}`)

	if _, err := Diff(invalid, valid); err == nil || !strings.Contains(err.Error(), "in before table") {
		t.Errorf("invalid before error is %v", err)
	}
	if _, err := Diff(valid, invalid); err == nil || !strings.Contains(err.Error(), "in after table") {
		t.Errorf("invalid after error is %v", err)
	}
	if _, err := DiffJSON([]byte(`{`), []byte(`{"rules":[{"from":"a","to":"b"}]}`)); err == nil || !strings.Contains(err.Error(), "decoding before table") {
		t.Errorf("malformed before error is %v", err)
	}
	if _, err := DiffJSON([]byte(`{"rules":[{"from":"a","to":"b"}]}`), []byte(`{`)); err == nil || !strings.Contains(err.Error(), "decoding after table") {
		t.Errorf("malformed after error is %v", err)
	}
	if _, err := Diff(nil, valid); err == nil {
		t.Error("Diff accepted a nil before table")
	}
}

// TestDiffJSONAndText: one mixed change renders to stable JSON and text that
// name each changed rule, lookup entry and template, plus the chain summary.
func TestDiffJSONAndText(t *testing.T) {
	before := `{
		"lookups": {"country": {"entries": {"a": "A", "gone": "G"}}},
		"templates": {"tag": {"params": ["name"], "rules": [{"to": "{name}.tag", "default": "old"}]}},
		"rules": [
			{"from": "seed", "to": "seed"},
			{"from": "country", "to": "code", "lookup": "country", "unknown": "drop"},
			{"expand": "tag", "with": {"name": "meta"}}
		]
	}`
	after := `{
		"lookups": {"country": {"entries": {"a": "A", "kept": "G"}}},
		"templates": {"tag": {"params": ["name"], "rules": [{"to": "{name}.tag", "default": "new"}]}},
		"rules": [
			{"from": "seed", "to": "seed"},
			{"from": "country", "to": "code", "lookup": "country", "unknown": "drop"},
			{"expand": "tag", "with": {"name": "meta"}}
		]
	}`
	diff := mustTableDiff(t, before, after)
	if diff.Equal || !diff.Chain.SpecChanged || diff.Chain.GeneratedOnly || diff.OptionsChanged {
		t.Errorf("diff flags are %+v", diff)
	}

	first, err := json.Marshal(diff)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	second, err := json.Marshal(mustTableDiff(t, before, after))
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if string(first) != string(second) {
		t.Errorf("JSON is not deterministic:\n%s\n%s", first, second)
	}
	var decoded map[string]any
	if err := json.Unmarshal(first, &decoded); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	rules, ok := decoded["rules"].([]any)
	if !ok || len(rules) != 1 {
		t.Fatalf("JSON rules are %#v", decoded["rules"])
	}
	rule, _ := rules[0].(map[string]any)
	if rule["status"] != "changed" || rule["beforeIndex"] != float64(2) {
		t.Errorf("JSON rule is %#v", rule)
	}
	lookups, ok := decoded["lookups"].([]any)
	if !ok || len(lookups) != 1 {
		t.Fatalf("JSON lookups are %#v", decoded["lookups"])
	}
	lookup, _ := lookups[0].(map[string]any)
	entries, _ := lookup["entries"].([]any)
	if len(entries) != 1 {
		t.Fatalf("JSON lookup entries are %#v", lookup["entries"])
	}
	entry, _ := entries[0].(map[string]any)
	if entry["status"] != "renamed" || entry["key"] != "gone" || entry["newKey"] != "kept" {
		t.Errorf("JSON entry is %#v", entry)
	}
	templates, ok := decoded["templates"].([]any)
	if !ok || len(templates) != 1 {
		t.Fatalf("JSON templates are %#v", decoded["templates"])
	}
	template, _ := templates[0].(map[string]any)
	if template["name"] != "tag" || template["status"] != "changed" {
		t.Errorf("JSON template is %#v", template)
	}
	chain, _ := decoded["chain"].(map[string]any)
	if chain["specChanged"] != true || chain["generatedOnly"] != false {
		t.Errorf("JSON chain is %#v", chain)
	}

	text := diff.Text()
	if text != mustTableDiff(t, before, after).Text() {
		t.Error("Text is not deterministic")
	}
	for _, want := range []string{
		"rules: 1 change(s)\n",
		"  ~ rule 2 -> 2: default \"old\" -> \"new\" [template \"tag\" with {\"name\":\"meta\"}]\n",
		"lookups: 1 change(s)\n",
		"  ~ lookup \"country\"\n",
		"    ~ entry \"gone\" -> \"kept\" = \"G\"\n",
		"templates: 1 change(s)\n",
		"  ~ template \"tag\"\n",
		"    ~ rules changed\n",
		"chain: spec changed (business changes)",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("Text %q does not contain %q", text, want)
		}
	}
	if !strings.HasPrefix(text, "rules:") || !strings.HasSuffix(text, "\n") {
		t.Errorf("Text is %q", text)
	}
}
