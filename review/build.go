package review

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/errorreport"
	"github.com/emmansun/golt/lift"
	"github.com/emmansun/golt/lint"
	"github.com/emmansun/golt/mapping"
	"github.com/emmansun/golt/optimize"
	"github.com/emmansun/golt/verify"
)

// Input is everything one bundle generation run consumes. Byte slices hold
// the exact input texts; a nil Input, Before or After means that input was not
// supplied. Names are file paths and are reduced to their base names when
// their privacy choice is enabled.
type Input struct {
	Source              []byte
	SourceName          string
	Input               []byte
	Before              []byte
	After               []byte
	BeforeName          string
	AfterName           string
	Fixtures            []verify.Fixture
	Optimize            bool
	Lift                bool
	IncludeSourceNames  bool
	IncludeFixtureNames bool
	IncludePayloads     bool
	ToolVersion         string
}

// Build generates the evidence bundle for one review run.
//
// Lint always runs on the source. Trace runs only when input.Input is
// non-nil, before/after verification only when both before and after are
// supplied, and a proposal only when Optimize or Lift is selected. Reports
// that were not requested are recorded as notRun with a reason.
func Build(input Input) (*Bundle, error) {
	if input.Optimize && input.Lift {
		return nil, codeError(errorreport.CodeUsage, "review: -lift cannot be combined with -optimize")
	}
	if input.Optimize || input.Lift {
		if input.Before != nil || input.After != nil {
			return nil, codeError(errorreport.CodeUsage, "review: -optimize and -lift cannot be combined with -before or -after")
		}
	}
	if (input.Before != nil) != (input.After != nil) {
		return nil, codeError(errorreport.CodeUsage, "review: -before and -after must be supplied together")
	}
	needsFixtures := input.Before != nil || input.Optimize || input.Lift
	if needsFixtures && len(input.Fixtures) == 0 {
		return nil, codeError(errorreport.CodeUsage, "review: before/after verification and -optimize or -lift require a non-empty -fixtures")
	}
	if !needsFixtures && len(input.Fixtures) != 0 {
		return nil, codeError(errorreport.CodeUsage, "review: -fixtures requires -before and -after, -optimize or -lift")
	}

	sourceValue, err := decodeDocument(input.Source, "source")
	if err != nil {
		return nil, err
	}
	sourceKind, err := documentKind(sourceValue, "source")
	if err != nil {
		return nil, err
	}
	sourceHash, err := golt.CanonicalHash(sourceValue)
	if err != nil {
		return nil, internalError(err)
	}
	if (input.Optimize || input.Lift) && sourceKind != KindSpec {
		flag := "-optimize"
		if input.Lift {
			flag = "-lift"
		}
		return nil, codeError(errorreport.CodeUsage, "review: %s requires -source to be a chainr spec, not a mapping table", flag)
	}
	if input.IncludeSourceNames {
		checkName := func(path, label string) error {
			if !isBaseName(filepath.Base(path)) {
				return codeError(errorreport.CodeUsage, "review: %s must name a file when source names are included", label)
			}
			return nil
		}
		if err := checkName(input.SourceName, "-source"); err != nil {
			return nil, err
		}
		if input.Before != nil {
			if err := checkName(input.BeforeName, "-before"); err != nil {
				return nil, err
			}
		}
		if input.After != nil {
			if err := checkName(input.AfterName, "-after"); err != nil {
				return nil, err
			}
		}
	}

	var effective []verify.Fixture
	var fixturesBlock *Fixtures
	if needsFixtures {
		effective, fixturesBlock, err = buildFixtures(input.Fixtures, input.IncludeFixtureNames, input.IncludePayloads)
		if err != nil {
			return nil, err
		}
	}

	lintName := ""
	if input.IncludeSourceNames {
		lintName = filepath.Base(input.SourceName)
	}
	var lintReport lint.Report
	if sourceKind == KindSpec {
		lintReport = lint.CheckSpec(lint.Spec{Name: lintName, Value: sourceValue}, lint.Options{})
	} else {
		lintReport = lint.CheckTable(lint.Table{Name: lintName, Value: sourceValue}, lint.Options{})
	}

	var traceReport *golt.Trace
	if input.Input != nil {
		traceReport, err = traceSource(sourceValue, sourceKind, input.Input)
		if err != nil {
			return nil, err
		}
	}

	var (
		comparisonBlock *Comparison
		optimizeReport  *optimize.Proposal
		liftReport      *lift.Proposal
		comparison      *verify.Comparison
	)
	switch {
	case input.Before != nil:
		beforeValue, err := decodeDocument(input.Before, "before")
		if err != nil {
			return nil, err
		}
		afterValue, err := decodeDocument(input.After, "after")
		if err != nil {
			return nil, err
		}
		beforeKind, err := documentKind(beforeValue, "before")
		if err != nil {
			return nil, err
		}
		afterKind, err := documentKind(afterValue, "after")
		if err != nil {
			return nil, err
		}
		comparison, err = verify.CompareJSON(input.Before, input.After, effective)
		if err != nil {
			return nil, err
		}
		beforeDocument := Document{Kind: beforeKind, Hash: comparison.BeforeHash}
		afterDocument := Document{Kind: afterKind, Hash: comparison.AfterHash}
		if input.IncludeSourceNames {
			beforeDocument.Name = filepath.Base(input.BeforeName)
			afterDocument.Name = filepath.Base(input.AfterName)
		}
		if input.IncludePayloads {
			if beforeDocument.Payload, err = canonicalPayload(beforeValue); err != nil {
				return nil, err
			}
			if afterDocument.Payload, err = canonicalPayload(afterValue); err != nil {
				return nil, err
			}
		}
		comparisonBlock = &Comparison{Before: beforeDocument, After: afterDocument}
	case input.Optimize:
		optimizeReport, comparison, err = buildOptimize(input.Source, effective)
		if err != nil {
			return nil, err
		}
	case input.Lift:
		liftReport, comparison, err = buildLift(input.Source, effective)
		if err != nil {
			return nil, err
		}
	}

	sourceDocument := Document{Kind: sourceKind, Hash: sourceHash}
	if input.IncludeSourceNames {
		sourceDocument.Name = filepath.Base(input.SourceName)
	}
	if input.IncludePayloads {
		if sourceDocument.Payload, err = canonicalPayload(sourceValue); err != nil {
			return nil, err
		}
	}

	embeddedLint := &lintReport
	if !input.IncludePayloads {
		embeddedLint = redactLintReport(&lintReport)
	}
	reports := Reports{
		Lint: LintReport{
			SchemaVersion: lint.SchemaVersion,
			Status:        StatusRun,
			Report:        embeddedLint,
		},
		Trace: TraceReport{
			SchemaVersion: golt.TraceSchemaVersion,
			Status:        StatusNotRun,
			Reason:        ReasonNoInput,
		},
		Verification: VerificationReport{
			SchemaVersion: verify.SchemaVersion,
			Status:        StatusNotRun,
			Reason:        ReasonNoVerification,
		},
		Optimize: OptimizeReport{
			SchemaVersion: optimize.SchemaVersion,
			Status:        StatusNotRun,
			Reason:        ReasonNotRequested,
		},
		Lift: LiftReport{
			SchemaVersion: lift.SchemaVersion,
			Status:        StatusNotRun,
			Reason:        ReasonNotRequested,
		},
	}
	if traceReport != nil {
		embedded := traceReport
		if !input.IncludePayloads {
			embedded = redactTrace(traceReport)
		}
		reports.Trace = TraceReport{
			SchemaVersion: traceReport.SchemaVersion,
			Status:        StatusRun,
			Report:        embedded,
		}
	}
	if comparison != nil {
		embedded := comparison
		if !input.IncludePayloads {
			embedded = redactComparison(comparison)
		}
		reports.Verification = VerificationReport{
			SchemaVersion: comparison.SchemaVersion,
			Status:        StatusRun,
			Report:        embedded,
		}
	}
	switch {
	case input.Optimize:
		embedded := optimizeReport
		if !input.IncludePayloads {
			embedded = redactOptimize(optimizeReport)
		}
		reports.Optimize = OptimizeReport{
			SchemaVersion: optimizeReport.SchemaVersion,
			Status:        StatusRun,
			Report:        embedded,
		}
		reports.Lift.Reason = ReasonOtherProposal
	case input.Lift:
		embedded := liftReport
		if !input.IncludePayloads {
			embedded = redactLift(liftReport)
		}
		reports.Lift = LiftReport{
			SchemaVersion: liftReport.SchemaVersion,
			Status:        StatusRun,
			Report:        embedded,
		}
		reports.Optimize.Reason = ReasonOtherProposal
	}

	traceCoverage := TraceCoverage{Status: StatusNotRun}
	if traceReport != nil {
		traceCoverage = traceCoverageOf(reports.Trace.Report)
	}
	verificationCoverage := VerificationCoverage{Status: StatusNotRun}
	if comparison != nil {
		verificationCoverage = verificationCoverageOf(comparison)
	}

	version := input.ToolVersion
	if version == "" {
		version = "dev"
	}
	return &Bundle{
		SchemaVersion: SchemaVersion,
		Generator: Generator{
			Command: Command,
			Version: version,
		},
		Tools: Tools{
			Goltlint:   version,
			Golttrace:  version,
			Goltverify: version,
		},
		Privacy: Privacy{
			SourceNamesIncluded:  input.IncludeSourceNames,
			FixtureNamesIncluded: input.IncludeFixtureNames,
			PayloadIncluded:      input.IncludePayloads,
		},
		Source:     sourceDocument,
		Comparison: comparisonBlock,
		Fixtures:   fixturesBlock,
		Reports:    reports,
		Coverage: Coverage{
			Trace:        traceCoverage,
			Verification: verificationCoverage,
		},
	}, nil
}

