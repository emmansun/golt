package mapping

import (
	"fmt"
	"sort"
	"strings"
	"unicode"

	"github.com/emmansun/golt"
)

// Node kinds in a [RuleGraph].
const (
	// GraphInput is an input path read by a rule.
	GraphInput = "input"
	// GraphRule is one business rule after template expansion.
	GraphRule = "rule"
	// GraphOutput is a target path written by a rule.
	GraphOutput = "output"
	// GraphLookup is one lookup table, aggregated over its entries.
	GraphLookup = "lookup"
	// GraphTemplate is one reusable template definition.
	GraphTemplate = "template"
)

// Edge kinds in a [RuleGraph].
const (
	// GraphEdgeReads connects an input path to the rule that reads it.
	GraphEdgeReads = "reads"
	// GraphEdgeWrites connects a rule to the target path it writes.
	GraphEdgeWrites = "writes"
	// GraphEdgeLookup connects a lookup rule to the lookup table it uses.
	GraphEdgeLookup = "lookup"
	// GraphEdgeReverseOf connects a reverseOf lookup table to its source table.
	GraphEdgeReverseOf = "reverseOf"
	// GraphEdgeExpands connects a template to a rule expanded from it.
	GraphEdgeExpands = "expands"
	// GraphEdgeFills connects a default rule to the rule whose target it fills.
	GraphEdgeFills = "fills"
)

// GraphNode is one node of a [RuleGraph]. ID is stable for a given table and
// unique within the graph; Path, Rule, Table and Template are set for the node
// kind that owns them.
type GraphNode struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Label    string `json:"label"`
	Path     string `json:"path,omitempty"`
	Rule     *int   `json:"rule,omitempty"`
	Table    string `json:"table,omitempty"`
	Template string `json:"template,omitempty"`
}

// GraphEdge is one directed relation between two nodes, named by their IDs.
type GraphEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
	Kind string `json:"kind"`
}

// RuleGraph is the read-only relation graph of a mapping table: its business
// rules, the input and output paths they connect, the lookup tables they read,
// the templates that expanded them and the default fill relations. Lookup
// entries are aggregated into their table node, so a large lookup table adds
// one node instead of one node per entry.
//
// Nodes are grouped by kind (input paths, rules in rule order, lookup tables in
// table order, templates in template order, output paths) and edges are sorted
// by their endpoints' node order and kind. Both lists are deterministic and
// the graph derives from the table only; the table is not modified.
type RuleGraph struct {
	SchemaVersion int         `json:"schemaVersion"`
	Nodes         []GraphNode `json:"nodes"`
	Edges         []GraphEdge `json:"edges"`
}

// Graph builds the relation graph of a mapping table. The table is validated
// and compiled exactly as [Compile] would, so Graph never accepts a table
// compilation would refuse.
func Graph(table any) (*RuleGraph, error) {
	if _, _, err := build(table); err != nil {
		return nil, err
	}
	parsed, err := parseTable(table)
	if err != nil {
		return nil, err
	}
	return buildGraph(parsed), nil
}

// GraphJSON is Graph for the JSON text of a table.
func GraphJSON(data []byte) (*RuleGraph, error) {
	table, err := golt.Decode(data)
	if err != nil {
		return nil, enrich(CodeDecode, err, "mapping: decoding table: %v", err)
	}
	return Graph(table)
}

