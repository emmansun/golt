package modifier

import (
	"strconv"

	"github.com/emmansun/golt/internal/doc"
	"github.com/emmansun/golt/internal/pathelement"
)

// strategy is how a composite walks the input against its children.
type strategy int

const (
	// allLiterals applies every literal child, whether the input has its key or
	// not. A missing key is not something to skip over: it is the point of
	// entry for a value the spec wants there.
	allLiterals strategy = iota
	// computedOnly walks the input, trying each key against the computed
	// children.
	computedOnly
	// conflict tries each input key against the literal children first and the
	// computed children second, because both can claim the same key and only
	// one of them may have it.
	conflict
	// allLiteralsWithComputed runs both groups, in that order, because no input
	// key can match a member of both.
	allLiteralsWithComputed
)

// determineStrategy decides which of the four ways of walking the input applies.
func (c *composite) determineStrategy() strategy {
	switch {
	case len(c.computed) == 0:
		return allLiterals
	case len(c.literalKeys) == 0:
		return computedOnly
	case c.mode == Definr && isListType(c.dataType):
		// Whether an index may be defined depends on the size the input list
		// had, and a literal child applied on its own would not know that. So
		// each key is offered to the literal child and then to the computed
		// ones, in that order.
		return conflict
	}
	return allLiteralsWithComputed
}

// isListType reports whether the spec walks array indices.
func isListType(kind dataType) bool {
	_, ok := kind.(*listType)
	return ok
}

// originalSize is the size the list had when the walk entered it, or -1 when the
// level does not know, which makes every member present, null included.
func originalSize(walked *pathelement.WalkedPath) int {
	last, found := walked.Last()
	if !found {
		return -1
	}
	size, ok := last.Matched.OrigSize()
	if !ok {
		return -1
	}
	return size
}

// process walks input against the children of this composite.
func (s strategy) process(c *composite, input optional, walked *pathelement.WalkedPath, context *doc.Object) {
	switch value := input.value.(type) {
	case nil:
		// Nothing to match: no key was cited at all.
	case *doc.Object:
		s.processMap(c, value, walked, context)
	case *doc.Array:
		s.processList(c, value, walked, context)
	default:
		s.processScalar(c, scalarText(value), walked, context)
	}
}

func (s strategy) processMap(c *composite, input *doc.Object, walked *pathelement.WalkedPath, context *doc.Object) {
	switch s {
	case allLiterals:
		c.applyLiteralsInObject(input, walked, context)
	case computedOnly:
		c.eachMember(input, walked, context, c.applyComputed)
	case conflict:
		c.eachMember(input, walked, context, c.applyLiteralOrComputed)
	case allLiteralsWithComputed:
		c.applyLiteralsInObject(input, walked, context)
		c.eachMember(input, walked, context, c.applyComputed)
	}
}

func (s strategy) processList(c *composite, input *doc.Array, walked *pathelement.WalkedPath, context *doc.Object) {
	size := originalSize(walked)
	switch s {
	case allLiterals:
		c.applyLiteralsInArray(input, size, walked, context)
	case computedOnly:
		c.eachIndex(input, size, walked, context, c.applyComputed)
	case conflict:
		c.eachIndex(input, size, walked, context, c.applyLiteralOrComputed)
	case allLiteralsWithComputed:
		c.applyLiteralsInArray(input, size, walked, context)
		c.eachIndex(input, size, walked, context, c.applyComputed)
	}
}

func (s strategy) processScalar(c *composite, key string, walked *pathelement.WalkedPath, context *doc.Object) {
	switch s {
	case allLiterals:
		c.applyLiteralToScalar(key, walked, context)
	case computedOnly:
		c.applyComputed(key, absent(), walked, context)
	case conflict:
		c.applyLiteralOrComputed(key, absent(), walked, context)
	case allLiteralsWithComputed:
		c.applyLiteralToScalar(key, walked, context)
		c.applyComputed(key, absent(), walked, context)
	}
}

// visitor is what to do with one key of the input and the value behind it.
type visitor func(key string, value optional, walked *pathelement.WalkedPath, context *doc.Object)

// eachMember visits every member of the input once, in document order.
func (c *composite) eachMember(input *doc.Object, walked *pathelement.WalkedPath, context *doc.Object, visit visitor) {
	for _, key := range input.Keys() {
		member, _ := input.Get(key)
		visit(key, present(member), walked, context)
	}
}

// eachIndex visits every index of the input once. A null that the spec itself
// padded on is not a value the input had, so it is offered as absent.
func (c *composite) eachIndex(input *doc.Array, size int, walked *pathelement.WalkedPath, context *doc.Object, visit visitor) {
	for index, item := range input.Items() {
		value := absent()
		if item != nil || size < 0 || index < size {
			value = present(item)
		}
		visit(strconv.Itoa(index), value, walked, context)
	}
}

// applyLiteralsInObject applies every literal child, taking the value the input
// has for its key or nothing at all.
func (c *composite) applyLiteralsInObject(input *doc.Object, walked *pathelement.WalkedPath, context *doc.Object) {
	for _, key := range c.literalKeys {
		value := absent()
		if member, exists := input.Get(key); exists {
			value = present(member)
		}
		c.literals[key].apply(key, value, walked, context)
	}
}

// applyLiteralsInArray applies every literal child, which addresses an element
// by index. A child is applied even when its index is past the end of the list,
// because that is how a key that ends in "?" gets to see that there is nothing
// there.
func (c *composite) applyLiteralsInArray(input *doc.Array, size int, walked *pathelement.WalkedPath, context *doc.Object) {
	for _, key := range c.literalKeys {
		value := absent()
		if index, err := strconv.Atoi(key); err == nil && index >= 0 && index < input.Len() {
			member, _ := input.At(index)
			if member != nil || size < 0 || index < size {
				value = present(member)
			}
		}
		c.literals[key].apply(key, value, walked, context)
	}
}

// applyLiteralToScalar offers a scalar to the literal child of its own text.
func (c *composite) applyLiteralToScalar(key string, walked *pathelement.WalkedPath, context *doc.Object) {
	if literal, ok := c.literals[key]; ok {
		literal.apply(key, absent(), walked, context)
	}
}

// applyLiteralOrComputed gives the key to the literal child that names it, and
// only otherwise to the computed children.
func (c *composite) applyLiteralOrComputed(key string, value optional, walked *pathelement.WalkedPath, context *doc.Object) {
	if literal, ok := c.literals[key]; ok {
		literal.apply(key, value, walked, context)
		return
	}
	c.applyComputed(key, value, walked, context)
}

// applyComputed tries the computed children in order and stops at the first one
// that claims the key.
func (c *composite) applyComputed(key string, value optional, walked *pathelement.WalkedPath, context *doc.Object) {
	for _, child := range c.computed {
		if child.apply(key, value, walked, context) {
			return
		}
	}
}
