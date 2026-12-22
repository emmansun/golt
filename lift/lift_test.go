package lift

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/mapping"
	"github.com/emmansun/golt/verify"
)

func specJSON(t *testing.T, tableJSON string) []byte {
	t.Helper()
	spec, err := mapping.CompileJSON([]byte(tableJSON))
	if err != nil {
		t.Fatalf("compiling table: %v", err)
	}
	data, err := json.Marshal(spec)
	if err != nil {
		t.Fatalf("marshaling spec: %v", err)
	}
	return data
}

func proposeJSON(t *testing.T, data []byte) *Proposal {
	t.Helper()
	proposal, err := ProposeJSON(data, Options{})
	if err != nil {
		t.Fatalf("ProposeJSON: %v", err)
	}
	if proposal.SchemaVersion != SchemaVersion {
		t.Fatalf("schemaVersion = %d, want %d", proposal.SchemaVersion, SchemaVersion)
	}
	return proposal
}

func candidateTableJSON(t *testing.T, proposal *Proposal) []byte {
	t.Helper()
	if !proposal.Liftable {
		t.Fatalf("proposal is not liftable:\n%s", proposal.Text())
	}
	if proposal.Candidate == nil {
		t.Fatal("liftable proposal has no candidate")
	}
	data, err := json.Marshal(proposal.Candidate)
	if err != nil {
		t.Fatalf("marshaling candidate: %v", err)
	}
	return data
}

// decodedFixtures turns plain Go fixture inputs into golt documents. A
// transform only walks *golt.Object and *golt.Array values, so a raw map is
// an opaque scalar that every shift leaves unmatched; decoding it through
// JSON keeps the comparison from passing on two identical empty outputs.
func decodedFixtures(t *testing.T, fixtures []verify.Fixture) []verify.Fixture {
	t.Helper()
	decoded := make([]verify.Fixture, len(fixtures))
	for index, fixture := range fixtures {
		data, err := json.Marshal(fixture.Input)
		if err != nil {
			t.Fatalf("marshaling fixture %q: %v", fixture.Name, err)
		}
		value, err := golt.Decode(data)
		if err != nil {
			t.Fatalf("decoding fixture %q: %v", fixture.Name, err)
		}
		decoded[index] = verify.Fixture{Name: fixture.Name, Input: value}
	}
	return decoded
}

func requireVerified(t *testing.T, specData, tableData []byte, fixtures []verify.Fixture) {
	t.Helper()
	comparison, err := verify.CompareJSON(specData, tableData, fixtures)
	if err != nil {
		t.Fatalf("verify.CompareJSON: %v", err)
	}
	if comparison.Gate != verify.GateVerified {
		t.Fatalf("gate = %q, want verified\n%s", comparison.Gate, comparison.Text())
	}
}

