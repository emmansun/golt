package golden

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/emmansun/golt/internal/doc"
)

// corpusPath is the committed corpus, relative to this package.
const corpusPath = "../../testdata/golden.jsonl"

func TestLoadReadsTheWholeCorpus(t *testing.T) {
	records, err := Load(corpusPath)
	if err != nil {
		t.Fatal(err)
	}
	// The count changes only when the corpus is regenerated with wider coverage;
	// see tools/goldengen/README.md.
	if len(records) != 250 {
		t.Fatalf("loaded %d records, want 250", len(records))
	}
	for i := 1; i < len(records); i++ {
		if records[i-1].ID >= records[i].ID {
			t.Errorf("records are not in id order: %q then %q", records[i-1].ID, records[i].ID)
		}
	}
}

// TestNumbersKeepTheirLiteral checks the property the corpus exists to provide: a
// BigDecimal from the reference implementation survives the trip through JSON.
func TestNumbersKeepTheirLiteral(t *testing.T) {
	expected, err := findRecord(t, "modifier/functions/mathTests.overwrite").ExpectedValue()
	if err != nil {
		t.Fatal(err)
	}
	const expansion = "1.52415787532388368861454036885992987901082152E+58"
	if !slices.Contains(numberLiterals(expected), expansion) {
		t.Fatalf("expected does not carry %s verbatim: a decimal is being rounded on the way in", expansion)
	}
}

func TestLoadDecodesNumbersWithoutRounding(t *testing.T) {
	record := loadOne(t, `{"id":"a","op":"sort","fixture":"f","input":{"n":123456789012345678901234567890},"spec":null,"expected":{"n":1.52415787532388368861454036885992987901082152E+58}}`)

	input, err := record.InputValue()
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := input.(*doc.Object).Get("n"); got != json.Number("123456789012345678901234567890") {
		t.Errorf("input number = %#v, want the literal as a json.Number", got)
	}

	want, err := record.ExpectedValue()
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := want.(*doc.Object).Get("n"); got != json.Number("1.52415787532388368861454036885992987901082152E+58") {
		t.Errorf("expected number = %#v, want the literal as a json.Number", got)
	}
}

// TestEachDecodeIsIndependent guards against a transform seeing a document that a
// previous run already mutated.
func TestEachDecodeIsIndependent(t *testing.T) {
	record := loadOne(t, `{"id":"a","op":"sort","fixture":"f","input":{"n":1},"spec":null,"expected":{}}`)

	first, err := record.InputValue()
	if err != nil {
		t.Fatal(err)
	}
	first.(*doc.Object).Set("n", "mutated")

	second, err := record.InputValue()
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := second.(*doc.Object).Get("n"); got != json.Number("1") {
		t.Errorf("second decode = %#v, want a fresh copy", got)
	}
}

func TestLoadAcceptsAnExpectedNull(t *testing.T) {
	record := loadOne(t, `{"id":"a","op":"sort","fixture":"f","input":{},"spec":null,"expected":null}`)
	if !record.HasExpected() {
		t.Error("a recorded null output is still an output")
	}
}

func TestContextValue(t *testing.T) {
	absent := loadOne(t, `{"id":"a","op":"sort","fixture":"f","input":{},"spec":null,"expected":{}}`)
	ctx, err := absent.ContextValue()
	if err != nil || ctx != nil {
		t.Errorf("absent context = %v, %v; want nil, nil", ctx, err)
	}

	present := loadOne(t, `{"id":"a","op":"sort","fixture":"f","input":{},"spec":null,"context":{"value":-1.0},"expected":{}}`)
	ctx, err = present.ContextValue()
	if err != nil {
		t.Fatal(err)
	}
	if ctx["value"] != json.Number("-1.0") {
		t.Errorf("context = %#v", ctx)
	}
}

func TestLoadRejectsDrift(t *testing.T) {
	tests := []struct {
		name  string
		lines []string
		want  string // a substring of the error
	}{
		{
			name:  "unknown field",
			lines: []string{`{"id":"a","op":"shift","fixture":"f","input":{},"spec":{},"expected":{},"surprise":1}`},
			want:  "unknown field",
		},
		{
			name:  "neither an output nor a failure",
			lines: []string{`{"id":"a","op":"shift","fixture":"f","input":{},"spec":{}}`},
			want:  "neither an expected output nor an expected failure",
		},
		{
			name:  "expectError without an error",
			lines: []string{`{"id":"a","op":"shift","fixture":"f","input":{},"spec":{},"expectError":true}`},
			want:  "expectError without an error",
		},
		{
			name:  "an error nobody expected",
			lines: []string{`{"id":"a","op":"shift","fixture":"f","input":{},"spec":{},"expected":{},"error":{"phase":"spec","type":"T","message":"m"}}`},
			want:  "error recorded without expectError",
		},
		{
			name:  "a reflection mark on a record that was not refused",
			lines: []string{`{"id":"a","op":"chainr","fixture":"f","input":{},"spec":[],"expected":{},"reflection":true}`},
			want:  "reflection without expectError",
		},
		{
			name:  "a phase that does not exist",
			lines: []string{`{"id":"a","op":"shift","fixture":"f","input":{},"spec":{},"expectError":true,"error":{"phase":"load","type":"T","message":"m"}}`},
			want:  "neither spec nor transform",
		},
		{
			name:  "no id",
			lines: []string{`{"op":"shift","fixture":"f","input":{},"spec":{},"expected":{}}`},
			want:  "record without an id",
		},
		{
			name:  "no op",
			lines: []string{`{"id":"a","fixture":"f","input":{},"spec":{},"expected":{}}`},
			want:  "record without an op",
		},
		{
			name: "duplicate id",
			lines: []string{
				`{"id":"a","op":"shift","fixture":"f","input":{},"spec":{},"expected":{}}`,
				`{"id":"a","op":"shift","fixture":"g","input":{},"spec":{},"expected":{}}`,
			},
			want: "duplicate id",
		},
		{
			name:  "malformed",
			lines: []string{`{"id":"a",`},
			want:  "golden:",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := writeCorpus(t, test.lines...)
			_, err := Load(path)
			if err == nil {
				t.Fatal("want an error: a corpus this package cannot read is not a passing corpus")
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Errorf("error = %q, want it to mention %q", err, test.want)
			}
		})
	}
}

func TestLoadSkipsBlankLines(t *testing.T) {
	path := writeCorpus(t,
		``,
		`{"id":"a","op":"shift","fixture":"f","input":{},"spec":{},"expected":{}}`,
		``,
	)
	records, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 {
		t.Fatalf("got %d records, want 1", len(records))
	}
}

func findRecord(t *testing.T, id string) *Record {
	t.Helper()
	records, err := Load(corpusPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range records {
		if record.ID == id {
			return record
		}
	}
	t.Fatalf("no record %q in the corpus", id)
	return nil
}

func loadOne(t *testing.T, line string) *Record {
	t.Helper()
	records, err := Load(writeCorpus(t, line))
	if err != nil {
		t.Fatal(err)
	}
	return records[0]
}

func writeCorpus(t *testing.T, lines ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "golden.jsonl")
	body := strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func numberLiterals(value any) []string {
	var out []string
	switch typed := value.(type) {
	case *doc.Object:
		for _, key := range typed.Keys() {
			child, _ := typed.Get(key)
			out = append(out, numberLiterals(child)...)
		}
	case *doc.Array:
		for _, child := range typed.Items() {
			out = append(out, numberLiterals(child)...)
		}
	case json.Number:
		out = append(out, string(typed))
	}
	return out
}
