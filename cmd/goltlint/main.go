// Command goltlint checks chainr specs, mapping tables and JSON documents for
// spec hygiene problems: unknown operations or modifier functions, undefined
// lookup tables, nested chainr steps, duplicate ruleSetId and version pairs,
// escaped JSON strings holding specs, duplicate subtrees and the largest
// subtree contributors.
//
// The JSON report goes to stdout unless -out names a file. A short summary goes
// to stderr, so the report can be piped somewhere without it in the way.
// Findings may carry replace suggestions in the report; without -apply the
// command never edits an input file.
//
// With -apply the command takes exactly one input, applies the suggestions to
// the original JSON text without re-encoding it, writes the ApplyReport JSON
// to stdout, and writes the edited text to -out (which may not be the input
// path: the input file is never rewritten in place). It then lints the edited
// text again.
//
// Exit status is 0 when the report has no error finding and no non-intentional
// duplicate, 1 when it does or an input is not valid JSON, and 2 when the
// arguments are wrong or a file cannot be read or written. Warnings, such as a
// string holding escaped JSON, and duplicate groups marked intentional do not
// fail the run. With -apply, exit status 0 means every suggestion was applied
// and the edited text has no error finding; 1 means something was skipped or
// an error finding remains.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	// The command ships as one binary; embed the tz database so IANA region
	// zones resolve on machines without system zoneinfo.
	_ "time/tzdata"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/buildinfo"
	"github.com/emmansun/golt/lint"
)

type stringList []string

func (list *stringList) String() string {
	return strings.Join(*list, ",")
}

func (list *stringList) Set(value string) error {
	*list = append(*list, value)
	return nil
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if buildinfo.Requested(args, "spec", "table", "json", "intentional", "out", "min-duplicate-bytes") {
		fmt.Fprintf(stdout, "goltlint %s\n", buildinfo.String())
		return 0
	}
	flags := flag.NewFlagSet("goltlint", flag.ContinueOnError)
	flags.SetOutput(stderr)
	var specPaths, tablePaths, jsonPaths, intentional stringList
	flags.Var(&specPaths, "spec", "a chainr spec file to check (repeatable)")
	flags.Var(&tablePaths, "table", "a mapping table file to check (repeatable)")
	flags.Var(&jsonPaths, "json", "a JSON document to scan (repeatable)")
	flags.Var(&intentional, "intentional", "a duplicate hash to treat as intentional (repeatable)")
	outPath := flags.String("out", "", "write the JSON report to this file instead of stdout")
	minDuplicateBytes := flags.Int("min-duplicate-bytes", 0, "ignore duplicate subtrees smaller than this many canonical bytes")
	apply := flags.Bool("apply", false, "apply the suggestions to the one input on the original JSON text instead of reporting them")
	version := flags.Bool("version", false, "print the version and exit")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *version {
		fmt.Fprintf(stdout, "goltlint %s\n", buildinfo.String())
		return 0
	}
	if len(specPaths) == 0 && len(tablePaths) == 0 && len(jsonPaths) == 0 {
		fmt.Fprintln(stderr, "goltlint: give at least one of -spec, -table and -json")
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintf(stderr, "goltlint: unexpected argument %q\n", flags.Arg(0))
		return 2
	}
	if *apply && len(specPaths)+len(tablePaths)+len(jsonPaths) != 1 {
		fmt.Fprintln(stderr, "goltlint: -apply takes exactly one of -spec, -table and -json")
		return 2
	}

	specs := make([]lint.Spec, 0, len(specPaths))
	for _, path := range specPaths {
		raw, value, code := readJSON(path, stderr)
		if code != 0 {
			return code
		}
		specs = append(specs, lint.Spec{Name: path, Value: value, Text: raw})
	}
	tables := make([]lint.Table, 0, len(tablePaths))
	for _, path := range tablePaths {
		raw, value, code := readJSON(path, stderr)
		if code != 0 {
			return code
		}
		tables = append(tables, lint.Table{Name: path, Value: value, Text: raw})
	}
	documents := make([]lint.Document, 0, len(jsonPaths))
	for _, path := range jsonPaths {
		raw, value, code := readJSON(path, stderr)
		if code != 0 {
			return code
		}
		documents = append(documents, lint.Document{Name: path, Value: value, Text: raw})
	}

	options := lint.Options{
		MinDuplicateBytes: *minDuplicateBytes,
		Intentional:       intentional,
	}
	if *apply {
		inputPath := ""
		switch {
		case len(specPaths) == 1:
			inputPath = specPaths[0]
		case len(tablePaths) == 1:
			inputPath = tablePaths[0]
		default:
			inputPath = jsonPaths[0]
		}
		return runApply(inputPath, *outPath, inputKind(specPaths, tablePaths, jsonPaths), specs, tables, documents, options, stdout, stderr)
	}
	report := lint.Check(specs, tables, documents, options)
	if err := writeReport(*outPath, report, stdout); err != nil {
		fmt.Fprintln(stderr, "goltlint:", err)
		return 2
	}
	summarize(stderr, report)
	if report.HasErrors() {
		return 1
	}
	return 0
}