func TestProposeLiftsCompiledTables(t *testing.T) {
	cases := []struct {
		name     string
		table    string
		fixtures []verify.Fixture
	}{
		{
			name: "copy-drop-default",
			table: `{"rules": [
				{"from": "a.b", "to": "out.x"},
				{"from": "list[].v", "to": "items[].value"},
				{"from": "list[].v", "to": "all[]"},
				{"from": "secret", "drop": true},
				{"to": "currency", "default": "USD"},
				{"to": "nested.flag", "default": true}
			]}`,
			fixtures: []verify.Fixture{
				{Name: "full", Input: map[string]any{
					"a": map[string]any{"b": 1}, "list": []any{map[string]any{"v": 2}, map[string]any{"v": 3}}, "secret": "x", "nested": map[string]any{},
				}},
				{Name: "empty", Input: map[string]any{}},
			},
		},
		{
			name: "functions",
			table: `{"rules": [
				{"from": "order.amount", "to": "amount", "fn": "toInteger"},
				{"from": "items[].sku", "to": "lines[].code"},
				{"from": "items[].qty", "to": "lines[].quantity", "fn": "toInteger"},
				{"to": "lines[].label", "fn": "concat", "args": [
					{"from": "items[].sku"}, {"value": "-"}, {"from": "items[].unit"}
				]},
				{"to": "total", "fn": "concat", "args": [{"from": "items[].qty"}]},
				{"to": "rows[].label", "fn": "concat", "args": [
					{"from": "items[].sku"}, {"from": "prefix"}, {"value": "#"}
				]},
				{"from": "items[].qty", "to": "rows[].qty", "fn": "toString"}
			]}`,
			fixtures: []verify.Fixture{
				{Name: "rows", Input: map[string]any{
					"order": map[string]any{"amount": "12"},
					"items": []any{
						map[string]any{"sku": "A", "qty": 2, "unit": "kg"},
						map[string]any{"sku": "B", "qty": "3", "unit": "g"},
					},
					"prefix": "p",
				}},
				{Name: "empty", Input: map[string]any{}},
			},
		},
		{
			name: "const-only-function",
			table: `{"rules": [
				{"from": "id", "to": "id"},
				{"to": "greeting", "fn": "concat", "args": [
					{"value": "hello"}, {"value": " "}, {"value": "world"}
				]},
				{"to": "nested.answer", "fn": "concat", "args": [{"value": "42"}]}
			]}`,
			fixtures: []verify.Fixture{
				{Name: "one", Input: map[string]any{"id": "a"}},
				{Name: "none", Input: map[string]any{}},
			},
		},
		{
			name: "stock-lookup-policies",
			table: `{"mode": "stock",
				"lookups": {
					"country": {"entries": {"US": "United States", "FR": "France"}},
					"small": {"entries": {"US": "United States"}}
				},
				"rules": [
					{"from": "origin", "to": "country", "lookup": "country", "unknown": "keep"},
					{"from": "residence", "to": "land", "lookup": "small", "unknown": "drop"},
					{"from": "birth", "to": "home", "lookup": "country", "unknown": "default", "default": "Unknown"}
				]}`,
			fixtures: []verify.Fixture{
				{Name: "known", Input: map[string]any{"origin": "US", "residence": "US", "birth": "FR"}},
				{Name: "unknown", Input: map[string]any{"origin": "DE", "residence": "DE", "birth": "DE"}},
			},
		},
		{
			name: "special-keys",
			table: `{"mode": "stock",
				"lookups": {"codes": {"entries": {"a.b": "x@y", "+1": "~z"}}},
				"rules": [
					{"from": "k", "to": "v", "lookup": "codes", "unknown": "drop"},
					{"from": "name", "to": "plus", "fn": "toLower"},
					{"from": "name", "to": "_out"}
				]}`,
			fixtures: []verify.Fixture{
				{Name: "hit", Input: map[string]any{"k": "a.b", "name": "ABC"}},
				{Name: "miss", Input: map[string]any{"k": "zzz", "name": "ABC"}},
			},
		},
		{
			name: "wildcard-lookup",
			table: `{"mode": "stock",
				"lookups": {"codes": {"entries": {"a": "x", "b": "y"}}},
				"rules": [
					{"from": "items[].code", "to": "lines[].label", "lookup": "codes", "unknown": "drop"},
					{"from": "other[].code", "to": "others[].label", "lookup": "codes", "unknown": "keep"}
				]}`,
			fixtures: []verify.Fixture{
				{Name: "mixed", Input: map[string]any{
					"items": []any{map[string]any{"code": "a"}, map[string]any{"code": "z"}},
					"other": []any{map[string]any{"code": "b"}, map[string]any{"code": "z"}},
				}},
			},
		},
		{
			name: "multi-wildcard",
			table: `{"rules": [
				{"from": "a[][]", "to": "b[][]"},
				{"from": "m[].x", "to": "n[].deep.y"}
			]}`,
			fixtures: []verify.Fixture{
				{Name: "matrix", Input: map[string]any{
					"a": []any{[]any{1, 2}, []any{3}},
					"m": []any{map[string]any{"x": "v"}},
				}},
			},
		},
		{
			name: "dedupe-groups",
			table: `{"mode": "stock", "dedupe": true,
				"lookups": {
					"code": {"entries": {"a": "x", "b": "y"}},
					"country": {"entries": {"US": "United States", "FR": "France"}}
				},
				"rules": [
					{"from": "p", "to": "one", "lookup": "code", "unknown": "keep"},
					{"from": "q", "to": "two", "lookup": "code", "unknown": "keep"},
					{"from": "r", "to": "three", "lookup": "country", "unknown": "default", "default": "Other"},
					{"from": "s", "to": "four", "lookup": "country", "unknown": "default", "default": "Other"},
					{"from": "plain", "to": "copy"},
					{"from": "secret", "drop": true},
					{"to": "currency", "default": "USD"}
				]}`,
			fixtures: []verify.Fixture{
				{Name: "all", Input: map[string]any{"p": "a", "q": "z", "r": "US", "s": "DE", "plain": 1, "secret": 2}},
				{Name: "empty", Input: map[string]any{}},
			},
		},
		{
			name: "dedupe-with-inline-lookup",
			table: `{"mode": "stock", "dedupe": true,
				"lookups": {
					"code": {"entries": {"a": "x", "b": "y"}},
					"solo": {"entries": {"k": "v"}}
				},
				"rules": [
					{"from": "p", "to": "one", "lookup": "code", "unknown": "keep"},
					{"from": "q", "to": "two", "lookup": "code", "unknown": "keep"},
					{"from": "solo", "to": "soloOut", "lookup": "solo", "unknown": "drop"}
				]}`,
			fixtures: []verify.Fixture{
				{Name: "all", Input: map[string]any{"p": "a", "q": "b", "solo": "k"}},
				{Name: "miss", Input: map[string]any{"p": "z", "solo": "z"}},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spec := specJSON(t, tc.table)
			proposal := proposeJSON(t, spec)
			if !proposal.Liftable {
				t.Fatalf("compiled table did not lift:\n%s\ntable:\n%s", proposal.Text(), tc.table)
			}
			if len(proposal.Rejections) != 0 {
				t.Fatalf("liftable proposal carries rejections: %+v", proposal.Rejections)
			}
			if proposal.AdoptionBlock != nil {
				t.Errorf("compiled table lift must not carry an adoption block: %+v", proposal.AdoptionBlock)
			}
			candidate := candidateTableJSON(t, proposal)
			if _, err := mapping.CompileJSON(candidate); err != nil {
				t.Fatalf("candidate table did not compile: %v\ntable: %s", err, candidate)
			}
			requireVerified(t, spec, candidate, decodedFixtures(t, tc.fixtures))
			recompiled, err := mapping.CompileJSON(candidate)
			if err != nil {
				t.Fatalf("recompiling candidate: %v", err)
			}
			recompiledData, err := json.Marshal(recompiled)
			if err != nil {
				t.Fatalf("marshaling recompiled spec: %v", err)
			}
			again := proposeJSON(t, recompiledData)
			if !again.Liftable {
				t.Fatalf("second lift of candidate spec failed:\n%s", again.Text())
			}
			if proposal.Text() == "" || !strings.Contains(proposal.Text(), "liftable: true") {
				t.Fatalf("unexpected text output: %q", proposal.Text())
			}
		})
	}
}

