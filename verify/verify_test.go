package verify

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/mapping"
)

func decode(t *testing.T, text string) any {
	t.Helper()
	value, err := golt.Decode([]byte(text))
	if err != nil {
		t.Fatalf("decoding %s: %v", text, err)
	}
	return value
}

func mustSpec(t *testing.T, text string) *Program {
	t.Helper()
	program, err := CompileSpecJSON([]byte(text))
	if err != nil {
		t.Fatalf("compiling spec %s: %v", text, err)
	}
	return program
}

func mustTable(t *testing.T, text string) *Program {
	t.Helper()
	program, err := CompileTableJSON([]byte(text))
	if err != nil {
		t.Fatalf("compiling table %s: %v", text, err)
	}
	return program
}

func fixture(t *testing.T, name, input string) Fixture {
	t.Helper()
	return Fixture{Name: name, Input: decode(t, input)}
}

func TestCompareStrictOrder(t *testing.T) {
	before := mustSpec(t, `[{"operation":"shift","spec":{"a":"a","b":"b"}}]`)
	after := mustSpec(t, `[{"operation":"shift","spec":{"b":"b","a":"a"}}]`)
	comparison, err := Compare(before, after, []Fixture{fixture(t, "both", `{"a":1,"b":2}`)})
	if err != nil {
		t.Fatalf("Compare: %v", err)
	}
	if comparison.SchemaVersion != SchemaVersion || comparison.Gate != GateMismatch {
		t.Errorf("report is version %d gate %q, want %d mismatch", comparison.SchemaVersion, comparison.Gate, SchemaVersion)
	}
	if comparison.Fixtures != 1 || len(comparison.Results) != 1 {
		t.Fatalf("fixtures is %d with %d results, want one result", comparison.Fixtures, len(comparison.Results))
	}
	result := comparison.Results[0]
	if result.Name != "both" || result.Status != StatusDifferent {
		t.Fatalf("result is %+v, want different for both", result)
	}
	if len(result.Output) != 0 {
		t.Errorf("different result has output %s, want none", result.Output)
	}
	if len(result.Differences) != 1 {
		t.Fatalf("differences are %+v, want one order difference", result.Differences)
	}
	difference := result.Differences[0]
	if difference.Path != "$" || difference.Kind != DifferenceOrder || difference.Before != `["a","b"]` || difference.After != `["b","a"]` {
		t.Errorf("difference is %+v, want order of a,b versus b,a at $", difference)
	}
	if result.Trace == nil || result.Trace.Before == nil || result.Trace.After == nil {
		t.Fatal("diagnostic trace is missing a side")
	}
	if result.Trace.Before.Steps != 1 || result.Trace.After.Steps != 1 || result.Trace.Before.Writes != 2 || result.Trace.After.Writes != 2 {
		t.Errorf("trace summary before=%+v after=%+v, want one step with two writes each", result.Trace.Before, result.Trace.After)
	}
}

func TestCompareNumberLiteralsAndValues(t *testing.T) {
	shift := mustSpec(t, `[{"operation":"shift","spec":{"a":"a"}}]`)
	integer := mustSpec(t, `[{"operation":"shift","spec":{"a":"a"}},{"operation":"modify-overwrite-beta","spec":{"a":"=toInteger"}}]`)

	comparison, err := Compare(shift, integer, []Fixture{
		fixture(t, "two-point-zero", `{"a": 2.0}`),
		fixture(t, "two-point-oh-oh", `{"a": 2.00}`),
		fixture(t, "two", `{"a": 2}`),
	})
	if err != nil {
		t.Fatalf("Compare: %v", err)
	}
	if comparison.Gate != GateMismatch {
		t.Fatalf("gate is %q, want mismatch", comparison.Gate)
	}
	results := map[string]Result{}
	for _, result := range comparison.Results {
		results[result.Name] = result
	}
	twoPointZero := results["two-point-zero"]
	if twoPointZero.Status != StatusDifferent || len(twoPointZero.Differences) != 1 {
		t.Fatalf("2.0 vs 2 result is %+v, want one difference", twoPointZero)
	}
	if got := twoPointZero.Differences[0]; got.Path != "$.a" || got.Kind != DifferenceLiteral || got.Before != "2.0" || got.After != "2" {
		t.Errorf("2.0 vs 2 difference is %+v, want literal at $.a", got)
	}
	twoPointOhOh := results["two-point-oh-oh"]
	if len(twoPointOhOh.Differences) != 1 || twoPointOhOh.Differences[0].Before != "2.00" || twoPointOhOh.Differences[0].Kind != DifferenceLiteral {
		t.Errorf("2.00 vs 2 result is %+v", twoPointOhOh)
	}
	if results["two"].Status != StatusEqual {
		t.Errorf("2 vs 2 result is %+v, want equal", results["two"])
	}

	partial := mustSpec(t, `[{"operation":"default","spec":{"v":2.0}}]`)
	partialAfter := mustSpec(t, `[{"operation":"default","spec":{"v":2.00}}]`)
	literal, err := Compare(partial, partialAfter, []Fixture{fixture(t, "empty", `{}`)})
	if err != nil {
		t.Fatalf("Compare 2.0 vs 2.00: %v", err)
	}
	if got := literal.Results[0].Differences; len(got) != 1 || got[0].Kind != DifferenceLiteral || got[0].Before != "2.0" || got[0].After != "2.00" {
		t.Errorf("2.0 vs 2.00 differences are %+v, want literal 2.0 versus 2.00", got)
	}

	other := mustSpec(t, `[{"operation":"default","spec":{"v":3}}]`)
	value, err := Compare(partial, other, []Fixture{fixture(t, "empty", `{}`)})
	if err != nil {
		t.Fatalf("Compare 2.0 vs 3: %v", err)
	}
	if got := value.Results[0].Differences; len(got) != 1 || got[0].Kind != DifferenceValue || got[0].Before != "2.0" || got[0].After != "3" {
		t.Errorf("2.0 vs 3 differences are %+v, want value 2.0 versus 3", got)
	}
}

