package mapping

import (
	"strings"
	"testing"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/diff"
)

// dedupePair compiles a table with "dedupe": true twice: once as written and
// once with dedupe disabled, so a test can check both produce the same output.
func dedupePair(t *testing.T, dedupeTable string) (*golt.Chainr, *golt.Chainr) {
	t.Helper()
	plainTable := strings.Replace(dedupeTable, `"dedupe": true,`, `"dedupe": false,`, 1)
	if plainTable == dedupeTable {
		t.Fatalf("table does not set dedupe to true: %s", dedupeTable)
	}
	return compileTable(t, dedupeTable), compileTable(t, plainTable)
}

// checkDedupeDifferential runs each input through the dedupe chain and the
// plain stock chain and requires identical output.
func checkDedupeDifferential(t *testing.T, dedupeTable string, inputs []string) {
	t.Helper()
	dedupe, plain := dedupePair(t, dedupeTable)
	for _, input := range inputs {
		want, err := plain.Transform(decodeJSON(t, input), nil)
		if err != nil {
			t.Fatalf("plain transform %s: %v", input, err)
		}
		got, err := dedupe.Transform(decodeJSON(t, input), nil)
		if err != nil {
			t.Fatalf("dedupe transform %s: %v", input, err)
		}
		if differences := diff.Compare(want, got); len(differences) != 0 {
			t.Errorf("dedupe output for %s differs from plain stock output: %v", input, differences)
		}
	}
}

func chainOperations(t *testing.T, spec *golt.Array) []string {
	t.Helper()
	operations := make([]string, 0, spec.Len())
	for _, item := range spec.Items() {
		entry, ok := item.(interface{ Get(string) (any, bool) })
		if !ok {
			t.Fatalf("step is %T, want an object", item)
		}
		operation, _ := entry.Get("operation")
		operations = append(operations, operation.(string))
	}
	return operations
}

// TestStockDedupeSharedDictionary compiles two rules reading one table through
// one dictionary and checks the generated chain and its output.
func TestStockDedupeSharedDictionary(t *testing.T) {
	table := `{
		"mode": "stock",
		"dedupe": true,
		"lookups": {"country": {"entries": {
			"United States": "US",
			"Hong Kong, China": "HK",
			"Côte d'Ivoire": "CI"
		}}},
		"rules": [
			{"from": "shipper.country", "to": "parties.shipper.countryCode", "lookup": "country", "unknown": "default", "default": "UNKNOWN"},
			{"from": "consignee.country", "to": "parties.consignee.countryCode", "lookup": "country", "unknown": "default", "default": "UNKNOWN"},
			{"from": "origin", "to": "parties.originCode", "lookup": "country", "unknown": "default", "default": "UNKNOWN"}
		]
	}`
	spec, err := CompileJSON([]byte(table))
	if err != nil {
		t.Fatalf("CompileJSON: %v", err)
	}
	wantOperations := []string{"shift", "shift", "shift", "remove"}
	if operations := chainOperations(t, spec); strings.Join(operations, ",") != strings.Join(wantOperations, ",") {
		t.Errorf("operations are %v, want %v", operations, wantOperations)
	}
	compiled := mustMarshal(t, spec)
	if strings.Contains(compiled, LookupFunctionName) {
		t.Errorf("deduped stock spec calls the runtime lookup function: %s", compiled)
	}
	if count := strings.Count(compiled, "#(US)"); count != 1 {
		t.Errorf("table entry US appears %d times in the deduped spec, want 1", count)
	}
	plain := strings.Replace(table, `"dedupe": true,`, `"dedupe": false,`, 1)
	plainSpec, err := CompileJSON([]byte(plain))
	if err != nil {
		t.Fatalf("CompileJSON plain: %v", err)
	}
	if count := strings.Count(mustMarshal(t, plainSpec), "#(US)"); count != 3 {
		t.Errorf("table entry US appears %d times in the plain stock spec, want 3", count)
	}
	runMapping(t, table,
		`{"shipper": {"country": "United States"}, "consignee": {"country": "Hong Kong, China"}, "origin": "Côte d'Ivoire"}`,
		`{"parties": {
			"shipper": {"countryCode": "US"},
			"consignee": {"countryCode": "HK"},
			"originCode": "CI"
		}}`)
	runMapping(t, table,
		`{"shipper": {"country": "Atlantis"}, "consignee": {}, "origin": null}`,
		`{"parties": {"shipper": {"countryCode": "UNKNOWN"}}}`)
	runMapping(t, table, `{}`, `null`)
	runMapping(t, table,
		`{"shipper": {"country": "United States"}, "consignee": {"country": "France"}}`,
		`{"parties": {
			"shipper": {"countryCode": "US"},
			"consignee": {"countryCode": "UNKNOWN"}
		}}`)
	checkDedupeDifferential(t, table, []string{
		`{"shipper": {"country": "United States"}, "consignee": {"country": "Hong Kong, China"}, "origin": "Côte d'Ivoire"}`,
		`{"shipper": {"country": "Atlantis"}, "consignee": {}, "origin": null}`,
		`{"shipper": null, "consignee": null, "origin": null}`,
		`{}`,
		`{"shipper": {"country": "United States"}}`,
		`{"shipper": {"country": ""}, "consignee": {"country": 0}}`,
		`{"shipper": {"country": "United States", "extra": [1, 2]}, "untouched": {"a": null}}`,
	})
}