func TestProposeLiftsLegacyConstantDispatch(t *testing.T) {
	cases := []struct {
		name     string
		spec     string
		unknown  string
		fixtures []verify.Fixture
	}{
		{
			name: "drop",
			spec: `[{"operation": "shift", "spec": {
				"status": {
					"Issued": {"#NEW": "action"},
					"Voided": {"#Withdraw": "action"}
				}
			}}]`,
			unknown: "drop",
			fixtures: []verify.Fixture{
				{Name: "issued", Input: map[string]any{"status": "Issued"}},
				{Name: "voided", Input: map[string]any{"status": "Voided"}},
			},
		},
		{
			name: "keep-fallback",
			spec: `[{"operation": "shift", "spec": {
				"status": {
					"Active": {"#(A)": "out.code"},
					"*": {"@(1)": "out.code"}
				}
			}}]`,
			unknown: "keep",
			fixtures: []verify.Fixture{
				{Name: "active", Input: map[string]any{"status": "Active"}},
				{Name: "other", Input: map[string]any{"status": "Other"}},
				{Name: "empty", Input: map[string]any{}},
			},
		},
		{
			name: "default-fallback",
			spec: `[{"operation": "shift", "spec": {
				"status": {
					"Active": {"#A": "out.code"},
					"*": {"#UNKNOWN": "out.code"}
				}
			}}]`,
			unknown: "default",
			fixtures: []verify.Fixture{
				{Name: "active", Input: map[string]any{"status": "Active"}},
				{Name: "other", Input: map[string]any{"status": "Other"}},
				{Name: "empty", Input: map[string]any{}},
			},
		},
		{
			name: "wildcard-source",
			spec: `[{"operation": "shift", "spec": {
				"items": {
					"*": {
						"code": {
							"A": {"#X": "lines[&3].label"},
							"B": {"#Y": "lines[&3].label"}
						}
					}
				}
			}}]`,
			unknown: "drop",
			fixtures: []verify.Fixture{
				{Name: "items", Input: map[string]any{"items": []any{
					map[string]any{"code": "A"},
					map[string]any{"code": "B"},
				}}},
				{Name: "empty", Input: map[string]any{}},
			},
		},
		{
			name: "literal-entry-keys",
			spec: `[{"operation": "shift", "spec": {
				"status": {
					"a.b": {"#V": "out.code"},
					"United States": {"#U": "out.code"}
				}
			}}]`,
			unknown: "drop",
			fixtures: []verify.Fixture{
				{Name: "dot", Input: map[string]any{"status": "a.b"}},
				{Name: "space", Input: map[string]any{"status": "United States"}},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spec := []byte(tc.spec)
			proposal := proposeJSON(t, spec)
			if !proposal.Liftable {
				t.Fatalf("legacy dispatch did not lift:\n%s", proposal.Text())
			}
			if len(proposal.Rejections) != 0 {
				t.Fatalf("liftable proposal carries rejections: %+v", proposal.Rejections)
			}
			candidate := candidateTableJSON(t, proposal)
			var table map[string]any
			if err := json.Unmarshal(candidate, &table); err != nil {
				t.Fatalf("decoding candidate table: %v", err)
			}
			if table["mode"] != "stock" {
				t.Errorf("candidate mode = %v, want stock", table["mode"])
			}
			rules, _ := table["rules"].([]any)
			if len(rules) != 1 {
				t.Fatalf("candidate has %d rules, want 1: %s", len(rules), candidate)
			}
			rule, _ := rules[0].(map[string]any)
			if rule["lookup"] == nil || rule["unknown"] != tc.unknown {
				t.Errorf("candidate rule = %v, want a lookup with unknown %q", rule, tc.unknown)
			}
			if _, err := mapping.CompileJSON(candidate); err != nil {
				t.Fatalf("candidate table did not compile: %v\ntable: %s", err, candidate)
			}
			requireVerified(t, spec, candidate, decodedFixtures(t, tc.fixtures))
			recompiled, err := mapping.CompileJSON(candidate)
			if err != nil {
				t.Fatalf("recompiling candidate: %v", err)
			}
			recompiledData, err := json.Marshal(recompiled)
			if err != nil {
				t.Fatalf("marshaling recompiled spec: %v", err)
			}
			again := proposeJSON(t, recompiledData)
			if !again.Liftable {
				t.Fatalf("second lift of candidate spec failed:\n%s", again.Text())
			}
			found := false
			for _, item := range proposal.Metadata.Unrecoverable {
				if strings.HasPrefix(item, "placeholder container seeding:") {
					found = true
				}
			}
			if !found {
				t.Errorf("legacy dispatch metadata must state the placeholder caveat: %+v", proposal.Metadata.Unrecoverable)
			}
			if proposal.AdoptionBlock == nil || proposal.AdoptionBlock.Code != BlockPlaceholderContainerSeeding || proposal.AdoptionBlock.Reason == "" {
				t.Errorf("legacy dispatch must carry the placeholder adoption block: %+v", proposal.AdoptionBlock)
			}
			if !strings.Contains(proposal.Text(), "adoption blocked [placeholder-container-seeding]:") {
				t.Errorf("legacy dispatch text must state the adoption block:\n%s", proposal.Text())
			}
		})
	}
}

