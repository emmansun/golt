package mapping

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestLookupScalarPolicies covers a found entry and the three unknown
// policies on scalar members, including a table key with an apostrophe that
// never has to be spelled inside a modifier expression.
func TestLookupScalarPolicies(t *testing.T) {
	table := `{
		"lookups": {
			"country": {"entries": {
				"United States": "US",
				"Hong Kong, China": "HK",
				"Côte d'Ivoire": "CI"
			}}
		},
		"rules": [
			{"from": "country", "to": "code", "lookup": "country", "unknown": "drop"},
			{"from": "backup", "to": "backupCode", "lookup": "country", "unknown": "default", "default": "UNKNOWN"},
			{"from": "raw", "to": "rawCode", "lookup": "country", "unknown": "keep"}
		]
	}`
	runMapping(t, table,
		`{"country": "United States", "backup": "Atlantis", "raw": "Hong Kong, China"}`,
		`{"code": "US", "backupCode": "UNKNOWN", "rawCode": "HK"}`)
	// A missing source is not looked up, even under unknown default.
	runMapping(t, table,
		`{"country": "Côte d'Ivoire", "raw": "Atlantis"}`,
		`{"code": "CI", "rawCode": "Atlantis"}`)
	// With nothing matched the shift output stays null, the way a copy of a
	// missing source does.
	runMapping(t, table, `{}`, `null`)
	// A null source is not looked up either. It still seeds the shift output
	// object, so removing the temporary members leaves an empty object.
	runMapping(t, table,
		`{"country": null, "backup": null, "raw": null}`,
		`{}`)
}

// TestLookupDefaultTypes keeps the type of the configured default and of a
// numeric table value.
func TestLookupDefaultTypes(t *testing.T) {
	table := `{
		"lookups": {"status": {"entries": {"1": "one", "true": "yes"}}},
		"rules": [
			{"from": "status", "to": "label", "lookup": "status", "unknown": "default", "default": 7},
			{"from": "flag", "to": "flagLabel", "lookup": "status", "unknown": "drop"},
			{"from": "number", "to": "numberLabel", "lookup": "status", "unknown": "keep"}
		]
	}`
	runMapping(t, table,
		`{"status": "1", "flag": true, "number": 1}`,
		`{"label": "one", "flagLabel": "yes", "numberLabel": "one"}`)
	runMapping(t, table,
		`{"status": "missing"}`,
		`{"label": 7}`)
}

// TestLookupContainerValues: a container has no table key text, so it follows
// the unknown policy, and keep copies it instead of sharing the input.
func TestLookupContainerValues(t *testing.T) {
	table := `{
		"lookups": {"status": {"entries": {"new": "N"}}},
		"rules": [
			{"from": "raw", "to": "kept", "lookup": "status", "unknown": "keep"},
			{"from": "raw", "to": "defaulted", "lookup": "status", "unknown": "default", "default": "X"}
		]
	}`
	runMapping(t, table,
		`{"raw": [1, 2]}`,
		`{"kept": [1, 2], "defaulted": "X"}`)
	runMapping(t, table,
		`{"raw": {"new": "new"}}`,
		`{"kept": {"new": "new"}, "defaulted": "X"}`)
}

// TestLookupNormalize applies trim, lower and upper in the order written and
// matches table keys exactly after normalization.
func TestLookupNormalize(t *testing.T) {
	table := `{
		"lookups": {
			"lower": {"entries": {"united states": "US"}, "normalize": ["trim", "lower"]},
			"upper": {"entries": {"US": "United States"}, "normalize": ["trim", "upper"]}
		},
		"rules": [
			{"from": "country", "to": "code", "lookup": "lower", "unknown": "drop"},
			{"from": "code", "to": "name", "lookup": "upper", "unknown": "keep"}
		]
	}`
	runMapping(t, table,
		`{"country": "  UNITED States ", "code": " us "}`,
		`{"code": "US", "name": "United States"}`)
	// The steps do not collapse inner whitespace, so a doubled space is not
	// found; and the keys themselves are matched as written, so an
	// unnormalized key is not found when the table normalizes its input.
	runMapping(t, table,
		`{"country": "  UNITED  States "}`,
		`{}`)
	runMapping(t, `{
		"lookups": {"country": {"entries": {"US": "United States"}, "normalize": ["lower"]}},
		"rules": [{"from": "code", "to": "name", "lookup": "country", "unknown": "drop"}]
	}`,
		`{"code": "US"}`,
		`{}`)
}

