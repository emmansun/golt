package mapping

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/doc"
)

// Status values a rule, lookup or template diff entry can carry.
const (
	DiffAdded   = "added"
	DiffRemoved = "removed"
	DiffChanged = "changed"
	DiffMoved   = "moved"
	DiffRenamed = "renamed"
)

// TableOptions are the compile options of a mapping table. They do not change
// what the business rules mean, but they decide how the compiled chain is
// shaped, so a diff reports them separately.
type TableOptions struct {
	Mode   string `json:"mode"`
	Dedupe bool   `json:"dedupe"`
}

// RuleDiff describes one business rule difference. Indexes are 0-based rule
// positions after template expansion, the same positions provenance uses.
type RuleDiff struct {
	Status      string        `json:"status"`
	BeforeIndex *int          `json:"beforeIndex,omitempty"`
	AfterIndex  *int          `json:"afterIndex,omitempty"`
	Before      *RuleInfo     `json:"before,omitempty"`
	After       *RuleInfo     `json:"after,omitempty"`
	Changes     []FieldChange `json:"changes,omitempty"`
}

// LookupEntryDiff describes one lookup entry change. A rename is reported only
// when the old and new tables each have exactly one key holding the same value;
// anything less certain is reported as a removal and an addition.
type LookupEntryDiff struct {
	Status string `json:"status"`
	Key    string `json:"key"`
	NewKey string `json:"newKey,omitempty"`
	Before any    `json:"before,omitempty"`
	After  any    `json:"after,omitempty"`
}

// LookupDiff describes one lookup table difference. Entries are reported in the
// order of the side that still has the key (or the new side for a rename), and
// the removed keys follow in their old order.
type LookupDiff struct {
	Name         string            `json:"name"`
	Status       string            `json:"status"`
	Changes      []FieldChange     `json:"changes,omitempty"`
	OrderChanged bool              `json:"orderChanged,omitempty"`
	Entries      []LookupEntryDiff `json:"entries,omitempty"`
}

// TemplateInfo is the readable form of a template definition.
type TemplateInfo struct {
	Params []string `json:"params,omitempty"`
	Rules  []any    `json:"rules"`
}

// TemplateDiff describes one template definition difference. Changes caused by
// an expand rule's arguments show up on the expanded RuleDiff entries as the
// template and with fields; this section reports the definitions themselves.
type TemplateDiff struct {
	Name    string        `json:"name"`
	Status  string        `json:"status"`
	Before  *TemplateInfo `json:"before,omitempty"`
	After   *TemplateInfo `json:"after,omitempty"`
	Changes []FieldChange `json:"changes,omitempty"`
}

// ChainDiff reports how the compiled chain changed. GeneratedOnly is true when
// the spec bytes changed while every business rule, lookup and template stayed
// the same, which means the difference is compiler output rather than intent.
type ChainDiff struct {
	SpecChanged   bool     `json:"specChanged"`
	GeneratedOnly bool     `json:"generatedOnly"`
	BeforeHash    string   `json:"beforeHash"`
	AfterHash     string   `json:"afterHash"`
	BeforeSteps   []string `json:"beforeSteps"`
	AfterSteps    []string `json:"afterSteps"`
}

// TableDiff is the rule-level difference between two mapping tables. Equal is
// true only when options, business rules, lookups, templates and compiled spec
// all match; a change that only moves the compiled output sets
// Chain.GeneratedOnly without making Equal true when options changed.
type TableDiff struct {
	SchemaVersion  int            `json:"schemaVersion"`
	Equal          bool           `json:"equal"`
	OptionsChanged bool           `json:"optionsChanged"`
	BeforeOptions  TableOptions   `json:"beforeOptions"`
	AfterOptions   TableOptions   `json:"afterOptions"`
	Rules          []RuleDiff     `json:"rules"`
	Lookups        []LookupDiff   `json:"lookups"`
	Templates      []TemplateDiff `json:"templates"`
	Chain          ChainDiff      `json:"chain"`
}

