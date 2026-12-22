package verify

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Comparison is the report [Compare] returns.
//
// SchemaVersion is [SchemaVersion]. BeforeHash, AfterHash and FixturesHash let
// a caller detect a stale report: they are golt.CanonicalHash values of the
// two program documents and of the fixture list, computed when the report was
// made. Fixtures is the number of fixtures compared and Results holds one
// entry per fixture in fixture name order.
type Comparison struct {
	SchemaVersion int      `json:"schemaVersion"`
	Gate          string   `json:"gate"`
	BeforeHash    string   `json:"beforeHash"`
	AfterHash     string   `json:"afterHash"`
	FixturesHash  string   `json:"fixturesHash"`
	Fixtures      int      `json:"fixtures"`
	Results       []Result `json:"results"`
}

// Result is what one fixture did under the two programs.
//
// Output is the canonical JSON output of the run when both sides produced the
// same output, embedded verbatim so number literals and member order survive.
// Differences explains a different result. Error is the failure of the side
// that failed; when both sides failed, Errors lists both failures in before,
// after order and Error repeats the before one. Trace is a diagnostic summary
// of the two runs; equal outputs do not mean the runs took the same path.
type Result struct {
	Name        string          `json:"name"`
	Status      string          `json:"status"`
	Output      json.RawMessage `json:"output,omitempty"`
	Differences []Difference    `json:"differences,omitempty"`
	Error       *SideError      `json:"error,omitempty"`
	Errors      []SideError     `json:"errors,omitempty"`
	Trace       *TraceReport    `json:"trace,omitempty"`
}

// SideError is one side's failure on a fixture. Phase says what the side was
// doing: decode, compile, transform or encode.
type SideError struct {
	Side    string `json:"side"`
	Phase   string `json:"phase"`
	Message string `json:"message"`
}

// TraceReport holds the diagnostic trace summaries of the two sides. A side
// that failed before producing a trace has no summary.
type TraceReport struct {
	Before *TraceSummary `json:"before,omitempty"`
	After  *TraceSummary `json:"after,omitempty"`
}

// TraceSummary is the diagnostic summary of one traced run: how many steps it
// had, how many rule writes, unresolved writes and changes it reported, and
// the rule writes and unresolved writes themselves in step order.
type TraceSummary struct {
	Steps            int               `json:"steps"`
	Writes           int               `json:"writes"`
	Unresolved       int               `json:"unresolved"`
	Changes          int               `json:"changes"`
	RuleWrites       []RuleWrite       `json:"ruleWrites,omitempty"`
	UnresolvedWrites []UnresolvedWrite `json:"unresolvedWrites,omitempty"`
}

// RuleWrite is one place a rule wrote during a traced run.
type RuleWrite struct {
	Step      int    `json:"step"`
	Operation string `json:"operation"`
	Rule      string `json:"rule"`
	From      string `json:"from,omitempty"`
	To        string `json:"to"`
}

// UnresolvedWrite is one place a matched rule tried to write during a traced
// run and could not place the value.
type UnresolvedWrite struct {
	Step      int    `json:"step"`
	Operation string `json:"operation"`
	Rule      string `json:"rule"`
	From      string `json:"from"`
}

// Text renders the comparison as a compact review summary: the gate, the
// fixture count and one line per fixture with its differences or failure.
func (c *Comparison) Text() string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "gate: %s\n", c.Gate)
	fmt.Fprintf(&builder, "fixtures: %d\n", c.Fixtures)
	for _, result := range c.Results {
		fmt.Fprintf(&builder, "  %s %q\n", result.Status, result.Name)
		for _, difference := range result.Differences {
			fmt.Fprintf(&builder, "    %s: %s", difference.Path, difference.Kind)
			if difference.Before != "" {
				fmt.Fprintf(&builder, " before %s", difference.Before)
			}
			if difference.After != "" {
				fmt.Fprintf(&builder, " after %s", difference.After)
			}
			builder.WriteByte('\n')
		}
		failures := result.Errors
		if len(failures) == 0 && result.Error != nil {
			failures = []SideError{*result.Error}
		}
		for _, failure := range failures {
			fmt.Fprintf(&builder, "    error (%s %s): %s\n", failure.Side, failure.Phase, failure.Message)
		}
	}
	return builder.String()
}
