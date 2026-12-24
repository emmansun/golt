package review

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/doc"
	"github.com/emmansun/golt/internal/errorreport"
	"github.com/emmansun/golt/lift"
	"github.com/emmansun/golt/lint"
	"github.com/emmansun/golt/mapping"
	"github.com/emmansun/golt/optimize"
	"github.com/emmansun/golt/verify"
)

// Validate checks one encoded review evidence bundle against the bundle
// contract.
//
// The input must be strict JSON: comments, a byte order mark and trailing
// content are rejected so the validated bytes can be consumed by a strict JSON
// parser. It verifies the schema versions of the bundle and every embedded
// report, strict members on the bundle and on every nested report object, the
// bundle content hash, the identity hashes that tie the verification report to
// its source, comparison or proposal, the consistency between a gate and its
// per-fixture evidence, the privacy markers and every place they allow,
// including the redacted shape of embedded reports when payloads are excluded,
// and the derived coverage caveats. When payloads are
// included it recomputes their content hashes; without payloads it checks
// hash syntax and consistency between reports, but it cannot prove what the
// excluded source, fixtures or candidate contained. A bundle is not signed and
// validation never authenticates who produced it.
//
// Any violation is reported as an invalid-bundle error.
func Validate(data []byte) error {
	if !json.Valid(data) {
		return invalid("decoding JSON: bundle must be strict JSON without comments")
	}
	value, err := golt.Decode(data)
	if err != nil {
		return invalid("decoding JSON: %v", err)
	}
	root, ok := value.(*golt.Object)
	if !ok {
		return invalid("bundle must be a JSON object")
	}
	return validateBundle(root)
}

func validateBundle(root *golt.Object) error {
	if err := checkMembers(root, "bundle",
		[]string{"schemaVersion", "bundleHash", "generator", "tools", "privacy", "source", "reports", "coverage"},
		[]string{"comparison", "fixtures"}); err != nil {
		return err
	}
	schemaVersion, err := requireInt(root, "schemaVersion", "bundle")
	if err != nil {
		return err
	}
	if schemaVersion != SchemaVersion {
		return invalid("bundle: unsupported schemaVersion %d (want %d)", schemaVersion, SchemaVersion)
	}
	bundleHash, err := requireString(root, "bundleHash", "bundle")
	if err != nil {
		return err
	}
	if !isHash(bundleHash) {
		return invalid("bundle: bundleHash must be a 64-character lowercase SHA-256 hex string")
	}
	computedBundleHash, err := computeBundleHash(root)
	if err != nil {
		return invalid("bundle: computing bundleHash: %v", err)
	}
	if bundleHash != computedBundleHash {
		return invalid("bundle: bundleHash does not match the bundle content hash (recorded %s, computed %s)", bundleHash, computedBundleHash)
	}

	generatorObject, err := requireObject(root, "generator", "bundle")
	if err != nil {
		return err
	}
	if err := checkMembers(generatorObject, "generator", []string{"command", "version"}, nil); err != nil {
		return err
	}
	command, err := requireString(generatorObject, "command", "generator")
	if err != nil {
		return err
	}
	if command != Command {
		return invalid("generator: command must be %q", Command)
	}
	if _, err := requireText(generatorObject, "version", "generator"); err != nil {
		return err
	}

	toolsObject, err := requireObject(root, "tools", "bundle")
	if err != nil {
		return err
	}
	if err := checkMembers(toolsObject, "tools", []string{"goltlint", "golttrace", "goltverify"}, nil); err != nil {
		return err
	}
	for _, key := range []string{"goltlint", "golttrace", "goltverify"} {
		if _, err := requireText(toolsObject, key, "tools"); err != nil {
			return err
		}
	}

	privacyObject, err := requireObject(root, "privacy", "bundle")
	if err != nil {
		return err
	}
	if err := checkMembers(privacyObject, "privacy", []string{"sourceNamesIncluded", "fixtureNamesIncluded", "payloadIncluded"}, nil); err != nil {
		return err
	}
	sourceNamesIncluded, err := requireBool(privacyObject, "sourceNamesIncluded", "privacy")
	if err != nil {
		return err
	}
	fixtureNamesIncluded, err := requireBool(privacyObject, "fixtureNamesIncluded", "privacy")
	if err != nil {
		return err
	}
	payloadIncluded, err := requireBool(privacyObject, "payloadIncluded", "privacy")
	if err != nil {
		return err
	}

	sourceObject, err := requireObject(root, "source", "bundle")
	if err != nil {
		return err
	}
	sourceDocument, err := parseDocument(sourceObject, "source", sourceNamesIncluded, payloadIncluded)
	if err != nil {
		return err
	}

	var comparisonBlock *checkedComparison
	if value, present := root.Get("comparison"); present {
		comparisonObject, ok := value.(*golt.Object)
		if !ok {
			return invalid("comparison must be an object")
		}
		if err := checkMembers(comparisonObject, "comparison", []string{"before", "after"}, nil); err != nil {
			return err
		}
		beforeObject, err := requireObject(comparisonObject, "before", "comparison")
		if err != nil {
			return err
		}
		afterObject, err := requireObject(comparisonObject, "after", "comparison")
		if err != nil {
			return err
		}
		beforeDocument, err := parseDocument(beforeObject, "comparison.before", sourceNamesIncluded, payloadIncluded)
		if err != nil {
			return err
		}
		afterDocument, err := parseDocument(afterObject, "comparison.after", sourceNamesIncluded, payloadIncluded)
		if err != nil {
			return err
		}
		comparisonBlock = &checkedComparison{before: beforeDocument, after: afterDocument}
	}

	var fixturesBlock *checkedFixtures
	if value, present := root.Get("fixtures"); present {
		fixturesObject, ok := value.(*golt.Object)
		if !ok {
			return invalid("fixtures must be an object")
		}
		fixturesBlock, err = parseFixtures(fixturesObject, fixtureNamesIncluded, payloadIncluded)
		if err != nil {
			return err
		}
	}

	reportsObject, err := requireObject(root, "reports", "bundle")
	if err != nil {
		return err
	}
	if err := checkMembers(reportsObject, "reports", []string{"lint", "trace", "verification", "optimize", "lift"}, nil); err != nil {
		return err
	}
	lintSlot, err := parseSlot(reportsObject, "lint", lint.SchemaVersion)
	if err != nil {
		return err
	}
	traceSlot, err := parseSlot(reportsObject, "trace", golt.TraceSchemaVersion)
	if err != nil {
		return err
	}
	verificationSlot, err := parseSlot(reportsObject, "verification", verify.SchemaVersion)
	if err != nil {
		return err
	}
	optimizeSlot, err := parseSlot(reportsObject, "optimize", optimize.SchemaVersion)
	if err != nil {
		return err
	}
	liftSlot, err := parseSlot(reportsObject, "lift", lift.SchemaVersion)
	if err != nil {
		return err
	}

	if lintSlot.Status != StatusRun {
		return invalid("reports.lint: lint always runs on the source")
	}
	if err := validateLintReport(lintSlot.Report, lintSlot.Context, sourceNamesIncluded, sourceDocument.Name, payloadIncluded); err != nil {
		return err
	}

	var traceReport *golt.Trace
	if traceSlot.Status == StatusRun {
		traceReport, err = validateTraceReport(traceSlot.Report, traceSlot.Context, payloadIncluded)
		if err != nil {
			return err
		}
	}

	var comparisonReport *verify.Comparison
	if verificationSlot.Status == StatusRun {
		comparisonReport, err = validateVerificationReport(verificationSlot.Report, verificationSlot.Context, payloadIncluded)
		if err != nil {
			return err
		}
	}

	var (
		optimizeCandidate    any
		hasOptimizeCandidate bool
		optimizeApplied      bool
	)
	if optimizeSlot.Status == StatusRun {
		optimizeCandidate, hasOptimizeCandidate, optimizeApplied, err = validateOptimizeReport(optimizeSlot.Report, optimizeSlot.Context, payloadIncluded)
		if err != nil {
			return err
		}
	}

	var (
		liftable         bool
		liftCandidate    any
		hasLiftCandidate bool
	)
	if liftSlot.Status == StatusRun {
		liftable, liftCandidate, hasLiftCandidate, err = validateLiftReport(liftSlot.Report, liftSlot.Context, payloadIncluded)
		if err != nil {
			return err
		}
	}

	coverageObject, err := requireObject(root, "coverage", "bundle")
	if err != nil {
		return err
	}
	if err := validateCoverage(coverageObject, traceReport, comparisonReport); err != nil {
		return err
	}

	verificationRun := verificationSlot.Status == StatusRun
	optimizeRun := optimizeSlot.Status == StatusRun
	liftRun := liftSlot.Status == StatusRun
	comparisonMode := comparisonBlock != nil

	if comparisonMode && (optimizeRun || liftRun) {
		return invalid("a comparison cannot be combined with an optimize or lift proposal")
	}
	if optimizeRun && liftRun {
		return invalid("reports.optimize and reports.lift cannot both run in one bundle")
	}
	if comparisonMode && !verificationRun {
		return invalid("comparison requires reports.verification to be run")
	}
	if optimizeRun || liftRun {
		if !verificationRun {
			return invalid("a proposal requires reports.verification to be run")
		}
		if sourceDocument.Kind != KindSpec {
			return invalid("a proposal requires source.kind to be %q", KindSpec)
		}
	}
	if !verificationRun {
		if fixturesBlock != nil {
			return invalid("fixtures must not be present when reports.verification is notRun")
		}
		return nil
	}
	if !comparisonMode && !optimizeRun && !liftRun {
		return invalid("reports.verification ran without a comparison or proposal report")
	}
	if fixturesBlock == nil {
		return invalid("reports.verification requires the fixtures block")
	}

	if comparisonMode {
		if comparisonReport.BeforeHash != comparisonBlock.before.Hash {
			return invalid("reports.verification beforeHash does not match comparison.before.hash")
		}
		if comparisonReport.AfterHash != comparisonBlock.after.Hash {
			return invalid("reports.verification afterHash does not match comparison.after.hash")
		}
	}
	if optimizeRun {
		if comparisonReport.BeforeHash != sourceDocument.Hash {
			return invalid("reports.verification beforeHash does not match source.hash")
		}
		switch {
		case hasOptimizeCandidate:
			hash, err := golt.CanonicalHash(optimizeCandidate)
			if err != nil {
				return invalid("hashing the optimize candidate: %v", err)
			}
			if comparisonReport.AfterHash != hash {
				return invalid("reports.verification afterHash does not match the optimize candidate hash")
			}
		case optimizeApplied:
			if comparisonReport.AfterHash == sourceDocument.Hash {
				return invalid("reports.verification afterHash must not match source.hash for an applied optimize rewrite")
			}
		default:
			if comparisonReport.AfterHash != sourceDocument.Hash {
				return invalid("reports.verification afterHash does not match source.hash")
			}
		}
	}
	if liftRun {
		if comparisonReport.BeforeHash != sourceDocument.Hash {
			return invalid("reports.verification beforeHash does not match source.hash")
		}
		if hasLiftCandidate {
			hash, err := golt.CanonicalHash(liftCandidate)
			if err != nil {
				return invalid("hashing the lift candidate: %v", err)
			}
			if comparisonReport.AfterHash != hash {
				return invalid("reports.verification afterHash does not match the lift candidate hash")
			}
		} else if liftable {
			if comparisonReport.AfterHash == sourceDocument.Hash {
				return invalid("reports.verification afterHash must not match source.hash for a liftable proposal")
			}
		} else {
			if comparisonReport.AfterHash != sourceDocument.Hash {
				return invalid("reports.verification afterHash does not match source.hash for a non-liftable proposal")
			}
			if comparisonReport.Fixtures != 0 || len(comparisonReport.Results) != 0 {
				return invalid("a non-liftable lift proposal must not verify any fixtures")
			}
			if comparisonReport.Gate != verify.GateUnverified {
				return invalid("a non-liftable lift proposal must have an unverified gate")
			}
			emptyHash, err := verify.HashFixtures(nil)
			if err != nil {
				return invalid("hashing the empty fixture list: %v", err)
			}
			if comparisonReport.FixturesHash != emptyHash {
				return invalid("a non-liftable lift proposal must hash the empty fixture list")
			}
		}
	}

	if !(liftRun && !liftable) {
		if comparisonReport.Fixtures != fixturesBlock.Count {
			return invalid("reports.verification fixture count %d does not match fixtures.count %d", comparisonReport.Fixtures, fixturesBlock.Count)
		}
		if comparisonReport.FixturesHash != fixturesBlock.Hash {
			return invalid("reports.verification fixturesHash does not match fixtures.hash")
		}
		for index, result := range comparisonReport.Results {
			if index >= len(fixturesBlock.EffectiveNames) || result.Name != fixturesBlock.EffectiveNames[index] {
				return invalid("reports.verification results[%d].name does not match the effective name of fixtures.items[%d]", index, index)
			}
		}
	}
	return nil
}