// Diff compares two mapping tables at the business rule level. Both tables are
// validated and compiled exactly as [Compile] would, so diffing never accepts a
// table compilation would refuse; generated chain differences are reported in
// Chain instead of being mixed into the rule list.
func Diff(before, after any) (*TableDiff, error) {
	beforeSpec, _, err := build(before)
	if err != nil {
		return nil, enrich(CodeInvalidTable, err, "%v (in before table)", err)
	}
	afterSpec, _, err := build(after)
	if err != nil {
		return nil, enrich(CodeInvalidTable, err, "%v (in after table)", err)
	}
	beforeParsed, err := parseTable(before)
	if err != nil {
		return nil, enrich(CodeInvalidTable, err, "mapping: before table: %v", err)
	}
	afterParsed, err := parseTable(after)
	if err != nil {
		return nil, enrich(CodeInvalidTable, err, "mapping: after table: %v", err)
	}
	beforeHash, err := golt.CanonicalHash(beforeSpec)
	if err != nil {
		return nil, enrich(CodeInternal, err, "mapping: hashing before spec: %v", err)
	}
	afterHash, err := golt.CanonicalHash(afterSpec)
	if err != nil {
		return nil, enrich(CodeInternal, err, "mapping: hashing after spec: %v", err)
	}
	diff := &TableDiff{
		SchemaVersion: SchemaVersion,
		BeforeOptions: tableOptions(beforeParsed),
		AfterOptions:  tableOptions(afterParsed),
		Rules:         diffRuleInfos(ruleInfos(beforeParsed.rules), ruleInfos(afterParsed.rules)),
		Lookups:       diffLookups(beforeParsed, afterParsed),
		Templates:     diffTemplates(beforeParsed, afterParsed),
		Chain: ChainDiff{
			SpecChanged: beforeHash != afterHash,
			BeforeHash:  beforeHash,
			AfterHash:   afterHash,
			BeforeSteps: stepOperations(beforeSpec),
			AfterSteps:  stepOperations(afterSpec),
		},
	}
	diff.OptionsChanged = diff.BeforeOptions != diff.AfterOptions
	businessChanged := len(diff.Rules) > 0 || len(diff.Lookups) > 0 || len(diff.Templates) > 0
	diff.Chain.GeneratedOnly = diff.Chain.SpecChanged && !businessChanged
	diff.Equal = !businessChanged && !diff.OptionsChanged && !diff.Chain.SpecChanged
	return diff, nil
}

// DiffJSON is Diff for the JSON text of two mapping tables.
func DiffJSON(before, after []byte) (*TableDiff, error) {
	beforeTable, err := golt.Decode(before)
	if err != nil {
		return nil, enrich(CodeDecode, err, "mapping: decoding before table: %v", err)
	}
	afterTable, err := golt.Decode(after)
	if err != nil {
		return nil, enrich(CodeDecode, err, "mapping: decoding after table: %v", err)
	}
	return Diff(beforeTable, afterTable)
}

func tableOptions(parsed *mappingTable) TableOptions {
	return TableOptions{Mode: parsed.mode, Dedupe: parsed.dedupe}
}

func canonicalKey(value any) string {
	if encoded, err := golt.CanonicalJSON(value); err == nil {
		return string(encoded)
	}
	if encoded, err := json.Marshal(value); err == nil {
		return string(encoded)
	}
	return fmt.Sprintf("%#v", value)
}

func intPointer(value int) *int {
	return &value
}

