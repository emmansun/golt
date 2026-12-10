package golt

import "github.com/emmansun/golt/internal/removr"

// newRemove compiles a remove spec.
func newRemove(spec any) (Transform, error) {
	transformer, err := removr.New(spec)
	if err != nil {
		return nil, err
	}
	return &removeTransform{transformer: transformer}, nil
}

// removeTransform adapts the removr package to the Transform interface.
type removeTransform struct {
	transformer *removr.Transformer
}

func (t *removeTransform) Transform(input any, _ Context) (any, error) {
	return t.transformer.Transform(input)
}