// Encode seals the bundle with its content hash and writes the deterministic
// indented JSON document. Generating the same bundle twice yields the same
// bytes.
func Encode(bundle *Bundle) ([]byte, error) {
	bundle.SchemaVersion = SchemaVersion
	bundle.BundleHash = ""
	probe, err := marshalBundle(bundle)
	if err != nil {
		return nil, internalError(err)
	}
	value, err := golt.Decode(probe)
	if err != nil {
		return nil, internalError(err)
	}
	object, ok := value.(*golt.Object)
	if !ok {
		return nil, internalError(fmt.Errorf("bundle encoding is not an object"))
	}
	object.Delete("bundleHash")
	hash, err := golt.CanonicalHash(object)
	if err != nil {
		return nil, internalError(err)
	}
	bundle.BundleHash = hash
	data, err := marshalBundle(bundle)
	if err != nil {
		return nil, internalError(err)
	}
	return data, nil
}

func marshalBundle(bundle *Bundle) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(bundle); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func traceSource(sourceValue any, sourceKind string, inputData []byte) (*golt.Trace, error) {
	inputValue, err := decodeDocument(inputData, "input")
	if err != nil {
		return nil, err
	}
	var chain *golt.Chainr
	switch sourceKind {
	case KindSpec:
		chain, err = golt.Chain(sourceValue)
		if err != nil {
			return nil, &mapping.Error{Code: errorreport.CodeInvalidSpec, Message: fmt.Sprintf("review: compiling spec: %v", err)}
		}
	default:
		chain, err = mapping.Chain(sourceValue)
		if err != nil {
			return nil, err
		}
	}
	report, err := chain.Trace(inputValue, nil)
	if err != nil {
		return nil, &mapping.Error{Code: errorreport.CodeTransform, Message: fmt.Sprintf("review: tracing input: %v", err)}
	}
	return report, nil
}