func readJSON(path string, stderr io.Writer) ([]byte, any, int) {
	raw, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(stderr, "goltlint:", err)
		return nil, nil, 2
	}
	value, err := golt.Decode(raw)
	if err != nil {
		fmt.Fprintln(stderr, "goltlint:", err)
		return nil, nil, 1
	}
	return raw, value, 0
}

func inputKind(specPaths, tablePaths, jsonPaths []string) string {
	switch {
	case len(specPaths) == 1:
		return "spec"
	case len(tablePaths) == 1:
		return "table"
	default:
		return "json"
	}
}

// runApply applies the lint suggestions to the one input on its original text,
// writes the ApplyReport JSON to stdout, optionally writes the edited text to
// outPath and lints the edited text again. It never writes to inputPath.
func runApply(inputPath, outPath, kind string, specs []lint.Spec, tables []lint.Table, documents []lint.Document, options lint.Options, stdout, stderr io.Writer) int {
	if outPath != "" {
		same, err := samePath(inputPath, outPath)
		if err != nil {
			fmt.Fprintln(stderr, "goltlint:", err)
			return 2
		}
		if same {
			fmt.Fprintln(stderr, "goltlint: -out must not name the input path; -apply never edits a file in place")
			return 2
		}
	}
	var raw []byte
	switch kind {
	case "spec":
		raw = specs[0].Text
	case "table":
		raw = tables[0].Text
	default:
		raw = documents[0].Text
	}
	report := lint.Check(specs, tables, documents, options)
	edited, result, err := lint.Apply(raw, report, lint.ApplyOptions{})
	if err != nil {
		fmt.Fprintln(stderr, "goltlint:", err)
		return 2
	}
	if err := encode(stdout, result); err != nil {
		fmt.Fprintln(stderr, "goltlint:", err)
		return 2
	}
	if outPath != "" {
		if err := os.WriteFile(outPath, edited, 0o644); err != nil {
			fmt.Fprintln(stderr, "goltlint:", err)
			return 2
		}
	}
	after, err := recheckEdited(inputPath, kind, edited, options)
	if err != nil {
		fmt.Fprintln(stderr, "goltlint: edited text does not decode:", err)
		return 1
	}
	fmt.Fprintf(stderr, "applied: %d, skipped: %d\n", len(result.Applied), len(result.Skipped))
	for _, skipped := range result.Skipped {
		fmt.Fprintf(stderr, "  skipped %s: %s\n", skipped.Path, skipped.Reason)
	}
	errorsCount, warnings := countFindings(after)
	fmt.Fprintf(stderr, "findings after apply: %d error(s), %d warning(s)\n", errorsCount, warnings)
	if len(result.Skipped) > 0 || errorsCount > 0 {
		return 1
	}
	return 0
}

func recheckEdited(name, kind string, edited []byte, options lint.Options) (lint.Report, error) {
	value, err := golt.Decode(edited)
	if err != nil {
		return lint.Report{}, err
	}
	switch kind {
	case "spec":
		return lint.CheckSpec(lint.Spec{Name: name, Value: value, Text: edited}, options), nil
	case "table":
		return lint.CheckTable(lint.Table{Name: name, Value: value, Text: edited}, options), nil
	default:
		return lint.CheckDocument(lint.Document{Name: name, Value: value, Text: edited}, options), nil
	}
}

// samePath reports whether outPath names the same file as inputPath, either
// because both resolve to the same file or because their absolute paths agree
// when outPath does not exist yet.
func samePath(inputPath, outPath string) (bool, error) {
	inputInfo, err := os.Stat(inputPath)
	if err != nil {
		return false, err
	}
	outputInfo, err := os.Stat(outPath)
	if err == nil {
		return os.SameFile(inputInfo, outputInfo), nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	inputAbs, err := filepath.Abs(inputPath)
	if err != nil {
		return false, err
	}
	outputAbs, err := filepath.Abs(outPath)
	if err != nil {
		return false, err
	}
	return filepath.Clean(inputAbs) == filepath.Clean(outputAbs), nil
}

func countFindings(report lint.Report) (errorsCount, warnings int) {
	for _, finding := range report.Findings {
		switch finding.Severity {
		case lint.SeverityError:
			errorsCount++
		case lint.SeverityWarning:
			warnings++
		}
	}
	return errorsCount, warnings
}

func writeReport(path string, report lint.Report, stdout io.Writer) error {
	if path == "" {
		return encode(stdout, report)
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := encode(f, report); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func encode(w io.Writer, value any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(value)
}

func summarize(w io.Writer, report lint.Report) {
	errorsCount, warnings := 0, 0
	for _, finding := range report.Findings {
		switch finding.Severity {
		case lint.SeverityError:
			errorsCount++
		case lint.SeverityWarning:
			warnings++
		}
	}
	intentionalCount := 0
	for _, duplicate := range report.Duplicates {
		if duplicate.Intentional {
			intentionalCount++
		}
	}
	fmt.Fprintf(w, "findings: %d error(s), %d warning(s)\n", errorsCount, warnings)
	fmt.Fprintf(w, "duplicates: %d (%d intentional)\n", len(report.Duplicates), intentionalCount)
	if len(report.Largest) > 0 {
		fmt.Fprintln(w, "largest:")
		for _, entry := range report.Largest {
			fmt.Fprintf(w, "  %d %s\n", entry.Bytes, lint.Location{Source: entry.Source, Path: entry.Path}.String())
		}
	}
}