func TestLegacyDispatchPlaceholderCaveat(t *testing.T) {
	spec := []byte(`[{"operation": "shift", "spec": {"status": {
		"Issued": {"#NEW": "action"}
	}}}]`)
	proposal := proposeJSON(t, spec)
	if proposal.AdoptionBlock == nil || proposal.AdoptionBlock.Code != BlockPlaceholderContainerSeeding {
		t.Fatalf("proposal must carry the placeholder adoption block: %+v", proposal.AdoptionBlock)
	}
	candidate := candidateTableJSON(t, proposal)
	fixtures := decodedFixtures(t, []verify.Fixture{
		{Name: "matched", Input: map[string]any{"status": "Issued"}},
		{Name: "unmatched", Input: map[string]any{"status": "Other"}},
		{Name: "null", Input: map[string]any{"status": nil}},
	})
	requireVerified(t, spec, candidate, fixtures[:1])
	comparison, err := verify.CompareJSON(spec, candidate, fixtures)
	if err != nil {
		t.Fatalf("verify.CompareJSON: %v", err)
	}
	if comparison.Gate != verify.GateMismatch {
		t.Fatalf("gate = %q, want mismatch: the stock lookup placeholder seeds a container the legacy dispatch leaves absent\n%s", comparison.Gate, comparison.Text())
	}
}

func TestProposeRejectsMalformedLegacyDispatch(t *testing.T) {
	cases := []struct {
		name string
		spec string
		code string
	}{
		{
			name: "different-targets",
			spec: `[{"operation": "shift", "spec": {"status": {
				"A": {"#X": "one"},
				"B": {"#Y": "two"}
			}}}]`,
			code: CodeAmbiguousShape,
		},
		{
			name: "multi-key-entry",
			spec: `[{"operation": "shift", "spec": {"status": {
				"A": {"#X": "out"},
				"B": {"#Y": "out", "#Z": "out"}
			}}}]`,
			code: CodeAmbiguousShape,
		},
		{
			name: "writer-array",
			spec: `[{"operation": "shift", "spec": {"status": {
				"A": {"#X": ["out", "other"]}
			}}}]`,
			code: CodeAmbiguousShape,
		},
		{
			name: "multi-key-fallback",
			spec: `[{"operation": "shift", "spec": {"status": {
				"A": {"#X": "out"},
				"*": {"@(1)": "out", "#D": "out"}
			}}}]`,
			code: CodeAmbiguousShape,
		},
		{
			name: "temporary-writer",
			spec: `[{"operation": "shift", "spec": {"status": {
				"A": {"#X": "_golt_mapping.r0.a0"}
			}}}]`,
			code: CodeAmbiguousShape,
		},
		{
			name: "fallback-only",
			spec: `[{"operation": "shift", "spec": {"status": {
				"*": {"#D": "out"}
			}}}]`,
			code: CodeUnsupportedPath,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			proposal := proposeJSON(t, []byte(tc.spec))
			requireNotLiftable(t, proposal, tc.code)
		})
	}
}