func TestCompareIgnoresFormattingAndEscapes(t *testing.T) {
	beforeText := `[
		// a comment survives decoding but not comparison
		{"operation": "shift", "spec": {"\u0061": "a"}}
	]`
	afterText := `[{"operation":"shift","spec":{"a":"a"}}]`
	before, err := CompileSpecJSON([]byte(beforeText))
	if err != nil {
		t.Fatalf("compiling before: %v", err)
	}
	after, err := CompileSpecJSON([]byte(afterText))
	if err != nil {
		t.Fatalf("compiling after: %v", err)
	}
	if before.Hash() != after.Hash() {
		t.Errorf("hashes differ for specs that decode to the same value: %s vs %s", before.Hash(), after.Hash())
	}
	comparison, err := Compare(before, after, []Fixture{
		{Name: "escaped", Input: decode(t, `{"a":"\u00e9"}`)},
		{Name: "plain", Input: decode(t, `{"a":"é"}`)},
	})
	if err != nil {
		t.Fatalf("Compare: %v", err)
	}
	if comparison.Gate != GateVerified {
		t.Fatalf("gate is %q, want verified: %+v", comparison.Gate, comparison.Results)
	}
	for _, result := range comparison.Results {
		if result.Status != StatusEqual {
			t.Errorf("result %q is %s, want equal", result.Name, result.Status)
		}
		if string(result.Output) != `{"a":"é"}` {
			t.Errorf("result %q output is %s, want canonical {\"a\":\"é\"}", result.Name, result.Output)
		}
	}
}

func TestCompareEmptyFixtures(t *testing.T) {
	before := mustSpec(t, `[{"operation":"shift","spec":{"a":"a"}}]`)
	after := mustSpec(t, `[{"operation":"shift","spec":{"a":"a"}}]`)
	comparison, err := Compare(before, after, nil)
	if err != nil {
		t.Fatalf("Compare: %v", err)
	}
	if comparison.Gate != GateUnverified || comparison.Fixtures != 0 {
		t.Errorf("gate is %q with %d fixtures, want unverified with 0", comparison.Gate, comparison.Fixtures)
	}
	if comparison.Results == nil || len(comparison.Results) != 0 {
		t.Errorf("results are %#v, want an empty non-nil slice", comparison.Results)
	}
}

type failingTransform struct{ message string }

func (f failingTransform) Transform(any, golt.Context) (any, error) {
	return nil, errors.New(f.message)
}

type badOutputTransform struct{}

func (badOutputTransform) Transform(any, golt.Context) (any, error) {
	return json.Number("not-a-number"), nil
}

func customProgram(t *testing.T, op string, transform golt.Transform, hash string) *Program {
	t.Helper()
	registry := golt.NewRegistry()
	registry.Register(op, func(any) (golt.Transform, error) { return transform, nil })
	chain, err := registry.Chain(decode(t, `[{"operation":"`+op+`","spec":{}}]`))
	if err != nil {
		t.Fatalf("compiling custom chain: %v", err)
	}
	return &Program{kind: programSpec, chain: chain, hash: hash}
}

