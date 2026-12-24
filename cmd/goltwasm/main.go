//go:build js && wasm

// Command goltwasm is the browser build of the library: the engine behind the
// playground in web/, compiled to WebAssembly so that a spec and a document
// never leave the page.
//
// It exports eighteen globals and nothing else:
//
//	goltCompile(spec)                       -> {"ok":true} | {"ok":false,"error":"..."}
//	goltRun(spec, input)                    -> {"ok":true,"out":...} | {"ok":false,"error":"..."}
//	goltCompileTable(table)                 -> {"ok":true,"out":"[...]"} | {"ok":false,"error":"..."}
//	goltTrace(spec, input)                  -> {"ok":true,"out":"{...}"} | {"ok":false,"error":"..."}
//	goltLintSpec(spec)                      -> {"ok":true,"out":"{...}"} | {"ok":false,"error":"..."}
//	goltLintTable(table)                    -> {"ok":true,"out":"{...}"} | {"ok":false,"error":"..."}
//	goltWitnesses(table, input)             -> {"ok":true,"out":"{...}"} | {"ok":false,"error":"..."}
//	goltAffectedFixtures(before, after, input) -> {"ok":true,"out":"{...}"} | {"ok":false,"error":"..."}
//	goltExplain(table)                      -> {"ok":true,"out":"{...}"} | {"ok":false,"error":"..."}
//	goltGraph(table)                        -> {"ok":true,"out":"{...}"} | {"ok":false,"error":"..."}
//	goltDiff(before, after)                 -> {"ok":true,"out":"{...}"} | {"ok":false,"error":"..."}
//	goltFixtureRun(spec, fixtures)          -> {"ok":true,"out":"{...}"} | {"ok":false,"error":"..."}
//	goltFixtureWitnesses(table, fixtures)   -> {"ok":true,"out":"{...}"} | {"ok":false,"error":"..."}
//	goltFixtureAffected(before, after, fixtures) -> {"ok":true,"out":"{...}"} | {"ok":false,"error":"..."}
//	goltVerify(before, after, fixtures)     -> {"ok":true,"out":"{...}"} | {"ok":false,"error":"..."}
//	goltOptimize(spec, fixtures)            -> {"ok":true,"out":"{...}"} | {"ok":false,"error":"..."}
//	goltLift(spec, fixtures)                -> {"ok":true,"out":"{...}"} | {"ok":false,"error":"..."}
//	goltVersion                             -> the build the page is running
//
// A mapping table goes through goltCompileTable first: the page hands the
// compiled chainr spec to goltRun or goltTrace like any other spec, so the
// mapping compiler and the trace report have no separate path of their own.
// The review calls follow the same split: goltLintSpec greets a hand written
// chainr spec, goltLintTable a mapping table, and goltWitnesses and
// goltAffectedFixtures replay the input pane text as one fixture named
// "input". Empty input means no fixtures, so every reachable target is a
// witness candidate.
//
// The fixture calls take the page's fixture list instead: a JSON array of
// {"name":..., "input":...} where input is the raw JSON text the editor shows.
// Keeping the input as text means decoding a fixture never rewrites number
// literals or member order. Fixture names must be non-empty and unique, like
// the mapping CLI requires; the page itself keeps saved fixtures from reusing
// the "input" name of the pane. goltFixtureRun answers per fixture,
// so one malformed input becomes that fixture's error. goltExplain is the
// static business-rule view of a table, including the spec rules each rule
// generates and the raw text of every value it carries. goltGraph carries the
// relation graph together with the Mermaid and DOT text renderings, so the
// page draws the diagram and offers the text forms from the same graph.
// goltDiff compares the pinned before table with the current table and renders
// every changed value as text for the same reason, alongside the library's
// diff summary.
// goltVerify, goltOptimize and goltLift run the verify, optimize and lift
// packages the CLI uses, with the same fixture list and the same proposals,
// comparisons and gates goltverify writes, adding text fields for the page.
// goltOptimize and goltLift pair the proposal with the
// strict comparison of the original spec against the candidate; a proposal
// without a candidate still reports a comparison (the unchanged spec for
// optimize, an unverified gate with no fixtures for lift). The candidate comes
// back as canonical JSON text in candidateText and every fixture output as
// text in outputText, so the page never parses a number literal through
// JavaScript. Passing the gate means the two programs agreed on the fixtures
// supplied, not that they are equivalent.
//
// Every answer is a string, and every argument is a string: the page hands over
// the raw text it displays and gets raw text back. Parsing in JavaScript first
// would discard member order and the literal a number was written with, which
// are the two things this library exists to preserve.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"syscall/js"

	// The browser has no system tz database; the playground embeds the standard
	// library copy so IANA region zones resolve here as they do in the CLI.
	_ "time/tzdata"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/lift"
	"github.com/emmansun/golt/lint"
	"github.com/emmansun/golt/mapping"
	"github.com/emmansun/golt/optimize"
	"github.com/emmansun/golt/verify"
)

