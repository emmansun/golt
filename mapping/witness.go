package mapping

import (
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/emmansun/golt"
	jsondiff "github.com/emmansun/golt/internal/diff"
	"github.com/emmansun/golt/internal/doc"
)

// Kinds a witness or coverage gap can carry.
const (
	// WitnessRule is a business rule gap, located by its expanded rule index.
	WitnessRule = "rule"
	// WitnessTableEntry is a lookup entry gap, located by table and entry key.
	WitnessTableEntry = "table-entry"
)

// Fixture statuses reported by [AffectedFixtures].
const (
	// FixtureChanged: the before and after chains produced different documents.
	FixtureChanged = "changed"
	// FixtureCandidate: the outputs match, but the fixture exercised a changed
	// rule or lookup entry, so it deserves a look. It is a candidate, not a
	// proven impact: the touched rule may produce the same output for this
	// input.
	FixtureCandidate = "candidate"
	// FixtureUnaffected: the outputs match and the fixture touched no changed
	// rule or lookup entry.
	FixtureUnaffected = "unaffected"
)

// Kinds of change an affected fixture touched, and the side of the comparison
// that exercised them.
const (
	MatchRule       = "rule"
	MatchLookup     = "lookup"
	MatchTableEntry = "table-entry"
	SideBefore      = "before"
	SideAfter       = "after"
)

// Witness is one minimal input document that covers a business rule or lookup
// table entry the supplied fixtures did not cover. It is advice, not a fixture
// file: the caller decides whether to keep it. Every reported witness is traced
// through the compiled chain first, so a witness never names a target it does
// not actually cover.
type Witness struct {
	Kind  string `json:"kind"`
	Rule  *int   `json:"rule,omitempty"`
	Table string `json:"table,omitempty"`
	Entry string `json:"entry,omitempty"`
	Input any    `json:"input"`
}

// CoverageGap is a coverage gap that has no witness, either because the target
// cannot be reached by any input (a lookup entry key changed by the table's
// normalize steps, for example) or because tracing the generated input did not
// cover it. Reason says which.
type CoverageGap struct {
	Kind   string `json:"kind"`
	Rule   *int   `json:"rule,omitempty"`
	Table  string `json:"table,omitempty"`
	Entry  string `json:"entry,omitempty"`
	Reason string `json:"reason"`
}

// WitnessReport is the result of [Witnesses]: one witness or gap per business
// rule and lookup entry the supplied fixtures did not exercise, in rule order
// followed by table and entry order. Both lists are deterministic and carry no
// timestamps.
type WitnessReport struct {
	Witnesses []Witness     `json:"witnesses"`
	Gaps      []CoverageGap `json:"gaps,omitempty"`
}

// Fixture is one named input document. The name identifies the fixture in
// reports; fixtures are reported in name order, and names must be non-empty and
// unique.
type Fixture struct {
	Name  string `json:"name"`
	Input any    `json:"input"`
}

// FixtureMatch names a changed rule, lookup table or lookup entry a fixture
// exercised on one side of a before/after comparison.
type FixtureMatch struct {
	Kind  string `json:"kind"`
	Side  string `json:"side"`
	Rule  *int   `json:"rule,omitempty"`
	Table string `json:"table,omitempty"`
	Entry string `json:"entry,omitempty"`
}

// FixtureImpact is what one fixture did under a table change. Matches are
// reported even for a changed fixture, so a report explains why it was
// selected.
type FixtureImpact struct {
	Name    string         `json:"name"`
	Status  string         `json:"status"`
	Matches []FixtureMatch `json:"matches,omitempty"`
}

// FixtureReport is the result of [AffectedFixtures]. Equal repeats the table
// level answer; Fixtures is sorted by fixture name.
type FixtureReport struct {
	Equal    bool            `json:"equal"`
	Fixtures []FixtureImpact `json:"fixtures"`
}

