package golt

import (
	"fmt"
	"strings"

	"github.com/emmansun/golt/internal/doc"
	"github.com/emmansun/golt/internal/trace"
)

// PathSchemaVersion is the version of the JSON report [Trace.ObservePath]
// encodes to.
const PathSchemaVersion = 1

// Kinds of event [Trace.ObservePath] reports.
const (
	// PathEventRuleWrite: a rule of a shift or modify step wrote at or around
	// the observed path.
	PathEventRuleWrite = "rule-write"
	// PathEventUnresolvedWrite: a matched rule tried to write at or around the
	// observed path but could not resolve its output path.
	PathEventUnresolvedWrite = "unresolved-write"
	// PathEventStepChange: a step that reports no rules added, removed or
	// changed the observed path.
	PathEventStepChange = "step-change"
)

// Relations between the observed path and the path an event names.
const (
	// PathRelationExact: the event path is the observed path.
	PathRelationExact = "exact"
	// PathRelationAncestor: the event path is a strict ancestor of the
	// observed path, so the event replaced a subtree that holds it.
	PathRelationAncestor = "ancestor"
	// PathRelationDescendant: the event path is below the observed path, so
	// the event touched part of the subtree the observed path names.
	PathRelationDescendant = "descendant"
)

// PathEvent is one observation of a traced run that touched an observed path.
//
// An event describes what happened during this run only. It is not a complete
// lineage of the final value at the observed path: a later step may rewrite,
// remove or rebuild the path, and a rule event only names the rule that wrote
// at the event path, not the rules behind the value it carried.
type PathEvent struct {
	// Step is the 0-based index of the step the event belongs to.
	Step int `json:"step"`
	// Operation is the operation name of that step.
	Operation string `json:"operation"`
	// Kind is rule-write, unresolved-write or step-change.
	Kind string `json:"kind"`
	// Rule is the left hand side path of the rule that wrote, for rule-write
	// and unresolved-write events.
	Rule string `json:"rule,omitempty"`
	// From is the document path the rule read, for shift rules and unresolved
	// writes; it is absent for a modify rule.
	From string `json:"from,omitempty"`
	// To is the document path written, for rule-write events.
	To string `json:"to,omitempty"`
	// Relation says how the observed path relates to the path that matched:
	// the write target of a rule-write, or the read path when the target does
	// not relate and the read path does; From then Rule for an unresolved
	// write; the change path of a step-change.
	Relation string `json:"relation"`
	// Change is the step change at the matched path, or the nearest ancestor
	// change when the whole subtree was added, removed or replaced. It is
	// absent for unresolved writes.
	Change *Change `json:"change,omitempty"`
	// Attributed is true when the event comes from a rule (shift and
	// modify-*). It is false for a step-change of default, remove, cardinality
	// or sort, which have no rule-level attribution.
	Attributed bool `json:"attributed"`
}

// PathReport is what [Trace.ObservePath] returns: the events of the traced run
// that touched one document path, in step order. Events is never nil, so an
// untouched path encodes as an empty list rather than null.
type PathReport struct {
	// SchemaVersion is the report shape version, [PathSchemaVersion].
	SchemaVersion int `json:"schemaVersion"`
	// Path is the document path the report observed.
	Path string `json:"path"`
	// Events lists the matching events, in step order; within a step, writes
	// come first in write order, then unresolved writes, or the step's changes
	// in change order for a step without rule attribution.
	Events []PathEvent `json:"events"`
}

// ObservePath reports which steps of a traced run wrote at, changed or failed
// to write the given document path, or a parent or child of it.
//
// Shift and modify-* steps are attributed to rules: a write whose target or
// read path is the observed path or a parent or child of it becomes a
// rule-write event, and an unresolved write whose matched path or rule path
// relates to it becomes an unresolved-write event. The other operations
// (default, remove, cardinality, sort) report no rules, so their changes at the
// path or a parent or child of it become step-change events with Attributed
// false.
//
// The report describes this run only: it does not claim a complete line of
// descent for the final value, and a path the run never touched yields an empty
// event list. A nil trace yields an empty report.
func (t *Trace) ObservePath(path string) *PathReport {
	report := &PathReport{
		SchemaVersion: PathSchemaVersion,
		Path:          path,
		Events:        make([]PathEvent, 0),
	}
	if t == nil {
		return report
	}
	for _, step := range t.Steps {
		if stepReportsRules(step.Operation) {
			for _, write := range step.Writes {
				relation, matched, hit := matchPath(path, write.To, write.From)
				if !hit {
					continue
				}
				report.Events = append(report.Events, PathEvent{
					Step:       step.Index,
					Operation:  step.Operation,
					Kind:       PathEventRuleWrite,
					Rule:       write.Rule,
					From:       write.From,
					To:         write.To,
					Relation:   relation,
					Change:     changeAtPath(step.Changes, matched),
					Attributed: true,
				})
			}
			for _, unresolved := range step.Unresolved {
				relation, _, hit := matchPath(path, unresolved.From, unresolved.Rule)
				if !hit {
					continue
				}
				report.Events = append(report.Events, PathEvent{
					Step:       step.Index,
					Operation:  step.Operation,
					Kind:       PathEventUnresolvedWrite,
					Rule:       unresolved.Rule,
					From:       unresolved.From,
					Relation:   relation,
					Attributed: true,
				})
			}
			continue
		}
		for _, change := range step.Changes {
			relation, hit := pathRelation(path, change.Path)
			if !hit {
				continue
			}
			report.Events = append(report.Events, PathEvent{
				Step:       step.Index,
				Operation:  step.Operation,
				Kind:       PathEventStepChange,
				Relation:   relation,
				Change:     cloneChange(change),
				Attributed: false,
			})
		}
	}
	return report
}

