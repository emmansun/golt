package mapping

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/diff"
)

func decodeJSON(t *testing.T, raw string) any {
	t.Helper()
	value, err := golt.Decode([]byte(raw))
	if err != nil {
		t.Fatalf("decoding %s: %v", raw, err)
	}
	return value
}

func compileTable(t *testing.T, table string) *golt.Chainr {
	t.Helper()
	chain, err := ChainJSON([]byte(table))
	if err != nil {
		t.Fatalf("compiling %s: %v", table, err)
	}
	return chain
}

// runMapping compiles table, transforms input and checks the output against
// want. It returns the compiled chain so a test can trace it as well.
func runMapping(t *testing.T, table, input, want string) *golt.Chainr {
	t.Helper()
	chain := compileTable(t, table)
	got, err := chain.Transform(decodeJSON(t, input), nil)
	if err != nil {
		t.Fatalf("transform failed: %v", err)
	}
	checkValue(t, want, got)
	return chain
}

func checkValue(t *testing.T, want string, got any) {
	t.Helper()
	differences := diff.Compare(decodeJSON(t, want), got)
	if len(differences) != 0 {
		encoded, err := json.Marshal(got)
		if err != nil {
			encoded = []byte("<unencodable>")
		}
		t.Errorf("produced %s, want %s: %+v", encoded, want, differences)
	}
}

const documentedTable = `{"rules": [
	{"from": "order.id", "to": "orderId"},
	{"from": "items[].sku", "to": "lines[].code"},
	{"to": "lines[].quantity", "fn": "toInteger", "from": "items[].qty"},
	{"to": "lines[].label", "fn": "concat", "args": [
		{"from": "items[].sku"}, {"value": "-"}, {"from": "items[].unit"}
	]},
	{"to": "currency", "default": "USD"},
	{"from": "order.secret", "drop": true}
]}`

// TestDocumentedExample runs the table from the package documentation.
func TestDocumentedExample(t *testing.T) {
	table := documentedTable
	input := `{
		"order": {"id": "A1", "secret": "hidden"},
		"items": [
			{"sku": "X", "qty": "2", "unit": "kg"},
			{"sku": "Y", "qty": "5", "unit": "box"}
		]
	}`
	want := `{
		"orderId": "A1",
		"lines": [
			{"code": "X", "quantity": 2, "label": "X-kg"},
			{"code": "Y", "quantity": 5, "label": "Y-box"}
		],
		"currency": "USD"
	}`
	chain := runMapping(t, table, input, want)

	// Members the table does not map are not copied to the output.
	runMapping(t, table, `{"order": {"id": "A1", "secret": "hidden"}, "items": [], "currency": "EUR"}`,
		`{"orderId": "A1", "currency": "USD"}`)

	// The compiled chain can serve a second document.
	got, err := chain.Transform(decodeJSON(t, input), nil)
	if err != nil {
		t.Fatalf("second transform failed: %v", err)
	}
	checkValue(t, want, got)
}

