package mapping

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestTemplateExpansion expands one template twice with different arguments.
// Parameters may appear in paths, constant strings and defaults, and the
// expanded rules behave like rules written directly.
func TestTemplateExpansion(t *testing.T) {
	table := `{
		"templates": {
			"party": {
				"params": ["source", "label"],
				"rules": [
					{"from": "{source}.id", "to": "parties.{label}.id"},
					{"to": "parties.{label}.name", "fn": "concat", "args": [
						{"value": "{label}"}, {"value": ":"}, {"from": "{source}.id"}
					]},
					{"to": "parties.{label}.role", "fn": "toUpper", "from": "{source}.role"},
					{"to": "parties.{label}.tag", "default": "{label}-tag"}
				]
			}
		},
		"rules": [
			{"from": "order.id", "to": "orderId"},
			{"expand": "party", "with": {"source": "shipper", "label": "shipper"}},
			{"expand": "party", "with": {"source": "consignee", "label": "consignee"}}
		]
	}`
	runMapping(t, table,
		`{
			"order": {"id": "A1"},
			"shipper": {"id": "S1", "role": "seller"},
			"consignee": {}
		}`,
		`{
			"orderId": "A1",
			"parties": {
				"shipper": {"id": "S1", "name": "shipper:S1", "role": "SELLER", "tag": "shipper-tag"},
				"consignee": {"tag": "consignee-tag"}
			}
		}`)
}

// TestTemplateExpansionMatchesWrittenRules: expanding a template produces the
// same spec as writing the substituted rules in the same positions.
func TestTemplateExpansionMatchesWrittenRules(t *testing.T) {
	withTemplate := `{
		"templates": {
			"line": {
				"params": ["source", "target", "prefix"],
				"rules": [
					{"from": "{source}.sku", "to": "{target}.code"},
					{"to": "{target}.label", "fn": "concat", "args": [
						{"value": "{prefix}"}, {"value": "-"}, {"from": "{source}.sku"}
					]},
					{"to": "{target}.note", "default": "{prefix}"},
					{"from": "{source}.secret", "drop": true}
				]
			}
		},
		"rules": [
			{"from": "order.id", "to": "orderId"},
			{"expand": "line", "with": {"source": "main", "target": "primary", "prefix": "P"}},
			{"expand": "line", "with": {"source": "backup", "target": "secondary", "prefix": "S"}}
		]
	}`
	written := `{"rules": [
		{"from": "order.id", "to": "orderId"},
		{"from": "main.sku", "to": "primary.code"},
		{"to": "primary.label", "fn": "concat", "args": [
			{"value": "P"}, {"value": "-"}, {"from": "main.sku"}
		]},
		{"to": "primary.note", "default": "P"},
		{"from": "main.secret", "drop": true},
		{"from": "backup.sku", "to": "secondary.code"},
		{"to": "secondary.label", "fn": "concat", "args": [
			{"value": "S"}, {"value": "-"}, {"from": "backup.sku"}
		]},
		{"to": "secondary.note", "default": "S"},
		{"from": "backup.secret", "drop": true}
	]}`
	expandedSpec, err := CompileJSON([]byte(withTemplate))
	if err != nil {
		t.Fatalf("compiling expanded table: %v", err)
	}
	writtenSpec, err := CompileJSON([]byte(written))
	if err != nil {
		t.Fatalf("compiling written table: %v", err)
	}
	expandedText, err := json.Marshal(expandedSpec)
	if err != nil {
		t.Fatal(err)
	}
	writtenText, err := json.Marshal(writtenSpec)
	if err != nil {
		t.Fatal(err)
	}
	if string(expandedText) != string(writtenText) {
		t.Errorf("expanded spec\n  %s\nwant\n  %s", expandedText, writtenText)
	}
	runMapping(t, withTemplate,
		`{"order": {"id": "A1"}, "main": {"sku": "X", "secret": "s"}, "backup": {"sku": "Y"}}`,
		`{"orderId": "A1", "primary": {"code": "X", "label": "P-X", "note": "P"}, "secondary": {"code": "Y", "label": "S-Y", "note": "S"}}`)
}

// TestTemplateArgumentValueIsLiteral: a parameter value is substituted once,
// so braces in the value are written literally and never expanded again.
func TestTemplateArgumentValueIsLiteral(t *testing.T) {
	table := `{
		"templates": {
			"tag": {
				"params": ["text"],
				"rules": [{"to": "label", "default": "{text}"}]
			}
		},
		"rules": [
			{"from": "id", "to": "id"},
			{"expand": "tag", "with": {"text": "{other}"}}
		]
	}`
	runMapping(t, table, `{"id": 1}`, `{"id": 1, "label": "{other}"}`)
}

