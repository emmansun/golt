package optimize

import (
	"fmt"

	"github.com/emmansun/golt/internal/doc"
)

// emptyStepPass removes steps whose spec is proven to be an identity on every
// document.
//
// The proof is per operation and comes from the operation implementations:
// modify-* with an empty spec has no children to write, remove with an empty
// spec names no key to delete, and both return every document unchanged. Other
// operations are not identities with an empty spec: default turns a null
// document into an empty object, shift rebuilds the output document, sort
// still sorts, and cardinality refuses an empty spec when it is compiled.
func emptyStepPass() pass {
	return pass{
		name:    "empty-step",
		version: 1,
		run:     runEmptyStep,
	}
}

func runEmptyStep(spec *doc.Array) ([]PassResult, bool) {
	results := make([]PassResult, 0)
	removable := make([]int, 0)
	for index := 0; index < spec.Len(); index++ {
		step, ok := stepAt(spec, index)
		if !ok {
			continue
		}
		operation, ok := stepOperation(step)
		if !ok {
			continue
		}
		operationSpec, hasSpec := step.Get("spec")
		emptyObject, isObject := operationSpec.(*doc.Object)
		if !hasSpec || !isObject || emptyObject.Len() != 0 {
			continue
		}
		location := fmt.Sprintf("$[%d]", index)
		switch operation {
		case "modify-overwrite-beta", "modify-default-beta", "modify-define-beta":
			removable = append(removable, index)
			results = append(results, PassResult{
				Name:     "empty-step",
				Version:  1,
				Status:   PassApplied,
				Location: location,
				Conditions: []string{
					"operation is " + operation,
					"spec is an empty object",
					"a modify step with no children writes nothing and returns every document unchanged",
				},
				Rewrite: "removed empty " + operation + " step",
			})
		case "remove":
			removable = append(removable, index)
			results = append(results, PassResult{
				Name:     "empty-step",
				Version:  1,
				Status:   PassApplied,
				Location: location,
				Conditions: []string{
					"operation is remove",
					"spec is an empty object",
					"a remove step with no keys deletes nothing and returns every document unchanged",
				},
				Rewrite: "removed empty remove step",
			})
		case "default":
			results = append(results, PassResult{
				Name:     "empty-step",
				Version:  1,
				Status:   PassSkipped,
				Location: location,
				Reason:   "an empty default step replaces a null document with an empty object",
			})
		case "shift":
			results = append(results, PassResult{
				Name:     "empty-step",
				Version:  1,
				Status:   PassSkipped,
				Location: location,
				Reason:   "a shift step rebuilds the output document",
			})
		case "sort":
			results = append(results, PassResult{
				Name:     "empty-step",
				Version:  1,
				Status:   PassSkipped,
				Location: location,
				Reason:   "a sort step still sorts the document",
			})
		case "cardinality":
			results = append(results, PassResult{
				Name:     "empty-step",
				Version:  1,
				Status:   PassSkipped,
				Location: location,
				Reason:   "cardinality rejects an empty spec when it is compiled",
			})
		}
	}
	if len(removable) == 0 {
		return results, false
	}
	if len(removable) == spec.Len() {
		// A chainr spec must contain at least one step, so removing every
		// step would leave an invalid spec. Report every removal as skipped.
		for position := range results {
			if results[position].Status != PassApplied {
				continue
			}
			results[position].Status = PassSkipped
			results[position].Rewrite = ""
			results[position].Reason = "removing every step would leave an empty chain"
		}
		return results, false
	}
	drop := make(map[int]bool, len(removable))
	for _, index := range removable {
		drop[index] = true
	}
	items := make([]any, 0, spec.Len()-len(removable))
	for index := 0; index < spec.Len(); index++ {
		if drop[index] {
			continue
		}
		item, _ := spec.At(index)
		items = append(items, item)
	}
	replaceItems(spec, items)
	return results, true
}
