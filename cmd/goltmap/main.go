// Command goltmap compiles a mapping table into a chainr spec, or runs the
// table over one document.
//
// The result goes to stdout unless -out names a file. Without -input the
// command writes the chainr spec the table compiles to, as indented JSON; with
// -input it writes the transformed document instead.
//
// Exit status is 0 on success, 1 when the table is rejected, the input cannot
// be decoded or the transform fails, and 2 when the arguments are wrong or a
// file cannot be read or written.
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
	tablePath := flags.String("table", "", "the mapping table to compile (required)")
	inputPath := flags.String("input", "", "a document to transform with the table instead of writing the spec")
	outPath := flags.String("out", "", "write the result to this file instead of stdout")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *tablePath == "" {
		fmt.Fprintln(stderr, "goltmap: -table is required")
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintf(stderr, "goltmap: unexpected argument %q\n", flags.Arg(0))
		return 2
	}

	table, err := os.ReadFile(*tablePath)
	if err != nil {
		fmt.Fprintln(stderr, "goltmap:", err)
		return 2
	}

	var result any
	if *inputPath == "" {
		spec, err := mapping.CompileJSON(table)
		if err != nil {
			fmt.Fprintln(stderr, "goltmap:", err)
			return 1
		}
		result = spec
	} else {
		chain, err := mapping.ChainJSON(table)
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
