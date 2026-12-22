package mapping

import (
	"fmt"
	"strings"

	"github.com/emmansun/golt"
)

// TableExplanation is the static, read-only view of a mapping table. It says
// what every business rule means, which lookup tables and templates it uses
// and which generated spec rules it becomes, without running any input.
//
// The explanation is derived from the same parse and compile steps as
// [Compile], so it never accepts a table compilation would refuse. It is not a
// second source of truth: edit the table, not the explanation. Coverage,
// matched rules and lookup entries used by a document are runtime facts and
// belong to [golt.Chainr.Trace], not here.
type TableExplanation struct {
	SchemaVersion int                 `json:"schemaVersion"`
	Metadata      *TableMetadata      `json:"metadata,omitempty"`
	Options       TableOptions        `json:"options"`
	Chain         ExplainChain        `json:"chain"`
	Rules         []ExplainedRule     `json:"rules"`
	Lookups       []ExplainedLookup   `json:"lookups"`
	Templates     []ExplainedTemplate `json:"templates"`
}

// TableMetadata is the optional reader-facing metadata of a table. It is not
// part of the transformation: compilation ignores it and it never enters the
// generated spec, so two tables that differ only in metadata compile to the
// same bytes and compare equal in [Diff].
type TableMetadata struct {
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Intent      string `json:"intent,omitempty"`
}

// ExplainChain summarizes the compiled chain without repeating its spec.
type ExplainChain struct {
	Hash  string   `json:"hash"`
	Steps []string `json:"steps"`
}

// ExplainedRule is one business rule after template expansion with the spec
// rules it compiled to. FillsRule is set on a default rule whose target is
// also produced by another rule: the default supplies a value only when the
// producing rule wrote nothing, the one target overlap compilation permits.
// Defaults is the reverse marker on a producing rule, naming the default rules
// that fill its target. Every other target conflict is refused by compilation,
// so [Explain] returns that error instead of describing it.
type ExplainedRule struct {
	RuleInfo
	FillsRule *int            `json:"fillsRule,omitempty"`
	Defaults  []int           `json:"defaults,omitempty"`
	Generated []GeneratedRule `json:"generated"`
}

// GeneratedRule is the spec rule, or the group of equivalent spec rules, one
// business rule compiled to. Rule paths are canonical the way provenance and
// trace spells them, with "*" for an array wildcard. When Count is greater than
// one, Rule is a folded pattern: "{entry}" stands for the lookup entry key of a
// stock or deduplicated expansion and "#(*)" covers the looked-up or fallback
// constant value, and Entries lists the entry keys folded into the group. This
// keeps a lookup with many entries from turning the explanation into the
// generated spec.
type GeneratedRule struct {
	Step      int             `json:"step"`
	Operation string          `json:"operation"`
	Rule      string          `json:"rule"`
	Kind      golt.OriginKind `json:"kind"`
	Tables    []string        `json:"tables,omitempty"`
	Entries   []string        `json:"entries,omitempty"`
	Count     int             `json:"count"`
}

// ExplainedLookup is one lookup table definition in table order. Entries keep
// the written entry order; a reverseOf table reports its resolved entries and
// names the forward table it was derived from. Rules lists the business rule
// indexes that read the table directly.
type ExplainedLookup struct {
	Name      string                 `json:"name"`
	ReverseOf string                 `json:"reverseOf,omitempty"`
	Normalize []string               `json:"normalize,omitempty"`
	Entries   []ExplainedLookupEntry `json:"entries"`
	Rules     []int                  `json:"rules"`
}

// ExplainedLookupEntry is one lookup entry in table order.
type ExplainedLookupEntry struct {
	Key   string `json:"key"`
	Value any    `json:"value"`
}

// ExplainedTemplate is one template definition in table order. Rules is the
// definition with its "{param}" placeholders still written; UsedBy lists the
// expanded business rule indexes whose source is this template, and each of
// those rules also carries the template name and with arguments.
type ExplainedTemplate struct {
	Name   string   `json:"name"`
	Params []string `json:"params,omitempty"`
	Rules  []any    `json:"rules"`
	UsedBy []int    `json:"usedBy"`
}