// TestLookupReverseNormalizeDerivesNormalizedKeys: a reverseOf table applies its
// own normalize steps to the keys it derives from the forward table's values,
// because a lookup normalizes its input to the same form before matching. The
// forward table's own normalize does not change its values.
func TestLookupReverseNormalizeDerivesNormalizedKeys(t *testing.T) {
	table := `{
		"lookups": {
			"code": {"entries": {"US": "United States", "FR": "France"}},
			"name": {"reverseOf": "code", "normalize": ["trim", "lower"]}
		},
		"rules": [
			{"from": "country", "to": "out", "lookup": "name", "unknown": "drop"}
		]
	}`
	runMapping(t, table,
		`{"country": "  United States "}`,
		`{"out": "US"}`)
	runMapping(t, table,
		`{"country": "FRANCE"}`,
		`{"out": "FR"}`)

	forwardNormalized := `{
		"lookups": {
			"code": {"entries": {"us": "United States"}, "normalize": ["trim", "lower"]},
			"name": {"reverseOf": "code"}
		},
		"rules": [
			{"from": "country", "to": "code", "lookup": "code", "unknown": "drop"},
			{"from": "name", "to": "code2", "lookup": "name", "unknown": "drop"}
		]
	}`
	runMapping(t, forwardNormalized,
		`{"country": " US ", "name": "United States"}`,
		`{"code": "United States", "code2": "us"}`)

	_, err := ChainJSON([]byte(`{
		"mode": "stock",
		"lookups": {
			"code": {"entries": {"US": "United States"}},
			"name": {"reverseOf": "code", "normalize": ["lower"]}
		},
		"rules": [{"from": "country", "to": "out", "lookup": "name", "unknown": "drop"}]
	}`))
	if err == nil || err.Error() != `mapping: rule 0: stock lookup "name" cannot normalize the input; use "mode": "runtime"` {
		t.Errorf("stock reverse lookup with normalize returned %v", err)
	}
}

// TestLookupSharedTableAndReverse: one forward table feeds several rules, and a
// reverseOf table derives the inverse without writing it twice.
func TestLookupSharedTableAndReverse(t *testing.T) {
	table := `{
		"lookups": {
			"country": {"entries": {
				"United States": "US",
				"Hong Kong, China": "HK",
				"United Kingdom": "GB"
			}},
			"countryName": {"reverseOf": "country"}
		},
		"rules": [
			{"from": "origin", "to": "originCode", "lookup": "country", "unknown": "drop"},
			{"from": "destination", "to": "destinationCode", "lookup": "country", "unknown": "drop"},
			{"from": "destinationCode", "to": "destinationName", "lookup": "countryName", "unknown": "drop"}
		]
	}`
	runMapping(t, table,
		`{"origin": "United States", "destination": "Hong Kong, China", "destinationCode": "GB"}`,
		`{"originCode": "US", "destinationCode": "HK", "destinationName": "United Kingdom"}`)
}

// TestLookupArrayAlignment maps an aligned array and drops an unknown value
// without leaving the source value behind. The container itself comes from the
// aligned item and the copy rule's member, so an unknown entry is an object
// without the looked-up member.
func TestLookupArrayAlignment(t *testing.T) {
	table := `{
		"lookups": {"status": {"entries": {"new": "N", "done": "D"}}},
		"rules": [
			{"from": "items[].id", "to": "lines[].id"},
			{"from": "items[].status", "to": "lines[].status", "lookup": "status", "unknown": "drop"}
		]
	}`
	runMapping(t, table,
		`{"items": [
			{"id": 1, "status": "new"},
			{"id": 2, "status": "weird"},
			{"id": 3, "status": "done"}
		]}`,
		`{"lines": [
			{"id": 1, "status": "N"},
			{"id": 2},
			{"id": 3, "status": "D"}
		]}`)
	// An empty items array matches no item, so the shift output is null.
	runMapping(t, table, `{"items": []}`, `null`)
}

// TestLookupArrayWithoutOtherMembers pins the array shape a lookup-only rule
// leaves: each aligned source item creates its target object, and an unknown
// value leaves that object without the member.
func TestLookupArrayWithoutOtherMembers(t *testing.T) {
	table := `{
		"lookups": {"status": {"entries": {"new": "N"}}},
		"rules": [
			{"from": "items[].status", "to": "lines[].status", "lookup": "status", "unknown": "drop"}
		]
	}`
	runMapping(t, table,
		`{"items": [{"status": "new"}, {"status": "missing"}]}`,
		`{"lines": [{"status": "N"}, {}]}`)
}

