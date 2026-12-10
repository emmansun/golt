package golt

import "github.com/emmansun/golt/internal/shift"

// newShift compiles a shift spec.
func newShift(spec any) (Transform, error) {
	transformer, err := shift.New(spec)
	if err != nil {
		return nil, err
	}
	return &shiftTransform{transformer: transformer}, nil
}

// shiftTransform adapts the shift package to the Transform interface. The
// adapter exists because a shift never reads the modifier context, and so its
// own method has no parameter for one.
type shiftTransform struct {
	transformer *shift.Transformer
}

func (t *shiftTransform) Transform(input any, _ Context) (any, error) {
	return t.transformer.Transform(input), nil
}
