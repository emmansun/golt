// Command goltdiff measures golt against the golden corpus and reports every
// difference.
//
// The JSON report goes to stdout unless -out names a file. The human summary
// goes to stderr, so the report can be piped somewhere without it in the way.
//
// Exit status is 0 when nothing mismatched, 1 when something did, and 2 when the
// corpus could not be read or the report could not be written. Unimplemented
// records are not failures: not having built an operation yet is not the same as
// getting it wrong. They are counted, and they keep the numbers honest.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/golden"
	"github.com/emmansun/golt/internal/harness"
)

func main() {
	os.Exit(run())
}

func run() int {
	goldenPath := flag.String("golden", "testdata/golden.jsonl", "the corpus to run")
	outPath := flag.String("out", "", "write the JSON report to this file instead of stdout")
	verbose := flag.Bool("v", false, "list every record that did not pass")
	maxDiffs := flag.Int("maxdiffs", 20, "how many differences to record per record")
	flag.Parse()

	records, err := golden.Load(*goldenPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "goltdiff:", err)
		return 2
	}

	// The corpus contains one fixture whose spec calls functions its own Java
	// test installs, so the measurement installs them too.
	harness.InstallFixtureFunctions()

	report := harness.Run(records, harness.RegistryProducer(golt.StandardRegistry()), harness.Options{MaxDiffs: *maxDiffs})
	report.Golden = *goldenPath

	if err := writeReport(*outPath, report); err != nil {
		fmt.Fprintln(os.Stderr, "goltdiff:", err)
		return 2
	}
	summarize(os.Stderr, report, *verbose)

	if report.Totals.Mismatch > 0 {
		return 1
	}
	return 0
}

func writeReport(path string, report *harness.Report) error {
	if path == "" {
		return encode(os.Stdout, report)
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

func encode(w io.Writer, report *harness.Report) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(report)
}

func summarize(w io.Writer, report *harness.Report, verbose bool) {
	totals := report.Totals
	fmt.Fprintf(w, "%s: %d records, %d pass, %d mismatch, %d unimplemented\n",
		report.Golden, totals.Records, totals.Pass, totals.Mismatch, totals.Unimplemented)

	ops := make([]string, 0, len(report.ByOp))
	for op := range report.ByOp {
		ops = append(ops, op)
	}
	sort.Strings(ops)
	if len(ops) > 1 {
		for _, op := range ops {
			totals := report.ByOp[op]
			fmt.Fprintf(w, "  %-24s %4d records %4d pass %4d mismatch %4d unimplemented\n",
				op, totals.Records, totals.Pass, totals.Mismatch, totals.Unimplemented)
		}
	}

	if totals.Records > 0 && totals.Unimplemented == totals.Records {
		fmt.Fprintln(w, "note: no operation is implemented yet, so every record is unimplemented")
	}

	if !verbose {
		return
	}
	for _, result := range report.Results {
		if result.Status != harness.Pass {
			printResult(w, result)
		}
	}
}

func printResult(w io.Writer, result *harness.Result) {
	if result.Status == harness.Unimplemented {
		fmt.Fprintf(w, "unimplemented  %s\n", result.ID)
		return
	}
	fmt.Fprintf(w, "MISMATCH  %s  (%s)\n", result.ID, result.Mismatch)
	if result.Error != nil {
		fmt.Fprintf(w, "    golt failed in %s: %s\n", result.Error.Phase, result.Error.Message)
	}
	if result.Want != nil {
		fmt.Fprintf(w, "    reference failed in %s: %s\n", result.Want.Phase, result.Want.Message)
	}
	for _, d := range result.Diffs {
		fmt.Fprintf(w, "    %s  %s\n        want %s\n        got  %s\n", d.Path, d.Kind, d.Want, d.Got)
	}
	if result.DiffsTruncated {
		fmt.Fprintln(w, "    (further differences not shown)")
	}
}