func buildGraph(parsed *mappingTable) *RuleGraph {
	inputPaths := make(map[string]bool)
	outputPaths := make(map[string]bool)
	for _, rule := range parsed.rules {
		for _, path := range graphRuleSources(rule) {
			inputPaths[path] = true
		}
		if path := graphRuleTarget(rule); path != "" {
			outputPaths[path] = true
		}
	}

	graph := &RuleGraph{
		SchemaVersion: SchemaVersion,
		Nodes:         make([]GraphNode, 0),
		Edges:         make([]GraphEdge, 0),
	}
	for _, path := range sortedKeys(inputPaths) {
		graph.Nodes = append(graph.Nodes, GraphNode{
			ID:    graphInputID(path),
			Kind:  GraphInput,
			Label: path,
			Path:  path,
		})
	}
	infos := ruleInfos(parsed.rules)
	for index := range parsed.rules {
		graph.Nodes = append(graph.Nodes, GraphNode{
			ID:    graphRuleID(index),
			Kind:  GraphRule,
			Label: fmt.Sprintf("rule %d: %s", index, ruleSummary(infos[index])),
			Rule:  intPointer(index),
		})
	}
	for _, name := range parsed.order {
		graph.Nodes = append(graph.Nodes, GraphNode{
			ID:    graphLookupID(name),
			Kind:  GraphLookup,
			Label: fmt.Sprintf("lookup %q (%d entries)", name, len(parsed.lookups[name].order)),
			Table: name,
		})
	}
	for _, name := range parsed.templateOrder {
		graph.Nodes = append(graph.Nodes, GraphNode{
			ID:       graphTemplateID(name),
			Kind:     GraphTemplate,
			Label:    fmt.Sprintf("template %q", name),
			Template: name,
		})
	}
	for _, path := range sortedKeys(outputPaths) {
		graph.Nodes = append(graph.Nodes, GraphNode{
			ID:    graphOutputID(path),
			Kind:  GraphOutput,
			Label: path,
			Path:  path,
		})
	}

	edgeSeen := make(map[string]bool)
	addEdge := func(from, to, kind string) {
		key := from + "\x00" + to + "\x00" + kind
		if edgeSeen[key] {
			return
		}
		edgeSeen[key] = true
		graph.Edges = append(graph.Edges, GraphEdge{From: from, To: to, Kind: kind})
	}

	producers := make(map[string]int)
	for _, rule := range parsed.rules {
		if rule.kind == ruleDefault || rule.kind == ruleDrop {
			continue
		}
		producers[mappingPathCanonical(rule.to.segments)] = rule.index
	}
	for _, rule := range parsed.rules {
		ruleID := graphRuleID(rule.index)
		for _, path := range graphRuleSources(rule) {
			addEdge(graphInputID(path), ruleID, GraphEdgeReads)
		}
		if path := graphRuleTarget(rule); path != "" {
			addEdge(ruleID, graphOutputID(path), GraphEdgeWrites)
		}
		if rule.kind == ruleLookup {
			addEdge(ruleID, graphLookupID(rule.lookupName), GraphEdgeLookup)
		}
		if rule.template != "" {
			addEdge(graphTemplateID(rule.template), ruleID, GraphEdgeExpands)
		}
		if rule.kind == ruleDefault {
			if producer, ok := producers[mappingPathCanonical(rule.to.segments)]; ok {
				addEdge(ruleID, graphRuleID(producer), GraphEdgeFills)
			}
		}
	}
	for _, name := range parsed.order {
		if source := parsed.lookups[name].reverseOf; source != "" {
			addEdge(graphLookupID(name), graphLookupID(source), GraphEdgeReverseOf)
		}
	}

	nodeIndex := make(map[string]int, len(graph.Nodes))
	for index, node := range graph.Nodes {
		nodeIndex[node.ID] = index
	}
	sort.Slice(graph.Edges, func(i, j int) bool {
		left, right := graph.Edges[i], graph.Edges[j]
		leftFrom, leftTo := nodeIndex[left.From], nodeIndex[left.To]
		rightFrom, rightTo := nodeIndex[right.From], nodeIndex[right.To]
		if leftFrom != rightFrom {
			return leftFrom < rightFrom
		}
		if graphEdgeRank(left.Kind) != graphEdgeRank(right.Kind) {
			return graphEdgeRank(left.Kind) < graphEdgeRank(right.Kind)
		}
		if leftTo != rightTo {
			return leftTo < rightTo
		}
		return left.Kind < right.Kind
	})
	return graph
}

func graphRuleSources(rule mappingRule) []string {
	switch rule.kind {
	case ruleCopy, ruleDrop, ruleLookup:
		return []string{rule.from.raw}
	case ruleFunction:
		if !rule.hasArgs {
			return []string{rule.from.raw}
		}
		paths := make([]string, 0, len(rule.args))
		for _, arg := range rule.args {
			if arg.isSource {
				paths = appendUniqueString(paths, arg.from.raw)
			}
		}
		return paths
	}
	return nil
}

func graphRuleTarget(rule mappingRule) string {
	switch rule.kind {
	case ruleCopy, ruleFunction, ruleDefault, ruleLookup:
		return rule.to.raw
	}
	return ""
}

func graphInputID(path string) string    { return "input:" + path }
func graphOutputID(path string) string   { return "output:" + path }
func graphRuleID(index int) string       { return fmt.Sprintf("rule:%d", index) }
func graphLookupID(name string) string   { return "lookup:" + name }
func graphTemplateID(name string) string { return "template:" + name }

