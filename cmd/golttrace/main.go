// Command golttrace runs a chainr spec, or a mapping table, over one document
// and reports what each step did and which rules and input leaves the run
// exercised.
//
// With -path the command reports the events of the run that touched one
// document path, or a parent or child of it, in step order. With -spec and
// -witness it reports minimal inputs for the rules no fixture covers, searching
// earlier steps within a deterministic budget; targets the generator does not
// model or cannot reach within the budget are listed as unmeasured rather than
// unreachable. With -witness-fixtures-out it also writes the reported witnesses
// as a new fixture file that goltverify -fixtures accepts; it never writes gaps,
// refuses an existing target or one inside a -fixtures directory, and creates
// no file when there are no witnesses. With -expect-report-hash the write is
// refused with stale-preview (exit 1) when the report content differs from the
// report hash a caller confirmed, so a change between confirmation and write
// is never written unreviewed.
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
// rejected, the input or a fixture cannot be decoded, a fixture is invalid, the
// transform fails, -witness-fixtures-out found no witnesses to write or
// -expect-report-hash did not match the witness report, and 2
// when the arguments are wrong, a fixture destination already exists, -out
// names the -spec, the -fixtures file, a path inside the -fixtures directory or
// the same file as an entry of that directory, or a file cannot be read or
// written. With -strict the status is also 1 when
// the report lists unmatched input leaves or unused rules, which makes a
// full-coverage fixture a gate.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	// The command ships as one binary; embed the tz database so IANA region
	// zones resolve on machines without system zoneinfo.
	_ "time/tzdata"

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
	if buildinfo.Requested(args, "spec", "table", "input", "out", "error-format", "path", "fixtures", "witness-fixtures-out", "expect-report-hash") {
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
	witnessFixturesOut := flags.String("witness-fixtures-out", "", "write the reported witnesses as a new fixture file (-witness -spec only)")
	expectReportHash := flags.String("expect-report-hash", "", "with -witness-fixtures-out, require this witness reportHash before writing the fixture file")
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
	set := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { set[f.Name] = true })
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
		if set["expect-report-hash"] {
			if *witnessFixturesOut == "" {
				return fail(errorreport.CodeUsage, errors.New("-expect-report-hash requires -witness-fixtures-out"), 2)
			}
			if *expectReportHash == "" {
				return fail(errorreport.CodeUsage, errors.New("-expect-report-hash must not be empty"), 2)
			}
		}
		if *witnessFixturesOut != "" && *outPath != "" && sameDestinationPath(*outPath, *witnessFixturesOut) {
			return fail(errorreport.CodeUsage, errors.New("-witness-fixtures-out must not resolve to the same target as -out"), 2)
		}
		return runWitness(*specPath, *fixturesPath, *outPath, *witnessFixturesOut, *expectReportHash, *text, fail, stdout, stderr)
	}
	if set["expect-report-hash"] {
		return fail(errorreport.CodeUsage, errors.New("-expect-report-hash requires -witness-fixtures-out"), 2)
	}
	if *witnessFixturesOut != "" {
		return fail(errorreport.CodeUsage, errors.New("-witness-fixtures-out requires -witness"), 2)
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

// runWitness reports minimal inputs for the rules no fixture covers. A fixture
// that cannot be traced and an invalid fixture name are reported with the
// invalid-fixture code; a spec that does not compile is an invalid spec; a
// malformed fixture source is a decode error. A report destination that names
// the -spec, the -fixtures file, a path inside the -fixtures directory or the
// same file as an entry of that directory, through a symlink or hard link, is a
// usage error before anything is read or written, so the source and existing
// fixtures are never modified. With fixturesOut set, the reported witnesses
// are also written to that path as a new fixture file; an existing destination
// is refused with output-exists, a destination inside the -fixtures directory
// is a usage error because the directory loader would read the exported fixture
// list as one input document, a report whose reportHash differs from
// expectReportHash is refused with stale-preview and writes nothing, and a
// report without witnesses is refused with no-witnesses, after the report
// itself is written.
func runWitness(specPath, fixturesPath, outPath, fixturesOut, expectReportHash string, text bool, fail func(string, error, int) int, stdout, stderr io.Writer) int {
	if outPath != "" {
		if sameDestinationPath(outPath, specPath) {
			return fail(errorreport.CodeUsage, errors.New("-out must not resolve to the same target as -spec"), 2)
		}
		if fixturesPath != "" {
			if sameDestinationPath(outPath, fixturesPath) {
				return fail(errorreport.CodeUsage, errors.New("-out must not resolve to the same target as -fixtures"), 2)
			}
			if info, err := os.Stat(fixturesPath); err == nil && info.IsDir() {
				if destinationInsideDirectory(outPath, fixturesPath) {
					return fail(errorreport.CodeUsage, fmt.Errorf("-out must not be inside the -fixtures directory: %s", outPath), 2)
				}
				if name, ok := destinationMatchesDirectoryFile(outPath, fixturesPath); ok {
					return fail(errorreport.CodeUsage, fmt.Errorf("-out must not resolve to the same file as -fixtures entry %q", name), 2)
				}
			}
		}
	}
	if fixturesOut != "" {
		if fixturesPath != "" {
			if info, err := os.Stat(fixturesPath); err == nil && info.IsDir() && destinationInsideDirectory(fixturesOut, fixturesPath) {
				return fail(errorreport.CodeUsage, fmt.Errorf("-witness-fixtures-out target must not be inside the -fixtures directory: %s", fixturesOut), 2)
			}
		}
		if _, err := os.Lstat(fixturesOut); err == nil {
			return fail(errorreport.CodeOutputExists, fmt.Errorf("-witness-fixtures-out target already exists: %s", fixturesOut), 2)
		}
	}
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
	if fixturesOut != "" {
		if expectReportHash != "" && report.ReportHash != expectReportHash {
			return fail(errorreport.CodeStalePreview, fmt.Errorf("stale preview: witness reportHash %s does not match -expect-report-hash %s; generate the witness report again and confirm it before writing %s", report.ReportHash, expectReportHash, fixturesOut), 1)
		}
		if len(report.Witnesses) == 0 {
			return fail(errorreport.CodeNoWitnesses, fmt.Errorf("-witness found no witnesses to write to %s", fixturesOut), 1)
		}
		if err := writeWitnessFixtures(fixturesOut, report.Witnesses); err != nil {
			if errors.Is(err, os.ErrExist) {
				return fail(errorreport.CodeOutputExists, err, 2)
			}
			return fail(errorreport.CodeIO, err, 2)
		}
	}
	fmt.Fprintf(stderr, "witnesses: %d, gaps: %d, unmeasured: %d\n", len(report.Witnesses), len(report.Gaps), len(report.Unmeasured))
	return 0
}

// writeWitnessFixtures encodes the witnesses as a fixture array and creates the
// target exclusively, so an existing file, directory or link is never replaced.
// The exported names are deterministic and unique in report order.
func writeWitnessFixtures(path string, witnesses []golt.SpecWitness) error {
	fixtures := make([]golt.Fixture, 0, len(witnesses))
	for index, witness := range witnesses {
		fixtures = append(fixtures, golt.Fixture{
			Name:  fmt.Sprintf("witness-%03d", index+1),
			Input: witness.Input,
		})
	}
	var content bytes.Buffer
	if err := encode(&content, fixtures); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("-witness-fixtures-out target already exists: %w", err)
		}
		return err
	}
	if _, err := file.Write(content.Bytes()); err != nil {
		file.Close()
		_ = os.Remove(path)
		return err
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return err
	}
	return nil
}