func buildOptimize(source []byte, fixtures []verify.Fixture) (*optimize.Proposal, *verify.Comparison, error) {
	proposal, err := optimize.ProposeJSON(source, optimize.Options{})
	if err != nil {
		return nil, nil, &mapping.Error{Code: errorreport.CodeInvalidSpec, Message: fmt.Sprintf("review: optimizing: %v", err)}
	}
	after := source
	if proposal.Candidate != nil {
		after, err = golt.CanonicalJSON(proposal.Candidate)
		if err != nil {
			return nil, nil, &mapping.Error{Code: errorreport.CodeInvalidSpec, Message: fmt.Sprintf("review: encoding candidate: %v", err)}
		}
	}
	comparison, err := verify.CompareJSON(source, after, fixtures)
	if err != nil {
		return nil, nil, err
	}
	return proposal, comparison, nil
}

func buildLift(source []byte, fixtures []verify.Fixture) (*lift.Proposal, *verify.Comparison, error) {
	proposal, err := lift.ProposeJSON(source, lift.Options{})
	if err != nil {
		return nil, nil, &mapping.Error{Code: errorreport.CodeInvalidSpec, Message: fmt.Sprintf("review: lifting: %v", err)}
	}
	var comparison *verify.Comparison
	if proposal.Candidate != nil {
		candidate, err := golt.CanonicalJSON(proposal.Candidate)
		if err != nil {
			return nil, nil, &mapping.Error{Code: errorreport.CodeInvalidSpec, Message: fmt.Sprintf("review: encoding candidate: %v", err)}
		}
		comparison, err = verify.CompareJSON(source, candidate, fixtures)
		if err != nil {
			return nil, nil, err
		}
		return proposal, comparison, nil
	}
	program, err := verify.CompileSpecJSON(source)
	if err != nil {
		return nil, nil, err
	}
	comparison, err = verify.Compare(program, program, nil)
	if err != nil {
		return nil, nil, err
	}
	return proposal, comparison, nil
}

