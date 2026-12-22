package optimize

import (
	"fmt"
	"strings"

	"github.com/emmansun/golt/internal/doc"
)

// mergeStepsPass merges adjacent steps of the same operation when both specs
// name disjoint literal targets.
//
// Only remove and default are merged. Two adjacent remove steps delete keys, so
// disjoint literal deletions commute and can be expressed as one step. Two
// adjacent default steps fill missing keys; as long as no leaf path of one
// step is equal to or a prefix of a leaf path of the other, the first default
// still wins exactly where it did before. Specs containing wildcards, escapes,
// array indexes or nested empty objects are left alone, because their order
// semantics are harder to prove from the spec alone.
func mergeStepsPass() pass {
	return pass{
		name:    "merge-steps",
		version: 1,
		run:     runMergeSteps,
	}
}

// mergeTree is a parsed spec tree of literal keys. A leaf carries the default
// value, or nil for a remove leaf (whose spec value was the empty string).
type mergeTree struct {
	keys     []string
	children map[string]*mergeTree
	leaf     bool
	value    any
	path     []string
}

func newMergeTree() *mergeTree {
	return &mergeTree{children: make(map[string]*mergeTree)}
}

// parseLiteralSpec parses one remove or default spec into a literal tree.
func parseLiteralSpec(operation string, value any) (*mergeTree, []string, error) {
	object, ok := value.(*doc.Object)
	if !ok {
		return nil, nil, fmt.Errorf("spec is not an object")
	}
	if object.Len() == 0 {
		return nil, nil, fmt.Errorf("spec is an empty object")
	}
	return parseLiteralObject(operation, object, nil, nil)
}

func parseLiteralObject(operation string, object *doc.Object, path []string, leaves *[]string) (*mergeTree, []string, error) {
	node := newMergeTree()
	if leaves == nil {
		leaves = new([]string)
	}
	for _, key := range object.Keys() {
		if !mergeKeyAllowed(key) {
			return nil, nil, fmt.Errorf("key %q is not a plain literal key", key)
		}
		raw, _ := object.Get(key)
		childPath := append(append([]string(nil), path...), key)
		childObject, isObject := raw.(*doc.Object)
		if isObject {
			if childObject.Len() == 0 {
				return nil, nil, fmt.Errorf("key %q has a nested empty object", key)
			}
			child, _, err := parseLiteralObject(operation, childObject, childPath, leaves)
			if err != nil {
				return nil, nil, err
			}
			node.keys = append(node.keys, key)
			node.children[key] = child
			continue
		}
		if operation == "remove" {
			text, isString := raw.(string)
			if !isString || strings.TrimSpace(text) != "" {
				return nil, nil, fmt.Errorf("remove leaf %q is not an empty string", strings.Join(childPath, "."))
			}
		}
		leaf := &mergeTree{leaf: true, value: raw, path: childPath}
		node.keys = append(node.keys, key)
		node.children[key] = leaf
		*leaves = append(*leaves, strings.Join(childPath, "\x00"))
	}
	return node, *leaves, nil
}

// mergeKeyAllowed reports whether key is a literal name a merged default or
// remove step can carry without relying on wildcards, escapes or array index
// semantics.
func mergeKeyAllowed(key string) bool {
	if !plainSegment(key) {
		return false
	}
	return !numericKey(key)
}

func numericKey(key string) bool {
	if key == "" {
		return false
	}
	start := 0
	if key[0] == '-' {
		start = 1
	}
	if start == len(key) {
		return false
	}
	for index := start; index < len(key); index++ {
		if key[index] < '0' || key[index] > '9' {
			return false
		}
	}
	return true
}

// mergeTrees merges src into dst, preserving the order of dst's keys followed
// by the new keys of src. It returns the path of the first overlapping leaf
// pair when the two trees are not provably disjoint.
func mergeTrees(dst, src *mergeTree, path []string) (string, bool) {
	for _, key := range src.keys {
		childPath := append(append([]string(nil), path...), key)
		incoming := src.children[key]
		existing, present := dst.children[key]
		if !present {
			dst.keys = append(dst.keys, key)
			dst.children[key] = incoming
			continue
		}
		if existing.leaf || incoming.leaf {
			return strings.Join(childPath, "."), true
		}
		if conflict, overlap := mergeTrees(existing, incoming, childPath); overlap {
			return conflict, true
		}
	}
	return "", false
}

