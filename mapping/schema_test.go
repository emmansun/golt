package mapping

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// loadMappingTableSchema reads the shipped editor schema and wraps it in the
// test validator. A schema that cannot be read or is not draft-07 fails here
// rather than silently turning every validation test into a no-op.
func loadMappingTableSchema(t *testing.T) *schemaValidator {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("..", "schema", "mapping-table.schema.json"))
	if err != nil {
		t.Fatalf("read mapping table schema: %v", err)
	}
	root, err := decodeSchemaDocument(string(body))
	if err != nil {
		t.Fatalf("decode mapping table schema: %v", err)
	}
	object, ok := root.(map[string]any)
	if !ok {
		t.Fatalf("mapping table schema root is %T, want an object", root)
	}
	const draft07 = "http://json-schema.org/draft-07/schema#"
	if object["$schema"] != draft07 {
		t.Fatalf("mapping table schema declares %v, want %s", object["$schema"], draft07)
	}
	validator, err := newSchemaValidator(root)
	if err != nil {
		t.Fatalf("mapping table schema: %v", err)
	}
	return validator
}

func TestMappingTableSchemaAcceptsTables(t *testing.T) {
	validator := loadMappingTableSchema(t)
	cases := []struct {
		name  string
		table string
	}{
		{
			name: "documented rules",
			table: `{"rules": [
				{"from": "order.id", "to": "orderId"},
				{"from": "items[].sku", "to": "lines[].code"},
				{"to": "lines[].quantity", "fn": "toInteger", "from": "items[].qty"},
				{"to": "lines[].label", "fn": "concat", "args": [
					{"from": "items[].sku"}, {"value": "-"}, {"from": "items[].unit"}
				]},
				{"to": "currency", "default": "USD"},
				{"from": "order.secret", "drop": true}
			]}`,
		},
		{
			name: "runtime lookups with reverse and normalize",
			table: `{
				"title": "country names",
				"description": "origin and origin name",
				"intent": "document lookup modes",
				"mode": "runtime",
				"lookups": {
					"country": {"entries": {"US": "United States", "FR": "France"}},
					"countryCode": {"reverseOf": "country"},
					"trimmed": {"entries": {"a": "A"}, "normalize": ["trim", "lower"]}
				},
				"rules": [
					{"from": "origin", "to": "originName", "lookup": "country", "unknown": "keep"},
					{"from": "originName", "to": "originCode", "lookup": "countryCode", "unknown": "drop"},
					{"from": "x", "to": "y", "lookup": "trimmed", "unknown": "default", "default": "other"}
				]
			}`,
		},
		{
			name: "stock dedupe and scalar types",
			table: `{
				"mode": "stock",
				"dedupe": true,
				"lookups": {"region": {"entries": {"EU": "Europe", "AP": "Asia"}}},
				"rules": [
					{"from": "a", "to": "aName", "lookup": "region", "unknown": "drop"},
					{"from": "b", "to": "bName", "lookup": "region", "unknown": "drop"}
				]
			}`,
		},
		{
			name: "metadata only strings",
			table: `{
				"title": "order shape",
				"description": "renames the order id",
				"intent": "show metadata",
				"rules": [{"from": "order.id", "to": "orderId"}]
			}`,
		},
		{
			name: "templates with placeholders",
			table: `{
				"templates": {
					"party": {
						"params": ["source", "label"],
						"rules": [
							{"from": "{source}.id", "to": "parties.{label}.id"},
							{"to": "parties.{label}.name", "fn": "concat", "args": [
								{"value": "{label}"}, {"value": ":"}, {"from": "{source}.id"}
							]}
						]
					}
				},
				"rules": [
					{"expand": "party", "with": {"source": "shipper", "label": "shipper"}},
					{"expand": "party", "with": {"source": "consignee", "label": "consignee"}}
				]
			}`,
		},
		{
			name: "template placeholder that completes a wildcard",
			table: `{
				"templates": {
					"each": {
						"params": ["wild", "field"],
						"rules": [{"from": "items[{wild}].{field}", "to": "out[].{field}"}]
					}
				},
				"rules": [{"expand": "each", "with": {"wild": "", "field": "sku"}}]
			}`,
		},
		{
			name: "template without parameters",
			table: `{
				"templates": {"rename": {"rules": [{"from": "a", "to": "b"}]}},
				"rules": [{"expand": "rename"}]
			}`,
		},
		{
			name: "template lookup with placeholder policy and default",
			table: `{
				"lookups": {"m": {"entries": {"a": "b"}}},
				"templates": {
					"t": {
						"params": ["policy", "fallback"],
						"rules": [
							{"from": "x", "to": "y", "lookup": "m", "unknown": "{policy}", "default": "{fallback}"}
						]
					}
				},
				"rules": [{"expand": "t", "with": {"policy": "default", "fallback": "v"}}]
			}`,
		},
		{
			name: "path characters and nested wildcards",
			table: `{"rules": [
				{"from": "café-id:1/x", "to": "café-id:1/x"},
				{"from": "a[][].b", "to": "a[][].b"}
			]}`,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			document, err := decodeSchemaDocument(test.table)
			if err != nil {
				t.Fatalf("decode table: %v", err)
			}
			if err := validator.validate(document); err != nil {
				t.Fatalf("schema rejects valid table: %v", err)
			}
			if _, err := ChainJSON([]byte(test.table)); err != nil {
				t.Fatalf("compiler rejects the table: %v", err)
			}
		})
	}
}