func TestCompareSideErrors(t *testing.T) {
	good := mustSpec(t, `[{"operation":"shift","spec":{"a":"a"}}]`)
	failingAfter := customProgram(t, "fail-after-op", failingTransform{message: "after boom"}, "after-hash")
	comparison, err := Compare(good, failingAfter, []Fixture{fixture(t, "one", `{"a":1}`)})
	if err != nil {
		t.Fatalf("Compare single side error: %v", err)
	}
	if comparison.Gate != GateUnverified {
		t.Errorf("gate is %q, want unverified", comparison.Gate)
	}
	result := comparison.Results[0]
	if result.Status != StatusError || result.Error == nil {
		t.Fatalf("result is %+v, want an error", result)
	}
	if result.Error.Side != SideAfter || result.Error.Phase != PhaseTransform || !strings.Contains(result.Error.Message, "after boom") {
		t.Errorf("error is %+v, want after transform after boom", result.Error)
	}
	if len(result.Errors) != 0 {
		t.Errorf("errors are %+v, want none when one side fails", result.Errors)
	}
	if len(result.Output) != 0 || len(result.Differences) != 0 {
		t.Errorf("result has output %s or differences %+v, want neither", result.Output, result.Differences)
	}
	if result.Trace == nil || result.Trace.Before == nil || result.Trace.After != nil {
		t.Errorf("trace is %+v, want before summary only", result.Trace)
	}

	failingBefore := customProgram(t, "fail-before-op", failingTransform{message: "before boom"}, "before-hash")
	both, err := Compare(failingBefore, failingAfter, []Fixture{fixture(t, "one", `{"a":1}`)})
	if err != nil {
		t.Fatalf("Compare both side error: %v", err)
	}
	if both.Gate != GateUnverified {
		t.Errorf("gate is %q, want unverified", both.Gate)
	}
	result = both.Results[0]
	if result.Status != StatusError || result.Error == nil || result.Error.Side != SideBefore {
		t.Fatalf("result is %+v, want an error on the before side", result)
	}
	if len(result.Errors) != 2 || result.Errors[0].Side != SideBefore || result.Errors[1].Side != SideAfter {
		t.Errorf("errors are %+v, want before then after", result.Errors)
	}

	badOutput := customProgram(t, "bad-output-op", badOutputTransform{}, "bad-hash")
	encode, err := Compare(good, badOutput, []Fixture{fixture(t, "one", `{"a":1}`)})
	if err != nil {
		t.Fatalf("Compare encode error: %v", err)
	}
	result = encode.Results[0]
	if result.Status != StatusError || result.Error == nil || result.Error.Side != SideAfter || result.Error.Phase != PhaseEncode {
		t.Errorf("result is %+v, want an encode error on the after side", result)
	}
}

func TestCompareFixtureValidationAndOrder(t *testing.T) {
	before := mustSpec(t, `[{"operation":"shift","spec":{"a":"a"}}]`)
	after := mustSpec(t, `[{"operation":"shift","spec":{"a":"b"}}]`)

	if _, err := Compare(before, after, []Fixture{{Name: "", Input: decode(t, `{}`)}}); err == nil {
		t.Error("empty fixture name was accepted")
	} else if structured, ok := mapping.AsError(err); !ok || structured.Code != mapping.CodeInvalidFixture {
		t.Errorf("error is %v (%+v), want invalid-fixture", err, structured)
	}
	if _, err := Compare(before, after, []Fixture{
		{Name: "same", Input: decode(t, `{}`)},
		{Name: "same", Input: decode(t, `{}`)},
	}); err == nil {
		t.Error("duplicate fixture name was accepted")
	} else if structured, ok := mapping.AsError(err); !ok || structured.Code != mapping.CodeInvalidFixture {
		t.Errorf("error is %v (%+v), want invalid-fixture", err, structured)
	}

	comparison, err := Compare(before, after, []Fixture{
		fixture(t, "zeta", `{"a":1}`),
		fixture(t, "alpha", `{"a":2}`),
	})
	if err != nil {
		t.Fatalf("Compare: %v", err)
	}
	if len(comparison.Results) != 2 || comparison.Results[0].Name != "alpha" || comparison.Results[1].Name != "zeta" {
		t.Fatalf("results order is %+v, want alpha then zeta", comparison.Results)
	}
}

