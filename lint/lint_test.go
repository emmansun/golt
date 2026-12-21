package lint

import (
	"strings"
	"testing"

	"github.com/emmansun/golt"
)

type passthrough struct{}

func (passthrough) Transform(input any, _ golt.Context) (any, error) { return input, nil }

func decode(t *testing.T, text string) any {
	t.Helper()
	value, err := golt.Decode([]byte(text))
	if err != nil {
		t.Fatalf("decoding %s: %v", text, err)
	}
	return value
}

func codeList(report Report) []string {
	codes := make([]string, 0, len(report.Findings))
	for _, finding := range report.Findings {
		codes = append(codes, finding.Code)
	}
	return codes
}

func findCode(report Report, code string) []Finding {
	found := make([]Finding, 0)
	for _, finding := range report.Findings {
		if finding.Code == code {
			found = append(found, finding)
		}
	}
	return found
}

func requireNone(t *testing.T, report Report, code string) {
	t.Helper()
	if found := findCode(report, code); len(found) != 0 {
		t.Errorf("got findings %v, want none with code %s", found, code)
	}
}

// TestCheckCleanSpecHasNoFindings: a well formed spec using stock operations
// and functions reports nothing, and the report's slices are non-nil.
func TestCheckCleanSpecHasNoFindings(t *testing.T) {
	spec := decode(t, `[
		{"operation": "shift", "spec": {"order": {"id": "orderId", "items": {"*": {"sku": "lines[&3].code"}}}}},
		{"operation": "modify-overwrite-beta", "spec": {"lines": {"*": {
			"quantity": "=toInteger",
			"label": "=concat(@(1,sku), '-', @(1,unit))"
		}}}}
	]`)
	report := CheckSpec(Spec{Name: "spec.json", Value: spec}, Options{})
	if len(report.Findings) != 0 {
		t.Errorf("findings is %v, want none", report.Findings)
	}
	if report.Findings == nil || report.Duplicates == nil || report.Largest == nil {
		t.Errorf("report slices are %#v, want non-nil", report)
	}
	if report.HasErrors() {
		t.Error("HasErrors is true for a clean report")
	}
}

// TestSpecStructureFindings: a spec that is not an array, an empty array, a
// step without an operation, an unknown operation, a nested chainr and unknown
// modify functions are all reported at the path of the problem.
func TestSpecStructureFindings(t *testing.T) {
	notArray := CheckSpec(Spec{Name: "bad.json", Value: decode(t, `{"operation": "shift"}`)}, Options{})
	found := findCode(notArray, CodeInvalidSpec)
	if len(found) != 1 || found[0].Path != "$" || found[0].Severity != SeverityError {
		t.Fatalf("invalid spec finding is %v, want one error at $", found)
	}

	empty := CheckSpec(Spec{Name: "empty.json", Value: decode(t, `[]`)}, Options{})
	if found := findCode(empty, CodeInvalidSpec); len(found) != 1 || found[0].Path != "$" {
		t.Errorf("empty spec finding is %v, want one error at $", found)
	}

	spec := decode(t, `[
		"not a step",
		{"spec": {}},
		{"operation": "shift", "spec": {"a": "b"}},
		{"operation": "does-not-exist", "spec": {}},
		{"operation": "chainr", "spec": [{"operation": "shift", "spec": {}}]}
	]`)
	report := CheckSpec(Spec{Name: "spec.json", Value: spec}, Options{})
	invalid := findCode(report, CodeInvalidSpec)
	if len(invalid) != 2 {
		t.Fatalf("invalid-spec findings are %v, want two", invalid)
	}
	if invalid[0].Path != "$[0]" || invalid[1].Path != "$[1].operation" {
		t.Errorf("invalid-spec paths are %s and %s, want $[0] and $[1].operation", invalid[0].Path, invalid[1].Path)
	}
	unknown := findCode(report, CodeUnknownOperation)
	if len(unknown) != 1 || unknown[0].Path != "$[3].operation" || !strings.Contains(unknown[0].Message, `"does-not-exist"`) {
		t.Errorf("unknown-operation findings are %v, want one at $[3].operation", unknown)
	}
	nested := findCode(report, CodeNestedChainr)
	if len(nested) != 1 || nested[0].Path != "$[4]" || nested[0].Severity != SeverityError {
		t.Errorf("nested-chainr findings are %v, want one error at $[4]", nested)
	}
	if len(report.Findings) != 4 {
		t.Errorf("findings are %v, want four", report.Findings)
	}
}

