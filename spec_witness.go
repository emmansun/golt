package golt

import (
	"fmt"
	"sort"
	"strings"

	"github.com/emmansun/golt/internal/doc"
	"github.com/emmansun/golt/internal/pathelement"
	"github.com/emmansun/golt/internal/traversr"
)

// SpecWitnessSchemaVersion is the version of the JSON report [SpecWitnesses]
// encodes to.
const SpecWitnessSchemaVersion = 1

// Reasons a spec target appears under unmeasured in a [SpecWitnessReport].
const (
	// UnmeasuredUnsupportedPath: the rule path uses a star, a constant, a
	// path reference, an explicit index, a transpose or an alternation the
	// candidate generator does not model.
	UnmeasuredUnsupportedPath = "unsupported-path"
	// UnmeasuredRequiresEarlierSteps: the rule belongs to a step after the
	// first, so it runs on the previous step's output rather than on the input
	// and no supported earlier-step mapping could be found to reach it.
	UnmeasuredRequiresEarlierSteps = "requires-earlier-steps"
	// UnmeasuredNoRuleAttribution: the step's operation reports no rule
	// coverage (default, remove, cardinality, sort). It is not a statement
	// that the step's targets are unreachable.
	UnmeasuredNoRuleAttribution = "no-rule-attribution"
	// UnmeasuredBudgetExhausted: the deterministic backward witness search
	// stopped at its chain-depth, candidate or search-state budget before it
	// could either find a witness or rule one out for the target. It is not a
	// statement that the target is unreachable.
	UnmeasuredBudgetExhausted = "budget-exhausted"
)

// Deterministic budgets of the backward chain search that builds inputs for
// rules after the first step. The search never tries more than
// specWitnessMaxChainDepth earlier steps, specWitnessMaxSearchCandidates
// candidate inputs or specWitnessMaxSearchStates distinct intermediate search
// states for one target rule, and visits rules in spec order.
const (
	specWitnessMaxChainDepth       = 8
	specWitnessMaxSearchCandidates = 32
	specWitnessMaxSearchStates     = 256
)

// Codes of a [SpecWitnessGap].
const (
	// SpecWitnessTraceFailed: tracing the generated input failed.
	SpecWitnessTraceFailed = "trace-failed"
	// SpecWitnessNotCovered: the generated input traced cleanly but did not
	// make the target rule match.
	SpecWitnessNotCovered = "not-covered"
)

// FixtureError reports an invalid fixture list or a fixture whose trace failed
// while looking for spec witnesses. Its message carries the invalid-fixture
// prefix, the code the mapping package uses for the same failures.
type FixtureError struct {
	// Fixture is the name of the fixture involved, when the error names one.
	Fixture string
	// Message is the full error text, starting with invalid-fixture.
	Message string
	// Err is the underlying failure, for a fixture whose trace failed.
	Err error
}

func (e *FixtureError) Error() string { return e.Message }

// Unwrap returns the underlying failure, if any.
func (e *FixtureError) Unwrap() error { return e.Err }

// Fixture is one named input document for [SpecWitnesses]. It is the root
// package's own fixture type; mapping.Fixture is unchanged.
type Fixture struct {
	Name  string `json:"name"`
	Input any    `json:"input"`
}

// SpecWitness is one minimal input that makes a rule of a chainr spec match
// when no supplied fixture does. Every reported witness was traced through the
// compiled chain first, so it covers the target it names.
type SpecWitness struct {
	// Step is the 0-based index of the step the rule belongs to.
	Step int `json:"step"`
	// Operation is the operation name of that step.
	Operation string `json:"operation"`
	// Rule is the left hand side path of the rule in the spec.
	Rule string `json:"rule"`
	// Input is the generated minimal input document.
	Input any `json:"input"`
}

// SpecWitnessGap is an uncovered target whose generated candidate could not be
// verified against the compiled chain.
type SpecWitnessGap struct {
	// Step is the 0-based index of the step the rule belongs to.
	Step int `json:"step"`
	// Operation is the operation name of that step.
	Operation string `json:"operation"`
	// Rule is the left hand side path of the rule in the spec.
	Rule string `json:"rule"`
	// Code is trace-failed or not-covered.
	Code string `json:"code"`
	// Reason explains the gap in words.
	Reason string `json:"reason"`
}

