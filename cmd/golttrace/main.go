// Command golttrace runs a chainr spec, or a mapping table, over one document
// and reports what each step did and which rules and input leaves the run
// exercised.
//
// With -path the command reports the events of the run that touched one
// document path, or a parent or child of it, in step order. With -spec and
// -witness it reports minimal inputs for the rules of the first step that no
// fixture covers; later steps and paths the generator does not model are listed
// as unmeasured rather than unreachable.
//
// The JSON report goes to stdout unless -out names a file. A human summary goes
// to stderr, so the report can be piped somewhere without it in the way. With
// -text the report is written as compact text instead of JSON. With
// -error-format json a failure is written to stderr as one JSON object
// carrying a stable code and, for a mapping table, the location of the problem.
//
// A path report describes the traced run only and is not a complete lineage of
// the final value. A witness covers its rule in the traced run that verified
// it; it says nothing about the targets listed as unmeasured or as gaps.
//
// Exit status is 0 when the run completed, 1 when the spec or table was
// rejected, the input or a fixture cannot be decoded, a fixture is invalid or
// the transform fails, and 2 when the arguments are wrong or a file cannot be
// read or written. With -strict the status is also 1 when the report lists
// unmatched input leaves or unused rules, which makes a full-coverage fixture a
// gate.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/buildinfo"
	"github.com/emmansun/golt/internal/errorreport"
	"github.com/emmansun/golt/internal/fixtureio"
	"github.com/emmansun/golt/mapping"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if buildinfo.Requested(args, "spec", "table", "input", "out", "error-format", "path", "fixtures") {
		fmt.Fprintf(stdout, "golttrace %s\n", buildinfo.String())
		return 0
	}
	flags := flag.NewFlagSet("golttrace", flag.ContinueOnError)
	var usage bytes.Buffer
	flags.SetOutput(&usage)
	errorFormat := errorreport.Prescan(args)
	fail := func(code string, err error, status int) int {
		errorreport.Write(stderr, "golttrace", errorFormat, code, err)
		return status
	}
	specPath := flags.String("spec", "", "the chainr spec to trace")
	tablePath := flags.String("table", "", "the mapping table to compile and trace")
	inputPath := flags.String("input", "", "the document to transform (required)")
	outPath := flags.String("out", "", "write the report to this file instead of stdout")
	strict := flags.Bool("strict", false, "exit 1 when the trace has unmatched input or unused rules")
	path := flags.String("path", "", "report the events that touched one document path")
	witness := flags.Bool("witness", false, "report minimal inputs for the rules no fixture covers (-spec only)")
	fixturesPath := flags.String("fixtures", "", "fixture file or directory of fixture documents for -witness")
	text := flags.Bool("text", false, "write the report as text instead of JSON")
	errorFormatFlag := flags.String("error-format", errorreport.FormatText, "write errors as text or as a JSON object: text or json")
	version := flags.Bool("version", false, "print the version and exit")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			stderr.Write(usage.Bytes())
			return 0
		}
		if errorFormat == errorreport.FormatJSON {
			return fail(errorreport.CodeUsage, fmt.Errorf("%v", err), 2)
		}
		stderr.Write(usage.Bytes())
		return 2
	}
	if !errorreport.ValidFormat(*errorFormatFlag) {
		return fail(errorreport.CodeUsage, errors.New("-error-format must be text or json"), 2)
	}
	errorFormat = *errorFormatFlag
	if *version {
		fmt.Fprintf(stdout, "golttrace %s\n", buildinfo.String())
		return 0
	}
	if *witness {
		if *tablePath != "" {
			return fail(errorreport.CodeUsage, errors.New("-witness only works with -spec, not -table"), 2)
		}
		if *specPath == "" {
			return fail(errorreport.CodeUsage, errors.New("-witness requires -spec"), 2)
		}
		if *path != "" {
			return fail(errorreport.CodeUsage, errors.New("-witness cannot be combined with -path"), 2)
		}
		if *inputPath != "" {
			return fail(errorreport.CodeUsage, errors.New("-witness does not take -input"), 2)
		}
		if *strict {
			return fail(errorreport.CodeUsage, errors.New("-witness cannot be combined with -strict"), 2)
		}
		if flags.NArg() != 0 {
			return fail(errorreport.CodeUsage, fmt.Errorf("unexpected argument %q", flags.Arg(0)), 2)
		}
		return runWitness(*specPath, *fixturesPath, *outPath, *text, fail, stdout, stderr)
	}
	if *fixturesPath != "" {
		return fail(errorreport.CodeUsage, errors.New("-fixtures requires -witness"), 2)
	}
	if *text && *path == "" {
		return fail(errorreport.CodeUsage, errors.New("-text requires -path or -witness"), 2)
	}
	if (*specPath == "") == (*tablePath == "") {
		return fail(errorreport.CodeUsage, errors.New("give exactly one of -spec and -table"), 2)
	}
	if *inputPath == "" {
		return fail(errorreport.CodeUsage, errors.New("-input is required"), 2)
	}
	if flags.NArg() != 0 {
		return fail(errorreport.CodeUsage, fmt.Errorf("unexpected argument %q", flags.Arg(0)), 2)
	}

	chain, code := compile(*specPath, *tablePath, fail)
	if code != 0 {
		return code
	}
	rawInput, err := os.ReadFile(*inputPath)
	if err != nil {
		return fail(errorreport.CodeIO, err, 2)
	}
	input, err := golt.Decode(rawInput)
	if err != nil {
		return fail(errorreport.CodeDecode, err, 1)
	}
	report, err := chain.Trace(input, nil)
	if err != nil {
		return fail(errorreport.CodeTransform, err, 1)
	}
	if *path != "" {
		observation := report.ObservePath(*path)
		if *text {
			if err := writeText(*outPath, observation.Text(), stdout); err != nil {
				return fail(errorreport.CodeIO, err, 2)
			}
		} else if err := writeReport(*outPath, observation, stdout); err != nil {
			return fail(errorreport.CodeIO, err, 2)
		}
		summarize(stderr, report)
		fmt.Fprintf(stderr, "path: %s, events: %d\n", observation.Path, len(observation.Events))
		if *strict && (len(report.Coverage.UnmatchedInput) != 0 || len(report.Coverage.UnusedRules()) != 0) {
			return 1
		}
		return 0
	}
	if err := writeReport(*outPath, report, stdout); err != nil {
		return fail(errorreport.CodeIO, err, 2)
	}
	summarize(stderr, report)
	if *strict && (len(report.Coverage.UnmatchedInput) != 0 || len(report.Coverage.UnusedRules()) != 0) {
		return 1
	}
	return 0
}

