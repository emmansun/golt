// Package lint checks chainr specs, mapping tables and JSON documents for
// mistakes that are hard to see by reading the JSON: unchanged operation or
// function names, lookup tables and templates that are referenced but never
// defined, copies of the same rule subtree, rule set versions that collide, and
// specs hidden inside escaped JSON strings.
//
// The package is a library first: a build or CI step passes decoded values and
// gets a Report back. cmd/goltlint is a thin command line wrapper around it.
// It knows nothing about a particular project; a string that holds escaped JSON
// is recognised by its shape (a chainr spec array or a mapping table object),
// not by the name of the member that holds it.
package lint

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/emmansun/golt"
	// The mapping package registers the runtime lookup function when it loads,
	// so importing it here keeps a compiled runtime lookup spec from being
	// reported as calling an unknown modifier function.
	_ "github.com/emmansun/golt/mapping"
)

// SchemaVersion is the version of the JSON report [Report] encodes to. Every
// report carries it as "schemaVersion" so a consumer can tell which report
// shape it is reading.
const SchemaVersion = 1

// Finding and duplicate codes a Report can contain.
const (
	CodeInvalidSpec      = "invalid-spec"
	CodeInvalidTable     = "invalid-table"
	CodeUnknownOperation = "unknown-operation"
	CodeNestedChainr     = "nested-chainr"
	CodeUnknownFunction  = "unknown-function"
	CodeUndefinedTable   = "undefined-table"
	CodeDuplicateRuleSet = "duplicate-rule-set"
	CodeEscapedJSON      = "escaped-json"
)

// Severity values a Finding carries.
const (
	SeverityError   = "error"
	SeverityWarning = "warning"
)

// Kinds of Suggestion a Finding can carry.
const (
	// SuggestionReplace proposes replacing the value at the suggestion's path
	// with Value, for example a misspelled name with the nearest known one.
	SuggestionReplace = "replace"
	// SuggestionReplaceFunction proposes replacing a modification expression
	// string with Value, which differs from the old expression only in the
	// function name: the leading '=', the arguments and the rest of the text
	// are kept. It is used for a misspelled function inside an expression,
	// where SuggestionReplace would wipe out the arguments as well.
	SuggestionReplaceFunction = "replace-function"
)

// Kinds of duplicate a Report can list.
const (
	// DuplicateExact means the canonical JSON of the subtrees is identical.
	DuplicateExact = "exact"
	// DuplicateTemplate means only string literal values differ between the
	// subtrees; member names, member order, array shape and other literals are
	// the same.
	DuplicateTemplate = "template"
	// DuplicateStructure means the subtrees have the same shape, member names
	// and member order, but scalar literals differ (including strings, which
	// template duplicates already cover).
	DuplicateStructure = "structure"
)

// Defaults used when Options leaves a limit unset.
const (
	DefaultMinDuplicateBytes = 256
	DefaultTopSizes          = 10
)

// Spec is one chainr spec to check. Name is what findings and duplicates use to
// identify its source; it is usually a file path.
type Spec struct {
	Name  string
	Value any
	// Text is the original JSON text of the source when the caller has it. When
	// set, the report records its SHA-256 in SourceDigests so an apply step can
	// refuse a stale report. Check does not parse it; it must be the text Value
	// was decoded from.
	Text []byte
}

// Table is one mapping table to check.
type Table struct {
	Name  string
	Value any
	// Text is the original JSON text of the source when the caller has it; see
	// Spec.Text.
	Text []byte
}

// Document is any JSON document to scan. A document is not validated as a spec
// or a table, but its subtree duplicates, rule set identities and escaped JSON
// strings are checked.
type Document struct {
	Name  string
	Value any
	// Text is the original JSON text of the source when the caller has it; see
	// Spec.Text.
	Text []byte
}

// Options tunes a check. The zero value uses the standard registry, the default
// duplicate size threshold and the default size ranking limit.
type Options struct {
	// MinDuplicateBytes is the smallest canonical subtree, in bytes, that takes
	// part in duplicate detection. Zero or less uses DefaultMinDuplicateBytes.
	MinDuplicateBytes int
	// Registry decides which operation names are known. A nil registry means
	// golt.StandardRegistry().
	Registry *golt.Registry
	// Intentional lists duplicate hashes that are deliberately kept. A hash is
	// the Duplicate.Hash of a reported group; the group is still reported, with
	// Intentional set, and does not fail a command line run.
	Intentional []string
	// TopSizes is how many entries Largest holds. Zero or less uses
	// DefaultTopSizes.
	TopSizes int
}

// Location names a point inside one input.
type Location struct {
	Source string `json:"source,omitempty"`
	Path   string `json:"path"`
}

// String renders a location as source:path, or just the path without a source.
func (l Location) String() string {
	if l.Source == "" {
		return l.Path
	}
	return l.Source + ":" + l.Path
}

// Suggestion is one proposed edit for a Finding. It is advice only: lint never
// applies it on its own, and a finding that has no safe guess carries no
// suggestion. [Apply] applies suggestions on request.
type Suggestion struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
	Path    string `json:"path,omitempty"`
	Value   any    `json:"value,omitempty"`
	// Expected is the value the path held when the suggestion was produced.
	// Apply refuses to edit a target that no longer holds it, so a report built
	// against a different document is caught before anything is written.
	Expected any `json:"expected,omitempty"`
}