func buildFixtures(raw []verify.Fixture, includeNames, includePayloads bool) ([]verify.Fixture, *Fixtures, error) {
	sorted, err := verify.SortFixtures(raw)
	if err != nil {
		return nil, nil, err
	}
	if len(sorted) == 0 {
		return nil, nil, codeError(errorreport.CodeUsage, "review: -fixtures must contain at least one fixture")
	}
	width := 3
	if digits := len(strconv.Itoa(len(sorted))); digits > width {
		width = digits
	}
	effective := make([]verify.Fixture, 0, len(sorted))
	entries := make([]FixtureEntry, 0, len(sorted))
	for index, fixture := range sorted {
		entry := FixtureEntry{ID: fmt.Sprintf("fixture-%0*d", width, index+1)}
		name := entry.ID
		if includeNames {
			name = fixture.Name
			entry.Name = fixture.Name
		}
		if includePayloads {
			payload, err := canonicalPayload(fixture.Input)
			if err != nil {
				return nil, nil, err
			}
			entry.Input = payload
		}
		entries = append(entries, entry)
		effective = append(effective, verify.Fixture{Name: name, Input: fixture.Input})
	}
	hash, err := verify.HashFixtures(effective)
	if err != nil {
		return nil, nil, err
	}
	return effective, &Fixtures{Count: len(effective), Hash: hash, Items: entries}, nil
}

// redactedLintFindingMessage returns the diagnostic wording a lint finding
// carries when payloads are excluded. Findings whose messages quote values
// from the source document are replaced with wording that does not repeat
// them; other findings only describe the document shape.
func redactedLintFindingMessage(code string) (string, bool) {
	switch code {
	case lint.CodeUnknownOperation:
		return "unknown operation", true
	case lint.CodeUnknownFunction:
		return "unknown modifier function", true
	case lint.CodeUndefinedTable:
		return "undefined lookup table", true
	case lint.CodeDuplicateRuleSet:
		return "duplicate ruleSetId and version", true
	}
	return "", false
}

// redactedLintSuggestionMessage returns the wording a lint suggestion carries
// when payloads are excluded. Suggestions propose concrete values, so their
// messages never repeat either the source value or the proposed one.
func redactedLintSuggestionMessage(findingCode, kind string) string {
	if findingCode == lint.CodeEscapedJSON {
		return "replace the escaped JSON string with the decoded JSON value"
	}
	switch kind {
	case lint.SuggestionReplace:
		return "replace the value with the nearest known name"
	case lint.SuggestionReplaceFunction:
		return "replace the function name, keeping the arguments and the rest of the expression"
	}
	return "suggestion details omitted while payloads are excluded"
}

