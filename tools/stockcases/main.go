// Command stockcases compiles the synthetic stock-mode mapping tables in
// mapping/testdata/stock_cases.json into chainr specs, one JSON record per
// input document. The result is the case file StockGen hands to the reference
// implementation; it is an intermediate file, not a committed corpus.
//
// Usage:
//
//	go run ./tools/stockcases -in mapping/testdata/stock_cases.json -out tools/goldengen/target/stock-cases.jsonl
//
// The source document is an array of case objects:
//
//	{"id": "<case>", "table": {<mapping table>}, "inputs": [{"id": "<input>", "input": <document>}]}
//
// Each output record carries the table, the input and the compiled spec, so
// StockGen can run the spec and write the expected output beside them. Every
// table must use "mode": "stock": a runtime lookup calls a golt function the
// reference implementation does not know.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/mapping"
)

type caseInput struct {
	ID    string          `json:"id"`
	Input json.RawMessage `json:"input"`
}

type stockCase struct {
	ID     string          `json:"id"`
	Table  json.RawMessage `json:"table"`
	Inputs []caseInput     `json:"inputs"`
}

type stockRecord struct {
	ID      string          `json:"id"`
	Op      string          `json:"op"`
	Fixture string          `json:"fixture"`
	Input   json.RawMessage `json:"input"`
	Table   json.RawMessage `json:"table"`
	Spec    json.RawMessage `json:"spec"`
}

func main() {
	inPath := flag.String("in", "", "the stock case source file")
	outPath := flag.String("out", "", "the case file to write")
	flag.Parse()
	if *inPath == "" || *outPath == "" || flag.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "usage: stockcases -in <cases.json> -out <cases.jsonl>")
		os.Exit(2)
	}
	if err := run(*inPath, *outPath); err != nil {
		fmt.Fprintln(os.Stderr, "stockcases:", err)
		os.Exit(1)
	}
}

func run(inPath, outPath string) error {
	data, err := os.ReadFile(inPath)
	if err != nil {
		return err
	}
	var cases []stockCase
	if err := json.Unmarshal(data, &cases); err != nil {
		return fmt.Errorf("reading %s: %w", inPath, err)
	}
	if len(cases) == 0 {
		return fmt.Errorf("%s holds no cases", inPath)
	}
	seen := make(map[string]bool)
	var out bytes.Buffer
	records := 0
	for _, item := range cases {
		if item.ID == "" {
			return fmt.Errorf("%s: a case has no id", inPath)
		}
		if seen[item.ID] {
			return fmt.Errorf("%s: duplicate case id %q", inPath, item.ID)
		}
		seen[item.ID] = true
		if len(item.Inputs) == 0 {
			return fmt.Errorf("%s: case %q has no inputs", inPath, item.ID)
		}
		if err := requireStockMode(item.Table); err != nil {
			return fmt.Errorf("case %q: %w", item.ID, err)
		}
		spec, err := mapping.CompileJSON(item.Table)
		if err != nil {
			return fmt.Errorf("case %q: %w", item.ID, err)
		}
		encodedSpec, err := golt.CanonicalJSON(spec)
		if err != nil {
			return fmt.Errorf("case %q: %w", item.ID, err)
		}
		seenInputs := make(map[string]bool)
		for _, input := range item.Inputs {
			if input.ID == "" {
				return fmt.Errorf("case %q: an input has no id", item.ID)
			}
			if seenInputs[input.ID] {
				return fmt.Errorf("case %q: duplicate input id %q", item.ID, input.ID)
			}
			seenInputs[input.ID] = true
			if len(bytes.TrimSpace(input.Input)) == 0 {
				return fmt.Errorf("case %q input %q has no input document", item.ID, input.ID)
			}
			line, err := json.Marshal(stockRecord{
				ID:      item.ID + "/" + input.ID,
				Op:      "chainr",
				Fixture: "stock/" + item.ID,
				Input:   input.Input,
				Table:   item.Table,
				Spec:    encodedSpec,
			})
			if err != nil {
				return fmt.Errorf("case %q input %q: %w", item.ID, input.ID, err)
			}
			out.Write(line)
			out.WriteByte('\n')
			records++
		}
	}
	if err := os.WriteFile(outPath, out.Bytes(), 0o600); err != nil {
		return err
	}
	fmt.Printf("wrote %d cases from %d tables to %s\n", records, len(cases), outPath)
	return nil
}

func requireStockMode(raw json.RawMessage) error {
	decoded, err := golt.Decode(raw)
	if err != nil {
		return fmt.Errorf("decoding table: %w", err)
	}
	table, ok := decoded.(*golt.Object)
	if !ok {
		return fmt.Errorf("the table is not an object")
	}
	mode, _ := table.Get("mode")
	if mode != "stock" {
		return fmt.Errorf(`the table must set "mode": "stock", got %v`, mode)
	}
	return nil
}