// version is set by the build: -ldflags "-X main.version=<commit>".
var version = "dev"

// reply carries the result as a string rather than as an embedded JSON value.
// Embedded, the page would have to parse it and re-encode it to display it, and
// that round trip silently rewrites number literals and the order of integer
// members. A string survives untouched.
type reply struct {
	OK    bool   `json:"ok"`
	Out   string `json:"out,omitempty"`
	Error string `json:"error,omitempty"`
}

func encode(r reply) string {
	body, err := json.Marshal(r)
	if err != nil {
		// A reply that cannot encode is a fault in this file, not in the spec.
		// Saying so beats returning an empty string, which the page would show
		// as a transform that produced nothing.
		return `{"ok":false,"error":"the wasm build could not encode its reply"}`
	}
	return string(body)
}

func refused(err error) string { return encode(reply{Error: err.Error()}) }

// compileSpec decodes a chainr spec and compiles it to the chain a run or a
// trace walks.
func compileSpec(specJSON string) (*golt.Chainr, error) {
	spec, err := golt.Decode([]byte(specJSON))
	if err != nil {
		return nil, fmt.Errorf("spec is not JSON: %w", err)
	}
	chain, err := golt.Chain(spec)
	if err != nil {
		return nil, err
	}
	return chain, nil
}

// compile answers the question the editor asks while the spec is typed: does
// this load, and if not, why not. It compiles but does not transform, so a
// half-written spec costs nothing to check.
func compile(specJSON string) string {
	if _, err := compileSpec(specJSON); err != nil {
		return refused(err)
	}
	return encode(reply{OK: true})
}

// compileTable compiles a mapping table to the chainr spec it stands for. The
// spec comes back as text the page shows, and it is a chainr spec like any
// hand written one, so goltRun and goltTrace take it without knowing a table
// was involved.
func compileTable(tableJSON string) string {
	spec, err := mapping.CompileJSON([]byte(tableJSON))
	if err != nil {
		return refused(err)
	}
	encoded, err := json.MarshalIndent(spec, "", "  ")
	if err != nil {
		return refused(err)
	}
	return encode(reply{OK: true, Out: string(encoded)})
}

// run compiles the spec and applies it to one document, reporting a refusal
// rather than throwing: the page shows the reason next to the pane that caused
// it.
func run(specJSON, inputJSON string) string {
	chain, err := compileSpec(specJSON)
	if err != nil {
		return refused(err)
	}
	input, err := golt.Decode([]byte(inputJSON))
	if err != nil {
		return refused(fmt.Errorf("input is not JSON: %w", err))
	}
	out, err := chain.Transform(input, nil)
	if err != nil {
		return refused(err)
	}
	encoded, err := json.Marshal(out)
	if err != nil {
		return refused(err)
	}
	return encode(reply{OK: true, Out: string(encoded)})
}

// trace compiles the spec, runs it on a copy of the input and returns the
// trace report as JSON: every step's snapshots and changes, the writes of each
// rule, and the coverage statistics.
func trace(specJSON, inputJSON string) string {
	chain, err := compileSpec(specJSON)
	if err != nil {
		return refused(err)
	}
	input, err := golt.Decode([]byte(inputJSON))
	if err != nil {
		return refused(fmt.Errorf("input is not JSON: %w", err))
	}
	report, err := chain.Trace(input, nil)
	if err != nil {
		return refused(err)
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		return refused(err)
	}
	return encode(reply{OK: true, Out: string(encoded)})
}

func encodeOut(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return refused(err)
	}
	return encode(reply{OK: true, Out: string(encoded)})
}

// lintSpec checks a hand written chainr spec the way goltlint does and returns
// the report as JSON.
func lintSpec(specJSON string) string {
	spec, err := golt.Decode([]byte(specJSON))
	if err != nil {
		return refused(fmt.Errorf("spec is not JSON: %w", err))
	}
	return encodeOut(lint.CheckSpec(lint.Spec{Name: "spec", Value: spec}, lint.Options{}))
}

// lintTable checks a mapping table the way goltlint does and returns the
// report as JSON. A malformed table is a finding in the report rather than a
// refused call, which is what the editor wants while a table is half typed.
func lintTable(tableJSON string) string {
	table, err := golt.Decode([]byte(tableJSON))
	if err != nil {
		return refused(fmt.Errorf("table is not JSON: %w", err))
	}
	return encodeOut(lint.CheckTable(lint.Table{Name: "table", Value: table}, lint.Options{}))
}

// fixtureFromInput turns the input pane text into the single fixture a review
// replays. Empty text means no fixtures, so witnesses cover everything
// reachable and an affected fixture report has no fixtures to list.
func fixtureFromInput(inputJSON string) ([]mapping.Fixture, error) {
	if strings.TrimSpace(inputJSON) == "" {
		return nil, nil
	}
	input, err := golt.Decode([]byte(inputJSON))
	if err != nil {
		return nil, fmt.Errorf("input is not JSON: %w", err)
	}
	return []mapping.Fixture{{Name: "input", Input: input}}, nil
}

