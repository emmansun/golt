package lint

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"

	"github.com/emmansun/golt"
)

// Reasons an edit is skipped by [Apply].
const (
	// SkipStale: the report was not produced from the text being edited, or
	// carries no source digest at all, so nothing is applied.
	SkipStale = "stale"
	// SkipOverlap: the edit shares bytes with another selected edit, so the
	// whole group is refused rather than guessing which one wins.
	SkipOverlap = "overlap"
	// SkipMissingTarget: the path is not in the text, or the value there is no
	// longer the value the suggestion expected.
	SkipMissingTarget = "missing-target"
	// SkipUnsupported: the suggestion cannot be applied to text, for example
	// an unknown kind, a kind whose value has the wrong shape, or a suggestion
	// with no expected value.
	SkipUnsupported = "unsupported"
)

// SuggestionRef points at one suggestion: the index of its finding in
// Report.Findings and the index of the suggestion in that finding.
type SuggestionRef struct {
	Finding    int `json:"finding"`
	Suggestion int `json:"suggestion"`
}

// ApplyOptions selects which suggestions [Apply] considers. An empty Refs
// applies every suggestion in the report; suggestions that are not selected do
// not take part and are not reported.
type ApplyOptions struct {
	Refs []SuggestionRef
}

// SkippedEdit is one selected suggestion that was not applied and why.
type SkippedEdit struct {
	Finding    int    `json:"finding"`
	Suggestion int    `json:"suggestion"`
	Path       string `json:"path,omitempty"`
	Reason     string `json:"reason"`
}

// ApplyReport is what [Apply] returns: every applied suggestion and every
// skipped one, so a partial result is never silent. The slices are never nil.
type ApplyReport struct {
	SchemaVersion int             `json:"schemaVersion"`
	Applied       []SuggestionRef `json:"applied"`
	Skipped       []SkippedEdit   `json:"skipped"`
}

// Apply rewrites the JSON text data by applying selected suggestions from
// report, without re-encoding the document.
//
// The edit is computed on the original text: each suggestion's value token is
// located by path and replaced in place, so comments, whitespace, number
// literals and every unedited member stay byte for byte as they were. A
// suggestion is applied only when the text is the source the report was made
// from (the report's SourceDigests entry for the finding's source matches
// SHA-256 of data), the path still exists, and the value at the path still
// equals the suggestion's Expected value.
//
// Every selected suggestion ends up either in Applied or in Skipped with a
// reason: stale when the report does not match data, missing-target when the
// path is absent or holds a different value, overlap when edits share bytes
// (the whole overlapping group is skipped), unsupported when the suggestion
// cannot be expressed as a text edit. Apply does not re-run lint; callers that
// need to know whether the edited document is clean check it themselves.
func Apply(data []byte, report Report, opts ApplyOptions) ([]byte, *ApplyReport, error) {
	result := &ApplyReport{
		SchemaVersion: SchemaVersion,
		Applied:       []SuggestionRef{},
		Skipped:       []SkippedEdit{},
	}
	selections, err := selectSuggestions(report, opts.Refs)
	if err != nil {
		return nil, nil, err
	}
	unchanged := func() []byte {
		return append([]byte(nil), data...)
	}
	if len(selections) == 0 {
		return unchanged(), result, nil
	}
	if staleReport(report, selections, data) {
		for _, current := range selections {
			result.Skipped = append(result.Skipped, SkippedEdit{
				Finding:    current.findingIndex,
				Suggestion: current.suggestionIndex,
				Path:       current.path(),
				Reason:     SkipStale,
			})
		}
		return unchanged(), result, nil
	}

	edits := make([]textEdit, len(selections))
	for index, current := range selections {
		edits[index] = planEdit(data, current)
	}
	markOverlaps(edits)

	applied := make([]textEdit, 0, len(edits))
	for _, current := range edits {
		if current.reason != "" {
			result.Skipped = append(result.Skipped, SkippedEdit{
				Finding:    current.ref.Finding,
				Suggestion: current.ref.Suggestion,
				Path:       current.path,
				Reason:     current.reason,
			})
			continue
		}
		result.Applied = append(result.Applied, current.ref)
		applied = append(applied, current)
	}
	if len(applied) == 0 {
		return unchanged(), result, nil
	}
	sort.Slice(applied, func(i, j int) bool { return applied[i].span.start < applied[j].span.start })
	edited := make([]byte, 0, len(data))
	last := 0
	for _, current := range applied {
		edited = append(edited, data[last:current.span.start]...)
		edited = append(edited, current.replacement...)
		last = current.span.end
	}
	edited = append(edited, data[last:]...)
	return edited, result, nil
}

