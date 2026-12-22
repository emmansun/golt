package mapping

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Error codes reported by the structured errors of this package. A caller can
// branch on the code without parsing the message, which stays stable text.
const (
	// CodeDecode marks JSON text that could not be decoded.
	CodeDecode = "decode-error"
	// CodeInvalidTable marks a table that is missing required shape or holds a
	// wrong value at the table level.
	CodeInvalidTable = "invalid-table"
	// CodeInvalidRule marks one rule that is malformed or names something the
	// compiler does not have.
	CodeInvalidRule = "invalid-rule"
	// CodeRuleConflict marks two rules that would read or write the same place
	// in incompatible ways.
	CodeRuleConflict = "rule-conflict"
	// CodeInvalidLookup marks a lookup table definition or use that is wrong.
	CodeInvalidLookup = "invalid-lookup"
	// CodeInvalidTemplate marks a template definition or expansion that is
	// wrong.
	CodeInvalidTemplate = "invalid-template"
	// CodeInvalidPath marks a mapping path a stock operation could not
	// express.
	CodeInvalidPath = "invalid-path"
	// CodeInvalidFixture marks a fixture list or fixture replay that is wrong.
	CodeInvalidFixture = "invalid-fixture"
	// CodeInvalidFragments marks fragments [Compose] cannot combine.
	CodeInvalidFragments = "invalid-fragments"
	// CodeInternal marks a failure in the generated output rather than in the
	// table the caller supplied.
	CodeInternal = "internal-error"
)

// Error is the structured error every entry point of this package returns. It
// still implements error with the same message text [Compile] always used, and
// carries the code and the location of the problem for tools that highlight the
// table in an editor: the business rule index, the JSON path in the table, the
// lookup table or template the message names and the fixture it concerns are
// set when they apply.
type Error struct {
	Code     string `json:"code"`
	Message  string `json:"message"`
	Rule     *int   `json:"rule,omitempty"`
	Path     string `json:"path,omitempty"`
	Lookup   string `json:"lookup,omitempty"`
	Template string `json:"template,omitempty"`
	Fixture  string `json:"fixture,omitempty"`
	cause    error
}

// Error returns the human readable message, unchanged from the text the
// package reported before structured errors existed.
func (e *Error) Error() string { return e.Message }

// Unwrap returns the error this one was built from, so errors.Is and errors.As
// keep working through a wrapped error.
func (e *Error) Unwrap() error { return e.cause }

// AsError returns the structured mapping error in err's chain, if there is
// one. A nil err or an error from another package reports false.
func AsError(err error) (*Error, bool) {
	if err == nil {
		return nil, false
	}
	var target *Error
	if errors.As(err, &target) {
		return target, true
	}
	return nil, false
}

// newError builds a structured error with code and a formatted message.
func newError(code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// enrich returns err as an *Error whose message is the formatted text. When err
// already carries a structured mapping error its code and location fields are
// kept (unless the inner error left the code empty) and the new message wraps
// it; otherwise the error is wrapped with fallbackCode. The cause stays
// readable through Unwrap.
func enrich(fallbackCode string, err error, format string, args ...any) *Error {
	message := fmt.Sprintf(format, args...)
	if inner, ok := AsError(err); ok {
		clone := *inner
		clone.Message = message
		if clone.Code == "" {
			clone.Code = fallbackCode
		}
		clone.cause = err
		return &clone
	}
	return &Error{Code: fallbackCode, Message: message, cause: err}
}

// atRule sets the business rule index the error concerns.
func (e *Error) atRule(rule int) *Error {
	e.Rule = intPointer(rule)
	return e
}

// atPath sets the JSON path in the table the error concerns.
func (e *Error) atPath(path string) *Error {
	e.Path = path
	return e
}

// atLookup sets the lookup table name the error concerns.
func (e *Error) atLookup(name string) *Error {
	e.Lookup = name
	return e
}

// atTemplate sets the template name the error concerns.
func (e *Error) atTemplate(name string) *Error {
	e.Template = name
	return e
}

// atFixture sets the fixture name the error concerns.
func (e *Error) atFixture(name string) *Error {
	e.Fixture = name
	return e
}

// fillRule sets the rule index when the error does not name one yet.
func fillRule(e *Error, rule int) *Error {
	if e.Rule == nil {
		e.Rule = intPointer(rule)
	}
	return e
}

// fillPath sets the JSON path when the error does not name one yet.
func fillPath(e *Error, path string) *Error {
	if e.Path == "" {
		e.Path = path
	}
	return e
}

// annotateRule fills the rule index and the JSON path from a parsed rule when
// the error does not name them yet.
func annotateRule(e *Error, rule mappingRule) *Error {
	e = fillRule(e, rule.index)
	e = fillPath(e, rule.sourcePath)
	if e.Template == "" && rule.template != "" {
		e.Template = rule.template
	}
	return e
}

// ruleFailure wraps err as a structured error for one rule, preserving the code
// and location an inner structured error already carries.
func ruleFailure(code string, rule mappingRule, err error, format string, args ...any) *Error {
	return annotateRule(enrich(code, err, format, args...), rule)
}

// conflictError builds a rule conflict error for one rule.
func conflictError(rule mappingRule, format string, args ...any) *Error {
	e := newError(CodeRuleConflict, format, args...).atRule(rule.index).atPath(rule.sourcePath)
	if rule.template != "" {
		e.Template = rule.template
	}
	return e
}

// nestPath moves a JSON path that starts at the root under prefix, so an error
// from a fragment or a nested document points into the outer JSON value.
func nestPath(e *Error, prefix string) *Error {
	switch {
	case e.Path == "$":
		e.Path = prefix
	case strings.HasPrefix(e.Path, "$."), strings.HasPrefix(e.Path, "$["):
		e.Path = prefix + e.Path[1:]
	}
	return e
}

// jsonPathMember appends an object member to a JSON path, quoting keys that are
// not plain identifiers so a dot in a key cannot read as another level.
func jsonPathMember(parent, key string) string {
	if isPlainJSONPathKey(key) {
		return parent + "." + key
	}
	return parent + "[" + strconv.Quote(key) + "]"
}

// jsonPathIndex appends an array index to a JSON path.
func jsonPathIndex(parent string, index int) string {
	return parent + "[" + strconv.Itoa(index) + "]"
}

func isPlainJSONPathKey(key string) bool {
	if key == "" {
		return false
	}
	for _, r := range key {
		switch {
		case r == '_' || r == '$':
			continue
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			continue
		default:
			return false
		}
	}
	return true
}
