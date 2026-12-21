package mapping

import (
	"sort"
	"strings"

	"github.com/emmansun/golt"
)

// originBuilder accumulates what one generated spec rule came from. A rule can
// be shared by two business rules or two table entries, so rules, tables and
// entries are collected and made unique when the Origin is built.
type originBuilder struct {
	kind      golt.OriginKind
	rules     []int
	tables    []string
	tableSeen map[string]bool
	entries   []golt.TableEntryRef
	entrySeen map[golt.TableEntryRef]bool
}

func newOriginBuilder(kind golt.OriginKind) *originBuilder {
	return &originBuilder{kind: kind}
}

func (b *originBuilder) addRule(rule int) {
	if b == nil {
		return
	}
	for _, existing := range b.rules {
		if existing == rule {
			return
		}
	}
	b.rules = append(b.rules, rule)
}

func (b *originBuilder) addTable(table string) {
	if b == nil || table == "" {
		return
	}
	if b.tableSeen == nil {
		b.tableSeen = make(map[string]bool)
	}
	if b.tableSeen[table] {
		return
	}
	b.tableSeen[table] = true
	b.tables = append(b.tables, table)
}

func (b *originBuilder) addTableEntry(table, entry string) {
	if b == nil {
		return
	}
	ref := golt.TableEntryRef{Table: table, Entry: entry}
	if b.entrySeen == nil {
		b.entrySeen = make(map[golt.TableEntryRef]bool)
	}
	if b.entrySeen[ref] {
		return
	}
	b.entrySeen[ref] = true
	b.entries = append(b.entries, ref)
}

func (b *originBuilder) build() *golt.Origin {
	if b == nil {
		return nil
	}
	origin := &golt.Origin{Kind: b.kind}
	if len(b.rules) > 0 {
		rules := append([]int(nil), b.rules...)
		sort.Ints(rules)
		origin.BusinessRules = rules
	}
	if len(b.tables) > 0 {
		tables := append([]string(nil), b.tables...)
		sort.Strings(tables)
		origin.Tables = tables
	}
	if len(b.entries) > 0 {
		entries := append([]golt.TableEntryRef(nil), b.entries...)
		sort.Slice(entries, func(i, j int) bool {
			if entries[i].Table != entries[j].Table {
				return entries[i].Table < entries[j].Table
			}
			return entries[i].Entry < entries[j].Entry
		})
		origin.TableEntries = entries
	}
	return origin
}

// rulePathSegment escapes dots in a literal rule path segment so the rule path
// stays unambiguous. Mapping keys forbid dots, but table entry keys do not.
func rulePathSegment(key string) string {
	return strings.ReplaceAll(key, ".", "\\.")
}

func rulePath(parent, segment string) string {
	if parent == "" {
		return "$"
	}
	return parent + "." + segment
}

func mappingPathCanonical(segments []segment) string {
	path := "$"
	for _, seg := range segments {
		if seg.wildcard {
			path = rulePath(path, "*")
			continue
		}
		path = rulePath(path, rulePathSegment(seg.key))
	}
	return path
}

// ordinaryCanonical is the canonical spec key of a stock expansion's ordinary
// copy child: "@" or "@(0)", whose canonical transposer forms keep the comma.
func ordinaryCanonical(key string) string {
	if key == "@(0)" {
		return "@(0,)"
	}
	return key
}

// collectShiftOrigins walks the shift spec tree in document order and records
// the origin of every leaf rule.
func collectShiftOrigins(node *shiftNode, path string, step int, out *[]golt.RuleOrigin) {
	if len(node.keys) > 0 {
		for _, key := range node.keys {
			collectShiftOrigins(node.children[key], rulePath(path, rulePathSegment(key)), step, out)
		}
		return
	}
	if node.stock != nil {
		collectStockOrigins(node, path, step, out)
		return
	}
	if node.dropped {
		builder := newOriginBuilder(golt.OriginRule)
		builder.addRule(node.dropRule)
		addRuleOrigin(out, step, path, builder.build())
		return
	}
	if len(node.writers) > 0 {
		builder := newOriginBuilder(golt.OriginRule)
		for index := range node.writers {
			if index < len(node.writerRules) {
				builder.addRule(node.writerRules[index])
			}
			if index < len(node.writerTables) {
				builder.addTable(node.writerTables[index])
			}
		}
		addRuleOrigin(out, step, path, builder.build())
	}
}

