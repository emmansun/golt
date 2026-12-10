package golt

import "github.com/emmansun/golt/internal/modifier"

// Function is a function a modifier spec may call after "=", in the same place
// it would call one of the stock functions. It returns the value to write, or
// false for "no value", which hands the key to the next alternative on the
// right hand side.
//
// The arguments are document values: *Object, *Array, string, bool, nil and
// json.Number.
type Function = modifier.Function

// RegisterFunction adds fn to the functions a modifier spec can call by name.
// Only specs compiled after the call see it: a compiled spec has already bound
// its function names.
//
// The reference implementation keeps one static table of functions and offers
// no way to add to it, so a caller who wants one reaches into the table by
// reflection. This is the same idea with a door.
//
// Register during initialisation. It panics on an empty name, a nil function, a
// name registered twice, or a name that is already a stock function: replacing
// a stock function would silently change what existing specs mean.
func RegisterFunction(name string, fn Function) {
	modifier.RegisterFunction(name, fn)
}
