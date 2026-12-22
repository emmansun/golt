// Package verify compares the behaviour of two compiled golt programs on the
// same fixtures and reports whether their outputs are strictly equal.
//
// A program is either a chainr spec or a mapping table. Compiling a spec runs
// golt.Decode and golt.Chain; compiling a table runs mapping.Chain, so lookup
// rules in the default runtime mode still call the function the mapping
// package registers. A caller that verifies a mapping table therefore needs
// the mapping package linked in, which it is whenever CompileTableJSON or
// CompileTableValue is used.
//
// The comparison contract is strict document comparison: each side runs on an
// independent copy of the fixture input, and the outputs are compared as
// golt.CanonicalJSON bytes. Object member order and array order are
// significant, and number literals stay significant, so 2, 2.0 and 2.00 are
// three different outputs. Whitespace, comments and the way a string is
// escaped are not significant, because decoding normalizes them before the
// canonical encoding.
//
// Passing this comparison is verification on the fixtures supplied, not an
// equivalence proof: the programs may still differ on an input no fixture
// covers. The trace summaries in a comparison are diagnostic only; equal
// outputs do not show that the two programs executed the same path.
package verify

import (
	"fmt"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/errorreport"
	"github.com/emmansun/golt/mapping"
)

// SchemaVersion is the version of the JSON report [Compare] returns. The
// report carries it as "schemaVersion" so a consumer can tell which report
// shape it is reading.
const SchemaVersion = 1

// programKind names the source form a compiled program came from.
type programKind string

const (
	programSpec  programKind = "spec"
	programTable programKind = "table"
)

// Program is one compiled side of a comparison: a chainr spec or a mapping
// table compiled into the chain that runs it, together with the canonical hash
// of the document it was compiled from.
type Program struct {
	kind  programKind
	chain *golt.Chainr
	hash  string
}

// Kind returns the source form the program was compiled from: "spec" or
// "table".
func (p *Program) Kind() string { return string(p.kind) }

// Hash returns the canonical SHA-256 of the document the program was compiled
// from. It is the beforeHash or afterHash a comparison reports.
func (p *Program) Hash() string { return p.hash }

// CompileSpecJSON decodes and compiles the JSON text of a chainr spec. A
// document that is not valid JSON fails with the decode-error code; a spec
// golt.Chain refuses fails with the invalid-spec code.
func CompileSpecJSON(data []byte) (*Program, error) {
	spec, err := golt.Decode(data)
	if err != nil {
		return nil, &mapping.Error{Code: errorreport.CodeDecode, Message: fmt.Sprintf("verify: decoding spec: %v", err)}
	}
	return CompileSpecValue(spec)
}

// CompileSpecValue compiles a decoded chainr spec value with golt.Chain. A
// spec that cannot be compiled fails with the invalid-spec code.
func CompileSpecValue(spec any) (*Program, error) {
	chain, err := golt.Chain(spec)
	if err != nil {
		return nil, &mapping.Error{Code: errorreport.CodeInvalidSpec, Message: fmt.Sprintf("verify: compiling spec: %v", err)}
	}
	hash, err := golt.CanonicalHash(spec)
	if err != nil {
		return nil, &mapping.Error{Code: errorreport.CodeInvalidSpec, Message: fmt.Sprintf("verify: hashing spec: %v", err)}
	}
	return &Program{kind: programSpec, chain: chain, hash: hash}, nil
}

// CompileTableJSON decodes and compiles the JSON text of a mapping table. A
// document that is not valid JSON fails with a structured mapping error whose
// code is decode-error; a table the compiler refuses keeps the structured
// *mapping.Error it returned.
func CompileTableJSON(data []byte) (*Program, error) {
	table, err := golt.Decode(data)
	if err != nil {
		return nil, &mapping.Error{Code: mapping.CodeDecode, Message: fmt.Sprintf("mapping: decoding table: %v", err)}
	}
	return CompileTableValue(table)
}

// CompileTableValue compiles a decoded mapping table value with mapping.Chain.
// A table the compiler refuses keeps the structured *mapping.Error it
// returned.
func CompileTableValue(table any) (*Program, error) {
	chain, err := mapping.Chain(table)
	if err != nil {
		return nil, err
	}
	hash, err := golt.CanonicalHash(table)
	if err != nil {
		return nil, &mapping.Error{Code: mapping.CodeInvalidTable, Message: fmt.Sprintf("mapping: hashing table: %v", err)}
	}
	return &Program{kind: programTable, chain: chain, hash: hash}, nil
}

// CompileJSON compiles one side of a comparison by JSON shape, as
// [CompareJSON] does: an array is a chainr spec and an object is a mapping
// table. A value that is neither fails with the invalid-spec code.
func CompileJSON(data []byte) (*Program, error) {
	return compileJSON(data, "")
}

func compileJSON(data []byte, side string) (*Program, error) {
	value, err := golt.Decode(data)
	if err != nil {
		return nil, &mapping.Error{Code: errorreport.CodeDecode, Message: sideMessage(side, fmt.Sprintf("verify: decoding program: %v", err))}
	}
	var program *Program
	switch value.(type) {
	case *golt.Array:
		program, err = CompileSpecValue(value)
	case *golt.Object:
		program, err = CompileTableValue(value)
	default:
		return nil, &mapping.Error{Code: errorreport.CodeInvalidSpec, Message: sideMessage(side, "verify: expected a chainr spec array or a mapping table object")}
	}
	if err != nil {
		return nil, withSide(err, side)
	}
	return program, nil
}

func sideMessage(side, message string) string {
	if side == "" {
		return message
	}
	return fmt.Sprintf("verify: %s: %s", side, message)
}

func withSide(err error, side string) error {
	if side == "" {
		return err
	}
	if structured, ok := mapping.AsError(err); ok {
		clone := *structured
		clone.Message = fmt.Sprintf("%v (in %s program)", structured.Message, side)
		return &clone
	}
	return fmt.Errorf("%v (in %s program)", err, side)
}