// TestStockDedupePoliciesAndGroups groups rules by table and unknown policy, so
// one table used with three policies gets three dictionaries, and a second
// table gets its own.
func TestStockDedupePoliciesAndGroups(t *testing.T) {
	table := `{
		"mode": "stock",
		"dedupe": true,
		"lookups": {
			"country": {"entries": {"United States": "US", "France": "FR"}},
			"status": {"entries": {"new": "N", "done": "D"}}
		},
		"rules": [
			{"from": "a", "to": "outA", "lookup": "country", "unknown": "drop"},
			{"from": "b", "to": "outB", "lookup": "country", "unknown": "drop"},
			{"from": "c", "to": "outC", "lookup": "country", "unknown": "keep"},
			{"from": "d", "to": "outD", "lookup": "country", "unknown": "keep"},
			{"from": "e", "to": "outE", "lookup": "country", "unknown": "default", "default": "OTHER"},
			{"from": "f", "to": "outF", "lookup": "country", "unknown": "default", "default": "OTHER"},
			{"from": "g", "to": "outG", "lookup": "status", "unknown": "drop"},
			{"from": "h", "to": "outH", "lookup": "status", "unknown": "drop"}
		]
	}`
	spec, err := CompileJSON([]byte(table))
	if err != nil {
		t.Fatalf("CompileJSON: %v", err)
	}
	compiled := mustMarshal(t, spec)
	if count := strings.Count(compiled, "#(US)"); count != 3 {
		t.Errorf("country entry US appears %d times across the three policy dictionaries, want 3", count)
	}
	if count := strings.Count(compiled, "#(N)"); count != 1 {
		t.Errorf("status entry N appears %d times in the deduped spec, want 1", count)
	}
	runMapping(t, table,
		`{"a": "France", "b": "Atlantis", "c": "Atlantis", "d": "France", "e": "Atlantis", "f": "France", "g": "done", "h": "weird"}`,
		`{"outA": "FR", "outC": "Atlantis", "outD": "FR", "outE": "OTHER", "outF": "FR", "outG": "D"}`)
	runMapping(t, table,
		`{"a": 1, "b": true, "c": 1, "d": true, "e": "", "f": null, "g": "new", "h": null}`,
		`{"outC": 1, "outD": true, "outE": "OTHER", "outG": "N"}`)
	checkDedupeDifferential(t, table, []string{
		`{"a": "France", "b": "Atlantis", "c": "Atlantis", "d": "France", "e": "Atlantis", "f": "France", "g": "done", "h": "weird"}`,
		`{"a": 1, "b": true, "c": 1, "d": true, "e": "", "f": null, "g": "new", "h": null}`,
		`{"a": null, "b": null, "c": null, "d": null, "e": null, "f": null, "g": null, "h": null}`,
		`{}`,
		`{"a": "France"}`,
		`{"nested": {"a": "France", "b": "United States"}}`,
	})
}