// UnmeasuredTarget is a spec target the generator does not produce a witness
// for. It is not evidence that the target is unreachable.
type UnmeasuredTarget struct {
	// Step is the 0-based index of the step the target belongs to.
	Step int `json:"step"`
	// Operation is the operation name of that step.
	Operation string `json:"operation"`
	// Rule is the left hand side path of the rule, absent for a step whose
	// operation reports no rules at all.
	Rule string `json:"rule,omitempty"`
	// Reason is unsupported-path, requires-earlier-steps, budget-exhausted or
	// no-rule-attribution.
	Reason string `json:"reason"`
}

// SpecWitnessReport is the result of [SpecWitnesses]: one witness or gap per
// uncovered rule that the generator supports, plus the targets it cannot
// measure. All three lists are in step order and spec order within a step, and
// carry no timestamps.
//
// Earlier steps are exercised to reach a rule of a later step through a
// deterministic backward search: shift rules are inverted by their literal
// output paths (including a prefix of the required target path), while modify
// and the operations without rule attribution are passed through as guesses.
// Every candidate is still traced end to end, so a guess only becomes a
// witness when the target rule is covered. The search stops after at most 8
// earlier steps, 32 candidate inputs or 256 distinct search states for one
// target; hitting any budget leaves the target under unmeasured with reason
// budget-exhausted. Unsupported
// earlier or target paths stay under unmeasured with reason unsupported-path,
// and a candidate whose trace fails or does not cover the target becomes a gap
// with code trace-failed or not-covered.
type SpecWitnessReport struct {
	// SchemaVersion is the report shape version, [SpecWitnessSchemaVersion].
	SchemaVersion int `json:"schemaVersion"`
	// ReportHash is the canonical hash of the report content: schemaVersion,
	// witnesses, gaps and unmeasured in their reported order, without this
	// field. A caller that confirmed a report can require the same hash before
	// a witness fixture file is written, so an input change between the
	// confirmation and the write is refused instead of written unreviewed.
	ReportHash string `json:"reportHash"`
	// Witnesses are traced minimal inputs for uncovered rules the generator
	// supports.
	Witnesses []SpecWitness `json:"witnesses"`
	// Gaps are uncovered rules whose candidate did not verify.
	Gaps []SpecWitnessGap `json:"gaps,omitempty"`
	// Unmeasured are the targets this version does not generate inputs for.
	Unmeasured []UnmeasuredTarget `json:"unmeasured,omitempty"`
}

