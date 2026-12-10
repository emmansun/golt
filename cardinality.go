package golt

import "github.com/emmansun/golt/internal/cardinality"

// newCardinality compiles a cardinality spec.
func newCardinality(spec any) (Transform, error) {
	transformer, err := cardinality.New(spec)
	if err != nil {
		return nil, err
	}
	return &cardinalityTransform{transformer: transformer}, nil
}

// cardinalityTransform adapts the cardinality package to the Transform
// interface. Cardinality ignores the modifier context, so the adapter is only
// there to match the interface.
type cardinalityTransform struct {
	transformer *cardinality.Transformer
}

func (t *cardinalityTransform) Transform(input any, _ Context) (any, error) {
	return t.transformer.Transform(input)
}
