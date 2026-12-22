package lint

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/emmansun/golt"
)

// findingWithPath returns the finding with code at path, or nil.
func findingWithPath(report Report, code, path string) *Finding {
	for index := range report.Findings {
		finding := &report.Findings[index]
		if finding.Code == code && finding.Path == path {
			return finding
		}
	}
	return nil
}

func requireReplaceSuggestion(t *testing.T, finding *Finding, wantPath, wantValue string) {
	t.Helper()
	if finding == nil {
		t.Fatal("finding is missing")
	}
	if len(finding.Suggestions) != 1 {
		t.Fatalf("suggestions of %s are %+v, want one", finding.Path, finding.Suggestions)
	}
	suggestion := finding.Suggestions[0]
	if suggestion.Kind != SuggestionReplace {
		t.Errorf("suggestion kind is %q, want %q", suggestion.Kind, SuggestionReplace)
	}
	if suggestion.Path != wantPath {
		t.Errorf("suggestion path is %q, want %q", suggestion.Path, wantPath)
	}
	if suggestion.Value != wantValue {
		t.Errorf("suggestion value is %#v, want %q", suggestion.Value, wantValue)
	}
	if !strings.Contains(suggestion.Message, wantValue) {
		t.Errorf("suggestion message is %q, want it to name %q", suggestion.Message, wantValue)
	}
}

func requireNoSuggestions(t *testing.T, finding *Finding) {
	t.Helper()
	if finding == nil {
		t.Fatal("finding is missing")
	}
	if len(finding.Suggestions) != 0 {
		t.Errorf("suggestions of %s are %+v, want none", finding.Path, finding.Suggestions)
	}
}

// TestSuggestionsForMisspelledNames: an unknown lookup, reverseOf target or
// modifier function gets the nearest known name at the same path, while a
// name with no close candidate gets no recommendation.
func TestSuggestionsForMisspelledNames(t *testing.T) {
	table := decode(t, `{
		"lookups": {
			"country": {"entries": {"US": "United States"}},
			"currency": {"entries": {"USD": "US Dollar"}},
			"alias": {"reverseOf": "county"}
		},
		"rules": [
			{"from": "a", "to": "b", "lookup": "contry", "unknown": "drop"},
			{"from": "a", "to": "b", "lookup": "nowhere", "unknown": "drop"},
			{"from": "a", "to": "b", "fn": "tointeger"},
			{"from": "a", "to": "b", "fn": "toLowerr"},
			{"from": "a", "to": "b", "fn": "noSuchFunction"}
		]
	}`)
	report := CheckTable(Table{Name: "table.json", Value: table}, Options{MinDuplicateBytes: 1 << 20})

	requireReplaceSuggestion(t, findingWithPath(report, CodeUndefinedTable, "$.lookups.alias.reverseOf"), "$.lookups.alias.reverseOf", "country")
	requireReplaceSuggestion(t, findingWithPath(report, CodeUndefinedTable, "$.rules[0].lookup"), "$.rules[0].lookup", "country")
	requireNoSuggestions(t, findingWithPath(report, CodeUndefinedTable, "$.rules[1].lookup"))
	requireReplaceSuggestion(t, findingWithPath(report, CodeUnknownFunction, "$.rules[2].fn"), "$.rules[2].fn", "toInteger")
	requireReplaceSuggestion(t, findingWithPath(report, CodeUnknownFunction, "$.rules[3].fn"), "$.rules[3].fn", "toLower")
	requireNoSuggestions(t, findingWithPath(report, CodeUnknownFunction, "$.rules[4].fn"))

	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("encoding the report: %v", err)
	}
	if strings.Count(string(encoded), `"suggestions"`) != 4 {
		t.Errorf("encoded report has %d suggestion arrays, want 4:\n%s", strings.Count(string(encoded), `"suggestions"`), encoded)
	}
}

// TestSuggestionsForUnknownOperation: operations get the same nearest-name
// suggestion, including a wrong capitalisation as a zero-distance match.
func TestSuggestionsForUnknownOperation(t *testing.T) {
	spec := decode(t, `[
		{"operation": "shif", "spec": {"a": "b"}},
		{"operation": "Shift", "spec": {"a": "b"}},
		{"operation": "modify-overwrite-bta", "spec": {"a": "b"}},
		{"operation": "does-not-exist", "spec": {}}
	]`)
	report := CheckSpec(Spec{Name: "spec.json", Value: spec}, Options{MinDuplicateBytes: 1 << 20})
	requireReplaceSuggestion(t, findingWithPath(report, CodeUnknownOperation, "$[0].operation"), "$[0].operation", "shift")
	requireReplaceSuggestion(t, findingWithPath(report, CodeUnknownOperation, "$[1].operation"), "$[1].operation", "shift")
	requireReplaceSuggestion(t, findingWithPath(report, CodeUnknownOperation, "$[2].operation"), "$[2].operation", "modify-overwrite-beta")
	requireNoSuggestions(t, findingWithPath(report, CodeUnknownOperation, "$[3].operation"))
}

