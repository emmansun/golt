package pathelement

import "strings"

// amp is a key built from literals and "&" references, such as "photos-&(1,1)".
// On the left it matches a key once its references are resolved; on the right it
// builds one.
type amp struct {
	raw       string
	canonical string
	tokens    []ampToken
}

// ampToken is either a literal or a reference.
type ampToken struct {
	literal string
	ref     *reference
}

func newAmp(key string) (*amp, error) {
	parsed := &amp{raw: key}
	var canonical strings.Builder
	literalStart := 0
	for index := 0; index < len(key); {
		if key[index] != '&' {
			index++
			continue
		}
		if index > literalStart {
			text := key[literalStart:index]
			parsed.tokens = append(parsed.tokens, ampToken{literal: text})
			canonical.WriteString(text)
		}
		end := index + 1 + findEndOfReference(key[index+1:])
		ref, err := parseReference('&', key[index:end])
		if err != nil {
			return nil, err
		}
		parsed.tokens = append(parsed.tokens, ampToken{ref: &ref})
		canonical.WriteString(ref.canonical())
		index = end
		literalStart = end
	}
	if literalStart < len(key) {
		text := key[literalStart:]
		parsed.tokens = append(parsed.tokens, ampToken{literal: text})
		canonical.WriteString(text)
	}
	parsed.canonical = canonical.String()
	return parsed, nil
}

// findEndOfReference returns how many characters after the "&" belong to the
// reference: digits, parentheses and commas.
func findEndOfReference(key string) int {
	for index := 0; index < len(key); index++ {
		c := key[index]
		if (c < '0' || c > '9') && c != '(' && c != ')' && c != ',' {
			return index
		}
	}
	return len(key)
}

func (a *amp) RawKey() string        { return a.raw }
func (a *amp) CanonicalForm() string { return a.canonical }

func (a *amp) Evaluate(walked *WalkedPath) (string, bool) {
	var out strings.Builder
	for _, token := range a.tokens {
		if token.ref == nil {
			out.WriteString(token.literal)
			continue
		}
		step, ok := walked.FromEnd(token.ref.pathIndex)
		if !ok {
			return "", false
		}
		value, ok := step.Matched.SubKeyRef(token.ref.keyGroup)
		if !ok {
			return "", false
		}
		out.WriteString(value)
	}
	return out.String(), true
}

func (a *amp) Match(key string, walked *WalkedPath) *MatchedElement {
	evaluated, ok := a.Evaluate(walked)
	if !ok || evaluated != key {
		return nil
	}
	return NewMatched(evaluated)
}
