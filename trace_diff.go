package golt

import (
	"encoding/json"
	"reflect"
	"strconv"
	"strings"

	"github.com/emmansun/golt/internal/doc"
	"github.com/emmansun/golt/internal/trace"
)

// diffDocuments lists how after differs from before, both of them snapshots
// taken by Trace.
func diffDocuments(before, after any) []Change {
	changes := make([]Change, 0)
	diffValues(trace.Root, before, after, &changes)
	return changes
}

func diffValues(path string, before, after any, changes *[]Change) {
	switch typed := before.(type) {
	case *doc.Object:
		other, ok := after.(*doc.Object)
		if !ok {
			recordChange(changes, path, ChangeChanged, before, after)
			return
		}
		seen := make(map[string]bool, typed.Len())
		for _, key := range typed.Keys() {
			seen[key] = true
			beforeValue, _ := typed.Get(key)
			afterValue, exists := other.Get(key)
			if !exists {
				recordChange(changes, trace.JoinKey(path, key), ChangeRemoved, beforeValue, nil)
				continue
			}
			diffValues(trace.JoinKey(path, key), beforeValue, afterValue, changes)
		}
		for _, key := range other.Keys() {
			if seen[key] {
				continue
			}
			afterValue, _ := other.Get(key)
			recordChange(changes, trace.JoinKey(path, key), ChangeAdded, nil, afterValue)
		}
	case *doc.Array:
		other, ok := after.(*doc.Array)
		if !ok {
			recordChange(changes, path, ChangeChanged, before, after)
			return
		}
		common := typed.Len()
		if other.Len() < common {
			common = other.Len()
		}
		for index := 0; index < common; index++ {
			beforeValue, _ := typed.At(index)
			afterValue, _ := other.At(index)
			diffValues(trace.JoinIndexText(path, strconv.Itoa(index)), beforeValue, afterValue, changes)
		}
		for index := common; index < other.Len(); index++ {
			afterValue, _ := other.At(index)
			recordChange(changes, trace.JoinIndexText(path, strconv.Itoa(index)), ChangeAdded, nil, afterValue)
		}
		for index := common; index < typed.Len(); index++ {
			beforeValue, _ := typed.At(index)
			recordChange(changes, trace.JoinIndexText(path, strconv.Itoa(index)), ChangeRemoved, beforeValue, nil)
		}
	default:
		if sameValue(before, after) {
			return
		}
		recordChange(changes, path, ChangeChanged, before, after)
	}
}

func recordChange(changes *[]Change, path string, kind ChangeKind, before, after any) {
	*changes = append(*changes, Change{
		Path:   path,
		Kind:   kind,
		Before: doc.Clone(before),
		After:  doc.Clone(after),
	})
}

// sameValue reports whether two scalars are the same JSON value. Numbers
// compare by their literal text, because 2 and 2.0 are different values in the
// document model.
func sameValue(before, after any) bool {
	if number, ok := before.(json.Number); ok {
		other, isNumber := after.(json.Number)
		return isNumber && number == other
	}
	return reflect.DeepEqual(before, after)
}

// unmatchedInput lists the leaf paths of input that no rule among matched
// claimed. A leaf under a claimed path is covered, because the rule took the
// whole subtree.
func unmatchedInput(input any, matched []string) []string {
	unmatched := make([]string, 0)
	collectUnmatched(input, trace.Root, matched, &unmatched)
	return unmatched
}

func collectUnmatched(value any, path string, matched []string, unmatched *[]string) {
	switch typed := value.(type) {
	case *doc.Object:
		if typed.Len() > 0 {
			for _, key := range typed.Keys() {
				member, _ := typed.Get(key)
				collectUnmatched(member, trace.JoinKey(path, key), matched, unmatched)
			}
			return
		}
	case *doc.Array:
		if typed.Len() > 0 {
			for index, item := range typed.Items() {
				collectUnmatched(item, trace.JoinIndexText(path, strconv.Itoa(index)), matched, unmatched)
			}
			return
		}
	}
	if !claimed(path, matched) {
		*unmatched = append(*unmatched, path)
	}
}

func claimed(path string, matched []string) bool {
	for _, candidate := range matched {
		if candidate == trace.Root {
			return true
		}
		if candidate == path {
			return true
		}
		if strings.HasPrefix(path, candidate) && len(path) > len(candidate) {
			next := path[len(candidate)]
			if next == '.' || next == '[' {
				return true
			}
		}
	}
	return false
}
