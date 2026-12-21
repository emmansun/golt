package mapping

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/emmansun/golt"
)

// TestMetadataIsExplainedButIgnored: title, description and intent document a
// table for readers. They compile away, so the spec, canonical hash, transform
// output and diff are the same as without them, while Explain reports them.
func TestMetadataIsExplainedButIgnored(t *testing.T) {
	plain := `{"rules": [
		{"from": "order.id", "to": "orderId"},
		{"to": "currency", "default": "USD"}
	]}`
	annotated := `{
		"title": "Order copy",
		"description": "Copies the order id and fills the currency.",
		"intent": "Keep the order id stable across the pipeline",
		"rules": [
			{"from": "order.id", "to": "orderId"},
			{"to": "currency", "default": "USD"}
		]
	}`

	plainSpec, err := Compile(decodeJSON(t, plain))
	if err != nil {
		t.Fatalf("Compile plain: %v", err)
	}
	annotatedSpec, err := Compile(decodeJSON(t, annotated))
	if err != nil {
		t.Fatalf("Compile annotated: %v", err)
	}
	plainJSON, err := golt.CanonicalJSON(plainSpec)
	if err != nil {
		t.Fatalf("CanonicalJSON plain: %v", err)
	}
	annotatedJSON, err := golt.CanonicalJSON(annotatedSpec)
	if err != nil {
		t.Fatalf("CanonicalJSON annotated: %v", err)
	}
	if string(plainJSON) != string(annotatedJSON) {
		t.Errorf("metadata changed the compiled spec:\n%s\n%s", plainJSON, annotatedJSON)
	}
	for _, text := range []string{"Order copy", "Copies the order id", "Keep the order id stable"} {
		if strings.Contains(string(annotatedJSON), text) {
			t.Errorf("compiled spec contains metadata text %q", text)
		}
	}
	plainHash, err := golt.CanonicalHash(plainSpec)
	if err != nil {
		t.Fatalf("CanonicalHash plain: %v", err)
	}
	annotatedHash, err := golt.CanonicalHash(annotatedSpec)
	if err != nil {
		t.Fatalf("CanonicalHash annotated: %v", err)
	}
	if plainHash != annotatedHash {
		t.Errorf("metadata changed the canonical hash: %s -> %s", plainHash, annotatedHash)
	}

	diff, err := DiffJSON([]byte(plain), []byte(annotated))
	if err != nil {
		t.Fatalf("DiffJSON: %v", err)
	}
	if !diff.Equal || diff.OptionsChanged || diff.Chain.SpecChanged ||
		len(diff.Rules) != 0 || len(diff.Lookups) != 0 || len(diff.Templates) != 0 {
		t.Errorf("metadata-only diff is %+v, want equal with no changes", diff)
	}

	explanation, err := Explain(decodeJSON(t, annotated))
	if err != nil {
		t.Fatalf("Explain: %v", err)
	}
	want := &TableMetadata{
		Title:       "Order copy",
		Description: "Copies the order id and fills the currency.",
		Intent:      "Keep the order id stable across the pipeline",
	}
	if explanation.Metadata == nil || *explanation.Metadata != *want {
		t.Fatalf("metadata is %+v, want %+v", explanation.Metadata, want)
	}
	text := explanation.Text()
	wantLead := "title: Order copy\ndescription: Copies the order id and fills the currency.\n" +
		"intent: Keep the order id stable across the pipeline\noptions: mode runtime, dedupe false\n"
	if !strings.HasPrefix(text, wantLead) {
		t.Errorf("explain text starts %q, want %q", text, wantLead)
	}
	encoded, err := json.Marshal(explanation)
	if err != nil {
		t.Fatalf("marshal explanation: %v", err)
	}
	if !strings.Contains(string(encoded), `"metadata":{"title":"Order copy"`) {
		t.Errorf("explanation JSON lacks metadata: %s", encoded)
	}

	plainExplanation, err := Explain(decodeJSON(t, plain))
	if err != nil {
		t.Fatalf("Explain plain: %v", err)
	}
	if plainExplanation.Metadata != nil {
		t.Errorf("plain table metadata is %+v, want nil", plainExplanation.Metadata)
	}
	plainEncoded, err := json.Marshal(plainExplanation)
	if err != nil {
		t.Fatalf("marshal plain explanation: %v", err)
	}
	if strings.Contains(string(plainEncoded), `"metadata"`) {
		t.Errorf("plain explanation JSON contains metadata: %s", plainEncoded)
	}
	if !strings.HasPrefix(plainExplanation.Text(), "options: ") {
		t.Errorf("plain explain text is %q", plainExplanation.Text())
	}

	// Empty metadata strings behave like absent metadata.
	empty, err := Explain(decodeJSON(t, `{"title": "", "rules": [{"from": "a", "to": "b"}]}`))
	if err != nil {
		t.Fatalf("Explain with empty title: %v", err)
	}
	if empty.Metadata != nil {
		t.Errorf("empty metadata is %+v, want nil", empty.Metadata)
	}
}

// TestMetadataRejectsWrongTypesAndPositions: the three metadata members must be
// strings at the top level; wrong types and metadata on rules, lookups or
// templates are refused.
func TestMetadataRejectsWrongTypesAndPositions(t *testing.T) {
	rules := `"rules": [{"from": "a", "to": "b"}]`
	wrongTypes := []struct {
		field string
		value string
	}{
		{"title", `2`},
		{"title", `true`},
		{"title", `null`},
		{"title", `{}`},
		{"title", `[]`},
		{"description", `2`},
		{"description", `[]`},
		{"intent", `false`},
		{"intent", `{}`},
	}
	for _, test := range wrongTypes {
		raw := `{"` + test.field + `": ` + test.value + `, ` + rules + `}`
		_, err := CompileJSON([]byte(raw))
		if err == nil {
			t.Errorf("CompileJSON accepted %s: %s", test.field, raw)
			continue
		}
		want := `mapping table "` + test.field + `" must be a string`
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error for %s is %q, want it to contain %q", raw, err, want)
		}
		_, explainErr := ExplainJSON([]byte(raw))
		if explainErr == nil || !strings.Contains(explainErr.Error(), want) {
			t.Errorf("ExplainJSON error for %s is %v, want %q", raw, explainErr, want)
		}
	}

	rejected := []struct {
		name string
		raw  string
		want string
	}{
		{
			"unknown top-level field",
			`{"author": "someone", ` + rules + `}`,
			`unexpected field "author"`,
		},
		{
			"rule metadata",
			`{"rules": [{"from": "a", "to": "b", "description": "copy"}]}`,
			`unexpected field "description"`,
		},
		{
			"lookup metadata",
			`{"lookups": {"country": {"entries": {"US": "United States"}, "description": "names"}},
			  "rules": [{"from": "country", "to": "code", "lookup": "country", "unknown": "drop"}]}`,
			`unexpected field "description"`,
		},
		{
			"template metadata",
			`{"templates": {"pair": {"title": "two copies", "rules": [{"from": "a", "to": "b"}]}},
			  "rules": [{"expand": "pair"}]}`,
			`unexpected field "title"`,
		},
	}
	for _, test := range rejected {
		t.Run(test.name, func(t *testing.T) {
			_, err := CompileJSON([]byte(test.raw))
			if err == nil {
				t.Fatalf("CompileJSON accepted %s", test.name)
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Errorf("error is %q, want it to contain %q", err, test.want)
			}
		})
	}
}
