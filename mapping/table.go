// Package mapping compiles a declarative mapping table into a standard golt
// chainr spec.
//
// A mapping table describes which input path goes to which output path, with
// optional function calls, defaults and drops. It is a compact way to write the
// common data-shaping mappings; the result is an ordinary chainr spec made of
// the stock shift, modify-overwrite-beta, default and remove operations, so
// everything the spec does is JOLT behaviour and can be inspected, traced or
// replaced by a hand written spec.
//
// The table is a JSON object with one member, "rules", holding a non-empty
// array of rule objects:
//
//	{"rules": [
//	  {"from": "order.id", "to": "orderId"},
//	  {"from": "items[].sku", "to": "lines[].code"},
//	  {"to": "lines[].quantity", "fn": "toInteger", "from": "items[].qty"},
//	  {"to": "lines[].label", "fn": "concat", "args": [
//	    {"from": "items[].sku"}, {"value": "-"}, {"from": "items[].unit"}
//	  ]},
//	  {"to": "currency", "default": "USD"},
//	  {"from": "order.secret", "drop": true}
//	]}
//
// A path is a dot separated list of literal keys, each optionally ending in
// "[]" to walk an array. The first segment is always a literal key. Literal
// segments may not contain whitespace or any of the JOLT path characters
// . * @ $ & [ ] | # ? \ ' , ( ) ".
//
// A [] on the output side takes its index from the matching [] on the input
// side, so the two sides must have the same number of wildcards. An input path
// with wildcards mapped to a target without any aggregates its values into one
// array, the way a shift writes several values to one output path.
package mapping

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"

	"github.com/emmansun/golt/internal/doc"
	"github.com/emmansun/golt/internal/modifier"
)

// ruleKind is which kind of rule one table entry is.
type ruleKind int

const (
	ruleCopy ruleKind = iota
	ruleFunction
	ruleDefault
	ruleDrop
)

// segment is one dot separated piece of a mapping path: either a literal key
// or the array wildcard written "[]".
type segment struct {
	key      string
	wildcard bool
}

// mappingPath is a parsed mapping path.
type mappingPath struct {
	raw           string
	segments      []segment
	wildcards     int
	wildPositions []int
}

// wildcardClass says how a function's source argument relates to the target's
// array wildcards.
type wildcardClass int

const (
	// aligned: the argument has the same wildcards as the target, so each
	// target instance reads the value at the same index.
	aligned wildcardClass = iota
	// broadcast: the argument has no wildcards and the target does, so the one
	// value is read by every target instance.
	broadcast
	// collect: the argument has wildcards and the target does not, so all
	// matches are gathered into one list.
	collect
)

// functionArg is one argument of a function rule: either a source path or a
// constant.
type functionArg struct {
	isSource bool
	from     mappingPath
	value    any
	class    wildcardClass
}

// mappingRule is one parsed and validated rule of the table.
type mappingRule struct {
	index int
	kind  ruleKind

	from mappingPath
	to   mappingPath

	// fn is the function name of a function rule. hasArgs tells the shorthand
	// {"from": path, ...} form from the {"args": [...]} form.
	fn      string
	args    []functionArg
	hasArgs bool

	defaultValue any

	// needsCheck is true for a function rule whose target is created by the
	// shift step (from shorthand, or any source argument): the modify step must
	// only descend into and write levels that already exist, so a missing
	// source leaves no empty containers behind.
	needsCheck bool
}

// forbiddenPathChars are the characters a literal segment may not contain:
// the JOLT path symbols, the characters that would break a generated function
// call or transpose argument, and the quote.
const forbiddenPathChars = `.*@$&[]|#?\',()"`

// parseTable reads the top-level table object and its rules.
func parseTable(table any) ([]mappingRule, error) {
	object, ok := table.(*doc.Object)
	if !ok {
		return nil, fmt.Errorf("mapping table must be a JSON object with a \"rules\" array, got %s", describeValue(table))
	}
	if err := checkKeys(object, "rules"); err != nil {
		return nil, fmt.Errorf("mapping table: %v", err)
	}
	rawRules, present := object.Get("rules")
	if !present {
		return nil, fmt.Errorf("mapping table needs a \"rules\" member")
	}
	rulesArray, ok := rawRules.(*doc.Array)
	if !ok {
		return nil, fmt.Errorf("mapping table \"rules\" must be an array, got %s", describeValue(rawRules))
	}
	if rulesArray.Len() == 0 {
		return nil, fmt.Errorf("mapping table \"rules\" must not be empty")
	}
	rules := make([]mappingRule, 0, rulesArray.Len())
	for index, item := range rulesArray.Items() {
		object, ok := item.(*doc.Object)
		if !ok {
			return nil, fmt.Errorf("rule %d: expected an object, got %s", index, describeValue(item))
		}
		rule, err := parseRule(index, object)
		if err != nil {
			return nil, err
		}
		rules = append(rules, rule)
	}
	return rules, nil
}