func computeBundleHash(root *golt.Object) (string, error) {
	clone, ok := doc.Clone(root).(*golt.Object)
	if !ok {
		return "", fmt.Errorf("bundle is not an object")
	}
	clone.Delete("bundleHash")
	return golt.CanonicalHash(clone)
}

type checkedDocument struct {
	Kind string
	Hash string
	Name string
}

type checkedComparison struct {
	before checkedDocument
	after  checkedDocument
}

type checkedFixtures struct {
	Count          int
	Hash           string
	EffectiveNames []string
}

type parsedSlot struct {
	SchemaVersion int
	Status        string
	Reason        string
	Report        *golt.Object
	Context       string
}

func parseSlot(reports *golt.Object, name string, schemaVersion int) (*parsedSlot, error) {
	context := "reports." + name
	slotObject, err := requireObject(reports, name, "reports")
	if err != nil {
		return nil, err
	}
	if err := checkMembers(slotObject, context, []string{"schemaVersion", "status"}, []string{"reason", "report"}); err != nil {
		return nil, err
	}
	version, err := requireInt(slotObject, "schemaVersion", context)
	if err != nil {
		return nil, err
	}
	if version != schemaVersion {
		return nil, invalid("%s: unsupported schemaVersion %d (want %d)", context, version, schemaVersion)
	}
	status, err := requireString(slotObject, "status", context)
	if err != nil {
		return nil, err
	}
	slot := &parsedSlot{SchemaVersion: version, Status: status, Context: context}
	switch status {
	case StatusRun:
		if _, present := slotObject.Get("reason"); present {
			return nil, invalid("%s: reason must not be present when status is %q", context, StatusRun)
		}
		reportValue, present := slotObject.Get("report")
		if !present {
			return nil, invalid("%s: report is required when status is %q", context, StatusRun)
		}
		reportObject, ok := reportValue.(*golt.Object)
		if !ok {
			return nil, invalid("%s: report must be an object", context)
		}
		slot.Report = reportObject
	case StatusNotRun:
		reason, err := requireText(slotObject, "reason", context)
		if err != nil {
			return nil, err
		}
		if _, present := slotObject.Get("report"); present {
			return nil, invalid("%s: report must not be present when status is %q", context, StatusNotRun)
		}
		slot.Reason = reason
	default:
		return nil, invalid("%s: status must be %q or %q", context, StatusRun, StatusNotRun)
	}
	return slot, nil
}

func validateLintReport(object *golt.Object, context string, sourceNamesIncluded bool, sourceName string, payloadIncluded bool) error {
	if err := checkMembers(object, context, []string{"schemaVersion", "findings", "duplicates", "largest"}, nil); err != nil {
		return err
	}
	findingsArray, err := requireArray(object, "findings", context)
	if err != nil {
		return err
	}
	duplicatesArray, err := requireArray(object, "duplicates", context)
	if err != nil {
		return err
	}
	largestArray, err := requireArray(object, "largest", context)
	if err != nil {
		return err
	}
	if err := validateLintStructure(findingsArray, duplicatesArray, largestArray, context); err != nil {
		return err
	}
	if !payloadIncluded {
		if err := validateRedactedLintPayload(findingsArray, context); err != nil {
			return err
		}
	}
	var report lint.Report
	if err := decodeTyped(object, &report); err != nil {
		return invalid("%s: decoding report: %v", context, err)
	}
	if report.SchemaVersion != lint.SchemaVersion {
		return invalid("%s: unsupported report schemaVersion %d (want %d)", context, report.SchemaVersion, lint.SchemaVersion)
	}
	checkSource := func(label, source string) error {
		if sourceNamesIncluded {
			if source == "" {
				return invalid("%s: %s must carry the included source name", context, label)
			}
			if source != sourceName {
				return invalid("%s: %s %q does not match source.name %q", context, label, source, sourceName)
			}
			return nil
		}
		if source != "" {
			return invalid("%s: %s %q is present while sourceNamesIncluded is false", context, label, source)
		}
		return nil
	}
	for index, finding := range report.Findings {
		if err := checkSource(fmt.Sprintf("findings[%d].source", index), finding.Source); err != nil {
			return err
		}
		if !payloadIncluded && finding.Path != "" {
			return invalid("%s: findings[%d].path must be empty while payloadIncluded is false", context, index)
		}
		for relatedIndex, related := range finding.Related {
			if err := checkSource(fmt.Sprintf("findings[%d].related[%d].source", index, relatedIndex), related.Source); err != nil {
				return err
			}
			if !payloadIncluded && related.Path != "" {
				return invalid("%s: findings[%d].related[%d].path must be empty while payloadIncluded is false", context, index, relatedIndex)
			}
		}
		if !payloadIncluded {
			for suggestionIndex, suggestion := range finding.Suggestions {
				if suggestion.Path != "" {
					return invalid("%s: findings[%d].suggestions[%d].path must be empty while payloadIncluded is false", context, index, suggestionIndex)
				}
			}
		}
	}
	for index, duplicate := range report.Duplicates {
		for pathIndex, path := range duplicate.Paths {
			if err := checkSource(fmt.Sprintf("duplicates[%d].paths[%d].source", index, pathIndex), path.Source); err != nil {
				return err
			}
			if !payloadIncluded && path.Path != "" {
				return invalid("%s: duplicates[%d].paths[%d].path must be empty while payloadIncluded is false", context, index, pathIndex)
			}
		}
	}
	for index, entry := range report.Largest {
		if err := checkSource(fmt.Sprintf("largest[%d].source", index), entry.Source); err != nil {
			return err
		}
		if !payloadIncluded && entry.Path != "" {
			return invalid("%s: largest[%d].path must be empty while payloadIncluded is false", context, index)
		}
	}
	return nil
}