func TestMappingTableSchemaAcceptsStockCases(t *testing.T) {
	validator := loadMappingTableSchema(t)
	body, err := os.ReadFile(filepath.Join("testdata", "stock_cases.json"))
	if err != nil {
		t.Fatalf("read stock cases: %v", err)
	}
	var cases []struct {
		ID    string          `json:"id"`
		Table json.RawMessage `json:"table"`
	}
	if err := json.Unmarshal(body, &cases); err != nil {
		t.Fatalf("decode stock cases: %v", err)
	}
	if len(cases) == 0 {
		t.Fatal("stock cases file is empty")
	}
	for _, stockCase := range cases {
		t.Run(stockCase.ID, func(t *testing.T) {
			document, err := decodeSchemaDocument(string(stockCase.Table))
			if err != nil {
				t.Fatalf("decode table: %v", err)
			}
			if err := validator.validate(document); err != nil {
				t.Fatalf("schema rejects valid table: %v", err)
			}
			if _, err := ChainJSON(stockCase.Table); err != nil {
				t.Fatalf("compiler rejects the table: %v", err)
			}
		})
	}
}

// TestMappingTableSchemaRejectsInvalidTables pairs every rejected table with
// the compiler's verdict. A case in this list must be refused by both, so a
// schema edit can neither accept a shape the compiler refuses nor reject a
// template string the compiler accepts.
func TestMappingTableSchemaRejectsInvalidTables(t *testing.T) {
	validator := loadMappingTableSchema(t)
	cases := []struct {
		name  string
		table string
	}{
		{"unknown top-level member", `{"rules": [{"from": "a", "to": "b"}], "comment": "x"}`},
		{"missing rules", `{}`},
		{"empty rules", `{"rules": []}`},
		{"rules not an array", `{"rules": {}}`},
		{"rule not an object", `{"rules": ["x"]}`},
		{"copy extra field", `{"rules": [{"from": "a", "to": "b", "note": "x"}]}`},
		{"copy missing target", `{"rules": [{"from": "a"}]}`},
		{"invalid mode", `{"mode": "compile", "rules": [{"from": "a", "to": "b"}]}`},
		{"dedupe without mode", `{"dedupe": true, "rules": [{"from": "a", "to": "b"}]}`},
		{"dedupe with runtime mode", `{"mode": "runtime", "dedupe": false, "rules": [{"from": "a", "to": "b"}]}`},
		{"dedupe not boolean", `{"mode": "stock", "dedupe": "yes", "rules": [{"from": "a", "to": "b"}]}`},
		{"drop false", `{"rules": [{"from": "a", "drop": false}]}`},
		{"drop with target", `{"rules": [{"from": "a", "to": "b", "drop": true}]}`},
		{"default null", `{"rules": [{"from": "x", "to": "a"}, {"to": "b", "default": null}]}`},
		{"default target wildcard", `{"rules": [{"to": "b[]", "default": "v"}, {"from": "a", "to": "c"}]}`},
		{"function with from and args", `{"rules": [{"to": "b", "fn": "toInteger", "from": "a", "args": [{"from": "a"}]}]}`},
		{"function without source", `{"rules": [{"to": "b", "fn": "toInteger"}]}`},
		{"function with empty args", `{"rules": [{"to": "b", "fn": "toInteger", "args": []}]}`},
		{"argument with from and value", `{"rules": [{"to": "b", "fn": "concat", "args": [{"from": "a", "value": "x"}]}]}`},
		{"argument with object value", `{"rules": [{"to": "b", "fn": "concat", "args": [{"value": {"x": 1}}]}]}`},
		{"function name not identifier", `{"rules": [{"to": "b", "fn": "to-integer", "from": "a"}]}`},
		{"lookup missing unknown", `{"lookups": {"m": {"entries": {"a": "b"}}}, "rules": [{"from": "a", "to": "b", "lookup": "m"}]}`},
		{"lookup unknown policy invalid", `{"lookups": {"m": {"entries": {"a": "b"}}}, "rules": [{"from": "a", "to": "b", "lookup": "m", "unknown": "drop2"}]}`},
		{"lookup default policy without default", `{"lookups": {"m": {"entries": {"a": "b"}}}, "rules": [{"from": "a", "to": "b", "lookup": "m", "unknown": "default"}]}`},
		{"lookup keep policy with default", `{"lookups": {"m": {"entries": {"a": "b"}}}, "rules": [{"from": "a", "to": "b", "lookup": "m", "unknown": "keep", "default": "x"}]}`},
		{"lookup target ends in wildcard", `{"lookups": {"m": {"entries": {"a": "b"}}}, "rules": [{"from": "a", "to": "codes[]", "lookup": "m", "unknown": "drop"}]}`},
		{"path contains reserved character", `{"rules": [{"from": "a*b", "to": "b"}]}`},
		{"path contains whitespace", `{"rules": [{"from": "a b", "to": "b"}]}`},
		{"path starts with wildcard", `{"rules": [{"from": "[].a", "to": "b"}]}`},
		{"path has empty segment", `{"rules": [{"from": "a..b", "to": "b"}]}`},
		{"path ends with dot", `{"rules": [{"from": "a.", "to": "b"}]}`},
		{"path is empty", `{"rules": [{"from": "", "to": "b"}]}`},
		{"lookups not an object", `{"lookups": [], "rules": [{"from": "a", "to": "b"}]}`},
		{"lookup with entries and reverseOf", `{"lookups": {"m": {"entries": {"a": "b"}, "reverseOf": "x"}}, "rules": [{"from": "a", "to": "b", "lookup": "m", "unknown": "drop"}]}`},
		{"lookup without entries or reverseOf", `{"lookups": {"m": {}}, "rules": [{"from": "a", "to": "b", "lookup": "m", "unknown": "drop"}]}`},
		{"lookup entries empty", `{"lookups": {"m": {"entries": {}}}, "rules": [{"from": "a", "to": "b", "lookup": "m", "unknown": "drop"}]}`},
		{"lookup entry value is an array", `{"lookups": {"m": {"entries": {"a": []}}}, "rules": [{"from": "a", "to": "b", "lookup": "m", "unknown": "drop"}]}`},
		{"lookup normalize step invalid", `{"lookups": {"m": {"entries": {"a": "b"}, "normalize": ["strip"]}}, "rules": [{"from": "a", "to": "b", "lookup": "m", "unknown": "drop"}]}`},
		{"lookup normalize step not string", `{"lookups": {"m": {"entries": {"a": "b"}, "normalize": [1]}}, "rules": [{"from": "a", "to": "b", "lookup": "m", "unknown": "drop"}]}`},
		{"template missing rules", `{"templates": {"t": {}}, "rules": [{"expand": "t"}]}`},
		{"template rules empty", `{"templates": {"t": {"rules": []}}, "rules": [{"expand": "t"}]}`},
		{"template parameter not identifier", `{"templates": {"t": {"params": ["a-b"], "rules": [{"from": "a", "to": "b"}]}}, "rules": [{"expand": "t", "with": {"a-b": "x"}}]}`},
		{"template parameter declared twice", `{"templates": {"t": {"params": ["p", "p"], "rules": [{"from": "{p}", "to": "b"}]}}, "rules": [{"expand": "t", "with": {"p": "a"}}]}`},
		{"template rule uses expand", `{"templates": {"t": {"rules": [{"from": "a", "to": "b"}, {"expand": "t"}]}}, "rules": [{"expand": "t"}]}`},
		{"template lookup default policy without default", `{"lookups": {"m": {"entries": {"a": "b"}}}, "templates": {"t": {"rules": [{"from": "x", "to": "y", "lookup": "m", "unknown": "default"}]}}, "rules": [{"expand": "t"}]}`},
		{"template lookup keep policy with default", `{"lookups": {"m": {"entries": {"a": "b"}}}, "templates": {"t": {"rules": [{"from": "x", "to": "y", "lookup": "m", "unknown": "keep", "default": "v"}]}}, "rules": [{"expand": "t"}]}`},
		{"expand supplies non-string parameter", `{"templates": {"t": {"params": ["p"], "rules": [{"from": "{p}", "to": "b"}]}}, "rules": [{"expand": "t", "with": {"p": 1}}]}`},
		{"expand with extra field", `{"templates": {"t": {"rules": [{"from": "a", "to": "b"}]}}, "rules": [{"expand": "t", "note": "x"}]}`},
		{"expand with non-object with", `{"templates": {"t": {"rules": [{"from": "a", "to": "b"}]}}, "rules": [{"expand": "t", "with": []}]}`},
		{"metadata not string", `{"title": 1, "rules": [{"from": "a", "to": "b"}]}`},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			document, err := decodeSchemaDocument(string(test.table))
			if err != nil {
				t.Fatalf("decode table: %v", err)
			}
			if err := validator.validate(document); err == nil {
				t.Fatal("schema accepts an invalid table")
			}
			if _, err := ChainJSON([]byte(test.table)); err == nil {
				t.Fatal("compiler accepts the invalid table")
			}
		})
	}
}
