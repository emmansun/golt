package mapping

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/emmansun/golt"
)

// TestExplainRulesLookupsAndTemplates: explain projects every rule kind, its
// template origin, the lookup and template sections, default fill markers and
// the generated step and rule paths without changing the table.
func TestExplainRulesLookupsAndTemplates(t *testing.T) {
	raw := `{
		"templates": {"row": {"params": ["src", "dst"], "rules": [{"from": "{src}", "to": "{dst}"}]}},
		"lookups": {
			"country": {"entries": {"US": "United States", "FR": "France"}, "normalize": ["trim"]},
			"back": {"reverseOf": "country", "normalize": ["lower"]}
		},
		"rules": [
			{"from": "items[].sku", "to": "lines[].code"},
			{"to": "lines[].label", "fn": "concat", "args": [{"from": "items[].sku"}, {"value": "-"}, {"from": "items[].unit"}]},
			{"from": "country", "to": "code", "lookup": "country", "unknown": "drop"},
			{"from": "code", "to": "origin", "lookup": "back", "unknown": "keep"},
			{"to": "currency", "default": "USD"},
			{"from": "ccy", "to": "currency"},
			{"from": "secret", "drop": true},
			{"expand": "row", "with": {"src": "a", "dst": "b"}}
		]
	}`
	table := decodeJSON(t, raw)
	before := canonicalKey(table)
	explanation, err := Explain(table)
	if err != nil {
		t.Fatalf("Explain: %v", err)
	}
	if after := canonicalKey(table); after != before {
		t.Errorf("Explain changed the table: %s -> %s", before, after)
	}
	if explanation.Options != (TableOptions{Mode: "runtime", Dedupe: false}) {
		t.Errorf("options are %+v", explanation.Options)
	}
	spec, err := Compile(table)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	hash, err := golt.CanonicalHash(spec)
	if err != nil {
		t.Fatalf("CanonicalHash: %v", err)
	}
	if explanation.Chain.Hash != hash {
		t.Errorf("chain hash is %s, want %s", explanation.Chain.Hash, hash)
	}
	wantSteps := []string{"shift", "modify-overwrite-beta", "default", "remove"}
	if !reflect.DeepEqual(explanation.Chain.Steps, wantSteps) {
		t.Errorf("chain steps are %v, want %v", explanation.Chain.Steps, wantSteps)
	}
	if len(explanation.Rules) != 8 {
		t.Fatalf("rules are %d, want 8", len(explanation.Rules))
	}

	copyRule := explanation.Rules[0]
	if copyRule.Index != 0 || copyRule.Kind != RuleCopy ||
		copyRule.From != "items[].sku" || copyRule.To != "lines[].code" ||
		copyRule.FillsRule != nil || len(copyRule.Defaults) != 0 {
		t.Errorf("rule 0 is %+v", copyRule)
	}
	assertGenerated(t, copyRule, GeneratedRule{
		Step: 0, Operation: "shift", Rule: "$.items.*.sku", Kind: golt.OriginRule, Count: 1,
	})

	funcRule := explanation.Rules[1]
	if funcRule.Kind != RuleFunction || funcRule.To != "lines[].label" || funcRule.Fn != "concat" ||
		len(funcRule.Args) != 3 || funcRule.Args[0].From != "items[].sku" || funcRule.Args[1].Value != "-" || funcRule.Args[2].From != "items[].unit" {
		t.Errorf("rule 1 is %+v", funcRule)
	}
	assertGenerated(t, funcRule, GeneratedRule{
		Step: 0, Operation: "shift", Rule: "$.items.*.sku", Kind: golt.OriginRule, Count: 1,
	})
	assertGenerated(t, funcRule, GeneratedRule{
		Step: 0, Operation: "shift", Rule: "$.items.*.unit", Kind: golt.OriginRule, Count: 1,
	})
	assertGenerated(t, funcRule, GeneratedRule{
		Step: 1, Operation: "modify-overwrite-beta", Rule: "$.lines.*.label", Kind: golt.OriginRule, Count: 1,
	})

	lookupRule := explanation.Rules[2]
	if lookupRule.Kind != RuleLookup || lookupRule.Lookup != "country" || lookupRule.Unknown != "drop" {
		t.Errorf("rule 2 is %+v", lookupRule)
	}
	assertGenerated(t, lookupRule, GeneratedRule{
		Step: 0, Operation: "shift", Rule: "$.country", Kind: golt.OriginRule, Tables: []string{"country"}, Count: 1,
	})
	assertGenerated(t, lookupRule, GeneratedRule{
		Step: 1, Operation: "modify-overwrite-beta", Rule: "$.code", Kind: golt.OriginRule, Tables: []string{"country"}, Count: 1,
	})
	if reverseRule := explanation.Rules[3]; reverseRule.Kind != RuleLookup || reverseRule.Lookup != "back" || reverseRule.Unknown != "keep" {
		t.Errorf("rule 3 is %+v", reverseRule)
	}

	defaultRule := explanation.Rules[4]
	if defaultRule.Kind != RuleDefault || defaultRule.To != "currency" || defaultRule.Default != "USD" {
		t.Errorf("rule 4 is %+v", defaultRule)
	}
	if defaultRule.FillsRule == nil || *defaultRule.FillsRule != 5 {
		t.Errorf("default rule FillsRule is %v, want 5", defaultRule.FillsRule)
	}
	if len(defaultRule.Generated) != 0 {
		t.Errorf("default rule generated %+v, want none", defaultRule.Generated)
	}
	producer := explanation.Rules[5]
	if producer.Kind != RuleCopy || producer.From != "ccy" || producer.To != "currency" {
		t.Errorf("rule 5 is %+v", producer)
	}
	if !reflect.DeepEqual(producer.Defaults, []int{4}) || producer.FillsRule != nil {
		t.Errorf("producer defaults are %v and FillsRule %v, want [4] and nil", producer.Defaults, producer.FillsRule)
	}
	dropRule := explanation.Rules[6]
	if dropRule.Kind != RuleDrop || dropRule.From != "secret" {
		t.Errorf("rule 6 is %+v", dropRule)
	}
	assertGenerated(t, dropRule, GeneratedRule{
		Step: 0, Operation: "shift", Rule: "$.secret", Kind: golt.OriginRule, Count: 1,
	})

	expanded := explanation.Rules[7]
	if expanded.Kind != RuleCopy || expanded.From != "a" || expanded.To != "b" ||
		expanded.Template != "row" || !reflect.DeepEqual(expanded.With, map[string]string{"src": "a", "dst": "b"}) {
		t.Errorf("rule 7 is %+v", expanded)
	}
	assertGenerated(t, expanded, GeneratedRule{
		Step: 0, Operation: "shift", Rule: "$.a", Kind: golt.OriginRule, Count: 1,
	})

	if len(explanation.Lookups) != 2 {
		t.Fatalf("lookups are %+v, want two", explanation.Lookups)
	}
	country := explanation.Lookups[0]
	if country.Name != "country" || country.ReverseOf != "" ||
		!reflect.DeepEqual(country.Normalize, []string{"trim"}) ||
		!reflect.DeepEqual(country.Entries, []ExplainedLookupEntry{{Key: "US", Value: "United States"}, {Key: "FR", Value: "France"}}) ||
		!reflect.DeepEqual(country.Rules, []int{2}) {
		t.Errorf("lookup country is %+v", country)
	}
	back := explanation.Lookups[1]
	if back.Name != "back" || back.ReverseOf != "country" ||
		!reflect.DeepEqual(back.Normalize, []string{"lower"}) ||
		!reflect.DeepEqual(back.Entries, []ExplainedLookupEntry{{Key: "united states", Value: "US"}, {Key: "france", Value: "FR"}}) ||
		!reflect.DeepEqual(back.Rules, []int{3}) {
		t.Errorf("lookup back is %+v", back)
	}
	if len(explanation.Templates) != 1 {
		t.Fatalf("templates are %+v, want one", explanation.Templates)
	}
	template := explanation.Templates[0]
	if template.Name != "row" || !reflect.DeepEqual(template.Params, []string{"src", "dst"}) ||
		len(template.Rules) != 1 || !reflect.DeepEqual(template.UsedBy, []int{7}) {
		t.Errorf("template is %+v", template)
	}
	if got := canonicalKey(template.Rules[0]); got != `{"from":"{src}","to":"{dst}"}` {
		t.Errorf("template rule is %s", got)
	}

	text := explanation.Text()
	for _, want := range []string{
		"options: mode runtime, dedupe false\n",
		"rules: 8\n",
		"  copy items[].sku -> lines[].code\n",
		"    generated: step 0 shift $.items.*.sku (rule, count 1)\n",
		"  default currency = \"USD\" [fills rule 5]\n",
		"  copy ccy -> currency [filled by default rule 4]\n",
		"  copy a -> b [template \"row\" with {\"dst\":\"b\",\"src\":\"a\"}]\n",
		"templates: 1\n",
		"  template \"row\": 1 rule(s), params [src dst], used by rules [7]\n",
		"lookups: 2\n",
		"  lookup \"country\": 2 entries, used by rules [2], normalize [trim]\n",
		"    \"US\" -> \"United States\"\n",
		"  lookup \"back\": 2 entries, used by rules [3], reverseOf \"country\", normalize [lower]\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("explain text is missing %q:\n%s", want, text)
		}
	}

	first, err := json.Marshal(explanation)
	if err != nil {
		t.Fatalf("marshal explanation: %v", err)
	}
	second, err := json.Marshal(explanation)
	if err != nil {
		t.Fatalf("marshal explanation again: %v", err)
	}
	if string(first) != string(second) {
		t.Errorf("explanation JSON is not deterministic:\n%s\n%s", first, second)
	}
	var decoded TableExplanation
	if err := json.Unmarshal(first, &decoded); err != nil {
		t.Fatalf("unmarshal explanation: %v", err)
	}
	if len(decoded.Rules) != 8 || decoded.Rules[0].Kind != RuleCopy || decoded.Rules[4].FillsRule == nil || *decoded.Rules[4].FillsRule != 5 {
		t.Errorf("decoded explanation rules are %+v", decoded.Rules)
	}
	if len(decoded.Lookups) != 2 || len(decoded.Templates) != 1 {
		t.Errorf("decoded explanation sections are %+v %+v", decoded.Lookups, decoded.Templates)
	}
	if !strings.Contains(string(first), `"generated":[]`) {
		t.Errorf("default rule generated should be an empty array in JSON: %s", first)
	}
}

