package pathelement

import (
	"strings"
)

// specError reports a key that cannot be understood. The caller decides whether
// that is a spec error: a bad key in a spec is, a bad key nowhere else can be.
func specError(message string) error { return &parseError{message} }

type parseError struct{ message string }

func (e *parseError) Error() string { return e.message }

// ParseMatchable parses one key of the left hand side of a spec.
func ParseMatchable(rawKey string) (Matchable, error) {
	element, err := parseKey(rawKey)
	if err != nil {
		return nil, err
	}
	matchable, ok := element.(Matchable)
	if !ok {
		return nil, specError("spec LHS key=" + rawKey + " is not a valid LHS key.")
	}
	return matchable, nil
}

// ParseCardinalityKey parses a cardinality spec key.
//
// Cardinality understands a smaller language than shift, and it is its own
// language rather than an earlier version of it: there are no escapes, no
// references and no array suffixes, a "*" is only ever a whole key or a plain
// star, and "@" is matched anywhere in the key rather than only at the front.
func ParseCardinalityKey(rawKey string) (Matchable, error) {
	switch {
	case strings.Contains(rawKey, "@"):
		if rawKey != "@" {
			return nil, specError("'References Input' key '@', can only be a single '@'.  Offending key : " + rawKey)
		}
		return &at{raw: rawKey}, nil
	case rawKey == "*":
		return &starAll{}, nil
	case strings.Contains(rawKey, "*"):
		if countMatches(rawKey, "*") == 1 {
			return newStarSingle(rawKey)
		}
		return newStarRegex(rawKey)
	}
	return newLiteral(rawKey), nil
}

// ParseRemovrKey parses a removr spec key: either a literal or one of the star
// forms, and nothing else.
//
// Removr has its own parse in the reference implementation, which is why a key
// that shift reads as an array reference ("[0]") is a plain member name here,
// and why "@" and "$" carry no meaning: a spec that uses them removes nothing.
func ParseRemovrKey(rawKey string) (Matchable, error) {
	switch countMatches(rawKey, "*") {
	case 0:
		return newLiteral(rawKey), nil
	case 1:
		if rawKey == "*" {
			return &starAll{}, nil
		}
		return newStarSingle(rawKey)
	case 2:
		return newStarDouble(rawKey)
	}
	return newStarRegex(rawKey)
}

// parseDotNotationRHS parses the dot notation of the right hand side of a spec
// into its elements.
func parseDotNotationRHS(dotNotation string) ([]Element, error) {
	parts, err := parseDotNotation(fixLeadingBracketSugar(dotNotation), dotNotation)
	if err != nil {
		return nil, err
	}
	elements := make([]Element, len(parts))
	for i, part := range parts {
		element, err := parseKey(part)
		if err != nil {
			return nil, err
		}
		elements[i] = element
	}
	return elements, nil
}

// parseKey decides what kind of element a single key is.
//
// A key with escapes is inspected without them, so that "\@" is a literal at,
// and the element is built with them, so that "\@" is the member "@".
func parseKey(origKey string) (Element, error) {
	elementKey := origKey
	keyToInspect := origKey
	if strings.Contains(origKey, "\\") {
		keyToInspect = removeEscapedValues(origKey)
		elementKey = removeEscapeChars(origKey)
	}

	switch {
	case keyToInspect == "@":
		return &at{raw: elementKey}, nil
	case keyToInspect == "*":
		return &starAll{}, nil
	case strings.HasPrefix(keyToInspect, "$"):
		return newDollar(elementKey)
	case strings.HasPrefix(keyToInspect, "#"):
		return newHash(elementKey)
	case strings.HasPrefix(keyToInspect, "["):
		if countMatches(keyToInspect, "[") != 1 || countMatches(keyToInspect, "]") != 1 {
			return nil, specError("Invalid key:" + origKey + " has too many [] references.")
		}
		return newArray(elementKey)
	case strings.HasPrefix(keyToInspect, "@"):
		// The transpose element inspects the key as written, because it parses
		// what follows the "@" itself.
		return ParseTranspose(origKey)
	case strings.Contains(keyToInspect, "@"):
		return nil, specError("Invalid key:" + origKey + " can not have an @ other than at the front.")
	case strings.Contains(keyToInspect, "&"):
		if strings.Contains(keyToInspect, "*") {
			return nil, specError("Invalid key:" + origKey + ", Can't mix * with & ) ")
		}
		return newAmp(elementKey)
	case strings.Contains(keyToInspect, "*"):
		return parseStar(keyToInspect, elementKey)
	}
	return newLiteral(elementKey), nil
}

// parseStar picks the star element that fits the number of stars in the key.
func parseStar(keyToInspect, elementKey string) (Element, error) {
	switch countMatches(keyToInspect, "*") {
	case 1:
		return newStarSingle(elementKey)
	case 2:
		return newStarDouble(elementKey)
	}
	return newStarRegex(elementKey)
}

// countMatches counts the non-overlapping occurrences of sub in source.
func countMatches(source, sub string) int {
	if source == "" || sub == "" {
		return 0
	}
	return strings.Count(source, sub)
}

// escapeDots makes a key usable as one step of a canonical path, by escaping
// the dots that would otherwise split it.
func escapeDots(key string) string {
	return strings.ReplaceAll(key, ".", "\\.")
}