func TestModifyFunctionFindings(t *testing.T) {
	spec := decode(t, `[{"operation": "modify-overwrite-beta", "spec": {
		"a": "=missingFunction(@(1,b))",
		"b": "=alsoMissing",
		"c": "=toLower",
		"d": ["=toInteger", "=alias", "plain"],
		"e": "="
	}}]`)
	report := CheckSpec(Spec{Name: "spec.json", Value: spec}, Options{})
	unknown := findCode(report, CodeUnknownFunction)
	if len(unknown) != 3 {
		t.Fatalf("unknown-function findings are %v, want three", unknown)
	}
	wantPaths := []string{"$[0].spec.a", "$[0].spec.b", "$[0].spec.d[1]"}
	for index, path := range wantPaths {
		if unknown[index].Path != path {
			t.Errorf("unknown-function path %d is %s, want %s", index, unknown[index].Path, path)
		}
	}
	if !strings.Contains(unknown[0].Message, `"missingFunction"`) ||
		!strings.Contains(unknown[1].Message, `"alsoMissing"`) ||
		!strings.Contains(unknown[2].Message, `"alias"`) {
		t.Errorf("messages are %q, %q, %q", unknown[0].Message, unknown[1].Message, unknown[2].Message)
	}
}

// TestRuntimeLookupFunctionIsKnown: a spec compiled from a mapping table that
// calls the runtime lookup function is not reported as calling an unknown
// modifier function.
func TestRuntimeLookupFunctionIsKnown(t *testing.T) {
	spec := decode(t, `[{"operation": "modify-overwrite-beta", "spec": {"code": "=_golt_lookup('t1',@(1,code))"}}]`)
	report := CheckSpec(Spec{Name: "compiled.json", Value: spec}, Options{MinDuplicateBytes: 1 << 20})
	requireNone(t, report, CodeUnknownFunction)
	if len(report.Findings) != 0 {
		t.Errorf("findings are %v, want none", report.Findings)
	}
}

// TestMappingTableFindings: undefined lookups, undefined reverseOf targets and
// unknown mapping functions are reported; a template placeholder is not
// mistaken for an undefined table.
func TestMappingTableFindings(t *testing.T) {
	table := decode(t, `{
		"lookups": {
			"country": {"entries": {"a": "A"}},
			"name": {"reverseOf": "country"},
			"bad": {"reverseOf": "missing"}
		},
		"templates": {
			"t": {
				"params": ["table"],
				"rules": [
					{"from": "x", "to": "y", "lookup": "{table}", "unknown": "drop"},
					{"to": "z", "fn": "toInteger", "from": "n"},
					{"to": "w", "fn": "{fnName}", "from": "n"}
				]
			}
		},
		"rules": [
			{"from": "a", "to": "b", "lookup": "country", "unknown": "drop"},
			{"from": "a", "to": "b", "lookup": "missing", "unknown": "drop"},
			{"to": "c", "fn": "noSuchFunction", "from": "a"},
			{"expand": "t", "with": {"table": "country", "fnName": "toInteger"}}
		]
	}`)
	report := CheckTable(Table{Name: "table.json", Value: table}, Options{})
	undefined := findCode(report, CodeUndefinedTable)
	if len(undefined) != 2 {
		t.Fatalf("undefined-table findings are %v, want two", undefined)
	}
	if undefined[0].Path != "$.lookups.bad.reverseOf" || !strings.Contains(undefined[0].Message, `"missing"`) {
		t.Errorf("first undefined-table finding is %v, want reverseOf at $.lookups.bad.reverseOf", undefined[0])
	}
	if undefined[1].Path != "$.rules[1].lookup" || !strings.Contains(undefined[1].Message, `"missing"`) {
		t.Errorf("second undefined-table finding is %v, want lookup at $.rules[1].lookup", undefined[1])
	}
	unknownFn := findCode(report, CodeUnknownFunction)
	if len(unknownFn) != 1 || unknownFn[0].Path != "$.rules[2].fn" || !strings.Contains(unknownFn[0].Message, `"noSuchFunction"`) {
		t.Errorf("unknown-function findings are %v, want one at $.rules[2].fn", unknownFn)
	}
	if len(report.Findings) != 3 {
		t.Errorf("findings are %v, want three", report.Findings)
	}

	notTable := CheckTable(Table{Name: "bad.json", Value: decode(t, `[]`)}, Options{})
	if found := findCode(notTable, CodeInvalidTable); len(found) != 1 || found[0].Path != "$" {
		t.Errorf("invalid-table finding is %v, want one at $", found)
	}
}