// TestCompiledSpecUsesStockOperations: a mapping compiles to a chainr spec of
// the stock operations only, in the order the table needs.
func TestCompiledSpecUsesStockOperations(t *testing.T) {
	tests := []struct {
		name  string
		table string
		want  []string
	}{
		{
			"a copy needs only a shift",
			`{"rules": [{"from": "a", "to": "b"}]}`,
			[]string{"shift"},
		},
		{
			"a copy with a default adds a default step",
			`{"rules": [{"from": "a", "to": "b"}, {"to": "c", "default": 1}]}`,
			[]string{"shift", "default"},
		},
		{
			"a short function rule adds modify",
			`{"rules": [{"from": "a", "to": "b", "fn": "toUpper"}]}`,
			[]string{"shift", "modify-overwrite-beta"},
		},
		{
			"source arguments add a temporary member that a remove step deletes",
			`{"rules": [{"to": "b", "fn": "concat", "args": [{"from": "a"}, {"value": "!"}]}]}`,
			[]string{"shift", "modify-overwrite-beta", "remove"},
		},
		{
			"constant arguments normalize a null shift output with an empty default",
			`{"rules": [{"from": "a", "to": "a"}, {"to": "b", "fn": "concat", "args": [{"value": "x"}]}]}`,
			[]string{"shift", "default", "modify-overwrite-beta"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			spec, err := CompileJSON([]byte(test.table))
			if err != nil {
				t.Fatalf("compiling %s: %v", test.table, err)
			}
			if spec.Len() != len(test.want) {
				t.Fatalf("compiled %d steps, want %d: %v", spec.Len(), len(test.want), spec)
			}
			for index, item := range spec.Items() {
				entry, ok := item.(interface{ Get(string) (any, bool) })
				if !ok {
					t.Fatalf("step %d is %T, want an object", index, item)
				}
				operation, _ := entry.Get("operation")
				if operation != test.want[index] {
					t.Errorf("step %d is %v, want %s", index, operation, test.want[index])
				}
			}
		})
	}
}

// TestCopyArrayAlignment: a [] on the output side follows the matching [] of
// the source, at every depth.
func TestCopyArrayAlignment(t *testing.T) {
	runMapping(t, `{"rules": [{"from": "groups[].members[].name", "to": "teams[].people[].name"}]}`,
		`{"groups": [
			{"members": [{"name": "a"}, {"name": "b"}]},
			{"members": [{"name": "c"}]}
		]}`,
		`{"teams": [
			{"people": [{"name": "a"}, {"name": "b"}]},
			{"people": [{"name": "c"}]}
		]}`)
}

// TestCollectCopy: a source with a [] mapped to a target without one gathers
// every matched value into a list, even when only one value matched.
func TestCollectCopy(t *testing.T) {
	table := `{"rules": [
		{"from": "items[].sku", "to": "codes"},
		{"from": "items[].qty", "to": "quantities"}
	]}`
	runMapping(t, table,
		`{"items": [{"sku": "B", "qty": 1}, {"sku": "A", "qty": 2}, {"sku": "C", "qty": 3}]}`,
		`{"codes": ["B", "A", "C"], "quantities": [1, 2, 3]}`)
	runMapping(t, table,
		`{"items": [{"sku": "only", "qty": 7}]}`,
		`{"codes": ["only"], "quantities": [7]}`)
}

// TestFunctionShorthand: {"fn", "from", "to"} copies the source and converts
// it in place. A missing source leaves no target member behind.
func TestFunctionShorthand(t *testing.T) {
	table := `{"rules": [
		{"from": "count", "to": "count", "fn": "toInteger"},
		{"from": "name", "to": "shout", "fn": "toUpper"},
		{"from": "items[].qty", "to": "lines[].qty", "fn": "toInteger"}
	]}`
	runMapping(t, table,
		`{"count": "42", "name": "abc", "items": [{"qty": "1"}, {"qty": 2}]}`,
		`{"count": 42, "shout": "ABC", "lines": [{"qty": 1}, {"qty": 2}]}`)
	runMapping(t, table,
		`{"name": "abc"}`,
		`{"shout": "ABC"}`)
	// A value the function cannot convert keeps what the copy placed there.
	runMapping(t, table,
		`{"count": "nope", "name": "abc"}`,
		`{"count": "nope", "shout": "ABC"}`)
}

// TestFunctionArguments covers a broadcast argument (no [] on the source, []
// on the target), an aligned argument, and a constant.
func TestFunctionArguments(t *testing.T) {
	table := `{"rules": [
		{"from": "items[].qty", "to": "lines[].qty"},
		{"to": "lines[].label", "fn": "concat", "args": [
			{"from": "currency"}, {"value": "-"}, {"from": "items[].qty"}
		]}
	]}`
	runMapping(t, table,
		`{"currency": "USD", "items": [{"qty": "2"}, {"qty": "5"}]}`,
		`{"lines": [{"qty": "2", "label": "USD-2"}, {"qty": "5", "label": "USD-5"}]}`)
}

