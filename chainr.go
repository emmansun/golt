package golt

import (
	"fmt"
	"strings"

	"github.com/emmansun/golt/internal/doc"
)

// ChainrOp is the operation name a chain of operations is compiled under.
//
// The reference implementation treats Chainr as the entry point rather than as
// one more stock transform, because a chain needs the registry that compiles its
// steps. golt registers it as an operation anyway, with that registry captured,
// so that a caller — and the differential harness — can ask for it the same way
// as for any other operation.
const ChainrOp = "chainr"

// Chain compiles a chainr spec: an array of entries, each naming an operation
// and carrying its spec, applied in order. Every step receives what the previous
// one produced, and the context is the same for all of them.
func (r *Registry) Chain(spec any) (Transform, error) {
	entries, ok := spec.(*doc.Array)
	if !ok {
		return nil, &SpecError{Reason: "JOLT Chainr expects a JSON array of objects - Malformed spec."}
	}
	if entries.Len() == 0 {
		return nil, &SpecError{Reason: "JOLT Chainr passed an empty JSON array."}
	}
	steps := make([]Transform, 0, entries.Len())
	for index := 0; index < entries.Len(); index++ {
		entry, _ := entries.At(index)
		step, err := r.compileEntry(index, entry)
		if err != nil {
			return nil, err
		}
		steps = append(steps, step)
	}
	return &chainTransform{steps: steps}, nil
}

// Chain compiles a chainr spec with the standard registry, which is enough when
// the spec names only stock operations. A spec that names an operation
// registered on a Registry of the caller's own needs that registry's Chain
// method.
func Chain(spec any) (Transform, error) { return StandardRegistry().Chain(spec) }

// compileEntry turns one entry of a chainr spec into a compiled step.
func (r *Registry) compileEntry(index int, entry any) (Transform, error) {
	suffix := fmt.Sprintf(" at index:%d.", index)
	object, ok := entry.(*doc.Object)
	if !ok {
		return nil, &SpecError{Reason: "JOLT ChainrEntry expects a JSON map - Malformed spec" + suffix}
	}

	rawOperation, present := object.Get("operation")
	if !present || rawOperation == nil {
		return nil, &SpecError{Reason: "JOLT Chainr 'operation' must implement Transform or ContextualTransform" + suffix}
	}
	op, ok := rawOperation.(string)
	if !ok {
		return nil, &SpecError{Reason: "JOLT Chainr needs a 'operation' of type String" + suffix}
	}
	if strings.TrimSpace(op) == "" {
		return nil, &SpecError{Reason: "JOLT Chainr 'operation' should not be blank" + suffix}
	}
	if op == ChainrOp {
		return nil, &SpecError{Reason: "Attempt to nest Chainr inside itself" + suffix}
	}
	if !r.knows(op) {
		// Java fails to load a class here; in golt the operation simply is not
		// registered. The ErrUnknownOp is kept so that a runner can report the
		// record as unimplemented rather than as a spec the caller got wrong.
		return nil, fmt.Errorf("%w: %q%s", ErrUnknownOp, op, suffix)
	}

	// Sortr is the one operation that takes no spec; everything else needs one,
	// even if the spec it gets is then refused for being null.
	opSpec, hasSpec := object.Get("spec")
	if op != "sort" && !hasSpec {
		return nil, &SpecError{Reason: "JOLT Chainr - Transform className:" + op + " requires a spec" + suffix}
	}
	return r.New(op, opSpec)
}

// knows reports whether op has a factory. A chain may not step through itself,
// which compileEntry rejects before this is asked.
func (r *Registry) knows(op string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.ops[op]
	return ok
}

// chainTransform runs its steps in order.
type chainTransform struct {
	steps []Transform
}

func (c *chainTransform) Transform(input any, ctx Context) (any, error) {
	intermediate := input
	for _, step := range c.steps {
		next, err := step.Transform(intermediate, ctx)
		if err != nil {
			return nil, err
		}
		intermediate = next
	}
	return intermediate, nil
}
