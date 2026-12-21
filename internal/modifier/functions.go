package modifier

import (
	"sort"
	"sync"
)

// Function is a function a caller supplies for specs to call after "=". It
// returns the value to write, or false for "no value", which hands the key to
// the next alternative on the right hand side.
//
// The arguments are document values: *doc.Object, *doc.Array, string, bool, nil
// and json.Number.
type Function func(args []any) (any, bool)

// supplied holds the functions a caller registered, and the lock guards it
// because a transform may be running while another caller registers.
var (
	suppliedMu sync.RWMutex
	supplied   = make(map[string]function)
)

// RegisterFunction makes fn callable under name by every spec compiled after
// this call. A spec already compiled has resolved its function names and is not
// affected.
//
// Registration is for start up: it panics on an empty name, a nil function, a
// name that is already a stock function, or one registered twice. Replacing a
// stock function would change what an existing spec means, so it is refused
// rather than allowed quietly.
func RegisterFunction(name string, fn Function) {
	if name == "" {
		panic("modifier: RegisterFunction called with an empty name")
	}
	if fn == nil {
		panic("modifier: RegisterFunction called with a nil function for " + name)
	}
	suppliedMu.Lock()
	defer suppliedMu.Unlock()
	if _, isStock := stockFunctions[name]; isStock {
		panic("modifier: " + name + " is a stock function and cannot be replaced")
	}
	if _, duplicate := supplied[name]; duplicate {
		panic("modifier: duplicate registration for " + name)
	}
	supplied[name] = func(args []any) optional {
		value, ok := fn(args)
		if !ok {
			return absent()
		}
		return present(value)
	}
}

// lookupFunction finds the function a spec names. The two sets are disjoint,
// because registration refuses a name a stock function already holds.
func lookupFunction(name string) function {
	suppliedMu.RLock()
	fn, ok := supplied[name]
	suppliedMu.RUnlock()
	if ok {
		return fn
	}
	return stockFunctions[name]
}

// FunctionNames lists every function name a spec may call, sorted, for
// diagnostics that want to suggest a near miss. It is a snapshot; registration
// may continue after the call.
func FunctionNames() []string {
	suppliedMu.RLock()
	names := make([]string, 0, len(stockFunctions)+len(supplied))
	for name := range stockFunctions {
		names = append(names, name)
	}
	for name := range supplied {
		names = append(names, name)
	}
	suppliedMu.RUnlock()
	sort.Strings(names)
	return names
}

// HasFunction reports whether name is a function a spec may call: a stock
// function or one a caller registered. It lets a spec compiler reject an
// unknown name while the spec is built rather than when the first document
// arrives.
func HasFunction(name string) bool {
	suppliedMu.RLock()
	_, ok := supplied[name]
	suppliedMu.RUnlock()
	if ok {
		return true
	}
	_, isStock := stockFunctions[name]
	return isStock
}
