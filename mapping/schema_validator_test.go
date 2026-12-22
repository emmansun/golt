package mapping

import (
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"strings"
	"unicode/utf8"
)

// schemaValidator checks decoded JSON documents against the subset of draft-07
// JSON Schema that schema/mapping-table.schema.json uses. The module promises
// zero third-party dependencies, so the tests carry this checker instead of a
// library. A keyword the checker does not implement is reported as an error
// rather than silently ignored, so the schema cannot grow past what is checked.
type schemaValidator struct {
	root map[string]any
}

func newSchemaValidator(root any) (*schemaValidator, error) {
	object, ok := root.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("schema root must be a JSON object")
	}
	return &schemaValidator{root: object}, nil
}

// decodeSchemaDocument decodes one JSON document, keeping numbers as
// json.Number the same way the library decodes documents.
func decodeSchemaDocument(text string) (any, error) {
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return nil, fmt.Errorf("trailing content after the JSON value")
	}
	return value, nil
}

var schemaKeywords = map[string]bool{
	// Annotations and schema containers.
	"$schema": true, "$id": true, "title": true, "description": true,
	"default": true, "definitions": true,
	// Validation keywords used by the mapping table schema.
	"$ref": true, "type": true, "enum": true, "const": true,
	"properties": true, "required": true, "additionalProperties": true,
	"propertyNames": true, "pattern": true, "minLength": true,
	"minProperties": true, "minItems": true, "uniqueItems": true,
	"items": true, "allOf": true, "anyOf": true, "oneOf": true, "not": true,
	"if": true, "then": true, "else": true,
}

func (v *schemaValidator) validate(value any) error {
	return v.check(v.root, value, "$")
}

func (v *schemaValidator) check(schema any, value any, path string) error {
	switch typed := schema.(type) {
	case bool:
		if !typed {
			return fmt.Errorf("%s: rejected by a false schema", path)
		}
		return nil
	case map[string]any:
		return v.checkObject(typed, value, path)
	default:
		return fmt.Errorf("%s: invalid schema node of type %T", path, schema)
	}
}