// Explain validates and compiles the table exactly as [Compile] would and
// returns the static rule, lookup and template view of it. A malformed or
// conflicting table is refused with the same error Compile returns.
func Explain(table any) (*TableExplanation, error) {
	spec, chain, err := build(table)
	if err != nil {
		return nil, err
	}
	parsed, err := parseTable(table)
	if err != nil {
		return nil, err
	}
	hash, err := golt.CanonicalHash(spec)
	if err != nil {
		return nil, enrich(CodeInternal, err, "mapping: hashing spec: %v", err)
	}
	explanation := &TableExplanation{
		SchemaVersion: SchemaVersion,
		Metadata:      metadataView(parsed.metadata),
		Options:       tableOptions(parsed),
		Chain:         ExplainChain{Hash: hash, Steps: stepOperations(spec)},
		Rules:         make([]ExplainedRule, 0, len(parsed.rules)),
		Lookups:       make([]ExplainedLookup, 0, len(parsed.order)),
		Templates:     make([]ExplainedTemplate, 0, len(parsed.templateOrder)),
	}
	infos := ruleInfos(parsed.rules)

	producers := make(map[string]int)
	defaultsByTarget := make(map[string][]int)
	for _, rule := range parsed.rules {
		if rule.kind == ruleDefault {
			key := mappingPathCanonical(rule.to.segments)
			defaultsByTarget[key] = append(defaultsByTarget[key], rule.index)
			continue
		}
		if rule.kind == ruleDrop {
			continue
		}
		producers[mappingPathCanonical(rule.to.segments)] = rule.index
	}

	generatedByRule := make([][]GeneratedRule, len(parsed.rules))
	generatedIndex := make([]map[generatedKey]int, len(parsed.rules))
	for index := range generatedByRule {
		generatedByRule[index] = make([]GeneratedRule, 0)
	}
	if provenance := chain.Provenance(); provenance != nil {
		for _, origin := range provenance.Rules {
			pattern := generatedPattern(origin.Rule, origin.Origin)
			operation := stepOperation(explanation.Chain.Steps, origin.Step)
			tablesKey := strings.Join(origin.Origin.Tables, "\x00")
			for _, businessRule := range origin.Origin.BusinessRules {
				if businessRule < 0 || businessRule >= len(generatedByRule) {
					continue
				}
				if generatedIndex[businessRule] == nil {
					generatedIndex[businessRule] = make(map[generatedKey]int)
				}
				key := generatedKey{step: origin.Step, operation: operation, rule: pattern, kind: origin.Origin.Kind, tables: tablesKey}
				if position, exists := generatedIndex[businessRule][key]; exists {
					group := &generatedByRule[businessRule][position]
					group.Count++
					for _, table := range origin.Origin.Tables {
						group.Tables = appendUniqueString(group.Tables, table)
					}
					for _, ref := range origin.Origin.TableEntries {
						group.Entries = appendUniqueString(group.Entries, ref.Entry)
					}
					continue
				}
				var entries []string
				for _, ref := range origin.Origin.TableEntries {
					entries = appendUniqueString(entries, ref.Entry)
				}
				generatedIndex[businessRule][key] = len(generatedByRule[businessRule])
				generatedByRule[businessRule] = append(generatedByRule[businessRule], GeneratedRule{
					Step:      origin.Step,
					Operation: operation,
					Rule:      pattern,
					Kind:      origin.Origin.Kind,
					Tables:    append([]string(nil), origin.Origin.Tables...),
					Entries:   entries,
					Count:     1,
				})
			}
		}
	}

	for index, rule := range parsed.rules {
		explained := ExplainedRule{RuleInfo: infos[index], Generated: generatedByRule[index]}
		if rule.kind == ruleDefault {
			if producer, ok := producers[mappingPathCanonical(rule.to.segments)]; ok {
				explained.FillsRule = intPointer(producer)
			}
		} else if rule.kind != ruleDrop {
			if defaults := defaultsByTarget[mappingPathCanonical(rule.to.segments)]; len(defaults) > 0 {
				explained.Defaults = append([]int(nil), defaults...)
			}
		}
		explanation.Rules = append(explanation.Rules, explained)
	}

	for _, name := range parsed.order {
		definition := parsed.lookups[name]
		lookup := ExplainedLookup{
			Name:      name,
			ReverseOf: definition.reverseOf,
			Normalize: append([]string(nil), definition.normalize...),
			Entries:   make([]ExplainedLookupEntry, 0, len(definition.order)),
			Rules:     make([]int, 0),
		}
		for _, key := range definition.order {
			lookup.Entries = append(lookup.Entries, ExplainedLookupEntry{Key: key, Value: definition.entries[key]})
		}
		for _, rule := range parsed.rules {
			if rule.kind == ruleLookup && rule.lookupName == name {
				lookup.Rules = append(lookup.Rules, rule.index)
			}
		}
		explanation.Lookups = append(explanation.Lookups, lookup)
	}

	for _, name := range parsed.templateOrder {
		definition := parsed.templates[name]
		info := templateInfo(definition)
		template := ExplainedTemplate{
			Name:   name,
			Params: info.Params,
			Rules:  info.Rules,
			UsedBy: make([]int, 0),
		}
		for _, rule := range parsed.rules {
			if rule.template == name {
				template.UsedBy = append(template.UsedBy, rule.index)
			}
		}
		explanation.Templates = append(explanation.Templates, template)
	}
	return explanation, nil
}

// ExplainJSON is Explain for the JSON text of a table.
func ExplainJSON(data []byte) (*TableExplanation, error) {
	table, err := golt.Decode(data)
	if err != nil {
		return nil, enrich(CodeDecode, err, "mapping: decoding table: %v", err)
	}
	return Explain(table)
}

// generatedKey identifies one GeneratedRule group inside a business rule.
type generatedKey struct {
	step      int
	operation string
	rule      string
	kind      golt.OriginKind
	tables    string
}