// witnesses reports minimal inputs for the rules and lookup entries the input
// fixture did not exercise.
func witnesses(tableJSON, inputJSON string) string {
	fixtures, err := fixtureFromInput(inputJSON)
	if err != nil {
		return refused(err)
	}
	report, err := mapping.WitnessesJSON([]byte(tableJSON), fixtures)
	if err != nil {
		return refused(err)
	}
	return encodeOut(report)
}

// affectedFixtures compares the pinned before table with the current table and
// replays the input fixture through both chains.
func affectedFixtures(beforeJSON, afterJSON, inputJSON string) string {
	fixtures, err := fixtureFromInput(inputJSON)
	if err != nil {
		return refused(err)
	}
	report, err := mapping.AffectedFixturesJSON([]byte(beforeJSON), []byte(afterJSON), fixtures)
	if err != nil {
		return refused(err)
	}
	return encodeOut(report)
}

// fixtureItemsFromJSON reads the fixture list and checks the names once, so
// every fixture call accepts the same names mapping accepts: non-empty and
// unique. The page names the Input pane fixture "input", so that name has to
// stay usable here.
func fixtureItemsFromJSON(fixturesJSON string) ([]mapping.FixtureInput, error) {
	if strings.TrimSpace(fixturesJSON) == "" {
		return nil, nil
	}
	var items []mapping.FixtureInput
	if err := json.Unmarshal([]byte(fixturesJSON), &items); err != nil {
		return nil, fmt.Errorf("fixtures are not a JSON array of {name, input}: %w", err)
	}
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		if strings.TrimSpace(item.Name) == "" {
			return nil, fmt.Errorf("fixture name must not be empty")
		}
		if seen[item.Name] {
			return nil, fmt.Errorf("duplicate fixture name %q", item.Name)
		}
		seen[item.Name] = true
	}
	return items, nil
}

// decodeFixtureInput decodes one fixture's text with golt.Decode, so the
// fixture keeps the member order and the number literals it was written with.
func decodeFixtureInput(item mapping.FixtureInput) (any, error) {
	if strings.TrimSpace(item.Input) == "" {
		return nil, fmt.Errorf("fixture %q has no input", item.Name)
	}
	input, err := golt.Decode([]byte(item.Input))
	if err != nil {
		return nil, fmt.Errorf("fixture %q input is not JSON: %w", item.Name, err)
	}
	return input, nil
}

func fixturesFromJSON(fixturesJSON string) ([]mapping.Fixture, error) {
	items, err := fixtureItemsFromJSON(fixturesJSON)
	if err != nil {
		return nil, err
	}
	fixtures := make([]mapping.Fixture, 0, len(items))
	for _, item := range items {
		input, err := decodeFixtureInput(item)
		if err != nil {
			return nil, err
		}
		fixtures = append(fixtures, mapping.Fixture{Name: item.Name, Input: input})
	}
	return fixtures, nil
}

// explainRuleView is an explained business rule with the raw JSON text of the
// values it carries. The typed fields stay for tools that read the report; the
// text fields keep number literals such as 9007199254740993 intact, because
// the page parses the report in JavaScript where those numbers would round.
type explainRuleView struct {
	mapping.RuleInfo
	FillsRule   *int                    `json:"fillsRule,omitempty"`
	Defaults    []int                   `json:"defaults,omitempty"`
	Generated   []mapping.GeneratedRule `json:"generated"`
	ArgsText    []string                `json:"argsText,omitempty"`
	DefaultText string                  `json:"defaultText,omitempty"`
}

type explainLookupEntryView struct {
	Key       string `json:"key"`
	Value     any    `json:"value"`
	ValueText string `json:"valueText"`
}

type explainLookupView struct {
	Name      string                   `json:"name"`
	ReverseOf string                   `json:"reverseOf,omitempty"`
	Normalize []string                 `json:"normalize,omitempty"`
	Entries   []explainLookupEntryView `json:"entries"`
	Rules     []int                    `json:"rules"`
}

type explainTemplateView struct {
	Name      string   `json:"name"`
	Params    []string `json:"params,omitempty"`
	Rules     []any    `json:"rules"`
	RulesText string   `json:"rulesText"`
	UsedBy    []int    `json:"usedBy"`
}

type explainView struct {
	SchemaVersion int                    `json:"schemaVersion"`
	Metadata      *mapping.TableMetadata `json:"metadata,omitempty"`
	Options       mapping.TableOptions   `json:"options"`
	Chain         mapping.ExplainChain   `json:"chain"`
	Rules         []explainRuleView      `json:"rules"`
	Lookups       []explainLookupView    `json:"lookups"`
	Templates     []explainTemplateView  `json:"templates"`
}

