package mapping

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// witnessMap indexes witnesses by target so tests do not depend on list order
// while still checking the report order separately.
func witnessMap(t *testing.T, report *WitnessReport) map[string]Witness {
	t.Helper()
	indexed := make(map[string]Witness, len(report.Witnesses))
	for _, witness := range report.Witnesses {
		key := witnessTargetKey(witness.Kind, witness.Rule, witness.Table, witness.Entry)
		if _, duplicate := indexed[key]; duplicate {
			t.Errorf("duplicate witness for %s", key)
		}
		indexed[key] = witness
	}
	return indexed
}

func witnessTargetKey(kind string, rule *int, table, entry string) string {
	if kind == WitnessTableEntry {
		return "entry " + table + "/" + entry
	}
	if rule == nil {
		return "rule <nil>"
	}
	return "rule " + formatDiffValue(*rule)
}

func checkWitnessInput(t *testing.T, witness Witness, want string) {
	t.Helper()
	got := canonicalKey(witness.Input)
	if !reflect.DeepEqual(got, canonicalKey(decodeJSON(t, want))) {
		t.Errorf("witness for %s has input %s, want %s",
			witnessTargetKey(witness.Kind, witness.Rule, witness.Table, witness.Entry), got, want)
	}
}

// TestWitnessesMinimalInputsPerRuleKind: with no fixtures every business rule
// except defaults and every lookup entry gets a witness built from its source
// path, with one scalar and one element per wildcard, and a constant-only
// function is reached with an empty object.
func TestWitnessesMinimalInputsPerRuleKind(t *testing.T) {
	table := `{
		"lookups": {"country": {"entries": {"US": "United States", "FR": "France"}}},
		"rules": [
			{"from": "order.id", "to": "orderId"},
			{"to": "count", "fn": "toInteger", "from": "total"},
			{"to": "items[].label", "fn": "concat", "args": [{"from": "items[].sku"}, {"value": "-"}, {"from": "items[].unit"}]},
			{"to": "currency", "fn": "concat", "args": [{"value": "u"}, {"value": "s"}, {"value": "d"}]},
			{"from": "country", "to": "region", "lookup": "country", "unknown": "drop"},
			{"from": "secret", "drop": true},
			{"to": "fallback", "default": "none"}
		]
	}`
	decoded := decodeJSON(t, table)
	before := canonicalKey(decoded)
	report, err := Witnesses(decoded, nil)
	if err != nil {
		t.Fatalf("Witnesses: %v", err)
	}
	if after := canonicalKey(decoded); after != before {
		t.Errorf("Witnesses changed the table: %s -> %s", before, after)
	}
	if len(report.Gaps) != 0 {
		t.Errorf("gaps are %+v, want none", report.Gaps)
	}
	// Six non-default rules plus two lookup entries.
	if len(report.Witnesses) != 8 {
		t.Fatalf("witnesses are %d, want 8: %+v", len(report.Witnesses), report.Witnesses)
	}
	indexed := witnessMap(t, report)
	expect := []struct {
		key   string
		input string
	}{
		{"rule 0", `{"order":{"id":"x"}}`},
		{"rule 1", `{"total":"x"}`},
		{"rule 2", `{"items":[{"sku":"x","unit":"x"}]}`},
		{"rule 3", `{}`},
		{"rule 4", `{"country":"US"}`},
		{"rule 5", `{"secret":"x"}`},
		{"entry country/US", `{"country":"US"}`},
		{"entry country/FR", `{"country":"FR"}`},
	}
	for _, want := range expect {
		witness, ok := indexed[want.key]
		if !ok {
			t.Errorf("missing witness for %s", want.key)
			continue
		}
		checkWitnessInput(t, witness, want.input)
	}
	if _, exists := indexed["rule 6"]; exists {
		t.Errorf("default rule got a witness")
	}
	// Rules come before entries, and entries follow the table order.
	order := make([]string, len(report.Witnesses))
	for index, witness := range report.Witnesses {
		order[index] = witnessTargetKey(witness.Kind, witness.Rule, witness.Table, witness.Entry)
	}
	wantOrder := []string{"rule 0", "rule 1", "rule 2", "rule 3", "rule 4", "rule 5", "entry country/US", "entry country/FR"}
	if !reflect.DeepEqual(order, wantOrder) {
		t.Errorf("witness order is %v, want %v", order, wantOrder)
	}

	// The report is deterministic across calls and JSON round trips.
	again, err := Witnesses(decoded, nil)
	if err != nil {
		t.Fatalf("second Witnesses: %v", err)
	}
	firstJSON, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("marshal first: %v", err)
	}
	secondJSON, err := json.Marshal(again)
	if err != nil {
		t.Fatalf("marshal second: %v", err)
	}
	if string(firstJSON) != string(secondJSON) {
		t.Errorf("witness JSON changed between calls:\n%s\n%s", firstJSON, secondJSON)
	}
}

