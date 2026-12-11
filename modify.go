package golt

import (
	"sort"

	"github.com/emmansun/golt/internal/doc"
	"github.com/emmansun/golt/internal/modifier"
)

// The modify operations share one implementation and differ only in when a
// value is written, so each factory below is the same call with another mode.

// newModifyOverwrite compiles a spec that always writes.
func newModifyOverwrite(spec any) (Transform, error) {
	return newModify(spec, modifier.Overwritr)
}

// newModifyDefault compiles a spec that writes only where the document has
// nothing, counting an absent member as nothing.
func newModifyDefault(spec any) (Transform, error) {
	return newModify(spec, modifier.Defaultr)
}

// newModifyDefine compiles a spec that writes only keys the document does not
// have at all; a key that is there keeps its null.
func newModifyDefine(spec any) (Transform, error) {
	return newModify(spec, modifier.Definr)
}

func newModify(spec any, mode modifier.Mode) (Transform, error) {
	transformer, err := modifier.New(spec, mode)
	if err != nil {
		return nil, err
	}
	return &modifyTransform{transformer: transformer}, nil
}

// modifyTransform adapts the modifier package to the Transform interface.
type modifyTransform struct {
	transformer *modifier.Transformer
}

func (t *modifyTransform) Transform(input any, ctx Context) (any, error) {
	return t.transformer.Transform(input, contextObject(ctx)), nil
}

// Contextual marks the operation as one that reads the context: a modify spec
// may name it, so a caller building a context knows to fill it.
func (*modifyTransform) Contextual() {}

// contextObject turns the caller's context into the document shape the walk
// reads. A nil context stays nil: the reference implementation passes null as
// the root of the wrapper, and a lookup then simply finds nothing.
func contextObject(ctx Context) *doc.Object {
	if ctx == nil {
		return nil
	}
	// Sorted for a stable tree: nothing in a spec may depend on the order, but a
	// reproducible one costs nothing and keeps failures reproducible.
	keys := make([]string, 0, len(ctx))
	for key := range ctx {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	object := doc.NewObject()
	for _, key := range keys {
		object.Set(key, ctx[key])
	}
	return object
}
