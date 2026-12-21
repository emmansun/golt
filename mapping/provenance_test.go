package mapping

import (
	"reflect"
	"testing"

	"github.com/emmansun/golt"
)

// TestRuntimeLookupProvenance: a runtime lookup chain carries provenance for
// its generated rules and its lookup table, its trace reports entry coverage,
// and each origin names the business rule and table that produced the rule.
func TestRuntimeLookupProvenance(t *testing.T) {
	table := `{
		"lookups": {"country": {"entries": {"United States": "US", "France": "FR"}}},
		"rules": [
			{"from": "country", "to": "code", "lookup": "country", "unknown": "drop"}
		]
	}`
	chain := compileTable(t, table)
	provenance := chain.Provenance()
	if provenance == nil {
		t.Fatal("Provenance is nil for a compiled mapping")
	}
	if len(provenance.Tables) != 1 {
		t.Fatalf("Tables are %+v, want one table", provenance.Tables)
	}
	tableOrigin := provenance.Tables[0]
	if tableOrigin.Name != "country" || tableOrigin.Mode != "runtime" ||
		!reflect.DeepEqual(tableOrigin.BusinessRules, []int{0}) ||
		!reflect.DeepEqual(tableOrigin.Entries, []string{"United States", "France"}) {
		t.Errorf("table origin is %+v", tableOrigin)
	}

	foundModify := false
	for _, rule := range provenance.Rules {
		if rule.Rule == "$.code" && rule.Step == 1 && rule.Origin.Kind == golt.OriginRule {
			foundModify = true
			if !reflect.DeepEqual(rule.Origin.BusinessRules, []int{0}) ||
				!reflect.DeepEqual(rule.Origin.Tables, []string{"country"}) {
				t.Errorf("modify origin is %+v, want rule 0 and table country", rule.Origin)
			}
		}
	}
	if !foundModify {
		t.Errorf("provenance has no modify origin for $.code at step 1: %+v", provenance.Rules)
	}

	report, err := chain.Trace(decodeJSON(t, `{"country": "France"}`), nil)
	if err != nil {
		t.Fatalf("Trace: %v", err)
	}
	checkValue(t, `{"code": "FR"}`, report.Output)
	if len(report.Coverage.Tables) != 1 {
		t.Fatalf("table coverage is %+v, want one table", report.Coverage.Tables)
	}
	coverage := report.Coverage.Tables[0]
	if coverage.Name != "country" || coverage.Mode != "runtime" ||
		!reflect.DeepEqual(coverage.BusinessRules, []int{0}) ||
		coverage.TotalEntries != 2 || coverage.UsedEntries != 1 ||
		!reflect.DeepEqual(coverage.CoveredEntries, []string{"France"}) ||
		!reflect.DeepEqual(coverage.UncoveredEntries, []string{"United States"}) {
		t.Errorf("table coverage is %+v", coverage)
	}
	foundRule := false
	for _, rule := range report.Coverage.Rules {
		if rule.Operation == "modify-overwrite-beta" && rule.Rule == "$.code" {
			foundRule = true
			if rule.Origin == nil || rule.Origin.Kind != golt.OriginRule ||
				!reflect.DeepEqual(rule.Origin.Tables, []string{"country"}) ||
				!reflect.DeepEqual(rule.Origin.BusinessRules, []int{0}) {
				t.Errorf("modify rule coverage is %+v, want its origin", rule)
			}
		}
	}
	if !foundRule {
		t.Errorf("coverage rules have no modify rule $.code: %+v", report.Coverage.Rules)
	}

	other, err := chain.Trace(decodeJSON(t, `{"country": "United States"}`), nil)
	if err != nil {
		t.Fatalf("Trace: %v", err)
	}
	if otherCoverage := other.Coverage.Tables[0]; !reflect.DeepEqual(otherCoverage.CoveredEntries, []string{"United States"}) ||
		!reflect.DeepEqual(otherCoverage.UncoveredEntries, []string{"France"}) {
		t.Errorf("second table coverage is %+v, want the other entry covered", otherCoverage)
	}

	unknown, err := chain.Trace(decodeJSON(t, `{"country": "Atlantis"}`), nil)
	if err != nil {
		t.Fatalf("Trace: %v", err)
	}
	if unknownCoverage := unknown.Coverage.Tables[0]; unknownCoverage.UsedEntries != 0 ||
		len(unknownCoverage.CoveredEntries) != 0 ||
		!reflect.DeepEqual(unknownCoverage.UncoveredEntries, []string{"United States", "France"}) {
		t.Errorf("unknown table coverage is %+v, want no entry covered", unknownCoverage)
	}
}