// TestUnknownModifyExpressionSuggestion: an unknown function inside a modify
// expression carries a replace-function suggestion at the expression's path,
// whose value keeps the '=', the arguments and the rest of the text.
func TestUnknownModifyExpressionSuggestion(t *testing.T) {
	spec := decode(t, `[{"operation": "modify-overwrite-beta", "spec": {
		"a": "=toUper(@(1,b),'x')",
		"b": "=definitelyUnknown"
	}}]`)
	report := CheckSpec(Spec{Name: "spec.json", Value: spec}, Options{MinDuplicateBytes: 1 << 20})
	finding := findingWithPath(report, CodeUnknownFunction, "$[0].spec.a")
	if finding == nil {
		t.Fatal("finding is missing")
	}
	if len(finding.Suggestions) != 1 {
		t.Fatalf("suggestions of %s are %+v, want one", finding.Path, finding.Suggestions)
	}
	suggestion := finding.Suggestions[0]
	if suggestion.Kind != SuggestionReplaceFunction || suggestion.Path != "$[0].spec.a" {
		t.Errorf("suggestion is %+v, want a replace-function at $[0].spec.a", suggestion)
	}
	if suggestion.Value != "=toUpper(@(1,b),'x')" {
		t.Errorf("suggestion value is %#v, want the expression with only the function name replaced", suggestion.Value)
	}
	if suggestion.Expected != "=toUper(@(1,b),'x')" {
		t.Errorf("suggestion expected is %#v, want the old expression", suggestion.Expected)
	}
	requireNoSuggestions(t, findingWithPath(report, CodeUnknownFunction, "$[0].spec.b"))
}

// TestEscapedJSONSuggestion: the warning proposes replacing the string with
// the decoded JSON value, which encodes as nested JSON rather than as text.
func TestEscapedJSONSuggestion(t *testing.T) {
	document := decode(t, `{"config": {"rules": "[{\"operation\":\"shift\",\"spec\":{\"a\":\"b\"}}]"}}`)
	report := CheckDocument(Document{Name: "config.json", Value: document}, Options{MinDuplicateBytes: 1 << 20})
	warning := findingWithPath(report, CodeEscapedJSON, "$.config.rules")
	if warning == nil {
		t.Fatalf("findings are %+v, want an escaped-json warning", report.Findings)
	}
	if len(warning.Suggestions) != 1 {
		t.Fatalf("suggestions are %+v, want one", warning.Suggestions)
	}
	suggestion := warning.Suggestions[0]
	if suggestion.Kind != SuggestionReplace || suggestion.Path != "$.config.rules" {
		t.Errorf("suggestion is %+v, want a replace at $.config.rules", suggestion)
	}
	decoded, ok := suggestion.Value.(*golt.Array)
	if !ok || decoded.Len() != 1 {
		t.Fatalf("suggestion value is %#v, want the decoded spec array", suggestion.Value)
	}
	encoded, err := json.Marshal(suggestion)
	if err != nil {
		t.Fatalf("encoding the suggestion: %v", err)
	}
	if !strings.Contains(string(encoded), `"value":[{"operation":"shift","spec":{"a":"b"}}]`) {
		t.Errorf("encoded suggestion is %s, want the decoded spec as nested JSON", encoded)
	}
}

// TestNearestNameIsDeterministic: equal distances break on the
// lexicographically smaller name regardless of candidate order, matching is
// case insensitive and rune based, and far candidates are ignored.
func TestNearestNameIsDeterministic(t *testing.T) {
	tests := []struct {
		name       string
		input      string
		candidates []string
		want       string
		found      bool
	}{
		{"tie picks smaller", "cot", []string{"cut", "cat"}, "cat", true},
		{"tie ignores order", "cot", []string{"cat", "cut"}, "cat", true},
		{"case insensitive", "TOLOWER", []string{"toUpper", "toLower"}, "toLower", true},
		{"rune distance", "éé", []string{"ée"}, "ée", true},
		{"empty candidate skipped", "a", []string{"", "ab"}, "ab", true},
		{"too far", "mising", []string{"country", "name"}, "", false},
		{"short input", "xyz", []string{"abc"}, "", false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, found := nearestName(test.input, test.candidates)
			if got != test.want || found != test.found {
				t.Errorf("nearestName(%q, %v) = (%q, %t), want (%q, %t)", test.input, test.candidates, got, found, test.want, test.found)
			}
		})
	}
}

// TestSuggestionEncodingRoundTrip: suggestions survive JSON round-trip, a
// finding without suggestions omits the field, and repeated checks encode the
// same bytes.
func TestSuggestionEncodingRoundTrip(t *testing.T) {
	table := decode(t, `{
		"lookups": {"country": {"entries": {"US": "United States"}}},
		"rules": [{"from": "a", "to": "b", "lookup": "contry"}, {"from": "a", "to": "b", "lookup": "missing"}]
	}`)
	first, err := json.Marshal(CheckTable(Table{Name: "table.json", Value: table}, Options{MinDuplicateBytes: 1 << 20}))
	if err != nil {
		t.Fatalf("encoding the first report: %v", err)
	}
	second, err := json.Marshal(CheckTable(Table{Name: "table.json", Value: table}, Options{MinDuplicateBytes: 1 << 20}))
	if err != nil {
		t.Fatalf("encoding the second report: %v", err)
	}
	if string(first) != string(second) {
		t.Errorf("two runs encode differently:\n%s\n%s", first, second)
	}
	var decoded Report
	if err := json.Unmarshal(first, &decoded); err != nil {
		t.Fatalf("decoding the report: %v", err)
	}
	if len(decoded.Findings) != 2 || len(decoded.Findings[0].Suggestions) != 1 || decoded.Findings[0].Suggestions[0].Value != "country" {
		t.Errorf("decoded findings are %+v, want the first one to suggest country", decoded.Findings)
	}
	if len(decoded.Findings[1].Suggestions) != 0 {
		t.Errorf("second finding has suggestions %+v, want none", decoded.Findings[1].Suggestions)
	}
	if strings.Contains(string(first), `"missing","suggestions"`) {
		t.Errorf("encoded report has suggestions on the finding without one:\n%s", first)
	}
}
