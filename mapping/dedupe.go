package mapping

import (
	"strconv"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/doc"
)

// Staging member names used only between the steps of a deduped stock chain.
// The final shift writes only rule targets, so these never reach the output.
const (
	dedupeInputKey  = "_golt_input"
	dedupeLookupKey = "_golt_dict"
	dedupeCodesKey  = "_golt_codes"
)

// dedupeGroup is one set of lookup rules that share a table, an unknown policy
// and a default value, so one dictionary in the generated chain can map all of
// their source values.
type dedupeGroup struct {
	id          int
	table       string
	unknown     string
	defaultText string
	rules       []mappingRule
}

func (g *dedupeGroup) name() string {
	return "g" + strconv.Itoa(g.id)
}

// dedupePlan is the compile-time plan of a table with "dedupe": true. Only
// lookup rules without array wildcards can share a dictionary, and a group
// with one rule gains nothing from sharing, so it stays an inline expansion.
type dedupePlan struct {
	active    bool
	groups    []*dedupeGroup
	ruleGroup map[int]*dedupeGroup
	rules     []mappingRule
}

func dedupeEligible(rule mappingRule) bool {
	return rule.kind == ruleLookup && rule.from.wildcards == 0 && rule.to.wildcards == 0
}

// planDedupe assigns the eligible lookup rules of a stock table to groups.
// Rules keep their table order in a group, and groups are numbered by the
// first rule that joins them, so the generated spec is deterministic.
func planDedupe(parsed *mappingTable) *dedupePlan {
	plan := &dedupePlan{ruleGroup: make(map[int]*dedupeGroup)}
	if parsed.mode != modeStock || !parsed.dedupe {
		return plan
	}
	type groupKey struct {
		table       string
		unknown     string
		defaultText string
	}
	keyOf := func(rule mappingRule) groupKey {
		defaultText := ""
		if rule.unknown == "default" {
			defaultText, _ = rule.lookupDefault.(string)
		}
		return groupKey{table: rule.lookupName, unknown: rule.unknown, defaultText: defaultText}
	}
	counts := make(map[groupKey]int)
	for _, rule := range parsed.rules {
		if dedupeEligible(rule) {
			counts[keyOf(rule)]++
		}
	}
	byKey := make(map[groupKey]*dedupeGroup)
	for _, rule := range parsed.rules {
		if !dedupeEligible(rule) {
			continue
		}
		key := keyOf(rule)
		if counts[key] < 2 {
			continue
		}
		group := byKey[key]
		if group == nil {
			group = &dedupeGroup{
				id:          len(plan.groups),
				table:       rule.lookupName,
				unknown:     rule.unknown,
				defaultText: key.defaultText,
			}
			byKey[key] = group
			plan.groups = append(plan.groups, group)
		}
		group.rules = append(group.rules, rule)
		plan.rules = append(plan.rules, rule)
		plan.ruleGroup[rule.index] = group
	}
	plan.active = len(plan.groups) > 0
	return plan
}

// gatherNode is one literal source node of the gather step. A leaf carries the
// staging paths of every lookup rule that reads the same source path.
type gatherNode struct {
	keys     []string
	children map[string]*gatherNode
	slots    []string
	rules    []int
	tables   []string
}

func newGatherNode() *gatherNode {
	return &gatherNode{children: make(map[string]*gatherNode)}
}

func (n *gatherNode) locate(segments []segment) *gatherNode {
	node := n
	for _, seg := range segments {
		child := node.children[seg.key]
		if child == nil {
			child = newGatherNode()
			node.keys = append(node.keys, seg.key)
			node.children[seg.key] = child
		}
		node = child
	}
	return node
}

// gatherPlan is the first generated shift and the provenance of its rules.
type gatherPlan struct {
	document *doc.Object
	origins  []golt.RuleOrigin
}

// buildGather builds the shift that copies the whole input document under
// dedupeInputKey and writes each deduped lookup's source value into its slot
// under dedupeLookupKey. A top-level member touched by a lookup rule gets a
// literal branch whose "@" child copies the member and whose nested literal
// children gather the source values; every other top-level member is copied by
// the root "*" rule.
func buildGather(plan *dedupePlan, step int) *gatherPlan {
	gather := &gatherPlan{document: doc.NewObject(), origins: make([]golt.RuleOrigin, 0)}
	gather.document.Set("*", dedupeInputKey+".&")
	addRuleOrigin(&gather.origins, step, rulePath("$", "*"), newOriginBuilder(golt.OriginGenerated).build())

	var topKeys []string
	byTop := make(map[string][]mappingRule)
	for _, rule := range plan.rules {
		top := rule.from.segments[0].key
		if _, exists := byTop[top]; !exists {
			topKeys = append(topKeys, top)
		}
		byTop[top] = append(byTop[top], rule)
	}
	for _, top := range topKeys {
		rules := byTop[top]
		topPath := rulePath("$", rulePathSegment(top))
		branch := doc.NewObject()
		var singleSlots []string
		nested := newGatherNode()
		copyBuilder := newOriginBuilder(golt.OriginGenerated)
		for _, rule := range rules {
			group := plan.ruleGroup[rule.index]
			slot := dedupeLookupKey + "." + group.name() + ".r" + strconv.Itoa(rule.index)
			copyBuilder.addRule(rule.index)
			copyBuilder.addTable(rule.lookupName)
			if len(rule.from.segments) == 1 {
				singleSlots = append(singleSlots, slot)
				continue
			}
			leaf := nested.locate(rule.from.segments[1:])
			leaf.slots = append(leaf.slots, slot)
			leaf.rules = append(leaf.rules, rule.index)
			leaf.tables = append(leaf.tables, rule.lookupName)
		}
		copyPath := dedupeInputKey + "." + top
		if len(singleSlots) > 0 {
			rhs := doc.NewArray()
			rhs.Append(copyPath)
			for _, slot := range singleSlots {
				rhs.Append(slot)
			}
			branch.Set("@", rhs)
		} else {
			branch.Set("@", copyPath)
		}
		addRuleOrigin(&gather.origins, step, rulePath(topPath, "@"), copyBuilder.build())
		for _, key := range nested.keys {
			branch.Set(key, renderGatherNode(nested.children[key], rulePath(topPath, rulePathSegment(key)), step, &gather.origins))
		}
		gather.document.Set(top, branch)
	}
	return gather
}