// TestExplainStockLookupFoldsEntries: a stock lookup with several entries folds
// all entry expansion rules into one table-entry pattern with a count and the
// entry keys, so the explanation does not grow with the table.
func TestExplainStockLookupFoldsEntries(t *testing.T) {
	raw := `{
		"mode": "stock",
		"lookups": {"country": {"entries": {
			"US": "United States",
			"FR": "France",
			"DE": "Germany",
			"x.y": "a)b"
		}}},
		"rules": [
			{"from": "country", "to": "code", "lookup": "country", "unknown": "default", "default": "OTHER"}
		]
	}`
	explanation, err := ExplainJSON([]byte(raw))
	if err != nil {
		t.Fatalf("ExplainJSON: %v", err)
	}
	if explanation.Options != (TableOptions{Mode: "stock", Dedupe: false}) {
		t.Errorf("options are %+v", explanation.Options)
	}
	if len(explanation.Rules) != 1 {
		t.Fatalf("rules are %+v, want one", explanation.Rules)
	}
	entry, found := findGenerated(explanation.Rules[0], 0, golt.OriginTableEntry, "$.country.{entry}.#(*)")
	if !found {
		t.Fatalf("rule generated is %+v, want a folded table-entry pattern", explanation.Rules[0].Generated)
	}
	if entry.Count != 4 || !reflect.DeepEqual(entry.Entries, []string{"US", "FR", "DE", "x.y"}) ||
		!reflect.DeepEqual(entry.Tables, []string{"country"}) || entry.Operation != "shift" {
		t.Errorf("table-entry group is %+v", entry)
	}
	fallback, found := findGenerated(explanation.Rules[0], 0, golt.OriginTableFallback, "$.country.*.#(*)")
	if !found || fallback.Count != 1 {
		t.Fatalf("rule generated is %+v, want one fallback pattern", explanation.Rules[0].Generated)
	}
	if len(explanation.Rules[0].Generated) > 4 {
		t.Errorf("generated has %d entries, want the stock expansion folded: %+v", len(explanation.Rules[0].Generated), explanation.Rules[0].Generated)
	}
	if strings.Contains(explanation.Text(), "#(United States)") || strings.Contains(explanation.Text(), "United States)") {
		t.Errorf("explain text still lists entry rules individually:\n%s", explanation.Text())
	}
	text := explanation.Text()
	if !strings.Contains(text, "$.country.{entry}.#(*) (table-entry, tables: country, count 4, entries: US, FR, DE, x.y)") {
		t.Errorf("explain text is missing the folded entry line:\n%s", text)
	}
	first, err := json.Marshal(explanation)
	if err != nil {
		t.Fatalf("marshal explanation: %v", err)
	}
	if !strings.Contains(string(first), "$.country.{entry}.#(*)") {
		t.Errorf("explanation JSON should spell the folded pattern literally: %s", first)
	}
}