// TestTemplateWithoutParams: a template without parameters can be expanded
// without "with", or with an empty object.
func TestTemplateWithoutParams(t *testing.T) {
	table := `{
		"templates": {
			"copy": {"rules": [{"from": "a", "to": "b"}]}
		},
		"rules": [
			{"expand": "copy"},
			{"expand": "copy", "with": {}}
		]
	}`
	_, err := ChainJSON([]byte(table))
	if err == nil {
		t.Fatal("expanding a template twice to the same target succeeded")
	}
	if !strings.Contains(err.Error(), `target "b" is already written`) {
		t.Errorf("duplicate target error is %v", err)
	}
	single := `{
		"templates": {
			"copy": {"rules": [{"from": "a", "to": "b"}]}
		},
		"rules": [{"expand": "copy", "with": {}}]
	}`
	runMapping(t, single, `{"a": 1}`, `{"b": 1}`)
	withoutWith := `{
		"templates": {
			"copy": {"rules": [{"from": "a", "to": "b"}]}
		},
		"rules": [{"expand": "copy"}]
	}`
	runMapping(t, withoutWith, `{"a": 1}`, `{"b": 1}`)
}

// TestTemplateLookupInStockMode: a lookup rule inside a template counts as a
// lookup table use and follows the table's stock restrictions after expansion.
func TestTemplateLookupInStockMode(t *testing.T) {
	table := `{
		"mode": "stock",
		"templates": {
			"code": {
				"params": ["source", "target"],
				"rules": [
					{"from": "{source}", "to": "{target}", "lookup": "status", "unknown": "default", "default": "?"}
				]
			}
		},
		"lookups": {
			"status": {"entries": {"new": "N", "closed": "C"}}
		},
		"rules": [
			{"expand": "code", "with": {"source": "a", "target": "aCode"}},
			{"expand": "code", "with": {"source": "b", "target": "bCode"}}
		]
	}`
	runMapping(t, table, `{"a": "new", "b": "other"}`, `{"aCode": "N", "bCode": "?"}`)

	rejected := `{
		"mode": "stock",
		"templates": {
			"code": {
				"params": ["source", "target"],
				"rules": [
					{"from": "{source}", "to": "{target}", "lookup": "status", "unknown": "drop"}
				]
			}
		},
		"lookups": {
			"status": {"entries": {"new": "N"}, "normalize": ["lower"]}
		},
		"rules": [
			{"expand": "code", "with": {"source": "a", "target": "aCode"}}
		]
	}`
	_, err := ChainJSON([]byte(rejected))
	if err == nil || err.Error() != `mapping: rule 0: stock lookup "status" cannot normalize the input; use "mode": "runtime"` {
		t.Errorf("stock lookup with normalize in a template returned %v", err)
	}
}