// Witnesses compiles a mapping table and returns minimal witness inputs for the
// business rules and lookup entries the fixtures did not cover. With no
// fixtures every reachable business rule and lookup entry gets a witness.
//
// The witness for a rule is built from its source path (or the source paths of
// its function arguments), using one scalar and one element per array wildcard,
// so the generated document has the smallest shape that reaches the rule. A
// lookup rule or entry witness uses the entry key as the source value; an entry
// whose key is changed by the table's normalize steps cannot match any input
// and is reported as a gap. A function rule whose arguments are all constants
// is reached with an empty object. Default rules are not reported as traced
// rules, so they get no witness.
//
// The table is validated and compiled exactly as [Compile] would, and every
// candidate witness is traced before it is reported; a target whose generated
// input does not cover it becomes a gap instead of a witness. The report is
// derived from the table and fixtures only and never modifies either.
func Witnesses(table any, fixtures []Fixture) (*WitnessReport, error) {
	sorted, err := sortedFixtures(fixtures)
	if err != nil {
		return nil, err
	}
	_, chain, err := build(table)
	if err != nil {
		return nil, err
	}
	parsed, err := parseTable(table)
	if err != nil {
		return nil, err
	}
	exercised := make(map[int]bool, len(parsed.rules))
	usedEntries := make(map[golt.TableEntryRef]bool)
	for _, fixture := range sorted {
		report, err := chain.Trace(fixture.Input, nil)
		if err != nil {
			return nil, fmt.Errorf("mapping: fixture %q: %w", fixture.Name, err)
		}
		collectRuleExercise(report, exercised)
		collectUsedEntries(report, usedEntries)
	}

	report := &WitnessReport{Witnesses: make([]Witness, 0), Gaps: make([]CoverageGap, 0)}
	tableRules := lookupTableRules(parsed)
	for _, rule := range parsed.rules {
		if rule.kind == ruleDefault || exercised[rule.index] {
			continue
		}
		target := witnessTarget{kind: WitnessRule, rule: rule.index}
		verifyWitness(chain, target, witnessInputForRule(rule), report)
	}
	for _, name := range parsed.order {
		rules := tableRules[name]
		if len(rules) == 0 {
			continue
		}
		definition := parsed.lookups[name]
		for _, key := range definition.order {
			if usedEntries[golt.TableEntryRef{Table: name, Entry: key}] {
				continue
			}
			target := witnessTarget{kind: WitnessTableEntry, table: name, entry: key}
			inputKey, ok := lookupEntryInput(definition, key)
			if !ok {
				report.Gaps = append(report.Gaps, target.gap("entry key is changed by the table's normalize steps, so no input reaches it"))
				continue
			}
			verifyWitness(chain, target, addPathValue(doc.NewObject(), rules[0].from.segments, inputKey), report)
		}
	}
	return report, nil
}

// WitnessesJSON is Witnesses for the JSON text of a table.
func WitnessesJSON(data []byte, fixtures []Fixture) (*WitnessReport, error) {
	table, err := golt.Decode(data)
	if err != nil {
		return nil, fmt.Errorf("mapping: decoding table: %w", err)
	}
	return Witnesses(table, fixtures)
}

// AffectedFixtures compares two mapping tables and replays every fixture
// through both chains. A fixture is changed when the two outputs differ; when
// the outputs match but the fixture exercised a changed business rule, lookup
// table definition or lookup entry, it is a candidate for review; otherwise it
// is unaffected.
//
// Changed rules come from [Diff], so rule insertions, removals, moves, field
// changes and template effects are matched the same way. Lookup entries are
// compared on each resolved table, so changes to a forward table also show up
// as entry changes on a table derived with reverseOf. New matches are advisory:
// candidate fixtures are meant to be reviewed, not edited blindly.
//
// The tables are validated and compiled exactly as [Diff] would, and fixtures
// are reported in name order.
func AffectedFixtures(before, after any, fixtures []Fixture) (*FixtureReport, error) {
	sorted, err := sortedFixtures(fixtures)
	if err != nil {
		return nil, err
	}
	tableDiff, err := Diff(before, after)
	if err != nil {
		return nil, err
	}
	_, beforeChain, err := build(before)
	if err != nil {
		return nil, fmt.Errorf("%w (in before table)", err)
	}
	_, afterChain, err := build(after)
	if err != nil {
		return nil, fmt.Errorf("%w (in after table)", err)
	}
	beforeParsed, err := parseTable(before)
	if err != nil {
		return nil, fmt.Errorf("mapping: before table: %w", err)
	}
	afterParsed, err := parseTable(after)
	if err != nil {
		return nil, fmt.Errorf("mapping: after table: %w", err)
	}
	impact := newLookupImpact(beforeParsed, afterParsed)
	report := &FixtureReport{Equal: tableDiff.Equal, Fixtures: make([]FixtureImpact, 0, len(sorted))}
	for _, fixture := range sorted {
		beforeTrace, err := beforeChain.Trace(fixture.Input, nil)
		if err != nil {
			return nil, fmt.Errorf("mapping: fixture %q: before chain: %w", fixture.Name, err)
		}
		afterTrace, err := afterChain.Trace(fixture.Input, nil)
		if err != nil {
			return nil, fmt.Errorf("mapping: fixture %q: after chain: %w", fixture.Name, err)
		}
		matches := collectFixtureMatches(beforeTrace, afterTrace, tableDiff.Rules, impact)
		status := FixtureUnaffected
		if len(jsondiff.Compare(beforeTrace.Output, afterTrace.Output)) > 0 {
			status = FixtureChanged
		} else if len(matches) > 0 {
			status = FixtureCandidate
		}
		report.Fixtures = append(report.Fixtures, FixtureImpact{
			Name:    fixture.Name,
			Status:  status,
			Matches: matches,
		})
	}
	return report, nil
}