// redactLintReport removes diagnostic paths, suggestion values and the
// diagnostic messages that quote source literals from a lint report embedded
// without payload consent. Finding, related, suggestion, duplicate and largest
// paths are JSON paths into the source document and can repeat its member
// names, so they are cleared while entry counts, kinds, hashes and sizes are
// kept.
func redactLintReport(report *lint.Report) *lint.Report {
	if report == nil {
		return nil
	}
	redacted := &lint.Report{
		SchemaVersion: report.SchemaVersion,
		SourceDigests: report.SourceDigests,
	}
	if report.Duplicates != nil {
		redacted.Duplicates = make([]lint.Duplicate, len(report.Duplicates))
		for index, duplicate := range report.Duplicates {
			copied := duplicate
			if duplicate.Paths != nil {
				copied.Paths = make([]lint.Location, len(duplicate.Paths))
				for pathIndex, location := range duplicate.Paths {
					copied.Paths[pathIndex] = lint.Location{Source: location.Source}
				}
			}
			redacted.Duplicates[index] = copied
		}
	}
	if report.Largest != nil {
		redacted.Largest = make([]lint.SizeEntry, len(report.Largest))
		for index, entry := range report.Largest {
			redacted.Largest[index] = lint.SizeEntry{Source: entry.Source, Bytes: entry.Bytes}
		}
	}
	if report.Findings != nil {
		redacted.Findings = make([]lint.Finding, len(report.Findings))
		for index, finding := range report.Findings {
			copied := finding
			copied.Path = ""
			if message, ok := redactedLintFindingMessage(finding.Code); ok {
				copied.Message = message
			}
			if finding.Related != nil {
				copied.Related = make([]lint.Location, len(finding.Related))
				for relatedIndex, related := range finding.Related {
					copied.Related[relatedIndex] = lint.Location{Source: related.Source}
				}
			}
			if finding.Suggestions != nil {
				copied.Suggestions = make([]lint.Suggestion, len(finding.Suggestions))
				for suggestionIndex, suggestion := range finding.Suggestions {
					suggestion.Path = ""
					suggestion.Value = nil
					suggestion.Expected = nil
					suggestion.Message = redactedLintSuggestionMessage(finding.Code, suggestion.Kind)
					copied.Suggestions[suggestionIndex] = suggestion
				}
			}
			redacted.Findings[index] = copied
		}
	}
	return redacted
}

// redactTrace removes traced document snapshots, changed values, change paths,
// write paths and rule/table identities from a trace report embedded without
// payload consent. Change paths are removed because wildcard rules can embed
// input member names in the output path; rule paths can embed lookup entry keys
// and values, so writes and unresolved writes are omitted and coverage keeps
// only counts, step identities, rule origins by kind and business rule indices.
func redactTrace(trace *golt.Trace) *golt.Trace {
	if trace == nil {
		return nil
	}
	redacted := &golt.Trace{
		SchemaVersion: trace.SchemaVersion,
		Coverage:      redactTraceCoverage(trace.Coverage),
	}
	if trace.Steps != nil {
		redacted.Steps = make([]golt.StepTrace, len(trace.Steps))
		for index, step := range trace.Steps {
			copied := golt.StepTrace{
				Index:     step.Index,
				Operation: step.Operation,
			}
			if step.Changes != nil {
				copied.Changes = make([]golt.Change, len(step.Changes))
				for changeIndex, change := range step.Changes {
					copied.Changes[changeIndex] = golt.Change{Path: "", Kind: change.Kind}
				}
			}
			redacted.Steps[index] = copied
		}
	}
	return redacted
}

func redactTraceCoverage(coverage golt.Coverage) golt.Coverage {
	redacted := golt.Coverage{}
	if coverage.UnmatchedInput != nil {
		// Keep one empty entry per unclaimed leaf so measured state and count
		// survive without exposing input member names.
		redacted.UnmatchedInput = make([]string, len(coverage.UnmatchedInput))
	}
	if coverage.Rules != nil {
		redacted.Rules = make([]golt.RuleCoverage, len(coverage.Rules))
		for index, rule := range coverage.Rules {
			copied := golt.RuleCoverage{
				Step:       rule.Step,
				Operation:  rule.Operation,
				Matches:    rule.Matches,
				Writes:     rule.Writes,
				Unresolved: rule.Unresolved,
			}
			if rule.Origin != nil {
				origin := &golt.Origin{Kind: rule.Origin.Kind}
				if rule.Origin.BusinessRules != nil {
					origin.BusinessRules = append([]int(nil), rule.Origin.BusinessRules...)
				}
				copied.Origin = origin
			}
			redacted.Rules[index] = copied
		}
	}
	if coverage.Tables != nil {
		redacted.Tables = make([]golt.TableCoverage, len(coverage.Tables))
		for index, table := range coverage.Tables {
			copied := golt.TableCoverage{
				Mode:             table.Mode,
				TotalEntries:     table.TotalEntries,
				UsedEntries:      table.UsedEntries,
				CoveredEntries:   []string{},
				UncoveredEntries: []string{},
			}
			if table.BusinessRules != nil {
				copied.BusinessRules = append([]int(nil), table.BusinessRules...)
			}
			redacted.Tables[index] = copied
		}
	}
	return redacted
}