func TestCompareInputIsolationAndReportHashes(t *testing.T) {
	before := mustSpec(t, `[{"operation":"shift","spec":{"a":"a"}},{"operation":"modify-overwrite-beta","spec":{"a":"=toInteger"}}]`)
	after := mustSpec(t, `[{"operation":"modify-overwrite-beta","spec":{"a":"=toInteger"}}]`)
	input := decode(t, `{"a":"2"}`)
	original, err := golt.CanonicalJSON(input)
	if err != nil {
		t.Fatalf("hashing input: %v", err)
	}
	fixtures := []Fixture{{Name: "mutating", Input: input}}
	comparison, err := Compare(before, after, fixtures)
	if err != nil {
		t.Fatalf("Compare: %v", err)
	}
	if comparison.Gate != GateVerified {
		t.Fatalf("gate is %q, want verified", comparison.Gate)
	}
	afterInput, err := golt.CanonicalJSON(input)
	if err != nil {
		t.Fatalf("hashing input after compare: %v", err)
	}
	if string(afterInput) != string(original) {
		t.Errorf("fixture input changed from %s to %s", original, afterInput)
	}

	reversed := []Fixture{{Name: "mutating", Input: decode(t, `{"a":"2"}`)}}
	same, err := Compare(before, after, reversed)
	if err != nil {
		t.Fatalf("Compare reordered fixtures: %v", err)
	}
	if same.BeforeHash != comparison.BeforeHash || same.AfterHash != comparison.AfterHash || same.FixturesHash != comparison.FixturesHash {
		t.Errorf("hashes changed for the same document: %+v vs %+v", same, comparison)
	}

	changedBefore := mustSpec(t, `[{"operation":"shift","spec":{"a":"b"}}]`)
	stale, err := Compare(changedBefore, after, fixtures)
	if err != nil {
		t.Fatalf("Compare changed before: %v", err)
	}
	if stale.BeforeHash == comparison.BeforeHash {
		t.Error("beforeHash did not change when the before spec changed")
	}
	changedFixture := []Fixture{{Name: "mutating", Input: decode(t, `{"a":"3"}`)}}
	staleFixtures, err := Compare(before, after, changedFixture)
	if err != nil {
		t.Fatalf("Compare changed fixture: %v", err)
	}
	if staleFixtures.FixturesHash == comparison.FixturesHash {
		t.Error("fixturesHash did not change when the fixture input changed")
	}
}

func TestCompareSpecAndTable(t *testing.T) {
	spec := mustSpec(t, `[{"operation":"shift","spec":{"a":"b"}}]`)
	table := mustTable(t, `{"rules":[{"from":"a","to":"b"}]}`)
	if spec.Kind() != "spec" || table.Kind() != "table" {
		t.Errorf("kinds are %q and %q, want spec and table", spec.Kind(), table.Kind())
	}
	fixtures := []Fixture{fixture(t, "one", `{"a":1}`)}
	comparison, err := Compare(spec, table, fixtures)
	if err != nil {
		t.Fatalf("Compare spec and table: %v", err)
	}
	if comparison.Gate != GateVerified {
		t.Errorf("gate is %q, want verified: %+v", comparison.Gate, comparison.Results)
	}
	mixed, err := CompareJSON(
		[]byte(`[{"operation":"shift","spec":{"a":"b"}}]`),
		[]byte(`{"rules":[{"from":"a","to":"b"}]}`),
		fixtures,
	)
	if err != nil {
		t.Fatalf("CompareJSON spec and table: %v", err)
	}
	if mixed.Gate != GateVerified {
		t.Errorf("mixed gate is %q, want verified", mixed.Gate)
	}

	runtimeTable := mustTable(t, `{
		"lookups": {"country": {"entries": {"France": "FR"}}},
		"rules": [{"from": "country", "to": "code", "lookup": "country", "unknown": "drop"}]
	}`)
	stockTable := mustTable(t, `{
		"mode": "stock",
		"lookups": {"country": {"entries": {"France": "FR"}}},
		"rules": [{"from": "country", "to": "code", "lookup": "country", "unknown": "drop"}]
	}`)
	modes, err := Compare(runtimeTable, stockTable, []Fixture{
		fixture(t, "france", `{"country":"France"}`),
		fixture(t, "other", `{"country":"Nowhere"}`),
	})
	if err != nil {
		t.Fatalf("Compare lookup modes: %v", err)
	}
	if modes.Gate != GateVerified {
		t.Errorf("lookup modes gate is %q, want verified: %+v", modes.Gate, modes.Results)
	}
}

