package utils

import "errors"

var (
	// ErrNoPath is Store or Remove called with no path elements. The reference
	// implementation throws IllegalArgumentException for this.
	ErrNoPath = errors.New("no path information provided")

	// ErrNilSource is Store or Remove called with a nil document. The reference
	// implementation throws NullPointerException for this.
	ErrNilSource = errors.New("source cannot be nil")

	// ErrUnsupported is a path element or a document shape that the model of
	// objects and arrays cannot express. The reference implementation throws
	// UnsupportedOperationException in every one of those places.
	ErrUnsupported = errors.New("unsupported document shape")
)
