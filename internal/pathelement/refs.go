package pathelement

// RefKind tells how a reference reads the level it points at.
type RefKind int

const (
	// RefKey reads the matched key (or its state) of the level, as "&", "$"
	// and the array reference forms do.
	RefKey RefKind = iota
	// RefValue reads the value tree of the level, as "@(...)" does.
	RefValue
)

// BackReference is one "how far up the walked path" reference an element
// carries. PathIndex uses the same numbering the element uses at evaluation
// time: zero is the level just walked, one is its parent, and so on.
type BackReference struct {
	PathIndex int
	Kind      RefKind
}

// ElementBackReferences lists the back references an element resolves against
// the walked path. Literals, stars, "#" constants and "@" have none.
func ElementBackReferences(element Element) []BackReference {
	switch typed := element.(type) {
	case *dollar:
		return []BackReference{{PathIndex: typed.ref.pathIndex, Kind: RefKey}}
	case *amp:
		var refs []BackReference
		for _, token := range typed.tokens {
			if token.ref == nil {
				continue
			}
			refs = append(refs, BackReference{PathIndex: token.ref.pathIndex, Kind: RefKey})
		}
		return refs
	case *transpose:
		return transposeBackReferences(typed)
	case *array:
		switch typed.kind {
		case arrayReference, arrayHash:
			return []BackReference{{PathIndex: typed.ref.pathIndex, Kind: RefKey}}
		case arrayTranspose:
			if typed.transpose == nil {
				return nil
			}
			return transposeBackReferences(typed.transpose)
		}
	}
	return nil
}

func transposeBackReferences(transpose *transpose) []BackReference {
	refs := []BackReference{{PathIndex: transpose.upLevel, Kind: RefValue}}
	if transpose.subPath != nil {
		refs = append(refs, TraversalBackReferences(transpose.subPath)...)
	}
	return refs
}

// TraversalBackReferences lists the back references of every element of a
// trailing path. The references resolve against the same walked path the
// traversal is evaluated on.
func TraversalBackReferences(traversal *Traversal) []BackReference {
	if traversal == nil {
		return nil
	}
	var refs []BackReference
	for _, element := range traversal.elements {
		refs = append(refs, ElementBackReferences(element)...)
	}
	return refs
}

// TraversalLiteralPrefix returns the raw keys of the leading literal elements
// of a traversal. It stops at the first element that is not a literal, so the
// result is the fixed prefix every resolved write path of the traversal
// starts with.
func TraversalLiteralPrefix(traversal *Traversal) []string {
	if traversal == nil {
		return nil
	}
	prefix := make([]string, 0, len(traversal.elements))
	for _, element := range traversal.elements {
		literal, ok := element.(Literal)
		if !ok {
			break
		}
		prefix = append(prefix, literal.RawKey())
	}
	return prefix
}
