package review

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/errorreport"
	"github.com/emmansun/golt/lift"
	"github.com/emmansun/golt/lint"
	"github.com/emmansun/golt/mapping"
	"github.com/emmansun/golt/optimize"
	"github.com/emmansun/golt/verify"
)

const testToolVersion = "0.8.0-test"

const shiftSpec = `[{"operation":"shift","spec":{"a":"b"}}]`

func testFixture(t *testing.T, name, input string) verify.Fixture {
	t.Helper()
	value, err := golt.Decode([]byte(input))
	if err != nil {
		t.Fatalf("decoding fixture %s: %v", input, err)
	}
	return verify.Fixture{Name: name, Input: value}
}

func buildAndEncode(t *testing.T, input Input) ([]byte, *Bundle) {
	t.Helper()
	if input.ToolVersion == "" {
		input.ToolVersion = testToolVersion
	}
	bundle, err := Build(input)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	data, err := Encode(bundle)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if err := Validate(data); err != nil {
		t.Fatalf("Validate rejected a generated bundle: %v\n%s", err, data)
	}
	decoded := decodeBundle(t, data)
	return data, decoded
}

func decodeBundle(t *testing.T, data []byte) *Bundle {
	t.Helper()
	var bundle Bundle
	if err := json.Unmarshal(data, &bundle); err != nil {
		t.Fatalf("decoding bundle: %v\n%s", err, data)
	}
	return &bundle
}

func decodeTree(t *testing.T, data []byte) *golt.Object {
	t.Helper()
	value, err := golt.Decode(data)
	if err != nil {
		t.Fatalf("decoding tree: %v\n%s", err, data)
	}
	root, ok := value.(*golt.Object)
	if !ok {
		t.Fatalf("bundle is %T, want an object", value)
	}
	return root
}

func encodeTree(t *testing.T, root *golt.Object) []byte {
	t.Helper()
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(root); err != nil {
		t.Fatalf("encoding tree: %v", err)
	}
	return buffer.Bytes()
}

func reseal(t *testing.T, root *golt.Object) []byte {
	t.Helper()
	hash, err := computeBundleHash(root)
	if err != nil {
		t.Fatalf("computing bundle hash: %v", err)
	}
	root.Set("bundleHash", hash)
	return encodeTree(t, root)
}

func mutate(t *testing.T, data []byte, change func(*golt.Object)) []byte {
	t.Helper()
	root := decodeTree(t, data)
	change(root)
	return reseal(t, root)
}

func objectMember(t *testing.T, parent *golt.Object, key string) *golt.Object {
	t.Helper()
	value, present := parent.Get(key)
	if !present {
		t.Fatalf("member %q is missing", key)
	}
	nested, ok := value.(*golt.Object)
	if !ok {
		t.Fatalf("member %q is %T, want an object", key, value)
	}
	return nested
}

func arrayMember(t *testing.T, parent *golt.Object, key string) *golt.Array {
	t.Helper()
	value, present := parent.Get(key)
	if !present {
		t.Fatalf("member %q is missing", key)
	}
	nested, ok := value.(*golt.Array)
	if !ok {
		t.Fatalf("member %q is %T, want an array", key, value)
	}
	return nested
}

func decodedValue(t *testing.T, text string) any {
	t.Helper()
	value, err := golt.Decode([]byte(text))
	if err != nil {
		t.Fatalf("decoding %s: %v", text, err)
	}
	return value
}

func assertInvalidBundle(t *testing.T, data []byte, want string) {
	t.Helper()
	err := Validate(data)
	if err == nil {
		t.Fatalf("Validate accepted a tampered bundle")
	}
	structured, ok := mapping.AsError(err)
	if !ok {
		t.Fatalf("error %v is not a mapping error", err)
	}
	if structured.Code != errorreport.CodeInvalidBundle {
		t.Fatalf("error code is %q, want %q", structured.Code, errorreport.CodeInvalidBundle)
	}
	if want != "" && !strings.Contains(structured.Message, want) {
		t.Fatalf("error message %q does not contain %q", structured.Message, want)
	}
}

func TestBuildEncodeDeterministicAndValid(t *testing.T) {
	dir := t.TempDir()
	input := Input{
		Source:     []byte(shiftSpec),
		SourceName: filepath.Join(dir, "source.json"),
		Input:      []byte(`{"a": 1}`),
		Before:     []byte(shiftSpec),
		After:      []byte(`[{"spec":{"a":"b"},"operation":"shift"}]`),
		BeforeName: filepath.Join(dir, "before.json"),
		AfterName:  filepath.Join(dir, "after.json"),
		Fixtures:   []verify.Fixture{testFixture(t, "one", `{"a": 1}`)},
	}
	first, bundle := buildAndEncode(t, input)
	second, _ := buildAndEncode(t, input)
	if !bytes.Equal(first, second) {
		t.Fatal("encoding the same review twice produced different bytes")
	}
	if bundle.SchemaVersion != SchemaVersion {
		t.Errorf("schemaVersion is %d, want %d", bundle.SchemaVersion, SchemaVersion)
	}
	if bundle.BundleHash != computeHash(t, first) {
		t.Errorf("bundleHash is %q, want the content hash", bundle.BundleHash)
	}
	if bundle.Generator.Command != Command || bundle.Generator.Version != testToolVersion {
		t.Errorf("generator is %+v", bundle.Generator)
	}
	if bundle.Tools.Goltlint != testToolVersion || bundle.Tools.Golttrace != testToolVersion || bundle.Tools.Goltverify != testToolVersion {
		t.Errorf("tools are %+v", bundle.Tools)
	}
	if bundle.Privacy != (Privacy{}) {
		t.Errorf("privacy defaults are %+v, want all false", bundle.Privacy)
	}
	if bundle.Source.Kind != KindSpec || len(bundle.Source.Hash) != 64 || bundle.Source.Name != "" || bundle.Source.Payload != nil {
		t.Errorf("source document is %+v", bundle.Source)
	}
	if bundle.Comparison == nil || bundle.Comparison.Before.Name != "" || bundle.Comparison.After.Name != "" {
		t.Errorf("comparison is %+v", bundle.Comparison)
	}
	if bundle.Fixtures == nil || bundle.Fixtures.Count != 1 || bundle.Fixtures.Items[0].ID != "fixture-001" {
		t.Errorf("fixtures is %+v", bundle.Fixtures)
	}
	if bundle.Reports.Lint.Status != StatusRun || bundle.Reports.Trace.Status != StatusRun {
		t.Errorf("lint/trace slots are %+v / %+v", bundle.Reports.Lint, bundle.Reports.Trace)
	}
	if bundle.Reports.Verification.Status != StatusRun || bundle.Reports.Verification.Report == nil {
		t.Fatalf("verification slot is %+v", bundle.Reports.Verification)
	}
	if bundle.Reports.Verification.Report.Gate != verify.GateVerified || bundle.Reports.Verification.Report.Fixtures != 1 {
		t.Errorf("verification report is %+v", bundle.Reports.Verification.Report)
	}
	if got := bundle.Reports.Verification.Report.Results; len(got) != 1 || got[0].Name != "fixture-001" || got[0].Status != verify.StatusEqual {
		t.Errorf("verification results are %+v", got)
	}
	if bundle.Coverage.Trace.Status != StatusRun || bundle.Coverage.Trace.Scope != ScopeOneRun {
		t.Errorf("trace coverage is %+v", bundle.Coverage.Trace)
	}
	if bundle.Coverage.Verification.Status != StatusRun || bundle.Coverage.Verification.Gate != verify.GateVerified || bundle.Coverage.Verification.Fixtures == nil || *bundle.Coverage.Verification.Fixtures != 1 {
		t.Errorf("verification coverage is %+v", bundle.Coverage.Verification)
	}
	if bytes.Contains(first, []byte(dir)) {
		t.Errorf("bundle contains the input directory %q", dir)
	}
}

func computeHash(t *testing.T, data []byte) string {
	t.Helper()
	root := decodeTree(t, data)
	recorded, _ := root.Get("bundleHash")
	hash, err := computeBundleHash(root)
	if err != nil {
		t.Fatalf("computing bundle hash: %v", err)
	}
	if recorded != hash {
		t.Fatalf("recorded bundleHash %v does not match computed %s", recorded, hash)
	}
	return hash
}

func TestPayloadBundlePreservesLargeNumbers(t *testing.T) {
	input := []byte(`{"a": 1e400, "big": 9007199254740993, "scale": 1.0}`)
	for _, includePayloads := range []bool{false, true} {
		mode := "redacted"
		if includePayloads {
			mode = "withPayloads"
		}
		t.Run(mode, func(t *testing.T) {
			bundle, err := Build(Input{
				Source:          []byte(shiftSpec),
				Input:           input,
				Before:          []byte(shiftSpec),
				After:           []byte(shiftSpec),
				Fixtures:        []verify.Fixture{testFixture(t, "one", string(input))},
				ToolVersion:     testToolVersion,
				IncludePayloads: includePayloads,
			})
			if err != nil {
				t.Fatalf("Build: %v", err)
			}
			data, err := Encode(bundle)
			if err != nil {
				t.Fatalf("Encode: %v", err)
			}
			if err := Validate(data); err != nil {
				t.Fatalf("Validate rejected a generated bundle: %v\n%s", err, data)
			}
			if includePayloads {
				for _, want := range []string{"1e400", "9007199254740993", "1.0"} {
					if !bytes.Contains(data, []byte(want)) {
						t.Errorf("payload bundle omits the number literal %q", want)
					}
				}
			}
		})
	}
}

func TestBundlePrivacyDefaults(t *testing.T) {
	dir := t.TempDir()
	source := []byte(`[{"operation":"default","spec":{"secret":"payload-only-sentinel-987654"}}]`)
	before := []byte(shiftSpec)
	fixtures := []verify.Fixture{testFixture(t, "fixture-secret-name", `{"a":"fixture-payload-sentinel-13579"}`)}
	data, bundle := buildAndEncode(t, Input{
		Source:     source,
		SourceName: filepath.Join(dir, "secret-source-name.json"),
		Input:      []byte(`{"a":"trace-payload-sentinel-24680"}`),
		Before:     before,
		After:      before,
		BeforeName: filepath.Join(dir, "before-secret-name.json"),
		AfterName:  filepath.Join(dir, "after-secret-name.json"),
		Fixtures:   fixtures,
	})
	if bundle.Privacy != (Privacy{}) {
		t.Errorf("privacy is %+v, want all choices false", bundle.Privacy)
	}
	if bundle.Source.Name != "" || bundle.Source.Payload != nil {
		t.Errorf("source carries name or payload: %+v", bundle.Source)
	}
	if bundle.Comparison.Before.Name != "" || bundle.Comparison.After.Name != "" {
		t.Errorf("comparison carries names: %+v", bundle.Comparison)
	}
	if bundle.Fixtures.Items[0].Name != "" || bundle.Fixtures.Items[0].Input != nil {
		t.Errorf("fixture carries name or input: %+v", bundle.Fixtures.Items[0])
	}
	if bundle.Reports.Verification.Report.Results[0].Name != "fixture-001" {
		t.Errorf("result name is %q, want the generated fixture id", bundle.Reports.Verification.Report.Results[0].Name)
	}
	for _, forbidden := range []string{
		dir,
		"secret-source-name",
		"before-secret-name",
		"after-secret-name",
		"fixture-secret-name",
		"payload-only-sentinel-987654",
		"trace-payload-sentinel-24680",
		"fixture-payload-sentinel-13579",
	} {
		if bytes.Contains(data, []byte(forbidden)) {
			t.Errorf("default bundle leaks %q", forbidden)
		}
	}
	traceReport := bundle.Reports.Trace.Report
	if traceReport == nil {
		t.Fatal("trace report is missing")
	}
	if traceReport.Input != nil || traceReport.Output != nil {
		t.Errorf("trace input/output are %v / %v, want nil", traceReport.Input, traceReport.Output)
	}
	if len(traceReport.Steps) == 0 {
		t.Fatal("trace report has no steps")
	}
	for index, step := range traceReport.Steps {
		if step.Input != nil || step.Output != nil {
			t.Errorf("trace step %d input/output are %v / %v, want nil", index, step.Input, step.Output)
		}
		for changeIndex, change := range step.Changes {
			if change.Before != nil || change.After != nil {
				t.Errorf("trace step %d change %d before/after are %v / %v, want nil", index, changeIndex, change.Before, change.After)
			}
			if change.Path != "" {
				t.Errorf("trace step %d change %d path is %q while payloads are excluded", index, changeIndex, change.Path)
			}
			if change.Kind == "" {
				t.Errorf("trace step %d change %d carries no kind", index, changeIndex)
			}
		}
	}
	if len(traceReport.Steps[0].Changes) == 0 {
		t.Error("redacted trace dropped changes")
	}
	verification := bundle.Reports.Verification.Report
	if verification == nil || len(verification.Results) != 1 {
		t.Fatalf("verification report is %+v", verification)
	}
	if len(verification.Results[0].Output) != 0 {
		t.Errorf("verification result carries output %s while payloads are excluded", verification.Results[0].Output)
	}
	lintReport := bundle.Reports.Lint.Report
	if lintReport == nil {
		t.Fatal("lint report is missing")
	}
	for index, finding := range lintReport.Findings {
		if finding.Path != "" {
			t.Errorf("lint finding %d path is %q while payloads are excluded", index, finding.Path)
		}
		for relatedIndex, related := range finding.Related {
			if related.Path != "" {
				t.Errorf("lint finding %d related %d path is %q while payloads are excluded", index, relatedIndex, related.Path)
			}
		}
		for suggestionIndex, suggestion := range finding.Suggestions {
			if suggestion.Path != "" {
				t.Errorf("lint finding %d suggestion %d path is %q while payloads are excluded", index, suggestionIndex, suggestion.Path)
			}
		}
	}
	for index, duplicate := range lintReport.Duplicates {
		for pathIndex, path := range duplicate.Paths {
			if path.Path != "" {
				t.Errorf("lint duplicate %d path %d is %q while payloads are excluded", index, pathIndex, path.Path)
			}
		}
	}
	if len(lintReport.Largest) == 0 {
		t.Fatal("lint report has no largest entries")
	}
	for index, entry := range lintReport.Largest {
		if entry.Path != "" {
			t.Errorf("lint largest %d path is %q while payloads are excluded", index, entry.Path)
		}
		if entry.Bytes == 0 {
			t.Errorf("lint largest %d carries no byte count", index)
		}
	}
}

func TestBundleLintSuggestionRedaction(t *testing.T) {
	source := []byte(`[{"operation":"shif","spec":{"a":"b"}}]`)
	firstSuggestion := func(t *testing.T, report *lint.Report) lint.Suggestion {
		t.Helper()
		if report == nil {
			t.Fatal("lint report is missing")
		}
		for _, finding := range report.Findings {
			if len(finding.Suggestions) > 0 {
				return finding.Suggestions[0]
			}
		}
		t.Fatalf("lint report has no suggestions: %+v", report.Findings)
		return lint.Suggestion{}
	}
	t.Run("default", func(t *testing.T) {
		data, bundle := buildAndEncode(t, Input{Source: source})
		suggestion := firstSuggestion(t, bundle.Reports.Lint.Report)
		if suggestion.Kind != lint.SuggestionReplace || suggestion.Path != "" || suggestion.Message != "replace the value with the nearest known name" {
			t.Errorf("suggestion is %+v, want kind, empty path and the redacted message", suggestion)
		}
		if suggestion.Value != nil || suggestion.Expected != nil {
			t.Errorf("suggestion carries values %v / %v while payloads are excluded", suggestion.Value, suggestion.Expected)
		}
		if bytes.Contains(data, []byte("shif")) {
			t.Error("default bundle leaks the unknown operation name")
		}
		root := decodeTree(t, data)
		lintReport := objectMember(t, objectMember(t, objectMember(t, root, "reports"), "lint"), "report")
		findings := arrayMember(t, lintReport, "findings")
		checked := false
		for index := 0; index < findings.Len(); index++ {
			item, _ := findings.At(index)
			finding, ok := item.(*golt.Object)
			if !ok {
				continue
			}
			suggestionsValue, present := finding.Get("suggestions")
			if !present {
				continue
			}
			suggestions, ok := suggestionsValue.(*golt.Array)
			if !ok {
				continue
			}
			for suggestionIndex := 0; suggestionIndex < suggestions.Len(); suggestionIndex++ {
				suggestionItem, _ := suggestions.At(suggestionIndex)
				suggestionObject, ok := suggestionItem.(*golt.Object)
				if !ok {
					continue
				}
				checked = true
				for _, key := range []string{"value", "expected", "path"} {
					if _, present := suggestionObject.Get(key); present {
						t.Errorf("raw suggestion carries %s while payloads are excluded", key)
					}
				}
			}
		}
		if !checked {
			t.Fatal("lint report has no raw suggestions")
		}
	})
	t.Run("withPayloads", func(t *testing.T) {
		_, bundle := buildAndEncode(t, Input{Source: source, IncludePayloads: true})
		suggestion := firstSuggestion(t, bundle.Reports.Lint.Report)
		if suggestion.Value == nil || suggestion.Expected == nil || suggestion.Path == "" {
			t.Errorf("suggestion is %+v, want path and literal values when payloads are included", suggestion)
		}
	})
}