// AffectedFixturesJSON is AffectedFixtures for the JSON text of the two tables.
func AffectedFixturesJSON(before, after []byte, fixtures []Fixture) (*FixtureReport, error) {
	beforeTable, err := golt.Decode(before)
	if err != nil {
		return nil, fmt.Errorf("mapping: decoding before table: %w", err)
	}
	afterTable, err := golt.Decode(after)
	if err != nil {
		return nil, fmt.Errorf("mapping: decoding after table: %w", err)
	}
	return AffectedFixtures(beforeTable, afterTable, fixtures)
}

// Text renders a witness report as a compact review summary.
func (r *WitnessReport) Text() string {
	if len(r.Witnesses) == 0 && len(r.Gaps) == 0 {
		return "no coverage gaps\n"
	}
	var builder strings.Builder
	if len(r.Witnesses) > 0 {
		fmt.Fprintf(&builder, "witnesses: %d\n", len(r.Witnesses))
		for _, witness := range r.Witnesses {
			fmt.Fprintf(&builder, "  %s: %s\n", witnessTargetLine(witness.Kind, witness.Rule, witness.Table, witness.Entry), formatDiffValue(witness.Input))
		}
	}
	if len(r.Gaps) > 0 {
		fmt.Fprintf(&builder, "gaps without witness: %d\n", len(r.Gaps))
		for _, gap := range r.Gaps {
			fmt.Fprintf(&builder, "  %s: %s\n", witnessTargetLine(gap.Kind, gap.Rule, gap.Table, gap.Entry), gap.Reason)
		}
	}
	return builder.String()
}

// Text renders a fixture impact report as a compact review summary.
func (r *FixtureReport) Text() string {
	var builder strings.Builder
	if r.Equal {
		builder.WriteString("tables: equal\n")
	} else {
		builder.WriteString("tables: differ\n")
	}
	if len(r.Fixtures) == 0 {
		builder.WriteString("fixtures: none\n")
		return builder.String()
	}
	fmt.Fprintf(&builder, "fixtures: %d\n", len(r.Fixtures))
	for _, fixture := range r.Fixtures {
		fmt.Fprintf(&builder, "  %s %q", fixture.Status, fixture.Name)
		if len(fixture.Matches) > 0 {
			reasons := make([]string, len(fixture.Matches))
			for index, match := range fixture.Matches {
				reasons[index] = fixtureMatchText(match)
			}
			fmt.Fprintf(&builder, ": %s", strings.Join(reasons, ", "))
		}
		builder.WriteByte('\n')
	}
	return builder.String()
}

func witnessTargetLine(kind string, rule *int, table, entry string) string {
	if kind == WitnessTableEntry {
		return fmt.Sprintf("table entry %q %q", table, entry)
	}
	if rule != nil {
		return fmt.Sprintf("rule %d", *rule)
	}
	return kind
}

func fixtureMatchText(match FixtureMatch) string {
	switch match.Kind {
	case MatchRule:
		return fmt.Sprintf("changed rule %d (%s)", *match.Rule, match.Side)
	case MatchLookup:
		return fmt.Sprintf("changed lookup %q (%s)", match.Table, match.Side)
	default:
		return fmt.Sprintf("changed table entry %q %q (%s)", match.Table, match.Entry, match.Side)
	}
}

