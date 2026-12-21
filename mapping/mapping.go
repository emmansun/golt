package mapping

import (
	"fmt"

	"github.com/emmansun/golt"
)

// Compile turns a mapping table into the chainr spec it stands for.
//
// The table is the decoded JSON object described by the package comment: one
// holding a "rules" array. The returned array is an ordinary chainr spec built
// from the stock shift, modify-overwrite-beta, default and remove operations;
// a caller may inspect it, write it out, or compile it with golt.Chain.
//
// The table itself is validated as it is compiled: a path a stock operation
// could not express, a rule that reads an unknown function, a target written
// twice, or two source paths that conflict are all reported here rather than on
// the first document that arrives.
func Compile(table any) (*golt.Array, error) {
	spec, _, err := build(table)
	if err != nil {
		return nil, err
	}
	return spec, nil
}

// CompileJSON is Compile for the JSON text of a table.
func CompileJSON(data []byte) (*golt.Array, error) {
	table, err := golt.Decode(data)
	if err != nil {
		return nil, fmt.Errorf("mapping: decoding table: %w", err)
	}
	return Compile(table)
}

// Chain compiles a mapping table straight to the Chainr that runs it.
func Chain(table any) (*golt.Chainr, error) {
	_, chain, err := build(table)
	if err != nil {
		return nil, err
	}
	return chain, nil
}

// ChainJSON is Chain for the JSON text of a table.
func ChainJSON(data []byte) (*golt.Chainr, error) {
	table, err := golt.Decode(data)
	if err != nil {
		return nil, fmt.Errorf("mapping: decoding table: %w", err)
	}
	return Chain(table)
}
