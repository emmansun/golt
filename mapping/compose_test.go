package mapping

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/emmansun/golt"
)

const composeFragments = `[
	{
		"lookups": {"country": {"entries": {"United States": "US", "France": "FR"}}},
		"rules": [
			{"from": "country", "to": "code", "lookup": "country", "unknown": "drop"},
			{"from": "name", "to": "name"}
		]
	},
	[
		{"operation": "modify-overwrite-beta", "spec": {"code": "=toLower"}},
		{"operation": "default", "spec": {"seen": true}}
	],
	{
		"lookups": {"country": {"entries": {"France": "French Republic"}}},
		"rules": [
			{"from": "code", "to": "code"},
			{"from": "name", "to": "title", "lookup": "country", "unknown": "drop"},
			{"from": "seen", "to": "seen"}
		]
	}
]`

// TestComposeFragments: mapping table and chainr fragments assemble into one
// chain, provenance shifts to the composed step indices, a colliding lookup
// table name is renamed in provenance and trace coverage, and tracing the
// composed chain still reports which entry each lookup used.
func TestComposeFragments(t *testing.T) {
	spec, chain, err := ComposeJSON([]byte(composeFragments))
	if err != nil {
		t.Fatalf("ComposeJSON: %v", err)
	}
	if spec.Len() != 8 {
		t.Fatalf("composed spec has %d steps, want 8", spec.Len())
	}
	provenance := chain.Provenance()
	if provenance == nil {
		t.Fatal("Provenance is nil for a composed chain")
	}
	if len(provenance.Tables) != 2 {
		t.Fatalf("Tables are %+v, want two tables", provenance.Tables)
	}
	first := provenance.Tables[0]
	if first.Name != "country" || first.Mode != "runtime" ||
		!reflect.DeepEqual(first.BusinessRules, []int{0}) ||
		!reflect.DeepEqual(first.Entries, []string{"United States", "France"}) {
		t.Errorf("first table origin is %+v", first)
	}
	second := provenance.Tables[1]
	if second.Name != "country#2" || second.Mode != "runtime" ||
		!reflect.DeepEqual(second.BusinessRules, []int{1}) ||
		!reflect.DeepEqual(second.Entries, []string{"France"}) {
		t.Errorf("second table origin is %+v", second)
	}

	foundFirst := false
	foundSecond := false
	for _, rule := range provenance.Rules {
		if rule.Step < 0 || rule.Step >= spec.Len() {
			t.Errorf("rule origin is at step %d outside the composed spec: %+v", rule.Step, rule)
		}
		if rule.Step == 1 && rule.Rule == "$.code" && rule.Origin.Kind == golt.OriginRule {
			foundFirst = true
			if !reflect.DeepEqual(rule.Origin.BusinessRules, []int{0}) ||
				!reflect.DeepEqual(rule.Origin.Tables, []string{"country"}) {
				t.Errorf("first modify origin is %+v", rule.Origin)
			}
		}
		if rule.Step == 6 && rule.Rule == "$.title" && rule.Origin.Kind == golt.OriginRule {
			foundSecond = true
			if !reflect.DeepEqual(rule.Origin.BusinessRules, []int{1}) ||
				!reflect.DeepEqual(rule.Origin.Tables, []string{"country#2"}) {
				t.Errorf("second modify origin is %+v", rule.Origin)
			}
		}
	}
	if !foundFirst || !foundSecond {
		t.Errorf("provenance has shifted origins %v and %v, want both", foundFirst, foundSecond)
	}

	input := decodeJSON(t, `{"country": "France", "name": "France"}`)
	output, err := chain.Transform(decodeJSON(t, `{"country": "France", "name": "France"}`), nil)
	if err != nil {
		t.Fatalf("Transform: %v", err)
	}
	checkValue(t, `{"code": "fr", "seen": true, "title": "French Republic"}`, output)

	report, err := chain.Trace(input, nil)
	if err != nil {
		t.Fatalf("Trace: %v", err)
	}
	checkValue(t, `{"code": "fr", "seen": true, "title": "French Republic"}`, report.Output)
	if len(report.Coverage.Tables) != 2 {
		t.Fatalf("table coverage is %+v, want two tables", report.Coverage.Tables)
	}
	firstCoverage := report.Coverage.Tables[0]
	if firstCoverage.Name != "country" || firstCoverage.Mode != "runtime" ||
		firstCoverage.TotalEntries != 2 || firstCoverage.UsedEntries != 1 ||
		!reflect.DeepEqual(firstCoverage.CoveredEntries, []string{"France"}) ||
		!reflect.DeepEqual(firstCoverage.UncoveredEntries, []string{"United States"}) {
		t.Errorf("first table coverage is %+v", firstCoverage)
	}
	secondCoverage := report.Coverage.Tables[1]
	if secondCoverage.Name != "country#2" || secondCoverage.Mode != "runtime" ||
		!reflect.DeepEqual(secondCoverage.BusinessRules, []int{1}) ||
		secondCoverage.TotalEntries != 1 || secondCoverage.UsedEntries != 1 ||
		!reflect.DeepEqual(secondCoverage.CoveredEntries, []string{"France"}) ||
		len(secondCoverage.UncoveredEntries) != 0 {
		t.Errorf("second table coverage is %+v", secondCoverage)
	}
}

