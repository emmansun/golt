// Package golt is a Go implementation of the JOLT JSON transformation language.
//
// # Documents
//
// A document is a tree of *Object, *Array, string, bool, nil and json.Number.
// Neither objects nor arrays are the Go built-ins, for two reasons: JOLT keeps
// the order of the members of an object, and it grows arrays in place. Numbers
// are json.Number because the literal text is part of the contract: the
// reference implementation writes 2 for an Integer and 2.0 for a Double, and a
// float64 cannot carry that distinction. Decode turns JSON into this shape.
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
// The transforms this package compiles keep their spec read only, so one of them
// may serve documents concurrently, one document per call. (The steps of a chain
// are such transforms.) The document itself cannot be shared: implementations
// may mutate input, so a call rewrites the container it is handed, and a caller
// that needs the original afterwards passes a copy. A container a spec wrote
// down as a value is copied into the document, so what a call returns never
// shares an array or an object with the spec, or with another call's result.
//
// A Transform registered by the caller may keep state of its own; this interface
// promises nothing about its concurrent use.
type Transform interface {
	// Transform returns the transformed document. A nil Context means the same
	// as the reference implementation's transform(Object) overload.
	Transform(input any, ctx Context) (any, error)
}

// Contextual marks a Transform that reads the Context it is given. golt passes
// the Context to every step of a chain regardless; the mark is what
// Chainr.HasContextualTransforms reports, and what a caller building a context
// looks for. The modify-* operations implement it, because a modify spec may
// name the context; the other stock operations ignore it.
type Contextual interface {
	Contextual()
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