// redactComparison removes fixture outputs, difference values, difference paths
// and traced rule write paths from a verification report embedded without
// payload consent. It keeps the gate, hashes, per-fixture status, difference
// kinds, trace counts and error evidence. Difference paths are removed because
// wildcard transformations can embed fixture member names in output paths.
func redactComparison(comparison *verify.Comparison) *verify.Comparison {
	if comparison == nil {
		return nil
	}
	redacted := &verify.Comparison{
		SchemaVersion: comparison.SchemaVersion,
		Gate:          comparison.Gate,
		BeforeHash:    comparison.BeforeHash,
		AfterHash:     comparison.AfterHash,
		FixturesHash:  comparison.FixturesHash,
		Fixtures:      comparison.Fixtures,
	}
	if comparison.Results != nil {
		redacted.Results = make([]verify.Result, len(comparison.Results))
		for index, result := range comparison.Results {
			copied := verify.Result{
				Name:   result.Name,
				Status: result.Status,
				Error:  result.Error,
				Errors: result.Errors,
				Trace:  redactVerificationTrace(result.Trace),
			}
			if result.Differences != nil {
				copied.Differences = make([]verify.Difference, len(result.Differences))
				for differenceIndex, difference := range result.Differences {
					copied.Differences[differenceIndex] = verify.Difference{Path: "", Kind: difference.Kind}
				}
			}
			redacted.Results[index] = copied
		}
	}
	return redacted
}

func redactVerificationTrace(report *verify.TraceReport) *verify.TraceReport {
	if report == nil {
		return nil
	}
	return &verify.TraceReport{
		Before: redactVerificationTraceSummary(report.Before),
		After:  redactVerificationTraceSummary(report.After),
	}
}

func redactVerificationTraceSummary(summary *verify.TraceSummary) *verify.TraceSummary {
	if summary == nil {
		return nil
	}
	return &verify.TraceSummary{
		Steps:      summary.Steps,
		Writes:     summary.Writes,
		Unresolved: summary.Unresolved,
		Changes:    summary.Changes,
	}
}

const redactedOptimizePassReason = "pass details omitted while payloads are excluded"

// redactedLiftRejectionReason returns the fixed wording a lift rejection
// carries when payloads are excluded. Rejection reasons quote path segments,
// lookup aliases and modify expressions from the source spec; the code keeps
// the rejection category while the wording stays source-independent.
func redactedLiftRejectionReason(code string) string {
	switch code {
	case lift.CodeUnsupportedOperation:
		return "operation or step order is not produced by mapping table compilation"
	case lift.CodeUnsupportedPath:
		return "path syntax is not supported by mapping tables"
	case lift.CodeUnsupportedExpression:
		return "modify expression is not liftable"
	case lift.CodeRemoveStep:
		return "remove step is not liftable"
	case lift.CodeLookupRuntime:
		return "runtime lookup is not liftable"
	case lift.CodeAmbiguousShape:
		return "spec shape is ambiguous"
	case lift.CodeInvalidCandidate:
		return "reconstructed table did not compile"
	}
	return "rejection details omitted while payloads are excluded"
}

// redactOptimize removes the proposed spec candidate and pass diagnostics that
// quote source paths or lookup entries from an optimize report embedded without
// payload consent, keeping stats, statuses, conditions and rewrites. Pass
// locations are JSON paths into the source spec and can repeat its member
// names, so they are cleared together with pass reasons.
func redactOptimize(proposal *optimize.Proposal) *optimize.Proposal {
	if proposal == nil {
		return nil
	}
	redacted := *proposal
	redacted.Candidate = nil
	if proposal.Passes != nil {
		redacted.Passes = make([]optimize.PassResult, len(proposal.Passes))
		for index, pass := range proposal.Passes {
			copied := pass
			copied.Location = ""
			if copied.Reason != "" {
				copied.Reason = redactedOptimizePassReason
			}
			redacted.Passes[index] = copied
		}
	}
	return &redacted
}