// TestDuplicateRuleSetVersion: the same ruleSetId and version pair reported by
// two objects is an error at the later object, with the earlier one related.
func TestDuplicateRuleSetVersion(t *testing.T) {
	left := decode(t, `{"sets": [{"ruleSetId": "r1", "version": 1, "payload": true}]}`)
	right := decode(t, `{"other": {"ruleSetId": "r1", "version": 1}, "next": {"ruleSetId": "r1", "version": 2}, "again": {"ruleSetId": "r1", "version": 1}}`)
	report := Check(nil, nil, []Document{{Name: "left.json", Value: left}, {Name: "right.json", Value: right}}, Options{MinDuplicateBytes: 1 << 20})
	found := findCode(report, CodeDuplicateRuleSet)
	if len(found) != 2 {
		t.Fatalf("duplicate-rule-set findings are %v, want two", found)
	}
	if found[0].Source != "right.json" || found[0].Path != "$.other" || !strings.Contains(found[0].Message, `ruleSetId "r1" version 1`) {
		t.Errorf("first finding is %v", found[0])
	}
	if len(found[0].Related) != 1 || found[0].Related[0] != (Location{Source: "left.json", Path: "$.sets[0]"}) {
		t.Errorf("first related is %v, want the left object", found[0].Related)
	}
	if found[1].Path != "$.again" || len(found[1].Related) != 2 {
		t.Errorf("second finding is %v, want $.again with two related locations", found[1])
	}
}

// TestEscapedJSONFindings: a string holding escaped JSON shaped like a chainr
// spec or a mapping table warns and is checked recursively; ordinary JSON
// arrays and malformed strings are left alone.
func TestEscapedJSONFindings(t *testing.T) {
	document := decode(t, `{
		"config": {
			"convertRules": "[{\"operation\":\"shift\",\"spec\":{\"a\":\"b\"}},{\"operation\":\"bogus\",\"spec\":{}}]",
			"tableRules": "{\"rules\":[{\"from\":\"a\",\"to\":\"b\",\"lookup\":\"missing\",\"unknown\":\"drop\"}]}",
			"plain": "[1,2,3]",
			"broken": "{not json"
		}
	}`)
	report := CheckDocument(Document{Name: "config.json", Value: document}, Options{MinDuplicateBytes: 1 << 20})
	escaped := findCode(report, CodeEscapedJSON)
	if len(escaped) != 2 {
		t.Fatalf("escaped-json findings are %v, want two", escaped)
	}
	if escaped[0].Path != "$.config.convertRules" || escaped[0].Severity != SeverityWarning ||
		!strings.Contains(escaped[0].Message, "chainr spec") {
		t.Errorf("first escaped-json finding is %v", escaped[0])
	}
	if escaped[1].Path != "$.config.tableRules" || !strings.Contains(escaped[1].Message, "mapping table") {
		t.Errorf("second escaped-json finding is %v", escaped[1])
	}
	unknown := findCode(report, CodeUnknownOperation)
	if len(unknown) != 1 || unknown[0].Path != "$.config.convertRules[1].operation" {
		t.Errorf("unknown-operation findings are %v, want one inside the decoded spec", unknown)
	}
	undefined := findCode(report, CodeUndefinedTable)
	if len(undefined) != 1 || undefined[0].Path != "$.config.tableRules.rules[0].lookup" {
		t.Errorf("undefined-table findings are %v, want one inside the decoded table", undefined)
	}
	if len(report.Findings) != 4 {
		t.Errorf("findings are %v, want four", report.Findings)
	}
	if report.HasErrors() != true {
		t.Error("HasErrors is false, want true because decoded content has errors")
	}
}

// TestExactDuplicatesAndAncestorFilter: two identical subtrees are one exact
// duplicate group at the topmost path, without echoing every nested subtree
// inside them.
func TestExactDuplicatesAndAncestorFilter(t *testing.T) {
	document := decode(t, `{
		"a": {"name": "alpha", "value": 1, "list": [{"k": 1}, {"k": 2}]},
		"b": {"name": "alpha", "value": 1, "list": [{"k": 1}, {"k": 2}]}
	}`)
	report := CheckDocument(Document{Name: "document.json", Value: document}, Options{MinDuplicateBytes: 1})
	if len(report.Duplicates) != 1 {
		t.Fatalf("duplicates are %v, want one", report.Duplicates)
	}
	duplicate := report.Duplicates[0]
	if duplicate.Kind != DuplicateExact {
		t.Errorf("kind is %s, want %s", duplicate.Kind, DuplicateExact)
	}
	if len(duplicate.Paths) != 2 || duplicate.Paths[0].Path != "$.a" || duplicate.Paths[1].Path != "$.b" {
		t.Errorf("paths are %v, want $.a and $.b", duplicate.Paths)
	}
	if duplicate.Intentional {
		t.Error("duplicate is marked intentional, want false")
	}
	wantHash, err := golt.CanonicalHash(decode(t, `{"name":"alpha","value":1,"list":[{"k":1},{"k":2}]}`))
	if err != nil {
		t.Fatalf("CanonicalHash: %v", err)
	}
	if duplicate.Hash != wantHash {
		t.Errorf("hash is %s, want canonical hash %s", duplicate.Hash, wantHash)
	}
	if !report.HasErrors() {
		t.Error("HasErrors is false for an unintentional duplicate")
	}
}