func rejectionCodes(proposal *Proposal) []string {
	codes := make([]string, 0, len(proposal.Rejections))
	for _, rejection := range proposal.Rejections {
		codes = append(codes, rejection.Code)
	}
	return codes
}

func requireRejection(t *testing.T, proposal *Proposal, code string) Rejection {
	t.Helper()
	for _, rejection := range proposal.Rejections {
		if rejection.Code == code {
			return rejection
		}
	}
	t.Fatalf("no rejection with code %q; got %v\n%s", code, rejectionCodes(proposal), proposal.Text())
	return Rejection{}
}

func requireNotLiftable(t *testing.T, proposal *Proposal, codes ...string) {
	t.Helper()
	if proposal.Liftable {
		t.Fatalf("proposal unexpectedly liftable:\n%s", proposal.Text())
	}
	if proposal.Candidate != nil {
		t.Fatalf("non-liftable proposal carries a candidate: %+v", proposal.Candidate)
	}
	if len(proposal.Rejections) == 0 {
		t.Fatal("non-liftable proposal carries no rejections")
	}
	present := make(map[string]bool)
	for _, rejection := range proposal.Rejections {
		present[rejection.Code] = true
		if rejection.Path == "" || rejection.Reason == "" {
			t.Errorf("rejection %+v needs a path and a reason", rejection)
		}
		if rejection.Step < 0 || rejection.Step >= len(proposal.Steps) {
			t.Errorf("rejection %+v names step %d, spec has %d steps", rejection, rejection.Step, len(proposal.Steps))
		}
	}
	for _, code := range codes {
		if !present[code] {
			t.Fatalf("missing rejection code %q; got %v\n%s", code, rejectionCodes(proposal), proposal.Text())
		}
	}
	for _, step := range proposal.Steps {
		if len(step.Rejections) > 0 && step.Status != StatusRejected {
			t.Errorf("step %d has rejections but status %q", step.Step, step.Status)
		}
		if len(step.Rejections) == 0 && step.Status != StatusLifted {
			t.Errorf("step %d has no rejections but status %q", step.Step, step.Status)
		}
	}
	data, err := json.Marshal(proposal)
	if err != nil {
		t.Fatalf("marshaling proposal: %v", err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("decoding proposal JSON: %v", err)
	}
	if _, ok := raw["candidate"]; ok {
		t.Fatalf("non-liftable report must omit candidate: %s", data)
	}
	if _, ok := raw["rejections"]; !ok {
		t.Fatalf("non-liftable report must carry rejections: %s", data)
	}
	if _, ok := raw["metadata"]; !ok {
		t.Fatalf("report must carry metadata: %s", data)
	}
}

func dropStep(t *testing.T, specData []byte, index int) []byte {
	t.Helper()
	decoded, err := golt.Decode(specData)
	if err != nil {
		t.Fatalf("decoding spec: %v", err)
	}
	array, ok := decoded.(*golt.Array)
	if !ok {
		t.Fatalf("spec is not an array: %T", decoded)
	}
	out := golt.NewArray()
	for position, item := range array.Items() {
		if position == index {
			continue
		}
		out.Append(item)
	}
	data, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("marshaling spec: %v", err)
	}
	return data
}

func addRemoveMember(t *testing.T, specData []byte, key string) []byte {
	t.Helper()
	decoded, err := golt.Decode(specData)
	if err != nil {
		t.Fatalf("decoding spec: %v", err)
	}
	array := decoded.(*golt.Array)
	last, ok := array.Items()[array.Len()-1].(*golt.Object)
	if !ok {
		t.Fatal("last step is not an object")
	}
	rawSpec, present := last.Get("spec")
	if !present {
		t.Fatal("last step has no spec")
	}
	removeSpec, ok := rawSpec.(*golt.Object)
	if !ok {
		t.Fatal("last step spec is not an object")
	}
	removeSpec.Set(key, "")
	data, err := json.Marshal(array)
	if err != nil {
		t.Fatalf("marshaling spec: %v", err)
	}
	return data
}