// TestStockDedupeMixedRules combines deduped lookups with an inline array
// lookup, a single-rule lookup, copy, function, default and drop rules on the
// same or adjacent sources.
func TestStockDedupeMixedRules(t *testing.T) {
	table := `{
		"mode": "stock",
		"dedupe": true,
		"lookups": {"status": {"entries": {"new": "N", "done": "D"}}},
		"rules": [
			{"from": "items[].status", "to": "lines[].code", "lookup": "status", "unknown": "drop"},
			{"from": "a.status", "to": "a.code", "lookup": "status", "unknown": "drop"},
			{"from": "b.status", "to": "b.code", "lookup": "status", "unknown": "drop"},
			{"from": "a.status", "to": "a.raw"},
			{"from": "b.status", "to": "b.label", "fn": "toUpper"},
			{"from": "c", "to": "c.code", "lookup": "status", "unknown": "default", "default": "X"},
			{"to": "fixed", "default": "D"},
			{"from": "secret", "drop": true},
			{"to": "combined", "fn": "concat", "args": [
				{"from": "a.status"}, {"value": "-"}, {"from": "b.status"}
			]}
		]
	}`
	runMapping(t, table,
		`{"a": {"status": "new"}, "b": {"status": "done"}, "c": "weird", "items": [{"status": "new"}, {"status": "x"}], "secret": "hide", "fixed": 1}`,
		`{
			"lines": [{"code": "N"}, {}],
			"a": {"code": "N", "raw": "new"},
			"b": {"code": "D", "label": "DONE"},
			"c": {"code": "X"},
			"fixed": "D",
			"combined": "new-done"
		}`)
	checkDedupeDifferential(t, table, []string{
		`{"a": {"status": "new"}, "b": {"status": "done"}, "c": "weird", "items": [{"status": "new"}, {"status": "x"}], "secret": "hide", "fixed": 1}`,
		`{"a": {"status": "new"}, "b": {"status": "done"}, "c": "weird", "items": []}`,
		`{"a": {"status": "new"}, "b": {"status": "done"}}`,
		`{"a": {"status": null}, "b": {}, "items": [{"status": null}, {}]}`,
		`{"a": {}, "b": {"status": "done"}, "items": [{"status": "done"}]}`,
		`{}`,
		`{"secret": {"nested": 1}, "other": [1, 2, 3]}`,
	})
}

// TestStockDedupeFallsBackToPlainSpec: without a group of at least two
// eligible rules the compiled spec is byte-for-byte the plain stock spec.
func TestStockDedupeFallsBackToPlainSpec(t *testing.T) {
	tables := []string{
		`{
			"mode": "stock",
			"dedupe": true,
			"lookups": {"country": {"entries": {"United States": "US"}}},
			"rules": [
				{"from": "origin", "to": "code", "lookup": "country", "unknown": "drop"}
			]
		}`,
		`{
			"mode": "stock",
			"dedupe": true,
			"lookups": {"status": {"entries": {"new": "N"}}},
			"rules": [
				{"from": "items[].status", "to": "lines[].code", "lookup": "status", "unknown": "drop"},
				{"from": "rows[].status", "to": "cells[].code", "lookup": "status", "unknown": "drop"}
			]
		}`,
		`{
			"mode": "stock",
			"dedupe": true,
			"lookups": {"country": {"entries": {"United States": "US"}}},
			"rules": [
				{"from": "a", "to": "outA", "lookup": "country", "unknown": "drop"},
				{"from": "b", "to": "outB", "lookup": "country", "unknown": "keep"}
			]
		}`,
		`{
			"mode": "stock",
			"dedupe": true,
			"rules": [
				{"from": "a", "to": "b"},
				{"from": "c", "to": "d"}
			]
		}`,
	}
	for _, table := range tables {
		dedupeSpec, err := CompileJSON([]byte(table))
		if err != nil {
			t.Fatalf("CompileJSON dedupe: %v", err)
		}
		plain := strings.Replace(table, `"dedupe": true,`, `"dedupe": false,`, 1)
		plainSpec, err := CompileJSON([]byte(plain))
		if err != nil {
			t.Fatalf("CompileJSON plain: %v", err)
		}
		if got, want := mustMarshal(t, dedupeSpec), mustMarshal(t, plainSpec); got != want {
			t.Errorf("dedupe spec without a shared group differs from plain spec\n got: %s\nwant: %s", got, want)
		}
	}
}

