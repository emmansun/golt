// Package golt is a Go implementation of the JOLT JSON transformation language.
//
// # Documents
//
// A document is the shape encoding/json produces with UseNumber enabled: objects
// are map[string]any, arrays are []any, and scalars are string, bool, nil or
// json.Number. Numbers have to stay json.Number. The literal text is part of the
// contract: the reference implementation writes 2 for an Integer and 2.0 for a
// Double, and a float64 cannot carry that distinction.
//
// # Specs
//
// A spec is the same shape as a document. It is compiled once into a Transform,
// which is then applied to as many documents as needed.
package golt

// Context is the modifier context: values a spec reaches with a path lookup that
// starts outside the document. It may be nil.
type Context map[string]any

// Transform is a compiled spec.
//
// Implementations may mutate input, so callers that need the original document
// must pass a copy. Implementations are not required to be safe for concurrent
// use.
type Transform interface {
	// Transform returns the transformed document. A nil Context means the same
	// as the reference implementation's transform(Object) overload.
	Transform(input any, ctx Context) (any, error)
}

// SpecError reports a spec this package refuses to compile. It is the
// counterpart of JOLT's SpecException: it is returned while a Transform is being
// built, never during a transform.
type SpecError struct {
	Reason string
}

func (e *SpecError) Error() string { return e.Reason }

// Factory compiles a spec into a Transform. Returning a plain error is
// equivalent to returning it wrapped in a SpecError, because a factory failure
// is by definition a spec failure.
type Factory func(spec any) (Transform, error)