func TestBundleLintMessageRedaction(t *testing.T) {
	const sentinel = "lint-message-sentinel-24680"
	t.Run("duplicateRuleSet", func(t *testing.T) {
		source := []byte(`{"sets":[{"ruleSetId":"` + sentinel + `-id","version":"` + sentinel + `-version","payload":true}],"other":{"ruleSetId":"` + sentinel + `-id","version":"` + sentinel + `-version"}}`)
		data, bundle := buildAndEncode(t, Input{Source: source})
		findings := bundle.Reports.Lint.Report.Findings
		if len(findings) == 0 || findings[0].Code != lint.CodeDuplicateRuleSet {
			t.Fatalf("findings are %+v, want a duplicate ruleSetId finding", findings)
		}
		if findings[0].Message != "duplicate ruleSetId and version" {
			t.Errorf("finding message is %q, want the redacted wording", findings[0].Message)
		}
		if bytes.Contains(data, []byte(sentinel)) {
			t.Error("default bundle leaks a ruleSetId or version value")
		}
		_, payloadBundle := buildAndEncode(t, Input{Source: source, IncludePayloads: true})
		payloadFindings := payloadBundle.Reports.Lint.Report.Findings
		if len(payloadFindings) == 0 || !strings.Contains(payloadFindings[0].Message, sentinel) {
			t.Errorf("payload findings are %+v, want the raw ruleSetId in the message", payloadFindings)
		}
	})
	t.Run("unknownOperation", func(t *testing.T) {
		source := []byte(`[{"operation":"` + sentinel + `-operation","spec":{}}]`)
		data, bundle := buildAndEncode(t, Input{Source: source})
		findings := bundle.Reports.Lint.Report.Findings
		if len(findings) == 0 || findings[0].Code != lint.CodeUnknownOperation || findings[0].Message != "unknown operation" {
			t.Errorf("findings are %+v, want a redacted unknown operation finding", findings)
		}
		if bytes.Contains(data, []byte(sentinel)) {
			t.Error("default bundle leaks an operation name")
		}
	})
	t.Run("lookupAndFunction", func(t *testing.T) {
		source := []byte(`{"lookups":{"known":{"entries":{"a":"A"}}},"rules":[{"from":"a","to":"b","lookup":"` + sentinel + `-lookup","unknown":"drop"},{"from":"a","to":"c","fn":"` + sentinel + `-fn"}]}`)
		data, bundle := buildAndEncode(t, Input{Source: source})
		messages := make(map[string]string)
		for _, finding := range bundle.Reports.Lint.Report.Findings {
			messages[finding.Code] = finding.Message
			for _, suggestion := range finding.Suggestions {
				if strings.Contains(suggestion.Message, sentinel) {
					t.Errorf("suggestion message leaks a source name: %q", suggestion.Message)
				}
			}
		}
		if messages[lint.CodeUndefinedTable] != "undefined lookup table" {
			t.Errorf("undefined-table message is %q", messages[lint.CodeUndefinedTable])
		}
		if messages[lint.CodeUnknownFunction] != "unknown modifier function" {
			t.Errorf("unknown-function message is %q", messages[lint.CodeUnknownFunction])
		}
		if bytes.Contains(data, []byte(sentinel)) {
			t.Error("default bundle leaks a lookup or function name")
		}
	})
}

func TestBundlePrivacyMarkers(t *testing.T) {
	dir := t.TempDir()

	t.Run("sourceNamesIncludedOnly", func(t *testing.T) {
		data, bundle := buildAndEncode(t, Input{
			Source:             []byte(shiftSpec),
			SourceName:         filepath.Join(dir, "source.json"),
			Before:             []byte(shiftSpec),
			After:              []byte(shiftSpec),
			BeforeName:         filepath.Join(dir, "before.json"),
			AfterName:          filepath.Join(dir, "after.json"),
			Fixtures:           []verify.Fixture{testFixture(t, "fixture-secret-name", `{"secret":"fixture-payload-sentinel-13579"}`)},
			IncludeSourceNames: true,
		})
		if bundle.Privacy != (Privacy{SourceNamesIncluded: true}) {
			t.Errorf("privacy is %+v", bundle.Privacy)
		}
		if bundle.Source.Name != "source.json" || bundle.Source.Payload != nil {
			t.Errorf("source is %+v", bundle.Source)
		}
		if bundle.Comparison.Before.Name != "before.json" || bundle.Comparison.After.Name != "after.json" {
			t.Errorf("comparison is %+v", bundle.Comparison)
		}
		if bundle.Fixtures.Items[0].Name != "" || bundle.Fixtures.Items[0].Input != nil {
			t.Errorf("fixture carries name or input: %+v", bundle.Fixtures.Items[0])
		}
		if bytes.Contains(data, []byte(dir)) {
			t.Errorf("bundle contains the input directory %q", dir)
		}
		for _, forbidden := range []string{"fixture-secret-name", "fixture-payload-sentinel-13579"} {
			if bytes.Contains(data, []byte(forbidden)) {
				t.Errorf("bundle leaks %q", forbidden)
			}
		}

		findingsData, findingsBundle := buildAndEncode(t, Input{
			Source:             []byte(`[{"operation":"unknown-operation","spec":{}}]`),
			SourceName:         filepath.Join(dir, "secret-source-name.json"),
			IncludeSourceNames: true,
		})
		if len(findingsBundle.Reports.Lint.Report.Findings) == 0 {
			t.Fatal("lint report has no findings for the lint source check")
		}
		root := decodeTree(t, findingsData)
		findings := arrayMember(t, objectMember(t, objectMember(t, objectMember(t, root, "reports"), "lint"), "report"), "findings")
		first, _ := findings.At(0)
		source, _ := first.(*golt.Object).Get("source")
		if source != "secret-source-name.json" {
			t.Errorf("lint finding source is %v, want the base source name", source)
		}
		if bytes.Contains(findingsData, []byte(dir)) {
			t.Errorf("bundle contains the input directory %q", dir)
		}
	})

	t.Run("fixtureNamesIncludedOnly", func(t *testing.T) {
		data, bundle := buildAndEncode(t, Input{
			Source:              []byte(shiftSpec),
			Before:              []byte(shiftSpec),
			After:               []byte(shiftSpec),
			Fixtures:            []verify.Fixture{testFixture(t, "beta", `{"a": 2, "secret": "fixture-payload-sentinel-13579"}`), testFixture(t, "alpha", `{"a": 1}`)},
			IncludeFixtureNames: true,
		})
		if bundle.Privacy != (Privacy{FixtureNamesIncluded: true}) {
			t.Errorf("privacy is %+v", bundle.Privacy)
		}
		items := bundle.Fixtures.Items
		if items[0].ID != "fixture-001" || items[0].Name != "alpha" || items[1].ID != "fixture-002" || items[1].Name != "beta" {
			t.Errorf("fixture items are %+v, want alpha then beta with generated ids", items)
		}
		if items[0].Input != nil || items[1].Input != nil {
			t.Errorf("fixture items carry input: %+v", items)
		}
		results := bundle.Reports.Verification.Report.Results
		if results[0].Name != "alpha" || results[1].Name != "beta" {
			t.Errorf("verification results are %+v, want original fixture names", results)
		}
		if bundle.Source.Name != "" || bundle.Source.Payload != nil {
			t.Errorf("source carries name or payload: %+v", bundle.Source)
		}
		if bytes.Contains(data, []byte("fixture-payload-sentinel-13579")) {
			t.Error("bundle leaks the fixture payload")
		}
	})

	t.Run("payloadIncludedOnly", func(t *testing.T) {
		source := []byte(`[{"operation":"default","spec":{"secret":"payload-only-sentinel-987654"}}]`)
		before := []byte(shiftSpec)
		data, bundle := buildAndEncode(t, Input{
			Source:          source,
			SourceName:      filepath.Join(dir, "secret-source-name.json"),
			Before:          before,
			After:           before,
			Fixtures:        []verify.Fixture{testFixture(t, "fixture-secret-name", `{"secret":"fixture-payload-sentinel-13579"}`)},
			IncludePayloads: true,
		})
		if bundle.Privacy != (Privacy{PayloadIncluded: true}) {
			t.Errorf("privacy is %+v", bundle.Privacy)
		}
		if bundle.Source.Name != "" || len(bundle.Source.Payload) == 0 {
			t.Errorf("source is %+v, want payload without name", bundle.Source)
		}
		sourceValue, err := golt.Decode(bundle.Source.Payload)
		if err != nil {
			t.Fatalf("decoding source payload: %v", err)
		}
		hash, err := golt.CanonicalHash(sourceValue)
		if err != nil {
			t.Fatalf("hashing source payload: %v", err)
		}
		if hash != bundle.Source.Hash {
			t.Error("source payload hash does not match source.hash")
		}
		if bundle.Comparison.Before.Payload == nil || bundle.Comparison.After.Payload == nil {
			t.Error("comparison payloads are missing")
		}
		item := bundle.Fixtures.Items[0]
		if item.ID != "fixture-001" || item.Name != "" || len(item.Input) == 0 {
			t.Errorf("fixture item is %+v, want payload without name", item)
		}
		if bundle.Reports.Verification.Report.Results[0].Name != "fixture-001" {
			t.Errorf("result name is %q, want the generated fixture id", bundle.Reports.Verification.Report.Results[0].Name)
		}
		if bytes.Contains(data, []byte("fixture-secret-name")) || bytes.Contains(data, []byte("secret-source-name")) {
			t.Error("bundle leaks a redacted name")
		}
		for _, want := range []string{"payload-only-sentinel-987654", "fixture-payload-sentinel-13579"} {
			if !bytes.Contains(data, []byte(want)) {
				t.Errorf("bundle does not contain included payload marker %q", want)
			}
		}
	})
}

func TestBundleNotRunReports(t *testing.T) {
	t.Run("lintOnly", func(t *testing.T) {
		bundle := mustBuild(t, Input{Source: []byte(shiftSpec)})
		checkSlotNotRun(t, "trace", bundle.Reports.Trace.Status, bundle.Reports.Trace.Reason, bundle.Reports.Trace.Report, ReasonNoInput)
		checkSlotNotRun(t, "verification", bundle.Reports.Verification.Status, bundle.Reports.Verification.Reason, bundle.Reports.Verification.Report, ReasonNoVerification)
		checkSlotNotRun(t, "optimize", bundle.Reports.Optimize.Status, bundle.Reports.Optimize.Reason, bundle.Reports.Optimize.Report, ReasonNotRequested)
		checkSlotNotRun(t, "lift", bundle.Reports.Lift.Status, bundle.Reports.Lift.Reason, bundle.Reports.Lift.Report, ReasonNotRequested)
		if bundle.Comparison != nil || bundle.Fixtures != nil {
			t.Errorf("comparison/fixtures are %+v / %+v, want absent", bundle.Comparison, bundle.Fixtures)
		}
		if bundle.Coverage.Trace.Status != StatusNotRun || bundle.Coverage.Trace.Scope != "" || bundle.Coverage.Trace.UnmatchedInput != "" {
			t.Errorf("trace coverage is %+v, want only status", bundle.Coverage.Trace)
		}
		if bundle.Coverage.Verification.Status != StatusNotRun || bundle.Coverage.Verification.Gate != "" || bundle.Coverage.Verification.Fixtures != nil {
			t.Errorf("verification coverage is %+v, want only status", bundle.Coverage.Verification)
		}
	})

	t.Run("traceOnly", func(t *testing.T) {
		bundle := mustBuild(t, Input{Source: []byte(shiftSpec), Input: []byte(`{"a": 1}`)})
		if bundle.Reports.Trace.Status != StatusRun || bundle.Reports.Trace.Report == nil {
			t.Errorf("trace slot is %+v, want run", bundle.Reports.Trace)
		}
		checkSlotNotRun(t, "verification", bundle.Reports.Verification.Status, bundle.Reports.Verification.Reason, bundle.Reports.Verification.Report, ReasonNoVerification)
		checkSlotNotRun(t, "optimize", bundle.Reports.Optimize.Status, bundle.Reports.Optimize.Reason, bundle.Reports.Optimize.Report, ReasonNotRequested)
		checkSlotNotRun(t, "lift", bundle.Reports.Lift.Status, bundle.Reports.Lift.Reason, bundle.Reports.Lift.Report, ReasonNotRequested)
	})

	t.Run("optimize", func(t *testing.T) {
		bundle := mustBuild(t, Input{
			Source:   []byte(shiftSpec),
			Fixtures: []verify.Fixture{testFixture(t, "one", `{"a": 1}`)},
			Optimize: true,
		})
		if bundle.Reports.Optimize.Status != StatusRun || bundle.Reports.Optimize.Report == nil {
			t.Errorf("optimize slot is %+v, want run", bundle.Reports.Optimize)
		}
		checkSlotNotRun(t, "lift", bundle.Reports.Lift.Status, bundle.Reports.Lift.Reason, bundle.Reports.Lift.Report, ReasonOtherProposal)
		if bundle.Reports.Verification.Status != StatusRun {
			t.Errorf("verification slot is %+v, want run", bundle.Reports.Verification)
		}
	})

	t.Run("lift", func(t *testing.T) {
		bundle := mustBuild(t, Input{
			Source:   []byte(shiftSpec),
			Fixtures: []verify.Fixture{testFixture(t, "one", `{"a": 1}`)},
			Lift:     true,
		})
		if bundle.Reports.Lift.Status != StatusRun || bundle.Reports.Lift.Report == nil {
			t.Errorf("lift slot is %+v, want run", bundle.Reports.Lift)
		}
		checkSlotNotRun(t, "optimize", bundle.Reports.Optimize.Status, bundle.Reports.Optimize.Reason, bundle.Reports.Optimize.Report, ReasonOtherProposal)
	})
}

func mustBuild(t *testing.T, input Input) *Bundle {
	t.Helper()
	_, bundle := buildAndEncode(t, input)
	return bundle
}

func checkSlotNotRun(t *testing.T, name, status, reason string, report any, wantReason string) {
	t.Helper()
	present := false
	if report != nil {
		value := reflect.ValueOf(report)
		present = !(value.Kind() == reflect.Ptr && value.IsNil())
	}
	if status != StatusNotRun || present || reason != wantReason {
		t.Errorf("%s slot is status=%q reason=%q report=%v, want notRun with reason %q and no report", name, status, reason, report, wantReason)
	}
}