// TestStockDedupeStagingNamesDoNotCollide uses input and output members named
// like the staging members and like the temporary mapping member.
func TestStockDedupeStagingNamesDoNotCollide(t *testing.T) {
	table := `{
		"mode": "stock",
		"dedupe": true,
		"lookups": {"status": {"entries": {"new": "N"}}},
		"rules": [
			{"from": "_golt_input", "to": "out1", "lookup": "status", "unknown": "drop"},
			{"from": "_golt_dict", "to": "out2", "lookup": "status", "unknown": "drop"},
			{"from": "_golt_codes.value", "to": "out3", "lookup": "status", "unknown": "drop"},
			{"from": "_golt_codes.value", "to": "_golt_codes", "lookup": "status", "unknown": "drop"},
			{"from": "_golt_input", "to": "_golt_input", "lookup": "status", "unknown": "drop"},
			{"from": "_golt_dict", "to": "copied"},
			{"from": "plain", "to": "_golt_mapping"}
		]
	}`
	runMapping(t, table,
		`{"_golt_input": "new", "_golt_dict": "new", "_golt_codes": {"value": "new"}, "plain": "kept", "else": {"a": 1}}`,
		`{
			"out1": "N",
			"out2": "N",
			"out3": "N",
			"_golt_codes": "N",
			"_golt_input": "N",
			"copied": "new",
			"_golt_mapping": "kept"
		}`)
	runMapping(t, table,
		`{"_golt_input": "unknown", "_golt_dict": "new", "_golt_codes": {"value": "unknown"}, "plain": "kept"}`,
		`{"out2": "N", "copied": "new", "_golt_mapping": "kept"}`)
	checkDedupeDifferential(t, table, []string{
		`{"_golt_input": "new", "_golt_dict": "new", "_golt_codes": {"value": "new"}, "plain": "kept", "else": {"a": 1}}`,
		`{"_golt_input": "unknown", "_golt_dict": "new", "_golt_codes": {"value": "unknown"}, "plain": "kept"}`,
		`{"_golt_codes": {"value": null}, "_golt_dict": null, "plain": null}`,
		`{}`,
	})
}