// SpecWitnesses compiles a chainr spec and returns minimal witness inputs for
// the rules the supplied fixtures did not exercise. The returned report carries
// a deterministic reportHash of its content; see [SpecWitnessReport.ReportHash].
//
// Coverage is what a traced run reports: a rule is covered when one fixture's
// trace shows the rule matched at least once. The first step gets candidates
// from literal keys, escaped literal keys and "[]" wildcards; rules with a
// star, a constant, a path reference, an explicit index or an alternation are
// listed under unmeasured with reason unsupported-path. Later steps use the
// same candidate shape, inverted backwards through earlier shift rules (and
// passed through modify steps and steps without rule attribution as guesses)
// within the deterministic depth, candidate and search-state budgets. Every
// candidate, including a later-step one, is traced through the compiled chain
// before it is reported; a candidate whose trace fails becomes a gap with code
// trace-failed, and one that does not make the target rule match becomes a gap
// with code not-covered. Steps whose operation reports no rules (default,
// remove, cardinality, sort) are listed with reason no-rule-attribution, which
// says the tool cannot measure them rather than that they are unreachable.
// Fixture names must be non-empty and unique, and a fixture whose
// trace fails is refused with a [FixtureError]; both use the invalid-fixture
// semantics of mapping.Witnesses. The spec and the fixtures are not modified.
func SpecWitnesses(spec any, fixtures []Fixture) (*SpecWitnessReport, error) {
	sorted, err := sortedSpecFixtures(fixtures)
	if err != nil {
		return nil, err
	}
	chain, err := Chain(spec)
	if err != nil {
		return nil, err
	}
	covered := make(map[specRuleKey]bool)
	for _, fixture := range sorted {
		result, err := chain.Trace(fixture.Input, nil)
		if err != nil {
			return nil, &FixtureError{
				Fixture: fixture.Name,
				Message: fmt.Sprintf("invalid-fixture: fixture %q: %v", fixture.Name, err),
				Err:     err,
			}
		}
		for _, rule := range result.Coverage.Rules {
			if rule.Matches > 0 {
				covered[specRuleKey{step: rule.Step, rule: rule.Rule}] = true
			}
		}
	}

	report := &SpecWitnessReport{
		SchemaVersion: SpecWitnessSchemaVersion,
		Witnesses:     make([]SpecWitness, 0),
	}
	entries, _ := spec.(*doc.Array)
	stepInfos := make([]witnessStepInfo, len(chain.steps))
	for index, step := range chain.steps {
		info := witnessStepInfo{operation: step.operation}
		switch typed := step.transform.(type) {
		case *shiftTransform:
			info.isShift = true
			info.paths = typed.transformer.RulePaths()
		case *modifyTransform:
			info.paths = typed.transformer.RulePaths()
		default:
			stepInfos[index] = info
			continue
		}
		candidates, err := stepCandidates(entries, index, info.paths, info.isShift)
		if err != nil {
			return nil, err
		}
		info.candidates = candidates
		stepInfos[index] = info
	}

	for index := range stepInfos {
		info := stepInfos[index]
		if info.candidates == nil {
			report.Unmeasured = append(report.Unmeasured, UnmeasuredTarget{
				Step:      index,
				Operation: info.operation,
				Reason:    UnmeasuredNoRuleAttribution,
			})
			continue
		}
		for _, candidate := range info.candidates {
			if covered[specRuleKey{step: index, rule: candidate.path}] {
				continue
			}
			if !candidate.supported {
				report.Unmeasured = append(report.Unmeasured, UnmeasuredTarget{
					Step:      index,
					Operation: info.operation,
					Rule:      candidate.path,
					Reason:    UnmeasuredUnsupportedPath,
				})
				continue
			}
			if index == 0 {
				verifySpecWitnessCandidate(report, chain, index, info.operation, candidate.path, witnessInputForSegments(candidate.segments))
				continue
			}
			witnessSpecLaterRule(report, chain, stepInfos, index, info.operation, candidate)
		}
	}
	hash, err := specWitnessReportHash(report)
	if err != nil {
		return nil, err
	}
	report.ReportHash = hash
	return report, nil
}

// specWitnessReportHash returns the canonical hash of a witness report without
// its reportHash field. Empty gaps and unmeasured lists are hashed as empty
// arrays and an unmeasured target without a rule omits the rule member, so the
// hash depends only on the report content in its reported order.
func specWitnessReportHash(report *SpecWitnessReport) (string, error) {
	witnesses := doc.NewArray()
	for _, witness := range report.Witnesses {
		object := doc.NewObject()
		object.Set("step", witness.Step)
		object.Set("operation", witness.Operation)
		object.Set("rule", witness.Rule)
		object.Set("input", witness.Input)
		witnesses.Append(object)
	}
	gaps := doc.NewArray()
	for _, gap := range report.Gaps {
		object := doc.NewObject()
		object.Set("step", gap.Step)
		object.Set("operation", gap.Operation)
		object.Set("rule", gap.Rule)
		object.Set("code", gap.Code)
		object.Set("reason", gap.Reason)
		gaps.Append(object)
	}
	unmeasured := doc.NewArray()
	for _, target := range report.Unmeasured {
		object := doc.NewObject()
		object.Set("step", target.Step)
		object.Set("operation", target.Operation)
		if target.Rule != "" {
			object.Set("rule", target.Rule)
		}
		object.Set("reason", target.Reason)
		unmeasured.Append(object)
	}
	payload := doc.NewObject()
	payload.Set("schemaVersion", report.SchemaVersion)
	payload.Set("witnesses", witnesses)
	payload.Set("gaps", gaps)
	payload.Set("unmeasured", unmeasured)
	return CanonicalHash(payload)
}

