// Package shift implements the shift operation: a spec describes where each part
// of the input document should go in the output document.
//
// The spec is a tree that mirrors the shape of the input. While the input is
// walked, the matching part of the spec is walked with it, and every leaf that
// is reached writes its data to an output path. Wildcards let one spec rule
// stand for many input keys, and references let an output path use the keys
// that were matched on the way down.
package shift

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/emmansun/golt/internal/doc"
	"github.com/emmansun/golt/internal/pathelement"
	"github.com/emmansun/golt/internal/trace"
	"github.com/emmansun/golt/internal/traversr"
)

// rootKey is the member of the output every write path starts with. Wrapping
// the output like this is what makes a spec with no destination, which shifts
// the whole input onto the root, expressible.
const rootKey = "root"

// spec is one node of the spec tree.
type spec interface {
	// pathElement is the parsed left hand side of this node.
	pathElement() pathelement.Matchable
	apply(inputKey string, input any, walked *pathelement.WalkedPath, out *doc.Object) bool
}

// leaf is a spec whose right hand side names output paths.
type leaf struct {
	element pathelement.Matchable
	writers []*pathelement.Traversal

	// path names the left hand side of the rule in the spec; ruleIndex is the
	// rule's slot in the trace table of the transformer.
	path      string
	ruleIndex int
}

func newLeaf(rawKey string, rhs any, parentPath string, rules *[]string) (*leaf, error) {
	element, err := pathelement.ParseMatchable(rawKey)
	if err != nil {
		return nil, err
	}
	writers, err := newWriters(rhs)
	if err != nil {
		return nil, err
	}
	path := nodePath(parentPath, rawKey, element)
	rules_ := *rules
	index := len(rules_)
	*rules = append(rules_, path)
	return &leaf{element: element, writers: writers, path: path, ruleIndex: index}, nil
}

// nodePath names a node of the spec by the path of its left hand side. The
// root node sits at the root of the spec rather than adding a segment of its
// own.
func nodePath(parentPath, rawKey string, element pathelement.Matchable) string {
	if parentPath == "" && rawKey == rootKey {
		return trace.Root
	}
	return trace.JoinSpecPath(parentPath, element.CanonicalForm())
}

func (l *leaf) pathElement() pathelement.Matchable { return l.element }

func (l *leaf) apply(inputKey string, input any, walked *pathelement.WalkedPath, out *doc.Object) bool {
	thisLevel := l.element.Match(inputKey, walked)
	if thisLevel == nil {
		return false
	}

	var data any
	// A child that matched the input key itself blocks its siblings from seeing
	// that key. The special keys do not: they read the key or a value that is
	// already known, so other children still get their turn.
	realChild := false
	switch element := l.element.(type) {
	case pathelement.KeyData:
		// The data was fixed when the spec was built: "#disabled" writes the
		// word "disabled".
		data = thisLevel.Key()
	case pathelement.KeyReference:
		// "$" writes the key that matched.
		data = thisLevel.Key()
	case pathelement.ParentData:
		// "@" writes the value of the level it sits in.
		data = input
	case pathelement.Transposer:
		value, found := element.ObjectEvaluate(walked)
		if !found {
			return false
		}
		data = value
	default:
		data = input
		realChild = true
	}

	// Our own level is part of the walk from here on, so that the write paths
	// can refer to it as &0.
	walked.Add(input, thisLevel)
	recorder := walked.Recorder()
	if recorder == nil {
		for _, writer := range l.writers {
			writer.Write(data, out, walked)
		}
	} else {
		inputPath := walked.DocumentPath(2)
		recorder.Match(l.ruleIndex, inputPath)
		for _, writer := range l.writers {
			keys, ok := writer.WriteKeys(data, out, walked)
			if !ok {
				recorder.UnresolvedWrite(l.ruleIndex, inputPath)
				continue
			}
			recorder.Write(l.ruleIndex, inputPath, outputPath(out, keys))
		}
	}
	walked.RemoveLast()

	if realChild {
		if parent, found := walked.Last(); found {
			parent.Matched.IncrementHashCount()
		}
	}
	return realChild
}

// newWriters parses the right hand side of a leaf.
func newWriters(rhs any) ([]*pathelement.Traversal, error) {
	switch value := rhs.(type) {
	case string:
		writer, err := newWriter(value)
		if err != nil {
			return nil, err
		}
		return []*pathelement.Traversal{writer}, nil
	case *doc.Array:
		writers := make([]*pathelement.Traversal, 0, value.Len())
		for _, item := range value.Items() {
			dotNotation, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("invalid spec, RHS should be a String or array of Strings. Value in question : %v", item)
			}
			writer, err := newWriter(dotNotation)
			if err != nil {
				return nil, err
			}
			writers = append(writers, writer)
		}
		return writers, nil
	case nil:
		// The key still has to match, but nothing is written for it, which is
		// how a spec expresses a removal.
		return nil, nil
	}
	return nil, fmt.Errorf("invalid Shiftr spec RHS.  Should be map, string, or array of strings.  Spec in question : %v", rhs)
}

// newWriter builds the write path for one right hand side string.
func newWriter(dotNotation string) (*pathelement.Traversal, error) {
	path := rootKey
	if strings.TrimSpace(dotNotation) != "" {
		path = rootKey + "." + dotNotation
	}
	return pathelement.NewTraversal(path, traversr.Shift{})
}

