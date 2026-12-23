package optimize_test

import (
	"strings"
	"testing"

	"github.com/emmansun/golt/optimize"
)

func requireLookupCandidate(t *testing.T, spec, reason, location string) {
	t.Helper()
	proposal, err := optimize.ProposeJSON([]byte(spec), optimize.Options{})
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	if proposal.Candidate != nil {
		t.Fatalf("candidate must be omitted: %+v", proposal.Passes)
	}
	for _, result := range passResult(t, proposal, "lookup-shape-dedupe") {
		if result.Status == optimize.PassCandidate && result.Reason == reason && result.Location == location {
			return
		}
	}
	t.Fatalf("missing candidate %q at %q: %+v", reason, location, proposal.Passes)
}

func TestLookupShapeDedupeRejectsUnsafeTargetsAndReferences(t *testing.T) {
	cases := []struct {
		name     string
		spec     string
		reason   string
		location string
	}{
		{
			name: "target conflicts with remaining plain writer",
			spec: `[{"operation":"shift","spec":{
				"a":{"\\U\\S":{"#(X)":"t"}},
				"b":{"\\U\\S":{"#(X)":"out.b"}},
				"copy":"t"
			}}]`,
			reason:   `lookup target "t" conflicts with remaining writer "t"`,
			location: "$[0].spec.a",
		},
		{
			name: "target ambiguous with remaining writer prefix",
			spec: `[{"operation":"shift","spec":{
				"a":{"\\U\\S":{"#(X)":"out.x"}},
				"b":{"\\U\\S":{"#(X)":"out.y"}},
				"group":{"item":"out.&1"}
			}}]`,
			reason:   `lookup target "out.x" cannot be proven disjoint from remaining writer "out.&1"`,
			location: "$[0].spec.a",
		},
		{
			name: "target conflicts with placeholder writer of another node",
			spec: `[{"operation":"shift","spec":{
				"a":{"\\U\\S":{"#(X)":"t"}},
				"b":{"#(_golt_p0)":"t","\\U\\S":{"#(X)":"u"}}
			}}]`,
			reason:   `lookup target "t" conflicts with placeholder writer "t"`,
			location: "$[0].spec.a",
		},
		{
			name: "placeholder writer conflicts with own target",
			spec: `[{"operation":"shift","spec":{
				"a":{"#(_golt_p0)":"b","\\U\\S":{"#(X)":"b"}},
				"c":{"\\U\\S":{"#(X)":"d"}}
			}}]`,
			reason:   `placeholder path "b" conflicts with target "b"`,
			location: "$[0].spec.a",
		},
		{
			name: "top level key reference",
			spec: `[{"operation":"shift","spec":{
				"a":{"\\U\\S":{"#(X)":"t1"}},
				"c":{"\\U\\S":{"#(X)":"t2"}},
				"$":"other"
			}}]`,
			reason:   `remaining key "$" would resolve differently after wrapping the step under "_golt_input" (key reference at path index 0)`,
			location: `$[0].spec["$"]`,
		},
		{
			name: "top level amp key reference",
			spec: `[{"operation":"shift","spec":{
				"a":{"\\U\\S":{"#(X)":"t1"}},
				"c":{"\\U\\S":{"#(X)":"t2"}},
				"k-&1":"other"
			}}]`,
			reason:   `remaining key "k-&1" would resolve differently after wrapping the step under "_golt_input" (key reference at path index 1)`,
			location: `$[0].spec["k-&1"]`,
		},
		{
			name: "top level value reference key",
			spec: `[{"operation":"shift","spec":{
				"a":{"\\U\\S":{"#(X)":"t1"}},
				"c":{"\\U\\S":{"#(X)":"t2"}},
				"@(1,x)":"other"
			}}]`,
			reason:   `remaining key "@(1,x)" would resolve differently after wrapping the step under "_golt_input" (value reference at path index 1)`,
			location: `$[0].spec["@(1,x)"]`,
		},
		{
			name: "writer key reference at top level",
			spec: `[{"operation":"shift","spec":{
				"a":{"\\U\\S":{"#(X)":"t1"}},
				"c":{"\\U\\S":{"#(X)":"t2"}},
				"x":"out.&1"
			}}]`,
			reason:   `remaining writer "out.&1" would resolve differently after wrapping the step under "_golt_input" (key reference at path index 1)`,
			location: "$[0].spec.x",
		},
		{
			name: "writer value reference at top level",
			spec: `[{"operation":"shift","spec":{
				"a":{"\\U\\S":{"#(X)":"t1"}},
				"c":{"\\U\\S":{"#(X)":"t2"}},
				"x":"out.@(2,name)"
			}}]`,
			reason:   `remaining writer "out.@(2,name)" would resolve differently after wrapping the step under "_golt_input" (value reference at path index 2)`,
			location: "$[0].spec.x",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			requireLookupCandidate(t, testCase.spec, testCase.reason, testCase.location)
		})
	}
}

func TestLookupShapeDedupeAllowsSameLevelReferences(t *testing.T) {
	spec := `[{"operation":"shift","spec":{
		"group":{
			"$":"out.groupKey",
			"item":"out.@(1,value)",
			"other":{"*":"wild.&1"}
		},
		"a":{"\\U\\S":{"#(X)":"codes.a"}},
		"c":{"\\U\\S":{"#(X)":"codes.c"}}
	}}]`
	input := []byte(spec)
	proposal, err := optimize.ProposeJSON(input, optimize.Options{})
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	if proposal.Candidate == nil {
		t.Fatalf("expected a candidate: %+v", proposal.Passes)
	}
	after := candidateJSON(t, proposal)
	if !strings.Contains(string(after), `"\\$":"out.groupKey"`) && !strings.Contains(string(after), `"$":"out.groupKey"`) {
		t.Fatalf("remaining referenced rule was not preserved:\n%s", after)
	}
	requireVerified(t, input, after, fixturesFor(t,
		`{"group":{"value":"v","other":{"k1":1,"k2":2}},"a":"US","c":"FR"}`,
		`{"group":{"other":{"k":true}},"a":"FR","c":"US"}`,
		`{"group":{"value":null},"a":null,"c":null}`,
		`{"group":null,"a":"US"}`,
		`{"a":"XX","c":"YY"}`,
		`{}`,
		`null`,
		`{"group":"scalar","a":"US"}`,
	))
}