func TestProposalReportShape(t *testing.T) {
	spec := specJSON(t, `{"mode": "stock",
		"lookups": {"codes": {"entries": {"a": "x", "b": "y"}}},
		"rules": [
			{"from": "p", "to": "one", "lookup": "codes", "unknown": "keep"},
			{"from": "id", "to": "id"}
		]}`)
	proposal := proposeJSON(t, spec)
	if !proposal.Liftable {
		t.Fatalf("proposal did not lift:\n%s", proposal.Text())
	}
	data, err := json.Marshal(proposal)
	if err != nil {
		t.Fatalf("marshaling proposal: %v", err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("decoding proposal JSON: %v", err)
	}
	for _, key := range []string{"schemaVersion", "liftable", "steps", "metadata", "candidate"} {
		if _, ok := raw[key]; !ok {
			t.Fatalf("liftable report is missing %q: %s", key, data)
		}
	}
	if _, ok := raw["rejections"]; ok {
		t.Fatalf("liftable report must omit rejections: %s", data)
	}
	if len(proposal.Steps) == 0 {
		t.Fatal("liftable report has no steps")
	}
	for _, step := range proposal.Steps {
		if step.Status != StatusLifted {
			t.Errorf("step %d status = %q, want lifted", step.Step, step.Status)
		}
		if step.Operation == "" || step.Rules <= 0 || step.MappedRules <= 0 || step.MappedRules > step.Rules {
			t.Errorf("step %d has unexpected counts: %+v", step.Step, step)
		}
		if len(step.Rejections) != 0 {
			t.Errorf("lifted step %d carries rejections: %+v", step.Step, step.Rejections)
		}
	}
	if len(proposal.Metadata.Recoverable) == 0 || len(proposal.Metadata.Unrecoverable) == 0 {
		t.Errorf("metadata lists must both be present: %+v", proposal.Metadata)
	}
	text := proposal.Text()
	if !strings.Contains(text, "liftable: true") || !strings.Contains(text, "step 0 shift lifted") || !strings.Contains(text, "candidate: table") {
		t.Fatalf("unexpected text output:\n%s", text)
	}
	candidate := candidateTableJSON(t, proposal)
	var table map[string]any
	if err := json.Unmarshal(candidate, &table); err != nil {
		t.Fatalf("decoding candidate table: %v", err)
	}
	if table["mode"] != "stock" {
		t.Errorf("candidate mode = %v, want stock", table["mode"])
	}
	rules, _ := table["rules"].([]any)
	if len(rules) != 2 {
		t.Fatalf("candidate has %d rules, want 2: %s", len(rules), candidate)
	}
	decodedValue, err := golt.Decode(spec)
	if err != nil {
		t.Fatalf("decoding spec: %v", err)
	}
	direct, err := Propose(decodedValue, Options{})
	if err != nil {
		t.Fatalf("Propose: %v", err)
	}
	if !direct.Liftable {
		t.Fatalf("Propose on decoded value did not lift:\n%s", direct.Text())
	}
	directCandidate, err := json.Marshal(direct.Candidate)
	if err != nil {
		t.Fatalf("marshaling direct candidate: %v", err)
	}
	if string(directCandidate) != string(candidate) {
		t.Fatalf("direct candidate differs:\n%s\n%s", directCandidate, candidate)
	}
}

func TestDedupeCandidateSharesLookupTable(t *testing.T) {
	spec := specJSON(t, `{"mode": "stock", "dedupe": true,
		"lookups": {"code": {"entries": {"a": "x", "b": "y"}}},
		"rules": [
			{"from": "p", "to": "one", "lookup": "code", "unknown": "keep"},
			{"from": "q", "to": "two", "lookup": "code", "unknown": "keep"}
		]}`)
	proposal := proposeJSON(t, spec)
	candidate := candidateTableJSON(t, proposal)
	var table map[string]any
	if err := json.Unmarshal(candidate, &table); err != nil {
		t.Fatalf("decoding candidate table: %v", err)
	}
	if table["mode"] != "stock" || table["dedupe"] != true {
		t.Fatalf("candidate must keep stock mode and dedupe: %s", candidate)
	}
	rules, _ := table["rules"].([]any)
	if len(rules) != 2 {
		t.Fatalf("candidate has %d rules, want 2: %s", len(rules), candidate)
	}
	names := make(map[string]bool)
	for _, item := range rules {
		rule, _ := item.(map[string]any)
		name, _ := rule["lookup"].(string)
		if name == "" {
			t.Fatalf("deduped rule lost its lookup: %s", candidate)
		}
		names[name] = true
	}
	if len(names) != 1 {
		t.Fatalf("deduped rules must share one lookup table, got %v: %s", names, candidate)
	}
	lookups, _ := table["lookups"].(map[string]any)
	if len(lookups) != 1 {
		t.Fatalf("candidate must define one shared lookup table: %s", candidate)
	}
}

func TestProposeErrors(t *testing.T) {
	if _, err := ProposeJSON([]byte("{"), Options{}); err == nil {
		t.Fatal("ProposeJSON accepted malformed JSON")
	} else {
		var mappingErr *mapping.Error
		if !errors.As(err, &mappingErr) || mappingErr.Code != mapping.CodeDecode {
			t.Fatalf("decode error = %v, want mapping decode error", err)
		}
	}
	if _, err := ProposeJSON([]byte(`{"rules": []}`), Options{}); err == nil {
		t.Fatal("ProposeJSON accepted a non-array spec")
	} else {
		var specErr *golt.SpecError
		if !errors.As(err, &specErr) {
			t.Fatalf("non-array error = %v, want SpecError", err)
		}
	}
	if _, err := ProposeJSON([]byte(`[{"operation": "bogus", "spec": {}}]`), Options{}); err == nil {
		t.Fatal("ProposeJSON lifted an invalid spec")
	}
	decoded, err := golt.Decode([]byte(`{"rules": []}`))
	if err != nil {
		t.Fatalf("decoding: %v", err)
	}
	if _, err := Propose(decoded, Options{}); err == nil {
		t.Fatal("Propose accepted a non-array spec")
	}
}

func TestProposeRejectsRemoveOfDataMember(t *testing.T) {
	spec := []byte(`[
		{"operation": "shift", "spec": {"a": "b"}},
		{"operation": "remove", "spec": {"b": ""}}
	]`)
	proposal := proposeJSON(t, spec)
	requireNotLiftable(t, proposal, CodeRemoveStep)
	rejection := requireRejection(t, proposal, CodeRemoveStep)
	if rejection.Step != 1 || rejection.Operation != "remove" {
		t.Errorf("rejection = %+v, want step 1 remove", rejection)
	}
}

func TestProposeRejectsMissingRemoveStep(t *testing.T) {
	spec := []byte(`[
		{"operation": "shift", "spec": {"a": ["_golt_mapping.r0.a0", "b"]}},
		{"operation": "modify-overwrite-beta", "spec": {"b?": "=concat(@(1,_golt_mapping.r0.a0),'-')"}}
	]`)
	proposal := proposeJSON(t, spec)
	requireNotLiftable(t, proposal, CodeRemoveStep)
	if rejection := requireRejection(t, proposal, CodeRemoveStep); rejection.Step != 0 {
		t.Errorf("rejection = %+v, want the shift step", rejection)
	}
}

func TestProposeRejectsRuntimeLookup(t *testing.T) {
	spec := specJSON(t, `{"lookups": {"c": {"entries": {"a": "x"}}},
		"rules": [
			{"from": "k", "to": "v", "lookup": "c", "unknown": "drop"},
			{"from": "id", "to": "id"}
		]}`)
	proposal := proposeJSON(t, spec)
	requireNotLiftable(t, proposal, CodeLookupRuntime)
	if rejection := requireRejection(t, proposal, CodeLookupRuntime); rejection.Step != 1 {
		t.Errorf("rejection = %+v, want the modify step", rejection)
	}
	if len(proposal.Rejections) != 1 {
		t.Errorf("runtime lookup should be the only rejection, got %v", rejectionCodes(proposal))
	}
}

func TestProposeRejectsUnsupportedPaths(t *testing.T) {
	cases := []struct {
		name string
		spec string
	}{
		{"alternation", `[{"operation": "shift", "spec": {"a|b": "x"}}]`},
		{"literal-key", `[{"operation": "shift", "spec": {"#(x)": "y"}}]`},
		{"transpose", `[{"operation": "shift", "spec": {"a": {"$": "x"}}}]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			proposal := proposeJSON(t, []byte(tc.spec))
			requireNotLiftable(t, proposal, CodeUnsupportedPath)
		})
	}
}

func TestProposeRejectsUnsupportedExpressions(t *testing.T) {
	cases := []struct {
		name string
		spec string
	}{
		{"unknown-function", `[
			{"operation": "shift", "spec": {"a": "b"}},
			{"operation": "modify-overwrite-beta", "spec": {"b?": "=noSuchFunction"}}
		]`},
		{"malformed-expression", `[
			{"operation": "shift", "spec": {"a": "b"}},
			{"operation": "modify-overwrite-beta", "spec": {"b?": "=1abc"}}
		]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			proposal := proposeJSON(t, []byte(tc.spec))
			requireNotLiftable(t, proposal, CodeUnsupportedExpression)
		})
	}
}

