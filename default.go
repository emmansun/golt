package golt

import "github.com/emmansun/golt/internal/defaultr"

// newDefault compiles a default spec.
func newDefault(spec any) (Transform, error) {
	transformer, err := defaultr.New(spec)
	if err != nil {
		return nil, err
	}
	return &defaultTransform{transformer: transformer}, nil
}

// defaultTransform adapts the defaultr package to the Transform interface.
type defaultTransform struct {
	transformer *defaultr.Transformer
}

func (t *defaultTransform) Transform(input any, _ Context) (any, error) {
	return t.transformer.Transform(input)
}