func TestBundleTraceCoverage(t *testing.T) {
	tests := []struct {
		name          string
		source        string
		input         string
		unmatched     string
		unmatchedPath string
		unused        []RuleRef
		unresolved    []RuleRef
		tables        []TableCaveat
	}{
		{
			name:      "unusedRule",
			source:    `[{"operation":"shift","spec":{"a":"b","unused":"u"}}]`,
			input:     `{"a": 1}`,
			unmatched: UnmatchedMeasured,
			unused:    []RuleRef{{Step: 0, Operation: "shift", Rule: "$.unused"}},
		},
		{
			name:          "unmatchedPaths",
			source:        shiftSpec,
			input:         `{"a": 1, "extra": 2}`,
			unmatched:     UnmatchedMeasured,
			unmatchedPath: "$.extra",
		},
		{
			name:      "unmeasured",
			source:    `[{"operation":"default","spec":{"a": 1}}]`,
			input:     `{}`,
			unmatched: UnmatchedUnmeasured,
		},
		{
			name:       "unresolvedRule",
			source:     `[{"operation":"shift","spec":{"a":"x[&5]"}}]`,
			input:      `{"a": 1}`,
			unmatched:  UnmatchedMeasured,
			unresolved: []RuleRef{{Step: 0, Operation: "shift", Rule: "$.a"}},
		},
		{
			name: "tableCaveat",
			source: `{
				"mode": "stock",
				"lookups": {"country": {"entries": {"United States": "US", "France": "FR"}}},
				"rules": [{"from": "country", "to": "code", "lookup": "country", "unknown": "drop"}]
			}`,
			input:         `{"country": "United States"}`,
			unmatched:     UnmatchedMeasured,
			unmatchedPath: "$.country",
			tables: []TableCaveat{{
				Name:             "country",
				TotalEntries:     2,
				UsedEntries:      1,
				UncoveredEntries: []string{"France"},
			}},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			for _, includePayloads := range []bool{false, true} {
				mode := "redacted"
				if includePayloads {
					mode = "withPayloads"
				}
				t.Run(mode, func(t *testing.T) {
					bundle := mustBuild(t, Input{Source: []byte(test.source), Input: []byte(test.input), IncludePayloads: includePayloads})
					trace := bundle.Coverage.Trace
					if trace.Status != StatusRun || trace.Scope != ScopeOneRun {
						t.Fatalf("trace coverage is %+v", trace)
					}
					if trace.UnmatchedInput != test.unmatched {
						t.Errorf("unmatchedInput is %q, want %q", trace.UnmatchedInput, test.unmatched)
					}
					if test.unmatchedPath == "" {
						if len(trace.UnmatchedPaths) != 0 {
							t.Errorf("unmatchedPaths are %v, want none", trace.UnmatchedPaths)
						}
					} else {
						wantPath := test.unmatchedPath
						if !includePayloads {
							wantPath = ""
						}
						if len(trace.UnmatchedPaths) != 1 || trace.UnmatchedPaths[0] != wantPath {
							t.Errorf("unmatchedPaths are %q, want [%q]", trace.UnmatchedPaths, wantPath)
						}
					}
					unused := append([]RuleRef(nil), test.unused...)
					unresolved := append([]RuleRef(nil), test.unresolved...)
					tables := append([]TableCaveat(nil), test.tables...)
					if !includePayloads {
						for index := range unused {
							unused[index].Rule = ""
						}
						for index := range unresolved {
							unresolved[index].Rule = ""
						}
						for index := range tables {
							tables[index].Name = ""
							tables[index].UncoveredEntries = nil
						}
					}
					if len(trace.UnusedRules) != len(unused) {
						t.Errorf("unusedRules are %v, want %v", trace.UnusedRules, unused)
					} else {
						for index, want := range unused {
							if trace.UnusedRules[index] != want {
								t.Errorf("unusedRules[%d] is %+v, want %+v", index, trace.UnusedRules[index], want)
							}
						}
					}
					if len(trace.UnresolvedRules) != len(unresolved) {
						t.Errorf("unresolvedRules are %v, want %v", trace.UnresolvedRules, unresolved)
					} else {
						for index, want := range unresolved {
							if trace.UnresolvedRules[index] != want {
								t.Errorf("unresolvedRules[%d] is %+v, want %+v", index, trace.UnresolvedRules[index], want)
							}
						}
					}
					if len(trace.Tables) != len(tables) {
						t.Fatalf("tables are %+v, want %+v", trace.Tables, tables)
					}
					for index, want := range tables {
						got := trace.Tables[index]
						if got.Name != want.Name || got.TotalEntries != want.TotalEntries || got.UsedEntries != want.UsedEntries || strings.Join(got.UncoveredEntries, ",") != strings.Join(want.UncoveredEntries, ",") {
							t.Errorf("tables[%d] is %+v, want %+v", index, got, want)
						}
					}
					report := bundle.Reports.Trace.Report
					if report == nil {
						t.Fatal("trace report is missing")
					}
					if !includePayloads {
						for index, step := range report.Steps {
							if len(step.Writes) != 0 || len(step.Unresolved) != 0 {
								t.Errorf("step %d carries writes %v / unresolved %v while payloads are excluded", index, step.Writes, step.Unresolved)
							}
						}
						for index, rule := range report.Coverage.Rules {
							if rule.Rule != "" {
								t.Errorf("rule coverage %d carries rule path %q while payloads are excluded", index, rule.Rule)
							}
							if rule.Origin != nil && (len(rule.Origin.Tables) != 0 || len(rule.Origin.TableEntries) != 0) {
								t.Errorf("rule coverage %d origin carries tables %v / entries %v while payloads are excluded", index, rule.Origin.Tables, rule.Origin.TableEntries)
							}
						}
						for index, table := range report.Coverage.Tables {
							if table.Name != "" || len(table.CoveredEntries) != 0 || len(table.UncoveredEntries) != 0 {
								t.Errorf("table coverage %d is %+v while payloads are excluded", index, table)
							}
						}
						for index, path := range report.Coverage.UnmatchedInput {
							if path != "" {
								t.Errorf("unmatchedInput[%d] is %q while payloads are excluded", index, path)
							}
						}
						if test.unmatchedPath != "" && len(report.Coverage.UnmatchedInput) != 1 {
							t.Errorf("unmatchedInput is %q, want one empty entry for the unclaimed leaf", report.Coverage.UnmatchedInput)
						}
					}
				})
			}
		})
	}
}

func TestBundleTracePrivateCoverage(t *testing.T) {
	source := []byte(`{
		"mode": "stock",
		"lookups": {"secretTable": {"entries": {"secret-key-used": "secret-value-used", "secret-key-unused": "secret-value-unused"}}},
		"rules": [{"from": "country", "to": "code", "lookup": "secretTable", "unknown": "drop"}]
	}`)
	input := []byte(`{"country": "secret-key-used"}`)
	data, bundle := buildAndEncode(t, Input{Source: source, Input: input})
	if bundle.Privacy.PayloadIncluded {
		t.Fatal("payloadIncluded is true by default")
	}
	for _, forbidden := range []string{"secret-key-used", "secret-value-used", "secret-key-unused", "secret-value-unused"} {
		if bytes.Contains(data, []byte(forbidden)) {
			t.Errorf("default bundle leaks %q", forbidden)
		}
	}
	trace := bundle.Reports.Trace.Report
	if trace == nil {
		t.Fatal("trace report is missing")
	}
	for index, step := range trace.Steps {
		if len(step.Writes) != 0 || len(step.Unresolved) != 0 {
			t.Errorf("step %d carries writes %v / unresolved %v", index, step.Writes, step.Unresolved)
		}
	}
	for index, rule := range trace.Coverage.Rules {
		if rule.Rule != "" {
			t.Errorf("rule coverage %d carries rule path %q", index, rule.Rule)
		}
		if rule.Origin != nil && (len(rule.Origin.Tables) != 0 || len(rule.Origin.TableEntries) != 0) {
			t.Errorf("rule coverage %d origin carries tables %v / entries %v", index, rule.Origin.Tables, rule.Origin.TableEntries)
		}
	}
	if len(trace.Coverage.Tables) != 1 {
		t.Fatalf("table coverage is %+v, want one table", trace.Coverage.Tables)
	}
	if table := trace.Coverage.Tables[0]; table.Name != "" || len(table.CoveredEntries) != 0 || len(table.UncoveredEntries) != 0 || table.TotalEntries != 2 || table.UsedEntries != 1 {
		t.Errorf("table coverage is %+v, want counts only", table)
	}
	coverage := bundle.Coverage.Trace
	if len(coverage.UnusedRules) != 0 || len(coverage.UnresolvedRules) != 0 {
		t.Errorf("redacted rule coverages are %+v / %+v", coverage.UnusedRules, coverage.UnresolvedRules)
	}
	if len(coverage.Tables) != 1 {
		t.Fatalf("coverage tables are %+v, want one table caveat", coverage.Tables)
	}
	if table := coverage.Tables[0]; table.Name != "" || len(table.UncoveredEntries) != 0 || table.TotalEntries != 2 || table.UsedEntries != 1 {
		t.Errorf("coverage table is %+v, want counts only", table)
	}

	payloadData, payloadBundle := buildAndEncode(t, Input{Source: source, Input: input, IncludePayloads: true})
	if !payloadBundle.Privacy.PayloadIncluded {
		t.Fatal("payloadIncluded is false with -include-payloads")
	}
	for _, want := range []string{"secret-key-used", "secret-value-used", "secret-key-unused", "secret-value-unused"} {
		if !bytes.Contains(payloadData, []byte(want)) {
			t.Errorf("payload bundle omits %q", want)
		}
	}
	payloadTrace := payloadBundle.Reports.Trace.Report
	if len(payloadTrace.Coverage.Tables) != 1 || payloadTrace.Coverage.Tables[0].Name != "secretTable" {
		t.Fatalf("payload table coverage is %+v", payloadTrace.Coverage.Tables)
	}
	if len(payloadTrace.Coverage.Tables[0].UncoveredEntries) != 1 || payloadTrace.Coverage.Tables[0].UncoveredEntries[0] != "secret-key-unused" {
		t.Errorf("payload uncovered entries are %v", payloadTrace.Coverage.Tables[0].UncoveredEntries)
	}
	if len(payloadTrace.Coverage.Tables[0].CoveredEntries) != 1 || payloadTrace.Coverage.Tables[0].CoveredEntries[0] != "secret-key-used" {
		t.Errorf("payload covered entries are %v", payloadTrace.Coverage.Tables[0].CoveredEntries)
	}
	if len(payloadBundle.Coverage.Trace.Tables) != 1 || payloadBundle.Coverage.Trace.Tables[0].Name != "secretTable" {
		t.Errorf("payload coverage tables are %+v", payloadBundle.Coverage.Trace.Tables)
	}
}

func TestBundleEvidencePreserved(t *testing.T) {
	t.Run("verified", func(t *testing.T) {
		data, bundle := buildAndEncode(t, Input{
			Source:   []byte(shiftSpec),
			Before:   []byte(shiftSpec),
			After:    []byte(`[{"spec":{"a":"b"},"operation":"shift"}]`),
			Fixtures: []verify.Fixture{testFixture(t, "one", `{"a":"fixture-output-sentinel-24680"}`)},
		})
		if bytes.Contains(data, []byte("fixture-output-sentinel-24680")) {
			t.Error("default bundle leaks the fixture output")
		}
		report := bundle.Reports.Verification.Report
		if report.Gate != verify.GateVerified || len(report.Results) != 1 {
			t.Fatalf("verification report is %+v", report)
		}
		result := report.Results[0]
		if result.Status != verify.StatusEqual || len(result.Output) != 0 || len(result.Differences) != 0 || result.Error != nil {
			t.Errorf("result is %+v, want an equal result without output", result)
		}
		if result.Trace == nil || result.Trace.Before == nil || result.Trace.After == nil {
			t.Fatalf("result trace is %+v, want both side summaries", result.Trace)
		}
		if result.Trace.Before.Steps == 0 || result.Trace.Before.Writes == 0 {
			t.Errorf("before trace summary is %+v, want counted steps and writes", result.Trace.Before)
		}
		if len(result.Trace.Before.RuleWrites) != 0 || len(result.Trace.Before.UnresolvedWrites) != 0 || len(result.Trace.After.RuleWrites) != 0 || len(result.Trace.After.UnresolvedWrites) != 0 {
			t.Errorf("redacted trace summaries carry rule writes: %+v", result.Trace)
		}
		if bytes.Contains(data, []byte("ruleWrites")) || bytes.Contains(data, []byte("unresolvedWrites")) {
			t.Error("default bundle leaks verification trace rule writes")
		}
		if bundle.Coverage.Verification.Gate != verify.GateVerified || *bundle.Coverage.Verification.Fixtures != 1 {
			t.Errorf("verification coverage is %+v", bundle.Coverage.Verification)
		}
	})

	t.Run("verifiedWithPayloads", func(t *testing.T) {
		data, bundle := buildAndEncode(t, Input{
			Source:          []byte(shiftSpec),
			Before:          []byte(shiftSpec),
			After:           []byte(`[{"spec":{"a":"b"},"operation":"shift"}]`),
			Fixtures:        []verify.Fixture{testFixture(t, "one", `{"a":"fixture-output-sentinel-24680"}`)},
			IncludePayloads: true,
		})
		if !bytes.Contains(data, []byte("fixture-output-sentinel-24680")) {
			t.Error("payload bundle omits the fixture output")
		}
		result := bundle.Reports.Verification.Report.Results[0]
		if result.Status != verify.StatusEqual || len(result.Output) == 0 || !bytes.Contains(result.Output, []byte("fixture-output-sentinel-24680")) {
			t.Errorf("result is %+v, want an equal result with the fixture output", result)
		}
		if result.Trace == nil || result.Trace.Before == nil || len(result.Trace.Before.RuleWrites) == 0 {
			t.Errorf("payload result trace is %+v, want rule writes", result.Trace)
		}
	})

	t.Run("mismatch", func(t *testing.T) {
		data, bundle := buildAndEncode(t, Input{
			Source:   []byte(shiftSpec),
			Before:   []byte(shiftSpec),
			After:    []byte(`[{"operation":"shift","spec":{"a":"c"}}]`),
			Fixtures: []verify.Fixture{testFixture(t, "one", `{"a":"fixture-diff-sentinel-97531"}`)},
		})
		if bytes.Contains(data, []byte("fixture-diff-sentinel-97531")) {
			t.Error("default bundle leaks the fixture difference value")
		}
		report := bundle.Reports.Verification.Report
		if report.Gate != verify.GateMismatch || len(report.Results) != 1 {
			t.Fatalf("verification report is %+v", report)
		}
		result := report.Results[0]
		if result.Status != verify.StatusDifferent || len(result.Differences) == 0 || len(result.Output) != 0 || result.Error != nil {
			t.Errorf("result is %+v, want a different result with differences", result)
		}
		for index, difference := range result.Differences {
			if difference.Path != "" {
				t.Errorf("difference %d carries path %q while payloads are excluded", index, difference.Path)
			}
			if difference.Kind == "" {
				t.Errorf("difference %d carries no kind", index)
			}
			if difference.Before != "" || difference.After != "" {
				t.Errorf("difference %d carries values %q / %q while payloads are excluded", index, difference.Before, difference.After)
			}
		}
		if bundle.Coverage.Verification.Gate != verify.GateMismatch {
			t.Errorf("verification coverage is %+v", bundle.Coverage.Verification)
		}
	})

	t.Run("mismatchWithPayloads", func(t *testing.T) {
		data, bundle := buildAndEncode(t, Input{
			Source:          []byte(shiftSpec),
			Before:          []byte(shiftSpec),
			After:           []byte(`[{"operation":"shift","spec":{"a":"c"}}]`),
			Fixtures:        []verify.Fixture{testFixture(t, "one", `{"a":"fixture-diff-sentinel-97531"}`)},
			IncludePayloads: true,
		})
		if !bytes.Contains(data, []byte("fixture-diff-sentinel-97531")) {
			t.Error("payload bundle omits the fixture difference value")
		}
		result := bundle.Reports.Verification.Report.Results[0]
		if result.Status != verify.StatusDifferent || len(result.Differences) == 0 {
			t.Fatalf("result is %+v, want a different result with differences", result)
		}
		for index, difference := range result.Differences {
			if difference.Path == "" || difference.Kind == "" {
				t.Errorf("difference %d is %+v, want path and kind", index, difference)
			}
			if difference.Before == "" && difference.After == "" {
				t.Errorf("difference %d is %+v, want evidence values", index, difference)
			}
		}
	})

	t.Run("unverified", func(t *testing.T) {
		bundle := mustBuild(t, Input{
			Source:   []byte(shiftSpec),
			Before:   []byte(shiftSpec),
			After:    []byte(`[{"operation":"default","spec":{"a":1}}]`),
			Fixtures: []verify.Fixture{testFixture(t, "one", `[1, 2]`)},
		})
		report := bundle.Reports.Verification.Report
		if report.Gate != verify.GateUnverified || len(report.Results) != 1 {
			t.Fatalf("verification report is %+v", report)
		}
		result := report.Results[0]
		if result.Status != verify.StatusError || result.Error == nil || len(result.Output) != 0 || len(result.Differences) != 0 {
			t.Errorf("result is %+v, want an error result with error evidence", result)
		}
		if result.Error.Side != verify.SideAfter || result.Error.Message == "" {
			t.Errorf("error evidence is %+v", result.Error)
		}
		if bundle.Coverage.Verification.Gate != verify.GateUnverified {
			t.Errorf("verification coverage is %+v", bundle.Coverage.Verification)
		}
	})
}

