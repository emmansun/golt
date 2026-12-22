package mapping

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// requireStructured asserts that err is a structured mapping error whose text
// still matches the message it carries, and returns it for field checks.
func requireStructured(t *testing.T, err error) *Error {
	t.Helper()
	if err == nil {
		t.Fatal("error is nil, want a structured mapping error")
	}
	structured, ok := AsError(err)
	if !ok {
		t.Fatalf("error %v (%T) is not a *mapping.Error", err, err)
	}
	if err.Error() != structured.Message {
		t.Errorf("Error() is %q, want the structured message %q", err.Error(), structured.Message)
	}
	return structured
}

// checkStructured compares the fields a structured error case expects. A nil
// wantRule expects no rule, and an empty string skips that field.
func checkStructured(t *testing.T, structured *Error, code string, rule int, path, lookup, template string) {
	t.Helper()
	if structured.Code != code {
		t.Errorf("code is %q, want %q", structured.Code, code)
	}
	if rule < 0 {
		if structured.Rule != nil {
			t.Errorf("rule is %d, want none", *structured.Rule)
		}
	} else if structured.Rule == nil {
		t.Errorf("rule is nil, want %d", rule)
	} else if *structured.Rule != rule {
		t.Errorf("rule is %d, want %d", *structured.Rule, rule)
	}
	if path != "" && structured.Path != path {
		t.Errorf("path is %q, want %q", structured.Path, path)
	}
	if structured.Lookup != lookup {
		t.Errorf("lookup is %q, want %q", structured.Lookup, lookup)
	}
	if structured.Template != template {
		t.Errorf("template is %q, want %q", structured.Template, template)
	}
}

func TestAsErrorAndUnwrap(t *testing.T) {
	if _, ok := AsError(nil); ok {
		t.Error("AsError(nil) reported true")
	}
	if _, ok := AsError(errors.New("plain")); ok {
		t.Error("AsError(plain) reported true")
	}
	_, err := CompileJSON([]byte("{"))
	structured := requireStructured(t, err)
	if errors.Unwrap(structured) == nil {
		t.Error("decode error has no cause, want the decode failure under it")
	}
	wrapped := fmt.Errorf("context: %w", structured)
	found, ok := AsError(wrapped)
	if !ok || found != structured {
		t.Errorf("AsError(wrapped) is %v, %t, want the original error", found, ok)
	}
	var target *Error
	if !errors.As(wrapped, &target) || target != structured {
		t.Errorf("errors.As(wrapped) is %v, want the original error", target)
	}
	if errors.Unwrap(structured).Error() == "" {
		t.Error("wrapped cause has an empty message")
	}
}

func TestDecodeEntryPointErrors(t *testing.T) {
	tests := []struct {
		name    string
		run     func() error
		message string
	}{
		{"CompileJSON", func() error { _, err := CompileJSON([]byte("{")); return err }, "mapping: decoding table:"},
		{"ChainJSON", func() error { _, err := ChainJSON([]byte("{")); return err }, "mapping: decoding table:"},
		{"ComposeJSON", func() error { _, _, err := ComposeJSON([]byte("{")); return err }, "mapping: decoding fragments:"},
		{"DiffJSON before", func() error { _, err := DiffJSON([]byte("{"), []byte("{}")); return err }, "mapping: decoding before table:"},
		{"DiffJSON after", func() error { _, err := DiffJSON([]byte("{}"), []byte("{")); return err }, "mapping: decoding after table:"},
		{"ExplainJSON", func() error { _, err := ExplainJSON([]byte("{")); return err }, "mapping: decoding table:"},
		{"GraphJSON", func() error { _, err := GraphJSON([]byte("{")); return err }, "mapping: decoding table:"},
		{"WitnessesJSON", func() error { _, err := WitnessesJSON([]byte("{"), nil); return err }, "mapping: decoding table:"},
		{"RunFixturesJSON", func() error { _, err := RunFixturesJSON([]byte("{"), nil); return err }, "mapping: decoding table:"},
		{"AffectedFixturesJSON before", func() error {
			_, err := AffectedFixturesJSON([]byte("{"), []byte("{}"), nil)
			return err
		}, "mapping: decoding before table:"},
		{"AffectedFixturesJSON after", func() error {
			_, err := AffectedFixturesJSON([]byte("{}"), []byte("{"), nil)
			return err
		}, "mapping: decoding after table:"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := test.run()
			if err == nil {
				t.Fatal("malformed JSON was accepted")
			}
			structured := requireStructured(t, err)
			checkStructured(t, structured, CodeDecode, -1, "", "", "")
			if !strings.HasPrefix(err.Error(), test.message) {
				t.Errorf("message is %q, want prefix %q", err.Error(), test.message)
			}
		})
	}
}