func validateLintStructure(findings, duplicates, largest *golt.Array, context string) error {
	if err := checkArrayObjects(findings, context+".findings", func(finding *golt.Object, findingContext string) error {
		if err := checkMembers(finding, findingContext, []string{"code", "severity", "message"}, []string{"source", "path", "related", "suggestions"}); err != nil {
			return err
		}
		if value, present := finding.Get("related"); present {
			related, ok := value.(*golt.Array)
			if !ok {
				return invalid("%s: member %q must be an array", findingContext, "related")
			}
			if err := checkArrayObjects(related, findingContext+".related", func(location *golt.Object, locationContext string) error {
				return checkMembers(location, locationContext, []string{"path"}, []string{"source"})
			}); err != nil {
				return err
			}
		}
		if value, present := finding.Get("suggestions"); present {
			suggestions, ok := value.(*golt.Array)
			if !ok {
				return invalid("%s: member %q must be an array", findingContext, "suggestions")
			}
			if err := checkArrayObjects(suggestions, findingContext+".suggestions", func(suggestion *golt.Object, suggestionContext string) error {
				return checkMembers(suggestion, suggestionContext, []string{"kind", "message"}, []string{"path", "value", "expected"})
			}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	if err := checkArrayObjects(duplicates, context+".duplicates", func(duplicate *golt.Object, duplicateContext string) error {
		if err := checkMembers(duplicate, duplicateContext, []string{"kind", "hash", "size", "paths", "intentional"}, nil); err != nil {
			return err
		}
		paths, err := requireArray(duplicate, "paths", duplicateContext)
		if err != nil {
			return err
		}
		return checkArrayObjects(paths, duplicateContext+".paths", func(location *golt.Object, locationContext string) error {
			return checkMembers(location, locationContext, []string{"path"}, []string{"source"})
		})
	}); err != nil {
		return err
	}
	return checkArrayObjects(largest, context+".largest", func(entry *golt.Object, entryContext string) error {
		return checkMembers(entry, entryContext, []string{"path", "bytes"}, []string{"source"})
	})
}

func validateRedactedLintPayload(findings *golt.Array, context string) error {
	for index := 0; index < findings.Len(); index++ {
		value, _ := findings.At(index)
		finding, ok := value.(*golt.Object)
		if !ok {
			continue
		}
		code, _ := finding.Get("code")
		findingCode, _ := code.(string)
		if expected, sensitive := redactedLintFindingMessage(findingCode); sensitive {
			message, _ := finding.Get("message")
			if message != expected {
				return invalid("%s: findings[%d].message must be %q while payloadIncluded is false", context, index, expected)
			}
		}
		suggestionsValue, present := finding.Get("suggestions")
		if !present {
			continue
		}
		suggestions, ok := suggestionsValue.(*golt.Array)
		if !ok {
			continue
		}
		for suggestionIndex := 0; suggestionIndex < suggestions.Len(); suggestionIndex++ {
			item, _ := suggestions.At(suggestionIndex)
			suggestion, ok := item.(*golt.Object)
			if !ok {
				continue
			}
			for _, key := range []string{"value", "expected"} {
				if _, present := suggestion.Get(key); present {
					return invalid("%s: findings[%d].suggestions[%d] must not carry %s while payloadIncluded is false", context, index, suggestionIndex, key)
				}
			}
			kind, _ := suggestion.Get("kind")
			kindText, _ := kind.(string)
			expected := redactedLintSuggestionMessage(findingCode, kindText)
			message, _ := suggestion.Get("message")
			if message != expected {
				return invalid("%s: findings[%d].suggestions[%d].message must be %q while payloadIncluded is false", context, index, suggestionIndex, expected)
			}
		}
	}
	return nil
}

func validateTraceReport(object *golt.Object, context string, payloadIncluded bool) (*golt.Trace, error) {
	if err := checkMembers(object, context, []string{"schemaVersion", "input", "output", "steps", "coverage"}, nil); err != nil {
		return nil, err
	}
	stepsArray, err := requireArray(object, "steps", context)
	if err != nil {
		return nil, err
	}
	if !payloadIncluded {
		if err := validateRedactedTracePayload(object, stepsArray, context); err != nil {
			return nil, err
		}
	}
	coverageObject, err := requireObject(object, "coverage", context)
	if err != nil {
		return nil, err
	}
	coverageContext := context + ".coverage"
	if err := checkMembers(coverageObject, coverageContext, []string{"unmatchedInput", "rules"}, []string{"tables"}); err != nil {
		return nil, err
	}
	if _, err := requireArray(coverageObject, "rules", coverageContext); err != nil {
		return nil, err
	}
	if tables, present := coverageObject.Get("tables"); present {
		if _, ok := tables.(*golt.Array); !ok {
			return nil, invalid("%s: member %q must be an array", coverageContext, "tables")
		}
	}
	if !payloadIncluded {
		if err := validateRedactedTraceCoverage(coverageObject, coverageContext); err != nil {
			return nil, err
		}
	} else if err := validateTracePayloadStructure(stepsArray, coverageObject, context); err != nil {
		return nil, err
	}
	var report golt.Trace
	if err := decodeTyped(object, &report); err != nil {
		return nil, invalid("%s: decoding report: %v", context, err)
	}
	if report.SchemaVersion != golt.TraceSchemaVersion {
		return nil, invalid("%s: unsupported report schemaVersion %d (want %d)", context, report.SchemaVersion, golt.TraceSchemaVersion)
	}
	return &report, nil
}

func validateRedactedTracePayload(object *golt.Object, steps *golt.Array, context string) error {
	for _, key := range []string{"input", "output"} {
		value, present := object.Get(key)
		if !present {
			return invalid("%s: missing member %q", context, key)
		}
		if value != nil {
			return invalid("%s: %s must be null while payloadIncluded is false", context, key)
		}
	}
	for index := 0; index < steps.Len(); index++ {
		item, _ := steps.At(index)
		step, ok := item.(*golt.Object)
		if !ok {
			return invalid("%s.steps[%d] must be an object", context, index)
		}
		stepContext := fmt.Sprintf("%s.steps[%d]", context, index)
		if err := checkMembers(step, stepContext, []string{"index", "operation", "input", "output", "changes"}, nil); err != nil {
			return err
		}
		for _, key := range []string{"input", "output"} {
			value, _ := step.Get(key)
			if value != nil {
				return invalid("%s: %s must be null while payloadIncluded is false", stepContext, key)
			}
		}
		changesValue, _ := step.Get("changes")
		if changesValue == nil {
			continue
		}
		changes, ok := changesValue.(*golt.Array)
		if !ok {
			return invalid("%s: member %q must be an array", stepContext, "changes")
		}
		for changeIndex := 0; changeIndex < changes.Len(); changeIndex++ {
			changeItem, _ := changes.At(changeIndex)
			change, ok := changeItem.(*golt.Object)
			if !ok {
				return invalid("%s.changes[%d] must be an object", stepContext, changeIndex)
			}
			changeContext := fmt.Sprintf("%s.changes[%d]", stepContext, changeIndex)
			if err := checkMembers(change, changeContext, []string{"path", "kind", "before", "after"}, nil); err != nil {
				return err
			}
			pathText, err := requireString(change, "path", changeContext)
			if err != nil {
				return err
			}
			if pathText != "" {
				return invalid("%s: path must be empty while payloadIncluded is false", changeContext)
			}
			for _, key := range []string{"before", "after"} {
				value, _ := change.Get(key)
				if value != nil {
					return invalid("%s: %s must be null while payloadIncluded is false", changeContext, key)
				}
			}
		}
	}
	return nil
}

func validateRedactedTraceCoverage(coverage *golt.Object, context string) error {
	unmatchedValue, present := coverage.Get("unmatchedInput")
	if !present {
		return invalid("%s: missing member %q", context, "unmatchedInput")
	}
	if unmatchedValue != nil {
		unmatched, ok := unmatchedValue.(*golt.Array)
		if !ok {
			return invalid("%s: member %q must be an array or null", context, "unmatchedInput")
		}
		for index := 0; index < unmatched.Len(); index++ {
			item, _ := unmatched.At(index)
			pathText, ok := item.(string)
			if !ok {
				return invalid("%s.unmatchedInput[%d] must be a string", context, index)
			}
			if pathText != "" {
				return invalid("%s.unmatchedInput[%d]: path must be empty while payloadIncluded is false", context, index)
			}
		}
	}
	rulesArray, err := requireArray(coverage, "rules", context)
	if err != nil {
		return err
	}
	for index := 0; index < rulesArray.Len(); index++ {
		item, _ := rulesArray.At(index)
		rule, ok := item.(*golt.Object)
		if !ok {
			return invalid("%s.rules[%d] must be an object", context, index)
		}
		ruleContext := fmt.Sprintf("%s.rules[%d]", context, index)
		if err := checkMembers(rule, ruleContext,
			[]string{"step", "operation", "rule", "matches", "writes", "unresolved"},
			[]string{"origin"}); err != nil {
			return err
		}
		ruleText, err := requireString(rule, "rule", ruleContext)
		if err != nil {
			return err
		}
		if ruleText != "" {
			return invalid("%s: rule path must be empty while payloadIncluded is false", ruleContext)
		}
		originValue, present := rule.Get("origin")
		if !present {
			continue
		}
		origin, ok := originValue.(*golt.Object)
		if !ok {
			return invalid("%s.origin must be an object", ruleContext)
		}
		originContext := ruleContext + ".origin"
		if err := checkMembers(origin, originContext, []string{"kind"}, []string{"businessRules"}); err != nil {
			return err
		}
	}
	tablesValue, present := coverage.Get("tables")
	if !present {
		return nil
	}
	tables, ok := tablesValue.(*golt.Array)
	if !ok {
		return invalid("%s: member %q must be an array", context, "tables")
	}
	for index := 0; index < tables.Len(); index++ {
		item, _ := tables.At(index)
		table, ok := item.(*golt.Object)
		if !ok {
			return invalid("%s.tables[%d] must be an object", context, index)
		}
		tableContext := fmt.Sprintf("%s.tables[%d]", context, index)
		if err := checkMembers(table, tableContext,
			[]string{"name", "totalEntries", "usedEntries", "coveredEntries", "uncoveredEntries"},
			[]string{"mode", "businessRules"}); err != nil {
			return err
		}
		name, err := requireString(table, "name", tableContext)
		if err != nil {
			return err
		}
		if name != "" {
			return invalid("%s: lookup table name must be empty while payloadIncluded is false", tableContext)
		}
		for _, key := range []string{"coveredEntries", "uncoveredEntries"} {
			entries, err := requireArray(table, key, tableContext)
			if err != nil {
				return err
			}
			if entries.Len() != 0 {
				return invalid("%s: %s must be empty while payloadIncluded is false", tableContext, key)
			}
		}
	}
	return nil
}

func validateTracePayloadStructure(steps *golt.Array, coverage *golt.Object, context string) error {
	if err := checkArrayObjects(steps, context+".steps", func(step *golt.Object, stepContext string) error {
		if err := checkMembers(step, stepContext, []string{"index", "operation", "input", "output", "changes"}, []string{"writes", "unresolved"}); err != nil {
			return err
		}
		changes, err := requireArray(step, "changes", stepContext)
		if err != nil {
			return err
		}
		if err := checkArrayObjects(changes, stepContext+".changes", func(change *golt.Object, changeContext string) error {
			return checkMembers(change, changeContext, []string{"path", "kind", "before", "after"}, nil)
		}); err != nil {
			return err
		}
		if value, present := step.Get("writes"); present {
			writes, ok := value.(*golt.Array)
			if !ok {
				return invalid("%s: member %q must be an array", stepContext, "writes")
			}
			if err := checkArrayObjects(writes, stepContext+".writes", func(write *golt.Object, writeContext string) error {
				return checkMembers(write, writeContext, []string{"rule", "to"}, []string{"from"})
			}); err != nil {
				return err
			}
		}
		if value, present := step.Get("unresolved"); present {
			unresolved, ok := value.(*golt.Array)
			if !ok {
				return invalid("%s: member %q must be an array", stepContext, "unresolved")
			}
			if err := checkArrayObjects(unresolved, stepContext+".unresolved", func(write *golt.Object, writeContext string) error {
				return checkMembers(write, writeContext, []string{"rule", "from"}, nil)
			}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	coverageContext := context + ".coverage"
	if value, present := coverage.Get("unmatchedInput"); present && value != nil {
		unmatched, ok := value.(*golt.Array)
		if !ok {
			return invalid("%s: member %q must be an array or null", coverageContext, "unmatchedInput")
		}
		for index := 0; index < unmatched.Len(); index++ {
			item, _ := unmatched.At(index)
			if _, ok := item.(string); !ok {
				return invalid("%s.unmatchedInput[%d] must be a string", coverageContext, index)
			}
		}
	}
	rules, err := requireArray(coverage, "rules", coverageContext)
	if err != nil {
		return err
	}
	if err := checkArrayObjects(rules, coverageContext+".rules", func(rule *golt.Object, ruleContext string) error {
		if err := checkMembers(rule, ruleContext, []string{"step", "operation", "rule", "matches", "writes", "unresolved"}, []string{"origin"}); err != nil {
			return err
		}
		value, present := rule.Get("origin")
		if !present {
			return nil
		}
		origin, ok := value.(*golt.Object)
		if !ok {
			return invalid("%s.origin must be an object", ruleContext)
		}
		originContext := ruleContext + ".origin"
		if err := checkMembers(origin, originContext, []string{"kind"}, []string{"businessRules", "tables", "tableEntries"}); err != nil {
			return err
		}
		if tableEntriesValue, present := origin.Get("tableEntries"); present {
			tableEntries, ok := tableEntriesValue.(*golt.Array)
			if !ok {
				return invalid("%s: member %q must be an array", originContext, "tableEntries")
			}
			if err := checkArrayObjects(tableEntries, originContext+".tableEntries", func(ref *golt.Object, refContext string) error {
				return checkMembers(ref, refContext, []string{"table", "entry"}, nil)
			}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	if value, present := coverage.Get("tables"); present {
		tables, ok := value.(*golt.Array)
		if !ok {
			return invalid("%s: member %q must be an array", coverageContext, "tables")
		}
		if err := checkArrayObjects(tables, coverageContext+".tables", func(table *golt.Object, tableContext string) error {
			return checkMembers(table, tableContext, []string{"name", "totalEntries", "usedEntries", "coveredEntries", "uncoveredEntries"}, []string{"mode", "businessRules"})
		}); err != nil {
			return err
		}
	}
	return nil
}

func validateVerificationReport(object *golt.Object, context string, payloadIncluded bool) (*verify.Comparison, error) {
	if err := checkMembers(object, context,
		[]string{"schemaVersion", "gate", "beforeHash", "afterHash", "fixturesHash", "fixtures", "results"}, nil); err != nil {
		return nil, err
	}
	resultsArray, err := requireArray(object, "results", context)
	if err != nil {
		return nil, err
	}
	if err := validateVerificationResultsStructure(resultsArray, context, payloadIncluded); err != nil {
		return nil, err
	}
	var report verify.Comparison
	if err := decodeTyped(object, &report); err != nil {
		return nil, invalid("%s: decoding report: %v", context, err)
	}
	if report.SchemaVersion != verify.SchemaVersion {
		return nil, invalid("%s: unsupported report schemaVersion %d (want %d)", context, report.SchemaVersion, verify.SchemaVersion)
	}
	switch report.Gate {
	case verify.GateVerified, verify.GateMismatch, verify.GateUnverified:
	default:
		return nil, invalid("%s: gate must be %q, %q or %q", context, verify.GateVerified, verify.GateMismatch, verify.GateUnverified)
	}
	for _, field := range []struct {
		key   string
		value string
	}{
		{"beforeHash", report.BeforeHash},
		{"afterHash", report.AfterHash},
		{"fixturesHash", report.FixturesHash},
	} {
		if !isHash(field.value) {
			return nil, invalid("%s: %s must be a 64-character lowercase SHA-256 hex string", context, field.key)
		}
	}
	if report.Fixtures < 0 {
		return nil, invalid("%s: fixtures must not be negative", context)
	}
	if report.Fixtures != len(report.Results) || report.Fixtures != resultsArray.Len() {
		return nil, invalid("%s: fixtures %d does not match %d results", context, report.Fixtures, resultsArray.Len())
	}
	for index, result := range report.Results {
		if result.Name == "" {
			return nil, invalid("%s.results[%d]: name must not be empty", context, index)
		}
		if index > 0 && report.Results[index-1].Name >= result.Name {
			return nil, invalid("%s.results: results must be sorted by unique fixture name", context)
		}
		if err := validateVerificationResult(resultsArray, index, result, context, payloadIncluded); err != nil {
			return nil, err
		}
	}
	if expected := verify.GateFor(report.Results); report.Gate != expected {
		return nil, invalid("%s: gate %q does not match the fixture results (want %q)", context, report.Gate, expected)
	}
	return &report, nil
}

func validateVerificationResultsStructure(results *golt.Array, context string, payloadIncluded bool) error {
	return checkArrayObjects(results, context+".results", func(result *golt.Object, resultContext string) error {
		if err := checkMembers(result, resultContext, []string{"name", "status"}, []string{"output", "differences", "error", "errors", "trace"}); err != nil {
			return err
		}
		if err := validateVerificationSideErrors(result, resultContext); err != nil {
			return err
		}
		if value, present := result.Get("differences"); present {
			differences, ok := value.(*golt.Array)
			if !ok {
				return invalid("%s: member %q must be an array", resultContext, "differences")
			}
			if err := checkArrayObjects(differences, resultContext+".differences", func(difference *golt.Object, differenceContext string) error {
				return checkMembers(difference, differenceContext, nil, []string{"path", "kind", "before", "after"})
			}); err != nil {
				return err
			}
		}
		if value, present := result.Get("trace"); present && value != nil {
			if payloadIncluded {
				return validateVerificationTracePayload(value, resultContext+".trace")
			}
			return validateRedactedVerificationTrace(value, resultContext+".trace")
		}
		return nil
	})
}

func validateVerificationSideErrors(result *golt.Object, context string) error {
	if value, present := result.Get("error"); present && value != nil {
		sideError, ok := value.(*golt.Object)
		if !ok {
			return invalid("%s.error must be an object", context)
		}
		if err := checkMembers(sideError, context+".error", []string{"side", "phase", "message"}, nil); err != nil {
			return err
		}
	}
	if value, present := result.Get("errors"); present && value != nil {
		sideErrors, ok := value.(*golt.Array)
		if !ok {
			return invalid("%s.errors must be an array", context)
		}
		if err := checkArrayObjects(sideErrors, context+".errors", func(sideError *golt.Object, sideContext string) error {
			return checkMembers(sideError, sideContext, []string{"side", "phase", "message"}, nil)
		}); err != nil {
			return err
		}
	}
	return nil
}

func validateVerificationTracePayload(value any, context string) error {
	trace, ok := value.(*golt.Object)
	if !ok {
		return invalid("%s must be an object", context)
	}
	if err := checkMembers(trace, context, nil, []string{"before", "after"}); err != nil {
		return err
	}
	for _, side := range []string{"before", "after"} {
		sideValue, present := trace.Get(side)
		if !present {
			continue
		}
		summary, ok := sideValue.(*golt.Object)
		if !ok {
			return invalid("%s.%s must be an object", context, side)
		}
		sideContext := context + "." + side
		if err := checkMembers(summary, sideContext, []string{"steps", "writes", "unresolved", "changes"}, []string{"ruleWrites", "unresolvedWrites"}); err != nil {
			return err
		}
		if value, present := summary.Get("ruleWrites"); present {
			writes, ok := value.(*golt.Array)
			if !ok {
				return invalid("%s: member %q must be an array", sideContext, "ruleWrites")
			}
			if err := checkArrayObjects(writes, sideContext+".ruleWrites", func(write *golt.Object, writeContext string) error {
				return checkMembers(write, writeContext, []string{"step", "operation", "rule", "to"}, []string{"from"})
			}); err != nil {
				return err
			}
		}
		if value, present := summary.Get("unresolvedWrites"); present {
			unresolved, ok := value.(*golt.Array)
			if !ok {
				return invalid("%s: member %q must be an array", sideContext, "unresolvedWrites")
			}
			if err := checkArrayObjects(unresolved, sideContext+".unresolvedWrites", func(write *golt.Object, writeContext string) error {
				return checkMembers(write, writeContext, []string{"step", "operation", "rule", "from"}, nil)
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateVerificationResult(results *golt.Array, index int, result verify.Result, context string, payloadIncluded bool) error {
	item, _ := results.At(index)
	object, ok := item.(*golt.Object)
	if !ok {
		return invalid("%s.results[%d] must be an object", context, index)
	}
	resultContext := fmt.Sprintf("%s.results[%d]", context, index)
	_, hasOutput := object.Get("output")
	_, hasDifferences := object.Get("differences")
	_, hasError := object.Get("error")
	_, hasErrors := object.Get("errors")
	switch result.Status {
	case verify.StatusEqual:
		if payloadIncluded {
			if !hasOutput {
				return invalid("%s: an equal result requires output evidence", resultContext)
			}
		} else if hasOutput {
			return invalid("%s: an equal result must not carry output while payloadIncluded is false", resultContext)
		}
		if hasDifferences || hasError || hasErrors {
			return invalid("%s: an equal result must not carry differences or errors", resultContext)
		}
	case verify.StatusDifferent:
		if !hasDifferences || len(result.Differences) == 0 {
			return invalid("%s: a different result requires differences evidence", resultContext)
		}
		if hasOutput || hasError || hasErrors {
			return invalid("%s: a different result must not carry output or errors", resultContext)
		}
		for differenceIndex, difference := range result.Differences {
			if difference.Kind == "" {
				return invalid("%s.differences[%d] must carry kind", resultContext, differenceIndex)
			}
			if payloadIncluded {
				if difference.Path == "" {
					return invalid("%s.differences[%d] must carry path", resultContext, differenceIndex)
				}
			} else if difference.Path != "" {
				return invalid("%s.differences[%d]: path must be empty while payloadIncluded is false", resultContext, differenceIndex)
			}
		}
		if err := validateDifferenceMembers(object, resultContext, payloadIncluded); err != nil {
			return err
		}
	case verify.StatusError:
		if !hasError || result.Error == nil {
			return invalid("%s: an error result requires error evidence", resultContext)
		}
		if hasOutput || hasDifferences {
			return invalid("%s: an error result must not carry output or differences", resultContext)
		}
		if err := validateSideError(result.Error, resultContext+".error"); err != nil {
			return err
		}
		if hasErrors {
			if len(result.Errors) != 2 {
				return invalid("%s.errors must hold both side failures", resultContext)
			}
			for sideIndex := range result.Errors {
				if err := validateSideError(&result.Errors[sideIndex], fmt.Sprintf("%s.errors[%d]", resultContext, sideIndex)); err != nil {
					return err
				}
			}
			if result.Errors[0] != *result.Error {
				return invalid("%s.error must repeat the first failure in errors", resultContext)
			}
		}
	default:
		return invalid("%s: status must be %q, %q or %q", resultContext, verify.StatusEqual, verify.StatusDifferent, verify.StatusError)
	}
	return nil
}

func validateRedactedVerificationTrace(value any, context string) error {
	trace, ok := value.(*golt.Object)
	if !ok {
		return invalid("%s must be an object", context)
	}
	if err := checkMembers(trace, context, nil, []string{"before", "after"}); err != nil {
		return err
	}
	for _, side := range []string{"before", "after"} {
		sideValue, present := trace.Get(side)
		if !present {
			continue
		}
		summary, ok := sideValue.(*golt.Object)
		if !ok {
			return invalid("%s.%s must be an object", context, side)
		}
		sideContext := context + "." + side
		if err := checkMembers(summary, sideContext,
			[]string{"steps", "writes", "unresolved", "changes"}, nil); err != nil {
			return err
		}
	}
	return nil
}

func validateSideError(sideError *verify.SideError, context string) error {
	if sideError == nil {
		return invalid("%s must be an object", context)
	}
	switch sideError.Side {
	case verify.SideBefore, verify.SideAfter:
	default:
		return invalid("%s.side must be %q or %q", context, verify.SideBefore, verify.SideAfter)
	}
	switch sideError.Phase {
	case verify.PhaseDecode, verify.PhaseCompile, verify.PhaseTransform, verify.PhaseEncode:
	default:
		return invalid("%s.phase must be %q, %q, %q or %q", context, verify.PhaseDecode, verify.PhaseCompile, verify.PhaseTransform, verify.PhaseEncode)
	}
	if sideError.Message == "" {
		return invalid("%s.message must not be empty", context)
	}
	return nil
}

func validateDifferenceMembers(object *golt.Object, resultContext string, payloadIncluded bool) error {
	value, _ := object.Get("differences")
	differences, ok := value.(*golt.Array)
	if !ok {
		return invalid("%s: member %q must be an array", resultContext, "differences")
	}
	for differenceIndex := 0; differenceIndex < differences.Len(); differenceIndex++ {
		item, _ := differences.At(differenceIndex)
		difference, ok := item.(*golt.Object)
		if !ok {
			return invalid("%s.differences[%d] must be an object", resultContext, differenceIndex)
		}
		differenceContext := fmt.Sprintf("%s.differences[%d]", resultContext, differenceIndex)
		if err := checkMembers(difference, differenceContext, []string{"path", "kind"}, []string{"before", "after"}); err != nil {
			return err
		}
		if !payloadIncluded {
			for _, key := range []string{"before", "after"} {
				if _, present := difference.Get(key); present {
					return invalid("%s: %s must not be present while payloadIncluded is false", differenceContext, key)
				}
			}
		}
	}
	return nil
}

func validateOptimizeReport(object *golt.Object, context string, payloadIncluded bool) (any, bool, bool, error) {
	if err := checkMembers(object, context,
		[]string{"schemaVersion", "before", "after", "passes"}, []string{"candidate"}); err != nil {
		return nil, false, false, err
	}
	beforeObject, err := requireObject(object, "before", context)
	if err != nil {
		return nil, false, false, err
	}
	if err := validateStatsObject(beforeObject, context+".before"); err != nil {
		return nil, false, false, err
	}
	afterObject, err := requireObject(object, "after", context)
	if err != nil {
		return nil, false, false, err
	}
	if err := validateStatsObject(afterObject, context+".after"); err != nil {
		return nil, false, false, err
	}
	passesArray, err := requireArray(object, "passes", context)
	if err != nil {
		return nil, false, false, err
	}
	if err := checkArrayObjects(passesArray, context+".passes", func(pass *golt.Object, passContext string) error {
		return checkMembers(pass, passContext, []string{"name", "version", "status", "location"}, []string{"conditions", "rewrite", "reason"})
	}); err != nil {
		return nil, false, false, err
	}
	var proposal optimize.Proposal
	if err := decodeTyped(object, &proposal); err != nil {
		return nil, false, false, invalid("%s: decoding report: %v", context, err)
	}
	if proposal.SchemaVersion != optimize.SchemaVersion {
		return nil, false, false, invalid("%s: unsupported report schemaVersion %d (want %d)", context, proposal.SchemaVersion, optimize.SchemaVersion)
	}
	applied := false
	for _, pass := range proposal.Passes {
		if pass.Status == optimize.PassApplied {
			applied = true
			break
		}
	}
	candidate, hasCandidate := object.Get("candidate")
	if hasCandidate {
		if _, ok := candidate.(*golt.Array); !ok {
			return nil, false, false, invalid("%s: candidate must be a chainr spec array", context)
		}
	}
	if !payloadIncluded {
		if hasCandidate {
			return nil, false, false, invalid("%s: candidate must not be present while payloadIncluded is false", context)
		}
		for index, pass := range proposal.Passes {
			if pass.Reason != "" && pass.Reason != redactedOptimizePassReason {
				return nil, false, false, invalid("%s.passes[%d].reason must be %q or empty while payloadIncluded is false", context, index, redactedOptimizePassReason)
			}
			if pass.Location != "" {
				return nil, false, false, invalid("%s.passes[%d].location must be empty while payloadIncluded is false", context, index)
			}
		}
		return nil, false, applied, nil
	}
	if applied && !hasCandidate {
		return nil, false, false, invalid("%s: an applied pass requires candidate", context)
	}
	if !applied && hasCandidate {
		return nil, false, false, invalid("%s: candidate must not be present when no pass applied", context)
	}
	return candidate, hasCandidate, applied, nil
}

func validateStatsObject(object *golt.Object, context string) error {
	if err := checkMembers(object, context, []string{"steps", "compactBytes"}, []string{"sourceBytes"}); err != nil {
		return err
	}
	steps, err := requireInt(object, "steps", context)
	if err != nil {
		return err
	}
	if steps < 0 {
		return invalid("%s: steps must not be negative", context)
	}
	compactBytes, err := requireInt(object, "compactBytes", context)
	if err != nil {
		return err
	}
	if compactBytes < 0 {
		return invalid("%s: compactBytes must not be negative", context)
	}
	if _, present := object.Get("sourceBytes"); present {
		sourceBytes, err := requireInt(object, "sourceBytes", context)
		if err != nil {
			return err
		}
		if sourceBytes < 0 {
			return invalid("%s: sourceBytes must not be negative", context)
		}
	}
	return nil
}

func validateLiftReport(object *golt.Object, context string, payloadIncluded bool) (bool, any, bool, error) {
	if err := checkMembers(object, context,
		[]string{"schemaVersion", "liftable", "steps", "metadata"},
		[]string{"rejections", "candidate", "adoptionBlock"}); err != nil {
		return false, nil, false, err
	}
	stepsArray, err := requireArray(object, "steps", context)
	if err != nil {
		return false, nil, false, err
	}
	if err := validateLiftStepsStructure(stepsArray, context); err != nil {
		return false, nil, false, err
	}
	metadataObject, err := requireObject(object, "metadata", context)
	if err != nil {
		return false, nil, false, err
	}
	metadataContext := context + ".metadata"
	if err := checkMembers(metadataObject, metadataContext, []string{"recoverable", "unrecoverable"}, nil); err != nil {
		return false, nil, false, err
	}
	for _, key := range []string{"recoverable", "unrecoverable"} {
		if _, err := requireArray(metadataObject, key, metadataContext); err != nil {
			return false, nil, false, err
		}
	}
	var rejectionsArray *golt.Array
	rejectionsValue, rejectionsPresent := object.Get("rejections")
	if rejectionsPresent {
		var ok bool
		rejectionsArray, ok = rejectionsValue.(*golt.Array)
		if !ok {
			return false, nil, false, invalid("%s: member %q must be an array", context, "rejections")
		}
		if err := checkArrayObjects(rejectionsArray, context+".rejections", func(rejection *golt.Object, rejectionContext string) error {
			return checkMembers(rejection, rejectionContext, nil, []string{"step", "operation", "path", "code", "reason"})
		}); err != nil {
			return false, nil, false, err
		}
	}
	var proposal lift.Proposal
	if err := decodeTyped(object, &proposal); err != nil {
		return false, nil, false, invalid("%s: decoding report: %v", context, err)
	}
	if proposal.SchemaVersion != lift.SchemaVersion {
		return false, nil, false, invalid("%s: unsupported report schemaVersion %d (want %d)", context, proposal.SchemaVersion, lift.SchemaVersion)
	}
	liftable, err := requireBool(object, "liftable", context)
	if err != nil {
		return false, nil, false, err
	}
	candidate, candidatePresent := object.Get("candidate")
	if candidatePresent {
		if _, ok := candidate.(*golt.Object); !ok {
			return false, nil, false, invalid("%s: candidate must be a mapping table object", context)
		}
	}
	if rejectionsPresent && rejectionsArray.Len() == 0 {
		return false, nil, false, invalid("%s: rejections must not be empty when present", context)
	}
	if blockValue, blockPresent := object.Get("adoptionBlock"); blockPresent {
		blockObject, ok := blockValue.(*golt.Object)
		if !ok {
			return false, nil, false, invalid("%s.adoptionBlock must be an object", context)
		}
		blockContext := context + ".adoptionBlock"
		if err := checkMembers(blockObject, blockContext, []string{"code", "reason"}, nil); err != nil {
			return false, nil, false, err
		}
		if _, err := requireText(blockObject, "code", blockContext); err != nil {
			return false, nil, false, err
		}
		if _, err := requireText(blockObject, "reason", blockContext); err != nil {
			return false, nil, false, err
		}
	}
	if liftable {
		if candidatePresent && !payloadIncluded {
			return false, nil, false, invalid("%s: candidate must not be present while payloadIncluded is false", context)
		}
		if !candidatePresent && payloadIncluded {
			return false, nil, false, invalid("%s: a liftable proposal requires candidate", context)
		}
		if rejectionsPresent {
			return false, nil, false, invalid("%s: rejections must not be present when liftable is true", context)
		}
	} else {
		if candidatePresent {
			if !payloadIncluded {
				return false, nil, false, invalid("%s: candidate must not be present while payloadIncluded is false", context)
			}
			return false, nil, false, invalid("%s: candidate must not be present when liftable is false", context)
		}
		if !rejectionsPresent {
			return false, nil, false, invalid("%s: a non-liftable proposal requires rejections evidence", context)
		}
		if _, blockPresent := object.Get("adoptionBlock"); blockPresent {
			return false, nil, false, invalid("%s: adoptionBlock requires a candidate", context)
		}
	}
	if rejectionsPresent {
		if err := checkLiftRejections(rejectionsArray, context+".rejections"); err != nil {
			return false, nil, false, err
		}
	}
	if !payloadIncluded {
		if err := validateRedactedLiftRejections(proposal.Rejections, context+".rejections"); err != nil {
			return false, nil, false, err
		}
		for index, step := range proposal.Steps {
			if err := validateRedactedLiftRejections(step.Rejections, fmt.Sprintf("%s.steps[%d].rejections", context, index)); err != nil {
				return false, nil, false, err
			}
		}
		return liftable, nil, false, nil
	}
	return liftable, candidate, candidatePresent, nil
}

func validateLiftStepsStructure(steps *golt.Array, context string) error {
	return checkArrayObjects(steps, context+".steps", func(step *golt.Object, stepContext string) error {
		if err := checkMembers(step, stepContext, []string{"step", "operation", "status", "rules", "mappedRules"}, []string{"rejections"}); err != nil {
			return err
		}
		value, present := step.Get("rejections")
		if !present {
			return nil
		}
		rejections, ok := value.(*golt.Array)
		if !ok {
			return invalid("%s: member %q must be an array", stepContext, "rejections")
		}
		return checkLiftRejections(rejections, stepContext+".rejections")
	})
}

func checkLiftRejections(rejections *golt.Array, context string) error {
	return checkArrayObjects(rejections, context, func(rejection *golt.Object, rejectionContext string) error {
		return checkMembers(rejection, rejectionContext, []string{"step", "operation", "path", "code", "reason"}, nil)
	})
}

func validateRedactedLiftRejections(rejections []lift.Rejection, context string) error {
	for index, rejection := range rejections {
		expected := redactedLiftRejectionReason(rejection.Code)
		if rejection.Reason != expected {
			return invalid("%s[%d].reason must be %q while payloadIncluded is false", context, index, expected)
		}
		if rejection.Path != "" {
			return invalid("%s[%d].path must be empty while payloadIncluded is false", context, index)
		}
	}
	return nil
}

func parseDocument(object *golt.Object, context string, namesIncluded, payloadsIncluded bool) (checkedDocument, error) {
	required := []string{"kind", "hash"}
	if namesIncluded {
		required = append(required, "name")
	}
	if payloadsIncluded {
		required = append(required, "payload")
	}
	if err := checkMembers(object, context, required, nil); err != nil {
		return checkedDocument{}, err
	}
	kind, err := requireString(object, "kind", context)
	if err != nil {
		return checkedDocument{}, err
	}
	if kind != KindSpec && kind != KindTable {
		return checkedDocument{}, invalid("%s: kind must be %q or %q", context, KindSpec, KindTable)
	}
	hash, err := requireString(object, "hash", context)
	if err != nil {
		return checkedDocument{}, err
	}
	if !isHash(hash) {
		return checkedDocument{}, invalid("%s: hash must be a 64-character lowercase SHA-256 hex string", context)
	}
	name := ""
	if namesIncluded {
		parsedName, err := requireString(object, "name", context)
		if err != nil {
			return checkedDocument{}, err
		}
		if !isBaseName(parsedName) {
			return checkedDocument{}, invalid("%s: name must be a base file name", context)
		}
		name = parsedName
	}
	if payloadsIncluded {
		payload, _ := object.Get("payload")
		switch kind {
		case KindSpec:
			if _, ok := payload.(*golt.Array); !ok {
				return checkedDocument{}, invalid("%s: payload must be a chainr spec array", context)
			}
		case KindTable:
			if _, ok := payload.(*golt.Object); !ok {
				return checkedDocument{}, invalid("%s: payload must be a mapping table object", context)
			}
		}
		computed, err := golt.CanonicalHash(payload)
		if err != nil {
			return checkedDocument{}, invalid("%s: hashing payload: %v", context, err)
		}
		if hash != computed {
			return checkedDocument{}, invalid("%s: hash does not match the payload content hash (recorded %s, computed %s)", context, hash, computed)
		}
	}
	return checkedDocument{Kind: kind, Hash: hash, Name: name}, nil
}

func parseFixtures(object *golt.Object, namesIncluded, payloadsIncluded bool) (*checkedFixtures, error) {
	if err := checkMembers(object, "fixtures", []string{"count", "hash", "items"}, nil); err != nil {
		return nil, err
	}
	count, err := requireInt(object, "count", "fixtures")
	if err != nil {
		return nil, err
	}
	if count < 1 {
		return nil, invalid("fixtures: count must be at least 1")
	}
	hash, err := requireString(object, "hash", "fixtures")
	if err != nil {
		return nil, err
	}
	if !isHash(hash) {
		return nil, invalid("fixtures: hash must be a 64-character lowercase SHA-256 hex string")
	}
	itemsArray, err := requireArray(object, "items", "fixtures")
	if err != nil {
		return nil, err
	}
	if itemsArray.Len() != count {
		return nil, invalid("fixtures: count %d does not match %d items", count, itemsArray.Len())
	}
	width := 3
	if digits := len(strconv.Itoa(count)); digits > width {
		width = digits
	}
	seenNames := make(map[string]bool, count)
	effectiveNames := make([]string, 0, count)
	var effective []verify.Fixture
	if payloadsIncluded {
		effective = make([]verify.Fixture, 0, count)
	}
	for index := 0; index < count; index++ {
		entryValue, _ := itemsArray.At(index)
		entryObject, ok := entryValue.(*golt.Object)
		if !ok {
			return nil, invalid("fixtures.items[%d] must be an object", index)
		}
		itemContext := fmt.Sprintf("fixtures.items[%d]", index)
		required := []string{"id"}
		if namesIncluded {
			required = append(required, "name")
		}
		if payloadsIncluded {
			required = append(required, "input")
		}
		if err := checkMembers(entryObject, itemContext, required, nil); err != nil {
			return nil, err
		}
		id, err := requireString(entryObject, "id", itemContext)
		if err != nil {
			return nil, err
		}
		expectedID := fmt.Sprintf("fixture-%0*d", width, index+1)
		if id != expectedID {
			return nil, invalid("%s: id must be %q", itemContext, expectedID)
		}
		name := id
		if namesIncluded {
			original, err := requireString(entryObject, "name", itemContext)
			if err != nil {
				return nil, err
			}
			if original == "" {
				return nil, invalid("%s: name must not be empty", itemContext)
			}
			if seenNames[original] {
				return nil, invalid("%s: duplicate fixture name %q", itemContext, original)
			}
			seenNames[original] = true
			name = original
		}
		if index > 0 && effectiveNames[index-1] >= name {
			return nil, invalid("%s: fixtures must be sorted by effective name", itemContext)
		}
		effectiveNames = append(effectiveNames, name)
		if payloadsIncluded {
			input, _ := entryObject.Get("input")
			effective = append(effective, verify.Fixture{Name: name, Input: input})
		}
	}
	if payloadsIncluded {
		computed, err := verify.HashFixtures(effective)
		if err != nil {
			return nil, invalid("fixtures: hashing fixtures: %v", err)
		}
		if hash != computed {
			return nil, invalid("fixtures: hash does not match the fixture contents (recorded %s, computed %s)", hash, computed)
		}
	}
	return &checkedFixtures{Count: count, Hash: hash, EffectiveNames: effectiveNames}, nil
}

func validateCoverage(object *golt.Object, traceReport *golt.Trace, comparisonReport *verify.Comparison) error {
	if err := checkMembers(object, "coverage", []string{"trace", "verification"}, nil); err != nil {
		return err
	}
	traceObject, err := requireObject(object, "trace", "coverage")
	if err != nil {
		return err
	}
	traceOptions := []string{"scope", "unmatchedInput", "unmatchedPaths", "unusedRules", "unresolvedRules", "tables"}
	if err := checkMembers(traceObject, "coverage.trace", []string{"status"}, traceOptions); err != nil {
		return err
	}
	traceStatus, err := requireString(traceObject, "status", "coverage.trace")
	if err != nil {
		return err
	}
	switch traceStatus {
	case StatusRun:
		if traceReport == nil {
			return invalid("coverage.trace: status is run but reports.trace is notRun")
		}
		if err := validateTraceCoverageStructure(traceObject, "coverage.trace"); err != nil {
			return err
		}
		var coverage TraceCoverage
		if err := decodeTyped(traceObject, &coverage); err != nil {
			return invalid("coverage.trace: decoding coverage: %v", err)
		}
		if expected := traceCoverageOf(traceReport); !reflect.DeepEqual(coverage, expected) {
			return invalid("coverage.trace does not match the embedded trace report")
		}
	case StatusNotRun:
		if traceReport != nil {
			return invalid("coverage.trace: status is notRun but reports.trace is run")
		}
		if err := checkMembers(traceObject, "coverage.trace", []string{"status"}, nil); err != nil {
			return err
		}
	default:
		return invalid("coverage.trace: status must be %q or %q", StatusRun, StatusNotRun)
	}

	verificationObject, err := requireObject(object, "verification", "coverage")
	if err != nil {
		return err
	}
	verificationOptions := []string{"gate", "fixtures"}
	if err := checkMembers(verificationObject, "coverage.verification", []string{"status"}, verificationOptions); err != nil {
		return err
	}
	verificationStatus, err := requireString(verificationObject, "status", "coverage.verification")
	if err != nil {
		return err
	}
	switch verificationStatus {
	case StatusRun:
		if comparisonReport == nil {
			return invalid("coverage.verification: status is run but reports.verification is notRun")
		}
		var coverage VerificationCoverage
		if err := decodeTyped(verificationObject, &coverage); err != nil {
			return invalid("coverage.verification: decoding coverage: %v", err)
		}
		if expected := verificationCoverageOf(comparisonReport); !reflect.DeepEqual(coverage, expected) {
			return invalid("coverage.verification does not match the embedded verification report")
		}
	case StatusNotRun:
		if comparisonReport != nil {
			return invalid("coverage.verification: status is notRun but reports.verification is run")
		}
		if err := checkMembers(verificationObject, "coverage.verification", []string{"status"}, nil); err != nil {
			return err
		}
	default:
		return invalid("coverage.verification: status must be %q or %q", StatusRun, StatusNotRun)
	}
	return nil
}

func validateTraceCoverageStructure(object *golt.Object, context string) error {
	if value, present := object.Get("unmatchedPaths"); present {
		paths, ok := value.(*golt.Array)
		if !ok {
			return invalid("%s: member %q must be an array", context, "unmatchedPaths")
		}
		for index := 0; index < paths.Len(); index++ {
			item, _ := paths.At(index)
			if _, ok := item.(string); !ok {
				return invalid("%s.unmatchedPaths[%d] must be a string", context, index)
			}
		}
	}
	for _, key := range []string{"unusedRules", "unresolvedRules"} {
		value, present := object.Get(key)
		if !present {
			continue
		}
		rules, ok := value.(*golt.Array)
		if !ok {
			return invalid("%s: member %q must be an array", context, key)
		}
		if err := checkArrayObjects(rules, context+"."+key, func(rule *golt.Object, ruleContext string) error {
			return checkMembers(rule, ruleContext, []string{"step", "operation"}, []string{"rule"})
		}); err != nil {
			return err
		}
	}
	if value, present := object.Get("tables"); present {
		tables, ok := value.(*golt.Array)
		if !ok {
			return invalid("%s: member %q must be an array", context, "tables")
		}
		if err := checkArrayObjects(tables, context+".tables", func(table *golt.Object, tableContext string) error {
			if err := checkMembers(table, tableContext, []string{"totalEntries", "usedEntries"}, []string{"name", "uncoveredEntries"}); err != nil {
				return err
			}
			value, present := table.Get("uncoveredEntries")
			if !present {
				return nil
			}
			entries, ok := value.(*golt.Array)
			if !ok {
				return invalid("%s: member %q must be an array", tableContext, "uncoveredEntries")
			}
			for index := 0; index < entries.Len(); index++ {
				item, _ := entries.At(index)
				if _, ok := item.(string); !ok {
					return invalid("%s.uncoveredEntries[%d] must be a string", tableContext, index)
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

func checkArrayObjects(array *golt.Array, context string, validate func(*golt.Object, string) error) error {
	for index := 0; index < array.Len(); index++ {
		item, _ := array.At(index)
		object, ok := item.(*golt.Object)
		if !ok {
			return invalid("%s[%d] must be an object", context, index)
		}
		if err := validate(object, fmt.Sprintf("%s[%d]", context, index)); err != nil {
			return err
		}
	}
	return nil
}

func checkMembers(object *golt.Object, context string, required, optional []string) error {
	allowed := make(map[string]bool, len(required)+len(optional))
	for _, key := range required {
		allowed[key] = true
	}
	for _, key := range optional {
		allowed[key] = true
	}
	for _, key := range object.Keys() {
		if !allowed[key] {
			return invalid("%s: unexpected member %q", context, key)
		}
	}
	for _, key := range required {
		if _, present := object.Get(key); !present {
			return invalid("%s: missing member %q", context, key)
		}
	}
	return nil
}

func requireString(object *golt.Object, key, context string) (string, error) {
	value, present := object.Get(key)
	if !present {
		return "", invalid("%s: missing member %q", context, key)
	}
	text, ok := value.(string)
	if !ok {
		return "", invalid("%s: member %q must be a string", context, key)
	}
	return text, nil
}

func requireText(object *golt.Object, key, context string) (string, error) {
	text, err := requireString(object, key, context)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(text) == "" {
		return "", invalid("%s: member %q must not be empty", context, key)
	}
	return text, nil
}

func requireBool(object *golt.Object, key, context string) (bool, error) {
	value, present := object.Get(key)
	if !present {
		return false, invalid("%s: missing member %q", context, key)
	}
	flag, ok := value.(bool)
	if !ok {
		return false, invalid("%s: member %q must be a boolean", context, key)
	}
	return flag, nil
}

func requireInt(object *golt.Object, key, context string) (int, error) {
	value, present := object.Get(key)
	if !present {
		return 0, invalid("%s: missing member %q", context, key)
	}
	number, ok := value.(json.Number)
	if !ok {
		return 0, invalid("%s: member %q must be an integer", context, key)
	}
	parsed, err := strconv.Atoi(string(number))
	if err != nil {
		return 0, invalid("%s: member %q must be an integer", context, key)
	}
	return parsed, nil
}

func requireObject(object *golt.Object, key, context string) (*golt.Object, error) {
	value, present := object.Get(key)
	if !present {
		return nil, invalid("%s: missing member %q", context, key)
	}
	nested, ok := value.(*golt.Object)
	if !ok || nested == nil {
		return nil, invalid("%s: member %q must be an object", context, key)
	}
	return nested, nil
}

func requireArray(object *golt.Object, key, context string) (*golt.Array, error) {
	value, present := object.Get(key)
	if !present {
		return nil, invalid("%s: missing member %q", context, key)
	}
	nested, ok := value.(*golt.Array)
	if !ok || nested == nil {
		return nil, invalid("%s: member %q must be an array", context, key)
	}
	return nested, nil
}

func decodeTyped(object *golt.Object, target any) error {
	raw, err := json.Marshal(object)
	if err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	decoder.UseNumber()
	return decoder.Decode(target)
}

func isHash(value string) bool {
	if len(value) != 64 {
		return false
	}
	for index := 0; index < len(value); index++ {
		c := value[index]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func isBaseName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, `/\`)
}

func invalid(format string, args ...any) error {
	return &mapping.Error{
		Code:    errorreport.CodeInvalidBundle,
		Message: "review: invalid bundle: " + fmt.Sprintf(format, args...),
	}
}