// TestBundleDynamicPathAndDiagnosticRedaction checks that the default bundle
// removes paths and proposal diagnostics that can quote input, fixture or
// source content, while keeping their kinds, codes and counts.
func TestBundleDynamicPathAndDiagnosticRedaction(t *testing.T) {
	t.Run("wildcardTracePath", func(t *testing.T) {
		source := []byte(`[{"operation":"shift","spec":{"*":"out.&"}}]`)
		input := []byte(`{"dynamic-key-sentinel-24680":1}`)
		data, bundle := buildAndEncode(t, Input{Source: source, Input: input})
		if bytes.Contains(data, []byte("dynamic-key-sentinel-24680")) {
			t.Error("default bundle leaks the wildcard input key")
		}
		traceReport := bundle.Reports.Trace.Report
		if traceReport == nil || len(traceReport.Steps) == 0 || len(traceReport.Steps[0].Changes) == 0 {
			t.Fatalf("trace report is %+v, want changes", traceReport)
		}
		for index, change := range traceReport.Steps[0].Changes {
			if change.Path != "" || change.Kind == "" {
				t.Errorf("change %d is %+v, want empty path and a kind", index, change)
			}
		}
		payloadData, payloadBundle := buildAndEncode(t, Input{Source: source, Input: input, IncludePayloads: true})
		if !bytes.Contains(payloadData, []byte("dynamic-key-sentinel-24680")) {
			t.Error("payload bundle omits the wildcard input key")
		}
		found := false
		for _, change := range payloadBundle.Reports.Trace.Report.Steps[0].Changes {
			if strings.Contains(change.Path, "dynamic-key-sentinel-24680") {
				found = true
			}
		}
		if !found {
			t.Errorf("payload changes are %+v, want the input key in a change path", payloadBundle.Reports.Trace.Report.Steps[0].Changes)
		}
	})

	t.Run("unmatchedInputPath", func(t *testing.T) {
		source := []byte(shiftSpec)
		input := []byte(`{"a":1,"unmatched-key-sentinel-13579":2}`)
		data, bundle := buildAndEncode(t, Input{Source: source, Input: input})
		if bytes.Contains(data, []byte("unmatched-key-sentinel-13579")) {
			t.Error("default bundle leaks the unmatched input key")
		}
		traceReport := bundle.Reports.Trace.Report
		if traceReport == nil || len(traceReport.Coverage.UnmatchedInput) != 1 || traceReport.Coverage.UnmatchedInput[0] != "" {
			t.Fatalf("trace report is %+v, want one empty unmatched input path", traceReport)
		}
		coverage := bundle.Coverage.Trace
		if coverage.UnmatchedInput != UnmatchedMeasured || len(coverage.UnmatchedPaths) != 1 || coverage.UnmatchedPaths[0] != "" {
			t.Errorf("trace coverage is %+v, want measured with one empty unmatched path", coverage)
		}
		payloadData, payloadBundle := buildAndEncode(t, Input{Source: source, Input: input, IncludePayloads: true})
		if !bytes.Contains(payloadData, []byte("unmatched-key-sentinel-13579")) {
			t.Error("payload bundle omits the unmatched input key")
		}
		if paths := payloadBundle.Coverage.Trace.UnmatchedPaths; len(paths) != 1 || !strings.Contains(paths[0], "unmatched-key-sentinel-13579") {
			t.Errorf("payload unmatchedPaths are %q, want the input key path", paths)
		}
	})

	t.Run("verificationDifferencePath", func(t *testing.T) {
		before := []byte(`[{"operation":"shift","spec":{"*":"&"}}]`)
		after := []byte(`[{"operation":"shift","spec":{"*":"after.&"}}]`)
		fixtures := []verify.Fixture{testFixture(t, "one", `{"diff-key-sentinel-97531":1}`)}
		data, bundle := buildAndEncode(t, Input{Source: before, Before: before, After: after, Fixtures: fixtures})
		if bytes.Contains(data, []byte("diff-key-sentinel-97531")) {
			t.Error("default bundle leaks the fixture difference key")
		}
		result := bundle.Reports.Verification.Report.Results[0]
		if result.Status != verify.StatusDifferent || len(result.Differences) == 0 {
			t.Fatalf("result is %+v, want differences", result)
		}
		for index, difference := range result.Differences {
			if difference.Path != "" || difference.Kind == "" {
				t.Errorf("difference %d is %+v, want empty path and a kind", index, difference)
			}
		}
		payloadData, payloadBundle := buildAndEncode(t, Input{Source: before, Before: before, After: after, Fixtures: fixtures, IncludePayloads: true})
		if !bytes.Contains(payloadData, []byte("diff-key-sentinel-97531")) {
			t.Error("payload bundle omits the fixture difference key")
		}
		found := false
		for _, difference := range payloadBundle.Reports.Verification.Report.Results[0].Differences {
			if strings.Contains(difference.Path, "diff-key-sentinel-97531") {
				found = true
			}
		}
		if !found {
			t.Errorf("payload differences are %+v, want the fixture key in a path", payloadBundle.Reports.Verification.Report.Results[0].Differences)
		}
	})

	t.Run("lintDiagnosticPaths", func(t *testing.T) {
		long := strings.Repeat("x", 300)
		source := []byte(`[
			{"operation":"shift","spec":{"#(lint-path-sentinel)":{"k":"` + long + `"},"other":{"k":"` + long + `"}}},
			{"operation":"modify-overwrite-beta","spec":{"#(lint-path-sentinel)":"=toStrin(@(1,a))"}}
		]`)
		data, bundle := buildAndEncode(t, Input{Source: source})
		if bytes.Contains(data, []byte("lint-path-sentinel")) {
			t.Error("default bundle leaks a source key through lint diagnostic paths")
		}
		if bytes.Contains(data, []byte("toStrin")) {
			t.Error("default bundle leaks a source expression through lint diagnostics")
		}
		report := bundle.Reports.Lint.Report
		if report == nil {
			t.Fatal("lint report is missing")
		}
		var suggestion *lint.Suggestion
		for index, finding := range report.Findings {
			if finding.Path != "" {
				t.Errorf("finding %d path is %q while payloads are excluded", index, finding.Path)
			}
			for relatedIndex, related := range finding.Related {
				if related.Path != "" {
					t.Errorf("finding %d related %d path is %q while payloads are excluded", index, relatedIndex, related.Path)
				}
			}
			for suggestionIndex := range finding.Suggestions {
				item := &finding.Suggestions[suggestionIndex]
				if item.Path != "" {
					t.Errorf("finding %d suggestion %d path is %q while payloads are excluded", index, suggestionIndex, item.Path)
				}
				if item.Kind == lint.SuggestionReplaceFunction {
					suggestion = item
				}
			}
		}
		if suggestion == nil {
			t.Fatalf("findings are %+v, want a replace-function suggestion", report.Findings)
		}
		if suggestion.Value != nil || suggestion.Expected != nil {
			t.Errorf("suggestion carries values %v / %v while payloads are excluded", suggestion.Value, suggestion.Expected)
		}
		if suggestion.Message != "replace the function name, keeping the arguments and the rest of the expression" {
			t.Errorf("suggestion message is %q, want the redacted wording", suggestion.Message)
		}
		if len(report.Duplicates) != 1 {
			t.Fatalf("duplicates are %+v, want one group", report.Duplicates)
		}
		duplicate := report.Duplicates[0]
		if duplicate.Kind == "" || duplicate.Hash == "" || duplicate.Size == 0 {
			t.Errorf("duplicate evidence is %+v, want kind, hash and size", duplicate)
		}
		if len(duplicate.Paths) != 2 {
			t.Errorf("duplicate paths are %+v, want two entries", duplicate.Paths)
		}
		for index, path := range duplicate.Paths {
			if path.Path != "" {
				t.Errorf("duplicate path %d is %q while payloads are excluded", index, path.Path)
			}
		}
		if len(report.Largest) == 0 {
			t.Fatal("lint report has no largest entries")
		}
		for index, entry := range report.Largest {
			if entry.Path != "" || entry.Bytes == 0 {
				t.Errorf("largest %d is %+v, want empty path and a byte count", index, entry)
			}
		}

		payloadData, payloadBundle := buildAndEncode(t, Input{Source: source, IncludePayloads: true})
		if !bytes.Contains(payloadData, []byte("lint-path-sentinel")) {
			t.Error("payload bundle omits the source key")
		}
		if !bytes.Contains(payloadData, []byte("toStrin")) {
			t.Error("payload bundle omits the unknown function name")
		}
		payloadReport := payloadBundle.Reports.Lint.Report
		if payloadReport == nil {
			t.Fatal("payload lint report is missing")
		}
		foundFindingPath := false
		foundSuggestionPath := false
		for _, finding := range payloadReport.Findings {
			if strings.Contains(finding.Path, "lint-path-sentinel") {
				foundFindingPath = true
			}
			for _, item := range finding.Suggestions {
				if strings.Contains(item.Path, "lint-path-sentinel") && item.Value != nil && item.Expected != nil {
					foundSuggestionPath = true
				}
			}
		}
		if !foundFindingPath {
			t.Errorf("payload findings are %+v, want the source key in a diagnostic path", payloadReport.Findings)
		}
		if !foundSuggestionPath {
			t.Errorf("payload findings are %+v, want the source key and values in a suggestion", payloadReport.Findings)
		}
		if len(payloadReport.Duplicates) != len(report.Duplicates) {
			t.Fatalf("payload duplicates are %+v, want the same groups", payloadReport.Duplicates)
		}
		payloadDuplicate := payloadReport.Duplicates[0]
		if payloadDuplicate.Kind != duplicate.Kind || payloadDuplicate.Hash != duplicate.Hash || payloadDuplicate.Size != duplicate.Size {
			t.Errorf("payload duplicate evidence %+v does not match %+v", payloadDuplicate, duplicate)
		}
		foundDuplicatePath := false
		for _, path := range payloadDuplicate.Paths {
			if strings.Contains(path.Path, "lint-path-sentinel") {
				foundDuplicatePath = true
			}
		}
		if !foundDuplicatePath {
			t.Errorf("payload duplicate paths are %+v, want the source key", payloadDuplicate.Paths)
		}
		if len(payloadReport.Largest) != len(report.Largest) {
			t.Fatalf("payload largest entries are %+v, want the same count", payloadReport.Largest)
		}
		foundLargestPath := false
		for index, entry := range payloadReport.Largest {
			if entry.Path == "" {
				t.Errorf("payload largest %d carries no path", index)
			}
			if strings.Contains(entry.Path, "lint-path-sentinel") {
				foundLargestPath = true
			}
			if entry.Bytes != report.Largest[index].Bytes {
				t.Errorf("payload largest %d bytes are %d, want %d", index, entry.Bytes, report.Largest[index].Bytes)
			}
		}
		if !foundLargestPath {
			t.Errorf("payload largest entries are %+v, want the source key in a path", payloadReport.Largest)
		}
	})

	t.Run("lintRelatedPath", func(t *testing.T) {
		source := []byte(`{"#(lint-path-sentinel)":{"ruleSetId":"rules","version":"v1"},"later":{"ruleSetId":"rules","version":"v1"}}`)
		data, bundle := buildAndEncode(t, Input{Source: source})
		if bytes.Contains(data, []byte("lint-path-sentinel")) {
			t.Error("default bundle leaks a source key through a related path")
		}
		report := bundle.Reports.Lint.Report
		if report == nil || len(report.Findings) == 0 {
			t.Fatalf("lint report is %+v, want a duplicate-rule-set finding", report)
		}
		finding := report.Findings[0]
		if finding.Code != lint.CodeDuplicateRuleSet || finding.Message != "duplicate ruleSetId and version" {
			t.Errorf("finding is %+v, want a redacted duplicate-rule-set finding", finding)
		}
		if finding.Path != "" || len(finding.Related) != 1 || finding.Related[0].Path != "" {
			t.Errorf("finding is %+v, want empty finding and related paths", finding)
		}
		payloadData, payloadBundle := buildAndEncode(t, Input{Source: source, IncludePayloads: true})
		if !bytes.Contains(payloadData, []byte("lint-path-sentinel")) {
			t.Error("payload bundle omits the source key")
		}
		payloadFinding := payloadBundle.Reports.Lint.Report.Findings[0]
		if payloadFinding.Path != "$.later" || len(payloadFinding.Related) != 1 || !strings.Contains(payloadFinding.Related[0].Path, "lint-path-sentinel") {
			t.Errorf("payload finding is %+v, want the finding and related paths", payloadFinding)
		}
	})

	t.Run("liftRejectionPath", func(t *testing.T) {
		source := []byte(`[{"operation":"shift","spec":{"#(PRIVATE_8642)":"b"}}]`)
		fixtures := []verify.Fixture{testFixture(t, "one", `{"a":1}`)}
		data, bundle := buildAndEncode(t, Input{Source: source, Fixtures: fixtures, Lift: true})
		if bytes.Contains(data, []byte("PRIVATE_8642")) {
			t.Error("default bundle leaks a spec key through a lift rejection path")
		}
		report := bundle.Reports.Lift.Report
		if report == nil || report.Liftable || len(report.Rejections) == 0 {
			t.Fatalf("lift report is %+v, want a non-liftable proposal with rejections", report)
		}
		unsupported := 0
		for index, rejection := range report.Rejections {
			if rejection.Path != "" {
				t.Errorf("rejection %d path is %q while payloads are excluded", index, rejection.Path)
			}
			if rejection.Code == lift.CodeUnsupportedPath {
				unsupported++
				if rejection.Reason != "path syntax is not supported by mapping tables" {
					t.Errorf("rejection %d reason is %q, want the fixed wording", index, rejection.Reason)
				}
			}
		}
		if unsupported == 0 {
			t.Errorf("rejections are %+v, want an unsupported-path rejection", report.Rejections)
		}
		stepRejections := 0
		for _, step := range report.Steps {
			for _, rejection := range step.Rejections {
				stepRejections++
				if rejection.Path != "" {
					t.Errorf("step rejection is %+v, want an empty path", rejection)
				}
			}
		}
		if stepRejections == 0 {
			t.Error("lift report carries no step rejections")
		}
		payloadData, payloadBundle := buildAndEncode(t, Input{Source: source, Fixtures: fixtures, Lift: true, IncludePayloads: true})
		if !bytes.Contains(payloadData, []byte("PRIVATE_8642")) {
			t.Error("payload bundle omits the spec key")
		}
		payloadRejections := payloadBundle.Reports.Lift.Report.Rejections
		if len(payloadRejections) != len(report.Rejections) {
			t.Fatalf("payload rejections are %+v, want the same count", payloadRejections)
		}
		foundPath := false
		for _, rejection := range payloadRejections {
			if rejection.Code == lift.CodeUnsupportedPath {
				if !strings.Contains(rejection.Path, "PRIVATE_8642") {
					t.Errorf("payload rejection is %+v, want the spec key in the path", rejection)
				}
				foundPath = true
			}
		}
		if !foundPath {
			t.Errorf("payload rejections are %+v, want an unsupported-path rejection with a path", payloadRejections)
		}
	})

	t.Run("optimizePassLocation", func(t *testing.T) {
		source := []byte(`[{"operation":"shift","spec":{"optimize-location-sentinel-86420":{"\\U\\S":{"#(X)":"b"},"*":{"@(1)":"b"}}}}]`)
		fixtures := []verify.Fixture{testFixture(t, "one", `{"a":1}`)}
		data, bundle := buildAndEncode(t, Input{Source: source, Fixtures: fixtures, Optimize: true})
		if bytes.Contains(data, []byte("optimize-location-sentinel-86420")) {
			t.Error("default bundle leaks a source key through a pass location")
		}
		report := bundle.Reports.Optimize.Report
		if report == nil || len(report.Passes) == 0 {
			t.Fatalf("optimize report is %+v, want passes", report)
		}
		located := 0
		for index, pass := range report.Passes {
			if pass.Location != "" {
				t.Errorf("pass %d location is %q while payloads are excluded", index, pass.Location)
			}
			if pass.Name == "lookup-shape-dedupe" && pass.Status == optimize.PassCandidate {
				located++
				if pass.Reason != redactedOptimizePassReason {
					t.Errorf("pass %d reason is %q, want %q", index, pass.Reason, redactedOptimizePassReason)
				}
			}
		}
		if located == 0 {
			t.Errorf("passes are %+v, want a lookup-shape-dedupe candidate pass", report.Passes)
		}
		payloadData, payloadBundle := buildAndEncode(t, Input{Source: source, Fixtures: fixtures, Optimize: true, IncludePayloads: true})
		if !bytes.Contains(payloadData, []byte("optimize-location-sentinel-86420")) {
			t.Error("payload bundle omits the optimize source key")
		}
		if len(payloadBundle.Reports.Optimize.Report.Passes) != len(report.Passes) {
			t.Fatalf("payload passes are %+v, want the same count", payloadBundle.Reports.Optimize.Report.Passes)
		}
		foundLocation := false
		for _, pass := range payloadBundle.Reports.Optimize.Report.Passes {
			if pass.Location == "" {
				t.Errorf("payload pass %+v carries no location", pass)
			}
			if strings.Contains(pass.Location, "optimize-location-sentinel-86420") {
				foundLocation = true
			}
		}
		if !foundLocation {
			t.Errorf("payload passes are %+v, want the source key in a pass location", payloadBundle.Reports.Optimize.Report.Passes)
		}
	})

	t.Run("liftRejectionReason", func(t *testing.T) {
		source := []byte(`[
			{"operation":"shift","spec":{"a":"b"}},
			{"operation":"modify-overwrite-beta","spec":{"b?":"=1liftExpressionSentinel"}}
		]`)
		fixtures := []verify.Fixture{testFixture(t, "one", `{"a":1}`)}
		data, bundle := buildAndEncode(t, Input{Source: source, Fixtures: fixtures, Lift: true})
		if bytes.Contains(data, []byte("liftExpressionSentinel")) {
			t.Error("default bundle leaks the rejected modify expression")
		}
		report := bundle.Reports.Lift.Report
		if report == nil || report.Liftable || len(report.Rejections) == 0 {
			t.Fatalf("lift report is %+v, want a non-liftable proposal with rejections", report)
		}
		wantReason := "modify expression is not liftable"
		for index, rejection := range report.Rejections {
			if rejection.Code != lift.CodeUnsupportedExpression || rejection.Reason != wantReason || rejection.Path != "" {
				t.Errorf("rejection %d is %+v, want code %q, reason %q and an empty path", index, rejection, lift.CodeUnsupportedExpression, wantReason)
			}
		}
		stepRejections := 0
		for _, step := range report.Steps {
			for _, rejection := range step.Rejections {
				stepRejections++
				if rejection.Reason != wantReason || rejection.Path != "" {
					t.Errorf("step rejection is %+v, want reason %q and an empty path", rejection, wantReason)
				}
			}
		}
		if stepRejections == 0 {
			t.Error("lift report carries no step rejections")
		}
		payloadData, payloadBundle := buildAndEncode(t, Input{Source: source, Fixtures: fixtures, Lift: true, IncludePayloads: true})
		if !bytes.Contains(payloadData, []byte("liftExpressionSentinel")) {
			t.Error("payload bundle omits the rejected modify expression")
		}
		if report := payloadBundle.Reports.Lift.Report; report == nil || len(report.Rejections) == 0 || !strings.Contains(report.Rejections[0].Reason, "liftExpressionSentinel") || report.Rejections[0].Path == "" {
			t.Errorf("payload lift report is %+v, want the expression in the rejection reason and a path", report)
		}
	})

	t.Run("optimizePassReason", func(t *testing.T) {
		source := []byte(`[
			{"operation":"default","spec":{"optimize-reason-sentinel-86420":1}},
			{"operation":"default","spec":{"optimize-reason-sentinel-86420":2}}
		]`)
		fixtures := []verify.Fixture{testFixture(t, "one", `{}`)}
		data, bundle := buildAndEncode(t, Input{Source: source, Fixtures: fixtures, Optimize: true})
		if bytes.Contains(data, []byte("optimize-reason-sentinel-86420")) {
			t.Error("default bundle leaks the optimize source key")
		}
		report := bundle.Reports.Optimize.Report
		if report == nil || len(report.Passes) == 0 {
			t.Fatalf("optimize report is %+v, want passes", report)
		}
		reasoned := 0
		for index, pass := range report.Passes {
			if pass.Location != "" {
				t.Errorf("pass %d location is %q while payloads are excluded", index, pass.Location)
			}
			if pass.Reason == "" {
				continue
			}
			reasoned++
			if pass.Reason != redactedOptimizePassReason {
				t.Errorf("pass %d reason is %q, want %q", index, pass.Reason, redactedOptimizePassReason)
			}
		}
		if reasoned == 0 {
			t.Error("optimize report carries no pass reasons")
		}
		payloadData, payloadBundle := buildAndEncode(t, Input{Source: source, Fixtures: fixtures, Optimize: true, IncludePayloads: true})
		if !bytes.Contains(payloadData, []byte("optimize-reason-sentinel-86420")) {
			t.Error("payload bundle omits the optimize source key")
		}
		found := false
		for _, pass := range payloadBundle.Reports.Optimize.Report.Passes {
			if pass.Location == "" {
				t.Errorf("payload pass %+v carries no location", pass)
			}
			if strings.Contains(pass.Reason, "optimize-reason-sentinel-86420") {
				found = true
			}
		}
		if !found {
			t.Errorf("payload passes are %+v, want a reason quoting the source key", payloadBundle.Reports.Optimize.Report.Passes)
		}
	})
}