func TestTableAndRuleErrorFields(t *testing.T) {
	tests := []struct {
		name         string
		table        string
		code         string
		rule         int
		path         string
		lookup       string
		template     string
		wantContains string
	}{
		{
			name: "table is not an object", table: `[]`,
			code: CodeInvalidTable, rule: -1, path: "$", wantContains: "mapping table must be a JSON object",
		},
		{
			name: "table needs rules", table: `{}`,
			code: CodeInvalidTable, rule: -1, path: "$.rules", wantContains: `needs a "rules" member`,
		},
		{
			name: "table rejects extra field", table: `{"rules": [{"from": "a", "to": "b"}], "x": 1}`,
			code: CodeInvalidTable, rule: -1, path: "$.x", wantContains: `unexpected field "x"`,
		},
		{
			name: "metadata must be a string", table: `{"title": 1, "rules": [{"from": "a", "to": "b"}]}`,
			code: CodeInvalidTable, rule: -1, path: "$.title", wantContains: `"title" must be a string`,
		},
		{
			name: "mode must be known", table: `{"mode": "fast", "rules": [{"from": "a", "to": "b"}]}`,
			code: CodeInvalidTable, rule: -1, path: "$.mode", wantContains: `must be "runtime" or "stock"`,
		},
		{
			name: "dedupe needs stock mode", table: `{"dedupe": true, "rules": [{"from": "a", "to": "b"}]}`,
			code: CodeInvalidTable, rule: -1, path: "$.dedupe", wantContains: `is only allowed with "mode": "stock"`,
		},
		{
			name: "lookups must be an object", table: `{"lookups": [], "rules": [{"from": "a", "to": "b"}]}`,
			code: CodeInvalidTable, rule: -1, path: "$.lookups", wantContains: `"lookups" must be an object`,
		},
		{
			name: "templates must be an object", table: `{"templates": [], "rules": [{"from": "a", "to": "b"}]}`,
			code: CodeInvalidTable, rule: -1, path: "$.templates", wantContains: `"templates" must be an object`,
		},
		{
			name: "table needs a producing rule", table: `{"rules": [{"to": "a", "default": 1}]}`,
			code: CodeInvalidTable, rule: -1, path: "$.rules", wantContains: "needs at least one rule that maps",
		},
		{
			name: "rule is not an object", table: `{"rules": [1]}`,
			code: CodeInvalidRule, rule: 0, path: "$.rules[0]", wantContains: "rule 0: expected an object",
		},
		{
			name: "unknown rule shape", table: `{"rules": [{"from": "a"}]}`,
			code: CodeInvalidRule, rule: 0, path: "$.rules[0]", wantContains: `expected {"from", "to"}`,
		},
		{
			name: "drop rejects extra field", table: `{"rules": [{"from": "a", "drop": true, "to": "b"}]}`,
			code: CodeInvalidRule, rule: 0, path: "$.rules[0].to", wantContains: `unexpected field "to"`,
		},
		{
			name: "drop must be true", table: `{"rules": [{"from": "a", "drop": false}]}`,
			code: CodeInvalidRule, rule: 0, path: "$.rules[0].drop", wantContains: `"drop" must be true`,
		},
		{
			name: "default target may not have wildcards", table: `{"rules": [{"from": "x", "to": "y"}, {"to": "a[]", "default": 1}]}`,
			code: CodeInvalidRule, rule: 1, path: "$.rules[1].to", wantContains: "may not contain []",
		},
		{
			name: "default value must be scalar", table: `{"rules": [{"from": "x", "to": "y"}, {"to": "a", "default": {"n": 1}}]}`,
			code: CodeInvalidRule, rule: 1, path: "$.rules[1].default", wantContains: `"default" must be a string, number or boolean`,
		},
		{
			name: "unknown function", table: `{"rules": [{"to": "b", "fn": "nope", "from": "a"}]}`,
			code: CodeInvalidRule, rule: 0, path: "$.rules[0].fn", wantContains: `unknown function "nope"`,
		},
		{
			name: "function needs from or args", table: `{"rules": [{"to": "b", "fn": "toUpper"}]}`,
			code: CodeInvalidRule, rule: 0, path: "$.rules[0]", wantContains: `needs exactly one of "from" and "args"`,
		},
		{
			name: "args must be an array", table: `{"rules": [{"to": "b", "fn": "concat", "args": "x"}]}`,
			code: CodeInvalidRule, rule: 0, path: "$.rules[0].args", wantContains: `"args" must be an array`,
		},
		{
			name: "argument is not an object", table: `{"rules": [{"to": "b", "fn": "concat", "args": [1]}]}`,
			code: CodeInvalidRule, rule: 0, path: "$.rules[0].args[0]", wantContains: "argument 0: expected an object",
		},
		{
			name: "argument rejects extra field", table: `{"rules": [{"to": "b", "fn": "concat", "args": [{"value": "x", "x": 1}]}]}`,
			code: CodeInvalidRule, rule: 0, path: "$.rules[0].args[0].x", wantContains: `argument 0: unexpected field "x"`,
		},
		{
			name: "argument value must be scalar", table: `{"rules": [{"to": "b", "fn": "concat", "args": [{"value": {"a": 1}}]}]}`,
			code: CodeInvalidRule, rule: 0, path: "$.rules[0].args[0].value", wantContains: `"value" must be a string`,
		},
		{
			name: "argument wildcards must match", table: `{"rules": [{"to": "a[].b", "fn": "concat", "args": [{"from": "c[].d[]"}]}]}`,
			code: CodeInvalidRule, rule: 0, path: "$.rules[0].args[0]", wantContains: `argument 0: source "c[].d[]" has 2 []`,
		},
		{
			name: "from path must be a string", table: `{"rules": [{"from": 1, "to": "b"}]}`,
			code: CodeInvalidPath, rule: 0, path: "$.rules[0].from", wantContains: "from must be a string path",
		},
		{
			name: "from path rejects whitespace", table: `{"rules": [{"from": "a b", "to": "c"}]}`,
			code: CodeInvalidPath, rule: 0, path: "$.rules[0].from", wantContains: `segment "a b" contains whitespace`,
		},
		{
			name: "argument path is invalid", table: `{"rules": [{"to": "b", "fn": "concat", "args": [{"from": "a..b"}]}]}`,
			code: CodeInvalidPath, rule: 0, path: "$.rules[0].args[0].from", wantContains: `argument 0 from "a..b"`,
		},
		{
			name: "string constant rejects single quote", table: `{"rules": [{"from": "a", "to": "x"}, {"to": "y", "fn": "concat", "args": [{"value": "it's"}, {"from": "a"}]}]}`,
			code: CodeInvalidRule, rule: 1, path: "$.rules[1].args[0].value", wantContains: "argument 0: a string constant may not contain a single quote",
		},
		{
			name: "target written twice", table: `{"rules": [{"from": "a", "to": "x"}, {"from": "b", "to": "x"}]}`,
			code: CodeRuleConflict, rule: 1, path: "$.rules[1]", wantContains: `target "x" is already written by rule 0`,
		},
		{
			name: "source under a mapped leaf", table: `{"rules": [{"from": "a", "to": "x"}, {"from": "a.b", "to": "y"}]}`,
			code: CodeRuleConflict, rule: 1, path: "$.rules[1]", wantContains: `source "a.b" is under rule 0's source "a"`,
		},
		{
			name: "target default twice", table: `{"rules": [{"from": "a", "to": "x"}, {"to": "x", "default": 1}, {"to": "x", "default": 2}]}`,
			code: CodeRuleConflict, rule: 2, path: "$.rules[2]", wantContains: `target "x" already has a default from rule 1`,
		},
		{
			name: "drop a mapped source", table: `{"rules": [{"from": "a", "to": "x"}, {"from": "a", "drop": true}]}`,
			code: CodeRuleConflict, rule: 1, path: "$.rules[1]", wantContains: `cannot drop source "a"`,
		},
		{
			name: "lookup rule names an unknown table", table: `{"rules": [{"from": "a", "to": "b", "lookup": "nope", "unknown": "keep"}]}`,
			code: CodeInvalidRule, rule: 0, path: "$.rules[0].lookup", lookup: "nope", wantContains: `unknown lookup table "nope"`,
		},
		{
			name: "lookup rule rejects extra field", table: `{"lookups": {"t": {"entries": {"a": "b"}}}, "rules": [{"from": "a", "to": "b", "lookup": "t", "unknown": "keep", "x": 1}]}`,
			code: CodeInvalidRule, rule: 0, path: "$.rules[0].x", wantContains: `unexpected field "x"`,
		},
		{
			name: "lookup rule needs unknown", table: `{"lookups": {"t": {"entries": {"a": "b"}}}, "rules": [{"from": "a", "to": "b", "lookup": "t"}]}`,
			code: CodeInvalidRule, rule: 0, path: "$.rules[0].unknown", wantContains: `needs "unknown"`,
		},
		{
			name: "lookup entries cannot be empty", table: `{"lookups": {"t": {"entries": {}}}, "rules": [{"from": "a", "to": "b"}]}`,
			code: CodeInvalidLookup, rule: -1, path: "$.lookups.t.entries", lookup: "t", wantContains: `"entries" must not be empty`,
		},
		{
			name: "lookup name must be an identifier", table: `{"lookups": {"bad-name": {"entries": {"a": "b"}}}, "rules": [{"from": "a", "to": "b"}]}`,
			code: CodeInvalidLookup, rule: -1, path: `$.lookups["bad-name"]`, lookup: "bad-name", wantContains: "is not a valid identifier",
		},
		{
			name: "lookup entry value must be scalar", table: `{"lookups": {"t": {"entries": {"a": {"n": 1}}}}, "rules": [{"from": "a", "to": "b"}]}`,
			code: CodeInvalidLookup, rule: -1, path: "$.lookups.t.entries.a", lookup: "t", wantContains: `entry "a": value must be a string, number or boolean`,
		},
		{
			name: "lookup normalize step must be known", table: `{"lookups": {"t": {"entries": {"a": "b"}, "normalize": ["trim", "nope"]}}, "rules": [{"from": "a", "to": "b"}]}`,
			code: CodeInvalidLookup, rule: -1, path: "$.lookups.t.normalize[1]", lookup: "t", wantContains: `normalize step 1 is "nope"`,
		},
		{
			name: "reverseOf names an unknown table", table: `{"lookups": {"r": {"reverseOf": "missing"}}, "rules": [{"from": "a", "to": "b"}]}`,
			code: CodeInvalidLookup, rule: -1, path: "$.lookups.r.reverseOf", lookup: "r", wantContains: `"reverseOf" names unknown lookup table "missing"`,
		},
		{
			name: "lookup must be used", table: `{"lookups": {"t": {"entries": {"a": "b"}}}, "rules": [{"from": "a", "to": "b"}]}`,
			code: CodeInvalidLookup, rule: -1, path: "$.lookups.t", lookup: "t", wantContains: "is not used by any rule or reverseOf",
		},
		{
			name: "stock lookup cannot normalize", table: `{"mode": "stock", "lookups": {"t": {"entries": {"a": "b"}, "normalize": ["trim"]}}, "rules": [{"from": "a", "to": "b", "lookup": "t", "unknown": "keep"}]}`,
			code: CodeInvalidRule, rule: 0, path: "$.rules[0]", lookup: "t", wantContains: `stock lookup "t" cannot normalize`,
		},
		{
			name: "template name must be an identifier", table: `{"templates": {"bad-name": {"rules": [{"from": "a", "to": "b"}]}}, "rules": [{"from": "a", "to": "b"}]}`,
			code: CodeInvalidTemplate, rule: -1, path: `$.templates["bad-name"]`, template: "bad-name", wantContains: "is not a valid identifier",
		},
		{
			name: "template must be an object", table: `{"templates": {"x": 1}, "rules": [{"from": "a", "to": "b"}]}`,
			code: CodeInvalidTemplate, rule: -1, path: "$.templates.x", template: "x", wantContains: "expected an object",
		},
		{
			name: "template rejects extra field", table: `{"templates": {"x": {"rules": [{"from": "a", "to": "b"}], "other": 1}}, "rules": [{"expand": "x"}]}`,
			code: CodeInvalidTemplate, rule: -1, path: "$.templates.x.other", template: "x", wantContains: `unexpected field "other"`,
		},
		{
			name: "template rules must not be empty", table: `{"templates": {"x": {"rules": []}}, "rules": [{"expand": "x"}]}`,
			code: CodeInvalidTemplate, rule: -1, path: "$.templates.x.rules", template: "x", wantContains: `"rules" must not be empty`,
		},
		{
			name: "template parameter declared twice", table: `{"templates": {"x": {"params": ["a", "a"], "rules": [{"from": "{a}", "to": "b"}]}}, "rules": [{"expand": "x", "with": {"a": "v"}}]}`,
			code: CodeInvalidTemplate, rule: -1, path: "$.templates.x.params[1]", template: "x", wantContains: `parameter "a" is declared twice`,
		},
		{
			name: "template rule must be an object", table: `{"templates": {"x": {"rules": [1]}}, "rules": [{"expand": "x"}]}`,
			code: CodeInvalidTemplate, rule: -1, path: "$.templates.x.rules[0]", template: "x", wantContains: "rule 0: expected an object",
		},
		{
			name: "placeholder must name a declared parameter", table: `{"templates": {"x": {"params": ["a"], "rules": [{"from": "{b}", "to": "y"}]}}, "rules": [{"expand": "x", "with": {"a": "v"}}]}`,
			code: CodeInvalidTemplate, rule: -1, path: "$.templates.x.rules[0].from", template: "x", wantContains: "placeholder {b} does not name a declared parameter",
		},
		{
			name: "declared template parameter must be used", table: `{"templates": {"x": {"params": ["a"], "rules": [{"from": "a", "to": "b"}]}}, "rules": [{"expand": "x", "with": {"a": "v"}}]}`,
			code: CodeInvalidTemplate, rule: -1, path: "$.templates.x", template: "x", wantContains: `parameter "a" is not used by any rule`,
		},
		{
			name: "template must be used", table: `{"templates": {"x": {"rules": [{"from": "a", "to": "b"}]}}, "rules": [{"from": "a", "to": "b"}]}`,
			code: CodeInvalidTemplate, rule: -1, path: "$.templates.x", template: "x", wantContains: "is not used by any expand rule",
		},
		{
			name: "expand names an unknown template", table: `{"templates": {"x": {"rules": [{"from": "a", "to": "b"}]}}, "rules": [{"expand": "y"}]}`,
			code: CodeInvalidTemplate, rule: 0, path: "$.rules[0].expand", template: "y", wantContains: `unknown template "y"`,
		},
		{
			name: "expand rejects extra field", table: `{"templates": {"x": {"rules": [{"from": "a", "to": "b"}]}}, "rules": [{"expand": "x", "to": "c"}]}`,
			code: CodeInvalidTemplate, rule: 0, path: "$.rules[0].to", wantContains: `unexpected field "to"`,
		},
		{
			name: "expand with must be an object", table: `{"templates": {"x": {"params": ["a"], "rules": [{"from": "{a}", "to": "b"}]}}, "rules": [{"expand": "x", "with": "v"}]}`,
			code: CodeInvalidTemplate, rule: 0, path: "$.rules[0].with", template: "x", wantContains: `"with" must be an object`,
		},
		{
			name: "expand rejects an undeclared parameter", table: `{"templates": {"x": {"params": ["a"], "rules": [{"from": "{a}", "to": "b"}]}}, "rules": [{"expand": "x", "with": {"a": "v", "b": "w"}}]}`,
			code: CodeInvalidTemplate, rule: 0, path: "$.rules[0].with.b", template: "x", wantContains: `template has no parameter "b"`,
		},
		{
			name: "expand needs every parameter", table: `{"templates": {"x": {"params": ["a"], "rules": [{"from": "{a}", "to": "b"}]}}, "rules": [{"expand": "x"}]}`,
			code: CodeInvalidTemplate, rule: 0, path: "$.rules[0]", template: "x", wantContains: `missing parameter "a"`,
		},
		{
			name: "expand parameter value must be a string", table: `{"templates": {"x": {"params": ["a"], "rules": [{"from": "{a}", "to": "b"}]}}, "rules": [{"expand": "x", "with": {"a": 1}}]}`,
			code: CodeInvalidTemplate, rule: 0, path: "$.rules[0].with.a", template: "x", wantContains: `parameter "a" must be a string`,
		},
		{
			name: "expanded rule goes through path validation", table: `{"templates": {"x": {"params": ["p"], "rules": [{"from": "{p}", "to": "b"}]}}, "rules": [{"expand": "x", "with": {"p": "a b"}}]}`,
			code: CodeInvalidPath, rule: 0, path: "$.rules[0].from", template: "x", wantContains: `from "a b" segment "a b" contains whitespace`,
		},
		{
			name: "expanded rules share target checks", table: `{"templates": {"x": {"params": ["p"], "rules": [{"from": "{p}", "to": "b"}]}}, "rules": [{"expand": "x", "with": {"p": "a"}}, {"expand": "x", "with": {"p": "c"}}]}`,
			code: CodeRuleConflict, rule: 1, path: "$.rules[1]", template: "x", wantContains: `target "b" is already written by rule 0`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := ChainJSON([]byte(test.table))
			if err == nil {
				t.Fatalf("compiling %s succeeded, want an error containing %q", test.table, test.wantContains)
			}
			structured := requireStructured(t, err)
			checkStructured(t, structured, test.code, test.rule, test.path, test.lookup, test.template)
			if !strings.Contains(err.Error(), test.wantContains) {
				t.Errorf("message is %q, want it to contain %q", err.Error(), test.wantContains)
			}
		})
	}
}