// TestLookupChainReuseAndTrace: a compiled lookup chain serves several
// documents, its generated spec is a shift/modify/remove chain, and tracing it
// agrees with Transform.
func TestLookupChainReuseAndTrace(t *testing.T) {
	table := `{
		"lookups": {"country": {"entries": {"United States": "US", "France": "FR"}}},
		"rules": [
			{"from": "country", "to": "code", "lookup": "country", "unknown": "drop"}
		]
	}`
	spec, err := CompileJSON([]byte(table))
	if err != nil {
		t.Fatalf("CompileJSON: %v", err)
	}
	operations := make([]string, 0, spec.Len())
	for _, item := range spec.Items() {
		entry, _ := item.(interface{ Get(string) (any, bool) })
		operation, _ := entry.Get("operation")
		operations = append(operations, operation.(string))
	}
	wantOperations := []string{"shift", "modify-overwrite-beta", "remove"}
	if strings.Join(operations, ",") != strings.Join(wantOperations, ",") {
		t.Errorf("operations are %v, want %v", operations, wantOperations)
	}
	if !strings.Contains(strings.ToLower(mustMarshal(t, spec)), "_golt_lookup") {
		t.Errorf("compiled spec does not call the runtime lookup function: %s", mustMarshal(t, spec))
	}

	chain := compileTable(t, table)
	for _, input := range []string{`{"country":"France"}`, `{"country":"Atlantis"}`} {
		want := `{"code":"FR"}`
		if strings.Contains(input, "Atlantis") {
			want = `{}`
		}
		document := decodeJSON(t, input)
		got, err := chain.Transform(document, nil)
		if err != nil {
			t.Fatalf("Transform: %v", err)
		}
		checkValue(t, want, got)
	}
	report, err := chain.Trace(decodeJSON(t, `{"country":"United States"}`), nil)
	if err != nil {
		t.Fatalf("Trace: %v", err)
	}
	checkValue(t, `{"code":"US"}`, report.Output)
	if len(report.Coverage.UnusedRules()) != 0 {
		t.Errorf("UnusedRules is %v, want none", report.Coverage.UnusedRules())
	}
	if len(report.Coverage.UnmatchedInput) != 0 {
		t.Errorf("UnmatchedInput is %v, want none", report.Coverage.UnmatchedInput)
	}
}

func mustMarshal(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(data)
}