// generatedPattern folds the entry-specific part of a provenance rule path so
// a stock or deduplicated lookup reports one entry pattern instead of one line
// per table entry.
func generatedPattern(path string, origin golt.Origin) string {
	if origin.Kind == golt.OriginTableEntry {
		// Stock entry paths end with ".{entryKey}.#({value})", where the entry
		// key is escaped for dots and the value may contain path characters.
		// Match the known entry suffix instead of parsing the value text.
		for _, ref := range origin.TableEntries {
			marker := "." + rulePathSegment(ref.Entry) + ".#("
			if index := strings.Index(path, marker); index >= 0 && strings.HasSuffix(path, ")") {
				return path[:index] + ".{entry}.#(*)"
			}
		}
	}
	if index := strings.Index(path, ".#("); index >= 0 && strings.HasSuffix(path, ")") {
		return path[:index] + ".#(*)"
	}
	return path
}

func appendUniqueString(values []string, value string) []string {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

func stepOperation(steps []string, step int) string {
	if step >= 0 && step < len(steps) {
		return steps[step]
	}
	return "?"
}

// Text renders the explanation as a compact human readable listing. The JSON
// form is the stable interchange format; this text is for reading and review.
func (e *TableExplanation) Text() string {
	var builder strings.Builder
	if e.Metadata != nil {
		if e.Metadata.Title != "" {
			fmt.Fprintf(&builder, "title: %s\n", e.Metadata.Title)
		}
		if e.Metadata.Description != "" {
			fmt.Fprintf(&builder, "description: %s\n", e.Metadata.Description)
		}
		if e.Metadata.Intent != "" {
			fmt.Fprintf(&builder, "intent: %s\n", e.Metadata.Intent)
		}
	}
	fmt.Fprintf(&builder, "options: mode %s, dedupe %t\n", e.Options.Mode, e.Options.Dedupe)
	fmt.Fprintf(&builder, "chain: %s [%s]\n", e.Chain.Hash, strings.Join(e.Chain.Steps, " "))
	fmt.Fprintf(&builder, "rules: %d\n", len(e.Rules))
	for _, rule := range e.Rules {
		builder.WriteString("  ")
		builder.WriteString(ruleSummary(rule.RuleInfo))
		if rule.FillsRule != nil {
			fmt.Fprintf(&builder, " [fills rule %d]", *rule.FillsRule)
		}
		if len(rule.Defaults) > 0 {
			fmt.Fprintf(&builder, " [filled by default rule %s]", formatIntList(rule.Defaults))
		}
		builder.WriteByte('\n')
		for _, generated := range rule.Generated {
			fmt.Fprintf(&builder, "    generated: %s\n", generatedRuleLine(generated))
		}
	}
	if len(e.Templates) > 0 {
		fmt.Fprintf(&builder, "templates: %d\n", len(e.Templates))
		for _, template := range e.Templates {
			fmt.Fprintf(&builder, "  template %q: %d rule(s), params [%s], used by rules [%s]\n",
				template.Name, len(template.Rules), strings.Join(template.Params, " "), formatIntList(template.UsedBy))
		}
	}
	if len(e.Lookups) > 0 {
		fmt.Fprintf(&builder, "lookups: %d\n", len(e.Lookups))
		for _, lookup := range e.Lookups {
			fmt.Fprintf(&builder, "  lookup %q: %d entries, used by rules [%s]",
				lookup.Name, len(lookup.Entries), formatIntList(lookup.Rules))
			if lookup.ReverseOf != "" {
				fmt.Fprintf(&builder, ", reverseOf %q", lookup.ReverseOf)
			}
			if len(lookup.Normalize) > 0 {
				fmt.Fprintf(&builder, ", normalize [%s]", strings.Join(lookup.Normalize, " "))
			}
			builder.WriteByte('\n')
			for _, entry := range lookup.Entries {
				fmt.Fprintf(&builder, "    %s -> %s\n", formatDiffValue(entry.Key), formatDiffValue(entry.Value))
			}
		}
	}
	return builder.String()
}

func metadataView(metadata tableMetadata) *TableMetadata {
	if metadata.title == "" && metadata.description == "" && metadata.intent == "" {
		return nil
	}
	return &TableMetadata{
		Title:       metadata.title,
		Description: metadata.description,
		Intent:      metadata.intent,
	}
}

func generatedRuleLine(generated GeneratedRule) string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "step %d %s %s (%s", generated.Step, generated.Operation, generated.Rule, generated.Kind)
	if len(generated.Tables) > 0 {
		fmt.Fprintf(&builder, ", tables: %s", strings.Join(generated.Tables, ", "))
	}
	fmt.Fprintf(&builder, ", count %d", generated.Count)
	if len(generated.Entries) > 0 {
		fmt.Fprintf(&builder, ", entries: %s", strings.Join(generated.Entries, ", "))
	}
	builder.WriteByte(')')
	return builder.String()
}

func formatIntList(values []int) string {
	parts := make([]string, len(values))
	for index, value := range values {
		parts[index] = fmt.Sprintf("%d", value)
	}
	return strings.Join(parts, " ")
}
