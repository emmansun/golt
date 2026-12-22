// Command goltlint checks chainr specs, mapping tables and JSON documents for
// spec hygiene problems: unknown operations or modifier functions, undefined
// lookup tables, nested chainr steps, duplicate ruleSetId and version pairs,
// escaped JSON strings holding specs, duplicate subtrees and the largest
// subtree contributors.
//
// The JSON report goes to stdout unless -out names a file. A short summary goes
// to stderr, so the report can be piped somewhere without it in the way.
// Findings may carry replace suggestions in the report; the command never edits
// an input file.
//
// Exit status is 0 when the report has no error finding and no non-intentional
// duplicate, 1 when it does or an input is not valid JSON, and 2 when the
// arguments are wrong or a file cannot be read or written. Warnings, such as a
// string holding escaped JSON, and duplicate groups marked intentional do not
// fail the run.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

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

	specs := make([]lint.Spec, 0, len(specPaths))
	for _, path := range specPaths {
		value, code := readJSON(path, stderr)
		if code != 0 {
			return code
		}
		specs = append(specs, lint.Spec{Name: path, Value: value})
	}
	tables := make([]lint.Table, 0, len(tablePaths))
	for _, path := range tablePaths {
		value, code := readJSON(path, stderr)
		if code != 0 {
			return code
		}
		tables = append(tables, lint.Table{Name: path, Value: value})
	}
	documents := make([]lint.Document, 0, len(jsonPaths))
	for _, path := range jsonPaths {
		value, code := readJSON(path, stderr)
		if code != 0 {
			return code
		}
		documents = append(documents, lint.Document{Name: path, Value: value})
	}

	report := lint.Check(specs, tables, documents, lint.Options{
		MinDuplicateBytes: *minDuplicateBytes,
		Intentional:       intentional,
	})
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

func readJSON(path string, stderr io.Writer) (any, int) {
	raw, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(stderr, "goltlint:", err)
		return nil, 2
	}
	value, err := golt.Decode(raw)
	if err != nil {
		fmt.Fprintln(stderr, "goltlint:", err)
		return nil, 1
	}
	return value, 0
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
