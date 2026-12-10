// Package pathelement parses and evaluates one element of a JOLT path.
//
// A spec key such as "rating-&(1,1)" and an output path element such as
// "[@(1,index)]" are both path elements: they carry literals, wildcards and
// references, and they are either matched against the keys of the input or
// resolved against the path walked so far.
package pathelement

// Element is one parsed element of a path.
type Element interface {
	// RawKey is the text the element was built from, which is also the text it
	// writes: an escaped key keeps its escaping stripped and nothing else.
	RawKey() string
	// CanonicalForm is the fully expanded, unique form, used to build output
	// paths and to detect duplicate spec keys: "&" becomes "&(0,0)".
	CanonicalForm() string
}

// Matchable is an element that can be matched against an input key.
type Matchable interface {
	Element
	// Match reports what the element captured, or nil when the key does not
	// match. The result is per-walk state: the same spec is reused for every
	// document, so nothing may be cached on the element.
	Match(key string, walked *WalkedPath) *MatchedElement
}

// Evaluatable is an element that can be resolved against the walked path.
type Evaluatable interface {
	Element
	// Evaluate returns the text of this element. A false ok matches the null the
	// reference implementation returns for a reference it cannot resolve; the
	// whole path is then abandoned rather than written with a hole in it.
	Evaluate(walked *WalkedPath) (string, bool)
}

// Star is a computed element that can say whether a literal matches it without
// walking a tree. A composite uses this to decide whether a literal child and a
// starred child can both apply to the same key.
type Star interface {
	Matchable
	StringMatch(literal string) bool
}

// Indexed marks the "[...]" element, the third kind of key a modifier may use on
// the left hand side besides a literal and a star.
type Indexed interface {
	Matchable
	// IsExplicitIndex reports whether the element names one index, as "[3]"
	// does, rather than "[]", "[&1]" or "[#2]".
	IsExplicitIndex() bool
	// ExplicitIndex returns the index the element names.
	ExplicitIndex() (int, bool)
}

// KeyData marks "#", whose data is the key that matched rather than the value.
type KeyData interface{ isKeyData() }

// AnyKey marks the lone "*", the only computed element that can address both a
// member of an object and an index of an array. A modifier reads this to decide
// what shape of input its spec allows.
type AnyKey interface{ isAnyKey() }

// KeyReference marks "$", the other element whose data is a key. It is separate
// from KeyData because "$" may not carry children, and "#" may.
type KeyReference interface{ isKeyReference() }

// ParentData marks "@", whose data is the value of the level it sits in, which
// is the input its parent already holds.
type ParentData interface{ isParentData() }

// Transposer is an element that looks its data up elsewhere in the document.
type Transposer interface {
	Matchable
	// ObjectEvaluate returns the data, whatever its type, and whether it was
	// found at all.
	ObjectEvaluate(walked *WalkedPath) (any, bool)
}

// Precedence orders the computed children of a spec, lowest first: an "&" key is
// resolved before any wildcard, and a wildcard with more stars, which pins down
// more of the key, goes before one with fewer.
func Precedence(element Element) int {
	switch element.(type) {
	case *amp:
		return 0
	case *starRegex:
		return 1
	case *starDouble:
		return 2
	case *starSingle:
		return 3
	case *starAll:
		return 4
	}
	return 5
}

// Literal marks the element that matches one exact key.
type Literal interface {
	Matchable
	isLiteral()
}

// literal matches one exact key.
type literal struct {
	raw       string
	canonical string
}

func newLiteral(key string) *literal {
	return &literal{raw: key, canonical: escapeDots(key)}
}

func (l *literal) RawKey() string        { return l.raw }
func (l *literal) CanonicalForm() string { return l.canonical }

func (l *literal) isLiteral() {}

func (l *literal) Evaluate(*WalkedPath) (string, bool) { return l.raw, true }

func (l *literal) Match(key string, _ *WalkedPath) *MatchedElement {
	if l.raw != key {
		return nil
	}
	return NewMatched(l.raw)
}

// at is the "@" key: the value of the level it appears in.
type at struct{ raw string }

func (a *at) RawKey() string        { return a.raw }
func (a *at) CanonicalForm() string { return "@" }

func (a *at) isParentData() {}

func (a *at) Match(_ string, walked *WalkedPath) *MatchedElement {
	// Copy what our parent was, so that write keys of &0 and &1 both resolve.
	last, ok := walked.Last()
	if !ok {
		return nil
	}
	return last.Matched
}

// hash is the "#" key: a hard-coded string to write out, used to turn a boolean
// input value into a word.
type hash struct {
	raw   string
	value string
}

func newHash(key string) (*hash, error) {
	if key == "" {
		return nil, specError("HashPathElement cannot have empty String as input.")
	}
	if key[0] != '#' {
		return nil, specError("LHS # should start with a # : " + key)
	}
	if len(key) < 2 {
		return nil, specError("HashPathElement input is too short : " + key)
	}
	if key[1] == '(' {
		if key[len(key)-1] != ')' {
			return nil, specError("HashPathElement, mismatched parens : " + key)
		}
		return &hash{raw: key, value: key[2 : len(key)-1]}, nil
	}
	return &hash{raw: key, value: key[1:]}, nil
}

func (h *hash) RawKey() string        { return h.raw }
func (h *hash) CanonicalForm() string { return "#(" + h.value + ")" }

func (h *hash) isKeyData() {}

func (h *hash) Match(_ string, _ *WalkedPath) *MatchedElement {
	// Always matches: the value to write was fixed when the spec was built.
	return NewMatched(h.value)
}

// dollar is the "$" key: the key of a level, used as data.
type dollar struct {
	raw string
	ref reference
}

func newDollar(key string) (*dollar, error) {
	ref, err := parseReference('$', key)
	if err != nil {
		return nil, err
	}
	return &dollar{raw: key, ref: ref}, nil
}

func (d *dollar) RawKey() string        { return d.raw }
func (d *dollar) CanonicalForm() string { return d.ref.canonical() }

func (d *dollar) isKeyReference() {}

func (d *dollar) Evaluate(walked *WalkedPath) (string, bool) {
	step, ok := walked.FromEnd(d.ref.pathIndex)
	if !ok {
		return "", false
	}
	return step.Matched.SubKeyRef(d.ref.keyGroup)
}

func (d *dollar) Match(_ string, walked *WalkedPath) *MatchedElement {
	// Always matches: the key that matched at the referenced level is the data.
	evaluated, ok := d.Evaluate(walked)
	if !ok {
		return nil
	}
	return NewMatched(evaluated)
}