func TestProposeRejectsAmbiguousShapes(t *testing.T) {
	t.Run("check-marker", func(t *testing.T) {
		spec := string(specJSON(t, `{"rules": [{"from": "amount", "to": "total", "fn": "toInteger"}]}`))
		if !strings.Contains(spec, `"total?":"=toInteger"`) {
			t.Fatalf("unexpected compiled spec: %s", spec)
		}
		broken := strings.Replace(spec, `"total?":"=toInteger"`, `"total":"=toInteger"`, 1)
		proposal := proposeJSON(t, []byte(broken))
		requireNotLiftable(t, proposal, CodeAmbiguousShape)
	})
	t.Run("placeholder-rule", func(t *testing.T) {
		spec := string(specJSON(t, `{"mode": "stock", "lookups": {"c": {"entries": {"a": "x"}}},
			"rules": [{"from": "k", "to": "v", "lookup": "c", "unknown": "drop"}]}`))
		if !strings.Contains(spec, `"#(_golt_p0)"`) {
			t.Fatalf("unexpected compiled spec: %s", spec)
		}
		broken := strings.Replace(spec, `"#(_golt_p0)"`, `"#(_golt_p1)"`, 1)
		proposal := proposeJSON(t, []byte(broken))
		requireNotLiftable(t, proposal, CodeAmbiguousShape)
	})
	t.Run("missing-empty-default", func(t *testing.T) {
		spec := specJSON(t, `{"rules": [
			{"from": "id", "to": "id"},
			{"to": "greeting", "fn": "concat", "args": [{"value": "hi"}]}
		]}`)
		proposal := proposeJSON(t, dropStep(t, spec, 1))
		requireNotLiftable(t, proposal, CodeAmbiguousShape)
	})
	t.Run("cyclic-order", func(t *testing.T) {
		spec := []byte(`[
			{"operation": "shift", "spec": {
				"a": ["_golt_mapping.r0.a0", "out.f"],
				"b": "other",
				"c": "_golt_mapping.r0.a1"
			}},
			{"operation": "modify-overwrite-beta", "spec": {"out?": {"f?": "=concat(@(1,_golt_mapping.r0.a0),@(1,_golt_mapping.r0.a1))"}}},
			{"operation": "remove", "spec": {"_golt_mapping": ""}}
		]`)
		proposal := proposeJSON(t, spec)
		requireNotLiftable(t, proposal, CodeAmbiguousShape)
	})
}