func TestComposeStructuredErrors(t *testing.T) {
	_, _, err := Compose()
	if err == nil {
		t.Fatal("Compose with no fragments succeeded")
	}
	structured := requireStructured(t, err)
	checkStructured(t, structured, CodeInvalidFragments, -1, "", "", "")
	if !strings.Contains(err.Error(), "needs at least one fragment") {
		t.Errorf("message is %q, want the empty fragments error", err.Error())
	}

	_, _, err = ComposeJSON([]byte(`{}`))
	if err == nil {
		t.Fatal("ComposeJSON accepted a non-array")
	}
	structured = requireStructured(t, err)
	checkStructured(t, structured, CodeInvalidFragments, -1, "$", "", "")
	if !strings.Contains(err.Error(), "fragments must be a JSON array") {
		t.Errorf("message is %q, want the array error", err.Error())
	}

	_, _, err = ComposeJSON([]byte(`[1]`))
	if err == nil {
		t.Fatal("ComposeJSON accepted a scalar fragment")
	}
	structured = requireStructured(t, err)
	checkStructured(t, structured, CodeInvalidFragments, -1, "$[0]", "", "")
	if !strings.Contains(err.Error(), "fragment 0: expected a mapping table object or a chainr spec array") {
		t.Errorf("message is %q, want the fragment shape error", err.Error())
	}

	_, _, err = ComposeJSON([]byte(`[[]]`))
	if err == nil {
		t.Fatal("ComposeJSON accepted an empty chainr spec fragment")
	}
	structured = requireStructured(t, err)
	checkStructured(t, structured, CodeInvalidFragments, -1, "$[0]", "", "")
	if !strings.Contains(err.Error(), "fragment 0: chainr spec must not be empty") {
		t.Errorf("message is %q, want the empty spec error", err.Error())
	}

	_, _, err = ComposeJSON([]byte(`[{"rules": [{"from": "a..b", "to": "x"}]}]`))
	if err == nil {
		t.Fatal("ComposeJSON accepted a fragment with an invalid path")
	}
	structured = requireStructured(t, err)
	checkStructured(t, structured, CodeInvalidPath, 0, "$[0].rules[0].from", "", "")
	if !strings.Contains(err.Error(), "mapping: fragment 0: mapping: rule 0:") {
		t.Errorf("message is %q, want the fragment and rule context", err.Error())
	}
}

