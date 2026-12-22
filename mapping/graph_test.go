package mapping

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// TestGraphProjectsRulesLookupsTemplatesAndDefaults: the graph lists every
// rule with its source and target paths, template expansion, lookup use,
// reverseOf relation and default fill edge, aggregates lookup entries into one
// table node and does not change the table.
func TestGraphProjectsRulesLookupsTemplatesAndDefaults(t *testing.T) {
	raw := `{
		"templates": {"row": {"params": ["src", "dst"], "rules": [{"from": "{src}", "to": "{dst}"}]}},
		"lookups": {
			"country": {"entries": {"US": "United States", "FR": "France"}},
			"back": {"reverseOf": "country"}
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
	graph, err := Graph(table)
	if err != nil {
		t.Fatalf("Graph: %v", err)
	}
	if after := canonicalKey(table); after != before {
		t.Errorf("Graph changed the table: %s -> %s", before, after)
	}

	wantNodes := []GraphNode{
		{ID: "input:a", Kind: GraphInput, Label: "a", Path: "a"},
		{ID: "input:ccy", Kind: GraphInput, Label: "ccy", Path: "ccy"},
		{ID: "input:code", Kind: GraphInput, Label: "code", Path: "code"},
		{ID: "input:country", Kind: GraphInput, Label: "country", Path: "country"},
		{ID: "input:items[].sku", Kind: GraphInput, Label: "items[].sku", Path: "items[].sku"},
		{ID: "input:items[].unit", Kind: GraphInput, Label: "items[].unit", Path: "items[].unit"},
		{ID: "input:secret", Kind: GraphInput, Label: "secret", Path: "secret"},
		{ID: "rule:0", Kind: GraphRule, Label: "rule 0: copy items[].sku -> lines[].code", Rule: intPointer(0)},
		{ID: "rule:1", Kind: GraphRule, Label: `rule 1: function lines[].label = concat(items[].sku, "-", items[].unit)`, Rule: intPointer(1)},
		{ID: "rule:2", Kind: GraphRule, Label: `rule 2: lookup country -> code via "country" (unknown drop)`, Rule: intPointer(2)},
		{ID: "rule:3", Kind: GraphRule, Label: `rule 3: lookup code -> origin via "back" (unknown keep)`, Rule: intPointer(3)},
		{ID: "rule:4", Kind: GraphRule, Label: `rule 4: default currency = "USD"`, Rule: intPointer(4)},
		{ID: "rule:5", Kind: GraphRule, Label: "rule 5: copy ccy -> currency", Rule: intPointer(5)},
		{ID: "rule:6", Kind: GraphRule, Label: "rule 6: drop secret", Rule: intPointer(6)},
		{ID: "rule:7", Kind: GraphRule, Label: `rule 7: copy a -> b [template "row" with {"dst":"b","src":"a"}]`, Rule: intPointer(7)},
		{ID: "lookup:country", Kind: GraphLookup, Label: `lookup "country" (2 entries)`, Table: "country"},
		{ID: "lookup:back", Kind: GraphLookup, Label: `lookup "back" (2 entries)`, Table: "back"},
		{ID: "template:row", Kind: GraphTemplate, Label: `template "row"`, Template: "row"},
		{ID: "output:b", Kind: GraphOutput, Label: "b", Path: "b"},
		{ID: "output:code", Kind: GraphOutput, Label: "code", Path: "code"},
		{ID: "output:currency", Kind: GraphOutput, Label: "currency", Path: "currency"},
		{ID: "output:lines[].code", Kind: GraphOutput, Label: "lines[].code", Path: "lines[].code"},
		{ID: "output:lines[].label", Kind: GraphOutput, Label: "lines[].label", Path: "lines[].label"},
		{ID: "output:origin", Kind: GraphOutput, Label: "origin", Path: "origin"},
	}
	if !reflect.DeepEqual(graph.Nodes, wantNodes) {
		t.Errorf("nodes are:\n%+v\nwant:\n%+v", graph.Nodes, wantNodes)
	}
	wantEdges := []GraphEdge{
		{From: "input:a", To: "rule:7", Kind: GraphEdgeReads},
		{From: "input:ccy", To: "rule:5", Kind: GraphEdgeReads},
		{From: "input:code", To: "rule:3", Kind: GraphEdgeReads},
		{From: "input:country", To: "rule:2", Kind: GraphEdgeReads},
		{From: "input:items[].sku", To: "rule:0", Kind: GraphEdgeReads},
		{From: "input:items[].sku", To: "rule:1", Kind: GraphEdgeReads},
		{From: "input:items[].unit", To: "rule:1", Kind: GraphEdgeReads},
		{From: "input:secret", To: "rule:6", Kind: GraphEdgeReads},
		{From: "rule:0", To: "output:lines[].code", Kind: GraphEdgeWrites},
		{From: "rule:1", To: "output:lines[].label", Kind: GraphEdgeWrites},
		{From: "rule:2", To: "output:code", Kind: GraphEdgeWrites},
		{From: "rule:2", To: "lookup:country", Kind: GraphEdgeLookup},
		{From: "rule:3", To: "output:origin", Kind: GraphEdgeWrites},
		{From: "rule:3", To: "lookup:back", Kind: GraphEdgeLookup},
		{From: "rule:4", To: "output:currency", Kind: GraphEdgeWrites},
		{From: "rule:4", To: "rule:5", Kind: GraphEdgeFills},
		{From: "rule:5", To: "output:currency", Kind: GraphEdgeWrites},
		{From: "rule:7", To: "output:b", Kind: GraphEdgeWrites},
		{From: "lookup:back", To: "lookup:country", Kind: GraphEdgeReverseOf},
		{From: "template:row", To: "rule:7", Kind: GraphEdgeExpands},
	}
	if !reflect.DeepEqual(graph.Edges, wantEdges) {
		t.Errorf("edges are:\n%+v\nwant:\n%+v", graph.Edges, wantEdges)
	}

	// The output is deterministic across calls and JSON round trips.
	again, err := Graph(table)
	if err != nil {
		t.Fatalf("second Graph: %v", err)
	}
	firstJSON, err := json.Marshal(graph)
	if err != nil {
		t.Fatalf("marshal first graph: %v", err)
	}
	secondJSON, err := json.Marshal(again)
	if err != nil {
		t.Fatalf("marshal second graph: %v", err)
	}
	if string(firstJSON) != string(secondJSON) {
		t.Errorf("graph JSON changed between calls:\n%s\n%s", firstJSON, secondJSON)
	}
	var decoded RuleGraph
	if err := json.Unmarshal(firstJSON, &decoded); err != nil {
		t.Fatalf("unmarshal graph: %v", err)
	}
	if !reflect.DeepEqual(decoded.Edges, wantEdges) {
		t.Errorf("decoded edges are %+v, want %+v", decoded.Edges, wantEdges)
	}
}

// TestGraphMermaidAndDOT: the text renderings are deterministic flowcharts and
// digraphs with positional node IDs, escaped labels and sorted edges.
func TestGraphMermaidAndDOT(t *testing.T) {
	raw := `{
		"templates": {"row": {"params": ["src"], "rules": [{"from": "{src}", "to": "extra"}]}},
		"rules": [
			{"from": "order.id", "to": "orderId"},
			{"to": "orderId", "default": "unknown"},
			{"expand": "row", "with": {"src": "x"}}
		]
	}`
	graph, err := GraphJSON([]byte(raw))
	if err != nil {
		t.Fatalf("GraphJSON: %v", err)
	}
	wantMermaid := "flowchart LR\n" +
		"  n0([\"order.id\"])\n" +
		"  n1([\"x\"])\n" +
		"  n2[\"rule 0: copy order.id -#62; orderId\"]\n" +
		"  n3[\"rule 1: default orderId = #quot;unknown#quot;\"]\n" +
		"  n4[\"rule 2: copy x -#62; extra #91;template #quot;row#quot; with #123;#quot;src#quot;:#quot;x#quot;#125;#93;\"]\n" +
		"  n5[[\"template #quot;row#quot;\"]]\n" +
		"  n6([\"extra\"])\n" +
		"  n7([\"orderId\"])\n" +
		"  n0 -->|reads| n2\n" +
		"  n1 -->|reads| n4\n" +
		"  n2 -->|writes| n7\n" +
		"  n3 -->|writes| n7\n" +
		"  n3 -->|fills| n2\n" +
		"  n4 -->|writes| n6\n" +
		"  n5 -->|expands| n4\n"
	if got := graph.Mermaid(); got != wantMermaid {
		t.Errorf("Mermaid is:\n%q\nwant:\n%q", got, wantMermaid)
	}
	wantDOT := "digraph mapping {\n" +
		"  rankdir=LR;\n" +
		"  n0 [label=\"order.id\", shape=ellipse];\n" +
		"  n1 [label=\"x\", shape=ellipse];\n" +
		"  n2 [label=\"rule 0: copy order.id -> orderId\", shape=box];\n" +
		"  n3 [label=\"rule 1: default orderId = \\\"unknown\\\"\", shape=box];\n" +
		"  n4 [label=\"rule 2: copy x -> extra [template \\\"row\\\" with {\\\"src\\\":\\\"x\\\"}]\", shape=box];\n" +
		"  n5 [label=\"template \\\"row\\\"\", shape=parallelogram];\n" +
		"  n6 [label=\"extra\", shape=ellipse];\n" +
		"  n7 [label=\"orderId\", shape=ellipse];\n" +
		"  n0 -> n2 [label=\"reads\"];\n" +
		"  n1 -> n4 [label=\"reads\"];\n" +
		"  n2 -> n7 [label=\"writes\"];\n" +
		"  n3 -> n7 [label=\"writes\"];\n" +
		"  n3 -> n2 [label=\"fills\"];\n" +
		"  n4 -> n6 [label=\"writes\"];\n" +
		"  n5 -> n4 [label=\"expands\"];\n" +
		"}\n"
	if got := graph.DOT(); got != wantDOT {
		t.Errorf("DOT is:\n%q\nwant:\n%q", got, wantDOT)
	}
	for attempt := 0; attempt < 2; attempt++ {
		if again, err := GraphJSON([]byte(raw)); err != nil {
			t.Fatalf("second GraphJSON: %v", err)
		} else if again.Mermaid() != graph.Mermaid() || again.DOT() != graph.DOT() {
			t.Errorf("text renderings changed between calls")
		}
	}
}

// TestGraphLabelEscaping: labels are escaped so path and value characters do
// not break Mermaid or DOT syntax.
func TestGraphLabelEscaping(t *testing.T) {
	if got, want := mermaidLabel(`a[].b"c#d;e|<>{}(&)`), `a#91;#93;.b#quot;c#35;d#59;e#124;#60;#62;#123;#125;#40;#38;#41;`; got != want {
		t.Errorf("mermaidLabel is %q, want %q", got, want)
	}
	if got, want := mermaidLabel("line\r\nnext"), "line  next"; got != want {
		t.Errorf("mermaidLabel newlines is %q, want %q", got, want)
	}
	if got, want := dotLabel("a\\b\"c\nd"), `a\\b\"c\nd`; got != want {
		t.Errorf("dotLabel is %q, want %q", got, want)
	}
	if got, want := mermaidLabel("a\x00b\tc\x7f"), `a\u0000b\u0009c\u007f`; got != want {
		t.Errorf("mermaidLabel control characters is %q, want %q", got, want)
	}
	if got, want := dotLabel("a\x00b\tc\x7f"), `a\\u0000b\\u0009c\\u007f`; got != want {
		t.Errorf("dotLabel control characters is %q, want %q", got, want)
	}
	raw := "{\"rules\":[{\"from\":\"a\\u0000b\",\"to\":\"c\\u007fd\"}]}"
	graph, err := GraphJSON([]byte(raw))
	if err != nil {
		t.Fatalf("GraphJSON failed: %v", err)
	}
	for name, text := range map[string]string{"Mermaid": graph.Mermaid(), "DOT": graph.DOT()} {
		if strings.ContainsAny(text, "\x00\x09\x7f") {
			t.Errorf("%s text contains a raw control character", name)
		}
		if !strings.Contains(text, `\u0000`) || !strings.Contains(text, `\u007f`) {
			t.Errorf("%s text does not escape control characters visibly: %q", name, text)
		}
	}
}

// TestGraphRefusesTablesCompileRefuses: graph validates and compiles like
// Compile, so malformed tables, unknown lookups and target conflicts return
// mapping errors instead of a partial graph.
func TestGraphRefusesTablesCompileRefuses(t *testing.T) {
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
			graph, err := GraphJSON([]byte(test.raw))
			if err == nil {
				t.Fatalf("GraphJSON returned %+v, want an error", graph)
			}
			if graph != nil {
				t.Errorf("GraphJSON returned %+v with error %v, want nil", graph, err)
			}
			if !strings.HasPrefix(err.Error(), "mapping: ") || !strings.Contains(err.Error(), test.want) {
				t.Errorf("error is %q, want mapping error containing %q", err, test.want)
			}
		})
	}
	if _, err := GraphJSON([]byte(`{`)); err == nil || !strings.Contains(err.Error(), "decoding table") {
		t.Errorf("malformed table error is %v, want a decoding error", err)
	}
	if _, err := Graph("not an object"); err == nil || !strings.Contains(err.Error(), "mapping table must be a JSON object") {
		t.Errorf("non-object table error is %v", err)
	}
}
