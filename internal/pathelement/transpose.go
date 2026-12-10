package pathelement

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"

	"github.com/emmansun/golt/internal/traversr"
)

// transpose is the "@" form that looks elsewhere in the document: "@author" reads
// the author of the level it sits in, "@(2,clientId)" reads clientId two levels up
// and then down again.
//
// The left and right hand sides use it differently. On the left it replaces the
// data of the level with whatever it finds; on the right its value becomes part of
// the output path.
type transpose struct {
	raw       string
	upLevel   int
	subPath   *Traversal
	canonical string
}

// ParseTranspose parses a key that starts with "@" and is more than just "@".
func ParseTranspose(key string) (*transpose, error) {
	if len(key) < 2 || key[0] != '@' {
		return nil, specError("'Transpose Input' key '@', can not be null or of length 1.  Offending key : " + key)
	}
	meat := key[1:]
	if strings.ContainsRune(meat, '@') {
		return nil, specError("@ pathElement can not contain a nested @. Was: " + meat)
	}
	if strings.ContainsRune(meat, '*') || strings.Contains(meat, "[]") {
		return nil, specError("'Transpose Input' can not contain expansion wildcards (* and []).  Offending key : " + key)
	}
	if strings.HasPrefix(meat, "(") {
		if !strings.HasSuffix(meat, ")") {
			return nil, specError("@ path element that starts with '(' must have a matching ')'.  Offending key : " + key)
		}
		meat = meat[1 : len(meat)-1]
	}
	return innerParseTranspose(key, meat)
}

func innerParseTranspose(original, meat string) (*transpose, error) {
	if meat == "" {
		// "@()" names no path at all. The reference implementation dereferences an
		// empty string here, so rejecting the spec is the closest faithful answer.
		return nil, specError("@ path element that names no path: " + original)
	}
	if meat[0] < '0' || meat[0] > '9' {
		return newTranspose(original, 0, meat)
	}
	digits := 0
	for digits < len(meat) && meat[digits] >= '0' && meat[digits] <= '9' {
		digits++
	}
	level, err := strconv.Atoi(meat[:digits])
	if err != nil {
		return nil, specError("@ path element with non/mixed numeric key is not valid, key=" + original)
	}
	if digits == len(meat) {
		return newTranspose(original, level, "")
	}
	if meat[digits] != ',' {
		return nil, specError("@ path element with non/mixed numeric key is not valid, key=" + original)
	}
	return newTranspose(original, level, meat[digits+1:])
}

func newTranspose(original string, upLevel int, subPath string) (*transpose, error) {
	parsed := &transpose{raw: original, upLevel: upLevel}
	if subPath == "" {
		parsed.canonical = "@(" + strconv.Itoa(upLevel) + ",)"
		return parsed, nil
	}
	reader, err := NewTraversal(subPath, traversr.Simple{})
	if err != nil {
		return nil, err
	}
	parsed.subPath = reader
	parsed.canonical = "@(" + strconv.Itoa(upLevel) + "," + reader.CanonicalForm() + ")"
	return parsed, nil
}

func (t *transpose) RawKey() string        { return t.raw }
func (t *transpose) CanonicalForm() string { return t.canonical }

func (t *transpose) Match(_ string, walked *WalkedPath) *MatchedElement {
	// Copy what our parent was, so that write keys of &0 and &1 both resolve.
	last, ok := walked.Last()
	if !ok {
		return nil
	}
	return last.Matched
}

// ObjectEvaluate returns the data this element points at, whatever its type. That
// is what the left hand side needs; the right hand side needs a string, and gets
// it from Evaluate.
func (t *transpose) ObjectEvaluate(walked *WalkedPath) (any, bool) {
	step, ok := walked.FromEnd(t.upLevel)
	if !ok {
		return nil, false
	}
	if t.subPath == nil {
		return step.TreeRef, true
	}
	return t.subPath.Read(step.TreeRef, walked)
}

// Evaluate renders the data as path text. Numbers are truncated towards zero and
// booleans become "true" or "false", because that is what the reference
// implementation does when it coerces them.
func (t *transpose) Evaluate(walked *WalkedPath) (string, bool) {
	value, ok := t.ObjectEvaluate(walked)
	if !ok {
		return "", false
	}
	switch v := value.(type) {
	case string:
		return v, true
	case json.Number:
		return javaLongText(string(v)), true
	case bool:
		return strconv.FormatBool(v), true
	default:
		// An object or an array cannot be part of a path, so the whole path is
		// abandoned rather than written with a hole in it.
		return "", false
	}
}

// javaLongText renders a number the way ((Number) data).longValue() does: a
// fractional part is dropped, and an integer is written as it stands.
func javaLongText(literal string) string {
	if !strings.ContainsAny(literal, ".eE") {
		return literal
	}
	value, err := strconv.ParseFloat(literal, 64)
	if err != nil {
		return literal
	}
	return strconv.FormatInt(int64(math.Trunc(value)), 10)
}
