package shift

import (
	"strconv"

	"github.com/emmansun/golt/internal/doc"
	"github.com/emmansun/golt/internal/pathelement"
)

// strategy is how a composite walks the input against its children.
//
// The reference implementation has a sixth strategy, which applies the literal
// children whether the input has them or not. Only defaultr uses it, and this
// package has no defaultr.
type strategy int

const (
	// literalOnly means the input is walked once per literal child. It is
	// cheaper than walking the input when the spec has few literal keys, which
	// is the usual case.
	literalOnly strategy = iota
	// computedOnly means the input is walked, and each key is matched against
	// the computed children.
	computedOnly
	// literalAndComputed means each input key is tried against the literal
	// children first and the computed children second, because they can both
	// claim the same key.
	literalAndComputed
	// literalsWithComputed means both groups run, in that order, because no
	// input key can match a member of both.
	literalsWithComputed
)

// determineStrategy decides which of the four ways of walking the input applies.
func (c *composite) determineStrategy() strategy {
	if len(c.computed) == 0 {
		return literalOnly
	}
	if len(c.literalKeys) == 0 {
		return computedOnly
	}
	for _, child := range c.computed {
		star, isStar := child.pathElement().(pathelement.Star)
		if !isStar {
			// An "&" child with children of its own can resolve to a key that
			// the spec also names literally, so the two groups have to be tried
			// in order per input key.
			return literalAndComputed
		}
		for _, literal := range c.literalKeys {
			if star.StringMatch(literal) {
				return literalAndComputed
			}
		}
	}
	return literalsWithComputed
}

// process walks input against the children of this composite.
func (c *composite) process(input any, walked *pathelement.WalkedPath, out *doc.Object) {
	switch c.strategy {
	case literalOnly:
		c.applyLiterals(input, walked, out)
	case computedOnly:
		c.eachInput(input, func(key string, value any) {
			c.applyComputed(key, value, walked, out)
		})
	case literalAndComputed:
		c.eachInput(input, func(key string, value any) {
			if literal, ok := c.literals[key]; ok {
				literal.apply(key, value, walked, out)
				return
			}
			c.applyComputed(key, value, walked, out)
		})
	case literalsWithComputed:
		c.applyLiterals(input, walked, out)
		c.eachInput(input, func(key string, value any) {
			c.applyComputed(key, value, walked, out)
		})
	}
}

// eachInput visits every key of the input once. An array is visited as if its
// indices were object keys, because that is how a spec addresses one, and a
// scalar is visited as a key of its own, with no value.
func (c *composite) eachInput(input any, visit func(key string, value any)) {
	switch value := input.(type) {
	case nil:
		return
	case *doc.Object:
		for _, key := range value.Keys() {
			member, _ := value.Get(key)
			visit(key, member)
		}
	case *doc.Array:
		for index, item := range value.Items() {
			visit(strconv.Itoa(index), item)
		}
	default:
		visit(scalarText(value), nil)
	}
}

// applyLiterals walks the literal children and applies the ones the input has.
func (c *composite) applyLiterals(input any, walked *pathelement.WalkedPath, out *doc.Object) {
	switch value := input.(type) {
	case *doc.Object:
		for _, key := range c.literalKeys {
			if member, present := value.Get(key); present {
				c.literals[key].apply(key, member, walked, out)
			}
		}
	case *doc.Array:
		for _, key := range c.literalKeys {
			index, err := strconv.Atoi(key)
			if err != nil {
				// A key that is not a number cannot address an array. The
				// reference implementation ignores the mismatch rather than
				// failing the whole transform.
				continue
			}
			if item, inRange := value.At(index); inRange {
				c.literals[key].apply(key, item, walked, out)
			}
		}
	case nil:
		// Nothing to match: no key was cited by the input.
	default:
		key := scalarText(value)
		if literal, ok := c.literals[key]; ok {
			literal.apply(key, nil, walked, out)
		}
	}
}

// applyComputed tries the computed children in order and stops at the first one
// that claims the key.
func (c *composite) applyComputed(key string, value any, walked *pathelement.WalkedPath, out *doc.Object) {
	for _, child := range c.computed {
		if child.apply(key, value, walked, out) {
			return
		}
	}
}