// composite is a spec whose right hand side is a map of children.
type composite struct {
	element pathelement.Matchable

	// Children that are not driven by the input: "@", "#", "$" and "@(...)".
	special []spec

	// Children that match an input key exactly, in the order the spec lists
	// them, because that order decides which of two overlapping wildcards wins
	// and the order of the values written to one output path.
	literalKeys []string
	literals    map[string]spec

	// Children that have to be tried against an input key: "&" with children,
	// and every kind of star. Sorted by precedence, not by spec order.
	computed []spec

	strategy strategy
}

func newComposite(rawKey string, specTree *doc.Object, parentPath string, rules *[]string) (*composite, error) {
	element, err := pathelement.ParseMatchable(rawKey)
	if err != nil {
		return nil, err
	}
	if _, ok := element.(pathelement.ParentData); ok {
		return nil, errors.New("@ Shiftr key, can not have children.")
	}
	if _, ok := element.(pathelement.KeyReference); ok {
		return nil, errors.New("$ Shiftr key, can not have children.")
	}

	children, err := newChildren(specTree, nodePath(parentPath, rawKey, element), rules)
	if err != nil {
		return nil, err
	}

	node := &composite{element: element, literals: make(map[string]spec)}
	for _, child := range children {
		switch child.pathElement().(type) {
		case pathelement.KeyData, pathelement.ParentData, pathelement.KeyReference, pathelement.Transposer:
			node.special = append(node.special, child)
		case pathelement.Literal:
			key := child.pathElement().RawKey()
			node.literalKeys = append(node.literalKeys, key)
			node.literals[key] = child
		default:
			node.computed = append(node.computed, child)
		}
	}
	sortComputed(node.computed)
	node.strategy = node.determineStrategy()
	return node, nil
}

func (c *composite) pathElement() pathelement.Matchable { return c.element }

func (c *composite) apply(inputKey string, input any, walked *pathelement.WalkedPath, out *doc.Object) bool {
	thisLevel := c.element.Match(inputKey, walked)
	if thisLevel == nil {
		return false
	}

	// "@(...)" replaces the input with what it finds elsewhere in the document.
	if element, ok := c.element.(pathelement.Transposer); ok {
		value, found := element.ObjectEvaluate(walked)
		if !found {
			return false
		}
		input = value
	}

	walked.Add(input, thisLevel)

	// The special children always run when their parent matched, and none of
	// them claims the input key, so they cannot hide anything from the rest.
	for _, child := range c.special {
		child.apply(inputKey, input, walked, out)
	}

	c.process(input, walked, out)

	walked.RemoveLast()
	if parent, found := walked.Last(); found {
		parent.Matched.IncrementHashCount()
	}
	return true
}

// newChildren parses one map of the spec into the specs of its children, having
// split the "|" keys and rejected two keys that mean the same thing.
func newChildren(specTree *doc.Object, parentPath string, rules *[]string) ([]spec, error) {
	if specTree.Len() == 0 {
		return nil, errors.New("Shift ShiftrSpec format error : ShiftrSpec line with empty {} as value is not valid.")
	}
	var children []spec
	seen := make(map[string]bool, specTree.Len())
	for _, rawLhs := range specTree.Keys() {
		rawRhs, _ := specTree.Get(rawLhs)
		for _, key := range splitOr(rawLhs) {
			child, err := newSpec(key, rawRhs, parentPath, rules)
			if err != nil {
				return nil, err
			}
			canonical := child.pathElement().CanonicalForm()
			if seen[canonical] {
				return nil, errors.New("Duplicate canonical key found : " + canonical)
			}
			seen[canonical] = true
			children = append(children, child)
		}
	}
	return children, nil
}

// newSpec builds the spec for one key and its right hand side.
func newSpec(key string, rhs any, parentPath string, rules *[]string) (spec, error) {
	if specTree, isMap := rhs.(*doc.Object); isMap {
		return newComposite(key, specTree, parentPath, rules)
	}
	return newLeaf(key, rhs, parentPath, rules)
}

// splitOr splits the "or" sugar "rating|Rating" into its keys. Trailing empty
// keys are dropped, as a split of a string always does.
func splitOr(key string) []string {
	parts := strings.Split(key, "|")
	for len(parts) > 1 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}

// sortComputed puts the more specific computed children first, so that the first
// one to match an input key is also the one that deserves it.
//
// The sort is stable, so two children that tie keep the order of the spec.
func sortComputed(children []spec) {
	sort.SliceStable(children, func(i, j int) bool {
		left, right := children[i].pathElement(), children[j].pathElement()
		leftRank, rightRank := pathelement.Precedence(left), pathelement.Precedence(right)
		if leftRank != rightRank {
			return leftRank < rightRank
		}
		leftCanonical, rightCanonical := left.CanonicalForm(), right.CanonicalForm()
		if len(leftCanonical) != len(rightCanonical) {
			return len(leftCanonical) > len(rightCanonical)
		}
		return leftCanonical < rightCanonical
	})
}

// scalarText renders an input scalar as a key, which is what matching a scalar
// against a spec means.
func scalarText(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	case bool:
		return strconv.FormatBool(v)
	}
	return fmt.Sprint(value)
}