func TestBundleProposals(t *testing.T) {
	t.Run("optimizeWithCandidate", func(t *testing.T) {
		source := []byte(`[{"operation":"remove","spec":{}},{"operation":"shift","spec":{"a":"b"}}]`)
		data, bundle := buildAndEncode(t, Input{
			Source:   source,
			Fixtures: []verify.Fixture{testFixture(t, "one", `{"a": 1}`), testFixture(t, "two", `{}`)},
			Optimize: true,
		})
		root := decodeTree(t, data)
		optimizeReport := objectMember(t, objectMember(t, objectMember(t, root, "reports"), "optimize"), "report")
		if _, present := optimizeReport.Get("candidate"); present {
			t.Error("default bundle embeds an optimize candidate without payload consent")
		}
		report := bundle.Reports.Optimize.Report
		if report.Candidate != nil {
			t.Errorf("optimize candidate is %v, want omitted while payloads are excluded", report.Candidate)
		}
		applied := false
		for _, pass := range report.Passes {
			if pass.Status == optimize.PassApplied {
				applied = true
			}
		}
		if !applied {
			t.Errorf("passes are %+v, want an applied rewrite", report.Passes)
		}
		if report.Before.Steps != 2 || report.After.Steps != 1 {
			t.Errorf("optimize stats are %+v -> %+v", report.Before, report.After)
		}
		verification := bundle.Reports.Verification.Report
		if verification.Gate != verify.GateVerified || verification.Fixtures != 2 {
			t.Errorf("verification report is %+v", verification)
		}
		if verification.BeforeHash != bundle.Source.Hash || verification.AfterHash == bundle.Source.Hash {
			t.Errorf("verification hashes are before=%s after=%s, want the source hash and a distinct candidate hash", verification.BeforeHash, verification.AfterHash)
		}
		if verification.Results[0].Name != "fixture-001" || verification.Results[1].Name != "fixture-002" {
			t.Errorf("results are %+v", verification.Results)
		}
		if bundle.Comparison != nil {
			t.Errorf("comparison is %+v, want absent", bundle.Comparison)
		}
	})

	t.Run("optimizeWithPayloads", func(t *testing.T) {
		source := []byte(`[{"operation":"remove","spec":{}},{"operation":"shift","spec":{"a":"b"}}]`)
		data, bundle := buildAndEncode(t, Input{
			Source:          source,
			Fixtures:        []verify.Fixture{testFixture(t, "one", `{"a": 1}`), testFixture(t, "two", `{}`)},
			Optimize:        true,
			IncludePayloads: true,
		})
		root := decodeTree(t, data)
		optimizeReport := objectMember(t, objectMember(t, objectMember(t, root, "reports"), "optimize"), "report")
		candidateValue, present := optimizeReport.Get("candidate")
		if !present {
			t.Fatal("payload-included optimize report has no candidate")
		}
		candidate, ok := candidateValue.(*golt.Array)
		if !ok || candidate.Len() != 1 {
			t.Fatalf("candidate is %T, want a one-step spec array", candidateValue)
		}
		candidateHash, err := golt.CanonicalHash(candidate)
		if err != nil {
			t.Fatalf("hashing candidate: %v", err)
		}
		if bundle.Reports.Optimize.Report.Candidate == nil {
			t.Error("decoded optimize report has no candidate")
		}
		verification := bundle.Reports.Verification.Report
		if verification.Gate != verify.GateVerified || verification.BeforeHash != bundle.Source.Hash || verification.AfterHash != candidateHash {
			t.Errorf("verification report is %+v, want verified candidate hash %s", verification, candidateHash)
		}
	})

	t.Run("optimizeWithoutCandidate", func(t *testing.T) {
		data, bundle := buildAndEncode(t, Input{
			Source:   []byte(shiftSpec),
			Fixtures: []verify.Fixture{testFixture(t, "one", `{"a": 1}`)},
			Optimize: true,
		})
		root := decodeTree(t, data)
		optimizeReport := objectMember(t, objectMember(t, objectMember(t, root, "reports"), "optimize"), "report")
		if _, present := optimizeReport.Get("candidate"); present {
			t.Error("optimize report carries a candidate without an applied rewrite")
		}
		report := bundle.Reports.Verification.Report
		if report.Gate != verify.GateVerified || report.BeforeHash != bundle.Source.Hash || report.AfterHash != bundle.Source.Hash {
			t.Errorf("verification report is %+v, want verified source on both sides", report)
		}
	})

	t.Run("liftLiftable", func(t *testing.T) {
		data, bundle := buildAndEncode(t, Input{
			Source:   []byte(shiftSpec),
			Fixtures: []verify.Fixture{testFixture(t, "one", `{"a": 1}`)},
			Lift:     true,
		})
		root := decodeTree(t, data)
		liftReport := objectMember(t, objectMember(t, objectMember(t, root, "reports"), "lift"), "report")
		if _, present := liftReport.Get("candidate"); present {
			t.Error("default bundle embeds a lift candidate without payload consent")
		}
		if _, present := liftReport.Get("rejections"); present {
			t.Error("liftable proposal carries rejections")
		}
		if _, present := liftReport.Get("adoptionBlock"); present {
			t.Error("plain liftable proposal carries an adoptionBlock")
		}
		report := bundle.Reports.Lift.Report
		if !report.Liftable || report.Candidate != nil {
			t.Errorf("lift report is %+v, want liftable without candidate", report)
		}
		verification := bundle.Reports.Verification.Report
		if verification.Gate != verify.GateVerified || verification.BeforeHash != bundle.Source.Hash || verification.AfterHash == bundle.Source.Hash {
			t.Errorf("verification report is %+v, want verified against a distinct candidate hash", verification)
		}
		if bundle.Coverage.Verification.Gate != verify.GateVerified || *bundle.Coverage.Verification.Fixtures != 1 {
			t.Errorf("verification coverage is %+v", bundle.Coverage.Verification)
		}
	})

	t.Run("liftLiftableWithPayloads", func(t *testing.T) {
		data, bundle := buildAndEncode(t, Input{
			Source:          []byte(shiftSpec),
			Fixtures:        []verify.Fixture{testFixture(t, "one", `{"a": 1}`)},
			Lift:            true,
			IncludePayloads: true,
		})
		root := decodeTree(t, data)
		liftReport := objectMember(t, objectMember(t, objectMember(t, root, "reports"), "lift"), "report")
		candidateValue, present := liftReport.Get("candidate")
		if !present {
			t.Fatal("payload-included liftable proposal has no candidate")
		}
		candidate, ok := candidateValue.(*golt.Object)
		if !ok {
			t.Fatalf("candidate is %T, want a mapping table object", candidateValue)
		}
		candidateHash, err := golt.CanonicalHash(candidate)
		if err != nil {
			t.Fatalf("hashing candidate: %v", err)
		}
		if bundle.Reports.Lift.Report.Candidate == nil {
			t.Error("decoded lift report has no candidate")
		}
		verification := bundle.Reports.Verification.Report
		if verification.Gate != verify.GateVerified || verification.BeforeHash != bundle.Source.Hash || verification.AfterHash != candidateHash {
			t.Errorf("verification report is %+v, want verified candidate hash %s", verification, candidateHash)
		}
	})

	t.Run("liftAdoptionBlock", func(t *testing.T) {
		source := []byte(`[{"operation":"shift","spec":{"status":{"Issued":{"#NEW":"action"}}}}]`)
		data, bundle := buildAndEncode(t, Input{
			Source:   source,
			Fixtures: []verify.Fixture{testFixture(t, "matched", `{"status":"Issued"}`)},
			Lift:     true,
		})
		root := decodeTree(t, data)
		liftReport := objectMember(t, objectMember(t, objectMember(t, root, "reports"), "lift"), "report")
		if _, present := liftReport.Get("candidate"); present {
			t.Error("default bundle embeds a lift candidate without payload consent")
		}
		report := bundle.Reports.Lift.Report
		if !report.Liftable || report.Candidate != nil {
			t.Fatalf("lift report is %+v, want liftable without candidate", report)
		}
		if report.AdoptionBlock == nil {
			t.Fatal("lift report has no adoptionBlock")
		}
		if report.AdoptionBlock.Code != "placeholder-container-seeding" || report.AdoptionBlock.Reason == "" {
			t.Errorf("adoptionBlock is %+v", report.AdoptionBlock)
		}
		verification := bundle.Reports.Verification.Report
		if verification.Gate != verify.GateVerified || verification.AfterHash == bundle.Source.Hash {
			t.Errorf("verification report is %+v, want verified against a distinct candidate hash", verification)
		}
	})

	t.Run("liftAdoptionBlockWithPayloads", func(t *testing.T) {
		source := []byte(`[{"operation":"shift","spec":{"status":{"Issued":{"#NEW":"action"}}}}]`)
		_, bundle := buildAndEncode(t, Input{
			Source:          source,
			Fixtures:        []verify.Fixture{testFixture(t, "matched", `{"status":"Issued"}`)},
			Lift:            true,
			IncludePayloads: true,
		})
		report := bundle.Reports.Lift.Report
		if !report.Liftable || report.Candidate == nil || report.AdoptionBlock == nil {
			t.Fatalf("lift report is %+v, want liftable with candidate and adoptionBlock", report)
		}
		if report.AdoptionBlock.Code != "placeholder-container-seeding" {
			t.Errorf("adoptionBlock is %+v", report.AdoptionBlock)
		}
	})

	t.Run("liftNotLiftable", func(t *testing.T) {
		source := []byte(`[{"operation":"shift","spec":{"a":"b"}},{"operation":"remove","spec":{"b":""}}]`)
		data, bundle := buildAndEncode(t, Input{
			Source:   source,
			Fixtures: []verify.Fixture{testFixture(t, "one", `{"a": 1}`)},
			Lift:     true,
		})
		if bundle.Reports.Lift.Report.Liftable {
			t.Error("proposal is unexpectedly liftable")
		}
		if len(bundle.Reports.Lift.Report.Rejections) == 0 {
			t.Error("non-liftable proposal carries no rejections")
		}
		if bundle.Reports.Lift.Report.Candidate != nil {
			t.Errorf("non-liftable proposal carries a candidate: %v", bundle.Reports.Lift.Report.Candidate)
		}
		root := decodeTree(t, data)
		liftReport := objectMember(t, objectMember(t, objectMember(t, root, "reports"), "lift"), "report")
		if _, present := liftReport.Get("candidate"); present {
			t.Error("non-liftable lift report carries a candidate member")
		}
		report := bundle.Reports.Verification.Report
		if report.Gate != verify.GateUnverified || report.Fixtures != 0 || len(report.Results) != 0 {
			t.Errorf("verification report is %+v, want unverified with no fixtures", report)
		}
		if report.BeforeHash != bundle.Source.Hash || report.AfterHash != bundle.Source.Hash {
			t.Errorf("verification hashes are %s / %s, want the source hash on both sides", report.BeforeHash, report.AfterHash)
		}
		if bundle.Fixtures.Count != 1 {
			t.Errorf("fixtures block is %+v, want the supplied fixture recorded", bundle.Fixtures)
		}
		if bundle.Coverage.Verification.Gate != verify.GateUnverified || *bundle.Coverage.Verification.Fixtures != 0 {
			t.Errorf("verification coverage is %+v", bundle.Coverage.Verification)
		}
	})
}

