package mapping

import (
	"github.com/emmansun/golt"
)

// SchemaVersion is the version of the JSON report structures this package
// returns. Every report carries it as "schemaVersion" so a consumer can tell
// which report shape it is reading.
const SchemaVersion = 1

// Compile turns a mapping table into the chainr spec it stands for.
//
// The table is the decoded JSON object described by the package comment: one
// holding a "rules" array and optional "lookups", "templates" and "mode"
// members. Template expand entries are replaced by their substituted rules
// before the chain is built. The returned array is a chainr spec built from
// the stock shift, modify-overwrite-beta, default and remove operations.
// Lookup rules follow the table's optional "mode": in the
// default "runtime" mode they call the modifier function [LookupFunctionName]
// that this package registers, so a spec carrying such a rule must not be
// handed to another JOLT implementation; with "mode": "stock" the entries are
// expanded at compile time into literal shift rules that need no function. A
// caller may inspect the spec, write it out, or compile it with golt.Chain.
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
		return nil, enrich(CodeDecode, err, "mapping: decoding table: %v", err)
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
		return nil, enrich(CodeDecode, err, "mapping: decoding table: %v", err)
	}
	return Chain(table)
}
