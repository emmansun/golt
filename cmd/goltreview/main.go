// Command goltreview generates and validates portable review evidence bundles.
//
// A bundle is one deterministic JSON document that records a review of a
// transformation: the lint report of the source, an optional trace of one
// input, an optional before/after verification or Optimize/Lift proposal with
// its verification, the fixtures those reports used, and the coverage caveats
// needed to read the evidence honestly. Every report in a bundle carries its
// schema version and whether it ran; a report that was not requested is
// recorded as notRun with a reason rather than omitted or shown as successful.
//
// Bundle generation takes explicit review inputs and refuses pre-generated
// report files. -source and -bundle-out are required, and the source is linted
// on every run. Trace runs only when -input is supplied; before/after
// verification runs only when both -before and -after are supplied; and an
// Optimize or Lift proposal runs only when exactly one of -optimize or -lift is
// selected. Before/after verification and proposals require a non-empty
// -fixtures; a proposal requires -source to be a chainr spec and cannot be
// combined with -before or -after. The generated reports and their input
// identities are validated before the bundle is written, and an existing
// -bundle-out target is refused. A -bundle-out destination that resolves to
// the -fixtures path, to a path inside the -fixtures directory or to the same
// file as a fixture entry, through symlinks or hard links, is refused before
// anything is read or written so a generated bundle can never become a fixture
// input.
//
// Source and fixture names and payloads are excluded by default. Retaining
// them requires explicit consent recorded in the bundle privacy markers:
// -include-source-names records the base names of the source, before and after
// documents; -include-fixture-names records the original fixture names; and
// -include-payloads records canonical source, comparison and fixture payloads
// and unredacts the embedded reports. Without it, lint, trace, verification and
// proposal reports keep identities, counts, statuses, duplicate kinds, hashes
// and sizes, and byte counts while source literals, lint diagnostic paths, rule
// paths, lookup table identities, entry lists, change and difference paths,
// unmatched input paths, optimize pass locations and proposal diagnostics that
// quote source content are removed.
// The choices are independent, so payloads can be included while fixture names
// stay redacted behind generated fixture IDs.
//
// With -validate-bundle the command is a standalone validator: it accepts no
// report-generation inputs, validates the bundle at the given path against the
// same schema, identity and evidence invariants as generation, and writes the
// validated bytes to stdout. Only strict JSON is accepted, so the validated
// bytes can be consumed by a strict JSON parser. If payloads are included it
// recomputes their content hashes; without payloads it can check hash syntax,
// consistency between identities and embedded reports and the redacted shape of
// embedded reports, but it cannot prove what the excluded source, fixtures or
// candidates contained. Bundle hashes detect content mismatches or stale
// reports and do not authenticate who produced a bundle.
//
// With -error-format json a failure is written to stderr as one JSON object
// carrying a stable code and, when available, the location of the problem.
// Validation failure reports invalid-bundle.
//
// Exit status is 0 when the bundle was generated or validated, 1 when an input
// cannot be decoded, a source or fixture is rejected, an input identity is
// invalid, or bundle validation fails, and 2 when the arguments are wrong, a
// bundle target already exists, or a file cannot be read or written.
package main

