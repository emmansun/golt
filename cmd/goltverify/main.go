// Command goltverify compares the behaviour of two programs on a set of
// fixtures and reports whether their outputs are strictly equal.
//
// A program is either a chainr spec (a JSON array) or a mapping table (a JSON
// object); -before and -after are each recognized by shape, so a spec can be
// compared with a table. Both sides run every fixture on independent copies of
// the input, and their outputs are compared as golt.CanonicalJSON bytes:
// object member order, array order and number literals are significant, while
// whitespace, comments and string escaping are not. Each fixture result is
// equal, different or error, and the report's gate is mismatch when any result
// differs, unverified when no fixtures were supplied or any result errored, and
// verified when at least one fixture produced equal outputs.
//
// With -optimize the command takes one chainr spec through -spec, asks the
// optimize package for a conservative rewrite proposal, and verifies the
// original spec against the proposed candidate on the fixtures. The report
// carries both the proposal and the verification, and its gate is unverified
// when no fixtures were supplied. -out writes the candidate spec only when the
// gate is verified; the input spec is never overwritten in place, and a
// proposal without a candidate or with an unverified gate writes nothing and
// exits 1. The proposal is a suggestion: adopted rewrites must be verified on
// the fixtures supplied, which is still not an equivalence proof.
//
// With -lift the command takes one chainr spec through -spec, asks the lift
// package for a mapping table candidate for that legacy spec, and verifies the
// original spec against the candidate table on the fixtures. The report
// carries the lift proposal and the verification; a spec that is not liftable
// has no candidate and the verification stays unverified. -out writes the
// candidate table only when the spec is liftable, the gate is verified and the
// proposal carries no adoption block, and the input spec is never overwritten
// in place. Passing the gate means the original spec and the candidate table
// produced equal outputs on the N fixtures supplied, not that they are
// equivalent; a known difference recorded as an adoption block refuses -out
// with blocked-candidate even on a verified gate.
//
// The JSON report goes to stdout unless -out names a file; -text writes a
// compact summary instead. With -error-format json a failure is written to
// stderr as one JSON object carrying a stable code and the location of the
// problem. The hashes in the report let a caller detect a stale report when a
// program or the fixture list changes.
//
// Passing verification means the programs agreed on the N fixtures supplied;
// it is not an equivalence proof, and the trace summaries in the report are
// diagnostic only.
//
// Exit status is 0 when the comparison completed, 1 when a program is rejected
// or cannot be decoded, a fixture source cannot be decoded,
// -fail-on-mismatch or -fail-on-unverified sees a gate other than verified,
// -optimize or -lift has no candidate for -out, or -lift -out sees a gate other
// than verified or an adoption block, and 2 when the arguments are wrong or a
// file cannot be read or written.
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

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/buildinfo"
	"github.com/emmansun/golt/internal/errorreport"
	"github.com/emmansun/golt/internal/fixtureio"
	"github.com/emmansun/golt/lift"
	"github.com/emmansun/golt/mapping"
	"github.com/emmansun/golt/optimize"
	"github.com/emmansun/golt/verify"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if buildinfo.Requested(args, "before", "after", "fixtures", "out", "error-format", "spec") {
		fmt.Fprintf(stdout, "goltverify %s\n", buildinfo.String())
		return 0
	}
	flags := flag.NewFlagSet("goltverify", flag.ContinueOnError)
	var usage bytes.Buffer
	flags.SetOutput(&usage)
	errorFormat := errorreport.Prescan(args)
	fail := func(code string, err error, status int) int {
		errorreport.Write(stderr, "goltverify", errorFormat, code, err)
		return status
	}
	beforePath := flags.String("before", "", "the earlier program: a chainr spec array or a mapping table object")
	afterPath := flags.String("after", "", "the later program: a chainr spec array or a mapping table object")
	fixturesPath := flags.String("fixtures", "", "a fixture file or a directory of fixture documents to compare with")
	text := flags.Bool("text", false, "write a text summary instead of JSON")
	outPath := flags.String("out", "", "write the report to this file instead of stdout; with -optimize or -lift, write the verified candidate here instead")
	failOnMismatch := flags.Bool("fail-on-mismatch", false, "exit 1 when the gate is not verified")
	specPath := flags.String("spec", "", "the chainr spec to optimize with -optimize or lift with -lift")
	optimizeMode := flags.Bool("optimize", false, "propose conservative rewrites of the spec given with -spec and verify the candidate")
	liftMode := flags.Bool("lift", false, "propose a mapping table for the spec given with -spec and verify the candidate")
	failOnUnverified := flags.Bool("fail-on-unverified", false, "exit 1 when the gate is not verified; with -optimize or -lift")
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
		fmt.Fprintf(stdout, "goltverify %s\n", buildinfo.String())
		return 0
	}
	if *liftMode {
		if *optimizeMode {
			return fail(errorreport.CodeUsage, errors.New("-lift cannot be combined with -optimize"), 2)
		}
		if *specPath == "" {
			return fail(errorreport.CodeUsage, errors.New("-lift requires -spec"), 2)
		}
		if *beforePath != "" || *afterPath != "" {
			return fail(errorreport.CodeUsage, errors.New("-lift cannot be combined with -before or -after"), 2)
		}
		if *failOnMismatch {
			return fail(errorreport.CodeUsage, errors.New("-lift cannot be combined with -fail-on-mismatch"), 2)
		}
		if flags.NArg() != 0 {
			return fail(errorreport.CodeUsage, fmt.Errorf("unexpected argument %q", flags.Arg(0)), 2)
		}
		return runLift(*specPath, *fixturesPath, *outPath, *text, *failOnUnverified, errorFormat, stdout, stderr)
	}
	if *optimizeMode {
		if *specPath == "" {
			return fail(errorreport.CodeUsage, errors.New("-optimize requires -spec"), 2)
		}
		if *beforePath != "" || *afterPath != "" {
			return fail(errorreport.CodeUsage, errors.New("-optimize cannot be combined with -before or -after"), 2)
		}
		if *failOnMismatch {
			return fail(errorreport.CodeUsage, errors.New("-optimize cannot be combined with -fail-on-mismatch"), 2)
		}
		if flags.NArg() != 0 {
			return fail(errorreport.CodeUsage, fmt.Errorf("unexpected argument %q", flags.Arg(0)), 2)
		}
		return runOptimize(*specPath, *fixturesPath, *outPath, *text, *failOnUnverified, errorFormat, stdout, stderr)
	}
	if *specPath != "" {
		return fail(errorreport.CodeUsage, errors.New("-spec requires -optimize or -lift"), 2)
	}
	if *failOnUnverified {
		return fail(errorreport.CodeUsage, errors.New("-fail-on-unverified requires -optimize or -lift"), 2)
	}
	if *beforePath == "" || *afterPath == "" {
		return fail(errorreport.CodeUsage, errors.New("-before and -after are required"), 2)
	}
	if flags.NArg() != 0 {
		return fail(errorreport.CodeUsage, fmt.Errorf("unexpected argument %q", flags.Arg(0)), 2)
	}

	before, err := os.ReadFile(*beforePath)
	if err != nil {
		return fail(errorreport.CodeIO, err, 2)
	}
	after, err := os.ReadFile(*afterPath)
	if err != nil {
		return fail(errorreport.CodeIO, err, 2)
	}
	var fixtures []mapping.Fixture
	if *fixturesPath != "" {
		fixtures, err = fixtureio.Load(*fixturesPath)
		if err != nil {
			return fail(fixtureio.ErrorCode(err), err, fixtureio.ExitCode(err))
		}
	}
	comparison, err := verify.CompareJSON(before, after, fixtures)
	if err != nil {
		return fail(errorreport.CodeMapping, err, 1)
	}
	if *text {
		if err := writeText(*outPath, comparison.Text(), stdout); err != nil {
			return fail(errorreport.CodeIO, err, 2)
		}
	} else if err := writeJSON(*outPath, comparison, stdout); err != nil {
		return fail(errorreport.CodeIO, err, 2)
	}
	if *failOnMismatch && comparison.Gate != verify.GateVerified {
		return 1
	}
	return 0
}

