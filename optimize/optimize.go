package optimize

import (
	"fmt"
	"strings"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/doc"
	"github.com/emmansun/golt/mapping"
)

// canonicalBytes encodes a value the same way the behaviour comparison does,
// so both sides of a proposal are measured with one fixed encoding.
func canonicalBytes(value any) ([]byte, error) {
	return golt.CanonicalJSON(value)
}

// pass is one conservative rewrite rule.
type pass struct {
	name    string
	version int
	run     func(spec *doc.Array) ([]PassResult, bool)
}

// ProposeJSON decodes a chainr spec from JSON text and proposes rewrites for
// it. The original text is never modified; Before.SourceBytes records its
// length so a caller can see whether formatting would masquerade as a saving.
func ProposeJSON(data []byte, opts Options) (*Proposal, error) {
	decoded, err := golt.Decode(data)
	if err != nil {
		return nil, &mapping.Error{Code: mapping.CodeDecode, Message: fmt.Sprintf("optimize: decoding spec: %v", err)}
	}
	proposal, err := Propose(decoded, opts)
	if err != nil {
		return nil, err
	}
	proposal.Before.SourceBytes = len(data)
	return proposal, nil
}

// Propose proposes conservative rewrites of a chainr spec value.
//
// The spec is compiled first so an invalid program is reported as an error
// rather than optimized. Each pass works on an independent copy of the spec.
// A rewrite is adopted only when its static conditions hold; the resulting
// candidate is compiled again before it is returned. Candidate is nil when no
// pass applied a rewrite, and Propose never runs a fixture comparison: the
// caller verifies the candidate with the verify package before adopting it.
func Propose(spec any, opts Options) (*Proposal, error) {
	entries, ok := spec.(*doc.Array)
	if !ok {
		return nil, &golt.SpecError{Reason: "optimize expects a JSON array of chainr steps - Malformed spec."}
	}
	if _, err := golt.Chain(entries); err != nil {
		return nil, fmt.Errorf("optimize: compiling spec: %w", err)
	}
	before := statsOf(entries, 0)
	working := doc.Clone(entries).(*doc.Array)

	passes := []pass{emptyStepPass(), mergeStepsPass(), lookupDedupePass()}
	results := make([]PassResult, 0)
	applied := false
	for _, current := range passes {
		found, changed := current.run(working)
		if changed {
			applied = true
		}
		if len(found) == 0 {
			found = []PassResult{{
				Name:     current.name,
				Version:  current.version,
				Status:   PassSkipped,
				Location: "$",
				Reason:   "no matching steps",
			}}
		}
		results = append(results, found...)
	}

	after := statsOf(working, 0)
	proposal := &Proposal{
		SchemaVersion: SchemaVersion,
		Before:        before,
		After:         after,
		Passes:        results,
	}
	if applied {
		if _, err := golt.Chain(working); err != nil {
			return nil, fmt.Errorf("optimize: compiling candidate spec: %w", err)
		}
		proposal.Candidate = working
	}
	return proposal, nil
}

// replaceItems replaces the backing items of an existing spec array value so
// callers holding the spec value keep seeing the rewritten chain.
func replaceItems(array *doc.Array, items []any) {
	*array = *doc.NewArraySize(len(items))
	for _, item := range items {
		array.Append(item)
	}
}

// stepAt returns the step object at index and whether it is an object.
func stepAt(spec *doc.Array, index int) (*doc.Object, bool) {
	item, ok := spec.At(index)
	if !ok {
		return nil, false
	}
	step, ok := item.(*doc.Object)
	return step, ok
}

// stepOperation returns the step's operation string.
func stepOperation(step *doc.Object) (string, bool) {
	value, ok := step.Get("operation")
	if !ok {
		return "", false
	}
	operation, ok := value.(string)
	return operation, ok
}

// plainSegment reports whether s is a non-empty ASCII key that can move
// between shift specs without escaping or path interpretation.
func plainSegment(s string) bool {
	if s == "" {
		return false
	}
	for index := 0; index < len(s); index++ {
		c := s[index]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '_', c == '-':
		default:
			return false
		}
	}
	return true
}

// plainPath splits a dot path that consists of plain literal segments.
func plainPath(s string) ([]string, bool) {
	if s == "" {
		return nil, false
	}
	parts := strings.Split(s, ".")
	for _, part := range parts {
		if !plainSegment(part) {
			return nil, false
		}
	}
	return parts, true
}