import (
	"bytes"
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

	"github.com/emmansun/golt/internal/buildinfo"
	"github.com/emmansun/golt/internal/errorreport"
	"github.com/emmansun/golt/internal/fixtureio"
	"github.com/emmansun/golt/mapping"
	"github.com/emmansun/golt/review"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

var generationFlags = []string{
	"source",
	"bundle-out",
	"input",
	"before",
	"after",
	"fixtures",
	"optimize",
	"lift",
	"include-source-names",
	"include-fixture-names",
	"include-payloads",
}

func run(args []string, stdout, stderr io.Writer) int {
	if buildinfo.Requested(args, "source", "bundle-out", "input", "before", "after", "fixtures", "error-format", "validate-bundle") {
		fmt.Fprintf(stdout, "goltreview %s\n", buildinfo.String())
		return 0
	}
	flags := flag.NewFlagSet("goltreview", flag.ContinueOnError)
	var usage bytes.Buffer
	flags.SetOutput(&usage)
	errorFormat := errorreport.Prescan(args)
	fail := func(code string, err error, status int) int {
		errorreport.Write(stderr, "goltreview", errorFormat, code, err)
		return status
	}
	sourcePath := flags.String("source", "", "the chainr spec or mapping table to review (required)")
	bundleOut := flags.String("bundle-out", "", "write the review evidence bundle to this new file (required)")
	inputPath := flags.String("input", "", "the document to trace with the source")
	beforePath := flags.String("before", "", "the earlier program for before/after verification")
	afterPath := flags.String("after", "", "the later program for before/after verification")
	fixturesPath := flags.String("fixtures", "", "a fixture file or directory of fixture documents for verification or proposals")
	optimizeMode := flags.Bool("optimize", false, "propose conservative rewrites of the source spec and verify the candidate")
	liftMode := flags.Bool("lift", false, "propose a mapping table for the source spec and verify the candidate")
	includeSourceNames := flags.Bool("include-source-names", false, "include base names of the source, before and after documents")
	includeFixtureNames := flags.Bool("include-fixture-names", false, "include original fixture names instead of generated fixture ids")
	includePayloads := flags.Bool("include-payloads", false, "include canonical source, comparison and fixture payloads")
	validateBundlePath := flags.String("validate-bundle", "", "validate the bundle at this path without generating a bundle")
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
		fmt.Fprintf(stdout, "goltreview %s\n", buildinfo.String())
		return 0
	}
	set := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { set[f.Name] = true })

	if set["validate-bundle"] || *validateBundlePath != "" {
		if *validateBundlePath == "" {
			return fail(errorreport.CodeUsage, errors.New("-validate-bundle requires a path"), 2)
		}
		for _, name := range generationFlags {
			if set[name] {
				return fail(errorreport.CodeUsage, fmt.Errorf("-validate-bundle cannot be combined with -%s", name), 2)
			}
		}
		if flags.NArg() != 0 {
			return fail(errorreport.CodeUsage, fmt.Errorf("unexpected argument %q", flags.Arg(0)), 2)
		}
		data, err := os.ReadFile(*validateBundlePath)
		if err != nil {
			return fail(errorreport.CodeIO, err, 2)
		}
		if err := review.Validate(data); err != nil {
			return fail(errorreport.CodeInvalidBundle, err, 1)
		}
		if _, err := stdout.Write(data); err != nil {
			return fail(errorreport.CodeIO, err, 2)
		}
		return 0
	}

	if *sourcePath == "" {
		return fail(errorreport.CodeUsage, errors.New("-source is required"), 2)
	}
	if *bundleOut == "" {
		return fail(errorreport.CodeUsage, errors.New("-bundle-out is required"), 2)
	}
	if *optimizeMode && *liftMode {
		return fail(errorreport.CodeUsage, errors.New("-lift cannot be combined with -optimize"), 2)
	}
	if (*optimizeMode || *liftMode) && (*beforePath != "" || *afterPath != "") {
		return fail(errorreport.CodeUsage, errors.New("-optimize and -lift cannot be combined with -before or -after"), 2)
	}
	if (*beforePath == "") != (*afterPath == "") {
		return fail(errorreport.CodeUsage, errors.New("-before and -after must be supplied together"), 2)
	}
	needsFixtures := *beforePath != "" || *optimizeMode || *liftMode
	if needsFixtures && *fixturesPath == "" {
		return fail(errorreport.CodeUsage, errors.New("before/after verification and -optimize or -lift require a non-empty -fixtures"), 2)
	}
	if !needsFixtures && *fixturesPath != "" {
		return fail(errorreport.CodeUsage, errors.New("-fixtures requires -before and -after, -optimize or -lift"), 2)
	}
	if flags.NArg() != 0 {
		return fail(errorreport.CodeUsage, fmt.Errorf("unexpected argument %q", flags.Arg(0)), 2)
	}
	if *fixturesPath != "" {
		if sameDestinationPath(*bundleOut, *fixturesPath) {
			return fail(errorreport.CodeUsage, errors.New("-bundle-out must not resolve to the same target as -fixtures"), 2)
		}
		if info, err := os.Stat(*fixturesPath); err == nil && info.IsDir() {
			if destinationInsideDirectory(*bundleOut, *fixturesPath) {
				return fail(errorreport.CodeUsage, fmt.Errorf("-bundle-out must not be inside the -fixtures directory: %s", *bundleOut), 2)
			}
			if name, ok := destinationMatchesDirectoryFile(*bundleOut, *fixturesPath); ok {
				return fail(errorreport.CodeUsage, fmt.Errorf("-bundle-out must not resolve to the same file as -fixtures entry %q", name), 2)
			}
		}
	}
	if _, err := os.Lstat(*bundleOut); err == nil {
		return fail(errorreport.CodeOutputExists, fmt.Errorf("-bundle-out target already exists: %s", *bundleOut), 2)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fail(errorreport.CodeIO, err, 2)
	}

	sourceData, err := os.ReadFile(*sourcePath)
	if err != nil {
		return fail(errorreport.CodeIO, err, 2)
	}
	var inputData []byte
	if *inputPath != "" {
		if inputData, err = os.ReadFile(*inputPath); err != nil {
			return fail(errorreport.CodeIO, err, 2)
		}
	}
	var beforeData, afterData []byte
	if *beforePath != "" {
		if beforeData, err = os.ReadFile(*beforePath); err != nil {
			return fail(errorreport.CodeIO, err, 2)
		}
		if afterData, err = os.ReadFile(*afterPath); err != nil {
			return fail(errorreport.CodeIO, err, 2)
		}
	}
	var fixtures []mapping.Fixture
	if *fixturesPath != "" {
		fixtures, err = fixtureio.Load(*fixturesPath)
		if err != nil {
			return fail(fixtureio.ErrorCode(err), err, fixtureio.ExitCode(err))
		}
	}

	bundle, err := review.Build(review.Input{
		Source:              sourceData,
		SourceName:          *sourcePath,
		Input:               inputData,
		Before:              beforeData,
		After:               afterData,
		BeforeName:          *beforePath,
		AfterName:           *afterPath,
		Fixtures:            fixtures,
		Optimize:            *optimizeMode,
		Lift:                *liftMode,
		IncludeSourceNames:  *includeSourceNames,
		IncludeFixtureNames: *includeFixtureNames,
		IncludePayloads:     *includePayloads,
		ToolVersion:         buildinfo.String(),
	})
	if err != nil {
		return fail(errorreport.CodeMapping, err, exitStatusFor(err))
	}
	data, err := review.Encode(bundle)
	if err != nil {
		return fail(errorreport.CodeInternal, err, 2)
	}
	if err := review.Validate(data); err != nil {
		return fail(errorreport.CodeInvalidBundle, err, 1)
	}
	if err := writeBundle(*bundleOut, data); err != nil {
		if errors.Is(err, os.ErrExist) {
			return fail(errorreport.CodeOutputExists, err, 2)
		}
		return fail(errorreport.CodeIO, err, 2)
	}
	fmt.Fprintf(stderr, "bundle: %s\n", bundle.BundleHash)
	return 0
}

// exitStatusFor maps a review.Build error to the command exit status: usage,
// io-error and internal-error failures exit 2; decode, invalid-spec and
// invalid-fixture failures exit 1.
func exitStatusFor(err error) int {
	code := errorreport.CodeMapping
	if structured, ok := mapping.AsError(err); ok && structured.Code != "" {
		code = structured.Code
	}
	switch code {
	case errorreport.CodeUsage, errorreport.CodeIO, errorreport.CodeInternal:
		return 2
	}
	return 1
}

// writeBundle creates the bundle target exclusively, so an existing file,
// directory or link is never replaced. A partial file is removed on failure.
func writeBundle(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("-bundle-out target already exists: %w", err)
		}
		return err
	}
	if _, err := file.Write(data); err != nil {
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
// file as an entry of dir, following symlinks and detecting hard links. A
// bundle destination outside dir can still be another name for a fixture
// inside it, so its file identity has to be compared with every entry before
// writing.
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
