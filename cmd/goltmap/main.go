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
// after the report is written.
//
// Exit status is 0 on success, 1 when the table or fragments are rejected, a
// fixture or input cannot be decoded, the transform fails or -fail-on-diff
// sees a difference, and 2 when the arguments are wrong or a file cannot be
// read or written.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/buildinfo"
	"github.com/emmansun/golt/mapping"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("goltmap", flag.ContinueOnError)
	flags.SetOutput(stderr)
	tablePath := flags.String("table", "", "the mapping table to compile")
	composePath := flags.String("compose", "", "a JSON array of mapping table or chainr fragments to combine")
	inputPath := flags.String("input", "", "a document to transform with the table instead of writing the spec")
	hash := flags.Bool("hash", false, "write only the SHA-256 of the canonical spec JSON")
	explain := flags.Bool("explain", false, "write the static rule explanation of the table instead of the generated spec")
	graphFormat := flags.String("graph", "", "write the rule relation graph of the table: json, mermaid or dot")
	witness := flags.Bool("witness", false, "write witness inputs for uncovered rules and lookup entries")
	fixturesPath := flags.String("fixtures", "", "a fixture file or a directory of fixture documents")
	beforePath := flags.String("before", "", "the earlier mapping table when comparing two tables")
	afterPath := flags.String("after", "", "the later mapping table when comparing two tables")
	text := flags.Bool("text", false, "with -explain, -witness or -before and -after, write a text summary instead of JSON")
	failOnDiff := flags.Bool("fail-on-diff", false, "with -before and -after, exit 1 when the tables differ")
	outPath := flags.String("out", "", "write the result to this file instead of stdout")
	version := flags.Bool("version", false, "print the version and exit")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *version {
		fmt.Fprintf(stdout, "goltmap %s\n", buildinfo.String())
		return 0
	}
	diffMode := *beforePath != "" || *afterPath != ""
	explainMode := *explain
	graphMode := *graphFormat != ""
	witnessMode := *witness
	if diffMode {
		if *beforePath == "" || *afterPath == "" {
			fmt.Fprintln(stderr, "goltmap: -before and -after must be given together")
			return 2
		}
		if *tablePath != "" || *composePath != "" || *inputPath != "" || *hash || explainMode || witnessMode || graphMode {
			fmt.Fprintln(stderr, "goltmap: -before and -after cannot be combined with -table, -compose, -input, -hash, -explain, -witness or -graph")
			return 2
		}
	} else if explainMode {
		if *tablePath == "" || *composePath != "" {
			fmt.Fprintln(stderr, "goltmap: -explain needs -table and cannot be combined with -compose")
			return 2
		}
		if *inputPath != "" || *hash || *failOnDiff || witnessMode || graphMode {
			fmt.Fprintln(stderr, "goltmap: -explain cannot be combined with -input, -hash, -fail-on-diff, -witness or -graph")
			return 2
		}
		if *fixturesPath != "" {
			fmt.Fprintln(stderr, "goltmap: -fixtures needs -witness or -before and -after")
			return 2
		}
	} else if graphMode {
		if *tablePath == "" || *composePath != "" {
			fmt.Fprintln(stderr, "goltmap: -graph needs -table and cannot be combined with -compose")
			return 2
		}
		if *inputPath != "" || *hash || *failOnDiff || *text || *fixturesPath != "" || witnessMode {
			fmt.Fprintln(stderr, "goltmap: -graph cannot be combined with -input, -hash, -fail-on-diff, -text, -fixtures or -witness")
			return 2
		}
		switch *graphFormat {
		case "json", "mermaid", "dot":
		default:
			fmt.Fprintln(stderr, "goltmap: -graph must be json, mermaid or dot")
			return 2
		}
	} else if witnessMode {
		if *tablePath == "" || *composePath != "" {
			fmt.Fprintln(stderr, "goltmap: -witness needs -table and cannot be combined with -compose")
			return 2
		}
		if *inputPath != "" || *hash || *failOnDiff || graphMode {
			fmt.Fprintln(stderr, "goltmap: -witness cannot be combined with -input, -hash, -fail-on-diff or -graph")
			return 2
		}
	} else {
		if *text {
			fmt.Fprintln(stderr, "goltmap: -text needs -explain, -witness or -before and -after")
			return 2
		}
		if *failOnDiff {
			fmt.Fprintln(stderr, "goltmap: -fail-on-diff needs -before and -after")
			return 2
		}
		if *fixturesPath != "" {
			fmt.Fprintln(stderr, "goltmap: -fixtures needs -witness or -before and -after")
			return 2
		}
		if (*tablePath == "") == (*composePath == "") {
			fmt.Fprintln(stderr, "goltmap: give exactly one of -table and -compose")
			return 2
		}
		if *hash && *inputPath != "" {
			fmt.Fprintln(stderr, "goltmap: -hash cannot be combined with -input")
			return 2
		}
	}
	if flags.NArg() != 0 {
		fmt.Fprintf(stderr, "goltmap: unexpected argument %q\n", flags.Arg(0))
		return 2
	}

	if diffMode {
		before, err := os.ReadFile(*beforePath)
		if err != nil {
			fmt.Fprintln(stderr, "goltmap:", err)
			return 2
		}
		after, err := os.ReadFile(*afterPath)
		if err != nil {
			fmt.Fprintln(stderr, "goltmap:", err)
			return 2
		}
		if *fixturesPath != "" {
			fixtures, err := loadFixtures(*fixturesPath)
			if err != nil {
				fmt.Fprintln(stderr, "goltmap:", err)
				return fixtureExitCode(err)
			}
			report, err := mapping.AffectedFixturesJSON(before, after, fixtures)
			if err != nil {
				fmt.Fprintln(stderr, "goltmap:", err)
				return 1
			}
			if *text {
				if err := writeText(*outPath, report.Text(), stdout); err != nil {
					fmt.Fprintln(stderr, "goltmap:", err)
					return 2
				}
			} else if err := writeJSON(*outPath, report, stdout); err != nil {
				fmt.Fprintln(stderr, "goltmap:", err)
				return 2
			}
			if *failOnDiff && !report.Equal {
				return 1
			}
			return 0
		}
		result, err := mapping.DiffJSON(before, after)
		if err != nil {
			fmt.Fprintln(stderr, "goltmap:", err)
			return 1
		}
		if *text {
			if err := writeText(*outPath, result.Text(), stdout); err != nil {
				fmt.Fprintln(stderr, "goltmap:", err)
				return 2
			}
		} else if err := writeJSON(*outPath, result, stdout); err != nil {
			fmt.Fprintln(stderr, "goltmap:", err)
			return 2
		}
		if *failOnDiff && !result.Equal {
			return 1
		}
		return 0
	}

	if explainMode {
		source, err := os.ReadFile(*tablePath)
		if err != nil {
			fmt.Fprintln(stderr, "goltmap:", err)
			return 2
		}
		explanation, err := mapping.ExplainJSON(source)
		if err != nil {
			fmt.Fprintln(stderr, "goltmap:", err)
			return 1
		}
		if *text {
			if err := writeText(*outPath, explanation.Text(), stdout); err != nil {
				fmt.Fprintln(stderr, "goltmap:", err)
				return 2
			}
		} else if err := writeJSON(*outPath, explanation, stdout); err != nil {
			fmt.Fprintln(stderr, "goltmap:", err)
			return 2
		}
		return 0
	}

	if graphMode {
		source, err := os.ReadFile(*tablePath)
		if err != nil {
			fmt.Fprintln(stderr, "goltmap:", err)
			return 2
		}
		graph, err := mapping.GraphJSON(source)
		if err != nil {
			fmt.Fprintln(stderr, "goltmap:", err)
			return 1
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
			fmt.Fprintln(stderr, "goltmap:", err)
			return 2
		}
		return 0
	}

	if witnessMode {
		source, err := os.ReadFile(*tablePath)
		if err != nil {
			fmt.Fprintln(stderr, "goltmap:", err)
			return 2
		}
		var fixtures []mapping.Fixture
		if *fixturesPath != "" {
			fixtures, err = loadFixtures(*fixturesPath)
			if err != nil {
				fmt.Fprintln(stderr, "goltmap:", err)
				return fixtureExitCode(err)
			}
		}
		report, err := mapping.WitnessesJSON(source, fixtures)
		if err != nil {
			fmt.Fprintln(stderr, "goltmap:", err)
			return 1
		}
		if *text {
			if err := writeText(*outPath, report.Text(), stdout); err != nil {
				fmt.Fprintln(stderr, "goltmap:", err)
				return 2
			}
		} else if err := writeJSON(*outPath, report, stdout); err != nil {
			fmt.Fprintln(stderr, "goltmap:", err)
			return 2
		}
		return 0
	}

	sourcePath := *tablePath
	if *composePath != "" {
		sourcePath = *composePath
	}
	source, err := os.ReadFile(sourcePath)
	if err != nil {
		fmt.Fprintln(stderr, "goltmap:", err)
		return 2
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
			fmt.Fprintln(stderr, "goltmap:", err)
			return 1
		}
		digest, err := golt.CanonicalHash(spec)
		if err != nil {
			fmt.Fprintln(stderr, "goltmap:", err)
			return 1
		}
		if err := writeText(*outPath, digest+"\n", stdout); err != nil {
			fmt.Fprintln(stderr, "goltmap:", err)
			return 2
		}
		return 0
	}

	var result any
	if *inputPath == "" {
		spec, err := compileSpec()
		if err != nil {
			fmt.Fprintln(stderr, "goltmap:", err)
			return 1
		}
		result = spec
	} else {
		chain, err := compileChain()
		if err != nil {
			fmt.Fprintln(stderr, "goltmap:", err)
			return 1
		}
		input, err := os.ReadFile(*inputPath)
		if err != nil {
			fmt.Fprintln(stderr, "goltmap:", err)
			return 2
		}
		document, err := golt.Decode(input)
		if err != nil {
			fmt.Fprintln(stderr, "goltmap:", err)
			return 1
		}
		transformed, err := chain.Transform(document, nil)
		if err != nil {
			fmt.Fprintln(stderr, "goltmap:", err)
			return 1
		}
		result = transformed
	}

	if err := writeJSON(*outPath, result, stdout); err != nil {
		fmt.Fprintln(stderr, "goltmap:", err)
		return 2
	}
	return 0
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
