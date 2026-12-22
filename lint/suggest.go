package lint

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

// replaceSuggestion proposes swapping name for the nearest known candidate.
// The candidates are compared case insensitively, so a wrong capitalisation is
// still a distance zero match. A tie breaks on the lexicographically smaller
// name, which keeps the suggestion independent of map iteration order. No
// suggestion is returned when every candidate is further than the input length
// allows: a guess that far away is noise rather than help.
func replaceSuggestion(path, name string, candidates []string) []Suggestion {
	nearest, ok := nearestName(name, candidates)
	if !ok {
		return nil
	}
	return []Suggestion{{
		Kind:     SuggestionReplace,
		Message:  fmt.Sprintf("replace %q with %q", name, nearest),
		Path:     path,
		Value:    nearest,
		Expected: name,
	}}
}

// replaceFunctionSuggestion proposes swapping the function name inside one
// modification expression for the nearest known function, keeping the leading
// '=', the arguments and the rest of the text. The value is the whole rewritten
// expression, because that is the value a replace edit sets at the path; the
// finding itself stays pointed at the expression path.
func replaceFunctionSuggestion(path, expression, name string, candidates []string) []Suggestion {
	nearest, ok := nearestName(name, candidates)
	if !ok {
		return nil
	}
	rewritten := "=" + nearest + expression[1+len(name):]
	return []Suggestion{{
		Kind:     SuggestionReplaceFunction,
		Message:  fmt.Sprintf("replace function %q with %q, keeping the arguments and the rest of the expression", name, nearest),
		Path:     path,
		Value:    rewritten,
		Expected: expression,
	}}
}

func nearestName(name string, candidates []string) (string, bool) {
	target := strings.ToLower(name)
	limit := suggestionDistanceLimit(target)
	best := ""
	bestDistance := limit + 1
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		distance := editDistance(target, strings.ToLower(candidate))
		if distance > limit {
			continue
		}
		if distance < bestDistance || (distance == bestDistance && candidate < best) {
			best = candidate
			bestDistance = distance
		}
	}
	return best, best != ""
}

// suggestionDistanceLimit caps how far a typo may be from a known name. Short
// names allow one edit, medium names two and longer names three, so a short
// unknown name does not match an unrelated long candidate.
func suggestionDistanceLimit(name string) int {
	length := utf8.RuneCountInString(name)
	switch {
	case length <= 3:
		return 1
	case length <= 8:
		return 2
	default:
		return 3
	}
}

// editDistance is the Levenshtein distance between a and b, counted in runes
// so a non-ASCII name is one edit per character rather than per UTF-8 byte.
func editDistance(a, b string) int {
	left := []rune(a)
	right := []rune(b)
	if len(left) == 0 {
		return len(right)
	}
	if len(right) == 0 {
		return len(left)
	}
	previous := make([]int, len(right)+1)
	current := make([]int, len(right)+1)
	for j := range previous {
		previous[j] = j
	}
	for i := 1; i <= len(left); i++ {
		current[0] = i
		for j := 1; j <= len(right); j++ {
			cost := 1
			if left[i-1] == right[j-1] {
				cost = 0
			}
			current[j] = min(previous[j]+1, current[j-1]+1, previous[j-1]+cost)
		}
		previous, current = current, previous
	}
	return previous[len(right)]
}

// sortedNames returns the keys of a name set in sorted order, so a suggestion
// never depends on map iteration order.
func sortedNames(names map[string]bool) []string {
	list := make([]string, 0, len(names))
	for name := range names {
		list = append(list, name)
	}
	sort.Strings(list)
	return list
}