type selection struct {
	findingIndex    int
	suggestionIndex int
	finding         Finding
	suggestion      Suggestion
}

func (s selection) path() string {
	if s.suggestion.Path != "" {
		return s.suggestion.Path
	}
	return s.finding.Path
}

func selectSuggestions(report Report, refs []SuggestionRef) ([]selection, error) {
	if len(refs) == 0 {
		var all []selection
		for findingIndex := range report.Findings {
			finding := report.Findings[findingIndex]
			for suggestionIndex := range finding.Suggestions {
				all = append(all, selection{
					findingIndex:    findingIndex,
					suggestionIndex: suggestionIndex,
					finding:         finding,
					suggestion:      finding.Suggestions[suggestionIndex],
				})
			}
		}
		return all, nil
	}
	selected := make([]selection, 0, len(refs))
	for _, ref := range refs {
		if ref.Finding < 0 || ref.Finding >= len(report.Findings) {
			return nil, fmt.Errorf("lint: suggestion reference %d.%d: report has %d finding(s)", ref.Finding, ref.Suggestion, len(report.Findings))
		}
		finding := report.Findings[ref.Finding]
		if ref.Suggestion < 0 || ref.Suggestion >= len(finding.Suggestions) {
			return nil, fmt.Errorf("lint: suggestion reference %d.%d: finding has %d suggestion(s)", ref.Finding, ref.Suggestion, len(finding.Suggestions))
		}
		selected = append(selected, selection{
			findingIndex:    ref.Finding,
			suggestionIndex: ref.Suggestion,
			finding:         finding,
			suggestion:      finding.Suggestions[ref.Suggestion],
		})
	}
	return selected, nil
}

// staleReport reports whether any selected suggestion belongs to a source
// whose recorded digest differs from data. A report with no digests at all
// cannot prove which bytes it describes, so it is stale too.
func staleReport(report Report, selections []selection, data []byte) bool {
	if len(report.SourceDigests) == 0 {
		return true
	}
	digest := hashBytes(data)
	for _, current := range selections {
		recorded, ok := report.SourceDigests[current.finding.Source]
		if !ok || recorded != digest {
			return true
		}
	}
	return false
}

type valueSpan struct {
	start int
	end   int
}

type textEdit struct {
	ref         SuggestionRef
	path        string
	span        valueSpan
	replacement []byte
	reason      string
}

func planEdit(data []byte, current selection) textEdit {
	edit := textEdit{
		ref:  SuggestionRef{Finding: current.findingIndex, Suggestion: current.suggestionIndex},
		path: current.path(),
	}
	suggestion := current.suggestion
	if suggestion.Expected == nil {
		edit.reason = SkipUnsupported
		return edit
	}
	switch suggestion.Kind {
	case SuggestionReplace:
		if suggestion.Value == nil {
			edit.reason = SkipUnsupported
			return edit
		}
	case SuggestionReplaceFunction:
		if _, ok := suggestion.Value.(string); !ok {
			edit.reason = SkipUnsupported
			return edit
		}
	default:
		edit.reason = SkipUnsupported
		return edit
	}
	encoded, err := golt.CanonicalJSON(suggestion.Value)
	if err != nil {
		edit.reason = SkipUnsupported
		return edit
	}
	steps, ok := parseJSONPath(edit.path)
	if !ok {
		edit.reason = SkipMissingTarget
		return edit
	}
	scanner := &spanScanner{data: data}
	span, ok := scanner.find(steps)
	if !ok {
		edit.reason = SkipMissingTarget
		return edit
	}
	if !matchesExpected(data[span.start:span.end], suggestion.Expected) {
		edit.reason = SkipMissingTarget
		return edit
	}
	edit.span = span
	edit.replacement = encoded
	return edit
}

func matchesExpected(token []byte, expected any) bool {
	decoded, err := golt.Decode(token)
	if err != nil {
		return false
	}
	actual, err := golt.CanonicalJSON(decoded)
	if err != nil {
		return false
	}
	want, err := golt.CanonicalJSON(expected)
	if err != nil {
		return false
	}
	return bytes.Equal(actual, want)
}

// markOverlaps gives every edit in an overlapping group the overlap reason.
// Touching spans do not overlap: one edit ending where the next starts is two
// edits of two values.
func markOverlaps(edits []textEdit) {
	valid := make([]int, 0, len(edits))
	for index := range edits {
		if edits[index].reason == "" {
			valid = append(valid, index)
		}
	}
	sort.Slice(valid, func(i, j int) bool {
		return edits[valid[i]].span.start < edits[valid[j]].span.start
	})
	for start := 0; start < len(valid); {
		end := start + 1
		reach := edits[valid[start]].span.end
		for end < len(valid) && edits[valid[end]].span.start < reach {
			if edits[valid[end]].span.end > reach {
				reach = edits[valid[end]].span.end
			}
			end++
		}
		if end-start > 1 {
			for index := start; index < end; index++ {
				edits[valid[index]].reason = SkipOverlap
			}
		}
		start = end
	}
}

