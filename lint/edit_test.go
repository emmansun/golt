package lint

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/emmansun/golt"
)

func checkedSpecText(t *testing.T, name, text string) Report {
	t.Helper()
	return CheckSpec(Spec{Name: name, Value: decode(t, text), Text: []byte(text)}, Options{MinDuplicateBytes: 1 << 20})
}

func checkedTableText(t *testing.T, name, text string) Report {
	t.Helper()
	return CheckTable(Table{Name: name, Value: decode(t, text), Text: []byte(text)}, Options{MinDuplicateBytes: 1 << 20})
}

func applyAll(t *testing.T, data []byte, report Report) ([]byte, *ApplyReport) {
	t.Helper()
	edited, result, err := Apply(data, report, ApplyOptions{})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if result == nil {
		t.Fatal("Apply returned no report")
	}
	return edited, result
}

// TestApplyReplaceFunctionKeepsArguments: a misspelled function inside a
// modify expression only replaces the function name; the '=', the arguments,
// the comments and the formatting around the expression stay byte for byte.
func TestApplyReplaceFunctionKeepsArguments(t *testing.T) {
	specText := "// header comment\n[\n  /* misspelled function */\n  {\"spec\": {\"label\": \"=concatt('a',@(1,unit))\"}, \"operation\": \"modify-overwrite-beta\"}\n]\n"
	report := checkedSpecText(t, "spec.json", specText)
	found := findCode(report, CodeUnknownFunction)
	if len(found) != 1 || len(found[0].Suggestions) != 1 {
		t.Fatalf("findings are %+v, want one unknown function with one suggestion", report.Findings)
	}
	suggestion := found[0].Suggestions[0]
	if suggestion.Kind != SuggestionReplaceFunction {
		t.Errorf("suggestion kind is %q, want %q", suggestion.Kind, SuggestionReplaceFunction)
	}
	if suggestion.Value != "=concat('a',@(1,unit))" || suggestion.Expected != "=concatt('a',@(1,unit))" {
		t.Errorf("suggestion is %+v, want the expression with only the function name replaced", suggestion)
	}

	edited, result := applyAll(t, []byte(specText), report)
	if len(result.Applied) != 1 || len(result.Skipped) != 0 {
		t.Fatalf("apply report is %+v, want one applied and nothing skipped", result)
	}
	want := strings.Replace(specText, `"=concatt('a',@(1,unit))"`, `"=concat('a',@(1,unit))"`, 1)
	if string(edited) != want {
		t.Errorf("edited text is %q, want %q", edited, want)
	}
	after := CheckSpec(Spec{Name: "spec.json", Value: decode(t, string(edited)), Text: edited}, Options{MinDuplicateBytes: 1 << 20})
	if len(after.Findings) != 0 {
		t.Errorf("findings after apply are %+v, want none", after.Findings)
	}
}

// TestApplyReplaceFunctionWithoutArguments: an expression that is only a
// misspelled function name is replaced without inventing parentheses.
func TestApplyReplaceFunctionWithoutArguments(t *testing.T) {
	specText := `[{"operation": "modify-overwrite-beta", "spec": {"a": "=toUper"}}]`
	report := checkedSpecText(t, "spec.json", specText)
	edited, result := applyAll(t, []byte(specText), report)
	if len(result.Applied) != 1 || len(result.Skipped) != 0 {
		t.Fatalf("apply report is %+v, want one applied", result)
	}
	want := strings.Replace(specText, `"=toUper"`, `"=toUpper"`, 1)
	if string(edited) != want {
		t.Errorf("edited text is %q, want %q", edited, want)
	}
}

// TestApplyReplaceUnknownOperation: an unknown operation name is replaced as
// a whole string value.
func TestApplyReplaceUnknownOperation(t *testing.T) {
	specText := `[{"spec": {"a": "b"}, "operation": "shif"}]`
	report := checkedSpecText(t, "spec.json", specText)
	edited, result := applyAll(t, []byte(specText), report)
	if len(result.Applied) != 1 || len(result.Skipped) != 0 {
		t.Fatalf("apply report is %+v, want one applied", result)
	}
	want := `[{"spec": {"a": "b"}, "operation": "shift"}]`
	if string(edited) != want {
		t.Errorf("edited text is %q, want %q", edited, want)
	}
}