// optimizeReport is the report goltverify writes with -optimize. It pairs the
// proposal with the strict comparison of the original spec against the
// candidate on the fixtures; an empty verification is the unverified gate.
type optimizeReport struct {
	SchemaVersion int                `json:"schemaVersion"`
	Proposal      *optimize.Proposal `json:"proposal"`
	Verification  *verify.Comparison `json:"verification"`
}

// runOptimize proposes conservative rewrites for one chainr spec, verifies the
// candidate against the original on the fixtures, and writes the report to
// stdout. -out writes the candidate spec only when the verification gate is
// verified, and never the input path. When no pass applied a rewrite, or the
// gate is not verified, -out writes nothing and exits 1.
func runOptimize(specPath, fixturesPath, outPath string, text, failOnUnverified bool, errorFormat string, stdout, stderr io.Writer) int {
	fail := func(code string, err error, status int) int {
		errorreport.Write(stderr, "goltverify", errorFormat, code, err)
		return status
	}
	if outPath != "" {
		same, err := samePath(specPath, outPath)
		if err != nil {
			return fail(errorreport.CodeIO, err, 2)
		}
		if same {
			return fail(errorreport.CodeUsage, errors.New("-out must not name the input spec; an optimized candidate is never written in place"), 2)
		}
	}
	specData, err := os.ReadFile(specPath)
	if err != nil {
		return fail(errorreport.CodeIO, err, 2)
	}
	var fixtures []mapping.Fixture
	if fixturesPath != "" {
		fixtures, err = fixtureio.Load(fixturesPath)
		if err != nil {
			return fail(fixtureio.ErrorCode(err), err, fixtureio.ExitCode(err))
		}
	}
	proposal, err := optimize.ProposeJSON(specData, optimize.Options{})
	if err != nil {
		return fail(errorreport.CodeInvalidSpec, err, 1)
	}
	after := specData
	if proposal.Candidate != nil {
		after, err = golt.CanonicalJSON(proposal.Candidate)
		if err != nil {
			return fail(errorreport.CodeInvalidSpec, err, 1)
		}
	}
	comparison, err := verify.CompareJSON(specData, after, fixtures)
	if err != nil {
		return fail(errorreport.CodeInvalidSpec, err, 1)
	}
	report := optimizeReport{SchemaVersion: optimize.SchemaVersion, Proposal: proposal, Verification: comparison}
	if text {
		if _, err := io.WriteString(stdout, proposal.Text()+comparison.Text()); err != nil {
			return fail(errorreport.CodeIO, err, 2)
		}
	} else if err := encode(stdout, report); err != nil {
		return fail(errorreport.CodeIO, err, 2)
	}
	if outPath != "" {
		if proposal.Candidate == nil {
			return fail(errorreport.CodeNoCandidate, errors.New("no candidate to write: no pass applied a rewrite"), 1)
		}
		if code, err, status := writeVerifiedCandidate(outPath, after, comparison.Gate); err != nil {
			return fail(code, err, status)
		}
	}
	if failOnUnverified && comparison.Gate != verify.GateVerified {
		return 1
	}
	return 0
}