type pathStep struct {
	key     string
	index   int
	isIndex bool
}

// parseJSONPath splits a lint path such as $.rules[0].lookup or
// $["line items"]. It accepts exactly the form appendMember and appendIndex
// produce, so a path that cannot be parsed can never name a target.
func parseJSONPath(path string) ([]pathStep, bool) {
	if path == "" || path[0] != '$' {
		return nil, false
	}
	rest := path[1:]
	var steps []pathStep
	for len(rest) > 0 {
		switch rest[0] {
		case '.':
			rest = rest[1:]
			end := 0
			for end < len(rest) && rest[end] != '.' && rest[end] != '[' {
				end++
			}
			key := rest[:end]
			if !isPlainKey(key) {
				return nil, false
			}
			steps = append(steps, pathStep{key: key})
			rest = rest[end:]
		case '[':
			if len(rest) < 2 {
				return nil, false
			}
			if rest[1] == '"' {
				end := 2
				escaped := false
				for end < len(rest) {
					c := rest[end]
					if escaped {
						escaped = false
						end++
						continue
					}
					if c == '\\' {
						escaped = true
						end++
						continue
					}
					if c == '"' {
						break
					}
					end++
				}
				if end >= len(rest) || end+1 >= len(rest) || rest[end+1] != ']' {
					return nil, false
				}
				key, err := strconv.Unquote(rest[1 : end+1])
				if err != nil {
					return nil, false
				}
				steps = append(steps, pathStep{key: key})
				rest = rest[end+2:]
				continue
			}
			end := 1
			for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
				end++
			}
			if end == 1 || end >= len(rest) || rest[end] != ']' {
				return nil, false
			}
			index, err := strconv.Atoi(rest[1:end])
			if err != nil {
				return nil, false
			}
			steps = append(steps, pathStep{index: index, isIndex: true})
			rest = rest[end+1:]
		default:
			return nil, false
		}
	}
	return steps, true
}

// spanScanner walks raw JSON text and reports the byte range of the value at
// one path. It keeps comments and formatting untouched because it only locates
// tokens; it never builds or re-encodes a document.
type spanScanner struct {
	data []byte
	pos  int
}

// skipSpace moves past whitespace and comments, the way golt reads a document.
func (s *spanScanner) skipSpace() bool {
	for s.pos < len(s.data) {
		switch s.data[s.pos] {
		case ' ', '\t', '\n', '\r':
			s.pos++
		case '/':
			if s.pos+1 >= len(s.data) {
				return false
			}
			switch s.data[s.pos+1] {
			case '/':
				s.pos += 2
				for s.pos < len(s.data) && s.data[s.pos] != '\n' && s.data[s.pos] != '\r' {
					s.pos++
				}
			case '*':
				offset := bytes.Index(s.data[s.pos+2:], []byte("*/"))
				if offset < 0 {
					return false
				}
				s.pos += 2 + offset + 2
			default:
				return false
			}
		default:
			return true
		}
	}
	return true
}

func (s *spanScanner) find(steps []pathStep) (valueSpan, bool) {
	if !s.skipSpace() || s.pos >= len(s.data) {
		return valueSpan{}, false
	}
	start := s.pos
	if len(steps) == 0 {
		end, ok := s.skipValue()
		if !ok {
			return valueSpan{}, false
		}
		return valueSpan{start: start, end: end}, true
	}
	switch s.data[s.pos] {
	case '{':
		return s.findMember(steps)
	case '[':
		return s.findElement(steps)
	default:
		return valueSpan{}, false
	}
}

func (s *spanScanner) findMember(steps []pathStep) (valueSpan, bool) {
	want := steps[0]
	if want.isIndex {
		return valueSpan{}, false
	}
	s.pos++ // '{'
	if !s.skipSpace() || s.pos >= len(s.data) || s.data[s.pos] == '}' {
		return valueSpan{}, false
	}
	for {
		if s.data[s.pos] != '"' {
			return valueSpan{}, false
		}
		keyStart := s.pos
		if !s.skipString() {
			return valueSpan{}, false
		}
		var key string
		if err := json.Unmarshal(s.data[keyStart:s.pos], &key); err != nil {
			return valueSpan{}, false
		}
		if !s.skipSpace() || s.pos >= len(s.data) || s.data[s.pos] != ':' {
			return valueSpan{}, false
		}
		s.pos++
		if key == want.key {
			return s.find(steps[1:])
		}
		if _, ok := s.skipValue(); !ok {
			return valueSpan{}, false
		}
		if !s.skipSpace() || s.pos >= len(s.data) {
			return valueSpan{}, false
		}
		switch s.data[s.pos] {
		case ',':
			s.pos++
			if !s.skipSpace() || s.pos >= len(s.data) {
				return valueSpan{}, false
			}
		case '}':
			return valueSpan{}, false
		default:
			return valueSpan{}, false
		}
	}
}