// witnessStepInfo holds the stable target order of one attributable step.
type witnessStepInfo struct {
	operation  string
	paths      []string
	candidates []witnessCandidate
	isShift    bool
}

// witnessSpecLaterRule searches the earlier steps for an input that reaches a
// rule of a later step. The search is deterministic and bounded; the compiled
// chain is always the authority on whether a candidate covers the target.
func witnessSpecLaterRule(report *SpecWitnessReport, chain *Chainr, steps []witnessStepInfo, step int, operation string, target witnessCandidate) {
	if step > specWitnessMaxChainDepth {
		report.Unmeasured = append(report.Unmeasured, UnmeasuredTarget{
			Step:      step,
			Operation: operation,
			Rule:      target.path,
			Reason:    UnmeasuredBudgetExhausted,
		})
		return
	}
	state := &witnessSearchState{
		seen:    make(map[string]bool),
		visited: make(map[string]bool),
	}
	state.resolveBack(steps, step-1, target.segments)
	var firstGap *SpecWitnessGap
	for _, input := range state.candidates {
		result, err := chain.Trace(input, nil)
		if err != nil {
			if firstGap == nil {
				firstGap = &SpecWitnessGap{
					Step:      step,
					Operation: operation,
					Rule:      target.path,
					Code:      SpecWitnessTraceFailed,
					Reason:    fmt.Sprintf("trace failed: %v", err),
				}
			}
			continue
		}
		if traceCoversRule(result, step, target.path) {
			report.Witnesses = append(report.Witnesses, SpecWitness{
				Step:      step,
				Operation: operation,
				Rule:      target.path,
				Input:     input,
			})
			return
		}
		if firstGap == nil {
			firstGap = &SpecWitnessGap{
				Step:      step,
				Operation: operation,
				Rule:      target.path,
				Code:      SpecWitnessNotCovered,
				Reason:    "generated input did not cover the target when traced",
			}
		}
	}
	if state.budget {
		report.Unmeasured = append(report.Unmeasured, UnmeasuredTarget{
			Step:      step,
			Operation: operation,
			Rule:      target.path,
			Reason:    UnmeasuredBudgetExhausted,
		})
		return
	}
	if state.unsupported {
		report.Unmeasured = append(report.Unmeasured, UnmeasuredTarget{
			Step:      step,
			Operation: operation,
			Rule:      target.path,
			Reason:    UnmeasuredUnsupportedPath,
		})
		return
	}
	if firstGap != nil {
		report.Gaps = append(report.Gaps, *firstGap)
		return
	}
	report.Unmeasured = append(report.Unmeasured, UnmeasuredTarget{
		Step:      step,
		Operation: operation,
		Rule:      target.path,
		Reason:    UnmeasuredRequiresEarlierSteps,
	})
}

// witnessSearchState accumulates the deterministic output of the backward
// search: at most the configured number of distinct candidates, plus the
// reasons a branch could not be modeled. visited deduplicates intermediate
// (step, required path) states so repeated branches cannot re-explore the same
// subtree, and states caps the total distinct states visited.
type witnessSearchState struct {
	candidates  []any
	seen        map[string]bool
	visited     map[string]bool
	states      int
	unsupported bool
	budget      bool
}

