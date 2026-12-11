package golt

import (
	"io"

	"github.com/emmansun/golt/internal/doc"
)

// Object is a JSON object that remembers its member order.
//
// It is an alias for an internal type, but it is part of this package's API:
// documents, specs and output are all built from it.
type Object = doc.Object

// Array is a JSON array. It is a pointer type so that a transform can grow an
// array in place while it builds the output.
type Array = doc.Array

// NewObject returns an empty object.
func NewObject() *Object { return doc.NewObject() }

// NewArray returns an empty array.
func NewArray() *Array { return doc.NewArray() }

// Decode parses a document or a spec.
//
// It is json.Unmarshal with the differences the JOLT contract needs: numbers
// stay json.Number so that 2 and 2.0 remain distinguishable, objects become
// *Object so that member order survives, arrays become *Array so that they can
// be grown in place, and // and /* */ comments are dropped, because the
// reference implementation's own reader accepts them and a spec file written for
// JOLT therefore may carry them.
func Decode(data []byte) (any, error) { return doc.Decode(data) }

// DecodeReader is Decode for a reader, which it reads to the end first.
func DecodeReader(r io.Reader) (any, error) { return doc.DecodeReader(r) }