func TestBuildErrors(t *testing.T) {
	oneFixture := []verify.Fixture{testFixture(t, "one", `{"a": 1}`)}
	tableSource := []byte(`{"rules": [{"from": "a", "to": "b"}]}`)
	tests := []struct {
		name  string
		input Input
		code  string
	}{
		{"optimize and lift", Input{Source: []byte(shiftSpec), Fixtures: oneFixture, Optimize: true, Lift: true}, errorreport.CodeUsage},
		{"optimize with before", Input{Source: []byte(shiftSpec), Before: []byte(shiftSpec), After: []byte(shiftSpec), Fixtures: oneFixture, Optimize: true}, errorreport.CodeUsage},
		{"lift with after", Input{Source: []byte(shiftSpec), Before: []byte(shiftSpec), After: []byte(shiftSpec), Fixtures: oneFixture, Lift: true}, errorreport.CodeUsage},
		{"before without after", Input{Source: []byte(shiftSpec), Before: []byte(shiftSpec), Fixtures: oneFixture}, errorreport.CodeUsage},
		{"after without before", Input{Source: []byte(shiftSpec), After: []byte(shiftSpec), Fixtures: oneFixture}, errorreport.CodeUsage},
		{"before after without fixtures", Input{Source: []byte(shiftSpec), Before: []byte(shiftSpec), After: []byte(shiftSpec)}, errorreport.CodeUsage},
		{"optimize without fixtures", Input{Source: []byte(shiftSpec), Optimize: true}, errorreport.CodeUsage},
		{"lift without fixtures", Input{Source: []byte(shiftSpec), Lift: true}, errorreport.CodeUsage},
		{"fixtures without verification", Input{Source: []byte(shiftSpec), Fixtures: oneFixture}, errorreport.CodeUsage},
		{"optimize table source", Input{Source: tableSource, Fixtures: oneFixture, Optimize: true}, errorreport.CodeUsage},
		{"lift table source", Input{Source: tableSource, Fixtures: oneFixture, Lift: true}, errorreport.CodeUsage},
		{"source names without source name", Input{Source: []byte(shiftSpec), IncludeSourceNames: true}, errorreport.CodeUsage},
		{"source names without before name", Input{Source: []byte(shiftSpec), SourceName: "source.json", Before: []byte(shiftSpec), After: []byte(shiftSpec), BeforeName: "", Fixtures: oneFixture, IncludeSourceNames: true}, errorreport.CodeUsage},
		{"malformed source", Input{Source: []byte(`[`)}, errorreport.CodeDecode},
		{"malformed before", Input{Source: []byte(shiftSpec), Before: []byte(`{`), After: []byte(shiftSpec), Fixtures: oneFixture}, errorreport.CodeDecode},
		{"malformed input", Input{Source: []byte(shiftSpec), Input: []byte(`{`)}, errorreport.CodeDecode},
		{"scalar source", Input{Source: []byte(`"spec"`)}, errorreport.CodeInvalidSpec},
		{"scalar after", Input{Source: []byte(shiftSpec), Before: []byte(shiftSpec), After: []byte(`"after"`), Fixtures: oneFixture}, errorreport.CodeInvalidSpec},
		{"duplicate fixture names", Input{Source: []byte(shiftSpec), Before: []byte(shiftSpec), After: []byte(shiftSpec), Fixtures: []verify.Fixture{testFixture(t, "one", `{"a": 1}`), testFixture(t, "one", `{"a": 2}`)}}, mapping.CodeInvalidFixture},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := Build(test.input)
			if err == nil {
				t.Fatal("Build succeeded, want an error")
			}
			structured, ok := mapping.AsError(err)
			if !ok {
				t.Fatalf("error %v is not a mapping error", err)
			}
			if structured.Code != test.code {
				t.Errorf("error code is %q, want %q: %s", structured.Code, test.code, structured.Message)
			}
		})
	}
}