// liftReport is the report goltverify writes with -lift. It pairs the proposal
// with the strict comparison of the original spec against the candidate table
// on the fixtures; a spec that is not liftable leaves the verification at the
// unverified gate because there is no candidate to compare.
type liftReport struct {
	SchemaVersion int                `json:"schemaVersion"`
	Proposal      *lift.Proposal     `json:"proposal"`
	Verification  *verify.Comparison `json:"verification"`
}

// runLift proposes a mapping table for one chainr spec, verifies the candidate
// table against the original on the fixtures, and writes the report to stdout.
// -out writes the candidate table only when the spec is liftable and the
// verification gate is verified, and never the input path. A spec that is not
// liftable or a gate that is not verified writes no candidate, so -out writes
// nothing and exits 1.
func runLift(specPath, fixturesPath, outPath string, text, failOnUnverified bool, errorFormat string, stdout, stderr io.Writer) int {
	fail := func(code string, err error, status int) int {
		errorreport.Write(stderr, "goltverify", errorFormat, code, err)
		return status
	}
	if outPath != "" {
		same, err := samePath(specPath, outPath)
		if err != nil {
			return fail(errorreport.CodeIO, err, 2)
		}
		if same {
			return fail(errorreport.CodeUsage, errors.New("-out must not name the input spec; a lifted candidate table is never written in place"), 2)
		}
	}
	specData, err := os.ReadFile(specPath)
	if err != nil {
		return fail(errorreport.CodeIO, err, 2)
	}
	var fixtures []mapping.Fixture
	if fixturesPath != "" {
		fixtures, err = fixtureio.Load(fixturesPath)
		if err != nil {
			return fail(fixtureio.ErrorCode(err), err, fixtureio.ExitCode(err))
		}
	}
	proposal, err := lift.ProposeJSON(specData, lift.Options{})
	if err != nil {
		return fail(errorreport.CodeInvalidSpec, err, 1)
	}
	var candidateJSON []byte
	var comparison *verify.Comparison
	if proposal.Candidate != nil {
		candidateJSON, err = golt.CanonicalJSON(proposal.Candidate)
		if err != nil {
			return fail(errorreport.CodeInvalidSpec, err, 1)
		}
		comparison, err = verify.CompareJSON(specData, candidateJSON, fixtures)
		if err != nil {
			return fail(errorreport.CodeInvalidSpec, err, 1)
		}
	} else {
		program, err := verify.CompileSpecJSON(specData)
		if err != nil {
			return fail(errorreport.CodeInvalidSpec, err, 1)
		}
		comparison, err = verify.Compare(program, program, nil)
		if err != nil {
			return fail(errorreport.CodeInvalidSpec, err, 1)
		}
	}
	report := liftReport{SchemaVersion: lift.SchemaVersion, Proposal: proposal, Verification: comparison}
	if text {
		if _, err := io.WriteString(stdout, proposal.Text()+comparison.Text()); err != nil {
			return fail(errorreport.CodeIO, err, 2)
		}
	} else if err := encode(stdout, report); err != nil {
		return fail(errorreport.CodeIO, err, 2)
	}
	if outPath != "" {
		if proposal.Candidate == nil {
			return fail(errorreport.CodeNoCandidate, errors.New("no candidate to write: the spec is not liftable"), 1)
		}
		if proposal.AdoptionBlock != nil && comparison.Gate == verify.GateVerified {
			return fail(errorreport.CodeBlockedCandidate, fmt.Errorf("no candidate written: adoption is blocked [%s]: %s", proposal.AdoptionBlock.Code, proposal.AdoptionBlock.Reason), 1)
		}
		if code, err, status := writeVerifiedCandidate(outPath, candidateJSON, comparison.Gate); err != nil {
			return fail(code, err, status)
		}
	}
	if failOnUnverified && comparison.Gate != verify.GateVerified {
		return 1
	}
	return 0
}

// writeVerifiedCandidate writes candidate to outPath with a trailing newline
// only when the verification gate is verified. On refusal or a write failure
// it returns the fallback error code, the error and the exit status the
// command reports.
func writeVerifiedCandidate(outPath string, candidate []byte, gate string) (string, error, int) {
	if gate != verify.GateVerified {
		return errorreport.CodeUnverifiedCandidate, fmt.Errorf("no candidate written: verification gate is %q, not %q", gate, verify.GateVerified), 1
	}
	if err := os.WriteFile(outPath, append(candidate, '\n'), 0o600); err != nil {
		return errorreport.CodeIO, err, 2
	}
	return "", nil, 0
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

func writeText(path, text string, stdout io.Writer) error {
	if path == "" {
		_, err := io.WriteString(stdout, text)
		return err
	}
	return os.WriteFile(path, []byte(text), 0o600)
}

func writeJSON(path string, value any, stdout io.Writer) error {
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

func encode(w io.Writer, value any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(value)
}