func sortedKeys(values map[string]bool) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func graphEdgeRank(kind string) int {
	switch kind {
	case GraphEdgeReads:
		return 0
	case GraphEdgeWrites:
		return 1
	case GraphEdgeLookup:
		return 2
	case GraphEdgeFills:
		return 3
	case GraphEdgeExpands:
		return 4
	case GraphEdgeReverseOf:
		return 5
	}
	return 6
}

// Mermaid renders the graph as a Mermaid flowchart. Node IDs are positional
// (n0, n1, ...) so arbitrary path characters never leak into the diagram
// source, and labels are escaped with Mermaid entity codes. The output is
// deterministic.
func (g *RuleGraph) Mermaid() string {
	var builder strings.Builder
	builder.WriteString("flowchart LR\n")
	ids := make(map[string]string, len(g.Nodes))
	for index, node := range g.Nodes {
		id := fmt.Sprintf("n%d", index)
		ids[node.ID] = id
		label := mermaidLabel(node.Label)
		switch node.Kind {
		case GraphInput, GraphOutput:
			fmt.Fprintf(&builder, "  %s([\"%s\"])\n", id, label)
		case GraphLookup:
			fmt.Fprintf(&builder, "  %s{\"%s\"}\n", id, label)
		case GraphTemplate:
			fmt.Fprintf(&builder, "  %s[[\"%s\"]]\n", id, label)
		default:
			fmt.Fprintf(&builder, "  %s[\"%s\"]\n", id, label)
		}
	}
	for _, edge := range g.Edges {
		from, fromOK := ids[edge.From]
		to, toOK := ids[edge.To]
		if !fromOK || !toOK {
			continue
		}
		fmt.Fprintf(&builder, "  %s -->|%s| %s\n", from, edge.Kind, to)
	}
	return builder.String()
}

// DOT renders the graph as a Graphviz digraph. Like [RuleGraph.Mermaid], it is
// deterministic and uses positional node IDs so path characters stay in quoted
// labels.
func (g *RuleGraph) DOT() string {
	var builder strings.Builder
	builder.WriteString("digraph mapping {\n")
	builder.WriteString("  rankdir=LR;\n")
	ids := make(map[string]string, len(g.Nodes))
	for index, node := range g.Nodes {
		id := fmt.Sprintf("n%d", index)
		ids[node.ID] = id
		fmt.Fprintf(&builder, "  %s [label=\"%s\", shape=%s];\n", id, dotLabel(node.Label), dotShape(node.Kind))
	}
	for _, edge := range g.Edges {
		from, fromOK := ids[edge.From]
		to, toOK := ids[edge.To]
		if !fromOK || !toOK {
			continue
		}
		fmt.Fprintf(&builder, "  %s -> %s [label=\"%s\"];\n", from, to, edge.Kind)
	}
	builder.WriteString("}\n")
	return builder.String()
}

func mermaidLabel(label string) string {
	var builder strings.Builder
	for _, r := range label {
		switch r {
		case '#':
			builder.WriteString("#35;")
		case '"':
			builder.WriteString("#quot;")
		case '&':
			builder.WriteString("#38;")
		case '<':
			builder.WriteString("#60;")
		case '>':
			builder.WriteString("#62;")
		case '[':
			builder.WriteString("#91;")
		case ']':
			builder.WriteString("#93;")
		case '{':
			builder.WriteString("#123;")
		case '}':
			builder.WriteString("#125;")
		case '(':
			builder.WriteString("#40;")
		case ')':
			builder.WriteString("#41;")
		case '|':
			builder.WriteString("#124;")
		case ';':
			builder.WriteString("#59;")
		case '\n', '\r':
			builder.WriteString(" ")
		default:
			if unicode.IsControl(r) {
				fmt.Fprintf(&builder, `\u%04x`, r)
			} else {
				builder.WriteRune(r)
			}
		}
	}
	return builder.String()
}

func dotLabel(label string) string {
	var builder strings.Builder
	for _, r := range label {
		switch r {
		case '\\':
			builder.WriteString(`\\`)
		case '"':
			builder.WriteString(`\"`)
		case '\n':
			builder.WriteString(`\n`)
		case '\r':
			builder.WriteString(`\r`)
		default:
			if unicode.IsControl(r) {
				fmt.Fprintf(&builder, `\\u%04x`, r)
			} else {
				builder.WriteRune(r)
			}
		}
	}
	return builder.String()
}

func dotShape(kind string) string {
	switch kind {
	case GraphInput, GraphOutput:
		return "ellipse"
	case GraphLookup:
		return "diamond"
	case GraphTemplate:
		return "parallelogram"
	default:
		return "box"
	}
}