func (v *schemaValidator) checkObject(schema map[string]any, value any, path string) error {
	for key := range schema {
		if !schemaKeywords[key] {
			return fmt.Errorf("%s: unsupported JSON Schema keyword %q", path, key)
		}
	}
	if rawRef, present := schema["$ref"]; present {
		ref, ok := rawRef.(string)
		if !ok {
			return fmt.Errorf("%s: $ref must be a string", path)
		}
		if len(schema) != 1 {
			return fmt.Errorf("%s: $ref with sibling keywords is not supported", path)
		}
		target, err := v.resolve(ref)
		if err != nil {
			return fmt.Errorf("%s: %v", path, err)
		}
		return v.check(target, value, path)
	}
	if rawType, present := schema["type"]; present {
		if err := checkSchemaType(rawType, value, path); err != nil {
			return err
		}
	}
	if rawEnum, present := schema["enum"]; present {
		values, ok := rawEnum.([]any)
		if !ok {
			return fmt.Errorf("%s: enum must be an array", path)
		}
		matched := false
		for _, candidate := range values {
			if reflect.DeepEqual(candidate, value) {
				matched = true
				break
			}
		}
		if !matched {
			return fmt.Errorf("%s: value is not one of the enum values", path)
		}
	}
	if rawConst, present := schema["const"]; present {
		if !reflect.DeepEqual(rawConst, value) {
			return fmt.Errorf("%s: value does not equal the const value", path)
		}
	}
	text, isText := value.(string)
	if rawPattern, present := schema["pattern"]; present && isText {
		pattern, ok := rawPattern.(string)
		if !ok {
			return fmt.Errorf("%s: pattern must be a string", path)
		}
		expression, err := regexp.Compile(pattern)
		if err != nil {
			return fmt.Errorf("%s: invalid pattern: %v", path, err)
		}
		if !expression.MatchString(text) {
			return fmt.Errorf("%s: %q does not match %s", path, text, pattern)
		}
	}
	if rawMinLength, present := schema["minLength"]; present && isText {
		minimum, ok := rawMinLength.(json.Number)
		if !ok {
			return fmt.Errorf("%s: minLength must be a number", path)
		}
		limit, err := minimum.Int64()
		if err != nil {
			return fmt.Errorf("%s: minLength must be an integer", path)
		}
		if int64(utf8.RuneCountInString(text)) < limit {
			return fmt.Errorf("%s: string is shorter than %d", path, limit)
		}
	}
	object, isObject := value.(map[string]any)
	if isObject {
		if rawRequired, present := schema["required"]; present {
			names, ok := rawRequired.([]any)
			if !ok {
				return fmt.Errorf("%s: required must be an array", path)
			}
			for _, rawName := range names {
				name, ok := rawName.(string)
				if !ok {
					return fmt.Errorf("%s: required names must be strings", path)
				}
				if _, found := object[name]; !found {
					return fmt.Errorf("%s: missing required member %q", path, name)
				}
			}
		}
		properties, hasProperties := schema["properties"].(map[string]any)
		if _, present := schema["properties"]; present && !hasProperties {
			return fmt.Errorf("%s: properties must be an object", path)
		}
		if rawPropertyNames, present := schema["propertyNames"]; present {
			for key := range object {
				if err := v.check(rawPropertyNames, key, path+"/"+key); err != nil {
					return fmt.Errorf("%s: member name rejected: %v", path, err)
				}
			}
		}
		if rawMinProperties, present := schema["minProperties"]; present {
			minimum, ok := rawMinProperties.(json.Number)
			if !ok {
				return fmt.Errorf("%s: minProperties must be a number", path)
			}
			limit, err := minimum.Int64()
			if err != nil {
				return fmt.Errorf("%s: minProperties must be an integer", path)
			}
			if int64(len(object)) < limit {
				return fmt.Errorf("%s: object has %d members, want at least %d", path, len(object), limit)
			}
		}
		for key, member := range object {
			if hasProperties {
				if propertySchema, present := properties[key]; present {
					if err := v.check(propertySchema, member, path+"/"+key); err != nil {
						return err
					}
					continue
				}
			}
			if rawAdditional, present := schema["additionalProperties"]; present {
				switch additional := rawAdditional.(type) {
				case bool:
					if !additional {
						return fmt.Errorf("%s: unexpected member %q", path, key)
					}
				default:
					if err := v.check(additional, member, path+"/"+key); err != nil {
						return err
					}
				}
			}
		}
	}
	array, isArray := value.([]any)
	if isArray {
		if rawMinItems, present := schema["minItems"]; present {
			minimum, ok := rawMinItems.(json.Number)
			if !ok {
				return fmt.Errorf("%s: minItems must be a number", path)
			}
			limit, err := minimum.Int64()
			if err != nil {
				return fmt.Errorf("%s: minItems must be an integer", path)
			}
			if int64(len(array)) < limit {
				return fmt.Errorf("%s: array has %d items, want at least %d", path, len(array), limit)
			}
		}
		if rawUnique, present := schema["uniqueItems"]; present {
			unique, ok := rawUnique.(bool)
			if !ok {
				return fmt.Errorf("%s: uniqueItems must be a boolean", path)
			}
			if unique {
				for first := 0; first < len(array); first++ {
					for second := first + 1; second < len(array); second++ {
						if reflect.DeepEqual(array[first], array[second]) {
							return fmt.Errorf("%s: items %d and %d are equal", path, first, second)
						}
					}
				}
			}
		}
		if rawItems, present := schema["items"]; present {
			for index, item := range array {
				if err := v.check(rawItems, item, fmt.Sprintf("%s/%d", path, index)); err != nil {
					return err
				}
			}
		}
	}
	if rawAll, present := schema["allOf"]; present {
		branches, ok := rawAll.([]any)
		if !ok {
			return fmt.Errorf("%s: allOf must be an array", path)
		}
		for _, branch := range branches {
			if err := v.check(branch, value, path); err != nil {
				return err
			}
		}
	}
	if rawAny, present := schema["anyOf"]; present {
		branches, ok := rawAny.([]any)
		if !ok {
			return fmt.Errorf("%s: anyOf must be an array", path)
		}
		matched := false
		var firstError error
		for _, branch := range branches {
			err := v.check(branch, value, path)
			if err == nil {
				matched = true
				break
			}
			if firstError == nil {
				firstError = err
			}
		}
		if !matched {
			return fmt.Errorf("%s: matched no anyOf branch: %v", path, firstError)
		}
	}
	if rawOne, present := schema["oneOf"]; present {
		branches, ok := rawOne.([]any)
		if !ok {
			return fmt.Errorf("%s: oneOf must be an array", path)
		}
		matches := 0
		var firstError error
		for _, branch := range branches {
			err := v.check(branch, value, path)
			if err == nil {
				matches++
				continue
			}
			if firstError == nil {
				firstError = err
			}
		}
		if matches != 1 {
			if firstError != nil {
				return fmt.Errorf("%s: matched %d of %d oneOf branches; first mismatch: %v", path, matches, len(branches), firstError)
			}
			return fmt.Errorf("%s: matched %d of %d oneOf branches", path, matches, len(branches))
		}
	}
	if rawNot, present := schema["not"]; present {
		if err := v.check(rawNot, value, path); err == nil {
			return fmt.Errorf("%s: value matched a schema it must not match", path)
		}
	}
	if rawIf, present := schema["if"]; present {
		matched := v.check(rawIf, value, path) == nil
		if matched {
			if rawThen, hasThen := schema["then"]; hasThen {
				if err := v.check(rawThen, value, path); err != nil {
					return err
				}
			}
		} else if rawElse, hasElse := schema["else"]; hasElse {
			if err := v.check(rawElse, value, path); err != nil {
				return err
			}
		}
	}
	return nil
}

