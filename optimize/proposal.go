// Package optimize proposes conservative rewrites of a chainr spec.
//
// A proposal never changes the program it was given. Every pass either applies
// a rewrite whose static conditions it can check, reports a candidate it
// recognized but refused to apply with the reason, or reports that it skipped a
// form it cannot prove to be equivalent. The rewritten document is returned as
// Candidate only when at least one pass applied a rewrite, and the caller
// decides whether to adopt it. A rewrite counts as verified only after the
// candidate compiles and a strict behaviour comparison over fixtures agrees, so
// a proposal is a reviewed suggestion rather than an equivalence proof.
//
// Byte counts are reported twice on purpose: CompactBytes is the size of the
// canonical compact JSON of the spec value before and after the passes, and
// SourceBytes is the size of the original input text when the spec came from
// [ProposeJSON]. Comparing source bytes with candidate bytes would let
// formatting masquerade as a saving.
package optimize

import (
	"fmt"
	"strings"

	"github.com/emmansun/golt/internal/doc"
)

// SchemaVersion is the version of the JSON report [Propose] returns. The
// report carries it as "schemaVersion" so a consumer can tell which report
// shape it is reading.
const SchemaVersion = 1

// Statuses a pass result can report.
const (
	// PassApplied: the rewrite applied and its effect is in Candidate.
	PassApplied = "applied"
	// PassCandidate: the form was recognized as a rewrite candidate, but a
	// static condition or grouping rule did not hold, so it was left alone.
	PassCandidate = "candidate"
	// PassSkipped: the pass found nothing it could rewrite, or found a form
	// whose equivalence it cannot prove.
	PassSkipped = "skipped"
)

// Options controls a proposal. The zero value runs every pass. The field is
// currently empty so that future options can be added without breaking the
// signature; [Propose] ignores it.
type Options struct{}

// Stats describes one side of a proposal.
//
// Steps is the number of chainr steps. CompactBytes is the length of the
// canonical compact JSON encoding of the whole spec value, so two sides are
// measured the same way regardless of how the input was formatted. SourceBytes
// is the length of the original input text and is set only on Before when the
// spec was read with [ProposeJSON].
type Stats struct {
	Steps        int `json:"steps"`
	CompactBytes int `json:"compactBytes"`
	SourceBytes  int `json:"sourceBytes,omitempty"`
}

// PassResult is what one pass did at one location.
//
// Name and Version identify the pass and its rule version. Status is applied,
// candidate or skipped. Location is the JSON path in the spec the result refers
// to. Conditions lists the static facts that held. Rewrite summarizes the
// rewrite that was applied or proposed, and Reason explains why nothing was
// applied.
type PassResult struct {
	Name       string   `json:"name"`
	Version    int      `json:"version"`
	Status     string   `json:"status"`
	Location   string   `json:"location"`
	Conditions []string `json:"conditions,omitempty"`
	Rewrite    string   `json:"rewrite,omitempty"`
	Reason     string   `json:"reason,omitempty"`
}

// Proposal is the report [Propose] returns.
//
// Candidate is the spec value after every applied rewrite, omitted when no pass
// applied one. It is always compiled before it is returned, so a non-nil
// Candidate is a valid chainr spec; it still has to be verified on fixtures
// before anyone adopts it.
type Proposal struct {
	SchemaVersion int          `json:"schemaVersion"`
	Before        Stats        `json:"before"`
	After         Stats        `json:"after"`
	Passes        []PassResult `json:"passes"`
	Candidate     any          `json:"candidate,omitempty"`
}

// Text renders the proposal as a compact review summary: the step and byte
// stats, one line per pass result and the candidate's presence.
func (p *Proposal) Text() string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "steps: %d -> %d\n", p.Before.Steps, p.After.Steps)
	fmt.Fprintf(&builder, "compact bytes: %d -> %d\n", p.Before.CompactBytes, p.After.CompactBytes)
	if p.Before.SourceBytes > 0 {
		fmt.Fprintf(&builder, "source bytes: %d\n", p.Before.SourceBytes)
	}
	for _, pass := range p.Passes {
		fmt.Fprintf(&builder, "  %s v%d %s %s", pass.Name, pass.Version, pass.Status, pass.Location)
		if pass.Rewrite != "" {
			fmt.Fprintf(&builder, ": %s", pass.Rewrite)
		}
		if pass.Reason != "" {
			fmt.Fprintf(&builder, " (%s)", pass.Reason)
		}
		builder.WriteByte('\n')
		for _, condition := range pass.Conditions {
			fmt.Fprintf(&builder, "    condition: %s\n", condition)
		}
	}
	if p.Candidate == nil {
		builder.WriteString("candidate: none\n")
	} else {
		builder.WriteString("candidate: proposed\n")
	}
	return builder.String()
}

// statsOf measures a spec value. The value must already be a spec array.
func statsOf(spec *doc.Array, sourceBytes int) Stats {
	compact, err := canonicalBytes(spec)
	if err != nil {
		compact = nil
	}
	return Stats{Steps: spec.Len(), CompactBytes: len(compact), SourceBytes: sourceBytes}
}