// renderGatherNode renders one literal subtree of the gather step and records
// the origin of every leaf rule it creates.
func renderGatherNode(node *gatherNode, path string, step int, origins *[]golt.RuleOrigin) any {
	if len(node.keys) == 0 {
		builder := newOriginBuilder(golt.OriginGenerated)
		for _, rule := range node.rules {
			builder.addRule(rule)
		}
		for _, table := range node.tables {
			builder.addTable(table)
		}
		addRuleOrigin(origins, step, path, builder.build())
		return stockWritersValue(node.slots)
	}
	object := doc.NewObject()
	for _, key := range node.keys {
		object.Set(key, renderGatherNode(node.children[key], rulePath(path, rulePathSegment(key)), step, origins))
	}
	return object
}

// buildDictionaryDocument builds the second shift: it keeps dedupeInputKey
// untouched with a root "*" copy and maps every gathered slot through its
// group's dictionary into dedupeCodesKey. The dictionary of a group appears
// once, however many rules read it.
func buildDictionaryDocument(plan *dedupePlan) *doc.Object {
	root := doc.NewObject()
	root.Set("*", "&")
	lookup := doc.NewObject()
	for _, group := range plan.groups {
		table := group.rules[0].lookup
		matches := doc.NewObject()
		writer := dedupeCodesKey + "." + group.name() + ".&2"
		for _, key := range table.order {
			value, _ := table.entries[key].(string)
			entry := doc.NewObject()
			entry.Set("#("+escapeStockHashValue(value)+")", writer)
			matches.Set(escapeStockLiteralKey(key), entry)
		}
		switch group.unknown {
		case "keep":
			fallback := doc.NewObject()
			fallback.Set("@(1)", writer)
			matches.Set("*", fallback)
		case "default":
			fallback := doc.NewObject()
			fallback.Set("#("+escapeStockHashValue(group.defaultText)+")", writer)
			matches.Set("*", fallback)
		}
		slots := doc.NewObject()
		slots.Set("*", matches)
		lookup.Set(group.name(), slots)
	}
	root.Set(dedupeLookupKey, lookup)
	return root
}

// dictionaryOrigins records the origin of every leaf rule in the dictionary
// shift. Each entry rule stands for every rule in its group, so a trace marks
// the entry covered when any of the group's slots matched it.
func dictionaryOrigins(plan *dedupePlan, step int) []golt.RuleOrigin {
	origins := make([]golt.RuleOrigin, 0)
	addRuleOrigin(&origins, step, rulePath("$", "*"), newOriginBuilder(golt.OriginGenerated).build())
	for _, group := range plan.groups {
		table := group.rules[0].lookup
		slotBase := rulePath(rulePath(rulePath("$", dedupeLookupKey), group.name()), "*")
		for _, key := range table.order {
			builder := newOriginBuilder(golt.OriginTableEntry)
			for _, rule := range group.rules {
				builder.addRule(rule.index)
				builder.addTable(group.table)
				builder.addTableEntry(group.table, key)
			}
			value, _ := table.entries[key].(string)
			path := rulePath(rulePath(slotBase, rulePathSegment(key)), "#("+value+")")
			addRuleOrigin(&origins, step, path, builder.build())
		}
		switch group.unknown {
		case "keep":
			builder := newOriginBuilder(golt.OriginTableFallback)
			for _, rule := range group.rules {
				builder.addRule(rule.index)
				builder.addTable(group.table)
			}
			addRuleOrigin(&origins, step, rulePath(slotBase, "*")+".@(1,)", builder.build())
		case "default":
			builder := newOriginBuilder(golt.OriginTableFallback)
			for _, rule := range group.rules {
				builder.addRule(rule.index)
				builder.addTable(group.table)
			}
			addRuleOrigin(&origins, step, rulePath(slotBase, "*")+".#("+group.defaultText+")", builder.build())
		}
	}
	return origins
}

// scatterCodeTargets builds the dedupeCodesKey branch of the main shift. Each
// leaf copies one mapped code to the target of the business rule that reads
// the slot.
func scatterCodeTargets(plan *dedupePlan) *doc.Object {
	codes := doc.NewObject()
	for _, group := range plan.groups {
		groupCodes := doc.NewObject()
		for _, rule := range group.rules {
			groupCodes.Set("r"+strconv.Itoa(rule.index), rule.to.raw)
		}
		codes.Set(group.name(), groupCodes)
	}
	return codes
}

// scatterOrigins records the origin of the scatter rules that copy each mapped
// code to its target.
func scatterOrigins(plan *dedupePlan, step int) []golt.RuleOrigin {
	origins := make([]golt.RuleOrigin, 0)
	for _, group := range plan.groups {
		for _, rule := range group.rules {
			builder := newOriginBuilder(golt.OriginGenerated)
			builder.addRule(rule.index)
			builder.addTable(rule.lookupName)
			path := rulePath(rulePath(rulePath("$", dedupeCodesKey), group.name()), "r"+strconv.Itoa(rule.index))
			addRuleOrigin(&origins, step, path, builder.build())
		}
	}
	return origins
}