func diffRuleInfos(before, after []RuleInfo) []RuleDiff {
	out := make([]RuleDiff, 0)
	if len(before) == 0 && len(after) == 0 {
		return out
	}
	beforeIDs := make([]string, len(before))
	for index, info := range before {
		beforeIDs[index] = ruleIdentity(info)
	}
	afterIDs := make([]string, len(after))
	for index, info := range after {
		afterIDs[index] = ruleIdentity(info)
	}
	matches := lcsMatches(beforeIDs, afterIDs)
	anchorBefore := make([]bool, len(before))
	anchorAfter := make([]bool, len(after))
	for _, match := range matches {
		anchorBefore[match[0]] = true
		anchorAfter[match[1]] = true
	}
	// A rule with the same whole content that moved across an anchor is still
	// the same rule, so match moved rules over the whole table first. Matching
	// only inside a gap would report a rule that jumped over an unchanged
	// neighbour as a removal and an addition.
	movedBeforeToAfter := make(map[int]int)
	movedAfterToBefore := make(map[int]int)
	contentAfter := make(map[string][]int)
	for afterIndex, info := range after {
		if anchorAfter[afterIndex] {
			continue
		}
		key := ruleContentKey(info)
		contentAfter[key] = append(contentAfter[key], afterIndex)
	}
	for beforeIndex, info := range before {
		if anchorBefore[beforeIndex] {
			continue
		}
		key := ruleContentKey(info)
		candidates := contentAfter[key]
		if len(candidates) == 0 {
			continue
		}
		afterIndex := candidates[0]
		contentAfter[key] = candidates[1:]
		movedBeforeToAfter[beforeIndex] = afterIndex
		movedAfterToBefore[afterIndex] = beforeIndex
	}
	prevBefore, prevAfter := 0, 0
	for _, match := range matches {
		out = appendRuleGap(out, before, after, prevBefore, match[0], prevAfter, match[1], movedBeforeToAfter, movedAfterToBefore)
		out = appendMatchedRule(out, before, after, match[0], match[1])
		prevBefore, prevAfter = match[0]+1, match[1]+1
	}
	out = appendRuleGap(out, before, after, prevBefore, len(before), prevAfter, len(after), movedBeforeToAfter, movedAfterToBefore)
	return out
}

func appendMatchedRule(out []RuleDiff, before, after []RuleInfo, beforeIndex, afterIndex int) []RuleDiff {
	changes := ruleFieldChanges(before[beforeIndex], after[afterIndex])
	if len(changes) == 0 {
		return out
	}
	return append(out, changedRuleDiff(before, after, beforeIndex, afterIndex))
}

func changedRuleDiff(before, after []RuleInfo, beforeIndex, afterIndex int) RuleDiff {
	beforeInfo := before[beforeIndex]
	afterInfo := after[afterIndex]
	changes := ruleFieldChanges(beforeInfo, afterInfo)
	status := DiffChanged
	if len(changes) == 0 {
		status = DiffMoved
	}
	return RuleDiff{
		Status:      status,
		BeforeIndex: intPointer(beforeInfo.Index),
		AfterIndex:  intPointer(afterInfo.Index),
		Before:      &beforeInfo,
		After:       &afterInfo,
		Changes:     changes,
	}
}

