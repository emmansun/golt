package pathelement

import (
	"strings"

	"github.com/emmansun/golt/internal/doc"
	"github.com/emmansun/golt/internal/traversr"
)

// Traversal is a parsed dot notation path: the elements that have to be evaluated,
// and the tree walk they drive.
//
// The same parsed path is reused for every match, which is the point of parsing
// it once: "Photos[&1].Url" is turned into steps and elements at spec build time,
// and each match only has to resolve &1.
type Traversal struct {
	elements  []Evaluatable
	canonical string
	path      *traversr.Traversr
}

// NewTraversal parses dotNotation into a path walked with strategy.
func NewTraversal(dotNotation string, strategy traversr.Strategy) (*Traversal, error) {
	if (strings.Contains(dotNotation, "*") && !strings.Contains(dotNotation, "\\*")) ||
		(strings.Contains(dotNotation, "$") && !strings.Contains(dotNotation, "\\$")) {
		return nil, specError("DotNotation (write key) can not contain '*' or '$' : write key: " + dotNotation)
	}
	if strings.TrimSpace(dotNotation) == "" {
		return nil, specError("dot notation path is empty")
	}
	parts, err := parseDotNotationRHS(dotNotation)
	if err != nil {
		return nil, err
	}
	if len(parts) == 0 {
		// "." (and a path of nothing but escapes) names no element at all. The
		// reference implementation does not check the length either, and dies while
		// the spec is compiled with an unchecked exception rather than a
		// SpecException; refusing the path here is the same phase with an error a
		// caller can branch on. See S22.
		return nil, specError("dot notation path names no element: " + dotNotation)
	}
	elements := make([]Evaluatable, len(parts))
	steps := make([]string, len(parts))
	var canonical strings.Builder
	for i, part := range parts {
		element, ok := part.(Evaluatable)
		if !ok {
			return nil, specError("RHS key=" + part.RawKey() + " is not a valid RHS key.")
		}
		elements[i] = element
		steps[i] = part.CanonicalForm()
		if i > 0 {
			canonical.WriteByte('.')
		}
		canonical.WriteString(part.CanonicalForm())
	}
	return &Traversal{
		elements:  elements,
		canonical: canonical.String(),
		path:      traversr.New(steps, strategy),
	}, nil
}

// CanonicalForm is the fully expanded path, used in the identity of a transpose
// element.
func (t *Traversal) CanonicalForm() string { return t.canonical }

// Elements returns the parsed path elements in order, for callers that need to
// inspect the shape of a path rather than evaluate it.
func (t *Traversal) Elements() []Evaluatable {
	return append([]Evaluatable(nil), t.elements...)
}

// LastTransposer returns the last element when it looks its data up elsewhere in
// the document. A modifier function argument written "@(1,value)" is only a
// value if that is what it ends with: "@" alone copies a matched element and has
// nothing to evaluate.
func (t *Traversal) LastTransposer() (Transposer, bool) {
	if len(t.elements) == 0 {
		return nil, false
	}
	transposer, ok := t.elements[len(t.elements)-1].(Transposer)
	return transposer, ok
}

// Write stores data at the path, resolved against walked.
//
// A path that cannot be resolved is not written at all: the reference
// implementation abandons it, because writing it would mean inventing a key.
func (t *Traversal) Write(data any, out *doc.Object, walked *WalkedPath) {
	t.WriteKeys(data, out, walked)
}

// WriteKeys stores data at the path and returns the keys the path resolved to,
// or false when it could not be resolved and nothing was written. A recorder
// uses the keys to name the place written.
func (t *Traversal) WriteKeys(data any, out *doc.Object, walked *WalkedPath) ([]string, bool) {
	keys, ok := t.evaluate(walked)
	if !ok {
		return nil, false
	}
	t.path.Set(out, keys, data)
	return keys, true
}

// Read follows the path from tree, resolved against walked.
func (t *Traversal) Read(tree any, walked *WalkedPath) (any, bool) {
	keys, ok := t.evaluate(walked)
	if !ok {
		return nil, false
	}
	return t.path.Get(tree, keys)
}

func (t *Traversal) evaluate(walked *WalkedPath) ([]string, bool) {
	keys := make([]string, len(t.elements))
	for i, element := range t.elements {
		value, ok := element.Evaluate(walked)
		if !ok {
			return nil, false
		}
		keys[i] = value
	}
	return keys, true
}