// TestExplainDedupeFoldsDictionaryEntries: a deduplicated stock lookup shares
// dictionary entries between rules, and explain folds the dictionary entry
// rules into one pattern per business rule while naming the entry keys.
func TestExplainDedupeFoldsDictionaryEntries(t *testing.T) {
	raw := `{
		"mode": "stock",
		"dedupe": true,
		"lookups": {"country": {"entries": {"US": "United States", "FR": "France"}}},
		"rules": [
			{"from": "a", "to": "outA", "lookup": "country", "unknown": "default", "default": "OTHER"},
			{"from": "b", "to": "outB", "lookup": "country", "unknown": "default", "default": "OTHER"}
		]
	}`
	explanation, err := ExplainJSON([]byte(raw))
	if err != nil {
		t.Fatalf("ExplainJSON: %v", err)
	}
	if explanation.Options != (TableOptions{Mode: "stock", Dedupe: true}) {
		t.Errorf("options are %+v", explanation.Options)
	}
	for index, rule := range explanation.Rules {
		entry, found := findGenerated(rule, 1, golt.OriginTableEntry, "$._golt_dict.g0.*.{entry}.#(*)")
		if !found {
			t.Errorf("rule %d generated %+v, want the folded dictionary entry pattern", index, rule.Generated)
			continue
		}
		if entry.Count != 2 || !reflect.DeepEqual(entry.Entries, []string{"US", "FR"}) || !reflect.DeepEqual(entry.Tables, []string{"country"}) {
			t.Errorf("rule %d table-entry group is %+v", index, entry)
		}
		fallback, found := findGenerated(rule, 1, golt.OriginTableFallback, "$._golt_dict.g0.*.*.#(*)")
		if !found || fallback.Count != 1 {
			t.Errorf("rule %d generated %+v, want the folded fallback", index, rule.Generated)
		}
	}
}