// parseRule validates one rule object and the shape of its paths.
func parseRule(index int, object *doc.Object) (mappingRule, error) {
	rule := mappingRule{index: index}
	fail := func(format string, args ...any) (mappingRule, error) {
		return mappingRule{}, fmt.Errorf("rule %d: %s", index, fmt.Sprintf(format, args...))
	}

	_, hasDrop := object.Get("drop")
	_, hasDefault := object.Get("default")
	_, hasFn := object.Get("fn")
	_, hasFrom := object.Get("from")
	_, hasTo := object.Get("to")
	_, hasArgs := object.Get("args")

	switch {
	case hasDrop:
		if err := checkKeys(object, "from", "drop"); err != nil {
			return fail("%v", err)
		}
		if !hasFrom {
			return fail("a drop rule needs \"from\"")
		}
		rawFrom, _ := object.Get("from")
		from, err := parsePath(rawFrom, "from")
		if err != nil {
			return fail("%v", err)
		}
		rawDrop, _ := object.Get("drop")
		dropped, ok := rawDrop.(bool)
		if !ok || !dropped {
			return fail("\"drop\" must be true")
		}
		rule.kind = ruleDrop
		rule.from = from
		return rule, nil

	case hasDefault:
		if err := checkKeys(object, "to", "default"); err != nil {
			return fail("%v", err)
		}
		if !hasTo {
			return fail("a default rule needs \"to\"")
		}
		rawTo, _ := object.Get("to")
		to, err := parsePath(rawTo, "to")
		if err != nil {
			return fail("%v", err)
		}
		if to.wildcards > 0 {
			return fail("default target %q may not contain []", to.raw)
		}
		rawDefault, _ := object.Get("default")
		if err := validateDefaultValue(rawDefault); err != nil {
			return fail("%v", err)
		}
		rule.kind = ruleDefault
		rule.to = to
		rule.defaultValue = rawDefault
		return rule, nil

	case hasFn:
		if err := checkKeys(object, "to", "fn", "from", "args"); err != nil {
			return fail("%v", err)
		}
		if !hasTo {
			return fail("a function rule needs \"to\"")
		}
		rawTo, _ := object.Get("to")
		to, err := parsePath(rawTo, "to")
		if err != nil {
			return fail("%v", err)
		}
		rawFn, _ := object.Get("fn")
		name, ok := rawFn.(string)
		if !ok {
			return fail("\"fn\" must be a string")
		}
		if !validFunctionName(name) {
			return fail("%q is not a valid function name", name)
		}
		if !modifier.HasFunction(name) {
			return fail("unknown function %q", name)
		}
		if hasFrom == hasArgs {
			return fail("a function rule needs exactly one of \"from\" and \"args\"")
		}
		rule.kind = ruleFunction
		rule.to = to
		rule.fn = name

		if hasFrom {
			rawFrom, _ := object.Get("from")
			from, err := parsePath(rawFrom, "from")
			if err != nil {
				return fail("%v", err)
			}
			if to.wildcards != 0 && to.wildcards != from.wildcards {
				return fail("target %q has %d [] but source %q has %d; a copy needs none or the same number",
					to.raw, to.wildcards, from.raw, from.wildcards)
			}
			rule.from = from
			rule.needsCheck = true
			return rule, nil
		}

		rawArgs, _ := object.Get("args")
		argsArray, ok := rawArgs.(*doc.Array)
		if !ok {
			return fail("\"args\" must be an array")
		}
		if argsArray.Len() == 0 {
			return fail("\"args\" must not be empty")
		}
		rule.hasArgs = true
		alignedSource := false
		for argIndex, item := range argsArray.Items() {
			arg, err := parseFunctionArg(argIndex, item, to)
			if err != nil {
				return fail("%v", err)
			}
			if arg.isSource {
				rule.needsCheck = true
				if arg.class == aligned && to.wildcards > 0 {
					alignedSource = true
				}
			}
			rule.args = append(rule.args, arg)
		}
		if to.wildcards > 0 && !alignedSource {
			return fail("target %q has array wildcards, so at least one argument must read a source path with the same number of wildcards", to.raw)
		}
		return rule, nil

	case hasFrom && hasTo:
		if err := checkKeys(object, "from", "to"); err != nil {
			return fail("%v", err)
		}
		rawFrom, _ := object.Get("from")
		from, err := parsePath(rawFrom, "from")
		if err != nil {
			return fail("%v", err)
		}
		rawTo, _ := object.Get("to")
		to, err := parsePath(rawTo, "to")
		if err != nil {
			return fail("%v", err)
		}
		if to.wildcards != 0 && to.wildcards != from.wildcards {
			return fail("target %q has %d [] but source %q has %d; a copy needs none or the same number",
				to.raw, to.wildcards, from.raw, from.wildcards)
		}
		rule.kind = ruleCopy
		rule.from = from
		rule.to = to
		return rule, nil
	}

	return fail("expected {\"from\", \"to\"}, {\"to\", \"fn\", ...}, {\"to\", \"default\"} or {\"from\", \"drop\": true}")
}

