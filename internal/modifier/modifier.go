// Package modifier implements the modify operations.
//
// A modifier edits the input document in place rather than building a new one:
// the spec names parts of the document, and each part is replaced, filled in or
// left alone depending on the mode. The same spec therefore describes "overwrite
// this", "default this" and "define this", which is why the three operations
// share one implementation.
//
// A left hand side key addresses the document with the same syntax shift uses:
// a literal member, a wildcard, or an explicit array index. A right hand side is
// a value, a path to a value, or a call to one of the stock functions.
package modifier

import (
	"fmt"

	"github.com/emmansun/golt/internal/doc"
	"github.com/emmansun/golt/internal/pathelement"
	"github.com/emmansun/golt/internal/trace"
)

// Transformer is a compiled modify spec.
type Transformer struct {
	root  *composite
	rules []string
}

// New compiles a modify spec for mode. The spec has to be a non-empty tree of
// keys; what it names, and whether the input has those names, is an edit rather
// than a compile time question.
func New(specTree any, mode Mode) (*Transformer, error) {
	object, ok := specTree.(*doc.Object)
	if !ok {
		return nil, fmt.Errorf("%s expected a spec of Map type, got %s", mode.name(), describe(specTree))
	}
	var rules []string
	root, err := newComposite(rootKey, object, mode, "", &rules)
	if err != nil {
		return nil, err
	}
	return &Transformer{root: root, rules: rules}, nil
}

// RulePaths returns the left hand side path of every leaf of the spec, in the
// order the spec lists them. The paths name the rules a trace reports on.
func (t *Transformer) RulePaths() []string {
	return append([]string(nil), t.rules...)
}

// describe names the kind of value a spec turned out to be, for the error a
// caller sees.
func describe(value any) string {
	switch value.(type) {
	case nil:
		return "'null'"
	case *doc.Array:
		return "a list"
	case string:
		return "a string"
	}
	return fmt.Sprintf("%T", value)
}

// Transform edits input and returns it.
//
// The context is wrapped and anchored the way the reference implementation does
// it, so that a "^" lookup in a spec resolves against the same tree.
func (t *Transformer) Transform(input any, context *doc.Object) any {
	return t.transform(input, context, nil)
}

// TransformWithRecorder is Transform that also reports the matches and writes
// of every rule to recorder. A nil recorder makes it Transform.
func (t *Transformer) TransformWithRecorder(input any, context *doc.Object, recorder *trace.Recorder) any {
	return t.transform(input, context, recorder)
}

func (t *Transformer) transform(input any, context *doc.Object, recorder *trace.Recorder) any {
	wrapper := doc.NewObject()
	wrapper.Set(rootKey, context)

	// The root of the walk holds the whole document, so that "@(N,...)" and the
	// "&" references inside a function argument count the same levels as they do
	// in the reference implementation.
	walked := &pathelement.WalkedPath{}
	walked.SetRecorder(recorder)
	walked.Add(input, pathelement.NewMatched(rootKey))

	t.root.apply(rootKey, present(input), walked, wrapper)
	return input
}