// TestExplainTextListing pins the compact text form, including the default
// fill markers and a generated line per compiled spec rule.
func TestExplainTextListing(t *testing.T) {
	raw := `{"rules": [
		{"from": "a", "to": "b"},
		{"to": "b", "default": "fallback"}
	]}`
	explanation, err := ExplainJSON([]byte(raw))
	if err != nil {
		t.Fatalf("ExplainJSON: %v", err)
	}
	want := "options: mode runtime, dedupe false\n" +
		"chain: " + explanation.Chain.Hash + " [shift default]\n" +
		"rules: 2\n" +
		"  copy a -> b [filled by default rule 1]\n" +
		"    generated: step 0 shift $.a (rule, count 1)\n" +
		"  default b = \"fallback\" [fills rule 0]\n"
	if got := explanation.Text(); got != want {
		t.Errorf("explain text is:\n%q\nwant:\n%q", got, want)
	}
}

// TestExplainRefusesTablesCompileRefuses: explain validates and compiles like
// Compile, so malformed tables, unknown lookups and target conflicts return
// mapping errors instead of a partial explanation.
func TestExplainRefusesTablesCompileRefuses(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{"target conflict", `{"rules": [{"from": "a", "to": "x"}, {"from": "b", "to": "x"}]}`, "already written"},
		{"duplicate default", `{"rules": [{"from": "a", "to": "x"}, {"to": "y", "default": 1}, {"to": "y", "default": 2}]}`, "already has a default"},
		{"unknown lookup", `{"rules": [{"from": "a", "to": "b", "lookup": "missing", "unknown": "drop"}]}`, "unknown lookup"},
		{"missing rules", `{}`, `needs a "rules" member`},
		{"empty rules", `{"rules": []}`, `"rules" must not be empty`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			explanation, err := ExplainJSON([]byte(test.raw))
			if err == nil {
				t.Fatalf("ExplainJSON returned %+v, want an error", explanation)
			}
			if explanation != nil {
				t.Errorf("ExplainJSON returned %+v with error %v, want nil", explanation, err)
			}
			if !strings.HasPrefix(err.Error(), "mapping: ") || !strings.Contains(err.Error(), test.want) {
				t.Errorf("error is %q, want mapping error containing %q", err, test.want)
			}
		})
	}
	if _, err := ExplainJSON([]byte(`{`)); err == nil || !strings.Contains(err.Error(), "decoding table") {
		t.Errorf("malformed table error is %v, want a decoding error", err)
	}
	if _, err := Explain("not an object"); err == nil || !strings.Contains(err.Error(), "mapping table must be a JSON object") {
		t.Errorf("non-object table error is %v", err)
	}
}

func assertGenerated(t *testing.T, rule ExplainedRule, want GeneratedRule) {
	t.Helper()
	for _, generated := range rule.Generated {
		if reflect.DeepEqual(generated, want) {
			return
		}
	}
	t.Errorf("rule %d generated %+v, want %+v", rule.Index, rule.Generated, want)
}

func findGenerated(rule ExplainedRule, step int, kind golt.OriginKind, pattern string) (GeneratedRule, bool) {
	for _, generated := range rule.Generated {
		if generated.Step == step && generated.Kind == kind && generated.Rule == pattern {
			return generated, true
		}
	}
	return GeneratedRule{}, false
}