// TestWitnessesSkipCoveredTargets: fixtures consume the rules and entries they
// cover; only the remaining gaps get a witness.
func TestWitnessesSkipCoveredTargets(t *testing.T) {
	table := `{
		"lookups": {"country": {"entries": {"US": "United States", "FR": "France"}}},
		"rules": [
			{"from": "order.id", "to": "orderId"},
			{"from": "country", "to": "region", "lookup": "country", "unknown": "keep"},
			{"from": "items[].sku", "to": "lines[].code"}
		]
	}`
	fixtures := []Fixture{
		{Name: "order", Input: decodeJSON(t, `{"order":{"id":"A"},"country":"US"}`)},
	}
	report, err := Witnesses(decodeJSON(t, table), fixtures)
	if err != nil {
		t.Fatalf("Witnesses: %v", err)
	}
	if len(report.Gaps) != 0 {
		t.Errorf("gaps are %+v, want none", report.Gaps)
	}
	indexed := witnessMap(t, report)
	if _, covered := indexed["rule 0"]; covered {
		t.Errorf("covered rule 0 got a witness")
	}
	if _, covered := indexed["rule 1"]; covered {
		t.Errorf("covered lookup rule 1 got a witness")
	}
	if _, covered := indexed["entry country/US"]; covered {
		t.Errorf("covered lookup entry US got a witness")
	}
	copyWitness, ok := indexed["rule 2"]
	if !ok {
		t.Fatalf("missing witness for uncovered rule 2")
	}
	checkWitnessInput(t, copyWitness, `{"items":[{"sku":"x"}]}`)
	entry, ok := indexed["entry country/FR"]
	if !ok {
		t.Fatalf("missing witness for uncovered entry FR")
	}
	checkWitnessInput(t, entry, `{"country":"FR"}`)

	// Fixtures are reported in name order and validated.
	two := []Fixture{
		{Name: "b", Input: decodeJSON(t, `{"order":{"id":"B"}}`)},
		{Name: "a", Input: decodeJSON(t, `{"order":{"id":"A"}}`)},
	}
	sorted, err := Witnesses(decodeJSON(t, table), two)
	if err != nil {
		t.Fatalf("Witnesses with two fixtures: %v", err)
	}
	if len(sorted.Witnesses) != 3 {
		t.Errorf("witnesses with two fixtures are %d, want 3: %+v", len(sorted.Witnesses), sorted.Witnesses)
	}
	bad := [][]Fixture{
		{{Name: "", Input: decodeJSON(t, `{}`)}},
		{{Name: "a", Input: decodeJSON(t, `{}`)}, {Name: "a", Input: decodeJSON(t, `{}`)}},
	}
	for _, fixtures := range bad {
		if _, err := Witnesses(decodeJSON(t, table), fixtures); err == nil {
			t.Errorf("Witnesses accepted fixtures %+v", fixtures)
		}
	}
}