// explainValueText is the JSON text of a decoded value. json.Number encodes as
// the literal the table wrote, so the text is never rounded.
func explainValueText(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprintf("%v", value)
	}
	return string(encoded)
}

// explainPrettyText indents encoded JSON without decoding it again, so number
// literals survive the formatting.
func explainPrettyText(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprintf("%v", value)
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, encoded, "", "  "); err != nil {
		return string(encoded)
	}
	return pretty.String()
}

func explainArgsText(args []mapping.RuleArgument) []string {
	texts := make([]string, 0, len(args))
	for _, arg := range args {
		switch {
		case arg.From != "":
			texts = append(texts, arg.From)
		case arg.Null:
			texts = append(texts, "null")
		default:
			texts = append(texts, explainValueText(arg.Value))
		}
	}
	return texts
}

// explain returns the static business-rule view of a mapping table: every
// rule with the spec rules it generates, the lookups and the templates.
func explain(tableJSON string) string {
	explanation, err := mapping.ExplainJSON([]byte(tableJSON))
	if err != nil {
		return refused(err)
	}
	view := explainView{
		SchemaVersion: explanation.SchemaVersion,
		Metadata:      explanation.Metadata,
		Options:       explanation.Options,
		Chain:         explanation.Chain,
		Rules:         make([]explainRuleView, 0, len(explanation.Rules)),
		Lookups:       make([]explainLookupView, 0, len(explanation.Lookups)),
		Templates:     make([]explainTemplateView, 0, len(explanation.Templates)),
	}
	for _, rule := range explanation.Rules {
		ruleView := explainRuleView{
			RuleInfo:  rule.RuleInfo,
			FillsRule: rule.FillsRule,
			Defaults:  rule.Defaults,
			Generated: rule.Generated,
		}
		if len(rule.Args) > 0 {
			ruleView.ArgsText = explainArgsText(rule.Args)
		}
		if rule.Default != nil {
			ruleView.DefaultText = explainValueText(rule.Default)
		}
		view.Rules = append(view.Rules, ruleView)
	}
	for _, lookup := range explanation.Lookups {
		lookupView := explainLookupView{
			Name:      lookup.Name,
			ReverseOf: lookup.ReverseOf,
			Normalize: lookup.Normalize,
			Entries:   make([]explainLookupEntryView, 0, len(lookup.Entries)),
			Rules:     lookup.Rules,
		}
		for _, entry := range lookup.Entries {
			lookupView.Entries = append(lookupView.Entries, explainLookupEntryView{
				Key:       entry.Key,
				Value:     entry.Value,
				ValueText: explainValueText(entry.Value),
			})
		}
		view.Lookups = append(view.Lookups, lookupView)
	}
	for _, template := range explanation.Templates {
		view.Templates = append(view.Templates, explainTemplateView{
			Name:      template.Name,
			Params:    template.Params,
			Rules:     template.Rules,
			RulesText: explainPrettyText(template.Rules),
			UsedBy:    template.UsedBy,
		})
	}
	return encodeOut(view)
}

type graphView struct {
	SchemaVersion int                 `json:"schemaVersion"`
	Nodes         []mapping.GraphNode `json:"nodes"`
	Edges         []mapping.GraphEdge `json:"edges"`
	Mermaid       string              `json:"mermaid"`
	DOT           string              `json:"dot"`
}

// graph returns the relation graph of a mapping table with the Mermaid and
// DOT renderings the library already knows how to draw. The diagram in the page
// and the text formats therefore describe exactly the same nodes and edges.
func graph(tableJSON string) string {
	graph, err := mapping.GraphJSON([]byte(tableJSON))
	if err != nil {
		return refused(err)
	}
	return encodeOut(graphView{
		SchemaVersion: graph.SchemaVersion,
		Nodes:         graph.Nodes,
		Edges:         graph.Edges,
		Mermaid:       graph.Mermaid(),
		DOT:           graph.DOT(),
	})
}

// diffFieldChangeView is one changed field of a rule, lookup or template with
// both sides rendered as JSON text, so number literals survive the page's
// parse. The rest of the diff views follow the same rule for every value the
// library reports.
type diffFieldChangeView struct {
	Field  string `json:"field"`
	Before string `json:"before"`
	After  string `json:"after"`
}

type diffRuleView struct {
	Status        string                `json:"status"`
	BeforeIndex   *int                  `json:"beforeIndex,omitempty"`
	AfterIndex    *int                  `json:"afterIndex,omitempty"`
	BeforeKind    string                `json:"beforeKind,omitempty"`
	AfterKind     string                `json:"afterKind,omitempty"`
	BeforeSummary string                `json:"beforeSummary,omitempty"`
	AfterSummary  string                `json:"afterSummary,omitempty"`
	Changes       []diffFieldChangeView `json:"changes,omitempty"`
}