func collectStockOrigins(node *shiftNode, path string, step int, out *[]golt.RuleOrigin) {
	stock := node.stock
	if len(node.writers) > 0 {
		builder := newOriginBuilder(golt.OriginRule)
		for index := range node.writers {
			if index < len(node.writerRules) {
				builder.addRule(node.writerRules[index])
			}
			if index < len(node.writerTables) {
				builder.addTable(node.writerTables[index])
			}
		}
		addRuleOrigin(out, step, rulePath(path, ordinaryCanonical(stock.ordinaryKey)), builder.build())
	}
	for _, placeholder := range stock.placeholders {
		builder := newOriginBuilder(golt.OriginGenerated)
		builder.addRule(placeholder.rule)
		builder.addTable(placeholder.table)
		addRuleOrigin(out, step, rulePath(path, placeholder.key), builder.build())
	}
	for _, key := range stock.entryKeys {
		item := stock.entries[key]
		entryPath := rulePath(path, rulePathSegment(key))
		for _, value := range item.values {
			builder := stock.entryMeta[key][value]
			addRuleOrigin(out, step, rulePath(entryPath, "#("+value+")"), builder.build())
		}
	}
	if stock.fallback {
		fallbackPath := rulePath(path, "*")
		if len(stock.keepWriters) > 0 {
			addRuleOrigin(out, step, rulePath(fallbackPath, "@(1,)"), stock.keepMeta.build())
		}
		for _, value := range stock.defaults.values {
			addRuleOrigin(out, step, rulePath(fallbackPath, "#("+value+")"), stock.defaultMeta[value].build())
		}
	}
}

// collectModifyOrigins walks the modify spec tree in document order and records
// the origin of every leaf rule.
func collectModifyOrigins(node *modifyNode, path string, step int, out *[]golt.RuleOrigin) {
	for _, key := range node.keys {
		child := node.children[key]
		collectModifyOrigins(child, rulePath(path, rulePathSegment(key)), step, out)
	}
	if node.wildcard != nil {
		collectModifyOrigins(node.wildcard, rulePath(path, "*"), step, out)
	}
	if node.isLeaf && node.origin != nil {
		addRuleOrigin(out, step, path, node.origin.build())
	}
}

func addRuleOrigin(out *[]golt.RuleOrigin, step int, rule string, origin *golt.Origin) {
	if origin == nil {
		return
	}
	*out = append(*out, golt.RuleOrigin{Step: step, Rule: rule, Origin: *origin})
}

// provenanceLayout names where the steps of one compiled chain sit, so the
// origins of their rules carry the right step index. dedupe, gather and the
// two dedupe step indices are set only for a translated dedupe chain.
type provenanceLayout struct {
	mainShiftStep  int
	modifyStep     int
	lookupTargets  map[string]string
	dedupe         *dedupePlan
	gather         *gatherPlan
	gatherStep     int
	dictionaryStep int
}

// buildProvenance turns the compiler's annotations into the provenance attached
// to the compiled chain. modifyStep is -1 when the chain has no modify step.
func (c *compiler) buildProvenance(parsed *mappingTable, layout provenanceLayout) *golt.Provenance {
	provenance := &golt.Provenance{Rules: make([]golt.RuleOrigin, 0)}
	if layout.dedupe != nil && layout.gather != nil {
		provenance.Rules = append(provenance.Rules, layout.gather.origins...)
		provenance.Rules = append(provenance.Rules, dictionaryOrigins(layout.dedupe, layout.dictionaryStep)...)
		collectShiftOrigins(c.shift, "$."+dedupeInputKey, layout.mainShiftStep, &provenance.Rules)
		provenance.Rules = append(provenance.Rules, scatterOrigins(layout.dedupe, layout.mainShiftStep)...)
	} else {
		collectShiftOrigins(c.shift, "$", layout.mainShiftStep, &provenance.Rules)
	}
	if layout.modifyStep >= 0 {
		collectModifyOrigins(c.modify, "$", layout.modifyStep, &provenance.Rules)
	}

	tableRules := make(map[string][]int)
	for _, rule := range parsed.rules {
		if rule.kind == ruleLookup {
			tableRules[rule.lookupName] = append(tableRules[rule.lookupName], rule.index)
		}
	}
	for _, name := range parsed.order {
		rules := tableRules[name]
		if len(rules) == 0 {
			continue
		}
		definition := parsed.lookups[name]
		provenance.Tables = append(provenance.Tables, golt.TableOrigin{
			Name:          name,
			Mode:          parsed.mode,
			BusinessRules: append([]int(nil), rules...),
			Entries:       append([]string(nil), definition.order...),
		})
	}

	if len(layout.lookupTargets) > 0 && layout.modifyStep >= 0 {
		observerStep := layout.modifyStep
		targets := make(map[string]string, len(layout.lookupTargets))
		for target, table := range layout.lookupTargets {
			targets[target] = table
		}
		provenance.ObserveLookup = func(call golt.LookupCall) (golt.TableEntryRef, bool) {
			if call.Step != observerStep || call.Function != LookupFunctionName || len(call.Args) != 2 {
				return golt.TableEntryRef{}, false
			}
			table, ok := targets[call.Rule]
			if !ok {
				return golt.TableEntryRef{}, false
			}
			id, ok := call.Args[0].(string)
			if !ok {
				return golt.TableEntryRef{}, false
			}
			runtime := lookupRuntimeByID(id)
			if runtime == nil {
				return golt.TableEntryRef{}, false
			}
			entry, ok := runtime.matchedEntry(call.Args[1])
			if !ok {
				return golt.TableEntryRef{}, false
			}
			return golt.TableEntryRef{Table: table, Entry: entry}, true
		}
	}
	return provenance
}