// TestApplyReplaceUndefinedLookup: an undefined lookup table name is replaced
// on the original table text, keeping comments, number literals and every
// unedited member where they were.
func TestApplyReplaceUndefinedLookup(t *testing.T) {
	tableText := "{\n  // keep this comment\n  \"lookups\": {\"country\": {\"entries\": {\"US\": \"United States\"}}},\n  \"rules\": [ {\"from\": \"a\", \"to\": \"b\", \"lookup\": \"contry\", \"unknown\": \"drop\"} ],\n  \"meta\": {\"weight\": 2.0, \"other\": 1e2}\n}\n"
	report := checkedTableText(t, "table.json", tableText)
	found := findCode(report, CodeUndefinedTable)
	if len(found) != 1 || found[0].Path != "$.rules[0].lookup" || len(found[0].Suggestions) != 1 {
		t.Fatalf("findings are %+v, want one undefined lookup with a suggestion", report.Findings)
	}
	suggestion := found[0].Suggestions[0]
	if suggestion.Kind != SuggestionReplace || suggestion.Value != "country" || suggestion.Expected != "contry" {
		t.Errorf("suggestion is %+v, want a replace of contry with country", suggestion)
	}
	edited, result := applyAll(t, []byte(tableText), report)
	if len(result.Applied) != 1 || len(result.Skipped) != 0 {
		t.Fatalf("apply report is %+v, want one applied", result)
	}
	want := strings.Replace(tableText, `"lookup": "contry"`, `"lookup": "country"`, 1)
	if string(edited) != want {
		t.Errorf("edited text is %q, want %q", edited, want)
	}
	after := CheckTable(Table{Name: "table.json", Value: decode(t, string(edited)), Text: edited}, Options{MinDuplicateBytes: 1 << 20})
	if found := findCode(after, CodeUndefinedTable); len(found) != 0 {
		t.Errorf("undefined-table findings after apply are %+v, want none", found)
	}
}

// TestApplyTouchesOnlyTheTargetToken: comments, whitespace, number literals
// such as 1e2, 2.0 and 2.00, and member order survive an edit untouched.
func TestApplyTouchesOnlyTheTargetToken(t *testing.T) {
	specText := "/* lead */ [\n  {\"spec\": {\"n\": 1e2, \"k\": 2.0}, \"operation\": \"shif\"},\n  {\"operation\": \"shift\", \"spec\": {\"m\": 2.00}}\n]\n"
	report := checkedSpecText(t, "spec.json", specText)
	edited, result := applyAll(t, []byte(specText), report)
	if len(result.Applied) != 1 || len(result.Skipped) != 0 {
		t.Fatalf("apply report is %+v, want one applied", result)
	}
	want := strings.Replace(specText, `"shif"`, `"shift"`, 1)
	if string(edited) != want {
		t.Errorf("edited text is %q, want %q", edited, want)
	}
	for _, fragment := range []string{"/* lead */", "1e2", "2.0", "2.00", `{"spec": {"n": 1e2, "k": 2.0}, "operation": "shift"}`} {
		if !strings.Contains(string(edited), fragment) {
			t.Errorf("edited text lost %q:\n%s", fragment, edited)
		}
	}
}

// TestApplyRefusesStaleReport: a report made from other bytes, or a report
// with no source digest at all, is refused as one stale batch and the input is
// returned unchanged.
func TestApplyRefusesStaleReport(t *testing.T) {
	specText := `[{"operation": "shif", "spec": {"a": "b"}}]`
	report := checkedSpecText(t, "spec.json", specText)
	changed := []byte(specText + "\n")
	edited, result := applyAll(t, changed, report)
	if string(edited) != string(changed) {
		t.Errorf("edited text is %q, want the input unchanged", edited)
	}
	if len(result.Applied) != 0 || len(result.Skipped) != 1 || result.Skipped[0].Reason != SkipStale {
		t.Errorf("apply report is %+v, want one stale skip", result)
	}

	withoutDigest := CheckSpec(Spec{Name: "spec.json", Value: decode(t, specText)}, Options{MinDuplicateBytes: 1 << 20})
	if len(withoutDigest.SourceDigests) != 0 {
		t.Fatalf("source digests are %v, want none without Text", withoutDigest.SourceDigests)
	}
	edited, result = applyAll(t, []byte(specText), withoutDigest)
	if string(edited) != specText || len(result.Applied) != 0 || len(result.Skipped) != 1 || result.Skipped[0].Reason != SkipStale {
		t.Errorf("apply without digests gave %q and %+v, want the input unchanged and one stale skip", edited, result)
	}
}

