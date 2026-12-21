package mapping

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/emmansun/golt"
)

// TestStockLookupScalarPolicies covers the scalar lookup policies in stock
// mode. The expansion produces the same output as the runtime lookup for a
// found scalar, an unknown scalar and a null source, and a missing source
// writes nothing.
func TestStockLookupScalarPolicies(t *testing.T) {
	table := `{
		"mode": "stock",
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
	runMapping(t, table,
		`{"country": "Côte d'Ivoire", "raw": "Atlantis"}`,
		`{"code": "CI", "rawCode": "Atlantis"}`)
	runMapping(t, table, `{}`, `null`)
	runMapping(t, table,
		`{"country": null, "backup": null, "raw": null}`,
		`{}`)
}

// TestStockLookupScalarTextTypes matches numbers and booleans by their text,
// the way shift matches a scalar against a literal key byte for byte.
func TestStockLookupScalarTextTypes(t *testing.T) {
	table := `{
		"mode": "stock",
		"lookups": {"status": {"entries": {"1": "one", "true": "yes"}}},
		"rules": [
			{"from": "status", "to": "label", "lookup": "status", "unknown": "default", "default": "other"},
			{"from": "flag", "to": "flagLabel", "lookup": "status", "unknown": "drop"},
			{"from": "number", "to": "numberLabel", "lookup": "status", "unknown": "keep"}
		]
	}`
	runMapping(t, table,
		`{"status": "1", "flag": true, "number": 1}`,
		`{"label": "one", "flagLabel": "yes", "numberLabel": "one"}`)
	runMapping(t, table,
		`{"status": "missing", "flag": false, "number": 2}`,
		`{"label": "other", "numberLabel": 2}`)
}

// TestStockLookupArrayAlignment maps an aligned array and keeps the target
// object of a source member that exists. A missing source member creates no
// target element, and an empty items array matches nothing.
func TestStockLookupArrayAlignment(t *testing.T) {
	table := `{
		"mode": "stock",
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
	runMapping(t, table, `{"items": []}`, `null`)
	runMapping(t, table,
		`{"items": [{"id": 1, "status": null}]}`,
		`{"lines": [{"id": 1}]}`)
	lookupTable := `{
		"mode": "stock",
		"lookups": {"status": {"entries": {"new": "N"}}},
		"rules": [
			{"from": "items[].status", "to": "lines[].status", "lookup": "status", "unknown": "drop"}
		]
	}`
	runMapping(t, lookupTable,
		`{"items": [{"status": "new"}, {"status": "missing"}]}`,
		`{"lines": [{"status": "N"}, {}]}`)
	runMapping(t, lookupTable,
		`{"items": [{"status": "new"}, {}]}`,
		`{"lines": [{"status": "N"}]}`)
	runMapping(t, lookupTable,
		`{"items": [{"status": "new"}, {"status": null}]}`,
		`{"lines": [{"status": "N"}, {}]}`)
}

// TestStockLookupUnknownPoliciesOnArrays: keep writes the value matched by a
// wildcard scalar, default writes its constant, and a null or missing member
// leaves the same shape the runtime lookup leaves.
func TestStockLookupUnknownPoliciesOnArrays(t *testing.T) {
	keepTable := `{
		"mode": "stock",
		"lookups": {"status": {"entries": {"new": "N"}}},
		"rules": [
			{"from": "items[].status", "to": "lines[].status", "lookup": "status", "unknown": "keep"}
		]
	}`
	runMapping(t, keepTable,
		`{"items": [{"status": "new"}, {"status": "C"}, {"status": null}, {}]}`,
		`{"lines": [{"status": "N"}, {"status": "C"}, {}]}`)
	defaultTable := `{
		"mode": "stock",
		"lookups": {"status": {"entries": {"new": "N"}}},
		"rules": [
			{"from": "items[].status", "to": "lines[].status", "lookup": "status", "unknown": "default", "default": "X"}
		]
	}`
	runMapping(t, defaultTable,
		`{"items": [{"status": "new"}, {"status": "C"}, {"status": null}, {}]}`,
		`{"lines": [{"status": "N"}, {"status": "X"}, {}]}`)
}

// TestStockLookupNestedArrays covers two wildcard levels in both the source
// and the target paths, which adds two offsets to every wildcard reference.
func TestStockLookupNestedArrays(t *testing.T) {
	table := `{
		"mode": "stock",
		"lookups": {"status": {"entries": {"new": "N", "done": "D"}}},
		"rules": [
			{"from": "groups[].items[].status", "to": "rows[][].status", "lookup": "status", "unknown": "drop"}
		]
	}`
	runMapping(t, table,
		`{"groups": [
			{"items": [{"status": "new"}, {"status": "weird"}]},
			{"items": [{"status": "done"}]}
		]}`,
		`{"rows": [
			[{"status": "N"}, {}],
			[{"status": "D"}]
		]}`)
}

// TestStockLookupSharedTableAndReverse uses one table for two rules, a reverse
// table for a third rule, and two rules on the same source value.
func TestStockLookupSharedTableAndReverse(t *testing.T) {
	table := `{
		"mode": "stock",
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
	sharedSource := `{
		"mode": "stock",
		"lookups": {
			"m1": {"entries": {"A": "one"}},
			"m2": {"reverseOf": "m1"}
		},
		"rules": [
			{"from": "s", "to": "out1", "lookup": "m1", "unknown": "drop"},
			{"from": "s", "to": "out2", "lookup": "m2", "unknown": "drop"}
		]
	}`
	runMapping(t, sharedSource, `{"s": "A"}`, `{"out1": "one"}`)
	runMapping(t, sharedSource, `{"s": "one"}`, `{"out2": "A"}`)
	runMapping(t, sharedSource, `{"s": "C"}`, `{}`)
	runMapping(t, sharedSource, `{"s": null}`, `{}`)
}

// TestStockLookupBesideOtherRules expands a source node that ordinary rules
// also use. The ordinary writers become a special copy child of the source
// node, one shift level shallower than the lookup entries.
func TestStockLookupBesideOtherRules(t *testing.T) {
	copyAndLookup := `{
		"mode": "stock",
		"lookups": {"status": {"entries": {"new": "N"}}},
		"rules": [
			{"from": "items[].status", "to": "lines[].raw"},
			{"from": "items[].status", "to": "lines[].code", "lookup": "status", "unknown": "drop"}
		]
	}`
	runMapping(t, copyAndLookup,
		`{"items": [{"status": "new"}, {"status": "C"}, {"status": null}, {}]}`,
		`{"lines": [
			{"raw": "new", "code": "N"},
			{"raw": "C"},
			{"raw": null}
		]}`)
	functionAndLookup := `{
		"mode": "stock",
		"lookups": {"status": {"entries": {"new": "N"}}},
		"rules": [
			{"from": "items[].status", "to": "lines[].tag", "fn": "toUpper"},
			{"from": "items[].status", "to": "lines[].code", "lookup": "status", "unknown": "drop"}
		]
	}`
	runMapping(t, functionAndLookup,
		`{"items": [{"status": "new"}, {"status": "C"}, {"status": null}, {}]}`,
		`{"lines": [
			{"tag": "NEW", "code": "N"},
			{"tag": "C"},
			{"tag": null}
		]}`)
}

// TestStockLookupSpecialKeysAndValues checks the escaped literal keys and the
// constant forms the expansion generates, including keys that look like path
// syntax and values with backslashes, parentheses and quotes.
func TestStockLookupSpecialKeysAndValues(t *testing.T) {
	keys := `{
		"mode": "stock",
		"lookups": {"m": {"entries": {
			"*": "star", "@": "at", "$": "dollar", "&": "amp", "#": "hash",
			"a.b": "dot", "a\\b": "slash", "a b": "space", "'": "quote",
			"#(x)": "hashkey", "@(0,)": "paren", "é": "accent"
		}}},
		"rules": [{"from": "s", "to": "out", "lookup": "m", "unknown": "drop"}]
	}`
	runMapping(t, keys, `{"s": "*"}`, `{"out": "star"}`)
	runMapping(t, keys, `{"s": "@"}`, `{"out": "at"}`)
	runMapping(t, keys, `{"s": "$"}`, `{"out": "dollar"}`)
	runMapping(t, keys, `{"s": "&"}`, `{"out": "amp"}`)
	runMapping(t, keys, `{"s": "#"}`, `{"out": "hash"}`)
	runMapping(t, keys, `{"s": "a.b"}`, `{"out": "dot"}`)
	runMapping(t, keys, `{"s": "a\\b"}`, `{"out": "slash"}`)
	runMapping(t, keys, `{"s": "a b"}`, `{"out": "space"}`)
	runMapping(t, keys, `{"s": "'"}`, `{"out": "quote"}`)
	runMapping(t, keys, `{"s": "#(x)"}`, `{"out": "hashkey"}`)
	runMapping(t, keys, `{"s": "@(0,)"}`, `{"out": "paren"}`)
	runMapping(t, keys, `{"s": "é"}`, `{"out": "accent"}`)
	runMapping(t, keys, `{"s": "unknown"}`, `{}`)
	values := `{
		"mode": "stock",
		"lookups": {"m": {"entries": {
			"a": "", "b": "x\\y", "c": "a(b)c", "d": "a'b", "e": "a\"b",
			"f": "@(0)", "g": "$*&[x]\\", "h": "a\\@b$c*d&e[f]"
		}}},
		"rules": [{"from": "s", "to": "out", "lookup": "m", "unknown": "drop"}]
	}`
	runMapping(t, values, `{"s": "a"}`, `{"out": ""}`)
	runMapping(t, values, `{"s": "b"}`, `{"out": "x\\y"}`)
	runMapping(t, values, `{"s": "c"}`, `{"out": "a(b)c"}`)
	runMapping(t, values, `{"s": "d"}`, `{"out": "a'b"}`)
	runMapping(t, values, `{"s": "e"}`, `{"out": "a\"b"}`)
	runMapping(t, values, `{"s": "f"}`, `{"out": "@(0)"}`)
	runMapping(t, values, `{"s": "g"}`, `{"out": "$*&[x]\\"}`)
	runMapping(t, values, `{"s": "h"}`, `{"out": "a\\@b$c*d&e[f]"}`)
	spec, err := CompileJSON([]byte(values))
	if err != nil {
		t.Fatalf("CompileJSON: %v", err)
	}
	shift, ok := spec.At(0)
	if !ok {
		t.Fatalf("generated spec has no shift step")
	}
	shiftObject := shift.(*golt.Object)
	shiftSpec, _ := shiftObject.Get("spec")
	sourceValue, _ := shiftSpec.(*golt.Object).Get("s")
	sourceObject := sourceValue.(*golt.Object)
	leaves := make(map[string]string, sourceObject.Len())
	for _, key := range sourceObject.Keys() {
		child, _ := sourceObject.Get(key)
		childObject, ok := child.(*golt.Object)
		if !ok {
			continue
		}
		for _, inner := range childObject.Keys() {
			leaves[key] = inner
		}
	}
	if leaves[`\f`] != `#(\@(0))` {
		t.Errorf("hash constant for @(0) is %q, want %q", leaves[`\f`], `#(\@(0))`)
	}
	if leaves[`\g`] != `#(\$\*\&\[x\]\\)` {
		t.Errorf("hash constant for $*&[x]\\ is %q, want %q", leaves[`\g`], `#(\$\*\&\[x\]\\)`)
	}
}