// appendRuleGap diffs the rules between two anchored rules, skipping rules
// already paired as moved. Remaining rules whose stable half still matches are
// paired as changes, then whatever is left is paired in order, and any surplus
// becomes a removal or an addition. Entries that have an after position are
// emitted in after order, with removals after them in before order.
func appendRuleGap(out []RuleDiff, before, after []RuleInfo, beforeStart, beforeEnd, afterStart, afterEnd int, movedBeforeToAfter, movedAfterToBefore map[int]int) []RuleDiff {
	if beforeStart >= beforeEnd && afterStart >= afterEnd {
		return out
	}
	byAfter := make(map[int]RuleDiff)
	freeAfter := make([]int, 0, afterEnd-afterStart)
	for afterIndex := afterStart; afterIndex < afterEnd; afterIndex++ {
		if beforeIndex, moved := movedAfterToBefore[afterIndex]; moved {
			beforeInfo := before[beforeIndex]
			afterInfo := after[afterIndex]
			byAfter[afterIndex] = RuleDiff{
				Status:      DiffMoved,
				BeforeIndex: intPointer(beforeInfo.Index),
				AfterIndex:  intPointer(afterInfo.Index),
				Before:      &beforeInfo,
				After:       &afterInfo,
			}
			continue
		}
		freeAfter = append(freeAfter, afterIndex)
	}
	freeBefore := make([]int, 0, beforeEnd-beforeStart)
	for beforeIndex := beforeStart; beforeIndex < beforeEnd; beforeIndex++ {
		if _, moved := movedBeforeToAfter[beforeIndex]; moved {
			continue
		}
		freeBefore = append(freeBefore, beforeIndex)
	}

	// A copy whose target, lookup rule whose table or function rule whose name
	// changed has a different identity, but its stable half still names the
	// same rule, so pair those before falling back to positional pairing.
	looseAfter := make(map[string][]int, len(freeAfter))
	for _, afterIndex := range freeAfter {
		key := ruleLooseKey(after[afterIndex])
		looseAfter[key] = append(looseAfter[key], afterIndex)
	}
	type pair struct{ before, after int }
	looseUsedBefore := make(map[int]bool)
	looseUsedAfter := make(map[int]bool)
	var loosePairs []pair
	for _, beforeIndex := range freeBefore {
		key := ruleLooseKey(before[beforeIndex])
		for len(looseAfter[key]) > 0 {
			afterIndex := looseAfter[key][0]
			looseAfter[key] = looseAfter[key][1:]
			if looseUsedAfter[afterIndex] {
				continue
			}
			looseUsedAfter[afterIndex] = true
			looseUsedBefore[beforeIndex] = true
			loosePairs = append(loosePairs, pair{before: beforeIndex, after: afterIndex})
			break
		}
	}
	for _, matched := range loosePairs {
		byAfter[matched.after] = changedRuleDiff(before, after, matched.before, matched.after)
	}

	remainingBefore := make([]int, 0, len(freeBefore))
	for _, beforeIndex := range freeBefore {
		if !looseUsedBefore[beforeIndex] {
			remainingBefore = append(remainingBefore, beforeIndex)
		}
	}
	remainingAfter := make([]int, 0, len(freeAfter))
	for _, afterIndex := range freeAfter {
		if !looseUsedAfter[afterIndex] {
			remainingAfter = append(remainingAfter, afterIndex)
		}
	}
	paired := len(remainingBefore)
	if len(remainingAfter) < paired {
		paired = len(remainingAfter)
	}
	for index := 0; index < paired; index++ {
		byAfter[remainingAfter[index]] = changedRuleDiff(before, after, remainingBefore[index], remainingAfter[index])
	}
	for afterIndex := afterStart; afterIndex < afterEnd; afterIndex++ {
		if entry, present := byAfter[afterIndex]; present {
			out = append(out, entry)
		}
	}
	for _, beforeIndex := range remainingBefore[paired:] {
		beforeInfo := before[beforeIndex]
		out = append(out, RuleDiff{
			Status:      DiffRemoved,
			BeforeIndex: intPointer(beforeInfo.Index),
			Before:      &beforeInfo,
		})
	}
	for _, afterIndex := range remainingAfter[paired:] {
		afterInfo := after[afterIndex]
		out = append(out, RuleDiff{
			Status:     DiffAdded,
			AfterIndex: intPointer(afterInfo.Index),
			After:      &afterInfo,
		})
	}
	return out
}

// lcsMatches returns the index pairs of a longest common subsequence of two
// identity lists. The quadratic table is bounded by matching greedily in order
// for very large tables, where a rule-level diff only needs deterministic
// anchors rather than a mathematically minimal edit script.
func lcsMatches(before, after []string) [][2]int {
	n, m := len(before), len(after)
	if n == 0 || m == 0 {
		return nil
	}
	if int64(n)*int64(m) > 25_000_000 {
		return greedyMatches(before, after)
	}
	width := m + 1
	lengths := make([]int32, (n+1)*width)
	for i := 1; i <= n; i++ {
		row := i * width
		previous := (i - 1) * width
		for j := 1; j <= m; j++ {
			if before[i-1] == after[j-1] {
				lengths[row+j] = lengths[previous+j-1] + 1
			} else if lengths[previous+j] >= lengths[row+j-1] {
				lengths[row+j] = lengths[previous+j]
			} else {
				lengths[row+j] = lengths[row+j-1]
			}
		}
	}
	matches := make([][2]int, 0, lengths[n*width+m])
	i, j := n, m
	for i > 0 && j > 0 {
		if before[i-1] == after[j-1] {
			matches = append(matches, [2]int{i - 1, j - 1})
			i--
			j--
		} else if lengths[(i-1)*width+j] >= lengths[i*width+j-1] {
			i--
		} else {
			j--
		}
	}
	for left, right := 0, len(matches)-1; left < right; left, right = left+1, right-1 {
		matches[left], matches[right] = matches[right], matches[left]
	}
	return matches
}