// redactLift removes the proposed mapping table candidate, rejection paths and
// rejection reasons that quote source paths or expressions from a lift report
// embedded without payload consent, keeping liftability, rejection codes and
// steps, metadata and any adoption block. Rejection paths are JSON paths into
// the spec and can repeat its member names, so they are cleared too.
func redactLift(proposal *lift.Proposal) *lift.Proposal {
	if proposal == nil {
		return nil
	}
	redacted := *proposal
	redacted.Candidate = nil
	redacted.Rejections = redactLiftRejections(proposal.Rejections)
	if proposal.Steps != nil {
		redacted.Steps = make([]lift.StepReport, len(proposal.Steps))
		for index, step := range proposal.Steps {
			copied := step
			copied.Rejections = redactLiftRejections(step.Rejections)
			redacted.Steps[index] = copied
		}
	}
	return &redacted
}

func redactLiftRejections(rejections []lift.Rejection) []lift.Rejection {
	if rejections == nil {
		return nil
	}
	redacted := make([]lift.Rejection, len(rejections))
	for index, rejection := range rejections {
		copied := rejection
		copied.Path = ""
		copied.Reason = redactedLiftRejectionReason(rejection.Code)
		redacted[index] = copied
	}
	return redacted
}

func decodeDocument(data []byte, label string) (any, error) {
	value, err := golt.Decode(data)
	if err != nil {
		return nil, &mapping.Error{Code: errorreport.CodeDecode, Message: fmt.Sprintf("review: decoding %s: %v", label, err)}
	}
	return value, nil
}

func documentKind(value any, label string) (string, error) {
	switch value.(type) {
	case *golt.Array:
		return KindSpec, nil
	case *golt.Object:
		return KindTable, nil
	}
	return "", &mapping.Error{Code: errorreport.CodeInvalidSpec, Message: fmt.Sprintf("review: %s must be a chainr spec array or a mapping table object", label)}
}

func canonicalPayload(value any) (json.RawMessage, error) {
	raw, err := golt.CanonicalJSON(value)
	if err != nil {
		return nil, internalError(err)
	}
	return json.RawMessage(raw), nil
}

func codeError(code, format string, args ...any) error {
	return &mapping.Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

func internalError(err error) error {
	return &mapping.Error{Code: errorreport.CodeInternal, Message: fmt.Sprintf("review: %v", err)}
}

func traceCoverageOf(report *golt.Trace) TraceCoverage {
	coverage := TraceCoverage{Status: StatusRun, Scope: ScopeOneRun}
	if report.Coverage.UnmatchedInput == nil {
		coverage.UnmatchedInput = UnmatchedUnmeasured
	} else {
		coverage.UnmatchedInput = UnmatchedMeasured
		if len(report.Coverage.UnmatchedInput) > 0 {
			coverage.UnmatchedPaths = append([]string(nil), report.Coverage.UnmatchedInput...)
		}
	}
	for _, rule := range report.Coverage.UnusedRules() {
		coverage.UnusedRules = append(coverage.UnusedRules, RuleRef{
			Step:      rule.Step,
			Operation: rule.Operation,
			Rule:      rule.Rule,
		})
	}
	for _, rule := range report.Coverage.Rules {
		if rule.Unresolved > 0 {
			coverage.UnresolvedRules = append(coverage.UnresolvedRules, RuleRef{
				Step:      rule.Step,
				Operation: rule.Operation,
				Rule:      rule.Rule,
			})
		}
	}
	for _, table := range report.Coverage.Tables {
		if len(table.UncoveredEntries) == 0 && table.TotalEntries <= table.UsedEntries {
			continue
		}
		coverage.Tables = append(coverage.Tables, TableCaveat{
			Name:             table.Name,
			TotalEntries:     table.TotalEntries,
			UsedEntries:      table.UsedEntries,
			UncoveredEntries: append([]string(nil), table.UncoveredEntries...),
		})
	}
	return coverage
}

func verificationCoverageOf(comparison *verify.Comparison) VerificationCoverage {
	fixtures := comparison.Fixtures
	return VerificationCoverage{
		Status:   StatusRun,
		Gate:     comparison.Gate,
		Fixtures: &fixtures,
	}
}
