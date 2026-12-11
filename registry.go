package golt

import (
	"errors"
	"fmt"
	"sort"
	"sync"
)

// ErrUnknownOp reports an operation name that no factory is registered for. A
// differential runner reports these as unimplemented rather than as failures:
// not having built an operation yet is not the same as getting it wrong.
var ErrUnknownOp = errors.New("golt: unknown operation")

// Registry maps operation names to factories.
//
// The reference implementation resolves operations through a dependency
// injection container; an explicit registry does the same job without one. Both
// the -beta and the plain alias of an operation are separate names, because a
// spec may use either.
//
// A Registry is safe for concurrent reads. Register must not run concurrently
// with itself or with New: registration happens during initialisation.
type Registry struct {
	mu    sync.RWMutex
	ops   map[string]Factory
	specs map[string]bool // whether a chainr entry naming the operation must carry a spec
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{ops: make(map[string]Factory), specs: make(map[string]bool)}
}

// StandardRegistry returns a registry holding every operation this package
// implements.
func StandardRegistry() *Registry {
	reg := NewRegistry()
	// A chain needs a registry to compile its steps, so the entry is registered
	// with this one captured rather than being a fixed factory.
	reg.Register(ChainrOp, func(spec any) (Transform, error) {
		chain, err := reg.Chain(spec)
		if err != nil {
			return nil, err
		}
		return chain, nil
	})
	reg.Register("cardinality", newCardinality)
	reg.Register("default", newDefault)
	reg.Register("remove", newRemove)
	reg.Register("shift", newShift)
	reg.RegisterNoSpec("sort", newSort)
	reg.Register("modify-overwrite-beta", newModifyOverwrite)
	reg.Register("modify-overwrite", newModifyOverwrite)
	reg.Register("modify-default-beta", newModifyDefault)
	reg.Register("modify-default", newModifyDefault)
	reg.Register("modify-define-beta", newModifyDefine)
	reg.Register("modify-define", newModifyDefine)
	return reg
}

// Register binds an operation name to a factory. It panics on a duplicate or an
// empty name, both of which are programming errors rather than runtime ones.
func (r *Registry) Register(op string, f Factory) {
	r.register(op, f, true)
}

// RegisterNoSpec binds an operation name to a factory for a transform that takes
// no spec, the way sort does: a chainr entry naming it needs no "spec" key. The
// reference implementation decides this by whether the class implements
// SpecDriven, which a Go factory cannot say about itself.
func (r *Registry) RegisterNoSpec(op string, f Factory) {
	r.register(op, f, false)
}

func (r *Registry) register(op string, f Factory, needsSpec bool) {
	if op == "" {
		panic("golt: Register called with an empty operation name")
	}
	if f == nil {
		panic("golt: Register called with a nil factory for " + op)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, duplicate := r.ops[op]; duplicate {
		panic("golt: duplicate registration for " + op)
	}
	r.ops[op] = f
	r.specs[op] = needsSpec
}

// needsSpec reports whether a chainr entry naming op must carry a spec. An
// unknown name reports true; compileEntry refuses it before asking.
func (r *Registry) needsSpec(op string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	needs, known := r.specs[op]
	return !known || needs
}

// New compiles spec for the named operation.
//
// The returned error wraps ErrUnknownOp when no factory is registered, and is a
// *SpecError whenever the factory itself fails.
func (r *Registry) New(op string, spec any) (Transform, error) {
	r.mu.RLock()
	factory, ok := r.ops[op]
	r.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownOp, op)
	}
	transform, err := factory(spec)
	if err != nil {
		var specErr *SpecError
		if errors.As(err, &specErr) {
			return nil, err
		}
		// A chain that names an unregistered step is not a malformed spec: the
		// operation simply is not there, and the caller may register it.
		if errors.Is(err, ErrUnknownOp) {
			return nil, err
		}
		return nil, &SpecError{Reason: err.Error()}
	}
	if transform == nil {
		return nil, &SpecError{Reason: "spec compiled to a nil Transform"}
	}
	return transform, nil
}

// Ops lists the registered operation names in sorted order.
func (r *Registry) Ops() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.ops))
	for op := range r.ops {
		names = append(names, op)
	}
	sort.Strings(names)
	return names
}