// resolveBack walks from the step before the target towards the chain input.
// required is the path that the document after step must contain. Shift rules
// whose literal output path matches required (or is a prefix of it) rewrite
// required to their input path; other attributable and non-attributable steps
// are passed through as guesses that the trace will verify or reject.
func (s *witnessSearchState) resolveBack(steps []witnessStepInfo, step int, required []witnessSegment) {
	if s.budget {
		return
	}
	if step < 0 {
		s.addCandidate(witnessInputForSegments(required))
		return
	}
	visitKey := witnessSearchStateKey(step, required)
	if s.visited[visitKey] {
		return
	}
	if s.states >= specWitnessMaxSearchStates {
		s.budget = true
		return
	}
	s.states++
	s.visited[visitKey] = true
	info := steps[step]
	if info.candidates == nil {
		s.resolveBack(steps, step-1, required)
		return
	}
	if !info.isShift {
		s.resolveBack(steps, step-1, required)
		return
	}
	matched := false
	for _, rule := range info.candidates {
		for _, output := range rule.outputs {
			if !output.supported {
				s.unsupported = true
				continue
			}
			if remainder, ok := segmentsPrefix(output.segments, required); ok {
				matched = true
				if !rule.supported {
					s.unsupported = true
					continue
				}
				s.resolveBack(steps, step-1, appendSegments(rule.segments, remainder))
				continue
			}
			if _, ok := segmentsPrefix(required, output.segments); ok {
				matched = true
				if !rule.supported {
					s.unsupported = true
					continue
				}
				s.resolveBack(steps, step-1, rule.segments)
			}
		}
	}
	if !matched {
		// A pass-through guess still produces a traced candidate, which reports
		// a not-covered gap instead of hiding the step from the search.
		s.resolveBack(steps, step-1, required)
	}
}

// witnessSearchStateKey names one intermediate search state by its step and
// required path. Literal keys are length-prefixed so keys containing separators
// cannot collide with another path.
func witnessSearchStateKey(step int, required []witnessSegment) string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "%d", step)
	for _, segment := range required {
		if segment.wildcard {
			builder.WriteString("|*")
			continue
		}
		fmt.Fprintf(&builder, "|%d:%s", len(segment.key), segment.key)
	}
	return builder.String()
}

func (s *witnessSearchState) addCandidate(input any) {
	key := renderWitnessInput(input)
	if s.seen[key] {
		return
	}
	if len(s.candidates) >= specWitnessMaxSearchCandidates {
		s.budget = true
		return
	}
	s.seen[key] = true
	s.candidates = append(s.candidates, input)
}

// segmentsPrefix reports whether prefix is a path prefix of full. Wildcards
// only match wildcards, because an explicit literal key cannot be guaranteed to
// equal the array element an earlier wildcard writes.
func segmentsPrefix(prefix, full []witnessSegment) ([]witnessSegment, bool) {
	if len(prefix) > len(full) {
		return nil, false
	}
	for index := range prefix {
		if prefix[index].wildcard != full[index].wildcard {
			return nil, false
		}
		if !prefix[index].wildcard && prefix[index].key != full[index].key {
			return nil, false
		}
	}
	return full[len(prefix):], true
}

func appendSegments(left, right []witnessSegment) []witnessSegment {
	joined := make([]witnessSegment, 0, len(left)+len(right))
	joined = append(joined, left...)
	joined = append(joined, right...)
	return joined
}

// verifySpecWitnessCandidate traces one candidate for a target rule and records
// either the witness or the gap that explains why it did not verify.
func verifySpecWitnessCandidate(report *SpecWitnessReport, chain *Chainr, step int, operation, rule string, input any) {
	result, err := chain.Trace(input, nil)
	if err != nil {
		report.Gaps = append(report.Gaps, SpecWitnessGap{
			Step:      step,
			Operation: operation,
			Rule:      rule,
			Code:      SpecWitnessTraceFailed,
			Reason:    fmt.Sprintf("trace failed: %v", err),
		})
		return
	}
	if !traceCoversRule(result, step, rule) {
		report.Gaps = append(report.Gaps, SpecWitnessGap{
			Step:      step,
			Operation: operation,
			Rule:      rule,
			Code:      SpecWitnessNotCovered,
			Reason:    "generated input did not cover the target when traced",
		})
		return
	}
	report.Witnesses = append(report.Witnesses, SpecWitness{
		Step:      step,
		Operation: operation,
		Rule:      rule,
		Input:     input,
	})
}