func sortedFixtures(fixtures []Fixture) ([]Fixture, error) {
	sorted := append([]Fixture(nil), fixtures...)
	seen := make(map[string]bool, len(sorted))
	for _, fixture := range sorted {
		if fixture.Name == "" {
			return nil, fmt.Errorf("mapping: fixture name must not be empty")
		}
		if seen[fixture.Name] {
			return nil, fmt.Errorf("mapping: duplicate fixture name %q", fixture.Name)
		}
		seen[fixture.Name] = true
	}
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
	return sorted, nil
}

// witnessScalar is the one scalar value a generated witness uses where the
// rule does not care about the value. A string is the widest kind: it survives
// path walking, copy, drop and lookup fallbacks.
const witnessScalar = "x"

// addPathValue inserts value at the path segments into existing, creating
// objects for keys and a one element array for each wildcard, and returns the
// updated container. Shared prefixes are merged so several argument paths of
// one rule produce one document.
func addPathValue(existing any, segments []segment, value any) any {
	if len(segments) == 0 {
		return value
	}
	seg := segments[0]
	if seg.wildcard {
		array, ok := existing.(*doc.Array)
		if !ok || array == nil {
			array = doc.NewArray()
		}
		current, present := array.At(0)
		updated := addPathValue(current, segments[1:], value)
		if present {
			array.SetAt(0, updated)
		} else {
			array.Append(updated)
		}
		return array
	}
	object, ok := existing.(*doc.Object)
	if !ok || object == nil {
		object = doc.NewObject()
	}
	current, _ := object.Get(seg.key)
	object.Set(seg.key, addPathValue(current, segments[1:], value))
	return object
}

func witnessInputForRule(rule mappingRule) any {
	switch rule.kind {
	case ruleCopy, ruleDrop:
		return addPathValue(doc.NewObject(), rule.from.segments, witnessScalar)
	case ruleLookup:
		value := witnessScalar
		if key, ok := firstReachableEntry(rule.lookup); ok {
			value = key
		}
		return addPathValue(doc.NewObject(), rule.from.segments, value)
	case ruleFunction:
		if !rule.hasArgs {
			return addPathValue(doc.NewObject(), rule.from.segments, witnessScalar)
		}
		root := any(doc.NewObject())
		added := false
		for _, arg := range rule.args {
			if !arg.isSource {
				continue
			}
			root = addPathValue(root, arg.from.segments, witnessScalar)
			added = true
		}
		if !added {
			return doc.NewObject()
		}
		return root
	}
	return doc.NewObject()
}

func firstReachableEntry(table *lookupTable) (string, bool) {
	for _, key := range table.order {
		if inputKey, ok := lookupEntryInput(table, key); ok {
			return inputKey, true
		}
	}
	return "", false
}

// lookupEntryInput returns the input value that reaches key. Normalization
// steps are idempotent, so an entry is reachable exactly when normalizing its
// key leaves the key unchanged; the key itself is then the input value.
func lookupEntryInput(table *lookupTable, key string) (string, bool) {
	normalized := key
	for _, step := range table.normalize {
		switch step {
		case "trim":
			normalized = strings.TrimSpace(normalized)
		case "lower":
			normalized = strings.ToLower(normalized)
		case "upper":
			normalized = strings.ToUpper(normalized)
		}
	}
	if normalized != key {
		return "", false
	}
	return key, true
}

func lookupTableRules(parsed *mappingTable) map[string][]mappingRule {
	rules := make(map[string][]mappingRule)
	for _, rule := range parsed.rules {
		if rule.kind == ruleLookup {
			rules[rule.lookupName] = append(rules[rule.lookupName], rule)
		}
	}
	return rules
}

type witnessTarget struct {
	kind  string
	rule  int
	table string
	entry string
}

func (t witnessTarget) gap(reason string) CoverageGap {
	gap := CoverageGap{Kind: t.kind, Table: t.table, Entry: t.entry, Reason: reason}
	if t.kind == WitnessRule {
		gap.Rule = intPointer(t.rule)
	}
	return gap
}

func verifyWitness(chain *golt.Chainr, target witnessTarget, input any, report *WitnessReport) {
	trace, err := chain.Trace(input, nil)
	if err != nil {
		report.Gaps = append(report.Gaps, target.gap(fmt.Sprintf("trace failed: %v", err)))
		return
	}
	covered := false
	switch target.kind {
	case WitnessRule:
		covered = ruleExercised(trace, target.rule)
	case WitnessTableEntry:
		covered = entryCovered(trace, target.table, target.entry)
	}
	if !covered {
		report.Gaps = append(report.Gaps, target.gap("generated input did not cover the target when traced"))
		return
	}
	witness := Witness{Kind: target.kind, Table: target.table, Entry: target.entry, Input: input}
	if target.kind == WitnessRule {
		witness.Rule = intPointer(target.rule)
	}
	report.Witnesses = append(report.Witnesses, witness)
}