// TestStockLookupProvenanceAndUnusedRules: a stock lookup reports entry
// coverage from the rules that matched and keeps its generated entry and
// fallback rules out of UnusedRules.
func TestStockLookupProvenanceAndUnusedRules(t *testing.T) {
	table := `{
		"mode": "stock",
		"lookups": {"country": {"entries": {"United States": "US", "France": "FR"}}},
		"rules": [
			{"from": "country", "to": "code", "lookup": "country", "unknown": "default", "default": "OTHER"}
		]
	}`
	chain := compileTable(t, table)
	provenance := chain.Provenance()
	if provenance == nil {
		t.Fatal("Provenance is nil for a compiled mapping")
	}
	if len(provenance.Tables) != 1 {
		t.Fatalf("Tables are %+v, want one table", provenance.Tables)
	}
	tableOrigin := provenance.Tables[0]
	if tableOrigin.Name != "country" || tableOrigin.Mode != "stock" ||
		!reflect.DeepEqual(tableOrigin.BusinessRules, []int{0}) ||
		!reflect.DeepEqual(tableOrigin.Entries, []string{"United States", "France"}) {
		t.Errorf("table origin is %+v", tableOrigin)
	}
	foundEntry := false
	foundFallback := false
	for _, rule := range provenance.Rules {
		if !reflect.DeepEqual(rule.Origin.BusinessRules, []int{0}) ||
			!reflect.DeepEqual(rule.Origin.Tables, []string{"country"}) {
			t.Errorf("stock origin is %+v, want rule 0 and table country", rule)
		}
		switch rule.Origin.Kind {
		case golt.OriginTableEntry:
			for _, ref := range rule.Origin.TableEntries {
				if ref == (golt.TableEntryRef{Table: "country", Entry: "United States"}) {
					foundEntry = true
				}
			}
		case golt.OriginTableFallback:
			foundFallback = true
		case golt.OriginGenerated:
			if len(rule.Origin.TableEntries) != 0 {
				t.Errorf("generated stock origin names entries: %+v", rule.Origin)
			}
		default:
			t.Errorf("unexpected stock origin kind %q: %+v", rule.Origin.Kind, rule)
		}
	}
	if !foundEntry || !foundFallback {
		t.Errorf("provenance has entry %v and fallback %v, want both", foundEntry, foundFallback)
	}

	report, err := chain.Trace(decodeJSON(t, `{"country": "United States"}`), nil)
	if err != nil {
		t.Fatalf("Trace: %v", err)
	}
	checkValue(t, `{"code": "US"}`, report.Output)
	if len(report.Coverage.Tables) != 1 {
		t.Fatalf("table coverage is %+v, want one table", report.Coverage.Tables)
	}
	coverage := report.Coverage.Tables[0]
	if coverage.Name != "country" || coverage.Mode != "stock" ||
		!reflect.DeepEqual(coverage.BusinessRules, []int{0}) ||
		coverage.TotalEntries != 2 || coverage.UsedEntries != 1 ||
		!reflect.DeepEqual(coverage.CoveredEntries, []string{"United States"}) ||
		!reflect.DeepEqual(coverage.UncoveredEntries, []string{"France"}) {
		t.Errorf("table coverage is %+v", coverage)
	}
	matchedEntry := false
	unmatchedEntry := false
	for _, rule := range report.Coverage.Rules {
		if rule.Origin == nil {
			t.Errorf("stock rule has no origin: %+v", rule)
			continue
		}
		if rule.Origin.Kind == golt.OriginTableEntry && rule.Matches > 0 &&
			reflect.DeepEqual(rule.Origin.TableEntries, []golt.TableEntryRef{{Table: "country", Entry: "United States"}}) {
			matchedEntry = true
		}
		if rule.Origin.Kind == golt.OriginTableEntry && rule.Matches == 0 &&
			reflect.DeepEqual(rule.Origin.TableEntries, []golt.TableEntryRef{{Table: "country", Entry: "France"}}) {
			unmatchedEntry = true
		}
	}
	if !matchedEntry || !unmatchedEntry {
		t.Errorf("coverage has matched entry %v and unmatched entry %v, want both", matchedEntry, unmatchedEntry)
	}
	if unused := report.Coverage.UnusedRules(); len(unused) != 0 {
		t.Errorf("UnusedRules is %+v, want none for generated table rules", unused)
	}

	fallbackReport, err := chain.Trace(decodeJSON(t, `{"country": "Atlantis"}`), nil)
	if err != nil {
		t.Fatalf("Trace: %v", err)
	}
	checkValue(t, `{"code": "OTHER"}`, fallbackReport.Output)
	if fallbackCoverage := fallbackReport.Coverage.Tables[0]; fallbackCoverage.UsedEntries != 0 ||
		len(fallbackCoverage.CoveredEntries) != 0 ||
		!reflect.DeepEqual(fallbackCoverage.UncoveredEntries, []string{"United States", "France"}) {
		t.Errorf("fallback table coverage is %+v, want no entry covered", fallbackCoverage)
	}
	matchedFallback := false
	for _, rule := range fallbackReport.Coverage.Rules {
		if rule.Origin != nil && rule.Origin.Kind == golt.OriginTableFallback && rule.Matches > 0 {
			matchedFallback = true
		}
	}
	if !matchedFallback {
		t.Errorf("coverage has no matched fallback rule: %+v", fallbackReport.Coverage.Rules)
	}
	if unused := fallbackReport.Coverage.UnusedRules(); len(unused) != 0 {
		t.Errorf("UnusedRules is %+v, want none for generated table rules", unused)
	}
}

