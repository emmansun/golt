package pathelement

import (
	"fmt"
	"strconv"
	"strings"
)

// reference is the parsed form of "&(1,2)" or "$2": how far up the walked path
// to look, and which part of the key that matched there to use.
//
// The syntactic sugar "&", "&0" and "&(0,0)" all mean the same thing, and the
// canonical form always spells the whole thing out.
type reference struct {
	token     byte
	pathIndex int
	keyGroup  int
}

// parseReference parses the "&" and "$" form, which can carry a key group.
func parseReference(token byte, text string) (reference, error) {
	if text == "" || text[0] != token {
		return reference{}, specError(fmt.Sprintf(
			"invalid reference key=%s: either blank or doesn't start with %q", text, string(token)))
	}
	ref := reference{token: token}
	meat := text[1:]
	if meat == "" {
		return ref, nil
	}
	if len(meat) >= 3 && strings.HasPrefix(meat, "(") && strings.HasSuffix(meat, ")") {
		parts := strings.Split(meat[1:len(meat)-1], ",")
		if len(parts) > 2 {
			return reference{}, specError("invalid reference: " + text)
		}
		index, err := referenceInt(token, parts[0], text)
		if err != nil {
			return reference{}, err
		}
		ref.pathIndex = index
		if len(parts) == 2 {
			group, err := referenceInt(token, parts[1], text)
			if err != nil {
				return reference{}, err
			}
			ref.keyGroup = group
		}
	} else {
		index, err := referenceInt(token, meat, text)
		if err != nil {
			return reference{}, err
		}
		ref.pathIndex = index
	}
	if ref.pathIndex < 0 || ref.keyGroup < 0 {
		return reference{}, specError("reference " + text + " can not have a negative value")
	}
	return ref, nil
}

// parsePathReference parses the "#" form, which names a level and nothing else.
func parsePathReference(token byte, text string) (reference, error) {
	if text == "" || text[0] != token {
		return reference{}, specError(fmt.Sprintf(
			"invalid reference key=%s: either blank or doesn't start with %q", text, string(token)))
	}
	ref := reference{token: token}
	meat := text[1:]
	if meat == "" {
		return ref, nil
	}
	index, err := referenceInt(token, meat, text)
	if err != nil {
		return reference{}, err
	}
	if index < 0 {
		return reference{}, specError("reference " + text + " can not have a negative value")
	}
	ref.pathIndex = index
	return ref, nil
}

func referenceInt(token byte, field, whole string) (int, error) {
	value, err := strconv.Atoi(field)
	if err != nil {
		return 0, specError(fmt.Sprintf("unable to parse %q reference key: %s", string(token), whole))
	}
	return value, nil
}

// canonical is the fully expanded form: "&" -> "&(0,0)".
func (r reference) canonical() string {
	return fmt.Sprintf("%c(%d,%d)", r.token, r.pathIndex, r.keyGroup)
}

// canonicalPath is the "#" form: "#" -> "#0".
func (r reference) canonicalPath() string {
	return fmt.Sprintf("%c%d", r.token, r.pathIndex)
}