// stepReportsRules reports whether an operation records rule-level writes,
// which are the operations whose traces carry Writes and Unresolved.
func stepReportsRules(operation string) bool {
	return operation == "shift" || strings.HasPrefix(operation, "modify-")
}

// matchPath picks the candidate that relates most closely to observed: an
// exact match beats an ancestor and an ancestor beats a descendant, and an
// earlier candidate wins a tie. Empty candidates never match.
func matchPath(observed string, candidates ...string) (relation, path string, hit bool) {
	best := 0
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		candidateRelation, ok := pathRelation(observed, candidate)
		if !ok {
			continue
		}
		rank := relationRank(candidateRelation)
		if !hit || rank > best {
			relation, path, hit, best = candidateRelation, candidate, true, rank
		}
	}
	return relation, path, hit
}

// relationRank orders the relations from closest to furthest.
func relationRank(relation string) int {
	switch relation {
	case PathRelationExact:
		return 3
	case PathRelationAncestor:
		return 2
	default:
		return 1
	}
}

// pathRelation says how event relates to observed: exact, ancestor when event
// is a strict ancestor of observed, descendant when event is below observed.
func pathRelation(observed, event string) (string, bool) {
	if observed == event {
		return PathRelationExact, true
	}
	if isPathPrefix(event, observed) {
		return PathRelationAncestor, true
	}
	if isPathPrefix(observed, event) {
		return PathRelationDescendant, true
	}
	return "", false
}

// isPathPrefix reports whether prefix names path or a path above path. The
// boundary check keeps $.a from matching $.ab and mirrors the coverage rule.
func isPathPrefix(prefix, path string) bool {
	if prefix == trace.Root {
		return strings.HasPrefix(path, trace.Root)
	}
	if !strings.HasPrefix(path, prefix) || len(path) <= len(prefix) {
		return false
	}
	next := path[len(prefix)]
	return next == '.' || next == '['
}

// changeAtPath returns a copy of the change at path, or of the nearest ancestor
// change when the whole subtree was added, removed or replaced. A path with no
// change gets nil.
func changeAtPath(changes []Change, path string) *Change {
	for _, change := range changes {
		if change.Path == path {
			return cloneChange(change)
		}
	}
	best := -1
	for index, change := range changes {
		if isPathPrefix(change.Path, path) && (best < 0 || len(change.Path) > len(changes[best].Path)) {
			best = index
		}
	}
	if best >= 0 {
		return cloneChange(changes[best])
	}
	return nil
}

// cloneChange copies one change so a path report never shares a container with
// the trace it was read from.
func cloneChange(change Change) *Change {
	return &Change{
		Path:   change.Path,
		Kind:   change.Kind,
		Before: doc.Clone(change.Before),
		After:  doc.Clone(change.After),
	}
}

// Text renders a path report as a summary with one header per step.
func (r *PathReport) Text() string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "path: %s\n", r.Path)
	if len(r.Events) == 0 {
		builder.WriteString("events: none\n")
		return builder.String()
	}
	fmt.Fprintf(&builder, "events: %d\n", len(r.Events))
	lastStep := -1
	for _, event := range r.Events {
		if event.Step != lastStep {
			fmt.Fprintf(&builder, "  step %d %s\n", event.Step, event.Operation)
			lastStep = event.Step
		}
		switch event.Kind {
		case PathEventRuleWrite:
			if event.From != "" {
				fmt.Fprintf(&builder, "    rule-write %s: %s -> %s (%s)\n", event.Rule, event.From, event.To, pathEventDetail(event))
			} else {
				fmt.Fprintf(&builder, "    rule-write %s: %s (%s)\n", event.Rule, event.To, pathEventDetail(event))
			}
		case PathEventUnresolvedWrite:
			fmt.Fprintf(&builder, "    unresolved-write %s from %s (%s)\n", event.Rule, event.From, pathEventDetail(event))
		default:
			target := r.Path
			if event.Change != nil {
				target = event.Change.Path
			}
			fmt.Fprintf(&builder, "    step-change %s (%s)\n", target, pathEventDetail(event))
		}
	}
	return builder.String()
}

// pathEventDetail joins the relation and, when the event carries one, the
// change kind of an event.
func pathEventDetail(event PathEvent) string {
	parts := []string{event.Relation}
	if event.Change != nil {
		parts = append(parts, string(event.Change.Kind))
	}
	return strings.Join(parts, ", ")
}