// TestDuplicateKinds: exact, template and structure duplicates are told apart
// by how much of the literal content differs, and the strongest kind wins.
func TestDuplicateKinds(t *testing.T) {
	document := decode(t, `{
		"a": {"name": "alpha", "value": 1, "list": [{"k": 1}, {"k": 2}]},
		"b": {"name": "alpha", "value": 1, "list": [{"k": 1}, {"k": 2}]},
		"c": {"name": "beta", "value": 1, "list": [{"k": 1}, {"k": 2}]},
		"d": {"name": "alpha", "value": 2, "list": [{"k": 1}, {"k": 2}]}
	}`)
	report := CheckDocument(Document{Name: "document.json", Value: document}, Options{MinDuplicateBytes: 40})
	kinds := make(map[string]Duplicate)
	for _, duplicate := range report.Duplicates {
		kinds[duplicate.Kind] = duplicate
		if duplicate.Kind == DuplicateExact && len(duplicate.Paths) != 2 {
			t.Errorf("exact duplicate paths are %v, want two", duplicate.Paths)
		}
	}
	exact, hasExact := kinds[DuplicateExact]
	if !hasExact || exact.Paths[0].Path != "$.a" || exact.Paths[1].Path != "$.b" {
		t.Fatalf("exact duplicate is %v, want $.a and $.b", kinds[DuplicateExact])
	}
	template, hasTemplate := kinds[DuplicateTemplate]
	if !hasTemplate {
		t.Fatalf("duplicates are %v, want a template duplicate", report.Duplicates)
	}
	if template.Paths[0].Path != "$.a" || template.Paths[1].Path != "$.c" {
		t.Errorf("template duplicate paths are %v, want representatives $.a and $.c", template.Paths)
	}
	structure, hasStructure := kinds[DuplicateStructure]
	if !hasStructure {
		t.Fatalf("duplicates are %v, want a structure duplicate", report.Duplicates)
	}
	if structure.Paths[0].Path != "$.a" || structure.Paths[1].Path != "$.d" {
		t.Errorf("structure duplicate paths are %v, want representatives $.a and $.d", structure.Paths)
	}

	// Member order is semantic, so reordering members is not a duplicate of any
	// kind; number literals differ in template but not in structure.
	ordered := CheckDocument(Document{Name: "ordered.json", Value: decode(t, `{
		"a": {"x": 1, "y": 2},
		"b": {"y": 2, "x": 1}
	}`)}, Options{MinDuplicateBytes: 1})
	if len(ordered.Duplicates) != 0 {
		t.Errorf("reordered members produced duplicates %v, want none", ordered.Duplicates)
	}
	numbers := CheckDocument(Document{Name: "numbers.json", Value: decode(t, `{
		"a": {"x": 1},
		"b": {"x": 1.0}
	}`)}, Options{MinDuplicateBytes: 1})
	if len(numbers.Duplicates) != 1 || numbers.Duplicates[0].Kind != DuplicateStructure {
		t.Errorf("number literal difference produced %v, want one structure duplicate", numbers.Duplicates)
	}
}