// TestWitnessesLookupNormalizeAndReverse: an entry key changed by normalize
// cannot be reached and becomes a gap, while reverse tables get witnesses from
// their derived entries. Both stock and runtime lookups are covered.
func TestWitnessesLookupNormalizeAndReverse(t *testing.T) {
	// Normalization needs the runtime lookup; stock lookups reject it.
	t.Run("runtime-normalize", func(t *testing.T) {
		table := `{
			"lookups": {
				"country": {"entries": {"US": "United States", "fr": "France"}, "normalize": ["trim", "lower"]},
				"region": {"reverseOf": "country"}
			},
			"rules": [
				{"from": "country", "to": "region", "lookup": "country", "unknown": "drop"},
				{"from": "region", "to": "code", "lookup": "region", "unknown": "keep"}
			]
		}`
		report, err := Witnesses(decodeJSON(t, table), nil)
		if err != nil {
			t.Fatalf("Witnesses: %v", err)
		}
		indexed := witnessMap(t, report)
		// The lookup rule reads the first reachable entry: "fr" normalizes
		// to itself.
		lookupWitness, ok := indexed["rule 0"]
		if !ok {
			t.Fatalf("missing witness for lookup rule 0")
		}
		checkWitnessInput(t, lookupWitness, `{"country":"fr"}`)
		if _, ok := indexed["entry country/fr"]; !ok {
			t.Errorf("missing witness for reachable entry fr")
		}
		if _, ok := indexed["entry country/US"]; ok {
			t.Errorf("unreachable entry US got a witness")
		}
		gaps := make(map[string]CoverageGap, len(report.Gaps))
		for _, gap := range report.Gaps {
			gaps[witnessTargetKey(gap.Kind, gap.Rule, gap.Table, gap.Entry)] = gap
		}
		gap, ok := gaps["entry country/US"]
		if !ok {
			t.Fatalf("missing gap for entry US: %+v", report.Gaps)
		}
		if !strings.Contains(gap.Reason, "normalize") {
			t.Errorf("gap reason is %q, want it to mention normalize", gap.Reason)
		}
		// The reverse table has no normalize steps of its own, so its derived
		// entries are reachable by their own key. Its first reachable entry
		// is "United States".
		reverseRule, ok := indexed["rule 1"]
		if !ok {
			t.Fatalf("missing witness for lookup rule 1")
		}
		checkWitnessInput(t, reverseRule, `{"region":"United States"}`)
		for entry, input := range map[string]string{
			"entry region/United States": `{"region":"United States"}`,
			"entry region/France":        `{"region":"France"}`,
		} {
			reverseWitness, ok := indexed[entry]
			if !ok {
				t.Errorf("missing witness for %s: %+v", entry, report.Witnesses)
				continue
			}
			checkWitnessInput(t, reverseWitness, input)
		}
		if len(report.Gaps) != 1 {
			t.Errorf("gaps are %+v, want only country/US", report.Gaps)
		}
	})
	t.Run("stock-reverse", func(t *testing.T) {
		table := `{
			"mode": "stock",
			"lookups": {
				"country": {"entries": {"US": "United States", "FR": "France"}},
				"region": {"reverseOf": "country"}
			},
			"rules": [
				{"from": "country", "to": "region", "lookup": "country", "unknown": "drop"},
				{"from": "region", "to": "code", "lookup": "region", "unknown": "keep"}
			]
		}`
		report, err := Witnesses(decodeJSON(t, table), nil)
		if err != nil {
			t.Fatalf("Witnesses: %v", err)
		}
		if len(report.Gaps) != 0 {
			t.Errorf("gaps are %+v, want none", report.Gaps)
		}
		indexed := witnessMap(t, report)
		for entry, input := range map[string]string{
			"entry country/US":           `{"country":"US"}`,
			"entry country/FR":           `{"country":"FR"}`,
			"entry region/United States": `{"region":"United States"}`,
			"entry region/France":        `{"region":"France"}`,
		} {
			witness, ok := indexed[entry]
			if !ok {
				t.Errorf("missing witness for %s: %+v", entry, report.Witnesses)
				continue
			}
			checkWitnessInput(t, witness, input)
		}
	})
}

