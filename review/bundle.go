// Package review builds and validates portable review evidence bundles.
//
// A bundle is one deterministic JSON document that records what a review of a
// transformation ran: the lint report of the source, an optional trace of one
// input, an optional before/after verification or Optimize/Lift proposal with
// its verification, the fixtures those reports used, and the coverage caveats
// needed to read the evidence honestly. Every report slot carries the report
// schema version and whether the report was run; a report that was not requested
// is recorded as notRun with a reason rather than omitted.
//
// The bundle reuses the goltverify hash semantics: SHA-256 over canonical
// program documents and over the canonical sorted fixture list. Those hashes
// detect content mismatches or stale reports, but a bundle is not signed and
// nothing in it authenticates who produced it.
//
// Source and fixture payloads and names are excluded by default. Including
// either requires an explicit choice recorded as sourceNamesIncluded,
// fixtureNamesIncluded or payloadIncluded; the choices are independent, so
// payloads can be included while fixture names stay redacted behind generated
// fixture IDs. Without payload consent the embedded reports are redacted too:
// lint diagnostic paths (finding, related, suggestion, duplicate and largest),
// suggestion values and diagnostic messages that quote source literals, trace
// document snapshots, change values, change paths, write paths, rule paths,
// lookup table names and entry lists, unmatched input paths, verification
// fixture outputs, difference values and paths, traced rule write paths,
// optimize pass locations and reasons, lift rejection paths and reasons that
// quote source content, and proposal candidates are removed, while their
// identities, hashes, statuses, counts, coverage caveats, duplicate kinds,
// hashes and sizes, largest byte counts, pass results and rejection codes are
// retained.
package review

import (
	"encoding/json"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/lift"
	"github.com/emmansun/golt/lint"
	"github.com/emmansun/golt/optimize"
	"github.com/emmansun/golt/verify"
)

// SchemaVersion is the version of the JSON bundle shape this package builds
// and validates.
const SchemaVersion = 1

// Command is the CLI command that owns bundle generation and validation.
const Command = "goltreview"

// Report slot statuses.
const (
	StatusRun    = "run"
	StatusNotRun = "notRun"
)

// Program document kinds.
const (
	KindSpec  = "spec"
	KindTable = "table"
)

// Trace coverage values. ScopeOneRun records that a trace describes the single
// input it was given, not every input the transformation can see.
const (
	ScopeOneRun         = "one-run"
	UnmatchedMeasured   = "measured"
	UnmatchedUnmeasured = "unmeasured"
)

// Reasons recorded on a notRun report slot.
const (
	ReasonNoInput        = "-input was not supplied"
	ReasonNoVerification = "no before/after comparison or proposal was requested"
	ReasonNotRequested   = "not requested"
	ReasonOtherProposal  = "not requested; only one of -optimize and -lift may be selected per bundle"
)

// Bundle is the complete review evidence document.
type Bundle struct {
	SchemaVersion int         `json:"schemaVersion"`
	BundleHash    string      `json:"bundleHash"`
	Generator     Generator   `json:"generator"`
	Tools         Tools       `json:"tools"`
	Privacy       Privacy     `json:"privacy"`
	Source        Document    `json:"source"`
	Comparison    *Comparison `json:"comparison,omitempty"`
	Fixtures      *Fixtures   `json:"fixtures,omitempty"`
	Reports       Reports     `json:"reports"`
	Coverage      Coverage    `json:"coverage"`
}

// Generator names the command and build version that assembled the bundle.
type Generator struct {
	Command string `json:"command"`
	Version string `json:"version"`
}

// Tools records the build versions of the tool contracts whose reports the
// bundle embeds. goltreview produces every report in process from the same
// build, so all three carry the generator's build version.
type Tools struct {
	Goltlint   string `json:"goltlint"`
	Golttrace  string `json:"golttrace"`
	Goltverify string `json:"goltverify"`
}

// Privacy records which optional identity and payload fields were included.
type Privacy struct {
	SourceNamesIncluded  bool `json:"sourceNamesIncluded"`
	FixtureNamesIncluded bool `json:"fixtureNamesIncluded"`
	PayloadIncluded      bool `json:"payloadIncluded"`
}