// TestFunctionCollectArguments: a source argument with a [] feeding a target
// without one sees a list, whether one value or several matched.
func TestFunctionCollectArguments(t *testing.T) {
	table := `{"rules": [
		{"to": "total", "fn": "intSum", "args": [{"from": "items[].qty"}]},
		{"to": "count", "fn": "size", "args": [{"from": "items[].qty"}]},
		{"to": "codes", "fn": "sort", "args": [{"from": "items[].sku"}]},
		{"to": "first", "fn": "firstElement", "args": [{"from": "items[].qty"}]}
	]}`
	runMapping(t, table,
		`{"items": [{"qty": 3, "sku": "B"}, {"qty": 4, "sku": "A"}]}`,
		`{"total": 7, "count": 2, "codes": ["A", "B"], "first": 3}`)
	runMapping(t, table,
		`{"items": [{"qty": 3, "sku": "B"}]}`,
		`{"total": 3, "count": 1, "codes": ["B"], "first": 3}`)
}

// TestConstantFunctionArgumentsCreateTheTarget: a function rule with no source
// argument is computed by the modify step alone, which creates its target even
// when the shift step matched nothing. Target keys beginning with a modify mode
// prefix are written literally.
func TestConstantFunctionArgumentsCreateTheTarget(t *testing.T) {
	table := `{"rules": [
		{"from": "a", "to": "a"},
		{"to": "_kind", "fn": "concat", "args": [{"value": "x"}, {"value": "-"}, {"value": "y"}]},
		{"to": "meta.tag", "fn": "toUpper", "args": [{"value": "v1"}]},
		{"to": "+num", "fn": "toString", "args": [{"value": 12}]},
		{"to": "~flag", "fn": "toBoolean", "args": [{"value": "true"}]}
	]}`
	constants := `"_kind": "x-y", "meta": {"tag": "V1"}, "+num": "12", "~flag": true`
	runMapping(t, table,
		`{"a": 1}`,
		`{"a": 1, `+constants+`}`)
	runMapping(t, table,
		`{}`,
		`{`+constants+`}`)
}

// TestDefaults: a default fills a missing or null member and leaves a value
// that is present. It may share a leaf with a rule that produces it.
func TestDefaults(t *testing.T) {
	table := `{"rules": [
		{"from": "id", "to": "id"},
		{"from": "note", "to": "note"},
		{"to": "note", "default": "none"},
		{"from": "currency", "to": "currency"},
		{"to": "currency", "default": "USD"},
		{"from": "meta.active", "to": "meta.active"},
		{"to": "meta.active", "default": true},
		{"from": "meta.retries", "to": "meta.retries"},
		{"to": "meta.retries", "default": 3}
	]}`
	runMapping(t, table,
		`{"id": "x", "note": null}`,
		`{"id": "x", "note": "none", "currency": "USD", "meta": {"active": true, "retries": 3}}`)
	runMapping(t, table,
		`{"id": "x", "note": "hello", "currency": "EUR", "meta": {"active": false, "retries": 0}}`,
		`{"id": "x", "note": "hello", "currency": "EUR", "meta": {"active": false, "retries": 0}}`)
	runMapping(t, table,
		`{}`,
		`{"note": "none", "currency": "USD", "meta": {"active": true, "retries": 3}}`)
}

// TestTemporaryKeyAvoidsOutputMembers: a table targeting the compiler's usual
// temporary member name still keeps that member in the output.
func TestTemporaryKeyAvoidsOutputMembers(t *testing.T) {
	runMapping(t, `{"rules": [
		{"from": "a", "to": "_golt_mapping"},
		{"to": "out", "fn": "concat", "args": [{"from": "a"}, {"value": "!"}]}
	]}`,
		`{"a": "v"}`,
		`{"_golt_mapping": "v", "out": "v!"}`)
}