// TestWitnessesDedupeKeepsRuleCoverageSeparate: dedupe shares a dictionary
// entry and gather helpers across rules. A fixture that covers one copy rule
// must not mark another rule covered, and every remaining rule and entry gets
// a witness that the trace accepts.
func TestWitnessesDedupeKeepsRuleCoverageSeparate(t *testing.T) {
	table := `{
		"mode": "stock",
		"dedupe": true,
		"lookups": {"country": {"entries": {"US": "United States", "FR": "France"}}},
		"rules": [
			{"from": "shipper.name", "to": "shipperName"},
			{"from": "consignee.name", "to": "consigneeName"},
			{"from": "country", "to": "region", "lookup": "country", "unknown": "drop"}
		]
	}`
	fixtures := []Fixture{
		{Name: "shipper", Input: decodeJSON(t, `{"shipper":{"name":"A"}}`)},
	}
	report, err := Witnesses(decodeJSON(t, table), fixtures)
	if err != nil {
		t.Fatalf("Witnesses: %v", err)
	}
	if len(report.Gaps) != 0 {
		t.Errorf("gaps are %+v, want none", report.Gaps)
	}
	indexed := witnessMap(t, report)
	if _, covered := indexed["rule 0"]; covered {
		t.Errorf("covered rule 0 got a witness")
	}
	ruleOne, ok := indexed["rule 1"]
	if !ok {
		t.Fatalf("missing witness for rule 1: %+v", report.Witnesses)
	}
	checkWitnessInput(t, ruleOne, `{"consignee":{"name":"x"}}`)
	ruleTwo, ok := indexed["rule 2"]
	if !ok {
		t.Fatalf("missing witness for lookup rule 2: %+v", report.Witnesses)
	}
	checkWitnessInput(t, ruleTwo, `{"country":"US"}`)
	for _, entry := range []string{"entry country/US", "entry country/FR"} {
		if _, ok := indexed[entry]; !ok {
			t.Errorf("missing witness for %s", entry)
		}
	}
}

// TestWitnessesTextAndErrors: the text form is compact and deterministic, and
// invalid tables and JSON are rejected.
func TestWitnessesTextAndErrors(t *testing.T) {
	table := `{"rules": [{"from": "order.id", "to": "orderId"}]}`
	covered, err := Witnesses(decodeJSON(t, table), []Fixture{
		{Name: "order", Input: decodeJSON(t, `{"order":{"id":"A"}}`)},
	})
	if err != nil {
		t.Fatalf("Witnesses: %v", err)
	}
	if got := covered.Text(); got != "no coverage gaps\n" {
		t.Errorf("empty Text is %q", got)
	}

	report, err := Witnesses(decodeJSON(t, table), nil)
	if err != nil {
		t.Fatalf("Witnesses: %v", err)
	}
	wantText := "witnesses: 1\n  rule 0: {\"order\":{\"id\":\"x\"}}\n"
	if got := report.Text(); got != wantText {
		t.Errorf("Text is %q, want %q", got, wantText)
	}

	gapTable := `{
		"lookups": {"country": {"entries": {"US": "United States"}, "normalize": ["lower"]}},
		"rules": [{"from": "country", "to": "region", "lookup": "country", "unknown": "drop"}]
	}`
	gapReport, err := Witnesses(decodeJSON(t, gapTable), []Fixture{
		{Name: "country", Input: decodeJSON(t, `{"country":"us"}`)},
	})
	if err != nil {
		t.Fatalf("Witnesses with gap: %v", err)
	}
	gapText := gapReport.Text()
	if !strings.HasPrefix(gapText, "gaps without witness: 1\n") ||
		!strings.Contains(gapText, `table entry "country" "US"`) ||
		!strings.Contains(gapText, "normalize") {
		t.Errorf("gap Text is %q", gapText)
	}

	if _, err := WitnessesJSON([]byte(`{"rules": [`), nil); err == nil {
		t.Errorf("WitnessesJSON accepted broken JSON")
	}
	broken := map[string]any{"rules": []any{map[string]any{"from": "a", "to": "b", "fn": "noSuchFunction"}}}
	if _, err := Witnesses(broken, nil); err == nil {
		t.Errorf("Witnesses accepted an unknown function")
	}
}