// TestStockLookupSpecialValuesProvenance: stock expansion escapes entry keys
// and hash constants in the generated spec, yet the canonical rule paths a
// trace reports still carry the unescaped text, so provenance and entry
// coverage stay attached to entries with path symbols, backslashes, dots or
// parentheses in their keys and values.
func TestStockLookupSpecialValuesProvenance(t *testing.T) {
	table := `{
		"mode": "stock",
		"lookups": {
			"m": {"entries": {
				"k1": "@(0)",
				"k2": "$*&[x]\\",
				"k3": "x\\y",
				"k4": "a)b",
				"k5": "a(b)c",
				"*": "star",
				"@": "at",
				"a.b": "dot",
				"a\\b": "slash",
				"#(x)": "hash"
			}},
			"d": {"entries": {"x": "@(0)", "y": "$*&[x]\\"}},
			"e": {"entries": {"v": "a.b", "w": "a\\.b", "z": "x(y).z\\"}}
		},
		"rules": [
			{"from": "s", "to": "out", "lookup": "m", "unknown": "drop"},
			{"from": "t", "to": "other", "lookup": "d", "unknown": "default", "default": "@(0)"},
			{"from": "u", "to": "raw", "lookup": "d", "unknown": "keep"},
			{"from": "v", "to": "dotted", "lookup": "e", "unknown": "default", "default": "d.e\\"}
		]
	}`
	chain := compileTable(t, table)

	cases := []struct {
		input string
		want  string
		entry string
	}{
		{`{"s":"k1"}`, `{"out":"@(0)"}`, "k1"},
		{`{"s":"k2"}`, `{"out":"$*&[x]\\"}`, "k2"},
		{`{"s":"k3"}`, `{"out":"x\\y"}`, "k3"},
		{`{"s":"k4"}`, `{"out":"a)b"}`, "k4"},
		{`{"s":"k5"}`, `{"out":"a(b)c"}`, "k5"},
		{`{"s":"*"}`, `{"out":"star"}`, "*"},
		{`{"s":"@"}`, `{"out":"at"}`, "@"},
		{`{"s":"a.b"}`, `{"out":"dot"}`, "a.b"},
		{`{"s":"a\\b"}`, `{"out":"slash"}`, "a\\b"},
		{`{"s":"#(x)"}`, `{"out":"hash"}`, "#(x)"},
	}
	for _, valueCase := range []struct{ input, want, entry string }{
		{`{"v":"v"}`, `{"dotted":"a.b"}`, "v"},
		{`{"v":"w"}`, `{"dotted":"a\\.b"}`, "w"},
		{`{"v":"z"}`, `{"dotted":"x(y).z\\"}`, "z"},
	} {
		report, err := chain.Trace(decodeJSON(t, valueCase.input), nil)
		if err != nil {
			t.Fatalf("Trace %s: %v", valueCase.input, err)
		}
		checkValue(t, valueCase.want, report.Output)
		for _, rule := range report.Coverage.Rules {
			if rule.Origin == nil {
				t.Errorf("Trace %s rule %s has no origin", valueCase.input, rule.Rule)
			}
		}
		var uncovered []string
		for _, entry := range []string{"v", "w", "z"} {
			if entry != valueCase.entry {
				uncovered = append(uncovered, entry)
			}
		}
		coverage := tableCoverageFor(t, report.Coverage.Tables, "e")
		if coverage.TotalEntries != 3 || coverage.UsedEntries != 1 ||
			!reflect.DeepEqual(coverage.CoveredEntries, []string{valueCase.entry}) ||
			!reflect.DeepEqual(coverage.UncoveredEntries, uncovered) {
			t.Errorf("Trace %s table e coverage is %+v, want entry %q covered", valueCase.input, coverage, valueCase.entry)
		}
		if unused := report.Coverage.UnusedRules(); len(unused) != 0 {
			t.Errorf("Trace %s UnusedRules is %+v, want none", valueCase.input, unused)
		}
	}
	for _, testCase := range cases {
		report, err := chain.Trace(decodeJSON(t, testCase.input), nil)
		if err != nil {
			t.Fatalf("Trace %s: %v", testCase.input, err)
		}
		checkValue(t, testCase.want, report.Output)
		if len(report.Coverage.Rules) == 0 {
			t.Fatalf("Trace %s has no rules", testCase.input)
		}
		for _, rule := range report.Coverage.Rules {
			if rule.Origin == nil {
				t.Errorf("Trace %s rule %s has no origin", testCase.input, rule.Rule)
			}
		}
		var coverage *golt.TableCoverage
		for index := range report.Coverage.Tables {
			if report.Coverage.Tables[index].Name == "m" {
				coverage = &report.Coverage.Tables[index]
			}
		}
		if coverage == nil {
			t.Fatalf("Trace %s reports no table m: %+v", testCase.input, report.Coverage.Tables)
		}
		if coverage.UsedEntries != 1 || !reflect.DeepEqual(coverage.CoveredEntries, []string{testCase.entry}) {
			t.Errorf("Trace %s table coverage is %+v, want entry %q covered", testCase.input, coverage, testCase.entry)
		}
		if unused := report.Coverage.UnusedRules(); len(unused) != 0 {
			t.Errorf("Trace %s UnusedRules is %+v, want none", testCase.input, unused)
		}
	}

	fallback, err := chain.Trace(decodeJSON(t, `{"t":"none","u":"weird","v":"none"}`), nil)
	if err != nil {
		t.Fatalf("Trace fallback: %v", err)
	}
	checkValue(t, `{"other":"@(0)","raw":"weird","dotted":"d.e\\"}`, fallback.Output)
	matchedFallbacks := 0
	for _, rule := range fallback.Coverage.Rules {
		if rule.Origin == nil {
			t.Errorf("fallback rule %s has no origin", rule.Rule)
			continue
		}
		if rule.Origin.Kind == golt.OriginTableFallback && rule.Matches > 0 {
			matchedFallbacks++
		}
	}
	if matchedFallbacks != 3 {
		t.Errorf("fallback trace has %d matched fallback rules, want 3: %+v", matchedFallbacks, fallback.Coverage.Rules)
	}
	dCoverage := tableCoverageFor(t, fallback.Coverage.Tables, "d")
	if dCoverage.UsedEntries != 0 || !reflect.DeepEqual(dCoverage.UncoveredEntries, []string{"x", "y"}) {
		t.Errorf("fallback table coverage is %+v, want no entry covered", dCoverage)
	}
	eCoverage := tableCoverageFor(t, fallback.Coverage.Tables, "e")
	if eCoverage.TotalEntries != 3 || eCoverage.UsedEntries != 0 ||
		len(eCoverage.CoveredEntries) != 0 ||
		!reflect.DeepEqual(eCoverage.UncoveredEntries, []string{"v", "w", "z"}) {
		t.Errorf("fallback table e coverage is %+v, want no entry covered", eCoverage)
	}
}