type diffLookupEntryView struct {
	Status string `json:"status"`
	Key    string `json:"key"`
	NewKey string `json:"newKey,omitempty"`
	Before string `json:"before"`
	After  string `json:"after"`
}

type diffLookupView struct {
	Name         string                `json:"name"`
	Status       string                `json:"status"`
	Changes      []diffFieldChangeView `json:"changes,omitempty"`
	OrderChanged bool                  `json:"orderChanged,omitempty"`
	Entries      []diffLookupEntryView `json:"entries,omitempty"`
}

type diffTemplateView struct {
	Name       string                `json:"name"`
	Status     string                `json:"status"`
	Changes    []diffFieldChangeView `json:"changes,omitempty"`
	BeforeText string                `json:"beforeText,omitempty"`
	AfterText  string                `json:"afterText,omitempty"`
}

type diffView struct {
	SchemaVersion  int                  `json:"schemaVersion"`
	Equal          bool                 `json:"equal"`
	OptionsChanged bool                 `json:"optionsChanged"`
	BeforeOptions  mapping.TableOptions `json:"beforeOptions"`
	AfterOptions   mapping.TableOptions `json:"afterOptions"`
	Rules          []diffRuleView       `json:"rules"`
	Lookups        []diffLookupView     `json:"lookups"`
	Templates      []diffTemplateView   `json:"templates"`
	Chain          mapping.ChainDiff    `json:"chain"`
	Text           string               `json:"text"`
}

func diffValueText(value any) string {
	if value == nil {
		return "null"
	}
	if encoded, err := json.Marshal(value); err == nil {
		return string(encoded)
	}
	return fmt.Sprintf("%v", value)
}

// diffRuleSummary mirrors the rule wording of mapping.TableDiff.Text so the page
// can show a rule without re-formatting values in JavaScript.
func diffRuleSummary(info mapping.RuleInfo) string {
	var summary string
	switch info.Kind {
	case mapping.RuleCopy:
		summary = fmt.Sprintf("copy %s -> %s", info.From, info.To)
	case mapping.RuleFunction:
		if len(info.Args) > 0 {
			parts := make([]string, 0, len(info.Args))
			for _, arg := range info.Args {
				if arg.From != "" {
					parts = append(parts, arg.From)
				} else if arg.Null {
					parts = append(parts, "null")
				} else {
					parts = append(parts, diffValueText(arg.Value))
				}
			}
			summary = fmt.Sprintf("function %s = %s(%s)", info.To, info.Fn, strings.Join(parts, ", "))
		} else {
			summary = fmt.Sprintf("function %s = %s(%s)", info.To, info.Fn, info.From)
		}
	case mapping.RuleDefault:
		summary = fmt.Sprintf("default %s = %s", info.To, diffValueText(info.Default))
	case mapping.RuleDrop:
		summary = fmt.Sprintf("drop %s", info.From)
	case mapping.RuleLookup:
		summary = fmt.Sprintf("lookup %s -> %s via %q (unknown %s)", info.From, info.To, info.Lookup, info.Unknown)
		if info.Unknown == "default" {
			summary += " default " + diffValueText(info.Default)
		}
	}
	if info.Template != "" {
		summary += fmt.Sprintf(" [template %q", info.Template)
		if len(info.With) > 0 {
			summary += " with " + diffValueText(info.With)
		}
		summary += "]"
	}
	return summary
}

func diffFieldChanges(changes []mapping.FieldChange) []diffFieldChangeView {
	views := make([]diffFieldChangeView, 0, len(changes))
	for _, change := range changes {
		views = append(views, diffFieldChangeView{
			Field:  change.Field,
			Before: diffValueText(change.Before),
			After:  diffValueText(change.After),
		})
	}
	return views
}