// runWitness reports minimal inputs for the rules of the first step that no
// fixture covers. A fixture that cannot be traced and an invalid fixture name
// are reported with the invalid-fixture code; a spec that does not compile is
// an invalid spec; a malformed fixture source is a decode error.
func runWitness(specPath, fixturesPath, outPath string, text bool, fail func(string, error, int) int, stdout, stderr io.Writer) int {
	rawSpec, err := os.ReadFile(specPath)
	if err != nil {
		return fail(errorreport.CodeIO, err, 2)
	}
	spec, err := golt.Decode(rawSpec)
	if err != nil {
		return fail(errorreport.CodeDecode, err, 1)
	}
	var fixtures []golt.Fixture
	if fixturesPath != "" {
		loaded, err := fixtureio.Load(fixturesPath)
		if err != nil {
			return fail(fixtureio.ErrorCode(err), err, fixtureio.ExitCode(err))
		}
		for _, fixture := range loaded {
			fixtures = append(fixtures, golt.Fixture{Name: fixture.Name, Input: fixture.Input})
		}
	}
	report, err := golt.SpecWitnesses(spec, fixtures)
	if err != nil {
		var fixtureErr *golt.FixtureError
		if errors.As(err, &fixtureErr) {
			return fail(mapping.CodeInvalidFixture, err, 1)
		}
		return fail(errorreport.CodeInvalidSpec, err, 1)
	}
	if text {
		if err := writeText(outPath, report.Text(), stdout); err != nil {
			return fail(errorreport.CodeIO, err, 2)
		}
	} else if err := writeReport(outPath, report, stdout); err != nil {
		return fail(errorreport.CodeIO, err, 2)
	}
	fmt.Fprintf(stderr, "witnesses: %d, gaps: %d, unmeasured: %d\n", len(report.Witnesses), len(report.Gaps), len(report.Unmeasured))
	return 0
}

func compile(specPath, tablePath string, fail func(string, error, int) int) (*golt.Chainr, int) {
	if tablePath != "" {
		table, err := os.ReadFile(tablePath)
		if err != nil {
			return nil, fail(errorreport.CodeIO, err, 2)
		}
		chain, err := mapping.ChainJSON(table)
		if err != nil {
			return nil, fail(errorreport.CodeMapping, err, 1)
		}
		return chain, 0
	}
	rawSpec, err := os.ReadFile(specPath)
	if err != nil {
		return nil, fail(errorreport.CodeIO, err, 2)
	}
	spec, err := golt.Decode(rawSpec)
	if err != nil {
		return nil, fail(errorreport.CodeDecode, err, 1)
	}
	chain, err := golt.Chain(spec)
	if err != nil {
		return nil, fail(errorreport.CodeInvalidSpec, err, 1)
	}
	return chain, 0
}

func writeReport(path string, value any, stdout io.Writer) error {
	if path == "" {
		return encode(stdout, value)
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := encode(f, value); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// writeText writes a text report to stdout or to path.
func writeText(path, text string, stdout io.Writer) error {
	if path == "" {
		_, err := io.WriteString(stdout, text)
		return err
	}
	return os.WriteFile(path, []byte(text), 0o600)
}

func encode(w io.Writer, value any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(value)
}

func summarize(w io.Writer, report *golt.Trace) {
	writes, unresolved := 0, 0
	for _, step := range report.Steps {
		writes += len(step.Writes)
		unresolved += len(step.Unresolved)
	}
	fmt.Fprintf(w, "steps: %d, writes: %d, unresolved: %d\n", len(report.Steps), writes, unresolved)

	unmatched := report.Coverage.UnmatchedInput
	switch {
	case unmatched == nil:
		fmt.Fprintln(w, "unmatched input: not reported (the first step does not report rules)")
	case len(unmatched) == 0:
		fmt.Fprintln(w, "unmatched input: none")
	default:
		fmt.Fprintf(w, "unmatched input (%d):\n", len(unmatched))
		for _, path := range unmatched {
			fmt.Fprintf(w, "  %s\n", path)
		}
	}

	unused := report.Coverage.UnusedRules()
	if len(unused) == 0 {
		fmt.Fprintln(w, "unused rules: none")
	} else {
		fmt.Fprintf(w, "unused rules (%d):\n", len(unused))
		for _, rule := range unused {
			fmt.Fprintf(w, "  step %d %s %s\n", rule.Step, rule.Operation, rule.Rule)
		}
	}
	if len(report.Coverage.Tables) > 0 {
		fmt.Fprintln(w, "tables:")
		for _, table := range report.Coverage.Tables {
			fmt.Fprintf(w, "  %s (%s): %d/%d entries used\n", table.Name, table.Mode, table.UsedEntries, table.TotalEntries)
		}
	}
}
