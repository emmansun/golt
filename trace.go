package golt

import (
	"fmt"

	"github.com/emmansun/golt/internal/doc"
	"github.com/emmansun/golt/internal/trace"
)

// Trace is what one traced run of a Chainr did: every step's input and output,
// the places each step changed, and how often each rule of the steps that can
// report rules matched and wrote.
//
// A trace never shares a container with the document passed in: the input and
// every snapshot are copies, so a caller may still read its own document after
// the run.
type Trace struct {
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
}

// UnusedRules returns the rules that matched nothing during the traced run, in
// the order they appear in Coverage.Rules. For a mapping compiled from a rule
// table these are the rules the input never exercised.
func (c Coverage) UnusedRules() []RuleCoverage {
	unused := make([]RuleCoverage, 0)
	for _, rule := range c.Rules {
		if rule.Matches == 0 {
			unused = append(unused, rule)
		}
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
		Input: original,
		Steps: make([]StepTrace, 0, len(c.steps)),
	}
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
		switch typed := step.transform.(type) {
		case *shiftTransform:
			recorder = trace.NewRecorder(typed.transformer.RulePaths())
			next = typed.transformer.TransformWithRecorder(working, recorder)
		case *modifyTransform:
			recorder = trace.NewRecorder(typed.transformer.RulePaths())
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
				rules = append(rules, RuleCoverage{
					Step:       index,
					Operation:  step.operation,
					Rule:       stat.Rule,
					Matches:    stat.Matches,
					Writes:     stat.Writes,
					Unresolved: stat.Unresolved,
				})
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
	if firstInstrumented {
		report.Coverage.UnmatchedInput = unmatchedInput(original, matched)
	}
	return report, nil
}