// diff compares two mapping tables at the rule level and returns a view whose
// scalar values are already rendered as text, alongside the library's text
// summary, so the page never has to round a number literal to display it.
func diff(beforeJSON, afterJSON string) string {
	report, err := mapping.DiffJSON([]byte(beforeJSON), []byte(afterJSON))
	if err != nil {
		return refused(err)
	}
	view := diffView{
		SchemaVersion:  report.SchemaVersion,
		Equal:          report.Equal,
		OptionsChanged: report.OptionsChanged,
		BeforeOptions:  report.BeforeOptions,
		AfterOptions:   report.AfterOptions,
		Rules:          make([]diffRuleView, 0, len(report.Rules)),
		Lookups:        make([]diffLookupView, 0, len(report.Lookups)),
		Templates:      make([]diffTemplateView, 0, len(report.Templates)),
		Chain:          report.Chain,
		Text:           report.Text(),
	}
	for _, rule := range report.Rules {
		ruleView := diffRuleView{
			Status:      rule.Status,
			BeforeIndex: rule.BeforeIndex,
			AfterIndex:  rule.AfterIndex,
			Changes:     diffFieldChanges(rule.Changes),
		}
		if rule.Before != nil {
			ruleView.BeforeKind = string(rule.Before.Kind)
			ruleView.BeforeSummary = diffRuleSummary(*rule.Before)
		}
		if rule.After != nil {
			ruleView.AfterKind = string(rule.After.Kind)
			ruleView.AfterSummary = diffRuleSummary(*rule.After)
		}
		view.Rules = append(view.Rules, ruleView)
	}
	for _, lookup := range report.Lookups {
		lookupView := diffLookupView{
			Name:         lookup.Name,
			Status:       lookup.Status,
			Changes:      diffFieldChanges(lookup.Changes),
			OrderChanged: lookup.OrderChanged,
			Entries:      make([]diffLookupEntryView, 0, len(lookup.Entries)),
		}
		for _, entry := range lookup.Entries {
			lookupView.Entries = append(lookupView.Entries, diffLookupEntryView{
				Status: entry.Status,
				Key:    entry.Key,
				NewKey: entry.NewKey,
				Before: diffValueText(entry.Before),
				After:  diffValueText(entry.After),
			})
		}
		view.Lookups = append(view.Lookups, lookupView)
	}
	for _, template := range report.Templates {
		templateView := diffTemplateView{
			Name:    template.Name,
			Status:  template.Status,
			Changes: diffFieldChanges(template.Changes),
		}
		if template.Before != nil {
			templateView.BeforeText = explainPrettyText(*template.Before)
		}
		if template.After != nil {
			templateView.AfterText = explainPrettyText(*template.After)
		}
		view.Templates = append(view.Templates, templateView)
	}
	return encodeOut(view)
}

// fixtureRun replays each fixture through the compiled chain and answers per
// fixture, so one malformed fixture never hides the results of the others.
// The names and the shape of the list are checked once; each input is decoded
// separately so a bad input becomes that fixture's error.
func fixtureRun(specJSON, fixturesJSON string) string {
	chain, err := compileSpec(specJSON)
	if err != nil {
		return refused(err)
	}
	items, err := fixtureItemsFromJSON(fixturesJSON)
	if err != nil {
		return refused(err)
	}
	return encodeOut(mapping.RunChainFixtureInputs(chain, items))
}

// fixtureWitnesses reports minimal inputs for the rules and lookup entries the
// fixture list did not exercise.
func fixtureWitnesses(tableJSON, fixturesJSON string) string {
	fixtures, err := fixturesFromJSON(fixturesJSON)
	if err != nil {
		return refused(err)
	}
	report, err := mapping.WitnessesJSON([]byte(tableJSON), fixtures)
	if err != nil {
		return refused(err)
	}
	return encodeOut(report)
}

// fixtureAffected compares the pinned before table with the current table and
// reports, fixture by fixture, whether its output changed or touched a change.
func fixtureAffected(beforeJSON, afterJSON, fixturesJSON string) string {
	fixtures, err := fixturesFromJSON(fixturesJSON)
	if err != nil {
		return refused(err)
	}
	report, err := mapping.AffectedFixturesJSON([]byte(beforeJSON), []byte(afterJSON), fixtures)
	if err != nil {
		return refused(err)
	}
	return encodeOut(report)
}

// comparisonResultView is one fixture result with the output kept as canonical
// JSON text. The library embeds it as raw JSON, which the page would parse in
// JavaScript and so round a literal such as 9007199254740993; outputText keeps
// the literal.
type comparisonResultView struct {
	Name        string              `json:"name"`
	Status      string              `json:"status"`
	OutputText  string              `json:"outputText,omitempty"`
	Differences []verify.Difference `json:"differences,omitempty"`
	Error       *verify.SideError   `json:"error,omitempty"`
	Errors      []verify.SideError  `json:"errors,omitempty"`
	Trace       *verify.TraceReport `json:"trace,omitempty"`
}

// comparisonView is the comparison the page displays: the same gate, hashes and
// results the verify package reports, with each result's output as text and
// the text summary beside them.
type comparisonView struct {
	SchemaVersion int                    `json:"schemaVersion"`
	Gate          string                 `json:"gate"`
	BeforeHash    string                 `json:"beforeHash"`
	AfterHash     string                 `json:"afterHash"`
	FixturesHash  string                 `json:"fixturesHash"`
	Fixtures      int                    `json:"fixtures"`
	Results       []comparisonResultView `json:"results"`
	Text          string                 `json:"text"`
}

func comparisonViewOf(comparison *verify.Comparison) comparisonView {
	view := comparisonView{
		SchemaVersion: comparison.SchemaVersion,
		Gate:          comparison.Gate,
		BeforeHash:    comparison.BeforeHash,
		AfterHash:     comparison.AfterHash,
		FixturesHash:  comparison.FixturesHash,
		Fixtures:      comparison.Fixtures,
		Results:       make([]comparisonResultView, 0, len(comparison.Results)),
		Text:          comparison.Text(),
	}
	for _, result := range comparison.Results {
		view.Results = append(view.Results, comparisonResultView{
			Name:        result.Name,
			Status:      result.Status,
			OutputText:  string(result.Output),
			Differences: result.Differences,
			Error:       result.Error,
			Errors:      result.Errors,
			Trace:       result.Trace,
		})
	}
	return view
}

