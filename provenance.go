package golt

// OriginKind classifies what a generated spec rule came from.
type OriginKind string

const (
	// OriginRule is a rule that stands for one or more business rules, such as a
	// copy rule or the modify rule of a function call.
	OriginRule OriginKind = "rule"
	// OriginTableEntry is a generated rule that stands for one entry of a
	// lookup table whose expansion named the entry explicitly.
	OriginTableEntry OriginKind = "table-entry"
	// OriginTableFallback is a generated rule that handles values matching no
	// table entry, such as a keep or default fallback.
	OriginTableFallback OriginKind = "table-fallback"
	// OriginGenerated is a helper rule the compiler added to build or remove
	// intermediate paths. It is not a business rule and does not take part in
	// unused-rule coverage.
	OriginGenerated OriginKind = "generated"
)

// TableEntryRef names one entry of a lookup table.
type TableEntryRef struct {
	Table string `json:"table"`
	Entry string `json:"entry"`
}

// Origin says why a generated spec rule exists.
//
// BusinessRules lists the 0-based positions of the business rules of the
// mapping table that produced the spec rule, when the rule came from a mapping
// table. Tables names the lookup tables the rule reads or belongs to, and
// TableEntries names the specific entries a generated rule stands for.
type Origin struct {
	Kind          OriginKind      `json:"kind"`
	BusinessRules []int           `json:"businessRules,omitempty"`
	Tables        []string        `json:"tables,omitempty"`
	TableEntries  []TableEntryRef `json:"tableEntries,omitempty"`
}

// TableOrigin describes one lookup table a mapping table defined and used.
type TableOrigin struct {
	Name          string   `json:"name"`
	Mode          string   `json:"mode,omitempty"`
	BusinessRules []int    `json:"businessRules,omitempty"`
	Entries       []string `json:"entries"`
}

// RuleOrigin ties one generated spec rule to its origin.
//
// Step is the 0-based index of the chainr step the rule belongs to and Rule is
// the canonical left hand side path of the rule, the same path a trace reports.
type RuleOrigin struct {
	Step   int    `json:"step"`
	Rule   string `json:"rule"`
	Origin Origin `json:"origin"`
}

// LookupCall is one modifier function call made by a traced run of a rule that
// provenance associated with a lookup table.
type LookupCall struct {
	Step     int
	Rule     string
	Function string
	Args     []any
	Result   any
	Present  bool
}

// Provenance is the mapping between a compiled chain's generated spec rules and
// the tables and business rules that produced them.
//
// It is attached to a Chainr by the compiler. A chain compiled from a hand
// written spec has no provenance, and its traces report no origins and no table
// coverage.
type Provenance struct {
	// Rules holds the origin of every rule a trace can report, keyed by step and
	// canonical rule path.
	Rules []RuleOrigin `json:"rules"`
	// Tables describes the lookup tables the chain's rules use, with their
	// entries in table order.
	Tables []TableOrigin `json:"tables,omitempty"`

	// ObserveLookup, when set, is called for every function call of a rule whose
	// origin names a table. It returns the table entry the call used, or false
	// when the call matched no entry. The compiler sets it for runtime lookup
	// rules; it lets a trace report entry coverage without parsing generated
	// expressions.
	ObserveLookup func(LookupCall) (TableEntryRef, bool) `json:"-"`
}

// SetProvenance attaches compiler provenance to the chain. It replaces any
// earlier provenance; callers normally do not call it themselves.
func (c *Chainr) SetProvenance(provenance *Provenance) {
	c.provenance = provenance
}

// Provenance returns the provenance attached to the chain, or nil for a chain
// compiled from a hand written spec.
func (c *Chainr) Provenance() *Provenance {
	return c.provenance
}

// rulesByStep indexes provenance rules for a trace.
func (p *Provenance) rulesByStep() map[int]map[string]*Origin {
	if p == nil {
		return nil
	}
	indexed := make(map[int]map[string]*Origin)
	for index := range p.Rules {
		entry := &p.Rules[index]
		byRule := indexed[entry.Step]
		if byRule == nil {
			byRule = make(map[string]*Origin)
			indexed[entry.Step] = byRule
		}
		byRule[entry.Rule] = &entry.Origin
	}
	return indexed
}

func cloneOrigin(origin *Origin) *Origin {
	if origin == nil {
		return nil
	}
	cloned := &Origin{Kind: origin.Kind}
	if len(origin.BusinessRules) > 0 {
		cloned.BusinessRules = append([]int(nil), origin.BusinessRules...)
	}
	if len(origin.Tables) > 0 {
		cloned.Tables = append([]string(nil), origin.Tables...)
	}
	if len(origin.TableEntries) > 0 {
		cloned.TableEntries = append([]TableEntryRef(nil), origin.TableEntries...)
	}
	return cloned
}
