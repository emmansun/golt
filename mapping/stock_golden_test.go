package mapping

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/diff"
)

// The stock corpus is written by tools/goldengen/StockGen from the synthetic
// tables in mapping/testdata/stock_cases.json: each record holds the table,
// the spec mapping.Compile produced for it, an input document and the output
// the Java reference implementation produced for that spec. Replaying it
// checks both that the compiler still emits the frozen spec and that golt
// transforms the document the way JOLT does.
const stockGoldenPath = "../testdata/stock.jsonl"

// stockGoldenRecords is the count the committed file holds, asserted so that a
// regenerated corpus that lost records cannot pass for one that has them.
const stockGoldenRecords = 117

type stockGoldenRecord struct {
	ID       string          `json:"id"`
	Op       string          `json:"op"`
	Fixture  string          `json:"fixture"`
	Input    json.RawMessage `json:"input"`
	Table    json.RawMessage `json:"table"`
	Spec     json.RawMessage `json:"spec"`
	Expected json.RawMessage `json:"expected"`
}

func TestStockGolden(t *testing.T) {
	records := loadStockGolden(t)
	for _, record := range records {
		record := record
		t.Run(record.ID, func(t *testing.T) {
			compiled, err := CompileJSON(record.Table)
			if err != nil {
				t.Fatalf("CompileJSON: %v", err)
			}
			compiledJSON, err := golt.CanonicalJSON(compiled)
			if err != nil {
				t.Fatal(err)
			}
			frozenValue, err := golt.Decode(record.Spec)
			if err != nil {
				t.Fatalf("frozen spec: %v", err)
			}
			frozenJSON, err := golt.CanonicalJSON(frozenValue)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(compiledJSON, frozenJSON) {
				t.Fatalf("compiled spec differs from the frozen spec\n  got: %s\n want: %s", compiledJSON, frozenJSON)
			}
			wantValue, err := golt.Decode(record.Expected)
			if err != nil {
				t.Fatalf("expected output: %v", err)
			}

			chain, err := ChainJSON(record.Table)
			if err != nil {
				t.Fatalf("ChainJSON: %v", err)
			}
			input, err := golt.Decode(record.Input)
			if err != nil {
				t.Fatalf("input: %v", err)
			}
			got, err := chain.Transform(input, nil)
			if err != nil {
				t.Fatalf("transform from table: %v", err)
			}
			checkStockOutput(t, "chain from table", wantValue, got)

			frozenChain, err := golt.Chain(frozenValue)
			if err != nil {
				t.Fatalf("golt.Chain(frozen spec): %v", err)
			}
			specInput, err := golt.Decode(record.Input)
			if err != nil {
				t.Fatalf("input: %v", err)
			}
			got, err = frozenChain.Transform(specInput, nil)
			if err != nil {
				t.Fatalf("transform from frozen spec: %v", err)
			}
			checkStockOutput(t, "chain from frozen spec", wantValue, got)
		})
	}
}

func loadStockGolden(t *testing.T) []stockGoldenRecord {
	t.Helper()
	f, err := os.Open(stockGoldenPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	var records []stockGoldenRecord
	seen := make(map[string]bool)
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64<<10), 8<<20)
	for line := 1; scanner.Scan(); line++ {
		data := bytes.TrimSpace(scanner.Bytes())
		if len(data) == 0 {
			continue
		}
		var record stockGoldenRecord
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&record); err != nil {
			t.Fatalf("%s:%d: %v", stockGoldenPath, line, err)
		}
		switch {
		case record.ID == "":
			t.Fatalf("%s:%d: record without an id", stockGoldenPath, line)
		case seen[record.ID]:
			t.Fatalf("%s:%d: duplicate id %q", stockGoldenPath, line, record.ID)
		case record.Op != "chainr":
			t.Fatalf("%s:%d: %s: op is %q, want chainr", stockGoldenPath, line, record.ID, record.Op)
		case record.Fixture == "":
			t.Fatalf("%s:%d: %s: record without a fixture", stockGoldenPath, line, record.ID)
		case len(bytes.TrimSpace(record.Input)) == 0 || len(bytes.TrimSpace(record.Table)) == 0 ||
			len(bytes.TrimSpace(record.Spec)) == 0 || len(bytes.TrimSpace(record.Expected)) == 0:
			t.Fatalf("%s:%d: %s: record is missing input, table, spec or expected", stockGoldenPath, line, record.ID)
		}
		seen[record.ID] = true
		records = append(records, record)
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if len(records) != stockGoldenRecords {
		t.Fatalf("the corpus holds %d records, want %d", len(records), stockGoldenRecords)
	}
	return records
}

func checkStockOutput(t *testing.T, form string, want, got any) {
	t.Helper()
	diffs := diff.Compare(want, got)
	if len(diffs) == 0 {
		return
	}
	gotJSON, _ := golt.CanonicalJSON(got)
	wantJSON, _ := golt.CanonicalJSON(want)
	t.Errorf("%s output differs from the reference implementation (%d differences)\n  got: %s\n want: %s\n%v",
		form, len(diffs), gotJSON, wantJSON, diffs)
}