// verifyPrograms compares two programs, each by JSON shape, on the fixture list
// and returns the comparison.
func verifyPrograms(beforeJSON, afterJSON, fixturesJSON string) string {
	fixtures, err := fixturesFromJSON(fixturesJSON)
	if err != nil {
		return refused(err)
	}
	comparison, err := verify.CompareJSON([]byte(beforeJSON), []byte(afterJSON), fixtures)
	if err != nil {
		return refused(err)
	}
	return encodeOut(comparisonViewOf(comparison))
}

// optimizeProposalView is an optimize proposal with the candidate as canonical
// JSON text instead of an embedded JSON value, for the same reason as
// comparisonResultView, plus the text summary.
type optimizeProposalView struct {
	SchemaVersion int                   `json:"schemaVersion"`
	Before        optimize.Stats        `json:"before"`
	After         optimize.Stats        `json:"after"`
	Passes        []optimize.PassResult `json:"passes"`
	CandidateText string                `json:"candidateText,omitempty"`
	Text          string                `json:"text"`
}

type optimizeView struct {
	SchemaVersion int                  `json:"schemaVersion"`
	Proposal      optimizeProposalView `json:"proposal"`
	Verification  comparisonView       `json:"verification"`
}

// optimizeSpec proposes conservative rewrites for one chainr spec and verifies
// the candidate against the original on the fixtures, the way goltverify
// -optimize does: a proposal without a candidate is compared with itself.
func optimizeSpec(specJSON, fixturesJSON string) string {
	fixtures, err := fixturesFromJSON(fixturesJSON)
	if err != nil {
		return refused(err)
	}
	proposal, err := optimize.ProposeJSON([]byte(specJSON), optimize.Options{})
	if err != nil {
		return refused(err)
	}
	after := []byte(specJSON)
	var candidateText string
	if proposal.Candidate != nil {
		encoded, err := golt.CanonicalJSON(proposal.Candidate)
		if err != nil {
			return refused(err)
		}
		after = encoded
		candidateText = string(encoded)
	}
	comparison, err := verify.CompareJSON([]byte(specJSON), after, fixtures)
	if err != nil {
		return refused(err)
	}
	return encodeOut(optimizeView{
		SchemaVersion: optimize.SchemaVersion,
		Proposal: optimizeProposalView{
			SchemaVersion: proposal.SchemaVersion,
			Before:        proposal.Before,
			After:         proposal.After,
			Passes:        proposal.Passes,
			CandidateText: candidateText,
			Text:          proposal.Text(),
		},
		Verification: comparisonViewOf(comparison),
	})
}

// liftProposalView is a lift proposal with the candidate table as canonical
// JSON text and the text summary beside the typed fields.
type liftProposalView struct {
	SchemaVersion int                 `json:"schemaVersion"`
	Liftable      bool                `json:"liftable"`
	Steps         []lift.StepReport   `json:"steps"`
	Rejections    []lift.Rejection    `json:"rejections,omitempty"`
	CandidateText string              `json:"candidateText,omitempty"`
	Metadata      lift.Metadata       `json:"metadata"`
	AdoptionBlock *lift.AdoptionBlock `json:"adoptionBlock,omitempty"`
	Text          string              `json:"text"`
}

type liftView struct {
	SchemaVersion int              `json:"schemaVersion"`
	Proposal      liftProposalView `json:"proposal"`
	Verification  comparisonView   `json:"verification"`
}

// liftSpec proposes a mapping table for one chainr spec and verifies the
// candidate table against the original on the fixtures, the way goltverify
// -lift does: a spec that is not liftable has no candidate and keeps the
// unverified gate because there is nothing to compare.
func liftSpec(specJSON, fixturesJSON string) string {
	fixtures, err := fixturesFromJSON(fixturesJSON)
	if err != nil {
		return refused(err)
	}
	proposal, err := lift.ProposeJSON([]byte(specJSON), lift.Options{})
	if err != nil {
		return refused(err)
	}
	var candidateText string
	var comparison *verify.Comparison
	if proposal.Candidate != nil {
		encoded, err := golt.CanonicalJSON(proposal.Candidate)
		if err != nil {
			return refused(err)
		}
		candidateText = string(encoded)
		comparison, err = verify.CompareJSON([]byte(specJSON), encoded, fixtures)
		if err != nil {
			return refused(err)
		}
	} else {
		program, err := verify.CompileSpecJSON([]byte(specJSON))
		if err != nil {
			return refused(err)
		}
		comparison, err = verify.Compare(program, program, nil)
		if err != nil {
			return refused(err)
		}
	}
	return encodeOut(liftView{
		SchemaVersion: lift.SchemaVersion,
		Proposal: liftProposalView{
			SchemaVersion: proposal.SchemaVersion,
			Liftable:      proposal.Liftable,
			Steps:         proposal.Steps,
			Rejections:    proposal.Rejections,
			CandidateText: candidateText,
			Metadata:      proposal.Metadata,
			AdoptionBlock: proposal.AdoptionBlock,
			Text:          proposal.Text(),
		},
		Verification: comparisonViewOf(comparison),
	})
}

