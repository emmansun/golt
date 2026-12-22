package golt

import (
	"fmt"
	"sort"
	"strings"

	"github.com/emmansun/golt/internal/doc"
	"github.com/emmansun/golt/internal/pathelement"
)

// SpecWitnessSchemaVersion is the version of the JSON report [SpecWitnesses]
// encodes to.
const SpecWitnessSchemaVersion = 1

// Reasons a spec target appears under unmeasured in a [SpecWitnessReport].
const (
	// UnmeasuredUnsupportedPath: the rule path uses a star, a constant, a
	// path reference, an explicit index or an alternation the first-step
	// candidate generator does not model.
	UnmeasuredUnsupportedPath = "unsupported-path"
	// UnmeasuredRequiresEarlierSteps: the rule belongs to a step after the
	// first, so it runs on the previous step's output rather than on the input.
	UnmeasuredRequiresEarlierSteps = "requires-earlier-steps"
	// UnmeasuredNoRuleAttribution: the step's operation reports no rule
	// coverage (default, remove, cardinality, sort). It is not a statement
	// that the step's targets are unreachable.
	UnmeasuredNoRuleAttribution = "no-rule-attribution"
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

// UnmeasuredTarget is a spec target the first version does not generate a
// witness for. It is not evidence that the target is unreachable.
type UnmeasuredTarget struct {
	// Step is the 0-based index of the step the target belongs to.
	Step int `json:"step"`
	// Operation is the operation name of that step.
	Operation string `json:"operation"`
	// Rule is the left hand side path of the rule, absent for a step whose
	// operation reports no rules at all.
	Rule string `json:"rule,omitempty"`
	// Reason is unsupported-path, requires-earlier-steps or
	// no-rule-attribution.
	Reason string `json:"reason"`
}

// SpecWitnessReport is the result of [SpecWitnesses]: one witness or gap per
// uncovered rule of the first step that the generator supports, plus the
// targets it cannot measure. All three lists are in step order and spec order
// within a step, and carry no timestamps.
type SpecWitnessReport struct {
	// SchemaVersion is the report shape version, [SpecWitnessSchemaVersion].
	SchemaVersion int `json:"schemaVersion"`
	// Witnesses are traced minimal inputs for uncovered first-step rules.
	Witnesses []SpecWitness `json:"witnesses"`
	// Gaps are uncovered first-step rules whose candidate did not verify.
	Gaps []SpecWitnessGap `json:"gaps,omitempty"`
	// Unmeasured are the targets this version does not generate inputs for.
	Unmeasured []UnmeasuredTarget `json:"unmeasured,omitempty"`
}

// SpecWitnesses compiles a chainr spec and returns minimal witness inputs for
// the rules the supplied fixtures did not exercise.
//
// Coverage is what a traced run reports: a rule is covered when one fixture's
// trace shows the rule matched at least once. Only the first step of the chain
// can be witnessed, because later steps run on the output of the step before
// them; uncovered rules of later steps appear under unmeasured with reason
// requires-earlier-steps. Within the first step, only a rule whose left hand
// side is made of literal keys, escaped literal keys and "[]" wildcards gets a
// candidate input; anything with a star, a constant, a path reference, an
// explicit index or an alternation is listed under unmeasured with reason
// unsupported-path. Steps whose operation reports no rules (default, remove,
// cardinality, sort) are listed with reason no-rule-attribution, which says the
// tool cannot measure them rather than that they are unreachable.
//
// Every candidate is traced through the compiled chain before it is reported; a
// candidate whose trace fails becomes a gap with code trace-failed, and one
// that does not make the target rule match becomes a gap with code
// not-covered. Fixture names must be non-empty and unique, and a fixture whose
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
	for index := 0; index < len(chain.steps); index++ {
		step := chain.steps[index]
		operation := step.operation
		var paths []string
		isShift := false
		switch typed := step.transform.(type) {
		case *shiftTransform:
			isShift = true
			paths = typed.transformer.RulePaths()
		case *modifyTransform:
			paths = typed.transformer.RulePaths()
		default:
			report.Unmeasured = append(report.Unmeasured, UnmeasuredTarget{
				Step:      index,
				Operation: operation,
				Reason:    UnmeasuredNoRuleAttribution,
			})
			continue
		}
		if index > 0 {
			for _, path := range paths {
				if covered[specRuleKey{step: index, rule: path}] {
					continue
				}
				report.Unmeasured = append(report.Unmeasured, UnmeasuredTarget{
					Step:      index,
					Operation: operation,
					Rule:      path,
					Reason:    UnmeasuredRequiresEarlierSteps,
				})
			}
			continue
		}
		candidates, err := firstStepCandidates(entries, paths, isShift)
		if err != nil {
			return nil, err
		}
		for _, candidate := range candidates {
			if covered[specRuleKey{step: 0, rule: candidate.path}] {
				continue
			}
			if !candidate.supported {
				report.Unmeasured = append(report.Unmeasured, UnmeasuredTarget{
					Step:      0,
					Operation: operation,
					Rule:      candidate.path,
					Reason:    UnmeasuredUnsupportedPath,
				})
				continue
			}
			input := witnessInputForSegments(candidate.segments)
			result, err := chain.Trace(input, nil)
			if err != nil {
				report.Gaps = append(report.Gaps, SpecWitnessGap{
					Step:      0,
					Operation: operation,
					Rule:      candidate.path,
					Code:      SpecWitnessTraceFailed,
					Reason:    fmt.Sprintf("trace failed: %v", err),
				})
				continue
			}
			if !traceCoversRule(result, 0, candidate.path) {
				report.Gaps = append(report.Gaps, SpecWitnessGap{
					Step:      0,
					Operation: operation,
					Rule:      candidate.path,
					Code:      SpecWitnessNotCovered,
					Reason:    "generated input did not cover the target when traced",
				})
				continue
			}
			report.Witnesses = append(report.Witnesses, SpecWitness{
				Step:      0,
				Operation: operation,
				Rule:      candidate.path,
				Input:     input,
			})
		}
	}
	return report, nil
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

// witnessCandidate is one rule of the first step with the segments of its
// left hand side. supported is false when some segment cannot be turned into
// concrete input.
type witnessCandidate struct {
	path      string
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

// firstStepCandidates walks the spec of the first step in compiler order and
// pairs every leaf with the rule path the compiled transformer registered.
func firstStepCandidates(entries *doc.Array, paths []string, isShift bool) ([]witnessCandidate, error) {
	if entries == nil || entries.Len() == 0 {
		return nil, &SpecError{Reason: "JOLT Chainr passed an empty JSON array."}
	}
	entryValue, _ := entries.At(0)
	entry, ok := entryValue.(*doc.Object)
	if !ok {
		return nil, &SpecError{Reason: "JOLT ChainrEntry expects a JSON map - Malformed spec at index:0."}
	}
	rawSpec, present := entry.Get("spec")
	if !present {
		return nil, &SpecError{Reason: "JOLT Chainr step 0 has no spec to enumerate rules from."}
	}
	specTree, ok := rawSpec.(*doc.Object)
	if !ok {
		return nil, &SpecError{Reason: "JOLT Chainr step 0 spec must be a map to enumerate rules from."}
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
		return nil, fmt.Errorf("golt: spec witness enumeration found %d rules, the compiled spec has %d", len(candidates), len(paths))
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
			*out = append(*out, witnessCandidate{segments: segments, supported: childSupported})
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