// TestApplySkipsOverlappingEditsAndAppliesTheRest: two suggestions that share
// bytes are both refused, while a suggestion elsewhere in the same batch is
// still applied, so no skipped edit is ever silent.
func TestApplySkipsOverlappingEditsAndAppliesTheRest(t *testing.T) {
	data := []byte(`{"a": "shif", "b": "shif"}`)
	report := Report{
		SchemaVersion: SchemaVersion,
		Findings: []Finding{
			{Code: CodeUnknownOperation, Severity: SeverityError, Source: "doc.json", Path: "$.a",
				Suggestions: []Suggestion{{Kind: SuggestionReplace, Path: "$.a", Value: "shift", Expected: "shif"}}},
			{Code: CodeUnknownOperation, Severity: SeverityError, Source: "doc.json", Path: "$.a",
				Suggestions: []Suggestion{{Kind: SuggestionReplace, Path: "$.a", Value: "slide", Expected: "shif"}}},
			{Code: CodeUnknownOperation, Severity: SeverityError, Source: "doc.json", Path: "$.b",
				Suggestions: []Suggestion{{Kind: SuggestionReplace, Path: "$.b", Value: "slide", Expected: "shif"}}},
		},
		SourceDigests: map[string]string{"doc.json": hashBytes(data)},
	}
	edited, result := applyAll(t, data, report)
	if string(edited) != `{"a": "shif", "b": "slide"}` {
		t.Errorf("edited text is %q, want only $.b changed", edited)
	}
	wantApplied := SuggestionRef{Finding: 2, Suggestion: 0}
	if len(result.Applied) != 1 || result.Applied[0] != wantApplied {
		t.Errorf("applied is %+v, want the $.b suggestion", result.Applied)
	}
	if len(result.Skipped) != 2 {
		t.Fatalf("skipped is %+v, want the two overlapping edits", result.Skipped)
	}
	for _, skipped := range result.Skipped {
		if skipped.Reason != SkipOverlap || skipped.Finding == 2 {
			t.Errorf("skipped %+v, want an overlap on the $.a edits", skipped)
		}
	}
}

// TestApplyParentAndChildEditsOverlap: an edit of a member and an edit of a
// value inside it share bytes, so both are refused.
func TestApplyParentAndChildEditsOverlap(t *testing.T) {
	data := []byte(`{"a": {"nested": "shif"}}`)
	report := Report{
		SchemaVersion: SchemaVersion,
		Findings: []Finding{
			{Source: "doc.json", Path: "$.a",
				Suggestions: []Suggestion{{Kind: SuggestionReplace, Path: "$.a", Value: "flat", Expected: decode(t, `{"nested": "shif"}`)}}},
			{Source: "doc.json", Path: "$.a.nested",
				Suggestions: []Suggestion{{Kind: SuggestionReplace, Path: "$.a.nested", Value: "shift", Expected: "shif"}}},
		},
		SourceDigests: map[string]string{"doc.json": hashBytes(data)},
	}
	edited, result := applyAll(t, data, report)
	if string(edited) != string(data) {
		t.Errorf("edited text is %q, want the input unchanged", edited)
	}
	if len(result.Applied) != 0 || len(result.Skipped) != 2 {
		t.Fatalf("apply report is %+v, want both edits skipped", result)
	}
	for _, skipped := range result.Skipped {
		if skipped.Reason != SkipOverlap {
			t.Errorf("skipped %+v, want overlap", skipped)
		}
	}
}

// TestApplySkipsMissingTargets: a path that is not in the text, a value that
// no longer matches Expected, and a path that cannot be descended into are all
// missing-target.
func TestApplySkipsMissingTargets(t *testing.T) {
	data := []byte(`{"present": "old"}`)
	report := Report{
		SchemaVersion: SchemaVersion,
		Findings: []Finding{
			{Source: "doc.json", Path: "$.absent",
				Suggestions: []Suggestion{{Kind: SuggestionReplace, Path: "$.absent", Value: "new", Expected: "old"}}},
			{Source: "doc.json", Path: "$.present",
				Suggestions: []Suggestion{{Kind: SuggestionReplace, Path: "$.present", Value: "new", Expected: "different"}}},
			{Source: "doc.json", Path: "$.present.deeper",
				Suggestions: []Suggestion{{Kind: SuggestionReplace, Path: "$.present.deeper", Value: "new", Expected: "old"}}},
		},
		SourceDigests: map[string]string{"doc.json": hashBytes(data)},
	}
	edited, result := applyAll(t, data, report)
	if string(edited) != string(data) {
		t.Errorf("edited text is %q, want the input unchanged", edited)
	}
	if len(result.Applied) != 0 || len(result.Skipped) != 3 {
		t.Fatalf("apply report is %+v, want three missing-target skips", result)
	}
	for _, skipped := range result.Skipped {
		if skipped.Reason != SkipMissingTarget {
			t.Errorf("skipped %+v, want missing-target", skipped)
		}
	}
}

