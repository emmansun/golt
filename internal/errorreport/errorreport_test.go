package errorreport

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/mapping"
)

func TestValidFormat(t *testing.T) {
	if !ValidFormat(FormatText) || !ValidFormat(FormatJSON) {
		t.Error("ValidFormat rejected text or json")
	}
	for _, format := range []string{"", "xml", "JSON", "Text"} {
		if ValidFormat(format) {
			t.Errorf("ValidFormat(%q) reported true", format)
		}
	}
}

func TestWriteText(t *testing.T) {
	var out bytes.Buffer
	err := errors.New("bad flag")
	Write(&out, "goltmap", FormatText, CodeUsage, err)
	if got, want := out.String(), "goltmap: bad flag\n"; got != want {
		t.Errorf("text output is %q, want %q", got, want)
	}

	_, mappingErr := mapping.CompileJSON([]byte(`{"rules": [{"to": "b", "fn": "nope", "from": "a"}]}`))
	out.Reset()
	Write(&out, "golttrace", FormatText, CodeMapping, mappingErr)
	if got, want := out.String(), "golttrace: "+mappingErr.Error()+"\n"; got != want {
		t.Errorf("structured text output is %q, want %q", got, want)
	}
}

func TestWriteJSONPlainError(t *testing.T) {
	var out bytes.Buffer
	Write(&out, "goltmap", FormatJSON, CodeUsage, errors.New(`a < b & "c"`))
	if got, want := out.String(), "{\"error\":{\"code\":\"usage\",\"message\":\"a < b & \\\"c\\\"\"}}\n"; got != want {
		t.Errorf("json output is %q, want %q", got, want)
	}
	var payload struct {
		Error Detail `json:"error"`
	}
	if err := json.Unmarshal(out.Bytes(), &payload); err != nil {
		t.Fatalf("decoding the json output: %v", err)
	}
	if payload.Error.Code != CodeUsage || payload.Error.Message != `a < b & "c"` {
		t.Errorf("decoded payload is %+v", payload.Error)
	}
	if payload.Error.Rule != nil || payload.Error.Path != "" || payload.Error.Lookup != "" || payload.Error.Template != "" || payload.Error.Fixture != "" {
		t.Errorf("decoded payload has unexpected fields: %+v", payload.Error)
	}
}

func TestWriteJSONStructuredMappingError(t *testing.T) {
	_, compileErr := mapping.CompileJSON([]byte(`{"rules": [{"from": "a", "to": "b", "lookup": "nope", "unknown": "keep"}]}`))
	var out bytes.Buffer
	Write(&out, "goltmap", FormatJSON, CodeMapping, compileErr)
	var payload struct {
		Error Detail `json:"error"`
	}
	if err := json.Unmarshal(out.Bytes(), &payload); err != nil {
		t.Fatalf("decoding the json output: %v", err)
	}
	detail := payload.Error
	if detail.Code != mapping.CodeInvalidRule {
		t.Errorf("code is %q, want %q", detail.Code, mapping.CodeInvalidRule)
	}
	if detail.Message != compileErr.Error() {
		t.Errorf("message is %q, want %q", detail.Message, compileErr.Error())
	}
	if detail.Rule == nil || *detail.Rule != 0 {
		t.Errorf("rule is %v, want 0", detail.Rule)
	}
	if detail.Path != "$.rules[0].lookup" {
		t.Errorf("path is %q, want %q", detail.Path, "$.rules[0].lookup")
	}
	if detail.Lookup != "nope" {
		t.Errorf("lookup is %q, want %q", detail.Lookup, "nope")
	}

	_, templateErr := mapping.CompileJSON([]byte(`{"templates": {"x": {"rules": [{"from": "a", "to": "b"}]}}, "rules": [{"expand": "y"}]}`))
	out.Reset()
	Write(&out, "goltmap", FormatJSON, CodeMapping, templateErr)
	if err := json.Unmarshal(out.Bytes(), &payload); err != nil {
		t.Fatalf("decoding the template json output: %v", err)
	}
	if payload.Error.Code != mapping.CodeInvalidTemplate || payload.Error.Template != "y" {
		t.Errorf("template detail is %+v, want invalid-template for template y", payload.Error)
	}

	table, err := golt.Decode([]byte(`{"rules": [{"from": "a", "to": "x"}]}`))
	if err != nil {
		t.Fatalf("decoding the table: %v", err)
	}
	_, fixtureErr := mapping.RunFixtures(table, []mapping.Fixture{
		{Name: "a", Input: map[string]any{}},
		{Name: "a", Input: map[string]any{}},
	})
	out.Reset()
	Write(&out, "goltmap", FormatJSON, CodeMapping, fixtureErr)
	if err := json.Unmarshal(out.Bytes(), &payload); err != nil {
		t.Fatalf("decoding the fixture json output: %v", err)
	}
	if payload.Error.Code != mapping.CodeInvalidFixture || payload.Error.Fixture != "a" {
		t.Errorf("fixture detail is %+v, want invalid-fixture for fixture a", payload.Error)
	}
}

func TestNewDetailFallbacks(t *testing.T) {
	plain := NewDetail(CodeIO, errors.New("open failed"))
	if plain.Code != CodeIO || plain.Message != "open failed" {
		t.Errorf("plain detail is %+v", plain)
	}
	noCode := &mapping.Error{Message: "unexpected field", Path: "$.rules[0].x"}
	detail := NewDetail(CodeMapping, noCode)
	if detail.Code != CodeMapping {
		t.Errorf("code is %q, want fallback %q", detail.Code, CodeMapping)
	}
	if detail.Path != "$.rules[0].x" {
		t.Errorf("path is %q, want the structured path", detail.Path)
	}
}

func TestPrescan(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"none", nil, FormatText},
		{"separate value", []string{"-table", "t.json", "-error-format", "json"}, FormatJSON},
		{"single dash equals", []string{"-error-format=json"}, FormatJSON},
		{"double dash separate", []string{"--error-format", "json"}, FormatJSON},
		{"double dash equals", []string{"--error-format=json"}, FormatJSON},
		{"unknown value", []string{"-error-format", "xml"}, FormatText},
		{"unknown value equals", []string{"-error-format=xml"}, FormatText},
		{"last value wins text", []string{"-error-format", "json", "-error-format", "text"}, FormatText},
		{"last value wins json", []string{"-error-format", "text", "--error-format=json"}, FormatJSON},
		{"missing value", []string{"-error-format"}, FormatText},
		{"double dash stops scanning", []string{"--", "-error-format", "json"}, FormatText},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := Prescan(test.args); got != test.want {
				t.Errorf("Prescan(%q) is %q, want %q", test.args, got, test.want)
			}
		})
	}
}

func TestFormatJSONStaysOnOneLine(t *testing.T) {
	var out bytes.Buffer
	Write(&out, "goltmap", FormatJSON, CodeMapping, errors.New("line one\nline two"))
	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if len(lines) != 1 {
		t.Errorf("json output has %d lines, want 1: %q", len(lines), out.String())
	}
}