func TestCompileErrorsKeepStructuredCodes(t *testing.T) {
	tests := []struct {
		name string
		run  func() error
		code string
	}{
		{
			"spec decode",
			func() error { _, err := CompileSpecJSON([]byte(`[`)); return err },
			"decode-error",
		},
		{
			"spec compile",
			func() error { _, err := CompileSpecJSON([]byte(`[{"operation":"nope","spec":{}}]`)); return err },
			"invalid-spec",
		},
		{
			"table decode",
			func() error { _, err := CompileTableJSON([]byte(`{`)); return err },
			"decode-error",
		},
		{
			"table compile",
			func() error { _, err := CompileTableJSON([]byte(`{"rules":[]}`)); return err },
			"invalid-table",
		},
		{
			"compare shape",
			func() error {
				_, err := CompareJSON([]byte(`"text"`), []byte(`[]`), nil)
				return err
			},
			"invalid-spec",
		},
		{
			"compare before side",
			func() error {
				_, err := CompareJSON([]byte(`[]`), []byte(`[]`), nil)
				return err
			},
			"invalid-spec",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := test.run()
			if err == nil {
				t.Fatal("expected an error")
			}
			structured, ok := mapping.AsError(err)
			if !ok {
				t.Fatalf("error %v is not a *mapping.Error", err)
			}
			if structured.Code != test.code {
				t.Errorf("code is %q, want %q (%v)", structured.Code, test.code, err)
			}
		})
	}
}

func TestStrictDiffKinds(t *testing.T) {
	before := decode(t, `{"a":{"x":1,"y":2},"list":[1,2],"gone":true,"num":2.0}`)
	after := decode(t, `{"a":{"y":2,"x":1},"list":[1,2,3],"added":"z","num":2.00}`)
	differences := strictDiff(before, after)
	byPath := map[string]Difference{}
	for _, difference := range differences {
		byPath[difference.Path] = difference
	}
	want := map[string]string{
		"$.a":       DifferenceOrder,
		"$.list":    DifferenceLength,
		"$.list[2]": DifferenceAdded,
		"$.num":     DifferenceLiteral,
		"$.gone":    DifferenceRemoved,
		"$.added":   DifferenceAdded,
	}
	for path, kind := range want {
		difference, ok := byPath[path]
		if !ok {
			t.Errorf("no difference at %s, got %+v", path, differences)
			continue
		}
		if difference.Kind != kind {
			t.Errorf("difference at %s is %s, want %s", path, difference.Kind, kind)
		}
	}
	if got := byPath["$.a"].Before; got != `["x","y"]` {
		t.Errorf("order before is %q, want [\"x\",\"y\"]", got)
	}
	if got := byPath["$.a"].After; got != `["y","x"]` {
		t.Errorf("order after is %q, want [\"y\",\"x\"]", got)
	}

	typeDiff := strictDiff(decode(t, `{"a":1}`), decode(t, `{"a":"1"}`))
	if len(typeDiff) != 1 || typeDiff[0].Path != "$.a" || typeDiff[0].Kind != DifferenceType || typeDiff[0].Before != "1" || typeDiff[0].After != `"1"` {
		t.Errorf("type difference is %+v", typeDiff)
	}

	arrayOrder := strictDiff(decode(t, `[1,2]`), decode(t, `[2,1]`))
	if len(arrayOrder) != 2 || arrayOrder[0].Path != "$[0]" || arrayOrder[0].Kind != DifferenceValue || arrayOrder[0].Before != "1" || arrayOrder[0].After != "2" {
		t.Errorf("array value differences are %+v", arrayOrder)
	}
}

func TestComparisonText(t *testing.T) {
	before := mustSpec(t, `[{"operation":"shift","spec":{"a":"a","b":"b"}}]`)
	after := mustSpec(t, `[{"operation":"shift","spec":{"b":"b","a":"a"}}]`)
	comparison, err := Compare(before, after, []Fixture{fixture(t, "both", `{"a":1,"b":2}`)})
	if err != nil {
		t.Fatalf("Compare: %v", err)
	}
	want := "gate: mismatch\n" +
		"fixtures: 1\n" +
		"  different \"both\"\n" +
		"    $: order before [\"a\",\"b\"] after [\"b\",\"a\"]\n"
	if got := comparison.Text(); got != want {
		t.Errorf("Text is:\n%s\nwant:\n%s", got, want)
	}
}

func TestGateRules(t *testing.T) {
	if got := GateFor(nil); got != GateUnverified {
		t.Errorf("empty gate is %q, want unverified", got)
	}
	if got := GateFor([]Result{{Status: StatusEqual}}); got != GateVerified {
		t.Errorf("equal gate is %q, want verified", got)
	}
	if got := GateFor([]Result{{Status: StatusEqual}, {Status: StatusError}}); got != GateUnverified {
		t.Errorf("equal plus error gate is %q, want unverified", got)
	}
	if got := GateFor([]Result{{Status: StatusError}, {Status: StatusDifferent}}); got != GateMismatch {
		t.Errorf("error plus different gate is %q, want mismatch", got)
	}
}