// TestApplyQuotedKeyPath: a member whose key is not a plain identifier is
// addressed with the bracketed quoted form lint paths use.
func TestApplyQuotedKeyPath(t *testing.T) {
	data := []byte(`{"line items": {"x": "shif"}}`)
	report := Report{
		SchemaVersion: SchemaVersion,
		Findings: []Finding{
			{Source: "doc.json", Path: `$["line items"].x`,
				Suggestions: []Suggestion{{Kind: SuggestionReplace, Path: `$["line items"].x`, Value: "shift", Expected: "shif"}}},
		},
		SourceDigests: map[string]string{"doc.json": hashBytes(data)},
	}
	edited, result := applyAll(t, data, report)
	if len(result.Applied) != 1 || len(result.Skipped) != 0 {
		t.Fatalf("apply report is %+v, want one applied", result)
	}
	if want := `{"line items": {"x": "shift"}}`; string(edited) != want {
		t.Errorf("edited text is %q, want %q", edited, want)
	}
}

// TestApplySkipsUnsupportedSuggestions: an unknown kind, a suggestion with no
// expected value and a replace-function whose value is not a string cannot be
// edited into text and are reported rather than guessed at.
func TestApplySkipsUnsupportedSuggestions(t *testing.T) {
	data := []byte(`{"a": "old", "b": "old", "c": "old"}`)
	report := Report{
		SchemaVersion: SchemaVersion,
		Findings: []Finding{
			{Source: "doc.json", Path: "$.a",
				Suggestions: []Suggestion{{Kind: "rename", Path: "$.a", Value: "new", Expected: "old"}}},
			{Source: "doc.json", Path: "$.b",
				Suggestions: []Suggestion{{Kind: SuggestionReplace, Path: "$.b", Value: "new"}}},
			{Source: "doc.json", Path: "$.c",
				Suggestions: []Suggestion{{Kind: SuggestionReplaceFunction, Path: "$.c", Value: json.Number("42"), Expected: "old"}}},
		},
		SourceDigests: map[string]string{"doc.json": hashBytes(data)},
	}
	edited, result := applyAll(t, data, report)
	if string(edited) != string(data) {
		t.Errorf("edited text is %q, want the input unchanged", edited)
	}
	if len(result.Applied) != 0 || len(result.Skipped) != 3 {
		t.Fatalf("apply report is %+v, want three unsupported skips", result)
	}
	for _, skipped := range result.Skipped {
		if skipped.Reason != SkipUnsupported {
			t.Errorf("skipped %+v, want unsupported", skipped)
		}
	}
}

// TestApplySelectionAppliesOnlyChosenSuggestions: Refs narrows the batch to
// the named suggestions; the others are untouched and not mentioned.
func TestApplySelectionAppliesOnlyChosenSuggestions(t *testing.T) {
	specText := `[{"operation": "modify-overwrite-beta", "spec": {"a": "=toUper(@(1,b))", "b": "=toLowe(@(1,b))"}}]`
	report := checkedSpecText(t, "spec.json", specText)
	if found := findCode(report, CodeUnknownFunction); len(found) != 2 {
		t.Fatalf("findings are %+v, want two unknown functions", report.Findings)
	}
	edited, result, err := Apply([]byte(specText), report, ApplyOptions{Refs: []SuggestionRef{{Finding: 1, Suggestion: 0}}})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(result.Applied) != 1 || result.Applied[0] != (SuggestionRef{Finding: 1, Suggestion: 0}) || len(result.Skipped) != 0 {
		t.Fatalf("apply report is %+v, want only the second suggestion applied", result)
	}
	want := strings.Replace(specText, `"=toLowe(@(1,b))"`, `"=toLower(@(1,b))"`, 1)
	if string(edited) != want {
		t.Errorf("edited text is %q, want %q", edited, want)
	}

	if edited, result, err := Apply([]byte(specText), report, ApplyOptions{Refs: []SuggestionRef{{Finding: 5}}}); err == nil || result != nil || edited != nil {
		t.Errorf("out of range ref gave %q, %+v and error %v, want an error and nothing else", edited, result, err)
	}
}