func TestValidateRejectsTampering(t *testing.T) {
	defaultBundle, _ := buildAndEncode(t, Input{
		Source:   []byte(shiftSpec),
		Input:    []byte(`{"a": 1, "extra": 2}`),
		Before:   []byte(shiftSpec),
		After:    []byte(`[{"spec":{"a":"b"},"operation":"shift"}]`),
		Fixtures: []verify.Fixture{testFixture(t, "one", `{"a": 1}`)},
	})
	payloadBundle, _ := buildAndEncode(t, Input{
		Source:          []byte(shiftSpec),
		Before:          []byte(shiftSpec),
		After:           []byte(shiftSpec),
		Fixtures:        []verify.Fixture{testFixture(t, "one", `{"a": 1}`)},
		IncludePayloads: true,
	})
	payloadTraceBundle, _ := buildAndEncode(t, Input{
		Source:          []byte(shiftSpec),
		Input:           []byte(`{"a": 1}`),
		IncludePayloads: true,
	})
	errorBundle, _ := buildAndEncode(t, Input{
		Source:   []byte(shiftSpec),
		Before:   []byte(shiftSpec),
		After:    []byte(`[{"operation":"default","spec":{"a":1}}]`),
		Fixtures: []verify.Fixture{testFixture(t, "one", `[1, 2]`)},
	})
	twoFixturesBundle, _ := buildAndEncode(t, Input{
		Source:              []byte(shiftSpec),
		Before:              []byte(shiftSpec),
		After:               []byte(shiftSpec),
		Fixtures:            []verify.Fixture{testFixture(t, "beta", `{"a": 2}`), testFixture(t, "alpha", `{"a": 1}`)},
		IncludeFixtureNames: true,
	})
	mismatchBundle, _ := buildAndEncode(t, Input{
		Source:   []byte(shiftSpec),
		Before:   []byte(shiftSpec),
		After:    []byte(`[{"operation":"shift","spec":{"a":"c"}}]`),
		Fixtures: []verify.Fixture{testFixture(t, "one", `{"a": 1}`)},
	})
	payloadMismatchBundle, _ := buildAndEncode(t, Input{
		Source:          []byte(shiftSpec),
		Before:          []byte(shiftSpec),
		After:           []byte(`[{"operation":"shift","spec":{"a":"c"}}]`),
		Fixtures:        []verify.Fixture{testFixture(t, "one", `{"a": 1}`)},
		IncludePayloads: true,
	})
	optimizeSource := []byte(`[{"operation":"remove","spec":{}},{"operation":"shift","spec":{"a":"b"}}]`)
	optimizeBundle, _ := buildAndEncode(t, Input{
		Source:   optimizeSource,
		Fixtures: []verify.Fixture{testFixture(t, "one", `{"a": 1}`), testFixture(t, "two", `{}`)},
		Optimize: true,
	})
	payloadOptimizeBundle, _ := buildAndEncode(t, Input{
		Source:          optimizeSource,
		Fixtures:        []verify.Fixture{testFixture(t, "one", `{"a": 1}`), testFixture(t, "two", `{}`)},
		Optimize:        true,
		IncludePayloads: true,
	})
	payloadOptimizeWithoutCandidateBundle, _ := buildAndEncode(t, Input{
		Source:          []byte(shiftSpec),
		Fixtures:        []verify.Fixture{testFixture(t, "one", `{"a": 1}`)},
		Optimize:        true,
		IncludePayloads: true,
	})
	optimizeReasonBundle, _ := buildAndEncode(t, Input{
		Source:   []byte(`[{"operation":"default","spec":{"optimize-reason-sentinel":1}},{"operation":"default","spec":{"optimize-reason-sentinel":2}}]`),
		Fixtures: []verify.Fixture{testFixture(t, "one", `{}`)},
		Optimize: true,
	})
	liftBundle, _ := buildAndEncode(t, Input{
		Source:   []byte(shiftSpec),
		Fixtures: []verify.Fixture{testFixture(t, "one", `{"a": 1}`)},
		Lift:     true,
	})
	payloadLiftBundle, _ := buildAndEncode(t, Input{
		Source:          []byte(shiftSpec),
		Fixtures:        []verify.Fixture{testFixture(t, "one", `{"a": 1}`)},
		Lift:            true,
		IncludePayloads: true,
	})
	nonLiftableSource := []byte(`[{"operation":"shift","spec":{"a":"b"}},{"operation":"remove","spec":{"b":""}}]`)
	nonLiftableBundle, _ := buildAndEncode(t, Input{
		Source:   nonLiftableSource,
		Fixtures: []verify.Fixture{testFixture(t, "one", `{"a": 1}`)},
		Lift:     true,
	})
	payloadNonLiftableBundle, _ := buildAndEncode(t, Input{
		Source:          nonLiftableSource,
		Fixtures:        []verify.Fixture{testFixture(t, "one", `{"a": 1}`)},
		Lift:            true,
		IncludePayloads: true,
	})
	lintSuggestionBundle, _ := buildAndEncode(t, Input{Source: []byte(`[{"operation":"shif","spec":{"a":"b"}}]`)})
	lintBundle, _ := buildAndEncode(t, Input{Source: []byte(`[{"operation":"unknown-operation","spec":{}}]`)})
	namedLintBundle, _ := buildAndEncode(t, Input{
		Source:             []byte(`[{"operation":"unknown-operation","spec":{}}]`),
		SourceName:         filepath.Join("dir", "source.json"),
		IncludeSourceNames: true,
	})
	lintOnlyBundle, _ := buildAndEncode(t, Input{Source: []byte(shiftSpec)})
	tableLookupBundle, _ := buildAndEncode(t, Input{
		Source: []byte(`{"mode":"stock","lookups":{"country":{"entries":{"United States":"US","France":"FR"}}},"rules":[{"from":"country","to":"code","lookup":"country","unknown":"drop"}]}`),
		Input:  []byte(`{"country":"United States"}`),
	})
	longDuplicate := strings.Repeat("d", 300)
	lintPathsBundle, _ := buildAndEncode(t, Input{Source: []byte(`[
			{"operation":"shift","spec":{"#(lint-path-sentinel)":{"k":"` + longDuplicate + `"},"other":{"k":"` + longDuplicate + `"}}},
			{"operation":"modify-overwrite-beta","spec":{"#(lint-path-sentinel)":"=toStrin(@(1,a))"}}
		]`)})
	lintRelatedBundle, _ := buildAndEncode(t, Input{Source: []byte(`{"#(lint-path-sentinel)":{"ruleSetId":"rules","version":"v1"},"later":{"ruleSetId":"rules","version":"v1"}}`)})
	liftPathBundle, _ := buildAndEncode(t, Input{
		Source:   []byte(`[{"operation":"shift","spec":{"#(PRIVATE_8642)":"b"}}]`),
		Fixtures: []verify.Fixture{testFixture(t, "one", `{"a": 1}`)},
		Lift:     true,
	})

	reports := func(root *golt.Object) *golt.Object { return objectMember(t, root, "reports") }
	report := func(root *golt.Object, slot string) *golt.Object {
		return objectMember(t, objectMember(t, reports(root), slot), "report")
	}
	results := func(root *golt.Object) *golt.Array {
		return arrayMember(t, report(root, "verification"), "results")
	}
	firstResult := func(t *testing.T, root *golt.Object) *golt.Object {
		value, _ := results(root).At(0)
		return value.(*golt.Object)
	}
	firstDifference := func(t *testing.T, root *golt.Object) *golt.Object {
		differences := arrayMember(t, firstResult(t, root), "differences")
		value, _ := differences.At(0)
		return value.(*golt.Object)
	}
	firstStep := func(t *testing.T, root *golt.Object) *golt.Object {
		steps := arrayMember(t, report(root, "trace"), "steps")
		value, _ := steps.At(0)
		return value.(*golt.Object)
	}
	firstChange := func(t *testing.T, root *golt.Object) *golt.Object {
		changes := arrayMember(t, firstStep(t, root), "changes")
		value, _ := changes.At(0)
		return value.(*golt.Object)
	}
	firstCoverageRule := func(t *testing.T, root *golt.Object) *golt.Object {
		rules := arrayMember(t, objectMember(t, report(root, "trace"), "coverage"), "rules")
		value, _ := rules.At(0)
		return value.(*golt.Object)
	}
	firstCoverageTable := func(t *testing.T, root *golt.Object) *golt.Object {
		tables := arrayMember(t, objectMember(t, report(root, "trace"), "coverage"), "tables")
		value, _ := tables.At(0)
		return value.(*golt.Object)
	}
	firstLiftRejection := func(t *testing.T, root *golt.Object) *golt.Object {
		rejections := arrayMember(t, report(root, "lift"), "rejections")
		value, _ := rejections.At(0)
		return value.(*golt.Object)
	}
	firstReasonedPass := func(t *testing.T, root *golt.Object) *golt.Object {
		passes := arrayMember(t, report(root, "optimize"), "passes")
		for index := 0; index < passes.Len(); index++ {
			value, _ := passes.At(index)
			pass, ok := value.(*golt.Object)
			if !ok {
				continue
			}
			if _, present := pass.Get("reason"); present {
				return pass
			}
		}
		t.Fatal("optimize report has no pass with a reason")
		return nil
	}
	firstSuggestion := func(t *testing.T, root *golt.Object) *golt.Object {
		findings := arrayMember(t, report(root, "lint"), "findings")
		for index := 0; index < findings.Len(); index++ {
			value, _ := findings.At(index)
			finding, ok := value.(*golt.Object)
			if !ok {
				continue
			}
			suggestionsValue, present := finding.Get("suggestions")
			if !present {
				continue
			}
			suggestions, ok := suggestionsValue.(*golt.Array)
			if !ok {
				continue
			}
			for suggestionIndex := 0; suggestionIndex < suggestions.Len(); suggestionIndex++ {
				item, _ := suggestions.At(suggestionIndex)
				suggestion, ok := item.(*golt.Object)
				if !ok {
					continue
				}
				return suggestion
			}
		}
		t.Fatal("lint report has no suggestions")
		return nil
	}
	firstRelated := func(t *testing.T, root *golt.Object) *golt.Object {
		findings := arrayMember(t, report(root, "lint"), "findings")
		for index := 0; index < findings.Len(); index++ {
			value, _ := findings.At(index)
			finding, ok := value.(*golt.Object)
			if !ok {
				continue
			}
			relatedValue, present := finding.Get("related")
			if !present {
				continue
			}
			related, ok := relatedValue.(*golt.Array)
			if !ok || related.Len() == 0 {
				continue
			}
			item, _ := related.At(0)
			if object, ok := item.(*golt.Object); ok {
				return object
			}
		}
		t.Fatal("lint report has no related locations")
		return nil
	}
	firstDuplicatePath := func(t *testing.T, root *golt.Object) *golt.Object {
		duplicates := arrayMember(t, report(root, "lint"), "duplicates")
		if duplicates.Len() == 0 {
			t.Fatal("lint report has no duplicates")
		}
		value, _ := duplicates.At(0)
		paths := arrayMember(t, value.(*golt.Object), "paths")
		if paths.Len() == 0 {
			t.Fatal("lint duplicate has no paths")
		}
		path, _ := paths.At(0)
		return path.(*golt.Object)
	}
	firstLargest := func(t *testing.T, root *golt.Object) *golt.Object {
		largest := arrayMember(t, report(root, "lint"), "largest")
		if largest.Len() == 0 {
			t.Fatal("lint report has no largest entries")
		}
		value, _ := largest.At(0)
		return value.(*golt.Object)
	}
	firstStepRejection := func(t *testing.T, root *golt.Object) *golt.Object {
		steps := arrayMember(t, report(root, "lift"), "steps")
		for index := 0; index < steps.Len(); index++ {
			value, _ := steps.At(index)
			step, ok := value.(*golt.Object)
			if !ok {
				continue
			}
			rejectionsValue, present := step.Get("rejections")
			if !present {
				continue
			}
			rejections, ok := rejectionsValue.(*golt.Array)
			if !ok || rejections.Len() == 0 {
				continue
			}
			item, _ := rejections.At(0)
			if object, ok := item.(*golt.Object); ok {
				return object
			}
		}
		t.Fatal("lift report has no step rejections")
		return nil
	}
	firstPass := func(t *testing.T, root *golt.Object) *golt.Object {
		passes := arrayMember(t, report(root, "optimize"), "passes")
		if passes.Len() == 0 {
			t.Fatal("optimize report has no passes")
		}
		value, _ := passes.At(0)
		return value.(*golt.Object)
	}
	sourceHash := func(t *testing.T, root *golt.Object) string {
		value, _ := objectMember(t, root, "source").Get("hash")
		hash, ok := value.(string)
		if !ok {
			t.Fatalf("source.hash is %T, want a string", value)
		}
		return hash
	}

	cases := []struct {
		name     string
		base     []byte
		change   func(*testing.T, *golt.Object)
		contains string
	}{
		{
			name: "unsupportedSchemaVersion",
			base: defaultBundle,
			change: func(_ *testing.T, root *golt.Object) {
				root.Set("schemaVersion", 2)
			},
			contains: "unsupported schemaVersion",
		},
		{
			name: "unknownTopLevelMember",
			base: defaultBundle,
			change: func(_ *testing.T, root *golt.Object) {
				root.Set("extra", true)
			},
			contains: `unexpected member "extra"`,
		},
		{
			name: "sourceHashSyntax",
			base: defaultBundle,
			change: func(t *testing.T, root *golt.Object) {
				objectMember(t, root, "source").Set("hash", "not-a-hash")
			},
			contains: "hash must be a 64-character lowercase SHA-256 hex string",
		},
		{
			name: "sourcePayloadTamper",
			base: payloadBundle,
			change: func(t *testing.T, root *golt.Object) {
				objectMember(t, root, "source").Set("payload", decodedValue(t, `[{"operation":"shift","spec":{"a":"z"}}]`))
			},
			contains: "hash does not match the payload content hash",
		},
		{
			name: "sourceNamesMarkerFlip",
			base: defaultBundle,
			change: func(t *testing.T, root *golt.Object) {
				objectMember(t, root, "privacy").Set("sourceNamesIncluded", true)
			},
			contains: `missing member "name"`,
		},
		{
			name: "fixtureNameLeak",
			base: defaultBundle,
			change: func(t *testing.T, root *golt.Object) {
				items := arrayMember(t, objectMember(t, root, "fixtures"), "items")
				value, _ := items.At(0)
				value.(*golt.Object).Set("name", "one")
			},
			contains: `unexpected member "name"`,
		},
		{
			name: "fixturePayloadLeak",
			base: defaultBundle,
			change: func(t *testing.T, root *golt.Object) {
				items := arrayMember(t, objectMember(t, root, "fixtures"), "items")
				value, _ := items.At(0)
				value.(*golt.Object).Set("input", decodedValue(t, `{"a": 1}`))
			},
			contains: `unexpected member "input"`,
		},
		{
			name: "fixtureIDWrong",
			base: defaultBundle,
			change: func(t *testing.T, root *golt.Object) {
				items := arrayMember(t, objectMember(t, root, "fixtures"), "items")
				value, _ := items.At(0)
				value.(*golt.Object).Set("id", "fixture-1")
			},
			contains: `id must be "fixture-001"`,
		},
		{
			name: "fixtureOrder",
			base: twoFixturesBundle,
			change: func(t *testing.T, root *golt.Object) {
				items := arrayMember(t, objectMember(t, root, "fixtures"), "items")
				first, _ := items.At(0)
				second, _ := items.At(1)
				first.(*golt.Object).Set("name", "beta")
				second.(*golt.Object).Set("name", "alpha")
			},
			contains: "fixtures must be sorted by effective name",
		},
		{
			name: "fixturesCountMismatch",
			base: defaultBundle,
			change: func(t *testing.T, root *golt.Object) {
				objectMember(t, root, "fixtures").Set("count", 2)
			},
			contains: "count 2 does not match 1 items",
		},
		{
			name: "fixturesHashTamper",
			base: payloadBundle,
			change: func(t *testing.T, root *golt.Object) {
				items := arrayMember(t, objectMember(t, root, "fixtures"), "items")
				value, _ := items.At(0)
				value.(*golt.Object).Set("input", decodedValue(t, `{"a": 2}`))
			},
			contains: "hash does not match the fixture contents",
		},
		{
			name: "lintNotRun",
			base: defaultBundle,
			change: func(t *testing.T, root *golt.Object) {
				slot := objectMember(t, reports(root), "lint")
				slot.Set("status", StatusNotRun)
				slot.Set("reason", "skipped")
				slot.Delete("report")
			},
			contains: "lint always runs on the source",
		},
		{
			name: "notRunMissingReason",
			base: defaultBundle,
			change: func(t *testing.T, root *golt.Object) {
				objectMember(t, reports(root), "optimize").Delete("reason")
			},
			contains: `missing member "reason"`,
		},
		{
			name: "notRunWithReport",
			base: defaultBundle,
			change: func(t *testing.T, root *golt.Object) {
				objectMember(t, reports(root), "optimize").Set("report", golt.NewObject())
			},
			contains: "report must not be present",
		},
		{
			name: "runWithReason",
			base: defaultBundle,
			change: func(t *testing.T, root *golt.Object) {
				objectMember(t, reports(root), "trace").Set("reason", "unexpected")
			},
			contains: "reason must not be present",
		},
		{
			name: "slotSchemaVersion",
			base: defaultBundle,
			change: func(t *testing.T, root *golt.Object) {
				objectMember(t, reports(root), "trace").Set("schemaVersion", 2)
			},
			contains: "unsupported schemaVersion 2",
		},
		{
			name: "gateTamper",
			base: mismatchBundle,
			change: func(t *testing.T, root *golt.Object) {
				report(root, "verification").Set("gate", verify.GateVerified)
			},
			contains: "does not match the fixture results",
		},
		{
			name: "equalEvidenceMissing",
			base: payloadBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstResult(t, root).Delete("output")
			},
			contains: "an equal result requires output evidence",
		},
		{
			name: "verificationCountMismatch",
			base: defaultBundle,
			change: func(t *testing.T, root *golt.Object) {
				report(root, "verification").Set("fixtures", 2)
			},
			contains: "fixtures 2 does not match 1 results",
		},
		{
			name: "resultNameMismatch",
			base: defaultBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstResult(t, root).Set("name", "fixture-002")
			},
			contains: "does not match the effective name",
		},
		{
			name: "comparisonIdentityHash",
			base: defaultBundle,
			change: func(t *testing.T, root *golt.Object) {
				objectMember(t, objectMember(t, root, "comparison"), "after").Set("hash", strings.Repeat("0", 64))
			},
			contains: "afterHash does not match comparison.after.hash",
		},
		{
			name: "optimizeAfterHash",
			base: payloadOptimizeBundle,
			change: func(t *testing.T, root *golt.Object) {
				report(root, "verification").Set("afterHash", strings.Repeat("0", 64))
			},
			contains: "afterHash does not match the optimize candidate hash",
		},
		{
			name: "optimizeCandidateTamper",
			base: payloadOptimizeBundle,
			change: func(t *testing.T, root *golt.Object) {
				report(root, "optimize").Set("candidate", decodedValue(t, `[{"operation":"shift","spec":{"x":"y"}}]`))
			},
			contains: "afterHash does not match the optimize candidate hash",
		},
		{
			name: "liftCandidateMissing",
			base: payloadLiftBundle,
			change: func(t *testing.T, root *golt.Object) {
				report(root, "lift").Delete("candidate")
			},
			contains: "a liftable proposal requires candidate",
		},
		{
			name: "liftableWithRejections",
			base: liftBundle,
			change: func(t *testing.T, root *golt.Object) {
				report(root, "lift").Set("rejections", decodedValue(t, `[{"step": 0, "code": "x"}]`))
			},
			contains: "rejections must not be present when liftable is true",
		},
		{
			name: "liftNonLiftableFlip",
			base: payloadNonLiftableBundle,
			change: func(t *testing.T, root *golt.Object) {
				report(root, "lift").Set("liftable", true)
			},
			contains: "a liftable proposal requires candidate",
		},
		{
			name: "liftNonLiftableCandidate",
			base: nonLiftableBundle,
			change: func(t *testing.T, root *golt.Object) {
				report(root, "lift").Set("candidate", golt.NewObject())
			},
			contains: "candidate must not be present while payloadIncluded is false",
		},
		{
			name: "liftNonLiftableCandidateWithPayloads",
			base: payloadNonLiftableBundle,
			change: func(t *testing.T, root *golt.Object) {
				report(root, "lift").Set("candidate", golt.NewObject())
			},
			contains: "candidate must not be present when liftable is false",
		},
		{
			name: "liftNonLiftableAdoptionBlock",
			base: nonLiftableBundle,
			change: func(t *testing.T, root *golt.Object) {
				report(root, "lift").Set("adoptionBlock", decodedValue(t, `{"code":"x","reason":"y"}`))
			},
			contains: "adoptionBlock requires a candidate",
		},
		{
			name: "coverageTraceTamper",
			base: defaultBundle,
			change: func(t *testing.T, root *golt.Object) {
				objectMember(t, objectMember(t, root, "coverage"), "trace").Set("scope", "all")
			},
			contains: "coverage.trace does not match the embedded trace report",
		},
		{
			name: "coverageVerificationTamper",
			base: defaultBundle,
			change: func(t *testing.T, root *golt.Object) {
				objectMember(t, objectMember(t, root, "coverage"), "verification").Set("gate", verify.GateMismatch)
			},
			contains: "coverage.verification does not match the embedded verification report",
		},
		{
			name: "lintSourceLeak",
			base: lintBundle,
			change: func(t *testing.T, root *golt.Object) {
				findings := arrayMember(t, report(root, "lint"), "findings")
				value, _ := findings.At(0)
				value.(*golt.Object).Set("source", "secret.json")
			},
			contains: "is present while sourceNamesIncluded is false",
		},
		{
			name: "lintSourceMismatch",
			base: namedLintBundle,
			change: func(t *testing.T, root *golt.Object) {
				findings := arrayMember(t, report(root, "lint"), "findings")
				value, _ := findings.At(0)
				value.(*golt.Object).Set("source", "other.json")
			},
			contains: "does not match source.name",
		},
		{
			name: "lintSourceMissingWhenIncluded",
			base: namedLintBundle,
			change: func(t *testing.T, root *golt.Object) {
				findings := arrayMember(t, report(root, "lint"), "findings")
				value, _ := findings.At(0)
				value.(*golt.Object).Delete("source")
			},
			contains: "must carry the included source name",
		},
		{
			name: "fixturesWithoutVerification",
			base: lintOnlyBundle,
			change: func(t *testing.T, root *golt.Object) {
				other := decodeTree(t, defaultBundle)
				fixtures, _ := other.Get("fixtures")
				root.Set("fixtures", fixtures)
			},
			contains: "fixtures must not be present when reports.verification is notRun",
		},
		{
			name: "comparisonWithoutVerification",
			base: defaultBundle,
			change: func(t *testing.T, root *golt.Object) {
				slot := objectMember(t, reports(root), "verification")
				slot.Set("status", StatusNotRun)
				slot.Set("reason", "skipped")
				slot.Delete("report")
				coverage := objectMember(t, root, "coverage")
				coverage.Set("verification", decodedValue(t, `{"status":"notRun"}`))
			},
			contains: "comparison requires reports.verification to be run",
		},
		{
			name: "verificationWithoutComparisonOrProposal",
			base: defaultBundle,
			change: func(t *testing.T, root *golt.Object) {
				root.Delete("comparison")
			},
			contains: "reports.verification ran without a comparison or proposal report",
		},
		{
			name: "missingFixturesBlock",
			base: defaultBundle,
			change: func(t *testing.T, root *golt.Object) {
				root.Delete("fixtures")
			},
			contains: "reports.verification requires the fixtures block",
		},
		{
			name: "lintSuggestionValueLeak",
			base: lintSuggestionBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstSuggestion(t, root).Set("value", "shift")
			},
			contains: "must not carry value while payloadIncluded is false",
		},
		{
			name: "lintSuggestionExpectedLeak",
			base: lintSuggestionBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstSuggestion(t, root).Set("expected", "shif")
			},
			contains: "must not carry expected while payloadIncluded is false",
		},
		{
			name: "traceInputLeak",
			base: defaultBundle,
			change: func(t *testing.T, root *golt.Object) {
				report(root, "trace").Set("input", decodedValue(t, `{"a": 1}`))
			},
			contains: "reports.trace: input must be null while payloadIncluded is false",
		},
		{
			name: "traceOutputLeak",
			base: defaultBundle,
			change: func(t *testing.T, root *golt.Object) {
				report(root, "trace").Set("output", decodedValue(t, `{"b": 1}`))
			},
			contains: "reports.trace: output must be null while payloadIncluded is false",
		},
		{
			name: "lintFindingMessageLeak",
			base: lintBundle,
			change: func(t *testing.T, root *golt.Object) {
				findings := arrayMember(t, report(root, "lint"), "findings")
				value, _ := findings.At(0)
				value.(*golt.Object).Set("message", `unknown operation "secret"`)
			},
			contains: `findings[0].message must be "unknown operation" while payloadIncluded is false`,
		},
		{
			name: "lintSuggestionMessageLeak",
			base: lintSuggestionBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstSuggestion(t, root).Set("message", `replace "shif" with "shift"`)
			},
			contains: `suggestions[0].message must be "replace the value with the nearest known name" while payloadIncluded is false`,
		},
		{
			name: "traceStepWritesLeak",
			base: defaultBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstStep(t, root).Set("writes", decodedValue(t, `[{"rule":"$.a","to":"$.b"}]`))
			},
			contains: `reports.trace.steps[0]: unexpected member "writes"`,
		},
		{
			name: "traceCoverageRulePathLeak",
			base: defaultBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstCoverageRule(t, root).Set("rule", "$.a")
			},
			contains: "rule path must be empty while payloadIncluded is false",
		},
		{
			name: "traceCoverageOriginTableLeak",
			base: tableLookupBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstCoverageRule(t, root).Set("origin", decodedValue(t, `{"kind":"business-rule","tables":["country"]}`))
			},
			contains: `origin: unexpected member "tables"`,
		},
		{
			name: "traceCoverageTableNameLeak",
			base: tableLookupBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstCoverageTable(t, root).Set("name", "country")
			},
			contains: "lookup table name must be empty while payloadIncluded is false",
		},
		{
			name: "traceCoverageTableEntriesLeak",
			base: tableLookupBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstCoverageTable(t, root).Set("uncoveredEntries", decodedValue(t, `["France"]`))
			},
			contains: "uncoveredEntries must be empty while payloadIncluded is false",
		},
		{
			name: "verificationTraceRuleWritesLeak",
			base: defaultBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstResult(t, root).Set("trace", decodedValue(t, `{"before":{"steps":1,"writes":1,"unresolved":0,"changes":1,"ruleWrites":[{"step":0,"operation":"shift","rule":"$.a","to":"$.b"}]}}`))
			},
			contains: `trace.before: unexpected member "ruleWrites"`,
		},
		{
			name: "traceStepInputLeak",
			base: defaultBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstStep(t, root).Set("input", decodedValue(t, `{"a": 1}`))
			},
			contains: "reports.trace.steps[0]: input must be null while payloadIncluded is false",
		},
		{
			name: "traceStepOutputLeak",
			base: defaultBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstStep(t, root).Set("output", decodedValue(t, `{"b": 1}`))
			},
			contains: "reports.trace.steps[0]: output must be null while payloadIncluded is false",
		},
		{
			name: "traceChangeBeforeLeak",
			base: defaultBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstChange(t, root).Set("before", "a")
			},
			contains: "changes[0]: before must be null while payloadIncluded is false",
		},
		{
			name: "traceChangeAfterLeak",
			base: defaultBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstChange(t, root).Set("after", "b")
			},
			contains: "changes[0]: after must be null while payloadIncluded is false",
		},
		{
			name: "traceChangePathLeak",
			base: defaultBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstChange(t, root).Set("path", "$.b")
			},
			contains: "reports.trace.steps[0].changes[0]: path must be empty while payloadIncluded is false",
		},
		{
			name: "traceCoverageUnmatchedInputLeak",
			base: defaultBundle,
			change: func(t *testing.T, root *golt.Object) {
				objectMember(t, report(root, "trace"), "coverage").Set("unmatchedInput", decodedValue(t, `["$.extra"]`))
			},
			contains: "reports.trace.coverage.unmatchedInput[0]: path must be empty while payloadIncluded is false",
		},
		{
			name: "differencePathLeak",
			base: mismatchBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstDifference(t, root).Set("path", "$.c")
			},
			contains: "reports.verification.results[0].differences[0]: path must be empty while payloadIncluded is false",
		},
		{
			name: "differencePathMissingWithPayloads",
			base: payloadMismatchBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstDifference(t, root).Delete("path")
			},
			contains: "reports.verification.results[0].differences[0] must carry path",
		},
		{
			name: "equalOutputLeak",
			base: defaultBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstResult(t, root).Set("output", decodedValue(t, `{"b": 1}`))
			},
			contains: "an equal result must not carry output while payloadIncluded is false",
		},
		{
			name: "differenceBeforeLeak",
			base: mismatchBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstDifference(t, root).Set("before", "a")
			},
			contains: "before must not be present while payloadIncluded is false",
		},
		{
			name: "differenceAfterLeak",
			base: mismatchBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstDifference(t, root).Set("after", "c")
			},
			contains: "after must not be present while payloadIncluded is false",
		},
		{
			name: "optimizeCandidateLeak",
			base: optimizeBundle,
			change: func(t *testing.T, root *golt.Object) {
				report(root, "optimize").Set("candidate", decodedValue(t, `[{"operation":"shift","spec":{"a":"b"}}]`))
			},
			contains: "candidate must not be present while payloadIncluded is false",
		},
		{
			name: "liftCandidateLeak",
			base: liftBundle,
			change: func(t *testing.T, root *golt.Object) {
				report(root, "lift").Set("candidate", golt.NewObject())
			},
			contains: "candidate must not be present while payloadIncluded is false",
		},
		{
			name: "optimizeAppliedAfterHashSource",
			base: optimizeBundle,
			change: func(t *testing.T, root *golt.Object) {
				report(root, "verification").Set("afterHash", sourceHash(t, root))
			},
			contains: "afterHash must not match source.hash for an applied optimize rewrite",
		},
		{
			name: "liftLiftableAfterHashSource",
			base: liftBundle,
			change: func(t *testing.T, root *golt.Object) {
				report(root, "verification").Set("afterHash", sourceHash(t, root))
			},
			contains: "afterHash must not match source.hash for a liftable proposal",
		},
		{
			name: "optimizeAppliedRequiresCandidate",
			base: payloadOptimizeBundle,
			change: func(t *testing.T, root *golt.Object) {
				report(root, "optimize").Delete("candidate")
			},
			contains: "an applied pass requires candidate",
		},
		{
			name: "optimizeCandidateWithoutApplied",
			base: payloadOptimizeWithoutCandidateBundle,
			change: func(t *testing.T, root *golt.Object) {
				report(root, "optimize").Set("candidate", decodedValue(t, `[{"operation":"shift","spec":{"a":"b"}}]`))
			},
			contains: "candidate must not be present when no pass applied",
		},
		{
			name: "optimizePassReasonLeak",
			base: optimizeReasonBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstReasonedPass(t, root).Set("reason", "target path optimize-reason-sentinel overlaps across adjacent steps")
			},
			contains: `reason must be "pass details omitted while payloads are excluded" or empty while payloadIncluded is false`,
		},
		{
			name: "liftRejectionReasonLeak",
			base: nonLiftableBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstLiftRejection(t, root).Set("reason", `operation "remove" is not produced by mapping table compilation`)
			},
			contains: `reports.lift.rejections[0].reason must be "remove step is not liftable" while payloadIncluded is false`,
		},
		{
			name: "liftStepRejectionReasonLeak",
			base: nonLiftableBundle,
			change: func(t *testing.T, root *golt.Object) {
				steps := arrayMember(t, report(root, "lift"), "steps")
				value, _ := steps.At(1)
				rejections := arrayMember(t, value.(*golt.Object), "rejections")
				rejection, _ := rejections.At(0)
				rejection.(*golt.Object).Set("reason", `remove step at "$.b" is not liftable`)
			},
			contains: `reports.lift.steps[1].rejections[0].reason must be "remove step is not liftable" while payloadIncluded is false`,
		},
		{
			name: "lintFindingPathLeak",
			base: lintBundle,
			change: func(t *testing.T, root *golt.Object) {
				findings := arrayMember(t, report(root, "lint"), "findings")
				value, _ := findings.At(0)
				value.(*golt.Object).Set("path", "$[0]")
			},
			contains: "reports.lint: findings[0].path must be empty while payloadIncluded is false",
		},
		{
			name: "lintRelatedPathLeak",
			base: lintRelatedBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstRelated(t, root).Set("path", `$["#(lint-path-sentinel)"]`)
			},
			contains: "reports.lint: findings[0].related[0].path must be empty while payloadIncluded is false",
		},
		{
			name: "lintSuggestionPathLeak",
			base: lintSuggestionBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstSuggestion(t, root).Set("path", "$[0].operation")
			},
			contains: "reports.lint: findings[0].suggestions[0].path must be empty while payloadIncluded is false",
		},
		{
			name: "lintDuplicatePathLeak",
			base: lintPathsBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstDuplicatePath(t, root).Set("path", `$[0].spec["#(lint-path-sentinel)"]`)
			},
			contains: "reports.lint: duplicates[0].paths[0].path must be empty while payloadIncluded is false",
		},
		{
			name: "lintLargestPathLeak",
			base: lintBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstLargest(t, root).Set("path", "$[0].spec")
			},
			contains: "reports.lint: largest[0].path must be empty while payloadIncluded is false",
		},
		{
			name: "liftRejectionPathLeak",
			base: liftPathBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstLiftRejection(t, root).Set("path", "$[0].spec.#(PRIVATE_8642)")
			},
			contains: "reports.lift.rejections[0].path must be empty while payloadIncluded is false",
		},
		{
			name: "liftStepRejectionPathLeak",
			base: liftPathBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstStepRejection(t, root).Set("path", "$[0].spec.#(PRIVATE_8642)")
			},
			contains: "reports.lift.steps[0].rejections[0].path must be empty while payloadIncluded is false",
		},
		{
			name: "optimizePassLocationLeak",
			base: optimizeReasonBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstPass(t, root).Set("location", "$[0].spec")
			},
			contains: "reports.optimize.passes[0].location must be empty while payloadIncluded is false",
		},
		{
			name: "lintLargestUnknownMember",
			base: lintBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstLargest(t, root).Set("payload", "secret")
			},
			contains: `reports.lint.largest[0]: unexpected member "payload"`,
		},
		{
			name: "lintLargestUnknownMemberWithPayloads",
			base: payloadBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstLargest(t, root).Set("payload", "secret")
			},
			contains: `reports.lint.largest[0]: unexpected member "payload"`,
		},
		{
			name: "lintLargestMissingMember",
			base: lintBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstLargest(t, root).Delete("bytes")
			},
			contains: `reports.lint.largest[0]: missing member "bytes"`,
		},
		{
			name: "lintSuggestionUnknownMember",
			base: lintSuggestionBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstSuggestion(t, root).Set("payload", "secret")
			},
			contains: `reports.lint.findings[0].suggestions[0]: unexpected member "payload"`,
		},
		{
			name: "traceStepUnknownMemberWithPayloads",
			base: payloadTraceBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstStep(t, root).Set("payload", "secret")
			},
			contains: `reports.trace.steps[0]: unexpected member "payload"`,
		},
		{
			name: "traceCoverageUnknownMember",
			base: defaultBundle,
			change: func(t *testing.T, root *golt.Object) {
				objectMember(t, objectMember(t, root, "coverage"), "trace").Set("unusedRules", decodedValue(t, `[{"step":0,"operation":"shift","payload":"secret"}]`))
			},
			contains: `coverage.trace.unusedRules[0]: unexpected member "payload"`,
		},
		{
			name: "verificationDifferenceUnknownMember",
			base: mismatchBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstDifference(t, root).Set("payload", "secret")
			},
			contains: `reports.verification.results[0].differences[0]: unexpected member "payload"`,
		},
		{
			name: "verificationTraceUnknownMemberWithPayloads",
			base: payloadBundle,
			change: func(t *testing.T, root *golt.Object) {
				trace := objectMember(t, firstResult(t, root), "trace")
				objectMember(t, trace, "before").Set("payload", 1)
			},
			contains: `reports.verification.results[0].trace.before: unexpected member "payload"`,
		},
		{
			name: "verificationErrorUnknownMember",
			base: errorBundle,
			change: func(t *testing.T, root *golt.Object) {
				objectMember(t, firstResult(t, root), "error").Set("payload", "secret")
			},
			contains: `reports.verification.results[0].error: unexpected member "payload"`,
		},
		{
			name: "optimizePassUnknownMember",
			base: optimizeBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstPass(t, root).Set("payload", "secret")
			},
			contains: `reports.optimize.passes[0]: unexpected member "payload"`,
		},
		{
			name: "liftRejectionUnknownMember",
			base: nonLiftableBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstLiftRejection(t, root).Set("payload", "secret")
			},
			contains: `reports.lift.rejections[0]: unexpected member "payload"`,
		},
		{
			name: "liftStepRejectionUnknownMember",
			base: nonLiftableBundle,
			change: func(t *testing.T, root *golt.Object) {
				firstStepRejection(t, root).Set("payload", "secret")
			},
			contains: `steps[1].rejections[0]: unexpected member "payload"`,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			data := mutate(t, test.base, func(root *golt.Object) {
				test.change(t, root)
			})
			assertInvalidBundle(t, data, test.contains)
		})
	}
}