// ruleExercised reports whether a trace exercised a business rule. Ordinary
// rules are traced through their origin rule entries. Generated helpers count
// only when they belong to this single rule, because a shared helper can match
// while one of the rules it stands for was never reached; the gather copy
// helper (a path ending in ".@") only proves the top level member exists.
// Table entry and fallback rules are left to lookup entry coverage, which is
// reported per table entry instead of per business rule.
func ruleExercised(trace *golt.Trace, index int) bool {
	for _, rule := range trace.Coverage.Rules {
		if rule.Matches == 0 || rule.Origin == nil || !containsInt(rule.Origin.BusinessRules, index) {
			continue
		}
		switch rule.Origin.Kind {
		case golt.OriginRule:
			return true
		case golt.OriginGenerated:
			if len(rule.Origin.BusinessRules) == 1 && !strings.HasSuffix(rule.Rule, ".@") {
				return true
			}
		}
	}
	return false
}

func collectRuleExercise(trace *golt.Trace, exercised map[int]bool) {
	for _, rule := range trace.Coverage.Rules {
		if rule.Matches == 0 || rule.Origin == nil {
			continue
		}
		switch rule.Origin.Kind {
		case golt.OriginRule:
			for _, index := range rule.Origin.BusinessRules {
				exercised[index] = true
			}
		case golt.OriginGenerated:
			if len(rule.Origin.BusinessRules) == 1 && !strings.HasSuffix(rule.Rule, ".@") {
				exercised[rule.Origin.BusinessRules[0]] = true
			}
		}
	}
}

func collectUsedEntries(trace *golt.Trace, used map[golt.TableEntryRef]bool) {
	for _, table := range trace.Coverage.Tables {
		for _, entry := range table.CoveredEntries {
			used[golt.TableEntryRef{Table: table.Name, Entry: entry}] = true
		}
	}
}

func entryCovered(trace *golt.Trace, table, entry string) bool {
	for _, coverage := range trace.Coverage.Tables {
		if coverage.Name != table {
			continue
		}
		for _, covered := range coverage.CoveredEntries {
			if covered == entry {
				return true
			}
		}
	}
	return false
}

func traceUsedAnyEntry(trace *golt.Trace, table string) bool {
	for _, coverage := range trace.Coverage.Tables {
		if coverage.Name == table && len(coverage.CoveredEntries) > 0 {
			return true
		}
	}
	return false
}

func containsInt(values []int, target int) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// lookupImpact records the resolved lookup differences that fixture replay
// checks, independent of the diff report's omission of derived reverse table
// entries.
type lookupImpact struct {
	entries map[string][]changedLookupEntry
	tables  map[string]bool
}

type changedLookupEntry struct {
	beforeKey string
	afterKey  string
}

func newLookupImpact(before, after *mappingTable) *lookupImpact {
	impact := &lookupImpact{
		entries: make(map[string][]changedLookupEntry),
		tables:  make(map[string]bool),
	}
	seen := make(map[string]bool, len(before.order)+len(after.order))
	names := make([]string, 0, len(before.order)+len(after.order))
	for _, name := range before.order {
		names = append(names, name)
		seen[name] = true
	}
	for _, name := range after.order {
		if !seen[name] {
			names = append(names, name)
		}
	}
	for _, name := range names {
		beforeDefinition := before.lookups[name]
		afterDefinition := after.lookups[name]
		switch {
		case beforeDefinition == nil || afterDefinition == nil:
			definition := afterDefinition
			if definition == nil {
				definition = beforeDefinition
			}
			for _, key := range definition.order {
				change := changedLookupEntry{}
				if beforeDefinition != nil {
					change.beforeKey = key
				}
				if afterDefinition != nil {
					change.afterKey = key
				}
				impact.entries[name] = append(impact.entries[name], change)
			}
			continue
		case beforeDefinition.reverseOf != afterDefinition.reverseOf ||
			!stringSlicesEqual(beforeDefinition.normalize, afterDefinition.normalize):
			impact.tables[name] = true
		}
		for _, key := range afterDefinition.order {
			afterValue := afterDefinition.entries[key]
			beforeValue, exists := beforeDefinition.entries[key]
			switch {
			case !exists:
				impact.entries[name] = append(impact.entries[name], changedLookupEntry{afterKey: key})
			case !reflect.DeepEqual(beforeValue, afterValue):
				impact.entries[name] = append(impact.entries[name], changedLookupEntry{beforeKey: key, afterKey: key})
			}
		}
		for _, key := range beforeDefinition.order {
			if _, exists := afterDefinition.entries[key]; !exists {
				impact.entries[name] = append(impact.entries[name], changedLookupEntry{beforeKey: key})
			}
		}
		beforeCommon := make([]string, 0, len(beforeDefinition.order))
		for _, key := range beforeDefinition.order {
			if _, exists := afterDefinition.entries[key]; exists {
				beforeCommon = append(beforeCommon, key)
			}
		}
		afterCommon := make([]string, 0, len(afterDefinition.order))
		for _, key := range afterDefinition.order {
			if _, exists := beforeDefinition.entries[key]; exists {
				afterCommon = append(afterCommon, key)
			}
		}
		if !stringSlicesEqual(beforeCommon, afterCommon) {
			impact.tables[name] = true
		}
	}
	return impact
}