// TestApplyWithoutSuggestions: a report with no suggestions leaves the text
// unchanged, reports empty non-nil slices and never aliases the input.
func TestApplyWithoutSuggestions(t *testing.T) {
	data := []byte(`{"a": "clean"}`)
	report := Report{SchemaVersion: SchemaVersion, Findings: []Finding{}, Duplicates: []Duplicate{}, Largest: []SizeEntry{}}
	edited, result := applyAll(t, data, report)
	if string(edited) != string(data) {
		t.Errorf("edited text is %q, want the input unchanged", edited)
	}
	if result.Applied == nil || result.Skipped == nil || len(result.Applied) != 0 || len(result.Skipped) != 0 {
		t.Errorf("apply report is %+v, want empty non-nil slices", result)
	}
	edited[0] = 'X'
	if data[0] == 'X' {
		t.Error("edited text aliases the input")
	}
}

// TestApplyEscapedJSONString: converting an escaped JSON string to nested
// JSON replaces the whole string token, while a suggestion for a path inside
// the decoded value cannot be edited into the original text and is skipped.
func TestApplyEscapedJSONString(t *testing.T) {
	documentText := `{"config": {"convertRules": "[{\"operation\":\"shift\",\"spec\":{\"a\":\"b\"}},{\"operation\":\"shif\",\"spec\":{}}]"}}`
	report := CheckDocument(Document{Name: "config.json", Value: decode(t, documentText), Text: []byte(documentText)}, Options{MinDuplicateBytes: 1 << 20})
	escaped := findCode(report, CodeEscapedJSON)
	if len(escaped) != 1 || escaped[0].Path != "$.config.convertRules" {
		t.Fatalf("findings are %+v, want one escaped-json warning", report.Findings)
	}
	edited, result := applyAll(t, []byte(documentText), report)
	if len(result.Applied) != 1 || len(result.Skipped) != 1 {
		t.Fatalf("apply report is %+v, want one applied and one skipped", result)
	}
	if result.Skipped[0].Path != "$.config.convertRules[1].operation" || result.Skipped[0].Reason != SkipMissingTarget {
		t.Errorf("skipped is %+v, want the inner path missing-target", result.Skipped)
	}
	if !strings.Contains(string(edited), `"operation":"shif"`) {
		t.Errorf("edited text is %s, want the inner text left as it was", edited)
	}
	config, _ := decode(t, string(edited)).(*golt.Object)
	rawConfig, _ := config.Get("config")
	rules, _ := rawConfig.(*golt.Object).Get("convertRules")
	if _, ok := rules.(*golt.Array); !ok {
		t.Errorf("convertRules is %#v, want nested JSON after the replace", rules)
	}
}

// TestReportSourceDigestsAndExpectedEncoding: a report built with source text
// carries its digest, suggestions carry Expected, and a report built without
// text omits sourceDigests.
func TestReportSourceDigestsAndExpectedEncoding(t *testing.T) {
	text := `[{"operation": "shif", "spec": {"a": "b"}}]`
	report := checkedSpecText(t, "spec.json", text)
	if report.SourceDigests["spec.json"] != hashBytes([]byte(text)) {
		t.Errorf("source digests are %v, want the SHA-256 of the source text", report.SourceDigests)
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("encoding the report: %v", err)
	}
	if !strings.Contains(string(encoded), `"sourceDigests":{"spec.json":`) {
		t.Errorf("encoded report is %s, want sourceDigests", encoded)
	}
	if !strings.Contains(string(encoded), `"expected":"shif"`) {
		t.Errorf("encoded report is %s, want the expected value on the suggestion", encoded)
	}

	noText := CheckSpec(Spec{Name: "spec.json", Value: decode(t, text)}, Options{MinDuplicateBytes: 1 << 20})
	encoded, err = json.Marshal(noText)
	if err != nil {
		t.Fatalf("encoding the report without text: %v", err)
	}
	if strings.Contains(string(encoded), "sourceDigests") {
		t.Errorf("encoded report without Text is %s, want no sourceDigests", encoded)
	}
}

// TestApplyReportEncoding: the apply report round-trips through JSON with the
// schema version, applied refs and skipped entries.
func TestApplyReportEncoding(t *testing.T) {
	data := []byte(`{"a": "shif"}`)
	report := Report{
		SchemaVersion: SchemaVersion,
		Findings: []Finding{
			{Source: "doc.json", Path: "$.a",
				Suggestions: []Suggestion{{Kind: SuggestionReplace, Path: "$.a", Value: "shift", Expected: "shif"}}},
		},
		SourceDigests: map[string]string{"doc.json": hashBytes(data)},
	}
	_, result := applyAll(t, data, report)
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("encoding the apply report: %v", err)
	}
	want := `{"schemaVersion":1,"applied":[{"finding":0,"suggestion":0}],"skipped":[]}`
	if string(encoded) != want {
		t.Errorf("encoded apply report is %s, want %s", encoded, want)
	}
}
