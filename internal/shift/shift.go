package shift

import (
	"fmt"

	"github.com/emmansun/golt/internal/doc"
	"github.com/emmansun/golt/internal/pathelement"
)

// Transformer is a compiled shift spec. It is immutable, so one Transformer can
// serve any number of transforms, but not two at the same time.
type Transformer struct {
	root *composite
}

// New compiles a shift spec, which must be a JSON object.
func New(specTree any) (*Transformer, error) {
	if specTree == nil {
		return nil, fmt.Errorf("Shiftr expected a spec of Map type, got 'null'.")
	}
	object, ok := specTree.(*doc.Object)
	if !ok {
		return nil, fmt.Errorf("Shiftr expected a spec of Map type, got %T", specTree)
	}
	root, err := newComposite(rootKey, object)
	if err != nil {
		return nil, err
	}
	return &Transformer{root: root}, nil
}

// Transform shifts input, and returns the member of the output the spec wrote to
// the root. A spec that writes nothing at the root yields nil, which is how an
// output document with no root is reported.
func (t *Transformer) Transform(input any) any {
	out := doc.NewObject()

	// The root is part of the walked path, so that "#" has a level to count
	// against even at the top of the document.
	walked := &pathelement.WalkedPath{}
	walked.Add(input, pathelement.NewMatched(rootKey))

	t.root.apply(rootKey, input, walked, out)

	value, _ := out.Get(rootKey)
	return value
}