func greedyMatches(before, after []string) [][2]int {
	positions := make(map[string][]int, len(after))
	for index, id := range after {
		positions[id] = append(positions[id], index)
	}
	next := 0
	matches := make([][2]int, 0)
	for beforeIndex, id := range before {
		for _, afterIndex := range positions[id] {
			if afterIndex >= next {
				matches = append(matches, [2]int{beforeIndex, afterIndex})
				next = afterIndex + 1
				break
			}
		}
	}
	return matches
}

func diffLookups(before, after *mappingTable) []LookupDiff {
	out := make([]LookupDiff, 0)
	seen := make(map[string]bool, len(before.order))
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
		beforeDefinition, beforeExists := before.lookups[name]
		afterDefinition, afterExists := after.lookups[name]
		switch {
		case beforeExists && !afterExists:
			out = append(out, LookupDiff{
				Name:    name,
				Status:  DiffRemoved,
				Entries: allLookupEntries(beforeDefinition, DiffRemoved),
			})
		case !beforeExists && afterExists:
			out = append(out, LookupDiff{
				Name:    name,
				Status:  DiffAdded,
				Entries: allLookupEntries(afterDefinition, DiffAdded),
			})
		default:
			if entryDiff, changed := diffLookup(name, beforeDefinition, afterDefinition); changed {
				out = append(out, entryDiff)
			}
		}
	}
	return out
}

func allLookupEntries(definition *lookupTable, status string) []LookupEntryDiff {
	entries := make([]LookupEntryDiff, 0, len(definition.order))
	for _, key := range definition.order {
		entry := LookupEntryDiff{Status: status, Key: key}
		if status == DiffAdded {
			entry.After = definition.entries[key]
		} else {
			entry.Before = definition.entries[key]
		}
		entries = append(entries, entry)
	}
	return entries
}