// TestLookupRejectedTables covers the lookup definitions and rules the
// compiler refuses before a document arrives.
func TestLookupRejectedTables(t *testing.T) {
	tests := []struct {
		name  string
		table string
		want  string
	}{
		{
			"lookups must be an object",
			`{"lookups": [], "rules": [{"from": "a", "to": "b"}]}`,
			`mapping: mapping table "lookups" must be an object, got an array`,
		},
		{
			"lookup name is an identifier",
			`{"lookups": {"bad-name": {"entries": {"a": "b"}}}, "rules": [{"from": "a", "to": "b"}]}`,
			`mapping: lookup name "bad-name" is not a valid identifier`,
		},
		{
			"lookup definition is an object",
			`{"lookups": {"country": "US"}, "rules": [{"from": "a", "to": "b"}]}`,
			`mapping: lookup "country": expected an object, got a string`,
		},
		{
			"lookup definition rejects extra fields",
			`{"lookups": {"country": {"entries": {"a": "b"}, "x": 1}}, "rules": [{"from": "a", "to": "b"}]}`,
			`mapping: lookup "country": unexpected field "x"`,
		},
		{
			"lookup definition needs entries or reverseOf",
			`{"lookups": {"country": {}}, "rules": [{"from": "a", "to": "b"}]}`,
			`mapping: lookup "country": needs exactly one of "entries" and "reverseOf"`,
		},
		{
			"lookup definition cannot have both entries and reverseOf",
			`{"lookups": {"country": {"entries": {"a": "b"}, "reverseOf": "x"}}, "rules": [{"from": "a", "to": "b"}]}`,
			`mapping: lookup "country": needs exactly one of "entries" and "reverseOf"`,
		},
		{
			"entries must be an object",
			`{"lookups": {"country": {"entries": []}}, "rules": [{"from": "a", "to": "b"}]}`,
			`mapping: lookup "country": "entries" must be an object, got an array`,
		},
		{
			"entries must not be empty",
			`{"lookups": {"country": {"entries": {}}}, "rules": [{"from": "a", "to": "b"}]}`,
			`mapping: lookup "country": "entries" must not be empty`,
		},
		{
			"an entry key must not be empty",
			`{"lookups": {"country": {"entries": {"": "X"}}}, "rules": [{"from": "a", "to": "b"}]}`,
			`mapping: lookup "country": entry key must not be empty`,
		},
		{
			"an entry value is a scalar",
			`{"lookups": {"country": {"entries": {"a": {"b": 1}}}}, "rules": [{"from": "a", "to": "b"}]}`,
			`mapping: lookup "country": entry "a": value must be a string, number or boolean, got an object`,
		},
		{
			"an entry value is not null",
			`{"lookups": {"country": {"entries": {"a": null}}}, "rules": [{"from": "a", "to": "b"}]}`,
			`mapping: lookup "country": entry "a": value must be a string, number or boolean, got null`,
		},
		{
			"normalize must be an array",
			`{"lookups": {"country": {"entries": {"a": "b"}, "normalize": "trim"}}, "rules": [{"from": "a", "to": "b"}]}`,
			`mapping: lookup "country": "normalize" must be an array, got a string`,
		},
		{
			"normalize steps are strings",
			`{"lookups": {"country": {"entries": {"a": "b"}, "normalize": [1]}}, "rules": [{"from": "a", "to": "b"}]}`,
			`mapping: lookup "country": normalize step 0 must be a string, got a number`,
		},
		{
			"normalize steps are known",
			`{"lookups": {"country": {"entries": {"a": "b"}, "normalize": ["squash"]}}, "rules": [{"from": "a", "to": "b"}]}`,
			`mapping: lookup "country": normalize step 0 is "squash", want "trim", "lower" or "upper"`,
		},
		{
			"reverseOf is a non-empty string",
			`{"lookups": {"country": {"reverseOf": ""}}, "rules": [{"from": "a", "to": "b"}]}`,
			`mapping: lookup "country": "reverseOf" must be a non-empty string`,
		},
		{
			"reverseOf cannot name itself",
			`{"lookups": {"country": {"reverseOf": "country"}}, "rules": [{"from": "a", "to": "b"}]}`,
			`mapping: lookup "country": "reverseOf" cannot name itself`,
		},
		{
			"reverseOf names a known table",
			`{"lookups": {"country": {"reverseOf": "missing"}}, "rules": [{"from": "a", "to": "b"}]}`,
			`mapping: lookup "country": "reverseOf" names unknown lookup table "missing"`,
		},
		{
			"reverseOf must name a forward table",
			`{"lookups": {
				"forward": {"entries": {"a": "A"}},
				"reverse": {"reverseOf": "forward"},
				"twice": {"reverseOf": "reverse"}
			}, "rules": [{"from": "a", "to": "b", "lookup": "forward", "unknown": "drop"}]}`,
			`mapping: lookup "twice": "reverseOf" must name a forward lookup table, but "reverse" is itself reverseOf`,
		},
		{
			"reverse values are strings",
			`{"lookups": {
				"forward": {"entries": {"a": 1}},
				"reverse": {"reverseOf": "forward"}
			}, "rules": [{"from": "a", "to": "b", "lookup": "forward", "unknown": "drop"}]}`,
			`mapping: lookup "reverse": cannot reverse "forward": entry "a" value must be a string to become a key, got a number`,
		},
		{
			"reverse values are non-empty",
			`{"lookups": {
				"forward": {"entries": {"a": ""}},
				"reverse": {"reverseOf": "forward"}
			}, "rules": [{"from": "a", "to": "b", "lookup": "forward", "unknown": "drop"}]}`,
			`mapping: lookup "reverse": cannot reverse "forward": entry "a" has an empty value`,
		},
		{
			"reverse values are unique",
			`{"lookups": {
				"forward": {"entries": {"a": "X", "b": "X"}},
				"reverse": {"reverseOf": "forward"}
			}, "rules": [{"from": "a", "to": "b", "lookup": "forward", "unknown": "drop"}]}`,
			`mapping: lookup "reverse": cannot reverse "forward": value "X" is produced by both "a" and "b"`,
		},
		{
			"reverse values collide after normalize",
			`{"lookups": {
				"forward": {"entries": {"a": "X", "b": "x"}},
				"reverse": {"reverseOf": "forward", "normalize": ["lower"]}
			}, "rules": [{"from": "a", "to": "b", "lookup": "forward", "unknown": "drop"}]}`,
			`mapping: lookup "reverse": cannot reverse "forward": normalized key "x" is produced by both "a" and "b"`,
		},
		{
			"reverse values are non-empty after normalize",
			`{"lookups": {
				"forward": {"entries": {"a": " "}},
				"reverse": {"reverseOf": "forward", "normalize": ["trim"]}
			}, "rules": [{"from": "a", "to": "b", "lookup": "forward", "unknown": "drop"}]}`,
			`mapping: lookup "reverse": cannot reverse "forward": entry "a" value " " is empty after normalize`,
		},
		{
			"a lookup table must be used",
			`{"lookups": {"country": {"entries": {"a": "b"}}}, "rules": [{"from": "a", "to": "b"}]}`,
			`mapping: lookup "country" is not used by any rule or reverseOf`,
		},
		{
			"a lookup rule needs from and to",
			`{"lookups": {"country": {"entries": {"a": "b"}}}, "rules": [{"from": "a", "lookup": "country", "unknown": "drop"}]}`,
			`mapping: rule 0: a lookup rule needs "from" and "to"`,
		},
		{
			"a lookup rule rejects extra fields",
			`{"lookups": {"country": {"entries": {"a": "b"}}}, "rules": [{"from": "a", "to": "b", "lookup": "country", "unknown": "drop", "fn": "toUpper"}]}`,
			`mapping: rule 0: unexpected field "fn"`,
		},
		{
			"lookup is a string",
			`{"rules": [{"from": "a", "to": "b", "lookup": 1, "unknown": "drop"}]}`,
			`mapping: rule 0: "lookup" must be a string`,
		},
		{
			"lookup names a known table",
			`{"rules": [{"from": "a", "to": "b", "lookup": "missing", "unknown": "drop"}]}`,
			`mapping: rule 0: unknown lookup table "missing"`,
		},
		{
			"a lookup rule needs unknown",
			`{"lookups": {"country": {"entries": {"a": "b"}}}, "rules": [{"from": "a", "to": "b", "lookup": "country"}]}`,
			`mapping: rule 0: a lookup rule needs "unknown": "keep", "drop" or "default"`,
		},
		{
			"unknown is a string",
			`{"lookups": {"country": {"entries": {"a": "b"}}}, "rules": [{"from": "a", "to": "b", "lookup": "country", "unknown": 1}]}`,
			`mapping: rule 0: "unknown" must be a string`,
		},
		{
			"unknown is a known policy",
			`{"lookups": {"country": {"entries": {"a": "b"}}}, "rules": [{"from": "a", "to": "b", "lookup": "country", "unknown": "squash"}]}`,
			`mapping: rule 0: "unknown" must be "keep", "drop" or "default", got "squash"`,
		},
		{
			"unknown default needs default",
			`{"lookups": {"country": {"entries": {"a": "b"}}}, "rules": [{"from": "a", "to": "b", "lookup": "country", "unknown": "default"}]}`,
			`mapping: rule 0: "unknown": "default" needs a "default" value`,
		},
		{
			"default needs unknown default",
			`{"lookups": {"country": {"entries": {"a": "b"}}}, "rules": [{"from": "a", "to": "b", "lookup": "country", "unknown": "drop", "default": "X"}]}`,
			`mapping: rule 0: "default" is only allowed when "unknown" is "default"`,
		},
		{
			"lookup default is a scalar",
			`{"lookups": {"country": {"entries": {"a": "b"}}}, "rules": [{"from": "a", "to": "b", "lookup": "country", "unknown": "default", "default": []}]}`,
			`mapping: rule 0: "default" must be a string, number or boolean, got an array`,
		},
		{
			"lookup wildcard counts match",
			`{"lookups": {"status": {"entries": {"a": "b"}}}, "rules": [{"from": "items[].status", "to": "codes", "lookup": "status", "unknown": "drop"}]}`,
			`mapping: rule 0: target "codes" has 0 [] but source "items[].status" has 1; a lookup needs the same number`,
		},
		{
			"lookup target may not end in []",
			`{"lookups": {"status": {"entries": {"a": "b"}}}, "rules": [{"from": "items[].status", "to": "codes[]", "lookup": "status", "unknown": "drop"}]}`,
			`mapping: rule 0: a lookup target must end in a literal key: "codes[]"`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := ChainJSON([]byte(test.table))
			if err == nil {
				t.Fatalf("compiling %s succeeded, want %s", test.table, test.want)
			}
			if err.Error() != test.want {
				t.Errorf("compiling %s gave\n  %v\nwant\n  %s", test.table, err, test.want)
			}
		})
	}
}
