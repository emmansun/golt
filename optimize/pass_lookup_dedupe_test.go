package optimize_test

import (
	"strings"
	"testing"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/mapping"
	"github.com/emmansun/golt/optimize"
)

func compileStockTable(t *testing.T, table string) []byte {
	t.Helper()
	spec, err := mapping.CompileJSON([]byte(table))
	if err != nil {
		t.Fatalf("compile table: %v", err)
	}
	encoded, err := golt.CanonicalJSON(spec)
	if err != nil {
		t.Fatalf("encode spec: %v", err)
	}
	return encoded
}

func TestLookupShapeDedupeRewritesStockExpansion(t *testing.T) {
	table := `{
		"mode": "stock",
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
	before := compileStockTable(t, table)
	if count := strings.Count(string(before), "#(US)"); count != 3 {
		t.Fatalf("plain stock spec repeats the table entry %d times, want 3", count)
	}
	proposal, err := optimize.ProposeJSON(before, optimize.Options{})
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	if proposal.Candidate == nil {
		t.Fatalf("expected a candidate: %+v", proposal.Passes)
	}
	results := passResult(t, proposal, "lookup-shape-dedupe")
	if len(results) != 1 || results[0].Status != optimize.PassApplied || results[0].Location != "$[0]" {
		t.Fatalf("lookup results = %+v", results)
	}
	after := candidateJSON(t, proposal)
	if count := strings.Count(string(after), "#(US)"); count != 1 {
		t.Fatalf("candidate repeats the shared dictionary %d times, want 1:\n%s", count, after)
	}
	for _, needle := range []string{`"_golt_input"`, `"_golt_dict"`, `"_golt_codes"`} {
		if !strings.Contains(string(after), needle) {
			t.Fatalf("candidate is missing staging member %s:\n%s", needle, after)
		}
	}
	decoded, err := golt.Decode(after)
	if err != nil {
		t.Fatalf("decode candidate: %v", err)
	}
	steps := decoded.(*golt.Array)
	if steps.Len() != 4 {
		t.Fatalf("candidate steps = %d, want 4 (gather, dictionary, scatter, remove)", steps.Len())
	}
	operations := make([]string, 0, steps.Len())
	for _, item := range steps.Items() {
		step := item.(*golt.Object)
		operation, _ := step.Get("operation")
		operations = append(operations, operation.(string))
	}
	if strings.Join(operations, ",") != "shift,shift,shift,remove" {
		t.Fatalf("candidate operations = %v", operations)
	}
	requireVerified(t, before, after, fixturesFor(t,
		`{"shipper":{"country":"United States"},"consignee":{"country":"Hong Kong, China"},"origin":"Côte d'Ivoire"}`,
		`{"shipper":{"country":"Atlantis"},"consignee":{},"origin":null}`,
		`{"shipper":null,"consignee":null,"origin":null}`,
		`{}`,
		`{"shipper":{"country":"United States"}}`,
		`{"shipper":{"country":""},"consignee":{"country":0},"origin":true}`,
		`{"origin":"United States","shipper":{"country":"Hong Kong, China"}}`,
		`{"shipper":{"country":"United States","extra":[1,2]},"untouched":{"a":null}}`,
		`null`,
		`[1,2,3]`,
		`"scalar"`,
	))
	second, err := optimize.ProposeJSON(after, optimize.Options{})
	if err != nil {
		t.Fatalf("second propose: %v", err)
	}
	if second.Candidate != nil {
		t.Fatalf("second proposal applied a rewrite: %+v", second.Passes)
	}
}

func TestLookupShapeDedupeGroupsByDictionaryAndPolicy(t *testing.T) {
	table := `{
		"mode": "stock",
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
	before := compileStockTable(t, table)
	proposal, err := optimize.ProposeJSON(before, optimize.Options{})
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	if proposal.Candidate == nil {
		t.Fatalf("expected a candidate: %+v", proposal.Passes)
	}
	after := candidateJSON(t, proposal)
	if !strings.Contains(string(after), `"g3"`) {
		t.Fatalf("candidate should have four dictionaries:\n%s", after)
	}
	if strings.Contains(string(after), LookupFunctionName) {
		t.Fatalf("candidate unexpectedly calls the runtime lookup function:\n%s", after)
	}
	requireVerified(t, before, after, fixturesFor(t,
		`{"a":"France","b":"Atlantis","c":"Atlantis","d":"France","e":"Atlantis","f":"France","g":"done","h":"weird"}`,
		`{"a":1,"b":true,"c":1,"d":true,"e":"","f":null,"g":"new","h":null}`,
		`{"a":null,"b":null,"c":null,"d":null,"e":null,"f":null,"g":null,"h":null}`,
		`{}`,
		`{"a":"France"}`,
		`{"nested":{"a":"France","b":"United States"}}`,
		`{"h":"new","g":"done","f":"United States","e":"France","d":"done","c":"France","b":"United States","a":"United States"}`,
	))
	second, err := optimize.ProposeJSON(after, optimize.Options{})
	if err != nil {
		t.Fatalf("second propose: %v", err)
	}
	if second.Candidate != nil {
		t.Fatalf("second proposal applied a rewrite: %+v", second.Passes)
	}
}

const LookupFunctionName = "lookup"

func TestLookupShapeDedupeSkipsAlreadyDedupedChains(t *testing.T) {
	table := `{
		"mode": "stock",
		"dedupe": true,
		"lookups": {"country": {"entries": {"United States": "US", "France": "FR"}}},
		"rules": [
			{"from": "a", "to": "outA", "lookup": "country", "unknown": "keep"},
			{"from": "b", "to": "outB", "lookup": "country", "unknown": "keep"}
		]
	}`
	spec := compileStockTable(t, table)
	proposal, err := optimize.ProposeJSON(spec, optimize.Options{})
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	if proposal.Candidate != nil {
		t.Fatalf("already deduped chain must not be rewritten: %+v", proposal.Passes)
	}
	for _, result := range passResult(t, proposal, "lookup-shape-dedupe") {
		if result.Status != optimize.PassSkipped || result.Reason != "no matching steps" {
			t.Fatalf("lookup result = %+v", result)
		}
	}
}

func TestLookupShapeDedupeHandWrittenWithoutPlaceholders(t *testing.T) {
	spec := `[{"operation":"shift","spec":{
		"a":{"\\U\\S":{"#(United States)":"b"},"*":{"@(1)":"b"}},
		"c":{"\\U\\S":{"#(United States)":"d"},"*":{"@(1)":"d"}}
	}}]`
	input := []byte(spec)
	proposal, err := optimize.ProposeJSON(input, optimize.Options{})
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	if proposal.Candidate == nil {
		t.Fatalf("expected a candidate: %+v", proposal.Passes)
	}
	after := candidateJSON(t, proposal)
	if !strings.Contains(string(after), `"*":null`) {
		t.Fatalf("reduced node without placeholders should write nothing:\n%s", after)
	}
	requireVerified(t, input, after, fixturesFor(t,
		`{"a":"US","c":"FR"}`,
		`{"c":"US","a":"FR"}`,
		`{"a":"XX","c":"YY"}`,
		`{}`,
		`{"a":null,"c":3}`,
		`{"a":{"US":1},"c":["US"]}`,
		`null`,
	))
}

func TestLookupShapeDedupeCandidates(t *testing.T) {
	cases := []struct {
		name     string
		spec     string
		reason   string
		location string
	}{
		{
			name:     "not repeated",
			spec:     `[{"operation":"shift","spec":{"a":{"\\U\\S":{"#(X)":"b"},"*":{"@(1)":"b"}}}}]`,
			reason:   "lookup dispatch is not repeated with the same dictionary and unknown policy",
			location: "$[0].spec.a",
		},
		{
			name:     "different unknown policy",
			spec:     `[{"operation":"shift","spec":{"a":{"\\U\\S":{"#(X)":"b"},"*":{"@(1)":"b"}},"c":{"\\U\\S":{"#(X)":"d"},"*":{"#(Y)":"d"}}}}]`,
			reason:   "lookup dispatch is not repeated with the same dictionary and unknown policy",
			location: "$[0].spec.a",
		},
		{
			name:     "writers differ inside node",
			spec:     `[{"operation":"shift","spec":{"a":{"\\U\\S":{"#(X)":"b"},"\\F\\R":{"#(X)":"c"}}}}]`,
			reason:   "entries and fallback write to different targets",
			location: "$[0].spec.a",
		},
		{
			name:     "wildcard target",
			spec:     `[{"operation":"shift","spec":{"a":{"\\U\\S":{"#(X)":"b[&0]"}},"c":{"\\U\\S":{"#(X)":"d"}}}}]`,
			reason:   `target "b[&0]" is not a plain literal path`,
			location: "$[0].spec.a",
		},
		{
			name:     "root dispatch",
			spec:     `[{"operation":"shift","spec":{"\\U\\S":{"#(X)":"b"}}}]`,
			reason:   "lookup dispatch is the root of the shift step",
			location: "$[0].spec",
		},
		{
			name:     "other rules in step",
			spec:     `[{"operation":"shift","spec":{"a":{"\\U\\S":{"#(X)":"b"}},"c":{"\\U\\S":{"#(X)":"d"}},"other":"copy"}}]`,
			reason:   "step contains rules outside lookup dispatch nodes",
			location: "$[0]",
		},
		{
			name:     "wildcard source",
			spec:     `[{"operation":"shift","spec":{"*":{"\\U\\S":{"#(X)":"b"},"\\F\\R":{"#(X)":"b"}}}}]`,
			reason:   "step contains rules outside lookup dispatch nodes",
			location: "$[0]",
		},
		{
			name:     "target conflict",
			spec:     `[{"operation":"shift","spec":{"a":{"\\U\\S":{"#(X)":"b"}},"c":{"\\U\\S":{"#(X)":"b.c"}}}}]`,
			reason:   `lookup target "b.c" conflicts with target "b"`,
			location: "$[0].spec.c",
		},
		{
			name:     "interleaved groups",
			spec:     `[{"operation":"shift","spec":{"a":{"\\U\\S":{"#(X)":"t0"}},"b":{"\\D\\E":{"#(Y)":"t1"}},"c":{"\\U\\S":{"#(X)":"t2"}},"d":{"\\D\\E":{"#(Y)":"t3"}}}}]`,
			reason:   "lookup dispatch groups are interleaved so output member order could change",
			location: "$[0]",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			proposal, err := optimize.ProposeJSON([]byte(testCase.spec), optimize.Options{})
			if err != nil {
				t.Fatalf("propose: %v", err)
			}
			if proposal.Candidate != nil {
				t.Fatalf("candidate must be omitted: %+v", proposal.Passes)
			}
			found := false
			for _, result := range passResult(t, proposal, "lookup-shape-dedupe") {
				if result.Status == optimize.PassCandidate && result.Reason == testCase.reason && result.Location == testCase.location {
					found = true
				}
			}
			if !found {
				t.Fatalf("missing candidate %q at %q: %+v", testCase.reason, testCase.location, proposal.Passes)
			}
		})
	}
}

func TestLookupShapeDedupeIgnoresNonLookupShapes(t *testing.T) {
	cases := []string{
		`[{"operation":"shift","spec":{"a":{"x":"out1"},"c":{"x":"out2"}}}]`,
		`[{"operation":"shift","spec":{"a":{"@":"b","\\U\\S":{"#(X)":"b"}},"c":{"@":"d","\\U\\S":{"#(X)":"d"}}}}]`,
	}
	for _, spec := range cases {
		proposal, err := optimize.ProposeJSON([]byte(spec), optimize.Options{})
		if err != nil {
			t.Fatalf("propose: %v", err)
		}
		if proposal.Candidate != nil {
			t.Fatalf("candidate must be omitted: %+v", proposal.Passes)
		}
		for _, result := range passResult(t, proposal, "lookup-shape-dedupe") {
			if result.Status != optimize.PassSkipped || result.Reason != "no matching steps" {
				t.Fatalf("lookup result = %+v", result)
			}
		}
	}
}