// Finding is one diagnostic.
type Finding struct {
	Code        string       `json:"code"`
	Severity    string       `json:"severity"`
	Message     string       `json:"message"`
	Source      string       `json:"source,omitempty"`
	Path        string       `json:"path,omitempty"`
	Related     []Location   `json:"related,omitempty"`
	Suggestions []Suggestion `json:"suggestions,omitempty"`
}

// Duplicate is one group of equivalent subtrees.
type Duplicate struct {
	Kind        string     `json:"kind"`
	Hash        string     `json:"hash"`
	Size        int        `json:"size"`
	Paths       []Location `json:"paths"`
	Intentional bool       `json:"intentional"`
}

// SizeEntry is one subtree in the size ranking. Bytes is the canonical JSON
// length of the subtree.
type SizeEntry struct {
	Source string `json:"source,omitempty"`
	Path   string `json:"path"`
	Bytes  int    `json:"bytes"`
}

// Report is the result of a check. The slices are never nil, so encoding a
// report to JSON writes empty arrays rather than null.
type Report struct {
	SchemaVersion int         `json:"schemaVersion"`
	Findings      []Finding   `json:"findings"`
	Duplicates    []Duplicate `json:"duplicates"`
	Largest       []SizeEntry `json:"largest"`
	// SourceDigests maps each source name to the lowercase SHA-256 of its
	// original text, for sources checked with Text. It is omitted when no
	// source text was supplied. [Apply] compares it with the text it is given
	// and refuses a report that belongs to different bytes.
	SourceDigests map[string]string `json:"sourceDigests,omitempty"`
}

// HasErrors reports whether the report holds an error finding or a duplicate
// that was not marked intentional.
func (r Report) HasErrors() bool {
	for _, finding := range r.Findings {
		if finding.Severity == SeverityError {
			return true
		}
	}
	for _, duplicate := range r.Duplicates {
		if !duplicate.Intentional {
			return true
		}
	}
	return false
}

// Check inspects the given specs, tables and documents in order and returns one
// combined report.
func Check(specs []Spec, tables []Table, documents []Document, opts Options) Report {
	l := newLinter(opts)
	for _, spec := range specs {
		l.recordSourceDigest(spec.Name, spec.Text)
		l.lintSpec(spec)
	}
	for _, table := range tables {
		l.recordSourceDigest(table.Name, table.Text)
		l.lintTable(table)
	}
	for _, document := range documents {
		l.recordSourceDigest(document.Name, document.Text)
		l.scan(document.Name, document.Value, "$", nil, false, 0)
	}
	l.finish()
	return l.report
}

// CheckSpec checks one chainr spec.
func CheckSpec(spec Spec, opts Options) Report {
	return Check([]Spec{spec}, nil, nil, opts)
}

// CheckTable checks one mapping table.
func CheckTable(table Table, opts Options) Report {
	return Check(nil, []Table{table}, nil, opts)
}

// CheckDocument scans one JSON document.
func CheckDocument(document Document, opts Options) Report {
	return Check(nil, nil, []Document{document}, opts)
}

// locationKey identifies a location across sources, for the ancestor filter
// that drops descendants of an exact duplicate subtree.
type locationKey struct {
	Source string
	Path   string
}

type linter struct {
	report            Report
	minDuplicateBytes int
	topSizes          int
	registryOps       map[string]bool
	registryOpNames   []string
	intentionalHashes map[string]bool
	nodes             []nodeInfo
	order             int
	ruleSets          map[string][]Location
}

func newLinter(opts Options) *linter {
	registry := opts.Registry
	if registry == nil {
		registry = golt.StandardRegistry()
	}
	names := registry.Ops()
	ops := make(map[string]bool, len(names))
	for _, op := range names {
		ops[op] = true
	}
	minDuplicateBytes := opts.MinDuplicateBytes
	if minDuplicateBytes <= 0 {
		minDuplicateBytes = DefaultMinDuplicateBytes
	}
	topSizes := opts.TopSizes
	if topSizes <= 0 {
		topSizes = DefaultTopSizes
	}
	intentionalHashes := make(map[string]bool, len(opts.Intentional))
	for _, hash := range opts.Intentional {
		intentionalHashes[hash] = true
	}
	return &linter{
		report: Report{
			SchemaVersion: SchemaVersion,
			Findings:      []Finding{},
			Duplicates:    []Duplicate{},
			Largest:       []SizeEntry{},
		},
		minDuplicateBytes: minDuplicateBytes,
		topSizes:          topSizes,
		registryOps:       ops,
		registryOpNames:   names,
		intentionalHashes: intentionalHashes,
		ruleSets:          make(map[string][]Location),
	}
}

func (l *linter) addFinding(finding Finding) {
	l.report.Findings = append(l.report.Findings, finding)
}

func (l *linter) recordSourceDigest(name string, text []byte) {
	if text == nil {
		return
	}
	if l.report.SourceDigests == nil {
		l.report.SourceDigests = make(map[string]string, 1)
	}
	l.report.SourceDigests[name] = hashBytes(text)
}

func hashBytes(encoded []byte) string {
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

func describeValue(value any) string {
	switch value.(type) {
	case nil:
		return "null"
	case *golt.Object:
		return "an object"
	case *golt.Array:
		return "an array"
	case string:
		return "a string"
	case bool:
		return "a boolean"
	case json.Number:
		return "a number"
	}
	return fmt.Sprintf("%T", value)
}