func diffLookup(name string, before, after *lookupTable) (LookupDiff, bool) {
	diff := LookupDiff{Name: name, Status: DiffChanged}
	appendFieldChange(&diff.Changes, "reverseOf", emptyAsNil(before.reverseOf), emptyAsNil(after.reverseOf))
	appendFieldChange(&diff.Changes, "normalize", emptySliceAsNil(before.normalize), emptySliceAsNil(after.normalize))

	beforeKeys := make(map[string]bool, len(before.order))
	for _, key := range before.order {
		beforeKeys[key] = true
	}
	afterKeys := make(map[string]bool, len(after.order))
	for _, key := range after.order {
		afterKeys[key] = true
	}
	var removed, added []string
	for _, key := range before.order {
		if !afterKeys[key] {
			removed = append(removed, key)
		}
	}
	for _, key := range after.order {
		if !beforeKeys[key] {
			added = append(added, key)
		}
	}

	// A rename is only asserted when one removed and one added key hold the
	// same value. Duplicated values could be anything, so they stay delete+add.
	removedByValue := make(map[string][]string)
	for _, key := range removed {
		value := canonicalKey(before.entries[key])
		removedByValue[value] = append(removedByValue[value], key)
	}
	addedByValue := make(map[string][]string)
	for _, key := range added {
		value := canonicalKey(after.entries[key])
		addedByValue[value] = append(addedByValue[value], key)
	}
	renamedOld := make(map[string]string)
	renamedNew := make(map[string]string)
	for value, oldKeys := range removedByValue {
		if len(oldKeys) != 1 {
			continue
		}
		newKeys := addedByValue[value]
		if len(newKeys) != 1 {
			continue
		}
		renamedOld[oldKeys[0]] = newKeys[0]
		renamedNew[newKeys[0]] = oldKeys[0]
	}

	// A reverseOf table's entries are derived from the table it names, so when
	// both sides are reverse tables only their definitions are compared; the
	// entry changes are already reported once on the source table.
	if before.reverseOf == "" || after.reverseOf == "" {
		entries := make([]LookupEntryDiff, 0)
		for _, key := range after.order {
			if beforeKeys[key] {
				if !reflect.DeepEqual(before.entries[key], after.entries[key]) {
					entries = append(entries, LookupEntryDiff{
						Status: DiffChanged,
						Key:    key,
						Before: before.entries[key],
						After:  after.entries[key],
					})
				}
				continue
			}
			if oldKey, renamed := renamedNew[key]; renamed {
				entries = append(entries, LookupEntryDiff{
					Status: DiffRenamed,
					Key:    oldKey,
					NewKey: key,
					Before: before.entries[oldKey],
					After:  after.entries[key],
				})
				continue
			}
			entries = append(entries, LookupEntryDiff{Status: DiffAdded, Key: key, After: after.entries[key]})
		}
		for _, key := range before.order {
			if afterKeys[key] {
				continue
			}
			if _, renamed := renamedOld[key]; renamed {
				continue
			}
			entries = append(entries, LookupEntryDiff{Status: DiffRemoved, Key: key, Before: before.entries[key]})
		}
		diff.Entries = entries

		beforeCommon := make([]string, 0, len(before.order))
		for _, key := range before.order {
			if afterKeys[key] {
				beforeCommon = append(beforeCommon, key)
			}
		}
		afterCommon := make([]string, 0, len(after.order))
		for _, key := range after.order {
			if beforeKeys[key] {
				afterCommon = append(afterCommon, key)
			}
		}
		diff.OrderChanged = !stringSlicesEqual(beforeCommon, afterCommon)
	}
	changed := len(diff.Changes) > 0 || len(diff.Entries) > 0 || diff.OrderChanged
	return diff, changed
}

func emptyAsNil(text string) any {
	if text == "" {
		return nil
	}
	return text
}

func emptySliceAsNil(items []string) any {
	if len(items) == 0 {
		return nil
	}
	return append([]string(nil), items...)
}

func stringSlicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for index := range a {
		if a[index] != b[index] {
			return false
		}
	}
	return true
}

func diffTemplates(before, after *mappingTable) []TemplateDiff {
	out := make([]TemplateDiff, 0)
	seen := make(map[string]bool, len(before.templateOrder))
	names := make([]string, 0, len(before.templateOrder)+len(after.templateOrder))
	for _, name := range before.templateOrder {
		names = append(names, name)
		seen[name] = true
	}
	for _, name := range after.templateOrder {
		if !seen[name] {
			names = append(names, name)
		}
	}
	for _, name := range names {
		beforeDefinition, beforeExists := before.templates[name]
		afterDefinition, afterExists := after.templates[name]
		switch {
		case beforeExists && !afterExists:
			info := templateInfo(beforeDefinition)
			out = append(out, TemplateDiff{Name: name, Status: DiffRemoved, Before: &info})
		case !beforeExists && afterExists:
			info := templateInfo(afterDefinition)
			out = append(out, TemplateDiff{Name: name, Status: DiffAdded, After: &info})
		default:
			beforeInfo := templateInfo(beforeDefinition)
			afterInfo := templateInfo(afterDefinition)
			changes := make([]FieldChange, 0)
			appendFieldChange(&changes, "params", emptySliceAsNil(beforeDefinition.params), emptySliceAsNil(afterDefinition.params))
			if templateRulesKey(beforeDefinition.rules) != templateRulesKey(afterDefinition.rules) {
				changes = append(changes, FieldChange{Field: "rules", Before: beforeInfo.Rules, After: afterInfo.Rules})
			}
			if len(changes) > 0 {
				out = append(out, TemplateDiff{
					Name:    name,
					Status:  DiffChanged,
					Before:  &beforeInfo,
					After:   &afterInfo,
					Changes: changes,
				})
			}
		}
	}
	return out
}