// TestAffectedFixturesStatuses: a fixture is changed when the outputs differ,
// candidate when it touched a changed target without changing output, and
// unaffected otherwise.
func TestAffectedFixturesStatuses(t *testing.T) {
	before := `{
		"lookups": {"country": {"entries": {"US": "United States", "FR": "France"}}},
		"rules": [
			{"from": "order.id", "to": "orderId"},
			{"from": "country", "to": "region", "lookup": "country", "unknown": "drop"},
			{"from": "note", "to": "note"}
		]
	}`
	after := `{
		"lookups": {"country": {"entries": {"US": "USA", "FR": "France"}}},
		"rules": [
			{"from": "order.id", "to": "orderId"},
			{"from": "country", "to": "region", "lookup": "country", "unknown": "drop"},
			{"from": "note", "to": "note"}
		]
	}`
	fixtures := []Fixture{
		{Name: "unaffected", Input: decodeJSON(t, `{"order":{"id":"A"}}`)},
		{Name: "changed", Input: decodeJSON(t, `{"country":"US"}`)},
		{Name: "candidate", Input: decodeJSON(t, `{"country":"FR"}`)},
	}
	report, err := AffectedFixtures(decodeJSON(t, before), decodeJSON(t, after), fixtures)
	if err != nil {
		t.Fatalf("AffectedFixtures: %v", err)
	}
	if report.Equal {
		t.Errorf("report says the tables are equal")
	}
	// Fixtures are sorted by name.
	names := make([]string, len(report.Fixtures))
	for index, impact := range report.Fixtures {
		names[index] = impact.Name
	}
	if want := []string{"candidate", "changed", "unaffected"}; !reflect.DeepEqual(names, want) {
		t.Errorf("fixture order is %v, want %v", names, want)
	}
	indexed := make(map[string]FixtureImpact, len(report.Fixtures))
	for _, impact := range report.Fixtures {
		indexed[impact.Name] = impact
	}
	if got := indexed["unaffected"]; got.Status != FixtureUnaffected || len(got.Matches) != 0 {
		t.Errorf("unaffected fixture is %+v", got)
	}
	if got := indexed["changed"]; got.Status != FixtureChanged {
		t.Errorf("changed fixture is %+v", got)
	} else {
		wantMatches := []FixtureMatch{
			{Kind: MatchTableEntry, Side: SideBefore, Table: "country", Entry: "US"},
			{Kind: MatchTableEntry, Side: SideAfter, Table: "country", Entry: "US"},
		}
		if !reflect.DeepEqual(got.Matches, wantMatches) {
			t.Errorf("changed matches are %+v, want %+v", got.Matches, wantMatches)
		}
	}
	// FR is unchanged, so touching it is not a candidate on its own; the
	// candidate case needs a table level lookup change. The fixture is
	// unaffected here.
	if got := indexed["candidate"]; got.Status != FixtureUnaffected || len(got.Matches) != 0 {
		t.Errorf("FR-only fixture is %+v, want unaffected", got)
	}

	// Equal tables produce equal reports with no matches.
	equal, err := AffectedFixtures(decodeJSON(t, before), decodeJSON(t, before), fixtures)
	if err != nil {
		t.Fatalf("AffectedFixtures equal: %v", err)
	}
	if !equal.Equal {
		t.Errorf("equal report says the tables differ")
	}
	for _, impact := range equal.Fixtures {
		if impact.Status != FixtureUnaffected || len(impact.Matches) != 0 {
			t.Errorf("equal fixture %q is %+v", impact.Name, impact)
		}
	}
}