func main() {
	register := func(name string, fn func(args []js.Value) any) {
		js.Global().Set(name, js.FuncOf(func(_ js.Value, args []js.Value) any { return fn(args) }))
	}

	register("goltCompile", func(args []js.Value) any {
		if len(args) != 1 {
			return encode(reply{Error: "goltCompile needs (spec)"})
		}
		return compile(args[0].String())
	})

	register("goltRun", func(args []js.Value) any {
		if len(args) != 2 {
			return encode(reply{Error: "goltRun needs (spec, input)"})
		}
		return run(args[0].String(), args[1].String())
	})

	register("goltCompileTable", func(args []js.Value) any {
		if len(args) != 1 {
			return encode(reply{Error: "goltCompileTable needs (table)"})
		}
		return compileTable(args[0].String())
	})

	register("goltTrace", func(args []js.Value) any {
		if len(args) != 2 {
			return encode(reply{Error: "goltTrace needs (spec, input)"})
		}
		return trace(args[0].String(), args[1].String())
	})

	register("goltLintSpec", func(args []js.Value) any {
		if len(args) != 1 {
			return encode(reply{Error: "goltLintSpec needs (spec)"})
		}
		return lintSpec(args[0].String())
	})

	register("goltLintTable", func(args []js.Value) any {
		if len(args) != 1 {
			return encode(reply{Error: "goltLintTable needs (table)"})
		}
		return lintTable(args[0].String())
	})

	register("goltWitnesses", func(args []js.Value) any {
		if len(args) != 2 {
			return encode(reply{Error: "goltWitnesses needs (table, input)"})
		}
		return witnesses(args[0].String(), args[1].String())
	})

	register("goltAffectedFixtures", func(args []js.Value) any {
		if len(args) != 3 {
			return encode(reply{Error: "goltAffectedFixtures needs (before, after, input)"})
		}
		return affectedFixtures(args[0].String(), args[1].String(), args[2].String())
	})

	register("goltExplain", func(args []js.Value) any {
		if len(args) != 1 {
			return encode(reply{Error: "goltExplain needs (table)"})
		}
		return explain(args[0].String())
	})

	register("goltGraph", func(args []js.Value) any {
		if len(args) != 1 {
			return encode(reply{Error: "goltGraph needs (table)"})
		}
		return graph(args[0].String())
	})

	register("goltDiff", func(args []js.Value) any {
		if len(args) != 2 {
			return encode(reply{Error: "goltDiff needs (before, after)"})
		}
		return diff(args[0].String(), args[1].String())
	})

	register("goltFixtureRun", func(args []js.Value) any {
		if len(args) != 2 {
			return encode(reply{Error: "goltFixtureRun needs (spec, fixtures)"})
		}
		return fixtureRun(args[0].String(), args[1].String())
	})

	register("goltFixtureWitnesses", func(args []js.Value) any {
		if len(args) != 2 {
			return encode(reply{Error: "goltFixtureWitnesses needs (table, fixtures)"})
		}
		return fixtureWitnesses(args[0].String(), args[1].String())
	})

	register("goltFixtureAffected", func(args []js.Value) any {
		if len(args) != 3 {
			return encode(reply{Error: "goltFixtureAffected needs (before, after, fixtures)"})
		}
		return fixtureAffected(args[0].String(), args[1].String(), args[2].String())
	})

	register("goltVerify", func(args []js.Value) any {
		if len(args) != 3 {
			return encode(reply{Error: "goltVerify needs (before, after, fixtures)"})
		}
		return verifyPrograms(args[0].String(), args[1].String(), args[2].String())
	})

	register("goltOptimize", func(args []js.Value) any {
		if len(args) != 2 {
			return encode(reply{Error: "goltOptimize needs (spec, fixtures)"})
		}
		return optimizeSpec(args[0].String(), args[1].String())
	})

	register("goltLift", func(args []js.Value) any {
		if len(args) != 2 {
			return encode(reply{Error: "goltLift needs (spec, fixtures)"})
		}
		return liftSpec(args[0].String(), args[1].String())
	})

	js.Global().Set("goltVersion", version)

	if ready := js.Global().Get("goltReady"); ready.Type() == js.TypeFunction {
		ready.Invoke()
	}

	// Returning from main ends the Go program and with it every function
	// registered above, so main waits for as long as the page lives.
	select {}
}
