package mapping

import (
	"fmt"
	"reflect"
	"strings"
)

// RuleKind names what a business rule does. The values match the rule shape
// the table spells: {"from", "to"}, {"to", "fn", ...}, {"to", "default"},
// {"from", "drop": true} or {"from", "to", "lookup", ...}.
type RuleKind string

const (
	RuleCopy     RuleKind = "copy"
	RuleFunction RuleKind = "function"
	RuleDefault  RuleKind = "default"
	RuleDrop     RuleKind = "drop"
	RuleLookup   RuleKind = "lookup"
)

// RuleArgument is one argument of a function rule: either a source path or a
// constant value. Null marks the constant {"value": null}, which is distinct
// from an absent argument value.
type RuleArgument struct {
	From  string `json:"from,omitempty"`
	Value any    `json:"value,omitempty"`
	Null  bool   `json:"null,omitempty"`
}

// RuleInfo is the readable form of one business rule after template expansion.
// Index is the 0-based rule position the compiler reports in errors,
// provenance and trace origins. Template and With name the expand rule that
// produced the rule, so a change can be traced back to the template call
// instead of only its expanded rules.
type RuleInfo struct {
	Index    int               `json:"index"`
	Kind     RuleKind          `json:"kind"`
	From     string            `json:"from,omitempty"`
	To       string            `json:"to,omitempty"`
	Fn       string            `json:"fn,omitempty"`
	Args     []RuleArgument    `json:"args,omitempty"`
	Lookup   string            `json:"lookup,omitempty"`
	Unknown  string            `json:"unknown,omitempty"`
	Default  any               `json:"default,omitempty"`
	Template string            `json:"template,omitempty"`
	With     map[string]string `json:"with,omitempty"`
}

// FieldChange is one named field that differs between two snapshots. Before
// and After are omitted when the field was absent on that side.
type FieldChange struct {
	Field  string `json:"field"`
	Before any    `json:"before,omitempty"`
	After  any    `json:"after,omitempty"`
}

func ruleKindName(kind ruleKind) RuleKind {
	switch kind {
	case ruleCopy:
		return RuleCopy
	case ruleFunction:
		return RuleFunction
	case ruleDefault:
		return RuleDefault
	case ruleDrop:
		return RuleDrop
	case ruleLookup:
		return RuleLookup
	}
	return RuleKind(fmt.Sprintf("kind(%d)", int(kind)))
}

// ruleInfos converts the parsed rules to the readable form in rule order.
func ruleInfos(rules []mappingRule) []RuleInfo {
	infos := make([]RuleInfo, len(rules))
	for index, rule := range rules {
		infos[index] = ruleInfo(rule)
	}
	return infos
}

func ruleInfo(rule mappingRule) RuleInfo {
	info := RuleInfo{Index: rule.index, Kind: ruleKindName(rule.kind)}
	switch rule.kind {
	case ruleCopy:
		info.From = rule.from.raw
		info.To = rule.to.raw
	case ruleFunction:
		info.To = rule.to.raw
		info.Fn = rule.fn
		if rule.hasArgs {
			info.Args = make([]RuleArgument, 0, len(rule.args))
			for _, arg := range rule.args {
				if arg.isSource {
					info.Args = append(info.Args, RuleArgument{From: arg.from.raw})
					continue
				}
				if arg.value == nil {
					info.Args = append(info.Args, RuleArgument{Null: true})
					continue
				}
				info.Args = append(info.Args, RuleArgument{Value: arg.value})
			}
		} else {
			info.From = rule.from.raw
		}
	case ruleDefault:
		info.To = rule.to.raw
		info.Default = rule.defaultValue
	case ruleDrop:
		info.From = rule.from.raw
	case ruleLookup:
		info.From = rule.from.raw
		info.To = rule.to.raw
		info.Lookup = rule.lookupName
		info.Unknown = rule.unknown
		if rule.unknown == "default" {
			info.Default = rule.lookupDefault
		}
	}
	if rule.template != "" {
		info.Template = rule.template
		if len(rule.with) > 0 {
			info.With = make(map[string]string, len(rule.with))
			for key, value := range rule.with {
				info.With[key] = value
			}
		}
	}
	return info
}

// ruleIdentity is the matching key rule diff uses to anchor unchanged rules.
// It deliberately leaves out fn arguments, defaults and template arguments:
// changing one of those keeps the rule matched and reports a field change
// instead of a delete and an add.
func ruleIdentity(info RuleInfo) string {
	switch info.Kind {
	case RuleCopy:
		return strings.Join([]string{string(info.Kind), info.From, info.To}, "\x00")
	case RuleFunction:
		return strings.Join([]string{string(info.Kind), info.To, info.Fn}, "\x00")
	case RuleDefault:
		return strings.Join([]string{string(info.Kind), info.To}, "\x00")
	case RuleDrop:
		return strings.Join([]string{string(info.Kind), info.From}, "\x00")
	case RuleLookup:
		return strings.Join([]string{string(info.Kind), info.From, info.To, info.Lookup}, "\x00")
	}
	return string(info.Kind)
}

// ruleLooseKey is the weaker matching key gap pairing uses when a rule's
// identity changed in place: the part of the rule that names the same business
// intent. A copy keeps its source, a function and default keep their target,
// a drop keeps its source and a lookup keeps its source and target.
func ruleLooseKey(info RuleInfo) string {
	switch info.Kind {
	case RuleCopy:
		return strings.Join([]string{string(info.Kind), info.From}, "\x00")
	case RuleFunction, RuleDefault:
		return strings.Join([]string{string(info.Kind), info.To}, "\x00")
	case RuleDrop:
		return strings.Join([]string{string(info.Kind), info.From}, "\x00")
	case RuleLookup:
		return strings.Join([]string{string(info.Kind), info.From, info.To}, "\x00")
	}
	return string(info.Kind)
}

// ruleContentKey is the canonical text of a rule's whole content, used to
// recognise a rule that only moved.
func ruleContentKey(info RuleInfo) string {
	body := info
	body.Index = 0
	return canonicalKey(body)
}

func ruleFieldChanges(before, after RuleInfo) []FieldChange {
	changes := make([]FieldChange, 0)
	appendFieldChange(&changes, "kind", before.Kind, after.Kind)
	appendFieldChange(&changes, "from", before.From, after.From)
	appendFieldChange(&changes, "to", before.To, after.To)
	appendFieldChange(&changes, "fn", before.Fn, after.Fn)
	appendFieldChange(&changes, "args", before.Args, after.Args)
	appendFieldChange(&changes, "lookup", before.Lookup, after.Lookup)
	appendFieldChange(&changes, "unknown", before.Unknown, after.Unknown)
	appendFieldChange(&changes, "default", before.Default, after.Default)
	appendFieldChange(&changes, "template", before.Template, after.Template)
	appendFieldChange(&changes, "with", before.With, after.With)
	return changes
}

func appendFieldChange(changes *[]FieldChange, field string, before, after any) {
	if reflect.DeepEqual(before, after) {
		return
	}
	*changes = append(*changes, FieldChange{Field: field, Before: before, After: after})
}