// TestComposeIsDeterministic: composing the same fragments twice yields the
// same spec JSON and the same canonical content hash, whether the fragments
// arrive as JSON text or as decoded values.
func TestComposeIsDeterministic(t *testing.T) {
	spec, _, err := ComposeJSON([]byte(composeFragments))
	if err != nil {
		t.Fatalf("ComposeJSON: %v", err)
	}
	again, _, err := ComposeJSON([]byte(composeFragments))
	if err != nil {
		t.Fatalf("ComposeJSON: %v", err)
	}
	firstJSON, err := json.Marshal(spec)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	secondJSON, err := json.Marshal(again)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if string(firstJSON) != string(secondJSON) {
		t.Errorf("composed specs differ:\n%s\n%s", firstJSON, secondJSON)
	}
	decoded := decodeJSON(t, composeFragments).(*golt.Array)
	decodedSpec, _, err := Compose(decoded.Items()...)
	if err != nil {
		t.Fatalf("Compose: %v", err)
	}
	firstHash, err := golt.CanonicalHash(spec)
	if err != nil {
		t.Fatalf("CanonicalHash: %v", err)
	}
	decodedHash, err := golt.CanonicalHash(decodedSpec)
	if err != nil {
		t.Fatalf("CanonicalHash: %v", err)
	}
	if firstHash != decodedHash {
		t.Errorf("JSON hash %s differs from decoded hash %s", firstHash, decodedHash)
	}
}

// TestComposeErrors: missing, mistyped, empty and invalid fragments are
// refused with the fragment position in the message.
func TestComposeErrors(t *testing.T) {
	decoded := decodeJSON(t, composeFragments).(*golt.Array)
	fragments := decoded.Items()
	invalidTable := decodeJSON(t, `{"rules": []}`)
	invalidSpec := decodeJSON(t, `[{"operation": "nope", "spec": {}}]`)
	tests := []struct {
		name      string
		fragments []any
		want      string
	}{
		{"no fragments", nil, "mapping: compose needs at least one fragment"},
		{"not a fragment", []any{"text"}, "mapping: fragment 0: expected a mapping table object or a chainr spec array, got a string"},
		{"empty chainr spec", []any{golt.NewArray()}, "mapping: fragment 0: chainr spec must not be empty"},
		{"invalid table", []any{fragments[0], invalidTable}, "mapping: fragment 1:"},
		{"invalid chainr spec", []any{invalidSpec}, "mapping: fragment 0:"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, _, err := Compose(test.fragments...)
			if err == nil {
				t.Fatalf("Compose succeeded, want an error")
			}
			if test.name == "invalid table" || test.name == "invalid chainr spec" {
				if !strings.HasPrefix(err.Error(), test.want) {
					t.Errorf("error is %q, want prefix %q", err, test.want)
				}
				return
			}
			if err.Error() != test.want {
				t.Errorf("error is %q, want %q", err, test.want)
			}
		})
	}

	if _, _, err := ComposeJSON([]byte(`{}`)); err == nil || !strings.HasPrefix(err.Error(), "mapping: fragments must be a JSON array") {
		t.Errorf("ComposeJSON of an object gave %v, want a JSON array error", err)
	}
	if _, _, err := ComposeJSON([]byte(`[`)); err == nil || !strings.HasPrefix(err.Error(), "mapping: decoding fragments") {
		t.Errorf("ComposeJSON of malformed JSON gave %v, want a decoding error", err)
	}
}