// SpecWitnessesJSON is SpecWitnesses for the JSON text of a chainr spec.
func SpecWitnessesJSON(data []byte, fixtures []Fixture) (*SpecWitnessReport, error) {
	spec, err := Decode(data)
	if err != nil {
		return nil, fmt.Errorf("golt: decoding spec: %w", err)
	}
	return SpecWitnesses(spec, fixtures)
}

// Text renders a spec witness report as a compact summary.
func (r *SpecWitnessReport) Text() string {
	var builder strings.Builder
	if len(r.Witnesses) == 0 && len(r.Gaps) == 0 && len(r.Unmeasured) == 0 {
		return "witnesses: none\n"
	}
	fmt.Fprintf(&builder, "witnesses: %d\n", len(r.Witnesses))
	for _, witness := range r.Witnesses {
		fmt.Fprintf(&builder, "  step %d %s %s: %s\n",
			witness.Step, witness.Operation, witness.Rule, renderWitnessInput(witness.Input))
	}
	if len(r.Unmeasured) > 0 {
		fmt.Fprintf(&builder, "unmeasured: %d\n", len(r.Unmeasured))
		for _, target := range r.Unmeasured {
			if target.Rule == "" {
				fmt.Fprintf(&builder, "  step %d %s: %s\n", target.Step, target.Operation, target.Reason)
			} else {
				fmt.Fprintf(&builder, "  step %d %s %s: %s\n", target.Step, target.Operation, target.Rule, target.Reason)
			}
		}
	}
	if len(r.Gaps) > 0 {
		fmt.Fprintf(&builder, "gaps: %d\n", len(r.Gaps))
		for _, gap := range r.Gaps {
			fmt.Fprintf(&builder, "  step %d %s %s (%s): %s\n",
				gap.Step, gap.Operation, gap.Rule, gap.Code, gap.Reason)
		}
	}
	return builder.String()
}

// specRuleKey names one rule of one step.
type specRuleKey struct {
	step int
	rule string
}

// witnessSegment is one step of a rule path that a candidate input is built
// from: a literal member key, or an array wildcard that a one element array
// satisfies.
type witnessSegment struct {
	key      string
	wildcard bool
}

// witnessCandidate is one rule of a step with the segments of its left hand
// side and, for shift, the literal output paths the rule writes. supported is
// false when some segment of the left hand side cannot be turned into concrete
// input.
type witnessCandidate struct {
	path      string
	segments  []witnessSegment
	supported bool
	outputs   []witnessOutput
}

// witnessOutput is one right hand side write path of a shift rule. supported
// is false when the path uses references or other computed elements that the
// backward search does not model.
type witnessOutput struct {
	segments  []witnessSegment
	supported bool
}

