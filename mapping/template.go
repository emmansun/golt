package mapping

import (
	"fmt"
	"strings"

	"github.com/emmansun/golt/internal/doc"
)

// mappingTemplate is one entry of the top level "templates" object: a named
// list of rules whose string values may contain "{param}" placeholders for the
// parameters named in "params". An expand rule replaces itself with the
// template's rules after substituting every parameter.
type mappingTemplate struct {
	name   string
	params []string
	rules  []*doc.Object
}

// parseTemplates reads the top level "templates" object. A template is
// validated far enough that expansion cannot fail on a placeholder: the
// parameters are identifiers, each rule is an object without "expand", every
// placeholder names a declared parameter, and every declared parameter is used.
func parseTemplates(table *doc.Object) (map[string]*mappingTemplate, []string, error) {
	templates := make(map[string]*mappingTemplate)
	raw, present := table.Get("templates")
	if !present {
		return templates, nil, nil
	}
	object, ok := raw.(*doc.Object)
	if !ok {
		return nil, nil, fmt.Errorf("mapping table \"templates\" must be an object, got %s", describeValue(raw))
	}
	order := make([]string, 0, object.Len())
	for _, name := range object.Keys() {
		if !validFunctionName(name) {
			return nil, nil, fmt.Errorf("template name %q is not a valid identifier", name)
		}
		rawDefinition, _ := object.Get(name)
		template, err := parseTemplate(name, rawDefinition)
		if err != nil {
			return nil, nil, err
		}
		templates[name] = template
		order = append(order, name)
	}
	return templates, order, nil
}

// parseTemplate reads one template definition: its parameter names and its
// rule objects. The rules keep their original strings; placeholders are
// replaced when the template is expanded.
func parseTemplate(name string, rawDefinition any) (*mappingTemplate, error) {
	fail := func(format string, args ...any) (*mappingTemplate, error) {
		return nil, fmt.Errorf("template %q: %s", name, fmt.Sprintf(format, args...))
	}
	object, ok := rawDefinition.(*doc.Object)
	if !ok {
		return fail("expected an object, got %s", describeValue(rawDefinition))
	}
	if err := checkKeys(object, "params", "rules"); err != nil {
		return fail("%v", err)
	}
	template := &mappingTemplate{name: name}
	declared := make(map[string]bool)
	if rawParams, present := object.Get("params"); present {
		array, ok := rawParams.(*doc.Array)
		if !ok {
			return fail("\"params\" must be an array, got %s", describeValue(rawParams))
		}
		for index, item := range array.Items() {
			param, ok := item.(string)
			if !ok {
				return fail("parameter %d must be a string, got %s", index, describeValue(item))
			}
			if !validFunctionName(param) {
				return fail("parameter %q is not a valid identifier", param)
			}
			if declared[param] {
				return fail("parameter %q is declared twice", param)
			}
			declared[param] = true
			template.params = append(template.params, param)
		}
	}
	rawRules, present := object.Get("rules")
	if !present {
		return fail("needs a \"rules\" array")
	}
	rulesArray, ok := rawRules.(*doc.Array)
	if !ok {
		return fail("\"rules\" must be an array, got %s", describeValue(rawRules))
	}
	if rulesArray.Len() == 0 {
		return fail("\"rules\" must not be empty")
	}
	used := make(map[string]bool)
	for index, item := range rulesArray.Items() {
		ruleObject, ok := item.(*doc.Object)
		if !ok {
			return fail("rule %d: expected an object, got %s", index, describeValue(item))
		}
		if _, hasExpand := ruleObject.Get("expand"); hasExpand {
			return fail("rule %d: a template rule cannot use \"expand\"", index)
		}
		if err := validateTemplateValue(ruleObject, declared, used); err != nil {
			return fail("rule %d: %v", index, err)
		}
		template.rules = append(template.rules, ruleObject)
	}
	for _, param := range template.params {
		if !used[param] {
			return fail("parameter %q is not used by any rule", param)
		}
	}
	return template, nil
}

// validateTemplateValue checks the placeholders in every string value of a
// template rule. Object keys are the rule's structural field names and are not
// scanned.
func validateTemplateValue(value any, declared, used map[string]bool) error {
	switch typed := value.(type) {
	case string:
		return validateTemplateString(typed, declared, used)
	case *doc.Array:
		for _, item := range typed.Items() {
			if err := validateTemplateValue(item, declared, used); err != nil {
				return err
			}
		}
	case *doc.Object:
		for _, key := range typed.Keys() {
			member, _ := typed.Get(key)
			if err := validateTemplateValue(member, declared, used); err != nil {
				return err
			}
		}
	}
	return nil
}

