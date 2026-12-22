package golt

import (
	"fmt"

	"github.com/emmansun/golt/internal/doc"
	"github.com/emmansun/golt/internal/trace"
)

// TraceSchemaVersion is the version of the JSON report [Trace] encodes to.
// The report carries it as "schemaVersion" so a consumer can tell which
// report shape it is reading.
const TraceSchemaVersion = 1

// Trace is what one traced run of a Chainr did: every step's input and output,
// the places each step changed, and how often each rule of the steps that can
// report rules matched and wrote.
//
// A trace never shares a container with the document passed in: the input and
// every snapshot are copies, so a caller may still read its own document after
// the run.
type Trace struct {
	// SchemaVersion is the report shape version, [TraceSchemaVersion].
	SchemaVersion int `json:"schemaVersion"`
	// Input is the document the chain was given.
	Input any `json:"input"`
	// Output is the document the chain produced.
	Output any `json:"output"`
	// Steps holds one entry per step, in order.
	Steps []StepTrace `json:"steps"`
	// Coverage reports which rules fired, and which parts of the input no rule
	// claimed.
	Coverage Coverage `json:"coverage"`
}

// StepTrace is one step of a traced run.
type StepTrace struct {
	// Index is the 0-based position of the step in the chain.
	Index int `json:"index"`
	// Operation is the operation name the chainr spec gave the step.
	Operation string `json:"operation"`
	// Input is the document the step received.
	Input any `json:"input"`
	// Output is the document the step produced.
	Output any `json:"output"`
	// Changes lists every place the step added, removed or changed a value.
	Changes []Change `json:"changes"`
	// Writes are the places rules wrote, for the steps that report rules.
	Writes []TraceWrite `json:"writes,omitempty"`
	// Unresolved are writes a matched rule attempted but could not place,
	// because a path reference such as "&3" named a level that was not walked.
	Unresolved []UnresolvedWrite `json:"unresolved,omitempty"`
}

// ChangeKind says how a step changed a document path.
type ChangeKind string

const (
	// ChangeAdded: the path holds a value the step itself added.
	ChangeAdded ChangeKind = "added"
	// ChangeRemoved: the path held a value the step removed.
	ChangeRemoved ChangeKind = "removed"
	// ChangeChanged: the path holds a different value than before.
	ChangeChanged ChangeKind = "changed"
)

// Change is one place a step changed the document.
//
// An added subtree is reported once at the member or element that was added,
// and a removed subtree once at the member or element that was removed; a
// changed value is reported where it differs, down to the scalar. Before is nil
// for an addition and After is nil for a removal.
type Change struct {
	Path   string     `json:"path"`
	Kind   ChangeKind `json:"kind"`
	Before any        `json:"before"`
	After  any        `json:"after"`
}

// TraceWrite is one place a rule wrote a value.
type TraceWrite struct {
	// Rule is the left hand side path of the rule that wrote.
	Rule string `json:"rule"`
	// From is the document path the shift rule read; it is empty for a modify
	// rule, which writes where it matched.
	From string `json:"from,omitempty"`
	// To is the document path written.
	To string `json:"to"`
}

// UnresolvedWrite is a matched rule whose output path could not be resolved.
type UnresolvedWrite struct {
	// Rule is the left hand side path of the rule.
	Rule string `json:"rule"`
	// From is the document path the rule matched.
	From string `json:"from"`
}

// Coverage is what a traced run says about the rules of its steps and the
// input they claimed.
//
// Only the shift and modify-* operations report rules: they walk a spec tree
// against the document. The other operations (default, remove, cardinality and
// sort) still appear in Steps with their snapshots and changes, but contribute
// no RuleCoverage entries.
type Coverage struct {
	// UnmatchedInput lists the leaf paths of the input that the first step did
	// not claim. A leaf under a path a rule claimed counts as covered, because
	// the rule took the whole subtree. Only the first step walks the document
	// the chain was given; later steps walk what the previous one produced, so
	// their paths do not name input locations. The field is nil when the first
	// step does not report rules (default, remove, cardinality, sort or a
	// caller's transform), and empty when it does and every leaf was claimed.
	UnmatchedInput []string `json:"unmatchedInput"`
	// Rules holds the statistics of every rule of every traced step, in step
	// order and spec order within a step.
	Rules []RuleCoverage `json:"rules"`
	// Tables reports entry coverage for the lookup tables a mapping table
	// compiled the chain with, one entry per table, in table order. It is empty
	// for a chain compiled from a hand written spec.
	Tables []TableCoverage `json:"tables,omitempty"`
}

