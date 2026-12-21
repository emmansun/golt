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
func (r *Registry) Chain(spec any) (*Chainr, error) {
	entries, ok := spec.(*doc.Array)
	if !ok {
		return nil, &SpecError{Reason: "JOLT Chainr expects a JSON array of objects - Malformed spec."}
	}
	if entries.Len() == 0 {
		return nil, &SpecError{Reason: "JOLT Chainr passed an empty JSON array."}
	}
	steps := make([]chainStep, 0, entries.Len())
	for index := 0; index < entries.Len(); index++ {
		entry, _ := entries.At(index)
		step, err := r.compileEntry(index, entry)
		if err != nil {
			return nil, err
		}
		steps = append(steps, step)
	}
	return &Chainr{steps: steps}, nil
}

// Chain compiles a chainr spec with the standard registry, which is enough when
// the spec names only stock operations. A spec that names an operation
// registered on a Registry of the caller's own needs that registry's Chain
// method.
func Chain(spec any) (*Chainr, error) { return StandardRegistry().Chain(spec) }

// chainStep is one compiled step of a chain: the operation name the spec gave
// it, which a trace reports, and the transform it compiled to.
type chainStep struct {
	operation string
	transform Transform
}

// compileEntry turns one entry of a chainr spec into a compiled step.
func (r *Registry) compileEntry(index int, entry any) (chainStep, error) {
	suffix := fmt.Sprintf(" at index:%d.", index)
	object, ok := entry.(*doc.Object)
	if !ok {
		return chainStep{}, &SpecError{Reason: "JOLT ChainrEntry expects a JSON map - Malformed spec" + suffix}
	}

	rawOperation, present := object.Get("operation")
	if !present || rawOperation == nil {
		return chainStep{}, &SpecError{Reason: "JOLT Chainr 'operation' must implement Transform or ContextualTransform" + suffix}
	}
	op, ok := rawOperation.(string)
	if !ok {
		return chainStep{}, &SpecError{Reason: "JOLT Chainr needs a 'operation' of type String" + suffix}
	}
	if strings.TrimSpace(op) == "" {
		return chainStep{}, &SpecError{Reason: "JOLT Chainr 'operation' should not be blank" + suffix}
	}
	if op == ChainrOp {
		return chainStep{}, &SpecError{Reason: "Attempt to nest Chainr inside itself" + suffix}
	}
	if !r.knows(op) {
		// Java fails to load a class here; in golt the operation simply is not
		// registered. The ErrUnknownOp is kept so that a runner can report the
		// record as unimplemented rather than as a spec the caller got wrong.
		return chainStep{}, fmt.Errorf("%w: %q%s", ErrUnknownOp, op, suffix)
	}

	// A step needs a spec unless its operation says otherwise, which is how the
	// reference decides from whether the class implements SpecDriven; sort is the
	// stock operation that does not.
	opSpec, hasSpec := object.Get("spec")
	if !hasSpec && r.needsSpec(op) {
		return chainStep{}, &SpecError{Reason: "JOLT Chainr - Transform className:" + op + " requires a spec" + suffix}
	}
	transform, err := r.New(op, opSpec)
	if err != nil {
		return chainStep{}, err
	}
	return chainStep{operation: op, transform: transform}, nil
}

// knows reports whether op has a factory. A chain may not step through itself,
// which compileEntry rejects before this is asked.
func (r *Registry) knows(op string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.ops[op]
	return ok
}

// Chainr is a compiled chain: the steps of a chainr spec, in order.
type Chainr struct {
	steps      []chainStep
	provenance *Provenance
}

// Transform runs every step, each receiving what the previous one produced.
func (c *Chainr) Transform(input any, ctx Context) (any, error) {
	return c.TransformRange(0, len(c.steps), input, ctx)
}

// TransformRange runs the steps from start, 0-based, up to but not including
// end. It is the reference implementation's transform(from, to, input, context),
// which exists for testing and debugging a chain one stretch at a time, and it
// refuses the same ranges: a negative start, an end past the last step, or an
// empty range.
func (c *Chainr) TransformRange(start, end int, input any, ctx Context) (any, error) {
	if start < 0 || end > len(c.steps) || end <= start {
		return nil, fmt.Errorf("JOLT Chainr : invalid from and to parameters : from=%d to=%d", start, end)
	}
	intermediate := input
	for _, step := range c.steps[start:end] {
		next, err := step.transform.Transform(intermediate, ctx)
		if err != nil {
			return nil, err
		}
		intermediate = next
	}
	return intermediate, nil
}

// HasContextualTransforms reports whether any step reads the Context it is
// given. A step says so by implementing Contextual: the modify-* operations do,
// and so does a transform the caller registers that way. The other stock
// operations ignore the context, so they are not counted.
func (c *Chainr) HasContextualTransforms() bool {
	return len(c.ContextualTransforms()) > 0
}

// ContextualTransforms returns the indices of the steps that implement
// Contextual, in order. A caller building a context uses it to see which steps
// will read what; the reference implementation returns the transforms
// themselves, where an index is what a Go caller can act on.
func (c *Chainr) ContextualTransforms() []int {
	indices := make([]int, 0, len(c.steps))
	for index, step := range c.steps {
		if _, contextual := step.transform.(Contextual); contextual {
			indices = append(indices, index)
		}
	}
	return indices
}