// TestAffectedFixturesCandidateForTableLevelChange: a lookup normalize change
// leaves the output alone for a fixture using a reachable key, but marks the
// fixture as a candidate that touched the changed table.
func TestAffectedFixturesCandidateForTableLevelChange(t *testing.T) {
	before := `{
		"lookups": {"country": {"entries": {"us": "United States"}}},
		"rules": [{"from": "country", "to": "region", "lookup": "country", "unknown": "keep"}]
	}`
	after := `{
		"lookups": {"country": {"entries": {"us": "United States"}, "normalize": ["lower"]}},
		"rules": [{"from": "country", "to": "region", "lookup": "country", "unknown": "keep"}]
	}`
	fixtures := []Fixture{
		{Name: "hit", Input: decodeJSON(t, `{"country":"us"}`)},
		{Name: "miss", Input: decodeJSON(t, `{"country":"zz"}`)},
	}
	report, err := AffectedFixtures(decodeJSON(t, before), decodeJSON(t, after), fixtures)
	if err != nil {
		t.Fatalf("AffectedFixtures: %v", err)
	}
	indexed := make(map[string]FixtureImpact, len(report.Fixtures))
	for _, impact := range report.Fixtures {
		indexed[impact.Name] = impact
	}
	hit := indexed["hit"]
	if hit.Status != FixtureCandidate {
		t.Fatalf("hit fixture is %+v, want candidate", hit)
	}
	want := []FixtureMatch{
		{Kind: MatchLookup, Side: SideBefore, Table: "country"},
		{Kind: MatchLookup, Side: SideAfter, Table: "country"},
	}
	if !reflect.DeepEqual(hit.Matches, want) {
		t.Errorf("hit matches are %+v, want %+v", hit.Matches, want)
	}
	if got := indexed["miss"]; got.Status != FixtureUnaffected || len(got.Matches) != 0 {
		t.Errorf("miss fixture is %+v, want unaffected", got)
	}
}

// TestAffectedFixturesMovedRuleAndReverseTable: a moved rule marks a fixture
// that exercised it as a candidate even though the output matches, and entry
// changes in a reverse table are reported through its derived entries.
func TestAffectedFixturesMovedRuleAndReverseTable(t *testing.T) {
	before := `{
		"lookups": {"country": {"entries": {"US": "United States", "FR": "France"}}, "code": {"reverseOf": "country"}},
		"rules": [
			{"from": "a", "to": "x"},
			{"from": "b", "to": "y"},
			{"from": "code", "to": "mark", "lookup": "code", "unknown": "keep"}
		]
	}`
	after := `{
		"lookups": {"country": {"entries": {"US": "USA", "FR": "France"}}, "code": {"reverseOf": "country"}},
		"rules": [
			{"from": "b", "to": "y"},
			{"from": "a", "to": "x"},
			{"from": "code", "to": "mark", "lookup": "code", "unknown": "keep"}
		]
	}`
	fixtures := []Fixture{
		{Name: "moved", Input: decodeJSON(t, `{"a":1,"b":2}`)},
		{Name: "reverse-hit", Input: decodeJSON(t, `{"code":"United States"}`)},
		{Name: "reverse-other", Input: decodeJSON(t, `{"code":"France"}`)},
	}
	report, err := AffectedFixtures(decodeJSON(t, before), decodeJSON(t, after), fixtures)
	if err != nil {
		t.Fatalf("AffectedFixtures: %v", err)
	}
	indexed := make(map[string]FixtureImpact, len(report.Fixtures))
	for _, impact := range report.Fixtures {
		indexed[impact.Name] = impact
	}
	moved := indexed["moved"]
	if moved.Status != FixtureCandidate {
		t.Fatalf("moved fixture is %+v, want candidate", moved)
	}
	hasRuleMatch := false
	for _, match := range moved.Matches {
		if match.Kind == MatchRule {
			hasRuleMatch = true
		}
	}
	if !hasRuleMatch {
		t.Errorf("moved matches are %+v, want a rule match", moved.Matches)
	}

	reverseHit := indexed["reverse-hit"]
	if reverseHit.Status != FixtureChanged {
		t.Fatalf("reverse-hit fixture is %+v, want changed", reverseHit)
	}
	wantMatch := FixtureMatch{Kind: MatchTableEntry, Side: SideBefore, Table: "code", Entry: "United States"}
	if !containsFixtureMatch(reverseHit.Matches, wantMatch) {
		t.Errorf("reverse-hit matches are %+v, want %+v", reverseHit.Matches, wantMatch)
	}
	if got := indexed["reverse-other"]; got.Status != FixtureUnaffected || len(got.Matches) != 0 {
		t.Errorf("reverse-other fixture is %+v, want unaffected", got)
	}
}