func TestValidateRejectsBundleHashMismatch(t *testing.T) {
	data, _ := buildAndEncode(t, Input{Source: []byte(shiftSpec)})
	root := decodeTree(t, data)
	objectMember(t, root, "source").Set("hash", strings.Repeat("0", 64))
	tampered := encodeTree(t, root)
	assertInvalidBundle(t, tampered, "bundleHash does not match")
}

func TestValidateRejectsMalformedInput(t *testing.T) {
	assertInvalidBundle(t, []byte(`{`), "decoding JSON")
	assertInvalidBundle(t, []byte(`[]`), "bundle must be a JSON object")
	data, _ := buildAndEncode(t, Input{Source: []byte(shiftSpec)})
	assertInvalidBundle(t, []byte{}, "decoding JSON")
	if !json.Valid(data) {
		t.Fatal("generated bundle is not strict JSON")
	}
	if err := Validate(data); err != nil {
		t.Fatalf("valid bundle rejected: %v", err)
	}
	assertInvalidBundle(t, append([]byte("// leading comment\n"), data...), "decoding JSON")
	assertInvalidBundle(t, append([]byte("/* leading comment */\n"), data...), "decoding JSON")
	assertInvalidBundle(t, append([]byte{0xEF, 0xBB, 0xBF}, data...), "decoding JSON")
	trailing := append(append([]byte(nil), data...), []byte("// trailing comment\n")...)
	assertInvalidBundle(t, trailing, "decoding JSON")
}

// TestValidateWithoutPayloadsCannotProveContent records the documented limit:
// without included payloads validation checks hash syntax and report
// consistency, but it cannot recompute what the redacted source or fixtures
// contained.
func TestValidateWithoutPayloadsCannotProveContent(t *testing.T) {
	lintData, _ := buildAndEncode(t, Input{Source: []byte(shiftSpec)})
	tamperedSource := mutate(t, lintData, func(root *golt.Object) {
		objectMember(t, root, "source").Set("hash", strings.Repeat("0", 64))
	})
	if err := Validate(tamperedSource); err != nil {
		t.Fatalf("Validate rejected a redacted source hash without payloads: %v", err)
	}

	comparisonData, _ := buildAndEncode(t, Input{
		Source:   []byte(shiftSpec),
		Before:   []byte(shiftSpec),
		After:    []byte(shiftSpec),
		Fixtures: []verify.Fixture{testFixture(t, "one", `{"a": 1}`)},
	})
	tamperedFixtures := mutate(t, comparisonData, func(root *golt.Object) {
		zeroHash := strings.Repeat("0", 64)
		objectMember(t, root, "fixtures").Set("hash", zeroHash)
		report(root, "verification").Set("fixturesHash", zeroHash)
	})
	if err := Validate(tamperedFixtures); err != nil {
		t.Fatalf("Validate rejected a redacted fixture hash without payloads: %v", err)
	}
}

func report(root *golt.Object, slot string) *golt.Object {
	reportsObject, _ := root.Get("reports")
	slotObject, _ := reportsObject.(*golt.Object).Get(slot)
	reportValue, _ := slotObject.(*golt.Object).Get("report")
	object, _ := reportValue.(*golt.Object)
	return object
}