// fixLeadingBracketSugar turns "data[2]" into "data.[2]", so that splitting on
// "." is enough to find the elements. A bracket that follows a "\" is escaped,
// and one that follows an "@" or a "." needs no extra dot.
func fixLeadingBracketSugar(dotNotation string) string {
	if dotNotation == "" {
		return ""
	}
	var sb strings.Builder
	prev := dotNotation[0]
	sb.WriteByte(prev)
	for index := 1; index < len(dotNotation); index++ {
		curr := dotNotation[index]
		if curr == '[' && prev != '\\' && prev != '@' && prev != '.' {
			sb.WriteByte('.')
		}
		sb.WriteByte(curr)
		prev = curr
	}
	return sb.String()
}

// removeEscapedValues drops the escaped character along with its escape, which
// is how a key is inspected: "\@pants" reads as "pants".
func removeEscapedValues(origKey string) string {
	var sb strings.Builder
	prevWasEscape := false
	for index := 0; index < len(origKey); index++ {
		c := origKey[index]
		if c == '\\' {
			prevWasEscape = !prevWasEscape
			continue
		}
		if !prevWasEscape {
			sb.WriteByte(c)
		}
		prevWasEscape = false
	}
	return sb.String()
}

// removeEscapeChars drops the escape character but keeps what it escaped, which
// is how a key is written out: "\@pants" writes as "@pants".
func removeEscapeChars(origKey string) string {
	var sb strings.Builder
	prevWasEscape := false
	for index := 0; index < len(origKey); index++ {
		c := origKey[index]
		if c == '\\' {
			if prevWasEscape {
				sb.WriteByte(c)
				prevWasEscape = false
			} else {
				prevWasEscape = true
			}
			continue
		}
		sb.WriteByte(c)
		prevWasEscape = false
	}
	return sb.String()
}

// cursor walks the characters of a dot notation string.
type cursor struct {
	text  string
	index int
}

func (c *cursor) hasNext() bool { return c.index < len(c.text) }

func (c *cursor) next() byte {
	ch := c.text[c.index]
	c.index++
	return ch
}

// parseDotNotation splits a dot notation string into its elements.
//
// A backslash escapes the next character, but only a "." or a "\\" loses its
// backslash here: any other escape is kept for the element itself to interpret,
// because "a-\&b" is a key with a reference in it and "\&-" is a literal.
func parseDotNotation(fixedNotation, dotNotationRef string) ([]string, error) {
	var pathStrings []string
	if err := parseDotNotationInto(&pathStrings, &cursor{text: fixedNotation}, dotNotationRef); err != nil {
		return nil, err
	}
	return pathStrings, nil
}

func parseDotNotationInto(pathStrings *[]string, cur *cursor, dotNotationRef string) error {
	if !cur.hasNext() {
		return nil
	}
	var sb strings.Builder
	prevIsEscape := false
	for cur.hasNext() {
		c := cur.next()
		currIsEscape := c == '\\' && !prevIsEscape
		switch {
		case prevIsEscape && c != '.' && c != '\\':
			sb.WriteByte('\\')
			sb.WriteByte(c)
		case c == '@':
			sb.WriteByte('@')
			atPart, err := parseAtPathElement(cur, dotNotationRef)
			if err != nil {
				return err
			}
			sb.WriteString(atPart)
			// The "@" may be the index of an array element, in which case the
			// element is not complete until the "]" is seen.
			text := sb.String()
			if strings.Contains(text, "[") && !strings.Contains(text, "]") {
				break
			}
			*pathStrings = append(*pathStrings, text)
			sb.Reset()
		case c == '.':
			if prevIsEscape {
				sb.WriteByte('.')
				break
			}
			if sb.Len() > 0 {
				*pathStrings = append(*pathStrings, sb.String())
			}
			return parseDotNotationInto(pathStrings, cur, dotNotationRef)
		case !currIsEscape:
			sb.WriteByte(c)
		}
		prevIsEscape = currIsEscape
	}
	if sb.Len() > 0 {
		*pathStrings = append(*pathStrings, sb.String())
	}
	return nil
}

// parseAtPathElement reads what follows an "@".
//
// "@(a.b)" keeps its parentheses, so the whole thing is one element; "@a.b"
// returns "(a)" and leaves ".b" for the caller, so that the dot still splits.
func parseAtPathElement(cur *cursor, dotNotationRef string) (string, error) {
	if !cur.hasNext() {
		return "", nil
	}
	var sb strings.Builder
	isParensAt := false
	atParensCount := 0

	c := cur.next()
	switch c {
	case '(':
		isParensAt = true
		atParensCount++
	case '.':
		return "", specError("Unable to parse dotNotation, invalid TransposePathElement : " + dotNotationRef)
	}
	sb.WriteByte(c)

	for cur.hasNext() {
		c = cur.next()
		sb.WriteByte(c)
		if isParensAt {
			if c == '(' {
				return "", specError("Unable to parse dotNotation, too many open parens '(' : " + dotNotationRef)
			}
			if c == ')' {
				atParensCount--
			}
			if atParensCount == 0 {
				return sb.String(), nil
			}
			if atParensCount < 0 {
				return "", specError("Unable to parse dotNotation, specifically the '@()' part : " + dotNotationRef)
			}
			continue
		}
		if c == '.' {
			text := sb.String()
			return "(" + text[:len(text)-1] + ")", nil
		}
	}
	if isParensAt && atParensCount != 0 {
		return "", specError("Invalid @() pathElement from : " + dotNotationRef)
	}
	return sb.String(), nil
}