// TestCompileAndChainAcceptDecodedTables: the non-JSON entry points take a
// document decoded by golt.Decode.
func TestCompileAndChainAcceptDecodedTables(t *testing.T) {
	table, err := golt.Decode([]byte(`{"rules": [{"from": "a", "to": "b"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	spec, err := Compile(table)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	if spec == nil || spec.Len() == 0 {
		t.Fatalf("Compile returned %v", spec)
	}
	chain, err := Chain(table)
	if err != nil {
		t.Fatalf("Chain: %v", err)
	}
	got, err := chain.Transform(decodeJSON(t, `{"a": 1}`), nil)
	if err != nil {
		t.Fatalf("transform failed: %v", err)
	}
	checkValue(t, `{"b": 1}`, got)

	_, err = CompileJSON([]byte(`{"rules":`))
	if err == nil || !strings.Contains(err.Error(), "mapping: decoding table:") {
		t.Errorf("CompileJSON on malformed JSON returned %v, want a decoding error", err)
	}
}

// TestMappingTrace: tracing a compiled mapping reports the steps, the input
// leaves nothing claimed, the rules nothing exercised, and the writes.
func TestMappingTrace(t *testing.T) {
	table := `{"rules": [
		{"from": "order.id", "to": "orderId"},
		{"from": "order.secret", "drop": true},
		{"from": "items[].sku", "to": "lines[].code"},
		{"to": "lines[].quantity", "fn": "toInteger", "from": "items[].qty"},
		{"to": "currency", "default": "USD"}
	]}`
	chain := compileTable(t, table)
	inputJSON := `{"order": {"id": "A1", "secret": "s", "note": "extra"}, "items": [{"sku": "X", "qty": "2"}]}`
	input := decodeJSON(t, inputJSON)
	report, err := chain.Trace(input, nil)
	if err != nil {
		t.Fatalf("Trace failed: %v", err)
	}

	checkValue(t, `{"orderId": "A1", "lines": [{"code": "X", "quantity": 2}], "currency": "USD"}`, report.Output)
	checkValue(t, inputJSON, report.Input)

	// The trace runs on a copy, so the caller's document is unchanged.
	checkValue(t, inputJSON, input)

	wantOperations := []string{"shift", "modify-overwrite-beta", "default"}
	if len(report.Steps) != len(wantOperations) {
		t.Fatalf("got %d steps, want %d", len(report.Steps), len(wantOperations))
	}
	for index, operation := range wantOperations {
		if report.Steps[index].Operation != operation {
			t.Errorf("step %d is %q, want %q", index, report.Steps[index].Operation, operation)
		}
	}

	if report.Coverage.UnmatchedInput == nil {
		t.Error("UnmatchedInput is nil for a shift-first chain")
	}
	if len(report.Coverage.UnmatchedInput) != 1 || report.Coverage.UnmatchedInput[0] != "$.order.note" {
		t.Errorf("UnmatchedInput is %v, want [$.order.note]", report.Coverage.UnmatchedInput)
	}
	if unused := report.Coverage.UnusedRules(); len(unused) != 0 {
		t.Errorf("UnusedRules is %v, want none", unused)
	}

	foundDrop := false
	for _, rule := range report.Coverage.Rules {
		if rule.Operation == "shift" && rule.Rule == "$.order.secret" {
			foundDrop = true
			if rule.Matches != 1 || rule.Writes != 0 {
				t.Errorf("the drop rule reports %d matches and %d writes, want 1 and 0", rule.Matches, rule.Writes)
			}
		}
	}
	if !foundDrop {
		t.Errorf("Coverage.Rules has no shift rule $.order.secret: %+v", report.Coverage.Rules)
	}

	foundWrite := false
	for _, write := range report.Steps[0].Writes {
		if write.Rule == "$.order.id" {
			foundWrite = true
			if write.From != "$.order.id" || write.To != "$.orderId" {
				t.Errorf("write is %+v, want from $.order.id to $.orderId", write)
			}
		}
	}
	if !foundWrite {
		t.Errorf("the shift step reports no write of $.order.id: %+v", report.Steps[0].Writes)
	}

	// A smaller input leaves the rules for the missing paths unused.
	short := decodeJSON(t, `{"order": {"id": "A1"}, "items": [{"qty": "2"}]}`)
	shortReport, err := chain.Trace(short, nil)
	if err != nil {
		t.Fatalf("Trace failed: %v", err)
	}
	unused := shortReport.Coverage.UnusedRules()
	if len(unused) != 2 || unused[0].Rule != "$.order.secret" || unused[1].Rule != "$.items.*.sku" {
		t.Errorf("UnusedRules is %+v, want $.order.secret and $.items.*.sku", unused)
	}
	if len(shortReport.Coverage.UnmatchedInput) != 0 {
		t.Errorf("UnmatchedInput is %v, want none", shortReport.Coverage.UnmatchedInput)
	}
}

// TestRejectedTables covers every table, rule and path shape the compiler
// refuses before any document arrives.
func TestRejectedTables(t *testing.T) {
	tests := []struct {
		name  string
		table string
		want  string
	}{
		{"table is not an object", `[]`, `mapping: mapping table must be a JSON object with a "rules" array, got an array`},
		{"table needs rules", `{}`, `mapping: mapping table needs a "rules" member`},
		{"table rejects extra fields", `{"rules": [{"from": "a", "to": "b"}], "x": 1}`, `mapping: mapping table: unexpected field "x"`},
		{"rules must be an array", `{"rules": {}}`, `mapping: mapping table "rules" must be an array, got an object`},
		{"rules must not be empty", `{"rules": []}`, `mapping: mapping table "rules" must not be empty`},
		{"a rule is an object", `{"rules": [1]}`, `mapping: rule 0: expected an object, got a number`},
		{"an unknown rule shape", `{"rules": [{"from": "a"}]}`, `mapping: rule 0: expected {"from", "to"}, {"from", "to", "lookup", ...}, {"to", "fn", ...}, {"to", "default"} or {"from", "drop": true}`},
		{"drop must be true", `{"rules": [{"from": "a", "drop": false}]}`, `mapping: rule 0: "drop" must be true`},
		{"drop needs from", `{"rules": [{"drop": true}]}`, `mapping: rule 0: a drop rule needs "from"`},
		{"drop rejects extra fields", `{"rules": [{"from": "a", "drop": true, "to": "b"}]}`, `mapping: rule 0: unexpected field "to"`},
		{"default needs to", `{"rules": [{"default": 1}]}`, `mapping: rule 0: a default rule needs "to"`},
		{"default target may not have []", `{"rules": [{"from": "x", "to": "y"}, {"to": "a[]", "default": 1}]}`, `mapping: rule 1: default target "a[]" may not contain []`},
		{"default value is a scalar", `{"rules": [{"from": "x", "to": "y"}, {"to": "a", "default": {"n": 1}}]}`, `mapping: rule 1: "default" must be a string, number or boolean, got an object`},
		{"function needs to", `{"rules": [{"fn": "toUpper", "from": "a"}]}`, `mapping: rule 0: a function rule needs "to"`},
		{"function name is a string", `{"rules": [{"to": "b", "fn": 1, "from": "a"}]}`, `mapping: rule 0: "fn" must be a string`},
		{"function name has a valid shape", `{"rules": [{"to": "b", "fn": "to Upper", "from": "a"}]}`, `mapping: rule 0: "to Upper" is not a valid function name`},
		{"function must exist", `{"rules": [{"to": "b", "fn": "nope", "from": "a"}]}`, `mapping: rule 0: unknown function "nope"`},
		{"function needs one of from and args", `{"rules": [{"to": "b", "fn": "toUpper", "from": "a", "args": [{"value": "x"}]}]}`, `mapping: rule 0: a function rule needs exactly one of "from" and "args"`},
		{"function needs from or args", `{"rules": [{"to": "b", "fn": "toUpper"}]}`, `mapping: rule 0: a function rule needs exactly one of "from" and "args"`},
		{"args must be an array", `{"rules": [{"to": "b", "fn": "concat", "args": "x"}]}`, `mapping: rule 0: "args" must be an array`},
		{"args must not be empty", `{"rules": [{"to": "b", "fn": "concat", "args": []}]}`, `mapping: rule 0: "args" must not be empty`},
		{"an argument is an object", `{"rules": [{"to": "b", "fn": "concat", "args": [1]}]}`, `mapping: rule 0: argument 0: expected an object, got a number`},
		{"an argument needs one of from and value", `{"rules": [{"to": "b", "fn": "concat", "args": [{"from": "a", "value": "x"}]}]}`, `mapping: rule 0: argument 0: needs exactly one of "from" and "value"`},
		{"an argument rejects extra fields", `{"rules": [{"to": "b", "fn": "concat", "args": [{"value": "x", "x": 1}]}]}`, `mapping: rule 0: argument 0: unexpected field "x"`},
		{"an argument value is a scalar", `{"rules": [{"to": "b", "fn": "concat", "args": [{"value": {"a": 1}}]}]}`, `mapping: rule 0: argument 0: "value" must be a string, number, boolean or null, got an object`},
		{"copy wildcard counts match", `{"rules": [{"from": "a[].b[]", "to": "c[]"}]}`, `mapping: rule 0: target "c[]" has 1 [] but source "a[].b[]" has 2; a copy needs none or the same number`},
		{"function shorthand wildcard counts match", `{"rules": [{"from": "a[].b[]", "to": "c[]", "fn": "toInteger"}]}`, `mapping: rule 0: target "c[]" has 1 [] but source "a[].b[]" has 2; a copy needs none or the same number`},
		{"argument wildcards must be comparable", `{"rules": [{"to": "a[].b", "fn": "concat", "args": [{"from": "c[].d[]"}]}]}`, `mapping: rule 0: argument 0: source "c[].d[]" has 2 [] and target has 1; they must match, or one side must have none`},
		{"wildcard target needs an aligned source argument", `{"rules": [{"to": "a[]", "fn": "concat", "args": [{"value": "x"}, {"from": "b"}]}]}`, `mapping: rule 0: target "a[]" has array wildcards, so at least one argument must read a source path with the same number of wildcards`},
		{"a path is a string", `{"rules": [{"from": 1, "to": "b"}]}`, `mapping: rule 0: from must be a string path, got a number`},
		{"a path is not empty", `{"rules": [{"from": "", "to": "b"}]}`, `mapping: rule 0: from must not be empty`},
		{"a path has no empty segment", `{"rules": [{"from": "a..b", "to": "c"}]}`, `mapping: rule 0: from "a..b" has an empty segment`},
		{"a wildcard needs a key before it", `{"rules": [{"from": "a.[].b", "to": "c"}]}`, `mapping: rule 0: from "a.[].b" must name a key before []`},
		{"a path starts with a key", `{"rules": [{"from": "[].a", "to": "c"}]}`, `mapping: rule 0: from "[].a" must name a key before []`},
		{"a literal rejects reserved characters", `{"rules": [{"from": "a.b*c", "to": "d"}]}`, `mapping: rule 0: from "a.b*c" segment "b*c" contains a reserved character`},
		{"a literal rejects whitespace", `{"rules": [{"from": "a.b c", "to": "d"}]}`, `mapping: rule 0: from "a.b c" segment "b c" contains whitespace`},
		{"a table must produce something", `{"rules": [{"to": "a", "default": 1}, {"from": "b", "drop": true}]}`, `mapping: the table needs at least one rule that maps the input to an output: a copy, a lookup, a function with "from", or a function with a source argument`},
		{"source cannot be a value and an object", `{"rules": [{"from": "a", "to": "x"}, {"from": "a.b", "to": "y"}]}`, `mapping: rule 1: source "a.b" is under rule 0's source "a"; one source path cannot be both a value and an object`},
		{"source cannot have a leaf under it", `{"rules": [{"from": "a.b", "to": "x"}, {"from": "a", "to": "y"}]}`, `mapping: rule 1: source "a" is a prefix of rule 0's source "a.b"`},
		{"a dropped source cannot be mapped", `{"rules": [{"from": "a", "drop": true}, {"from": "a", "to": "x"}]}`, `mapping: rule 1: source "a" is dropped by rule 0`},
		{"a mapped source cannot be dropped", `{"rules": [{"from": "a", "to": "x"}, {"from": "a", "drop": true}]}`, `mapping: rule 1: cannot drop source "a": rule 0 maps it`},
		{"a source can only be dropped once", `{"rules": [{"from": "z", "to": "z"}, {"from": "a", "drop": true}, {"from": "a", "drop": true}]}`, `mapping: rule 2: source "a" is already dropped by rule 1`},
		{"a source prefix cannot be dropped", `{"rules": [{"from": "z", "to": "z"}, {"from": "a.b", "drop": true}, {"from": "a", "drop": true}]}`, `mapping: rule 2: source "a" is a prefix of rule 1's source "a.b"`},
		{"a dropped source cannot be a prefix of another", `{"rules": [{"from": "z", "to": "z"}, {"from": "a", "drop": true}, {"from": "a.b", "drop": true}]}`, `mapping: rule 2: source "a.b" is under rule 1's source "a"; one source path cannot be both a value and an object`},
		{"a target can only be written once", `{"rules": [{"from": "a", "to": "x"}, {"from": "b", "to": "x"}]}`, `mapping: rule 1: target "x" is already written by rule 0`},
		{"a target can only have one default", `{"rules": [{"from": "a", "to": "x"}, {"to": "x", "default": 1}, {"to": "x", "default": 2}]}`, `mapping: rule 2: target "x" already has a default from rule 1`},
		{"a target cannot be a value and an object", `{"rules": [{"from": "a", "to": "x"}, {"from": "b", "to": "x.y"}]}`, `mapping: rule 1: target "x.y" is under rule 0's target "x"; a target cannot be both a value and an object`},
		{"a target cannot have a leaf under it", `{"rules": [{"from": "a", "to": "x.y"}, {"from": "b", "to": "x"}]}`, `mapping: rule 1: target "x" is a prefix of rule 0's target "x.y"`},
		{"a target cannot mix an object member beside []", `{"rules": [{"from": "a[].b", "to": "lines[].code"}, {"from": "c", "to": "lines.tag"}]}`, `mapping: rule 1: target "lines.tag" uses object member "tag" where another rule targets []`},
		{"a target cannot use [] beside an object member", `{"rules": [{"from": "c", "to": "lines.tag"}, {"from": "a[].b", "to": "lines[].code"}]}`, `mapping: rule 1: target "lines[].code" uses [] where another rule targets object member "tag"`},
		{"a default cannot be under a produced target", `{"rules": [{"from": "a", "to": "x"}, {"to": "x.y", "default": 1}]}`, `mapping: rule 1: target "x.y" is under rule 0's target "x"; a target cannot be both a value and an object`},
		{"a default cannot be a prefix of another target", `{"rules": [{"to": "x.y", "default": 1}, {"to": "x", "default": 2}, {"from": "a", "to": "x"}]}`, `mapping: rule 1: target "x" is a prefix of rule 0's target "x.y"`},
		{"a default cannot use an object member beside []", `{"rules": [{"from": "a[].b", "to": "lines[].code"}, {"to": "lines.tag", "default": 1}]}`, `mapping: rule 1: target "lines.tag" uses object member "tag" where another rule targets []`},
		{"a string constant cannot contain a single quote", `{"rules": [{"from": "a", "to": "x"}, {"to": "y", "fn": "concat", "args": [{"value": "it's"}, {"from": "a"}]}]}`, `mapping: rule 1: argument 0: a string constant may not contain a single quote: "it's"`},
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