// sortedSpecFixtures validates fixture names and returns the fixtures in name
// order, the order mapping.Witnesses traces them in.
func sortedSpecFixtures(fixtures []Fixture) ([]Fixture, error) {
	seen := make(map[string]bool, len(fixtures))
	for _, fixture := range fixtures {
		if fixture.Name == "" {
			return nil, &FixtureError{Message: "invalid-fixture: fixture name must not be empty"}
		}
		if seen[fixture.Name] {
			return nil, &FixtureError{
				Fixture: fixture.Name,
				Message: fmt.Sprintf("invalid-fixture: duplicate fixture name %q", fixture.Name),
			}
		}
		seen[fixture.Name] = true
	}
	sorted := append([]Fixture(nil), fixtures...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
	return sorted, nil
}

// stepCandidates walks the spec of one step in compiler order and pairs every
// leaf with the rule path the compiled transformer registered.
func stepCandidates(entries *doc.Array, step int, paths []string, isShift bool) ([]witnessCandidate, error) {
	if entries == nil || entries.Len() == 0 {
		return nil, &SpecError{Reason: "JOLT Chainr passed an empty JSON array."}
	}
	entryValue, _ := entries.At(step)
	entry, ok := entryValue.(*doc.Object)
	if !ok {
		return nil, &SpecError{Reason: fmt.Sprintf("JOLT ChainrEntry expects a JSON map - Malformed spec at index:%d.", step)}
	}
	rawSpec, present := entry.Get("spec")
	if !present {
		return nil, &SpecError{Reason: fmt.Sprintf("JOLT Chainr step %d has no spec to enumerate rules from.", step)}
	}
	specTree, ok := rawSpec.(*doc.Object)
	if !ok {
		return nil, &SpecError{Reason: fmt.Sprintf("JOLT Chainr step %d spec must be a map to enumerate rules from.", step)}
	}
	candidates := make([]witnessCandidate, 0, len(paths))
	var err error
	if isShift {
		err = collectShiftCandidates(specTree, nil, true, &candidates)
	} else {
		err = collectModifyCandidates(specTree, nil, true, &candidates)
	}
	if err != nil {
		return nil, err
	}
	if len(candidates) != len(paths) {
		return nil, fmt.Errorf("golt: spec witness enumeration for step %d found %d rules, the compiled spec has %d", step, len(candidates), len(paths))
	}
	for index := range candidates {
		candidates[index].path = paths[index]
	}
	return candidates, nil
}

// collectShiftCandidates walks one shift spec map the way the shift compiler
// does: split "|" keys, treat every map on the right hand side as a composite,
// and record each leaf in depth-first spec order.
func collectShiftCandidates(specTree *doc.Object, parent []witnessSegment, supported bool, out *[]witnessCandidate) error {
	for _, rawLhs := range specTree.Keys() {
		rawRhs, _ := specTree.Get(rawLhs)
		for _, key := range splitShiftCandidateKeys(rawLhs) {
			segment, ok, err := candidateSegment(key)
			if err != nil {
				return err
			}
			segments := append(append([]witnessSegment(nil), parent...), segment)
			childSupported := supported && !strings.Contains(rawLhs, "|") && ok
			if children, isMap := rawRhs.(*doc.Object); isMap {
				if err := collectShiftCandidates(children, segments, childSupported, out); err != nil {
					return err
				}
				continue
			}
			outputs, err := shiftCandidateOutputs(rawRhs)
			if err != nil {
				return err
			}
			*out = append(*out, witnessCandidate{segments: segments, supported: childSupported, outputs: outputs})
		}
	}
	return nil
}

// collectModifyCandidates walks one modify spec map the way the modifier
// compiler does: split "|" keys, strip the mode prefix and "?" suffix, treat a
// non-empty map as a composite and an empty map as a value.
func collectModifyCandidates(specTree *doc.Object, parent []witnessSegment, supported bool, out *[]witnessCandidate) error {
	for _, rawLhs := range specTree.Keys() {
		rawRhs, _ := specTree.Get(rawLhs)
		for _, key := range splitModifyCandidateKeys(rawLhs) {
			segment, ok, err := candidateSegment(modifierCandidateKey(key))
			if err != nil {
				return err
			}
			segments := append(append([]witnessSegment(nil), parent...), segment)
			childSupported := supported && !strings.Contains(rawLhs, "|") && ok
			if children, isMap := rawRhs.(*doc.Object); isMap && children.Len() > 0 {
				if err := collectModifyCandidates(children, segments, childSupported, out); err != nil {
					return err
				}
				continue
			}
			*out = append(*out, witnessCandidate{segments: segments, supported: childSupported})
		}
	}
	return nil
}

// shiftCandidateOutputs parses the literal write paths of one shift rule leaf
// the way the shift compiler does. A computed path stays in the list with
// supported false so the search can report it as unmeasured instead of guessing.
func shiftCandidateOutputs(rhs any) ([]witnessOutput, error) {
	var notations []string
	switch value := rhs.(type) {
	case nil:
		return nil, nil
	case string:
		notations = []string{value}
	case *doc.Array:
		notations = make([]string, 0, value.Len())
		for _, item := range value.Items() {
			text, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("invalid spec, RHS should be a String or array of Strings. Value in question : %v", item)
			}
			notations = append(notations, text)
		}
	default:
		return nil, fmt.Errorf("invalid Shiftr spec RHS.  Should be map, string, or array of strings.  Spec in question : %v", rhs)
	}
	outputs := make([]witnessOutput, 0, len(notations))
	for _, notation := range notations {
		path := "root"
		if strings.TrimSpace(notation) != "" {
			path = "root." + notation
		}
		traversal, err := pathelement.NewTraversal(path, traversr.Shift{})
		if err != nil {
			return nil, err
		}
		output := witnessOutput{supported: true}
		for index, element := range traversal.Elements() {
			if index == 0 {
				if literal, ok := element.(pathelement.Literal); !ok || literal.RawKey() != "root" {
					output.supported = false
				}
				continue
			}
			if literal, ok := element.(pathelement.Literal); ok {
				output.segments = append(output.segments, witnessSegment{key: literal.RawKey()})
				continue
			}
			if element.CanonicalForm() == "[]" {
				output.segments = append(output.segments, witnessSegment{wildcard: true})
				continue
			}
			output.supported = false
		}
		outputs = append(outputs, output)
	}
	return outputs, nil
}

