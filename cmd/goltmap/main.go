// Command goltmap compiles a mapping table into a chainr spec, composes
// fragments into one spec, runs a compiled chain over one document, explains a
// mapping table statically, exports its rule relation graph, suggests witness
// inputs for coverage gaps, or compares two mapping tables at the business
// rule level.
//
// The result goes to stdout unless -out names a file. Without -input the
// command writes the chainr spec the table or fragments compile to, as
// indented JSON; with -input it writes the transformed document instead. With
// -hash it writes only the lowercase hexadecimal SHA-256 of the canonical spec
// JSON, which is a stable content hash for build and seed steps. With -explain
// it writes the static rule, lookup and template view of the table as JSON, or
// as text with -text. With -graph it writes the rule relation graph as JSON,
// Mermaid or DOT according to the format value. With -witness it writes
// witness inputs for the rules and lookup entries the fixtures did not cover,
// as JSON, or as text with -text.
// With -before and -after it writes the rule level diff of the two tables as
// JSON, or with -fixtures it replays the fixtures through both tables and
// reports which they exercise and whether their outputs changed; -text writes
// the text summary and -fail-on-diff turns a difference into exit status 1
// after the report is written. With -table and -fixtures alone it replays each
// fixture through the compiled chain and reports one result per fixture, as
// JSON or as text with -text; a fixture whose transform fails is reported in
// its own result and sets exit status 1 after the report is written.
//
// With -error-format json a failure is written to stderr as one JSON object
// carrying a stable code and, when known, the business rule index, the JSON
// path in the table, the lookup table, template or fixture it concerns.
//
// Exit status is 0 on success, 1 when the table or fragments are rejected, a
// fixture or input cannot be decoded, the transform fails, one fixture fails
// in a -fixtures run or -fail-on-diff sees a difference, and 2 when the
// arguments are wrong or a file cannot be read or written.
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
	"github.com/emmansun/golt/mapping"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if buildinfo.Requested(args, "table", "compose", "input", "graph", "fixtures", "before", "after", "out", "error-format") {
		fmt.Fprintf(stdout, "goltmap %s\n", buildinfo.String())
		return 0
	}
	flags := flag.NewFlagSet("goltmap", flag.ContinueOnError)
	var usage bytes.Buffer
	flags.SetOutput(&usage)
	errorFormat := errorreport.Prescan(args)
	fail := func(code string, err error, status int) int {
		errorreport.Write(stderr, "goltmap", errorFormat, code, err)
		return status
	}
	tablePath := flags.String("table", "", "the mapping table to compile")
	composePath := flags.String("compose", "", "a JSON array of mapping table or chainr fragments to combine")
	inputPath := flags.String("input", "", "a document to transform with the table instead of writing the spec")
	hash := flags.Bool("hash", false, "write only the SHA-256 of the canonical spec JSON")
	explain := flags.Bool("explain", false, "write the static rule explanation of the table instead of the generated spec")
	graphFormat := flags.String("graph", "", "write the rule relation graph of the table: json, mermaid or dot")
	witness := flags.Bool("witness", false, "write witness inputs for uncovered rules and lookup entries")
	fixturesPath := flags.String("fixtures", "", "a fixture file or a directory of fixture documents to run or review")
	beforePath := flags.String("before", "", "the earlier mapping table when comparing two tables")
	afterPath := flags.String("after", "", "the later mapping table when comparing two tables")
	text := flags.Bool("text", false, "with -explain, -witness, -fixtures or -before and -after, write a text summary instead of JSON")
	failOnDiff := flags.Bool("fail-on-diff", false, "with -before and -after, exit 1 when the tables differ")
	outPath := flags.String("out", "", "write the result to this file instead of stdout")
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
		fmt.Fprintf(stdout, "goltmap %s\n", buildinfo.String())
		return 0
	}
	diffMode := *beforePath != "" || *afterPath != ""
	explainMode := *explain
	graphMode := *graphFormat != ""
	witnessMode := *witness
	fixtureRunMode := *fixturesPath != "" && !diffMode && !explainMode && !graphMode && !witnessMode
	if diffMode {
		if *beforePath == "" || *afterPath == "" {
			return fail(errorreport.CodeUsage, errors.New("-before and -after must be given together"), 2)
		}
		if *tablePath != "" || *composePath != "" || *inputPath != "" || *hash || explainMode || witnessMode || graphMode {
			return fail(errorreport.CodeUsage, errors.New("-before and -after cannot be combined with -table, -compose, -input, -hash, -explain, -witness or -graph"), 2)
		}
	} else if explainMode {
		if *tablePath == "" || *composePath != "" {
			return fail(errorreport.CodeUsage, errors.New("-explain needs -table and cannot be combined with -compose"), 2)
		}
		if *inputPath != "" || *hash || *failOnDiff || witnessMode || graphMode || *fixturesPath != "" {
			return fail(errorreport.CodeUsage, errors.New("-explain cannot be combined with -input, -hash, -fail-on-diff, -witness, -graph or -fixtures"), 2)
		}
	} else if graphMode {
		if *tablePath == "" || *composePath != "" {
			return fail(errorreport.CodeUsage, errors.New("-graph needs -table and cannot be combined with -compose"), 2)
		}
		if *inputPath != "" || *hash || *failOnDiff || *text || *fixturesPath != "" || witnessMode {
			return fail(errorreport.CodeUsage, errors.New("-graph cannot be combined with -input, -hash, -fail-on-diff, -text, -fixtures or -witness"), 2)
		}
		switch *graphFormat {
		case "json", "mermaid", "dot":
		default:
			return fail(errorreport.CodeUsage, errors.New("-graph must be json, mermaid or dot"), 2)
		}
	} else if witnessMode {
		if *tablePath == "" || *composePath != "" {
			return fail(errorreport.CodeUsage, errors.New("-witness needs -table and cannot be combined with -compose"), 2)
		}
		if *inputPath != "" || *hash || *failOnDiff || graphMode {
			return fail(errorreport.CodeUsage, errors.New("-witness cannot be combined with -input, -hash, -fail-on-diff or -graph"), 2)
		}
	} else if fixtureRunMode {
		if *tablePath == "" || *composePath != "" {
			return fail(errorreport.CodeUsage, errors.New("-fixtures needs -table and cannot be combined with -compose"), 2)
		}
		if *inputPath != "" || *hash || *failOnDiff {
			return fail(errorreport.CodeUsage, errors.New("-fixtures cannot be combined with -input, -hash or -fail-on-diff"), 2)
		}
	} else {
		if *text {
			return fail(errorreport.CodeUsage, errors.New("-text needs -explain, -witness, -fixtures or -before and -after"), 2)
		}
		if *failOnDiff {
			return fail(errorreport.CodeUsage, errors.New("-fail-on-diff needs -before and -after"), 2)
		}
		if (*tablePath == "") == (*composePath == "") {
			return fail(errorreport.CodeUsage, errors.New("give exactly one of -table and -compose"), 2)
		}
		if *hash && *inputPath != "" {
			return fail(errorreport.CodeUsage, errors.New("-hash cannot be combined with -input"), 2)
		}
	}
	if flags.NArg() != 0 {
		return fail(errorreport.CodeUsage, fmt.Errorf("unexpected argument %q", flags.Arg(0)), 2)
	}

	if diffMode {
		before, err := os.ReadFile(*beforePath)
		if err != nil {
			return fail(errorreport.CodeIO, err, 2)
		}
		after, err := os.ReadFile(*afterPath)
		if err != nil {
			return fail(errorreport.CodeIO, err, 2)
		}
		if *fixturesPath != "" {
			fixtures, err := loadFixtures(*fixturesPath)
			if err != nil {
				return fail(fixtureErrorCode(err), err, fixtureExitCode(err))
			}
			report, err := mapping.AffectedFixturesJSON(before, after, fixtures)
			if err != nil {
				return fail(errorreport.CodeMapping, err, 1)
			}
			if *text {
				if err := writeText(*outPath, report.Text(), stdout); err != nil {
					return fail(errorreport.CodeIO, err, 2)
				}
			} else if err := writeJSON(*outPath, report, stdout); err != nil {
				return fail(errorreport.CodeIO, err, 2)
			}
			if *failOnDiff && !report.Equal {
				return 1
			}
			return 0
		}
		result, err := mapping.DiffJSON(before, after)
		if err != nil {
			return fail(errorreport.CodeMapping, err, 1)
		}
		if *text {
			if err := writeText(*outPath, result.Text(), stdout); err != nil {
				return fail(errorreport.CodeIO, err, 2)
			}
		} else if err := writeJSON(*outPath, result, stdout); err != nil {
			return fail(errorreport.CodeIO, err, 2)
		}
		if *failOnDiff && !result.Equal {
			return 1
		}
		return 0
	}

	if explainMode {
		source, err := os.ReadFile(*tablePath)
		if err != nil {
			return fail(errorreport.CodeIO, err, 2)
		}
		explanation, err := mapping.ExplainJSON(source)
		if err != nil {
			return fail(errorreport.CodeMapping, err, 1)
		}
		if *text {
			if err := writeText(*outPath, explanation.Text(), stdout); err != nil {
				return fail(errorreport.CodeIO, err, 2)
			}
		} else if err := writeJSON(*outPath, explanation, stdout); err != nil {
			return fail(errorreport.CodeIO, err, 2)
		}
		return 0
	}

	if graphMode {
		source, err := os.ReadFile(*tablePath)
		if err != nil {
			return fail(errorreport.CodeIO, err, 2)
		}
		graph, err := mapping.GraphJSON(source)
		if err != nil {
			return fail(errorreport.CodeMapping, err, 1)
		}
		switch *graphFormat {
		case "mermaid":
			err = writeText(*outPath, graph.Mermaid(), stdout)
		case "dot":
			err = writeText(*outPath, graph.DOT(), stdout)
		default:
			err = writeJSON(*outPath, graph, stdout)
		}
		if err != nil {
			return fail(errorreport.CodeIO, err, 2)
		}
		return 0
	}

	if witnessMode {
		source, err := os.ReadFile(*tablePath)
		if err != nil {
			return fail(errorreport.CodeIO, err, 2)
		}
		var fixtures []mapping.Fixture
		if *fixturesPath != "" {
			fixtures, err = loadFixtures(*fixturesPath)
			if err != nil {
				return fail(fixtureErrorCode(err), err, fixtureExitCode(err))
			}
		}
		report, err := mapping.WitnessesJSON(source, fixtures)
		if err != nil {
			return fail(errorreport.CodeMapping, err, 1)
		}
		if *text {
			if err := writeText(*outPath, report.Text(), stdout); err != nil {
				return fail(errorreport.CodeIO, err, 2)
			}
		} else if err := writeJSON(*outPath, report, stdout); err != nil {
			return fail(errorreport.CodeIO, err, 2)
		}
		return 0
	}

	if fixtureRunMode {
		source, err := os.ReadFile(*tablePath)
		if err != nil {
			return fail(errorreport.CodeIO, err, 2)
		}
		fixtures, err := loadFixtures(*fixturesPath)
		if err != nil {
			return fail(fixtureErrorCode(err), err, fixtureExitCode(err))
		}
		report, err := mapping.RunFixturesJSON(source, fixtures)
		if err != nil {
			return fail(errorreport.CodeMapping, err, 1)
		}
		if *text {
			if err := writeText(*outPath, report.Text(), stdout); err != nil {
				return fail(errorreport.CodeIO, err, 2)
			}
		} else if err := writeJSON(*outPath, report, stdout); err != nil {
			return fail(errorreport.CodeIO, err, 2)
		}
		for _, result := range report.Results {
			if !result.OK {
				return 1
			}
		}
		return 0
	}

	sourcePath := *tablePath
	if *composePath != "" {
		sourcePath = *composePath
	}
	source, err := os.ReadFile(sourcePath)
	if err != nil {
		return fail(errorreport.CodeIO, err, 2)
	}
	composing := *composePath != ""
	compileSpec := func() (*golt.Array, error) {
		if composing {
			spec, _, err := mapping.ComposeJSON(source)
			return spec, err
		}
		return mapping.CompileJSON(source)
	}
	compileChain := func() (*golt.Chainr, error) {
		if composing {
			_, chain, err := mapping.ComposeJSON(source)
			return chain, err
		}
		return mapping.ChainJSON(source)
	}

	if *hash {
		spec, err := compileSpec()
		if err != nil {
			return fail(errorreport.CodeMapping, err, 1)
		}
		digest, err := golt.CanonicalHash(spec)
		if err != nil {
			return fail(errorreport.CodeInternal, err, 1)
		}
		if err := writeText(*outPath, digest+"\n", stdout); err != nil {
			return fail(errorreport.CodeIO, err, 2)
		}
		return 0
	}

	var result any
	if *inputPath == "" {
		spec, err := compileSpec()
		if err != nil {
			return fail(errorreport.CodeMapping, err, 1)
		}
		result = spec
	} else {
		chain, err := compileChain()
		if err != nil {
			return fail(errorreport.CodeMapping, err, 1)
		}
		input, err := os.ReadFile(*inputPath)
		if err != nil {
			return fail(errorreport.CodeIO, err, 2)
		}
		document, err := golt.Decode(input)
		if err != nil {
			return fail(errorreport.CodeDecode, err, 1)
		}
		transformed, err := chain.Transform(document, nil)
		if err != nil {
			return fail(errorreport.CodeTransform, err, 1)
		}
		result = transformed
	}

	if err := writeJSON(*outPath, result, stdout); err != nil {
		return fail(errorreport.CodeIO, err, 2)
	}
	return 0
}

// fixtureErrorCode names the failure code of a loadFixtures error: a fixture
// document that could not be decoded is a decode error, anything else is I/O.
func fixtureErrorCode(err error) string {
	var decodeErr *fixtureDecodeError
	if errors.As(err, &decodeErr) {
		return errorreport.CodeDecode
	}
	return errorreport.CodeIO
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