// Document identifies one program document: its kind, canonical hash and,
// only with explicit choice, its base name and canonical payload.
type Document struct {
	Kind    string          `json:"kind"`
	Hash    string          `json:"hash"`
	Name    string          `json:"name,omitempty"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

// Comparison records the two program documents of a before/after comparison.
type Comparison struct {
	Before Document `json:"before"`
	After  Document `json:"after"`
}

// Fixtures records the effective fixture list the verification compared, in
// effective name order.
type Fixtures struct {
	Count int            `json:"count"`
	Hash  string         `json:"hash"`
	Items []FixtureEntry `json:"items"`
}

// FixtureEntry is one fixture in the bundle. ID is the deterministic position
// identity ("fixture-001", ...); Name is the original fixture name and Input
// the fixture payload, each present only when its privacy choice was enabled.
type FixtureEntry struct {
	ID    string          `json:"id"`
	Name  string          `json:"name,omitempty"`
	Input json.RawMessage `json:"input,omitempty"`
}

// Reports holds one slot for every report a review can produce.
type Reports struct {
	Lint         LintReport         `json:"lint"`
	Trace        TraceReport        `json:"trace"`
	Verification VerificationReport `json:"verification"`
	Optimize     OptimizeReport     `json:"optimize"`
	Lift         LiftReport         `json:"lift"`
}

// LintReport is the lint report slot; lint always runs.
type LintReport struct {
	SchemaVersion int          `json:"schemaVersion"`
	Status        string       `json:"status"`
	Reason        string       `json:"reason,omitempty"`
	Report        *lint.Report `json:"report,omitempty"`
}

// TraceReport is the trace report slot.
type TraceReport struct {
	SchemaVersion int         `json:"schemaVersion"`
	Status        string      `json:"status"`
	Reason        string      `json:"reason,omitempty"`
	Report        *golt.Trace `json:"report,omitempty"`
}

// VerificationReport is the verification report slot.
type VerificationReport struct {
	SchemaVersion int                `json:"schemaVersion"`
	Status        string             `json:"status"`
	Reason        string             `json:"reason,omitempty"`
	Report        *verify.Comparison `json:"report,omitempty"`
}

// OptimizeReport is the optimize proposal slot.
type OptimizeReport struct {
	SchemaVersion int                `json:"schemaVersion"`
	Status        string             `json:"status"`
	Reason        string             `json:"reason,omitempty"`
	Report        *optimize.Proposal `json:"report,omitempty"`
}

// LiftReport is the lift proposal slot.
type LiftReport struct {
	SchemaVersion int            `json:"schemaVersion"`
	Status        string         `json:"status"`
	Reason        string         `json:"reason,omitempty"`
	Report        *lift.Proposal `json:"report,omitempty"`
}

// Coverage summarizes the limitations a reader must keep in mind: trace
// coverage caveats and the verification evidence a gate was earned on.
type Coverage struct {
	Trace        TraceCoverage        `json:"trace"`
	Verification VerificationCoverage `json:"verification"`
}

// TraceCoverage lists what a one-run trace did not measure or did not cover.
// Status notRun means no trace ran and no other field is set.
type TraceCoverage struct {
	Status          string        `json:"status"`
	Scope           string        `json:"scope,omitempty"`
	UnmatchedInput  string        `json:"unmatchedInput,omitempty"`
	UnmatchedPaths  []string      `json:"unmatchedPaths,omitempty"`
	UnusedRules     []RuleRef     `json:"unusedRules,omitempty"`
	UnresolvedRules []RuleRef     `json:"unresolvedRules,omitempty"`
	Tables          []TableCaveat `json:"tables,omitempty"`
}

// RuleRef names one rule in the traced chain. Rule is omitted when payloads
// are excluded, because a rule path can embed lookup entry keys and values.
type RuleRef struct {
	Step      int    `json:"step"`
	Operation string `json:"operation"`
	Rule      string `json:"rule,omitempty"`
}

// TableCaveat lists the lookup entries a traced run did not use. Name and
// UncoveredEntries are omitted when payloads are excluded; TotalEntries and
// UsedEntries still record how many entries were covered.
type TableCaveat struct {
	Name             string   `json:"name,omitempty"`
	TotalEntries     int      `json:"totalEntries"`
	UsedEntries      int      `json:"usedEntries"`
	UncoveredEntries []string `json:"uncoveredEntries,omitempty"`
}

// VerificationCoverage summarizes the verification report the gate comes
// from. Gate is only set when the verification report ran; validation requires
// it to match the embedded report's gate.
type VerificationCoverage struct {
	Status   string `json:"status"`
	Gate     string `json:"gate,omitempty"`
	Fixtures *int   `json:"fixtures,omitempty"`
}