// candidateSegment classifies one spec key as a literal member, an array
// wildcard "[]", or a form no candidate input can spell.
func candidateSegment(rawKey string) (witnessSegment, bool, error) {
	element, err := pathelement.ParseMatchable(rawKey)
	if err != nil {
		return witnessSegment{}, false, err
	}
	if literal, isLiteral := element.(pathelement.Literal); isLiteral {
		return witnessSegment{key: literal.RawKey()}, true, nil
	}
	if element.CanonicalForm() == "[]" {
		return witnessSegment{wildcard: true}, true, nil
	}
	return witnessSegment{}, false, nil
}

// splitShiftCandidateKeys mirrors the shift splitOr: trailing empty keys are
// dropped while more than one key remains.
func splitShiftCandidateKeys(key string) []string {
	parts := strings.Split(key, "|")
	for len(parts) > 1 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}

// splitModifyCandidateKeys mirrors the modifier splitOr: trailing empty keys
// are dropped.
func splitModifyCandidateKeys(key string) []string {
	parts := strings.Split(key, "|")
	for len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}

// modifierCandidateKey mirrors the modifier's newBase key normalization: an
// optional mode prefix and an optional trailing "?" are spec syntax, not part
// of the rule path.
func modifierCandidateKey(rawKey string) string {
	suffix := ""
	if len(rawKey) > 1 {
		suffix = rawKey[len(rawKey)-1:]
	}
	if len(rawKey) > 0 {
		switch rawKey[:1] {
		case "+", "~", "_":
			rawKey = rawKey[1:]
		}
	}
	if suffix == "?" && !strings.HasSuffix(rawKey, "\\?") && len(rawKey) > 0 {
		rawKey = rawKey[:len(rawKey)-1]
	}
	return rawKey
}

// specWitnessScalar is the one scalar a generated spec witness uses where the
// rule does not care about the value.
const specWitnessScalar = "x"

// witnessInputForSegments builds the smallest document that has the given
// path: one member per literal segment and a one element array per wildcard.
func witnessInputForSegments(segments []witnessSegment) any {
	var value any = specWitnessScalar
	for index := len(segments) - 1; index >= 0; index-- {
		if segments[index].wildcard {
			array := doc.NewArray()
			array.Append(value)
			value = array
			continue
		}
		object := doc.NewObject()
		object.Set(segments[index].key, value)
		value = object
	}
	return value
}

// traceCoversRule reports whether a trace shows the rule matched at least once.
func traceCoversRule(result *Trace, step int, rule string) bool {
	for _, coverage := range result.Coverage.Rules {
		if coverage.Step == step && coverage.Rule == rule && coverage.Matches > 0 {
			return true
		}
	}
	return false
}

// renderWitnessInput writes a witness input as compact canonical JSON.
func renderWitnessInput(input any) string {
	encoded, err := CanonicalJSON(input)
	if err != nil {
		return fmt.Sprintf("%v", input)
	}
	return string(encoded)
}