// destinationInsideDirectory reports whether target resolves inside dir,
// following symlinks in existing ancestors and the paths themselves.
func destinationInsideDirectory(target, dir string) bool {
	dirKey, dirOK := resolvedDestinationKey(dir)
	targetKey, targetOK := resolvedDestinationKey(target)
	if !dirOK || !targetOK {
		return false
	}
	relative, err := filepath.Rel(dirKey, targetKey)
	if err != nil {
		return false
	}
	return relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

// destinationMatchesDirectoryFile reports whether target resolves to the same
// file as an entry of dir, following symlinks and detecting hard links. A report
// destination outside dir can still be another name for a fixture inside it, so
// its file identity has to be compared with every entry before writing.
func destinationMatchesDirectoryFile(target, dir string) (string, bool) {
	targetInfo, err := os.Stat(target)
	if err != nil {
		return "", false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		entryInfo, err := os.Stat(filepath.Join(dir, entry.Name()))
		if err != nil {
			continue
		}
		if os.SameFile(targetInfo, entryInfo) {
			return entry.Name(), true
		}
	}
	return "", false
}

// sameDestinationPath reports whether two paths name the same target, following
// symlinks in existing ancestors and the paths themselves and detecting hard
// links through os.SameFile.
func sameDestinationPath(left, right string) bool {
	leftKey, leftOK := resolvedDestinationKey(left)
	rightKey, rightOK := resolvedDestinationKey(right)
	if leftOK && rightOK && leftKey == rightKey {
		return true
	}
	leftInfo, leftErr := os.Stat(left)
	rightInfo, rightErr := os.Stat(right)
	return leftErr == nil && rightErr == nil && os.SameFile(leftInfo, rightInfo)
}

func resolvedDestinationKey(path string) (string, bool) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", false
	}
	resolved, err := resolveDestinationLinks(filepath.Clean(absolute))
	if err != nil {
		return "", false
	}
	if runtime.GOOS == "windows" {
		resolved = strings.ToLower(resolved)
	}
	return resolved, true
}

// resolveDestinationLinks resolves symlinks in path. Missing trailing components
// are kept after the deepest existing ancestor is resolved, and a dangling
// symlink is followed to its target so two spellings of a new file still match.
func resolveDestinationLinks(path string) (string, error) {
	current := path
	for range 8 {
		if target, err := filepath.EvalSymlinks(current); err == nil {
			return target, nil
		}
		info, err := os.Lstat(current)
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			target, readErr := os.Readlink(current)
			if readErr != nil {
				return "", readErr
			}
			if !filepath.IsAbs(target) {
				target = filepath.Join(filepath.Dir(current), target)
			}
			current = filepath.Clean(target)
			continue
		}
		if err == nil {
			return current, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(current)
		if parent == current {
			return current, nil
		}
		resolvedParent, parentErr := resolveDestinationLinks(parent)
		if parentErr != nil {
			return "", parentErr
		}
		return filepath.Join(resolvedParent, filepath.Base(current)), nil
	}
	return current, nil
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