func containsFixtureMatch(matches []FixtureMatch, want FixtureMatch) bool {
	for _, match := range matches {
		if reflect.DeepEqual(match, want) {
			return true
		}
	}
	return false
}

// TestAffectedFixturesTextAndErrors: text output is compact and deterministic;
// fixture validation, decoding and table errors are reported.
func TestAffectedFixturesTextAndErrors(t *testing.T) {
	before := `{"rules": [{"from": "a", "to": "x"}, {"from": "b", "to": "y"}]}`
	after := `{"rules": [{"from": "b", "to": "y"}, {"from": "a", "to": "x"}]}`
	report, err := AffectedFixturesJSON([]byte(before), []byte(after), []Fixture{
		{Name: "second", Input: decodeJSON(t, `{"b":2}`)},
		{Name: "first", Input: decodeJSON(t, `{"c":3}`)},
	})
	if err != nil {
		t.Fatalf("AffectedFixturesJSON: %v", err)
	}
	wantText := "tables: differ\n" +
		"fixtures: 2\n" +
		"  unaffected \"first\"\n" +
		"  candidate \"second\": changed rule 1 (before), changed rule 0 (after)\n"
	if got := report.Text(); got != wantText {
		t.Errorf("Text is %q, want %q", got, wantText)
	}

	none, err := AffectedFixturesJSON([]byte(before), []byte(before), nil)
	if err != nil {
		t.Fatalf("AffectedFixturesJSON without fixtures: %v", err)
	}
	if got := none.Text(); got != "tables: equal\nfixtures: none\n" {
		t.Errorf("empty Text is %q", got)
	}

	if _, err := AffectedFixturesJSON([]byte(`{"rules": [`), []byte(after), nil); err == nil {
		t.Errorf("AffectedFixturesJSON accepted broken before JSON")
	}
	if _, err := AffectedFixturesJSON([]byte(before), []byte(`{"rules": [`), nil); err == nil {
		t.Errorf("AffectedFixturesJSON accepted broken after JSON")
	}
	if _, err := AffectedFixtures(decodeJSON(t, before), decodeJSON(t, after), []Fixture{
		{Name: "", Input: decodeJSON(t, `{}`)},
	}); err == nil {
		t.Errorf("AffectedFixtures accepted an empty fixture name")
	}
	broken := map[string]any{"rules": []any{map[string]any{"from": "a", "to": "b", "fn": "noSuchFunction"}}}
	if _, err := AffectedFixtures(broken, decodeJSON(t, after), nil); err == nil {
		t.Errorf("AffectedFixtures accepted an unknown function")
	}
}