func templateInfo(template *mappingTemplate) TemplateInfo {
	info := TemplateInfo{Params: append([]string(nil), template.params...)}
	info.Rules = make([]any, len(template.rules))
	for index, rule := range template.rules {
		info.Rules[index] = doc.Clone(rule)
	}
	return info
}

func templateRulesKey(rules []*doc.Object) string {
	parts := make([]string, len(rules))
	for index, rule := range rules {
		parts[index] = canonicalKey(rule)
	}
	return strings.Join(parts, "\n")
}

func stepOperations(spec *golt.Array) []string {
	steps := make([]string, 0, spec.Len())
	for _, item := range spec.Items() {
		object, ok := item.(*doc.Object)
		if !ok {
			steps = append(steps, "?")
			continue
		}
		rawOperation, _ := object.Get("operation")
		operation, _ := rawOperation.(string)
		steps = append(steps, operation)
	}
	return steps
}

// Text renders the diff as a compact human readable summary. The JSON form is
// the stable interchange format; this text is for review output.
func (d *TableDiff) Text() string {
	var builder strings.Builder
	wroteSection := false
	if len(d.Rules) > 0 {
		fmt.Fprintf(&builder, "rules: %d change(s)\n", len(d.Rules))
		for _, rule := range d.Rules {
			builder.WriteString("  ")
			builder.WriteString(ruleDiffLine(rule))
			builder.WriteByte('\n')
		}
		wroteSection = true
	}
	if len(d.Lookups) > 0 {
		fmt.Fprintf(&builder, "lookups: %d change(s)\n", len(d.Lookups))
		for _, lookup := range d.Lookups {
			fmt.Fprintf(&builder, "  %s lookup %q\n", statusMark(lookup.Status), lookup.Name)
			for _, change := range lookup.Changes {
				fmt.Fprintf(&builder, "    ~ %s: %s -> %s\n", change.Field, formatDiffValue(change.Before), formatDiffValue(change.After))
			}
			if lookup.OrderChanged {
				builder.WriteString("    ~ entry order changed\n")
			}
			for _, entry := range lookup.Entries {
				builder.WriteString("    ")
				builder.WriteString(lookupEntryDiffLine(entry))
				builder.WriteByte('\n')
			}
		}
		wroteSection = true
	}
	if len(d.Templates) > 0 {
		fmt.Fprintf(&builder, "templates: %d change(s)\n", len(d.Templates))
		for _, template := range d.Templates {
			fmt.Fprintf(&builder, "  %s template %q\n", statusMark(template.Status), template.Name)
			for _, change := range template.Changes {
				fmt.Fprintf(&builder, "    ~ %s changed\n", change.Field)
			}
		}
		wroteSection = true
	}
	if d.OptionsChanged {
		fmt.Fprintf(&builder, "options: mode %q -> %q, dedupe %t -> %t\n",
			d.BeforeOptions.Mode, d.AfterOptions.Mode, d.BeforeOptions.Dedupe, d.AfterOptions.Dedupe)
		wroteSection = true
	}
	if d.Chain.SpecChanged {
		note := "business changes"
		if d.Chain.GeneratedOnly {
			note = "generated only"
		}
		fmt.Fprintf(&builder, "chain: spec changed (%s), %d -> %d steps\n", note, len(d.Chain.BeforeSteps), len(d.Chain.AfterSteps))
		fmt.Fprintf(&builder, "  before: [%s]\n", strings.Join(d.Chain.BeforeSteps, " "))
		fmt.Fprintf(&builder, "  after: [%s]\n", strings.Join(d.Chain.AfterSteps, " "))
		wroteSection = true
	}
	if !wroteSection {
		return "no differences\n"
	}
	return builder.String()
}