// TestIntentionalDuplicates: a marker on a subtree, inherited by descendants,
// or a hash passed in Options marks a duplicate group intentional without
// changing its detection.
func TestIntentionalDuplicates(t *testing.T) {
	marked := decode(t, `{
		"setA": {"intentionalDuplicate": true, "payload": {"x": 1, "y": 2}},
		"setB": {"intentionalDuplicate": true, "payload": {"x": 1, "y": 2}}
	}`)
	report := CheckDocument(Document{Name: "marked.json", Value: marked}, Options{MinDuplicateBytes: 1})
	if len(report.Duplicates) != 1 {
		t.Fatalf("duplicates are %v, want one exact group", report.Duplicates)
	}
	duplicate := report.Duplicates[0]
	if !duplicate.Intentional {
		t.Error("marked duplicate is not intentional")
	}
	wantHash, err := golt.CanonicalHash(decode(t, `{"payload":{"x":1,"y":2}}`))
	if err != nil {
		t.Fatalf("CanonicalHash: %v", err)
	}
	if duplicate.Hash != wantHash {
		t.Errorf("hash is %s, want %s with the marker removed", duplicate.Hash, wantHash)
	}
	if report.HasErrors() {
		t.Error("HasErrors is true for an intentional duplicate")
	}

	// A marker on an ancestor propagates to duplicate subtrees inside it.
	propagated := decode(t, `{
		"intentionalDuplicate": true,
		"wrapper": {"first": {"v": 1}, "second": {"v": 1}}
	}`)
	inner := CheckDocument(Document{Name: "inner.json", Value: propagated}, Options{MinDuplicateBytes: 1})
	if len(inner.Duplicates) != 1 || !inner.Duplicates[0].Intentional {
		t.Errorf("duplicates inside a marked ancestor are %v, want one intentional group", inner.Duplicates)
	}

	plain := decode(t, `{"a": {"x": 1, "y": 2}, "b": {"x": 1, "y": 2}}`)
	withoutOption := CheckDocument(Document{Name: "plain.json", Value: plain}, Options{MinDuplicateBytes: 1})
	if len(withoutOption.Duplicates) != 1 || withoutOption.Duplicates[0].Intentional {
		t.Fatalf("plain duplicates are %v, want one non-intentional group", withoutOption.Duplicates)
	}
	hash := withoutOption.Duplicates[0].Hash
	withOption := CheckDocument(Document{Name: "plain.json", Value: plain}, Options{
		MinDuplicateBytes: 1,
		Intentional:       []string{hash},
	})
	if len(withOption.Duplicates) != 1 || !withOption.Duplicates[0].Intentional {
		t.Errorf("duplicates with Intentional option are %v, want the group intentional", withOption.Duplicates)
	}
	if withOption.HasErrors() {
		t.Error("HasErrors is true when every duplicate is intentional")
	}
}

// TestLargestSubtreeContributors: the size ranking excludes each source root,
// sorts by canonical byte length and respects TopSizes.
func TestLargestSubtreeContributors(t *testing.T) {
	document := decode(t, `{
		"small": {"a": 1},
		"large": {"items": ["one", "two", "three"], "flag": true},
		"medium": {"name": "abc", "value": 42}
	}`)
	report := CheckDocument(Document{Name: "document.json", Value: document}, Options{
		MinDuplicateBytes: 1 << 20,
		TopSizes:          2,
	})
	if len(report.Largest) != 2 {
		t.Fatalf("largest is %v, want two entries", report.Largest)
	}
	if report.Largest[0].Path != "$.large" || report.Largest[1].Path != "$.medium" {
		t.Errorf("largest paths are %s and %s, want $.large and $.medium", report.Largest[0].Path, report.Largest[1].Path)
	}
	if report.Largest[0].Bytes <= report.Largest[1].Bytes {
		t.Errorf("largest bytes are %d then %d, want descending", report.Largest[0].Bytes, report.Largest[1].Bytes)
	}
	if report.Largest[0].Source != "document.json" {
		t.Errorf("source is %q, want document.json", report.Largest[0].Source)
	}
	for _, entry := range report.Largest {
		if entry.Path == "$" {
			t.Errorf("largest includes the root: %v", report.Largest)
		}
	}
	if len(report.Duplicates) != 0 {
		t.Errorf("duplicates with a huge threshold are %v, want none", report.Duplicates)
	}
}

// TestCustomRegistry: a caller supplied registry decides which operations are
// known, so an operation only that registry has is not an unknown operation.
func TestCustomRegistry(t *testing.T) {
	registry := golt.NewRegistry()
	registry.Register("custom-op", func(any) (golt.Transform, error) {
		return passthrough{}, nil
	})
	spec := decode(t, `[{"operation": "custom-op", "spec": {}}]`)
	report := CheckSpec(Spec{Name: "custom.json", Value: spec}, Options{
		Registry:          registry,
		MinDuplicateBytes: 1 << 20,
	})
	requireNone(t, report, CodeUnknownOperation)
	if len(report.Findings) != 0 {
		t.Errorf("findings are %v, want none", report.Findings)
	}
	defaultReport := CheckSpec(Spec{Name: "custom.json", Value: spec}, Options{MinDuplicateBytes: 1 << 20})
	if found := findCode(defaultReport, CodeUnknownOperation); len(found) != 1 || found[0].Path != "$[0].operation" {
		t.Errorf("standard registry unknown-operation findings are %v, want one at $[0].operation", found)
	}
}