// parseFunctionArg reads one {"from": path} or {"value": scalar} argument and
// classifies its wildcards against the target.
func parseFunctionArg(index int, item any, to mappingPath) (functionArg, error) {
	object, ok := item.(*doc.Object)
	if !ok {
		return functionArg{}, fmt.Errorf("argument %d: expected an object, got %s", index, describeValue(item))
	}
	if err := checkKeys(object, "from", "value"); err != nil {
		return functionArg{}, fmt.Errorf("argument %d: %v", index, err)
	}
	rawFrom, hasFrom := object.Get("from")
	rawValue, hasValue := object.Get("value")
	if hasFrom == hasValue {
		return functionArg{}, fmt.Errorf("argument %d: needs exactly one of \"from\" and \"value\"", index)
	}
	if hasValue {
		if err := validateArgValue(rawValue); err != nil {
			return functionArg{}, fmt.Errorf("argument %d: %v", index, err)
		}
		return functionArg{isSource: false, value: rawValue}, nil
	}
	from, err := parsePath(rawFrom, "argument "+fmt.Sprint(index)+" from")
	if err != nil {
		return functionArg{}, err
	}
	arg := functionArg{isSource: true, from: from}
	switch {
	case from.wildcards == to.wildcards:
		arg.class = aligned
	case from.wildcards == 0 && to.wildcards > 0:
		arg.class = broadcast
	case from.wildcards > 0 && to.wildcards == 0:
		arg.class = collect
	default:
		return functionArg{}, fmt.Errorf("argument %d: source %q has %d [] and target has %d; they must match, or one side must have none",
			index, from.raw, from.wildcards, to.wildcards)
	}
	return arg, nil
}

// parsePath parses one dot separated mapping path. Each literal key may end in
// one or more "[]" suffixes, and every suffix walks an array level.
func parsePath(value any, what string) (mappingPath, error) {
	raw, ok := value.(string)
	if !ok {
		return mappingPath{}, fmt.Errorf("%s must be a string path, got %s", what, describeValue(value))
	}
	if raw == "" {
		return mappingPath{}, fmt.Errorf("%s must not be empty", what)
	}
	parts := strings.Split(raw, ".")
	path := mappingPath{raw: raw, segments: make([]segment, 0, len(parts))}
	for _, part := range parts {
		if part == "" {
			return mappingPath{}, fmt.Errorf("%s %q has an empty segment", what, raw)
		}
		key := part
		wildcards := 0
		for strings.HasSuffix(key, "[]") {
			key = key[:len(key)-2]
			wildcards++
		}
		if key == "" {
			return mappingPath{}, fmt.Errorf("%s %q must name a key before []", what, raw)
		}
		if strings.IndexAny(key, forbiddenPathChars) >= 0 {
			return mappingPath{}, fmt.Errorf("%s %q segment %q contains a reserved character", what, raw, key)
		}
		if strings.IndexFunc(key, unicode.IsSpace) >= 0 {
			return mappingPath{}, fmt.Errorf("%s %q segment %q contains whitespace", what, raw, key)
		}
		path.segments = append(path.segments, segment{key: key})
		for count := 0; count < wildcards; count++ {
			path.wildPositions = append(path.wildPositions, len(path.segments))
			path.segments = append(path.segments, segment{wildcard: true})
			path.wildcards++
		}
	}
	return path, nil
}

// checkKeys rejects any member of object that is not in allowed.
func checkKeys(object *doc.Object, allowed ...string) error {
	permitted := make(map[string]bool, len(allowed))
	for _, key := range allowed {
		permitted[key] = true
	}
	for _, key := range object.Keys() {
		if !permitted[key] {
			return fmt.Errorf("unexpected field %q", key)
		}
	}
	return nil
}

// validFunctionName reports whether name can be written between "=" and "(" in
// a modifier expression.
func validFunctionName(name string) bool {
	if name == "" {
		return false
	}
	for position, r := range name {
		if r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (position > 0 && r >= '0' && r <= '9') {
			continue
		}
		return false
	}
	return true
}

func validateDefaultValue(value any) error {
	switch typed := value.(type) {
	case string, bool:
		return nil
	case json.Number:
		return validateNumber(typed)
	}
	return fmt.Errorf("\"default\" must be a string, number or boolean, got %s", describeValue(value))
}

func validateArgValue(value any) error {
	switch typed := value.(type) {
	case nil, string, bool:
		return nil
	case json.Number:
		return validateNumber(typed)
	}
	return fmt.Errorf("\"value\" must be a string, number, boolean or null, got %s", describeValue(value))
}

func validateNumber(number json.Number) error {
	text := string(number)
	if text == "" || !json.Valid([]byte(text)) {
		return fmt.Errorf("%q is not a valid number", text)
	}
	if first := text[0]; first != '-' && (first < '0' || first > '9') {
		return fmt.Errorf("%q is not a valid number", text)
	}
	return nil
}

func describeValue(value any) string {
	switch value.(type) {
	case nil:
		return "null"
	case *doc.Object:
		return "an object"
	case *doc.Array:
		return "an array"
	case string:
		return "a string"
	case bool:
		return "a boolean"
	case json.Number:
		return "a number"
	}
	return fmt.Sprintf("%T", value)
}