func checkSchemaType(rawType any, value any, path string) error {
	switch typed := rawType.(type) {
	case string:
		if !matchesSchemaType(value, typed) {
			return fmt.Errorf("%s: value is not of type %s", path, typed)
		}
		return nil
	case []any:
		matched := false
		for _, item := range typed {
			name, ok := item.(string)
			if !ok {
				return fmt.Errorf("%s: type names must be strings", path)
			}
			if matchesSchemaType(value, name) {
				matched = true
				break
			}
		}
		if !matched {
			return fmt.Errorf("%s: value does not match any of the declared types", path)
		}
		return nil
	default:
		return fmt.Errorf("%s: type must be a string or an array", path)
	}
}

var integerLiteral = regexp.MustCompile(`^-?(?:0|[1-9][0-9]*)$`)

func matchesSchemaType(value any, name string) bool {
	switch name {
	case "object":
		_, ok := value.(map[string]any)
		return ok
	case "array":
		_, ok := value.([]any)
		return ok
	case "string":
		_, ok := value.(string)
		return ok
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "null":
		return value == nil
	case "number":
		switch value.(type) {
		case json.Number, float64, int:
			return true
		}
		return false
	case "integer":
		switch typed := value.(type) {
		case json.Number:
			return integerLiteral.MatchString(string(typed))
		case int:
			return true
		case float64:
			return typed == float64(int64(typed))
		}
		return false
	}
	return false
}

func (v *schemaValidator) resolve(ref string) (any, error) {
	if !strings.HasPrefix(ref, "#/") {
		return nil, fmt.Errorf("unsupported $ref %q", ref)
	}
	var current any = v.root
	for _, rawToken := range strings.Split(ref[2:], "/") {
		token := strings.ReplaceAll(strings.ReplaceAll(rawToken, "~1", "/"), "~0", "~")
		object, ok := current.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("cannot resolve $ref %q", ref)
		}
		next, present := object[token]
		if !present {
			return nil, fmt.Errorf("cannot resolve $ref %q", ref)
		}
		current = next
	}
	return current, nil
}
