package mapping

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/emmansun/golt"
)

func mustDecodeJSON(t *testing.T, raw string) any {
	t.Helper()
	value, err := golt.Decode([]byte(raw))
	if err != nil {
		t.Fatalf("decoding %s: %v", raw, err)
	}
	return value
}

func TestRunFixturesReport(t *testing.T) {
	table := mustDecodeJSON(t, `{
		"rules": [
			{"from": "a", "to": "x"},
			{"to": "y", "default": "fallback"}
		]
	}`)
	report, err := RunFixtures(table, []Fixture{
		{Name: "one", Input: mustDecodeJSON(t, `{"a": 1}`)},
		{Name: "two", Input: mustDecodeJSON(t, `{"a": 2}`)},
	})
	if err != nil {
		t.Fatalf("RunFixtures: %v", err)
	}
	if report.SchemaVersion != SchemaVersion {
		t.Errorf("schemaVersion is %d, want %d", report.SchemaVersion, SchemaVersion)
	}
	if len(report.Results) != 2 {
		t.Fatalf("results are %+v, want two", report.Results)
	}
	if !report.Results[0].OK || report.Results[0].Out != `{"x":1,"y":"fallback"}` {
		t.Errorf("one result is %+v", report.Results[0])
	}
	if !report.Results[1].OK || report.Results[1].Out != `{"x":2,"y":"fallback"}` {
		t.Errorf("two result is %+v", report.Results[1])
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("marshaling the report: %v", err)
	}
	if !strings.Contains(string(encoded), `"schemaVersion":1`) {
		t.Errorf("report JSON is %s, want schemaVersion", encoded)
	}
	wantText := "fixtures: 2\n" +
		"  ok \"one\": {\"x\":1,\"y\":\"fallback\"}\n" +
		"  ok \"two\": {\"x\":2,\"y\":\"fallback\"}\n"
	if got := report.Text(); got != wantText {
		t.Errorf("Text() is %q, want %q", got, wantText)
	}
}

func TestRunChainFixtureInputs(t *testing.T) {
	spec := mustDecodeJSON(t, `[{"operation": "default", "spec": {"y": "fallback"}}]`)
	chain, err := golt.Chain(spec)
	if err != nil {
		t.Fatalf("golt.Chain: %v", err)
	}
	report := RunChainFixtureInputs(chain, []FixtureInput{
		{Name: "ok", Input: `{"a": 1}`},
		{Name: "array", Input: `[1, 2]`},
		{Name: "broken", Input: `{`},
		{Name: "empty", Input: `  `},
	})
	if report.SchemaVersion != SchemaVersion {
		t.Errorf("schemaVersion is %d, want %d", report.SchemaVersion, SchemaVersion)
	}
	if len(report.Results) != 4 {
		t.Fatalf("results are %+v, want four", report.Results)
	}
	if !report.Results[0].OK || report.Results[0].Out != `{"a":1,"y":"fallback"}` {
		t.Errorf("ok result is %+v", report.Results[0])
	}
	if report.Results[1].OK || report.Results[1].Error == "" {
		t.Errorf("array result is %+v, want a transform error", report.Results[1])
	}
	if report.Results[2].OK || !strings.Contains(report.Results[2].Error, `fixture "broken" input is not JSON:`) {
		t.Errorf("broken result is %+v, want a decode error", report.Results[2])
	}
	if report.Results[3].OK || report.Results[3].Error != `fixture "empty" has no input` {
		t.Errorf("empty result is %+v, want the empty input error", report.Results[3])
	}
	text := report.Text()
	if !strings.Contains(text, `error "array":`) || !strings.Contains(text, `error "broken": fixture "broken" input is not JSON:`) {
		t.Errorf("Text() is %q, want error lines for array and broken", text)
	}
}

func TestRunFixturesErrors(t *testing.T) {
	if _, err := RunFixturesJSON([]byte("{"), nil); err == nil {
		t.Fatal("RunFixturesJSON accepted malformed JSON")
	} else if structured := requireStructured(t, err); structured.Code != CodeDecode {
		t.Errorf("code is %q, want %q", structured.Code, CodeDecode)
	}

	table := mustDecodeJSON(t, `{"rules": [{"from": "a", "to": "x"}]}`)
	if _, err := RunFixtures(table, []Fixture{{Name: "", Input: map[string]any{}}}); err == nil {
		t.Fatal("RunFixtures accepted an empty fixture name")
	} else if structured := requireStructured(t, err); structured.Code != CodeInvalidFixture {
		t.Errorf("code is %q, want %q", structured.Code, CodeInvalidFixture)
	}
	if _, err := RunFixtures(table, []Fixture{
		{Name: "a", Input: map[string]any{}},
		{Name: "a", Input: map[string]any{}},
	}); err == nil {
		t.Fatal("RunFixtures accepted duplicate fixture names")
	} else if structured := requireStructured(t, err); structured.Code != CodeInvalidFixture || structured.Fixture != "a" {
		t.Errorf("error is %+v, want invalid-fixture for fixture a", structured)
	}
}