func collectFixtureMatches(beforeTrace, afterTrace *golt.Trace, changedRules []RuleDiff, impact *lookupImpact) []FixtureMatch {
	matches := make([]FixtureMatch, 0)
	seen := make(map[string]bool)
	add := func(match FixtureMatch) {
		key := matchKey(match)
		if seen[key] {
			return
		}
		seen[key] = true
		matches = append(matches, match)
	}
	for _, rule := range changedRules {
		if rule.BeforeIndex != nil && ruleExercised(beforeTrace, *rule.BeforeIndex) {
			index := *rule.BeforeIndex
			add(FixtureMatch{Kind: MatchRule, Side: SideBefore, Rule: &index})
		}
		if rule.AfterIndex != nil && ruleExercised(afterTrace, *rule.AfterIndex) {
			index := *rule.AfterIndex
			add(FixtureMatch{Kind: MatchRule, Side: SideAfter, Rule: &index})
		}
	}
	for table, entries := range impact.entries {
		for _, entry := range entries {
			if entry.beforeKey != "" && entryCovered(beforeTrace, table, entry.beforeKey) {
				add(FixtureMatch{Kind: MatchTableEntry, Side: SideBefore, Table: table, Entry: entry.beforeKey})
			}
			if entry.afterKey != "" && entryCovered(afterTrace, table, entry.afterKey) {
				add(FixtureMatch{Kind: MatchTableEntry, Side: SideAfter, Table: table, Entry: entry.afterKey})
			}
		}
	}
	for table := range impact.tables {
		if traceUsedAnyEntry(beforeTrace, table) {
			add(FixtureMatch{Kind: MatchLookup, Side: SideBefore, Table: table})
		}
		if traceUsedAnyEntry(afterTrace, table) {
			add(FixtureMatch{Kind: MatchLookup, Side: SideAfter, Table: table})
		}
	}
	sort.Slice(matches, func(i, j int) bool { return matchLess(matches[i], matches[j]) })
	return matches
}

func matchKey(match FixtureMatch) string {
	rule := -1
	if match.Rule != nil {
		rule = *match.Rule
	}
	return fmt.Sprintf("%s\x00%s\x00%d\x00%s\x00%s", match.Kind, match.Side, rule, match.Table, match.Entry)
}

func matchLess(a, b FixtureMatch) bool {
	if kindRank(a.Kind) != kindRank(b.Kind) {
		return kindRank(a.Kind) < kindRank(b.Kind)
	}
	if sideRank(a.Side) != sideRank(b.Side) {
		return sideRank(a.Side) < sideRank(b.Side)
	}
	ruleA, ruleB := -1, -1
	if a.Rule != nil {
		ruleA = *a.Rule
	}
	if b.Rule != nil {
		ruleB = *b.Rule
	}
	if ruleA != ruleB {
		return ruleA < ruleB
	}
	if a.Table != b.Table {
		return a.Table < b.Table
	}
	return a.Entry < b.Entry
}

func kindRank(kind string) int {
	switch kind {
	case MatchRule:
		return 0
	case MatchLookup:
		return 1
	default:
		return 2
	}
}

func sideRank(side string) int {
	if side == SideBefore {
		return 0
	}
	return 1
}