// TableCoverage is what one lookup table's entries did during a traced run.
//
// Entries are reported in the order the lookup table defines them. A runtime
// lookup marks an entry covered when a call matched it; a stock lookup marks an
// entry covered when the generated rule for it claimed input. Fallback rules
// for values that match no entry are not entries and are not reported here.
type TableCoverage struct {
	// Name is the lookup table's name.
	Name string `json:"name"`
	// Mode is how lookup rules reading the table were compiled: "runtime" or
	// "stock".
	Mode string `json:"mode,omitempty"`
	// BusinessRules lists the business rules that read the table, in rule order.
	BusinessRules []int `json:"businessRules,omitempty"`
	// TotalEntries is the number of entries the table defines.
	TotalEntries int `json:"totalEntries"`
	// UsedEntries is the number of entries the run used.
	UsedEntries int `json:"usedEntries"`
	// CoveredEntries lists the entries the run used, in table order.
	CoveredEntries []string `json:"coveredEntries"`
	// UncoveredEntries lists the entries the run never used, in table order.
	UncoveredEntries []string `json:"uncoveredEntries"`
}

// RuleCoverage is what one rule did during a traced run.
type RuleCoverage struct {
	// Step is the 0-based index of the step the rule belongs to.
	Step int `json:"step"`
	// Operation is the operation of that step.
	Operation string `json:"operation"`
	// Rule is the left hand side path of the rule in the spec.
	Rule string `json:"rule"`
	// Matches counts the document levels the rule claimed.
	Matches int `json:"matches"`
	// Writes counts the places the rule wrote. A matched rule may write
	// nothing: a shift leaf with a null right hand side only claims its input,
	// and a modify rule whose mode refused the write leaves the document as it
	// was.
	Writes int `json:"writes"`
	// Unresolved counts writes the rule attempted but could not place.
	Unresolved int `json:"unresolved"`
	// Origin says which business rule or lookup table entry generated the rule,
	// when the chain carries mapping provenance. It is nil for a hand written
	// spec.
	Origin *Origin `json:"origin,omitempty"`
}

// UnusedRules returns the rules that matched nothing during the traced run, in
// the order they appear in Coverage.Rules. For a mapping compiled from a rule
// table these are the business rules the input never exercised.
//
// Generated table rules are reported through Coverage.Tables instead of as
// unused rules: stock lookup entries, fallback rules and compiler helper rules
// are not business rules, and listing hundreds of dictionary entries here
// would hide a business rule the input missed.
func (c Coverage) UnusedRules() []RuleCoverage {
	unused := make([]RuleCoverage, 0)
	for _, rule := range c.Rules {
		if rule.Matches != 0 {
			continue
		}
		if rule.Origin != nil {
			switch rule.Origin.Kind {
			case OriginTableEntry, OriginTableFallback, OriginGenerated:
				continue
			}
		}
		unused = append(unused, rule)
	}
	return unused
}

