package optimize

import (
	"fmt"
	"strings"

	"github.com/emmansun/golt/internal/doc"
	"github.com/emmansun/golt/internal/pathelement"
	"github.com/emmansun/golt/internal/traversr"
)

// shiftRootKey is the output wrapper member shift writes every writer under.
// It is not exported by the shift package, so the static analysis uses the
// same literal and the candidate compile check catches any drift.
const shiftRootKey = "root"

// remainingWriter is one writer path that stays in the reduced shift spec, or
// one placeholder writer a rewritten node keeps.
type remainingWriter struct {
	raw      string
	location string
	label    string
}

type remainingAnalysis struct {
	writers []remainingWriter
	results []PassResult
}

type writerPrefix struct {
	prefix []string
	err    error
}

type writerOverlap int

const (
	writerDisjoint writerOverlap = iota
	writerConflicts
	writerAmbiguous
)

func writerTraversal(writer string) (*pathelement.Traversal, error) {
	dotNotation := shiftRootKey
	if strings.TrimSpace(writer) != "" {
		dotNotation = shiftRootKey + "." + writer
	}
	return pathelement.NewTraversal(dotNotation, traversr.Shift{})
}

func writerPrefixInfo(writer string, cache map[string]writerPrefix) writerPrefix {
	if info, ok := cache[writer]; ok {
		return info
	}
	traversal, err := writerTraversal(writer)
	var info writerPrefix
	if err != nil {
		info.err = err
	} else {
		info.prefix = pathelement.TraversalLiteralPrefix(traversal)
	}
	cache[writer] = info
	return info
}

// writerRelation reports whether writer can be proven disjoint from a plain
// target path. A plain target is compared directly; a writer with dynamic
// parts can only be proven disjoint when its fixed literal prefix differs from
// the target at some segment before either path ends.
func writerRelation(writer, target string, _ []string, targetFull []string, cache map[string]writerPrefix) (writerOverlap, string) {
	if _, ok := plainPath(writer); ok {
		if pathsOverlap(writer, target) {
			return writerConflicts, ""
		}
		return writerDisjoint, ""
	}
	info := writerPrefixInfo(writer, cache)
	if info.err != nil {
		return writerAmbiguous, info.err.Error()
	}
	shared := len(info.prefix)
	if len(targetFull) < shared {
		shared = len(targetFull)
	}
	for index := 0; index < shared; index++ {
		if info.prefix[index] != targetFull[index] {
			return writerDisjoint, ""
		}
	}
	return writerAmbiguous, ""
}

func splitRuleKeys(raw string) []string {
	parts := strings.Split(raw, "|")
	for len(parts) > 1 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}

func referenceAllows(base int, ref pathelement.BackReference) bool {
	index := base - ref.PathIndex
	if ref.Kind == pathelement.RefValue {
		return index >= 1
	}
	return index >= 2
}

func referenceDescription(ref pathelement.BackReference) string {
	if ref.Kind == pathelement.RefValue {
		return fmt.Sprintf("value reference at path index %d", ref.PathIndex)
	}
	return fmt.Sprintf("key reference at path index %d", ref.PathIndex)
}

// analyzeRemainingRules walks the original spec tree outside the selected
// lookup nodes. It records every writer path that stays in place and reports
// references that would resolve differently once the whole spec is nested
// under the staging input member.
func analyzeRemainingRules(stepSpec *doc.Object, selected map[*doc.Object]*lookupNode, stepLocation string) remainingAnalysis {
	analysis := remainingAnalysis{}
	analyzeSpecObject(stepSpec, 0, stepLocation, selected, &analysis)
	return analysis
}

func analyzeSpecObject(object *doc.Object, parentDepth int, location string, selected map[*doc.Object]*lookupNode, analysis *remainingAnalysis) {
	if object == nil {
		return
	}
	for _, rawKey := range object.Keys() {
		raw, _ := object.Get(rawKey)
		keyLocation := childLocation(location, rawKey)
		depth := parentDepth + 1
		for _, key := range splitRuleKeys(rawKey) {
			element, err := pathelement.ParseMatchable(key)
			if err != nil {
				analysis.results = append(analysis.results, lookupCandidate(keyLocation,
					fmt.Sprintf("remaining rule key %q cannot be parsed to check its references", key)))
				continue
			}
			for _, ref := range pathelement.ElementBackReferences(element) {
				if referenceAllows(depth, ref) {
					continue
				}
				analysis.results = append(analysis.results, lookupCandidate(keyLocation,
					fmt.Sprintf("remaining key %q would resolve differently after wrapping the step under %q (%s)",
						key, stagingInputKey, referenceDescription(ref))))
				break
			}
		}
		if childObject, ok := raw.(*doc.Object); ok {
			if _, isSelected := selected[childObject]; isSelected {
				continue
			}
			analyzeSpecObject(childObject, depth, keyLocation, selected, analysis)
			continue
		}
		analyzeLeafWriters(raw, depth, keyLocation, analysis)
	}
}

func analyzeLeafWriters(raw any, depth int, location string, analysis *remainingAnalysis) {
	base := depth + 1
	switch typed := raw.(type) {
	case string:
		analyzeOneWriter(typed, base, location, analysis)
	case *doc.Array:
		for _, item := range typed.Items() {
			writer, ok := item.(string)
			if !ok {
				analysis.results = append(analysis.results, lookupCandidate(location,
					"remaining rule writer is not a string or array of strings"))
				continue
			}
			analyzeOneWriter(writer, base, location, analysis)
		}
	case nil:
	default:
		analysis.results = append(analysis.results, lookupCandidate(location,
			"remaining rule writer is not a string or array of strings"))
	}
}

func analyzeOneWriter(writer string, base int, location string, analysis *remainingAnalysis) {
	traversal, err := writerTraversal(writer)
	if err != nil {
		analysis.results = append(analysis.results, lookupCandidate(location,
			fmt.Sprintf("remaining writer %q cannot be parsed to check its references", writer)))
		analysis.writers = append(analysis.writers, remainingWriter{raw: writer, location: location, label: "remaining writer"})
		return
	}
	for _, ref := range pathelement.TraversalBackReferences(traversal) {
		if referenceAllows(base, ref) {
			continue
		}
		analysis.results = append(analysis.results, lookupCandidate(location,
			fmt.Sprintf("remaining writer %q would resolve differently after wrapping the step under %q (%s)",
				writer, stagingInputKey, referenceDescription(ref))))
		break
	}
	analysis.writers = append(analysis.writers, remainingWriter{raw: writer, location: location, label: "remaining writer"})
}
