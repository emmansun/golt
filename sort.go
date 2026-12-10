package golt

import "github.com/emmansun/golt/internal/sortr"

// newSort compiles a sort spec, of which there is none: the operation is the
// whole instruction. A spec that carries one anyway is ignored, which is what
// the reference implementation does — its sort operation is not spec driven.
func newSort(any) (Transform, error) {
	return sortTransform{}, nil
}

// sortTransform adapts the sortr package to the Transform interface.
type sortTransform struct{}

func (sortTransform) Transform(input any, _ Context) (any, error) {
	return sortr.Sort(input), nil
}