// Trace runs the chain like Transform and returns a report of what each step
// did: the document before and after the step, the places it changed, and, for
// shift and modify-* steps, the statistics of every rule and of the input the
// rules did not claim.
//
// The document passed in is left untouched: the chain runs on a copy, so the
// trace can show the input and every intermediate document without them
// sharing containers or being rewritten by later steps.
func (c *Chainr) Trace(input any, ctx Context) (*Trace, error) {
	original := doc.Clone(input)
	working := doc.Clone(input)
	report := &Trace{
		SchemaVersion: TraceSchemaVersion,
		Input:         original,
		Steps:         make([]StepTrace, 0, len(c.steps)),
	}
	provenance := c.provenance
	originsByStep := provenance.rulesByStep()
	usedEntries := make(map[TableEntryRef]bool)
	rules := make([]RuleCoverage, 0)
	var matched []string
	firstInstrumented := false
	for index, step := range c.steps {
		before := doc.Clone(working)
		stepTrace := StepTrace{
			Index:     index,
			Operation: step.operation,
			Input:     before,
		}

		var next any
		var recorder *trace.Recorder
		stepOrigins := originsByStep[index]
		switch typed := step.transform.(type) {
		case *shiftTransform:
			rulePaths := typed.transformer.RulePaths()
			recorder = trace.NewRecorder(rulePaths)
			installLookupObserver(recorder, provenance, stepOrigins, rulePaths, index, usedEntries)
			next = typed.transformer.TransformWithRecorder(working, recorder)
		case *modifyTransform:
			rulePaths := typed.transformer.RulePaths()
			recorder = trace.NewRecorder(rulePaths)
			installLookupObserver(recorder, provenance, stepOrigins, rulePaths, index, usedEntries)
			next = typed.transformer.TransformWithRecorder(working, contextObject(ctx), recorder)
		default:
			var err error
			next, err = step.transform.Transform(working, ctx)
			if err != nil {
				return nil, fmt.Errorf("step %d (%s): %w", index, step.operation, err)
			}
		}

		after := doc.Clone(next)
		stepTrace.Output = after
		stepTrace.Changes = diffDocuments(before, after)

		if recorder != nil {
			for _, write := range recorder.Writes() {
				stepTrace.Writes = append(stepTrace.Writes, TraceWrite{
					Rule: write.Rule,
					From: write.From,
					To:   write.To,
				})
			}
			for _, unresolved := range recorder.Unresolved() {
				stepTrace.Unresolved = append(stepTrace.Unresolved, UnresolvedWrite{
					Rule: unresolved.Rule,
					From: unresolved.From,
				})
			}
			for _, stat := range recorder.Rules() {
				coverage := RuleCoverage{
					Step:       index,
					Operation:  step.operation,
					Rule:       stat.Rule,
					Matches:    stat.Matches,
					Writes:     stat.Writes,
					Unresolved: stat.Unresolved,
				}
				if origin := stepOrigins[stat.Rule]; origin != nil {
					coverage.Origin = cloneOrigin(origin)
					if coverage.Origin.Kind == OriginTableEntry && stat.Matches > 0 {
						for _, ref := range coverage.Origin.TableEntries {
							usedEntries[ref] = true
						}
					}
				}
				rules = append(rules, coverage)
			}
			if index == 0 {
				firstInstrumented = true
				matched = recorder.MatchedPaths()
			}
		}

		report.Steps = append(report.Steps, stepTrace)
		working = next
	}

	report.Output = doc.Clone(working)
	report.Coverage.Rules = rules
	if provenance != nil && len(provenance.Tables) > 0 {
		report.Coverage.Tables = describeTables(provenance.Tables, usedEntries)
	}
	if firstInstrumented {
		report.Coverage.UnmatchedInput = unmatchedInput(original, matched)
	}
	return report, nil
}

// installLookupObserver wires provenance's lookup observer to a recorder. Only
// rules whose origin names a table ask the observer, so calls to unrelated
// functions in the same modify step are ignored before any table work.
func installLookupObserver(recorder *trace.Recorder, provenance *Provenance, stepOrigins map[string]*Origin, rulePaths []string, step int, used map[TableEntryRef]bool) {
	if provenance == nil || provenance.ObserveLookup == nil || len(stepOrigins) == 0 {
		return
	}
	paths := append([]string(nil), rulePaths...)
	observer := provenance.ObserveLookup
	recorder.SetCallHook(func(rule int, name string, args []any, result any, present bool) {
		if rule < 0 || rule >= len(paths) {
			return
		}
		rulePath := paths[rule]
		origin := stepOrigins[rulePath]
		if origin == nil || len(origin.Tables) == 0 {
			return
		}
		ref, ok := observer(LookupCall{
			Step:     step,
			Rule:     rulePath,
			Function: name,
			Args:     args,
			Result:   result,
			Present:  present,
		})
		if ok {
			used[ref] = true
		}
	})
}

// describeTables turns the entries a run used into per-table coverage, keeping
// the table's own entry order in both the covered and uncovered lists.
func describeTables(tables []TableOrigin, used map[TableEntryRef]bool) []TableCoverage {
	coverage := make([]TableCoverage, 0, len(tables))
	for _, table := range tables {
		entry := TableCoverage{
			Name:             table.Name,
			Mode:             table.Mode,
			BusinessRules:    append([]int(nil), table.BusinessRules...),
			TotalEntries:     len(table.Entries),
			CoveredEntries:   make([]string, 0),
			UncoveredEntries: make([]string, 0),
		}
		for _, name := range table.Entries {
			if used[TableEntryRef{Table: table.Name, Entry: name}] {
				entry.CoveredEntries = append(entry.CoveredEntries, name)
			} else {
				entry.UncoveredEntries = append(entry.UncoveredEntries, name)
			}
		}
		entry.UsedEntries = len(entry.CoveredEntries)
		coverage = append(coverage, entry)
	}
	return coverage
}