func (s *spanScanner) findElement(steps []pathStep) (valueSpan, bool) {
	want := steps[0]
	if !want.isIndex {
		return valueSpan{}, false
	}
	s.pos++ // '['
	if !s.skipSpace() || s.pos >= len(s.data) || s.data[s.pos] == ']' {
		return valueSpan{}, false
	}
	for index := 0; ; index++ {
		if index == want.index {
			return s.find(steps[1:])
		}
		if _, ok := s.skipValue(); !ok {
			return valueSpan{}, false
		}
		if !s.skipSpace() || s.pos >= len(s.data) {
			return valueSpan{}, false
		}
		switch s.data[s.pos] {
		case ',':
			s.pos++
		case ']':
			return valueSpan{}, false
		default:
			return valueSpan{}, false
		}
	}
}

// skipValue moves past one complete value and returns the offset just after
// its last byte.
func (s *spanScanner) skipValue() (int, bool) {
	if !s.skipSpace() || s.pos >= len(s.data) {
		return 0, false
	}
	switch c := s.data[s.pos]; {
	case c == '{':
		s.pos++
		if !s.skipSpace() || s.pos >= len(s.data) {
			return 0, false
		}
		if s.data[s.pos] == '}' {
			s.pos++
			return s.pos, true
		}
		for {
			if s.data[s.pos] != '"' || !s.skipString() {
				return 0, false
			}
			if !s.skipSpace() || s.pos >= len(s.data) || s.data[s.pos] != ':' {
				return 0, false
			}
			s.pos++
			if _, ok := s.skipValue(); !ok {
				return 0, false
			}
			if !s.skipSpace() || s.pos >= len(s.data) {
				return 0, false
			}
			switch s.data[s.pos] {
			case ',':
				s.pos++
				if !s.skipSpace() || s.pos >= len(s.data) {
					return 0, false
				}
			case '}':
				s.pos++
				return s.pos, true
			default:
				return 0, false
			}
		}
	case c == '[':
		s.pos++
		if !s.skipSpace() || s.pos >= len(s.data) {
			return 0, false
		}
		if s.data[s.pos] == ']' {
			s.pos++
			return s.pos, true
		}
		for {
			if _, ok := s.skipValue(); !ok {
				return 0, false
			}
			if !s.skipSpace() || s.pos >= len(s.data) {
				return 0, false
			}
			switch s.data[s.pos] {
			case ',':
				s.pos++
				if !s.skipSpace() || s.pos >= len(s.data) {
					return 0, false
				}
			case ']':
				s.pos++
				return s.pos, true
			default:
				return 0, false
			}
		}
	case c == '"':
		if !s.skipString() {
			return 0, false
		}
		return s.pos, true
	case c == 't':
		return s.skipLiteral("true")
	case c == 'f':
		return s.skipLiteral("false")
	case c == 'n':
		return s.skipLiteral("null")
	case c == '-' || (c >= '0' && c <= '9'):
		return s.skipNumber()
	}
	return 0, false
}

func (s *spanScanner) skipString() bool {
	if s.pos >= len(s.data) || s.data[s.pos] != '"' {
		return false
	}
	s.pos++
	for s.pos < len(s.data) {
		switch s.data[s.pos] {
		case '"':
			s.pos++
			return true
		case '\\':
			s.pos += 2
			if s.pos > len(s.data) {
				return false
			}
		default:
			s.pos++
		}
	}
	return false
}

func (s *spanScanner) skipLiteral(word string) (int, bool) {
	if s.pos+len(word) > len(s.data) || string(s.data[s.pos:s.pos+len(word)]) != word {
		return 0, false
	}
	s.pos += len(word)
	return s.pos, true
}

func (s *spanScanner) skipNumber() (int, bool) {
	start := s.pos
	if s.data[s.pos] == '-' {
		s.pos++
	}
	for s.pos < len(s.data) {
		c := s.data[s.pos]
		if (c >= '0' && c <= '9') || c == '.' || c == 'e' || c == 'E' || c == '+' || c == '-' {
			s.pos++
			continue
		}
		break
	}
	if s.pos == start {
		return 0, false
	}
	return s.pos, true
}