// mergeTreeValue renders a merged literal tree back into a spec value.
func mergeTreeValue(node *mergeTree) any {
	if node.leaf {
		if node.value == nil {
			return nil
		}
		return doc.Clone(node.value)
	}
	object := doc.NewObjectSize(len(node.keys))
	for _, key := range node.keys {
		object.Set(key, mergeTreeValue(node.children[key]))
	}
	return object
}

// mergeRun is the outcome of trying to merge one adjacent run of steps.
type mergeRun struct {
	start   int
	end     int
	result  PassResult
	merged  any
	success bool
}

func runMergeSteps(spec *doc.Array) ([]PassResult, bool) {
	runs := make([]mergeRun, 0)
	results := make([]PassResult, 0)
	index := 0
	for index < spec.Len() {
		step, ok := stepAt(spec, index)
		if !ok {
			index++
			continue
		}
		operation, ok := stepOperation(step)
		if !ok || (operation != "remove" && operation != "default") {
			index++
			continue
		}
		end := index + 1
		for end < spec.Len() {
			next, ok := stepAt(spec, end)
			if !ok {
				break
			}
			nextOperation, ok := stepOperation(next)
			if !ok || nextOperation != operation {
				break
			}
			end++
		}
		if end-index < 2 {
			index = end
			continue
		}
		run := mergeOneRun(spec, index, end-1, operation)
		runs = append(runs, run)
		results = append(results, run.result)
		index = end
	}
	if len(runs) == 0 {
		return results, false
	}
	changed := false
	byStart := make(map[int]mergeRun, len(runs))
	for _, run := range runs {
		if run.success {
			changed = true
			byStart[run.start] = run
		}
	}
	if !changed {
		return results, false
	}
	skip := make(map[int]bool)
	for _, run := range runs {
		if !run.success {
			continue
		}
		for removed := run.start + 1; removed <= run.end; removed++ {
			skip[removed] = true
		}
	}
	items := make([]any, 0, spec.Len())
	for position := 0; position < spec.Len(); position++ {
		if skip[position] {
			continue
		}
		item, _ := spec.At(position)
		if run, ok := byStart[position]; ok {
			step := item.(*doc.Object)
			step.Set("spec", run.merged)
		}
		items = append(items, item)
	}
	replaceItems(spec, items)
	return results, true
}

func mergeOneRun(spec *doc.Array, start, end int, operation string) mergeRun {
	location := fmt.Sprintf("$[%d]", start)
	count := end - start + 1
	run := mergeRun{start: start, end: end}
	fail := func(reason string) mergeRun {
		run.result = PassResult{
			Name:     "merge-steps",
			Version:  1,
			Status:   PassSkipped,
			Location: location,
			Reason:   reason,
		}
		return run
	}
	trees := make([]*mergeTree, 0, count)
	for position := start; position <= end; position++ {
		step, _ := stepAt(spec, position)
		if step.Len() != 2 {
			return fail("step has fields other than operation and spec")
		}
		operationSpec, ok := step.Get("spec")
		if !ok {
			return fail("step has no spec")
		}
		tree, _, err := parseLiteralSpec(operation, operationSpec)
		if err != nil {
			return fail(err.Error())
		}
		trees = append(trees, tree)
	}
	merged := trees[0]
	for _, incoming := range trees[1:] {
		if conflict, overlap := mergeTrees(merged, incoming, nil); overlap {
			return fail("target path " + conflict + " overlaps across adjacent steps")
		}
	}
	conditions := []string{
		"operation is " + operation,
		fmt.Sprintf("%d adjacent steps of the same operation", count),
		"all keys are plain literals without wildcards, escapes or array indexes",
	}
	if operation == "default" {
		conditions = append(conditions, "default leaf paths do not overlap so the first default still wins")
	} else {
		conditions = append(conditions, "remove leaf paths do not overlap")
	}
	run.result = PassResult{
		Name:       "merge-steps",
		Version:    1,
		Status:     PassApplied,
		Location:   location,
		Conditions: conditions,
		Rewrite:    fmt.Sprintf("merged %d adjacent %s steps into one", count, operation),
	}
	run.merged = mergeTreeValue(merged)
	run.success = true
	return run
}