// TestStockLookupOrdinaryWriterBesideAtKey picks the @(0) copy child when the
// table has an entry key that is the @ special key itself.
func TestStockLookupOrdinaryWriterBesideAtKey(t *testing.T) {
	table := `{
		"mode": "stock",
		"lookups": {"m": {"entries": {"@": "at"}}},
		"rules": [
			{"from": "s", "to": "raw"},
			{"from": "s", "to": "out", "lookup": "m", "unknown": "drop"}
		]
	}`
	runMapping(t, table, `{"s": "@"}`, `{"raw": "@", "out": "at"}`)
	runMapping(t, table, `{"s": "C"}`, `{"raw": "C"}`)
}

// TestStockLookupGeneratedSpec: a stock lookup compiles to a shift spec and a
// remove step, with no runtime lookup function call.
func TestStockLookupGeneratedSpec(t *testing.T) {
	table := `{
		"mode": "stock",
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
	wantOperations := []string{"shift", "remove"}
	if strings.Join(operations, ",") != strings.Join(wantOperations, ",") {
		t.Errorf("operations are %v, want %v", operations, wantOperations)
	}
	if strings.Contains(mustMarshal(t, spec), LookupFunctionName) {
		t.Errorf("stock spec calls the runtime lookup function: %s", mustMarshal(t, spec))
	}
	runMapping(t, `{
		"mode": "stock",
		"rules": [{"from": "a", "to": "b"}]
	}`, `{"a": 1}`, `{"b": 1}`)
}

// TestStockLookupRejectedTables covers stock tables and conflicts the compiler
// refuses before a document arrives.
func TestStockLookupRejectedTables(t *testing.T) {
	tests := []struct {
		name  string
		table string
		want  string
	}{
		{
			"mode is a string",
			`{"mode": 1, "rules": [{"from": "a", "to": "b"}]}`,
			`mapping: mapping table "mode" must be a string, got a number`,
		},
		{
			"mode is known",
			`{"mode": "both", "rules": [{"from": "a", "to": "b"}]}`,
			`mapping: mapping table "mode" must be "runtime" or "stock", got "both"`,
		},
		{
			"dedupe is a boolean",
			`{"mode": "stock", "dedupe": "yes", "rules": [{"from": "a", "to": "b"}]}`,
			`mapping: mapping table "dedupe" must be true or false, got a string`,
		},
		{
			"dedupe needs stock mode",
			`{"dedupe": false, "rules": [{"from": "a", "to": "b"}]}`,
			`mapping: mapping table "dedupe" is only allowed with "mode": "stock"`,
		},
		{
			"dedupe true needs stock mode",
			`{"mode": "runtime", "dedupe": true, "rules": [{"from": "a", "to": "b"}]}`,
			`mapping: mapping table "dedupe" is only allowed with "mode": "stock"`,
		},
		{
			"stock lookup cannot normalize",
			`{"mode": "stock", "lookups": {"country": {"entries": {"a": "b"}, "normalize": ["trim"]}}, "rules": [{"from": "a", "to": "b", "lookup": "country", "unknown": "drop"}]}`,
			`mapping: rule 0: stock lookup "country" cannot normalize the input; use "mode": "runtime"`,
		},
		{
			"stock entry value is a string",
			`{"mode": "stock", "lookups": {"country": {"entries": {"a": 1}}}, "rules": [{"from": "a", "to": "b", "lookup": "country", "unknown": "drop"}]}`,
			`mapping: rule 0: stock lookup "country" entry "a" value must be a string; use "mode": "runtime" for number and boolean values`,
		},
		{
			"stock entry key cannot contain a bar",
			`{"mode": "stock", "lookups": {"country": {"entries": {"a|b": "X"}}}, "rules": [{"from": "a", "to": "b", "lookup": "country", "unknown": "drop"}]}`,
			`mapping: rule 0: stock lookup "country" entry key "a|b" cannot contain "|"; use "mode": "runtime"`,
		},
		{
			"stock entry value cannot contain a bar",
			`{"mode": "stock", "lookups": {"country": {"entries": {"a": "X|Y"}}}, "rules": [{"from": "a", "to": "b", "lookup": "country", "unknown": "drop"}]}`,
			`mapping: rule 0: stock lookup "country" entry "a" value cannot contain "|"; use "mode": "runtime"`,
		},
		{
			"stock default is a string",
			`{"mode": "stock", "lookups": {"country": {"entries": {"a": "b"}}}, "rules": [{"from": "a", "to": "b", "lookup": "country", "unknown": "default", "default": 7}]}`,
			`mapping: rule 0: stock lookup "country" default must be a string; use "mode": "runtime" for number and boolean defaults`,
		},
		{
			"stock default cannot contain a bar",
			`{"mode": "stock", "lookups": {"country": {"entries": {"a": "b"}}}, "rules": [{"from": "a", "to": "b", "lookup": "country", "unknown": "default", "default": "X|Y"}]}`,
			`mapping: rule 0: stock lookup "country" default cannot contain "|"; use "mode": "runtime"`,
		},
		{
			"stock star entry cannot have a keep fallback",
			`{"mode": "stock", "lookups": {"country": {"entries": {"*": "X"}}}, "rules": [{"from": "a", "to": "b", "lookup": "country", "unknown": "keep"}]}`,
			`mapping: rule 0: stock lookup "country" entry key "*" conflicts with its "unknown": "keep" fallback; use "mode": "runtime"`,
		},
		{
			"stock star entry cannot have a default fallback",
			`{"mode": "stock", "lookups": {"country": {"entries": {"*": "X"}}}, "rules": [{"from": "a", "to": "b", "lookup": "country", "unknown": "default", "default": "D"}]}`,
			`mapping: rule 0: stock lookup "country" entry key "*" conflicts with its "unknown": "default" fallback; use "mode": "runtime"`,
		},
		{
			"stock ordinary writer cannot sit beside both at keys",
			`{"mode": "stock", "lookups": {"m": {"entries": {"@": "at", "@(0,)": "paren"}}}, "rules": [{"from": "s", "to": "raw"}, {"from": "s", "to": "out", "lookup": "m", "unknown": "drop"}]}`,
			`mapping: stock lookup at source "s" cannot copy the source value beside entry keys "@" and "@(0,)"; use "mode": "runtime"`,
		},
		{
			"stock lookup cannot be dropped",
			`{"mode": "stock", "lookups": {"m": {"entries": {"a": "b"}}}, "rules": [{"from": "s", "to": "out", "lookup": "m", "unknown": "drop"}, {"from": "s", "drop": true}]}`,
			`mapping: rule 1: cannot drop source "s": rule 0 maps it`,
		},
		{
			"stock lookup cannot be a source prefix",
			`{"mode": "stock", "lookups": {"m": {"entries": {"a": "b"}}}, "rules": [{"from": "s", "to": "out", "lookup": "m", "unknown": "drop"}, {"from": "s.x", "to": "other"}]}`,
			`mapping: rule 1: source "s.x" is under rule 0's source "s"; one source path cannot be both a value and an object`,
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

// TestStockLookupChainReuse runs one compiled stock chain on several documents
// and compares tracing with Transform.
func TestStockLookupChainReuse(t *testing.T) {
	table := `{
		"mode": "stock",
		"lookups": {"country": {"entries": {"United States": "US", "France": "FR"}}},
		"rules": [
			{"from": "country", "to": "code", "lookup": "country", "unknown": "drop"}
		]
	}`
	chain := compileTable(t, table)
	for input, want := range map[string]string{
		`{"country":"France"}`:        `{"code":"FR"}`,
		`{"country":"Atlantis"}`:      `{}`,
		`{"country":null}`:            `{}`,
		`{}`:                          `null`,
		`{"country":"United States"}`: `{"code":"US"}`,
	} {
		got, err := chain.Transform(decodeJSON(t, input), nil)
		if err != nil {
			t.Fatalf("Transform(%s): %v", input, err)
		}
		checkValue(t, want, got)
	}
	report, err := chain.Trace(decodeJSON(t, `{"country":"United States"}`), nil)
	if err != nil {
		t.Fatalf("Trace: %v", err)
	}
	checkValue(t, `{"code":"US"}`, report.Output)
	data, err := json.Marshal(report.Coverage)
	if err != nil {
		t.Fatalf("marshal coverage: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("coverage report is empty")
	}
}