func TestDiffAndFixtureStructuredErrors(t *testing.T) {
	valid := mustDecodeJSON(t, `{"rules": [{"from": "a", "to": "x"}]}`)
	conflict := mustDecodeJSON(t, `{"rules": [{"from": "a", "to": "x"}, {"from": "b", "to": "x"}]}`)
	missingRules := mustDecodeJSON(t, `{}`)

	_, err := Diff(conflict, valid)
	if err == nil {
		t.Fatal("Diff accepted a conflicting before table")
	}
	structured := requireStructured(t, err)
	checkStructured(t, structured, CodeRuleConflict, 1, "$.rules[1]", "", "")
	if !strings.HasSuffix(err.Error(), " (in before table)") {
		t.Errorf("message is %q, want the before table suffix", err.Error())
	}

	_, err = Diff(valid, missingRules)
	if err == nil {
		t.Fatal("Diff accepted an after table without rules")
	}
	structured = requireStructured(t, err)
	checkStructured(t, structured, CodeInvalidTable, -1, "$.rules", "", "")
	if !strings.HasSuffix(err.Error(), " (in after table)") {
		t.Errorf("message is %q, want the after table suffix", err.Error())
	}

	_, err = AffectedFixtures(conflict, valid, []Fixture{{Name: "one", Input: map[string]any{"a": 1}}})
	if err == nil {
		t.Fatal("AffectedFixtures accepted a conflicting before table")
	}
	structured = requireStructured(t, err)
	checkStructured(t, structured, CodeRuleConflict, 1, "$.rules[1]", "", "")
	if !strings.HasSuffix(err.Error(), " (in before table)") {
		t.Errorf("message is %q, want the before table suffix", err.Error())
	}

	_, err = Witnesses(valid, []Fixture{{Name: "a", Input: map[string]any{}}, {Name: "a", Input: map[string]any{}}})
	if err == nil {
		t.Fatal("Witnesses accepted duplicate fixture names")
	}
	structured = requireStructured(t, err)
	checkStructured(t, structured, CodeInvalidFixture, -1, "", "", "")
	if structured.Fixture != "a" {
		t.Errorf("fixture is %q, want %q", structured.Fixture, "a")
	}

	_, err = AffectedFixtures(valid, valid, []Fixture{{Name: "a", Input: map[string]any{}}, {Name: "a", Input: map[string]any{}}})
	if err == nil {
		t.Fatal("AffectedFixtures accepted duplicate fixture names")
	}
	structured = requireStructured(t, err)
	checkStructured(t, structured, CodeInvalidFixture, -1, "", "", "")
	if structured.Fixture != "a" {
		t.Errorf("fixture is %q, want %q", structured.Fixture, "a")
	}
}