// tableCoverageFor returns the table coverage named name, failing the test
// when the trace does not report that table.
func tableCoverageFor(t *testing.T, tables []golt.TableCoverage, name string) golt.TableCoverage {
	t.Helper()
	for _, coverage := range tables {
		if coverage.Name == name {
			return coverage
		}
	}
	t.Fatalf("coverage has no table %q: %+v", name, tables)
	return golt.TableCoverage{}
}

// TestHandWrittenChainHasNoProvenance: a chain compiled from a hand written
// spec reports no origins and no table coverage, and UnusedRules still lists
// the rules that matched nothing.
func TestHandWrittenChainHasNoProvenance(t *testing.T) {
	spec := decodeJSON(t, `[{"operation": "shift", "spec": {"a": "b", "missing": "m"}}]`)
	chain, err := golt.Chain(spec)
	if err != nil {
		t.Fatalf("Chain: %v", err)
	}
	if chain.Provenance() != nil {
		t.Errorf("Provenance is %+v, want nil", chain.Provenance())
	}
	report, err := chain.Trace(decodeJSON(t, `{"a": 1}`), nil)
	if err != nil {
		t.Fatalf("Trace: %v", err)
	}
	if len(report.Coverage.Tables) != 0 {
		t.Errorf("table coverage is %+v, want none", report.Coverage.Tables)
	}
	for _, rule := range report.Coverage.Rules {
		if rule.Origin != nil {
			t.Errorf("rule has an origin without provenance: %+v", rule)
		}
	}
	unused := report.Coverage.UnusedRules()
	if len(unused) != 1 || unused[0].Rule != "$.missing" {
		t.Errorf("UnusedRules is %+v, want $.missing", unused)
	}
}
