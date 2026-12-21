// Command goltmap compiles a mapping table into a chainr spec, composes
// fragments into one spec, or runs a compiled chain over one document.
//
// The result goes to stdout unless -out names a file. Without -input the
// command writes the chainr spec the table or fragments compile to, as
// indented JSON; with -input it writes the transformed document instead. With
// -hash it writes only the lowercase hexadecimal SHA-256 of the canonical spec
// JSON, which is a stable content hash for build and seed steps.
//
// Exit status is 0 on success, 1 when the table or fragments are rejected, the
// input cannot be decoded or the transform fails, and 2 when the arguments are
// wrong or a file cannot be read or written.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/emmansun/golt"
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
	outPath := flags.String("out", "", "write the result to this file instead of stdout")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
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
	if flags.NArg() != 0 {
		fmt.Fprintf(stderr, "goltmap: unexpected argument %q\n", flags.Arg(0))
		return 2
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