func TestNestPath(t *testing.T) {
	tests := []struct {
		path   string
		prefix string
		want   string
	}{
		{"$", "$[2]", "$[2]"},
		{"$.rules[0].from", "$[2]", "$[2].rules[0].from"},
		{"$[1].rules", "$[2]", "$[2][1].rules"},
		{"", "$[2]", ""},
		{"other", "$[2]", "other"},
	}
	for _, test := range tests {
		got := nestPath(&Error{Path: test.path}, test.prefix).Path
		if got != test.want {
			t.Errorf("nestPath(%q, %q) is %q, want %q", test.path, test.prefix, got, test.want)
		}
	}
}

func TestJSONPathHelpers(t *testing.T) {
	memberTests := []struct {
		parent string
		key    string
		want   string
	}{
		{"$", "rules", "$.rules"},
		{"$.lookups", "bad-name", `$.lookups["bad-name"]`},
		{"$.lookups", "a.b", `$.lookups["a.b"]`},
		{"$.rules", "", `$.rules[""]`},
		{"$", "$x", "$.$x"},
	}
	for _, test := range memberTests {
		if got := jsonPathMember(test.parent, test.key); got != test.want {
			t.Errorf("jsonPathMember(%q, %q) is %q, want %q", test.parent, test.key, got, test.want)
		}
	}
	if got := jsonPathIndex("$.rules", 2); got != "$.rules[2]" {
		t.Errorf("jsonPathIndex is %q, want %q", got, "$.rules[2]")
	}
}