// validateTemplateString checks that every brace in a template rule string is
// a "{param}" placeholder naming a declared parameter, and records which
// parameters the rule uses.
func validateTemplateString(text string, declared, used map[string]bool) error {
	for index := 0; index < len(text); index++ {
		switch text[index] {
		case '{':
			end := strings.IndexByte(text[index+1:], '}')
			if end < 0 {
				return fmt.Errorf("unterminated \"{\" in %q", text)
			}
			param := text[index+1 : index+1+end]
			if !declared[param] {
				return fmt.Errorf("placeholder {%s} does not name a declared parameter", param)
			}
			used[param] = true
			index += end + 1
		case '}':
			return fmt.Errorf("unexpected \"}\" in %q", text)
		}
	}
	return nil
}

// expandTemplateRule reads one {"expand": name, "with": {...}} rule and
// returns new rule objects with the parameters substituted. A rule may only
// expand a template that is defined, must supply every declared parameter and
// may not supply an undeclared one; values are strings.
func expandTemplateRule(index int, object *doc.Object, templates map[string]*mappingTemplate) ([]*doc.Object, error) {
	fail := func(format string, args ...any) ([]*doc.Object, error) {
		return nil, fmt.Errorf("rule %d: %s", index, fmt.Sprintf(format, args...))
	}
	if err := checkKeys(object, "expand", "with"); err != nil {
		return fail("%v", err)
	}
	rawExpand, _ := object.Get("expand")
	name, ok := rawExpand.(string)
	if !ok || name == "" {
		return fail("\"expand\" must be a non-empty template name")
	}
	template, exists := templates[name]
	if !exists {
		return fail("unknown template %q", name)
	}
	declared := make(map[string]bool, len(template.params))
	for _, param := range template.params {
		declared[param] = true
	}
	args := make(map[string]string, len(template.params))
	if rawWith, hasWith := object.Get("with"); hasWith {
		withObject, ok := rawWith.(*doc.Object)
		if !ok {
			return fail("expand %q: \"with\" must be an object, got %s", name, describeValue(rawWith))
		}
		for _, key := range withObject.Keys() {
			if !declared[key] {
				return fail("expand %q: template has no parameter %q", name, key)
			}
			rawValue, _ := withObject.Get(key)
			text, ok := rawValue.(string)
			if !ok {
				return fail("expand %q: parameter %q must be a string, got %s", name, key, describeValue(rawValue))
			}
			args[key] = text
		}
	}
	for _, param := range template.params {
		if _, present := args[param]; !present {
			return fail("expand %q: missing parameter %q", name, param)
		}
	}
	expanded := make([]*doc.Object, 0, len(template.rules))
	for _, ruleObject := range template.rules {
		expanded = append(expanded, substituteTemplateValue(ruleObject, args).(*doc.Object))
	}
	return expanded, nil
}

// substituteTemplateValue copies a template rule value, replacing "{param}"
// placeholders in strings. Parameter values are written as they are and are
// not scanned again, so a value containing braces stays literal text.
func substituteTemplateValue(value any, args map[string]string) any {
	switch typed := value.(type) {
	case string:
		return substituteTemplateString(typed, args)
	case *doc.Array:
		array := doc.NewArray()
		for _, item := range typed.Items() {
			array.Append(substituteTemplateValue(item, args))
		}
		return array
	case *doc.Object:
		object := doc.NewObjectSize(typed.Len())
		for _, key := range typed.Keys() {
			member, _ := typed.Get(key)
			object.Set(key, substituteTemplateValue(member, args))
		}
		return object
	}
	return value
}

// substituteTemplateString replaces every "{param}" placeholder with its
// argument. The string has been validated against the template's parameters,
// so every placeholder is closed and every name is present in args.
func substituteTemplateString(text string, args map[string]string) string {
	if !strings.ContainsRune(text, '{') {
		return text
	}
	var builder strings.Builder
	builder.Grow(len(text))
	for index := 0; index < len(text); index++ {
		if text[index] == '{' {
			end := strings.IndexByte(text[index+1:], '}')
			param := text[index+1 : index+1+end]
			builder.WriteString(args[param])
			index += end + 1
			continue
		}
		builder.WriteByte(text[index])
	}
	return builder.String()
}