func statusMark(status string) string {
	switch status {
	case DiffAdded:
		return "+"
	case DiffRemoved:
		return "-"
	case DiffChanged:
		return "~"
	case DiffMoved:
		return ">"
	}
	return "?"
}

func ruleDiffLine(rule RuleDiff) string {
	summary := ""
	if rule.After != nil {
		summary = ruleSummary(*rule.After)
	} else if rule.Before != nil {
		summary = ruleSummary(*rule.Before)
	}
	switch rule.Status {
	case DiffAdded:
		return fmt.Sprintf("+ rule %d: %s", *rule.AfterIndex, summary)
	case DiffRemoved:
		return fmt.Sprintf("- rule %d: %s", *rule.BeforeIndex, summary)
	case DiffMoved:
		return fmt.Sprintf("> rule %d -> %d: %s", *rule.BeforeIndex, *rule.AfterIndex, summary)
	}
	parts := make([]string, 0, len(rule.Changes))
	for _, change := range rule.Changes {
		parts = append(parts, fmt.Sprintf("%s %s -> %s", change.Field, formatDiffValue(change.Before), formatDiffValue(change.After)))
	}
	line := fmt.Sprintf("~ rule %d -> %d: %s", *rule.BeforeIndex, *rule.AfterIndex, strings.Join(parts, ", "))
	if rule.After != nil {
		line += templateSuffix(*rule.After)
	}
	return line
}

func ruleSummary(info RuleInfo) string {
	var summary string
	switch info.Kind {
	case RuleCopy:
		summary = fmt.Sprintf("copy %s -> %s", info.From, info.To)
	case RuleFunction:
		if len(info.Args) > 0 {
			parts := make([]string, 0, len(info.Args))
			for _, arg := range info.Args {
				if arg.From != "" {
					parts = append(parts, arg.From)
				} else if arg.Null {
					parts = append(parts, "null")
				} else {
					parts = append(parts, formatDiffValue(arg.Value))
				}
			}
			summary = fmt.Sprintf("function %s = %s(%s)", info.To, info.Fn, strings.Join(parts, ", "))
		} else {
			summary = fmt.Sprintf("function %s = %s(%s)", info.To, info.Fn, info.From)
		}
	case RuleDefault:
		summary = fmt.Sprintf("default %s = %s", info.To, formatDiffValue(info.Default))
	case RuleDrop:
		summary = fmt.Sprintf("drop %s", info.From)
	case RuleLookup:
		summary = fmt.Sprintf("lookup %s -> %s via %q (unknown %s)", info.From, info.To, info.Lookup, info.Unknown)
		if info.Unknown == "default" {
			summary += fmt.Sprintf(" default %s", formatDiffValue(info.Default))
		}
	}
	return summary + templateSuffix(info)
}

func templateSuffix(info RuleInfo) string {
	if info.Template == "" {
		return ""
	}
	suffix := fmt.Sprintf(" [template %q", info.Template)
	if len(info.With) > 0 {
		suffix += " with " + formatDiffValue(info.With)
	}
	return suffix + "]"
}

func lookupEntryDiffLine(entry LookupEntryDiff) string {
	switch entry.Status {
	case DiffAdded:
		return fmt.Sprintf("+ entry %q = %s", entry.Key, formatDiffValue(entry.After))
	case DiffRemoved:
		return fmt.Sprintf("- entry %q = %s", entry.Key, formatDiffValue(entry.Before))
	case DiffRenamed:
		return fmt.Sprintf("~ entry %q -> %q = %s", entry.Key, entry.NewKey, formatDiffValue(entry.After))
	}
	return fmt.Sprintf("~ entry %q: %s -> %s", entry.Key, formatDiffValue(entry.Before), formatDiffValue(entry.After))
}

func formatDiffValue(value any) string {
	if value == nil {
		return "null"
	}
	if encoded, err := json.Marshal(value); err == nil {
		return string(encoded)
	}
	return fmt.Sprintf("%v", value)
}