// TestRejectedTemplates covers the template definitions and expand rules the
// compiler refuses before any document arrives.
func TestRejectedTemplates(t *testing.T) {
	tests := []struct {
		name  string
		table string
		want  string
	}{
		{
			"templates must be an object",
			`{"templates": [], "rules": [{"from": "a", "to": "b"}]}`,
			`mapping: mapping table "templates" must be an object, got an array`,
		},
		{
			"template name must be an identifier",
			`{"templates": {"bad-name": {"rules": [{"from": "a", "to": "b"}]}}, "rules": [{"expand": "bad-name"}]}`,
			`mapping: template name "bad-name" is not a valid identifier`,
		},
		{
			"template definition must be an object",
			`{"templates": {"x": "y"}, "rules": [{"expand": "x"}]}`,
			`mapping: template "x": expected an object, got a string`,
		},
		{
			"template definition rejects extra fields",
			`{"templates": {"x": {"rules": [{"from": "a", "to": "b"}], "x": 1}}, "rules": [{"expand": "x"}]}`,
			`mapping: template "x": unexpected field "x"`,
		},
		{
			"template params must be an array",
			`{"templates": {"x": {"params": "a", "rules": [{"from": "a", "to": "b"}]}}, "rules": [{"expand": "x"}]}`,
			`mapping: template "x": "params" must be an array, got a string`,
		},
		{
			"template param must be a string",
			`{"templates": {"x": {"params": [1], "rules": [{"from": "a", "to": "b"}]}}, "rules": [{"expand": "x"}]}`,
			`mapping: template "x": parameter 0 must be a string, got a number`,
		},
		{
			"template param must be an identifier",
			`{"templates": {"x": {"params": ["bad-name"], "rules": [{"from": "a", "to": "b"}]}}, "rules": [{"expand": "x"}]}`,
			`mapping: template "x": parameter "bad-name" is not a valid identifier`,
		},
		{
			"template param cannot repeat",
			`{"templates": {"x": {"params": ["a", "a"], "rules": [{"from": "{a}", "to": "b"}]}}, "rules": [{"expand": "x", "with": {"a": "v"}}]}`,
			`mapping: template "x": parameter "a" is declared twice`,
		},
		{
			"template needs rules",
			`{"templates": {"x": {}}, "rules": [{"expand": "x"}]}`,
			`mapping: template "x": needs a "rules" array`,
		},
		{
			"template rules must be an array",
			`{"templates": {"x": {"rules": {}}}, "rules": [{"expand": "x"}]}`,
			`mapping: template "x": "rules" must be an array, got an object`,
		},
		{
			"template rules must not be empty",
			`{"templates": {"x": {"rules": []}}, "rules": [{"expand": "x"}]}`,
			`mapping: template "x": "rules" must not be empty`,
		},
		{
			"template rule must be an object",
			`{"templates": {"x": {"rules": [1]}}, "rules": [{"expand": "x"}]}`,
			`mapping: template "x": rule 0: expected an object, got a number`,
		},
		{
			"template rule cannot expand another template",
			`{"templates": {"a": {"rules": [{"from": "a", "to": "b"}]}, "x": {"rules": [{"expand": "a"}]}}, "rules": [{"expand": "x"}]}`,
			`mapping: template "x": rule 0: a template rule cannot use "expand"`,
		},
		{
			"placeholder must name a declared parameter",
			`{"templates": {"x": {"params": ["a"], "rules": [{"from": "{b}", "to": "y"}]}}, "rules": [{"expand": "x", "with": {"a": "v"}}]}`,
			`mapping: template "x": rule 0: placeholder {b} does not name a declared parameter`,
		},
		{
			"placeholder must be closed",
			`{"templates": {"x": {"params": ["a"], "rules": [{"from": "a{b", "to": "y"}]}}, "rules": [{"expand": "x", "with": {"a": "v"}}]}`,
			`mapping: template "x": rule 0: unterminated "{" in "a{b"`,
		},
		{
			"stray closing brace",
			`{"templates": {"x": {"rules": [{"from": "a", "to": "b}"}]}}, "rules": [{"expand": "x"}]}`,
			`mapping: template "x": rule 0: unexpected "}" in "b}"`,
		},
		{
			"declared parameter must be used",
			`{"templates": {"x": {"params": ["a"], "rules": [{"from": "a", "to": "b"}]}}, "rules": [{"expand": "x", "with": {"a": "v"}}]}`,
			`mapping: template "x": parameter "a" is not used by any rule`,
		},
		{
			"template must be used",
			`{"templates": {"x": {"rules": [{"from": "a", "to": "b"}]}}, "rules": [{"from": "a", "to": "b"}]}`,
			`mapping: template "x" is not used by any expand rule`,
		},
		{
			"expand must name a template",
			`{"templates": {"x": {"rules": [{"from": "a", "to": "b"}]}}, "rules": [{"expand": 1}]}`,
			`mapping: rule 0: "expand" must be a non-empty template name`,
		},
		{
			"expand name must not be empty",
			`{"templates": {"x": {"rules": [{"from": "a", "to": "b"}]}}, "rules": [{"expand": ""}]}`,
			`mapping: rule 0: "expand" must be a non-empty template name`,
		},
		{
			"expand must name a known template",
			`{"templates": {"x": {"rules": [{"from": "a", "to": "b"}]}}, "rules": [{"expand": "y"}]}`,
			`mapping: rule 0: unknown template "y"`,
		},
		{
			"expand rejects extra fields",
			`{"templates": {"x": {"rules": [{"from": "a", "to": "b"}]}}, "rules": [{"expand": "x", "to": "c"}]}`,
			`mapping: rule 0: unexpected field "to"`,
		},
		{
			"expand with must be an object",
			`{"templates": {"x": {"params": ["a"], "rules": [{"from": "{a}", "to": "b"}]}}, "rules": [{"expand": "x", "with": "v"}]}`,
			`mapping: rule 0: expand "x": "with" must be an object, got a string`,
		},
		{
			"expand rejects an undeclared parameter",
			`{"templates": {"x": {"params": ["a"], "rules": [{"from": "{a}", "to": "b"}]}}, "rules": [{"expand": "x", "with": {"a": "v", "b": "w"}}]}`,
			`mapping: rule 0: expand "x": template has no parameter "b"`,
		},
		{
			"expand needs every parameter",
			`{"templates": {"x": {"params": ["a"], "rules": [{"from": "{a}", "to": "b"}]}}, "rules": [{"expand": "x"}]}`,
			`mapping: rule 0: expand "x": missing parameter "a"`,
		},
		{
			"expand parameter value must be a string",
			`{"templates": {"x": {"params": ["a"], "rules": [{"from": "{a}", "to": "b"}]}}, "rules": [{"expand": "x", "with": {"a": 1}}]}`,
			`mapping: rule 0: expand "x": parameter "a" must be a string, got a number`,
		},
		{
			"expanded rule goes through path validation",
			`{"templates": {"x": {"params": ["p"], "rules": [{"from": "{p}", "to": "b"}]}}, "rules": [{"expand": "x", "with": {"p": "a b"}}]}`,
			`mapping: rule 0: from "a b" segment "a b" contains whitespace`,
		},
		{
			"expanded rules share target checks",
			`{"templates": {"x": {"params": ["p"], "rules": [{"from": "{p}", "to": "b"}]}}, "rules": [{"expand": "x", "with": {"p": "a"}}, {"expand": "x", "with": {"p": "c"}}]}`,
			`mapping: rule 1: target "b" is already written by rule 0`,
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