func TestProposeLiftsNumberLiteralsAndEscapedKeys(t *testing.T) {
	spec := specJSON(t, `{"rules": [
		{"to": "a", "default": 2.0},
		{"to": "b", "default": 1e2},
		{"to": "c", "default": -3.50},
		{"from": "v", "to": "_out", "fn": "toLower"},
		{"from": "v", "to": "+plus", "fn": "toUpper"},
		{"from": "v", "to": "~tilde", "fn": "toLower"}
	]}`)
	proposal := proposeJSON(t, spec)
	if !proposal.Liftable {
		t.Fatalf("compiled table did not lift:\n%s", proposal.Text())
	}
	candidate := candidateTableJSON(t, proposal)
	for _, literal := range []string{`"default":2.0`, `"default":1e2`, `"default":-3.50`} {
		if !strings.Contains(string(candidate), literal) {
			t.Errorf("candidate did not keep the number literal %s: %s", literal, candidate)
		}
	}
	decoded, err := golt.Decode(candidate)
	if err != nil {
		t.Fatalf("decoding candidate: %v", err)
	}
	table := decoded.(*golt.Object)
	rulesValue, _ := table.Get("rules")
	rules := rulesValue.(*golt.Array)
	first := rules.Items()[0].(*golt.Object)
	defaultValue, present := first.Get("default")
	if !present {
		for _, item := range rules.Items() {
			if value, ok := item.(*golt.Object).Get("default"); ok {
				defaultValue = value
				present = true
				break
			}
		}
	}
	if !present {
		t.Fatalf("candidate has no default value: %s", candidate)
	}
	if literal, ok := defaultValue.(json.Number); !ok || string(literal) != "2.0" {
		t.Errorf("candidate default is %#v, want the number literal 2.0", defaultValue)
	}
	if _, err := mapping.CompileJSON(candidate); err != nil {
		t.Fatalf("candidate table did not compile: %v\ntable: %s", err, candidate)
	}
	fixtures := []verify.Fixture{
		{Name: "value", Input: map[string]any{"v": "Ab"}},
		{Name: "empty", Input: map[string]any{}},
	}
	requireVerified(t, spec, candidate, decodedFixtures(t, fixtures))
	encoded, err := golt.Decode(candidate)
	if err != nil {
		t.Fatalf("decoding candidate: %v", err)
	}
	output, err := golt.CanonicalJSON(encoded)
	if err != nil {
		t.Fatalf("canonicalizing candidate: %v", err)
	}
	if !strings.Contains(string(output), `"default":2.0`) {
		t.Errorf("canonical candidate lost the number literal: %s", output)
	}
}

func TestProposeRejectsMixedStepsWithAllReasons(t *testing.T) {
	spec := specJSON(t, `{"lookups": {"c": {"entries": {"a": "x"}}},
		"rules": [
			{"from": "k", "to": "v", "lookup": "c", "unknown": "drop"},
			{"from": "id", "to": "id"}
		]}`)
	broken := addRemoveMember(t, spec, "id")
	proposal := proposeJSON(t, broken)
	requireNotLiftable(t, proposal, CodeLookupRuntime, CodeRemoveStep)
	if len(proposal.Rejections) != 2 {
		t.Fatalf("expected both rejection reasons, got %v", rejectionCodes(proposal))
	}
	if proposal.Rejections[0].Step > proposal.Rejections[1].Step {
		t.Fatalf("rejections must be ordered by step: %+v", proposal.Rejections)
	}
	text := proposal.Text()
	if !strings.Contains(text, "liftable: false") || !strings.Contains(text, "candidate: none") {
		t.Fatalf("unexpected text output:\n%s", text)
	}
	if !strings.Contains(text, CodeLookupRuntime) || !strings.Contains(text, CodeRemoveStep) {
		t.Fatalf("text output must list every rejection:\n%s", text)
	}
}