// TestStockDedupeProvenance traces a deduped chain: generated gather,
// dictionary and scatter rules keep generated origins, dictionary entries
// stand for every rule in their group, and the underlying business rules keep
// their origins under the input staging path.
func TestStockDedupeProvenance(t *testing.T) {
	table := `{
		"mode": "stock",
		"dedupe": true,
		"lookups": {"country": {"entries": {"United States": "US", "France": "FR"}}},
		"rules": [
			{"from": "shipper", "to": "code1", "lookup": "country", "unknown": "default", "default": "OTHER"},
			{"from": "consignee", "to": "code2", "lookup": "country", "unknown": "default", "default": "OTHER"},
			{"from": "name", "to": "label"}
		]
	}`
	chain := compileTable(t, table)
	report, err := chain.Trace(decodeJSON(t, `{"shipper": "United States", "consignee": "Atlantis", "name": "Ada"}`), nil)
	if err != nil {
		t.Fatalf("Trace: %v", err)
	}
	checkValue(t, `{"code1": "US", "code2": "OTHER", "label": "Ada"}`, report.Output)
	if len(report.Coverage.Tables) != 1 {
		t.Fatalf("table coverage is %+v, want one table", report.Coverage.Tables)
	}
	coverage := report.Coverage.Tables[0]
	if coverage.Name != "country" || coverage.Mode != "stock" ||
		len(coverage.BusinessRules) != 2 ||
		!equalInts(coverage.BusinessRules, []int{0, 1}) ||
		coverage.TotalEntries != 2 || coverage.UsedEntries != 1 ||
		!equalStrings(coverage.CoveredEntries, []string{"United States"}) ||
		!equalStrings(coverage.UncoveredEntries, []string{"France"}) {
		t.Errorf("table coverage is %+v", coverage)
	}
	matchedEntry := false
	matchedFallback := false
	matchedBusiness := false
	for _, rule := range report.Coverage.Rules {
		if rule.Origin == nil {
			t.Errorf("rule %s has no origin: %+v", rule.Rule, rule)
			continue
		}
		if rule.Origin.Kind == golt.OriginTableEntry && rule.Matches > 0 &&
			equalTableEntries(rule.Origin.TableEntries, []golt.TableEntryRef{{Table: "country", Entry: "United States"}}) &&
			equalInts(rule.Origin.BusinessRules, []int{0, 1}) {
			matchedEntry = true
		}
		if rule.Origin.Kind == golt.OriginTableFallback && rule.Matches > 0 &&
			equalInts(rule.Origin.BusinessRules, []int{0, 1}) {
			matchedFallback = true
		}
		if rule.Step == 2 && rule.Rule == "$._golt_input.name" && rule.Origin.Kind == golt.OriginRule &&
			equalInts(rule.Origin.BusinessRules, []int{2}) {
			matchedBusiness = true
		}
	}
	if !matchedEntry || !matchedFallback || !matchedBusiness {
		t.Errorf("coverage has entry %v, fallback %v, business %v; rules=%+v",
			matchedEntry, matchedFallback, matchedBusiness, report.Coverage.Rules)
	}
	if unused := report.Coverage.UnusedRules(); len(unused) != 0 {
		t.Errorf("UnusedRules is %+v, want none for generated dedupe rules", unused)
	}
	if len(chain.Provenance().Tables) != 1 || chain.Provenance().Tables[0].Name != "country" {
		t.Errorf("provenance tables are %+v", chain.Provenance().Tables)
	}
}

// TestStockDedupeSpecialKeysAndValues: escaped dictionary entries and values
// work when the dictionary is shared, including numbers and booleans matched
// by their text and a keep fallback preserving the source type.
func TestStockDedupeSpecialKeysAndValues(t *testing.T) {
	table := `{
		"mode": "stock",
		"dedupe": true,
		"lookups": {"m": {"entries": {
			"@": "at", "a.b": "dot", "a\\b": "slash",
			"#(x)": "hashkey", "é": "accent", "1": "one", "true": "yes"
		}}},
		"rules": [
			{"from": "s1", "to": "out1", "lookup": "m", "unknown": "keep"},
			{"from": "s2", "to": "out2", "lookup": "m", "unknown": "keep"}
		]
	}`
	runMapping(t, table,
		`{"s1": "*", "s2": "a.b"}`,
		`{"out1": "*", "out2": "dot"}`)
	runMapping(t, table,
		`{"s1": "a\\b", "s2": "#(x)"}`,
		`{"out1": "slash", "out2": "hashkey"}`)
	runMapping(t, table,
		`{"s1": 1, "s2": true}`,
		`{"out1": "one", "out2": "yes"}`)
	runMapping(t, table,
		`{"s1": 2, "s2": false}`,
		`{"out1": 2, "out2": false}`)
	checkDedupeDifferential(t, table, []string{
		`{"s1": "*", "s2": "a.b"}`,
		`{"s1": "a\\b", "s2": "#(x)"}`,
		`{"s1": "é", "s2": "@"}`,
		`{"s1": 1, "s2": true}`,
		`{"s1": 2, "s2": false}`,
		`{"s1": null, "s2": null}`,
		`{}`,
		`{"s1": {"nested": 1}, "s2": ["a", "b"]}`,
	})
}

func equalInts(got, want []int) bool {
	if len(got) != len(want) {
		return false
	}
	for index := range want {
		if got[index] != want[index] {
			return false
		}
	}
	return true
}

func equalStrings(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for index := range want {
		if got[index] != want[index] {
			return false
		}
	}
	return true
}

func equalTableEntries(got, want []golt.TableEntryRef) bool {
	if len(got) != len(want) {
		return false
	}
	for index := range want {
		if got[index] != want[index] {
			return false
		}
	}
	return true
}
