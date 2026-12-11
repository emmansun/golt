package golt_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"reflect"
	"testing"

	"github.com/emmansun/golt"
)

// The corpus is written by tools/goldengen/JsonGen, which reads each source with
// the reference implementation's own JsonUtils. It answers one question: may a
// spec file carry comments, and where exactly does a comment start and end. The
// reference's answer is the record, exception included.
const jsonCorpusPath = "testdata/json.jsonl"

// jsonCorpusRecords is the count the committed file holds, asserted so that a
// regenerated corpus that lost records cannot pass for one that has them.
const jsonCorpusRecords = 34

type jsonRecord struct {
	ID      string          `json:"id"`
	Fixture string          `json:"fixture"`
	Source  string          `json:"source"`
	Result  json.RawMessage `json:"result"`
	Error   string          `json:"error"`
}

func TestTheJSONCorpus(t *testing.T) {
	records := readJSONCorpus(t)
	if len(records) != jsonCorpusRecords {
		t.Fatalf("the corpus holds %d records, want %d", len(records), jsonCorpusRecords)
	}

	commented, fixtures := 0, 0
	for _, record := range records {
		if record.Fixture != "" {
			fixtures++
			commented++
		} else if record.ID != "" && record.Source != "" && containsComment(record.Source) {
			commented++
		}

		t.Run(record.ID, func(t *testing.T) {
			got, err := golt.Decode([]byte(record.Source))

			if record.Error != "" {
				// The reference threw. The kind of failure is golt's to choose,
				// so only the verdict is compared.
				if err == nil {
					t.Fatalf("the reference threw %s, and this answered %s", record.Error, render(got))
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			want, err := golt.Decode(record.Result)
			if err != nil {
				t.Fatalf("the record's result does not decode: %v", err)
			}
			if !sameJSON(got, want) {
				t.Fatalf("got %s, want %s", render(got), render(want))
			}
		})
	}

	// The point of the corpus is that the syntax is used, not merely allowed: if
	// a regeneration ever drops the commented sources there is nothing left to
	// prove, and this test should say so rather than stay green.
	if commented < 10 || fixtures != 4 {
		t.Fatalf("the corpus holds %d commented sources and %d fixtures, want at least 10 and exactly 4", commented, fixtures)
	}
}

// sameJSON compares documents the way the corpus means them: member order is not
// part of a document's identity, array order is, and a number is its value. The
// last point is deliberate: golt keeps the literal (1e2) where Jackson writes
// the double it parsed (100.0), and that is a rendering difference the corpus
// must not report as a reading difference.
func sameJSON(got, want any) bool {
	switch got := got.(type) {
	case *golt.Object:
		want, ok := want.(*golt.Object)
		if !ok || got.Len() != want.Len() {
			return false
		}
		for _, key := range got.Keys() {
			gotValue, _ := got.Get(key)
			wantValue, ok := want.Get(key)
			if !ok || !sameJSON(gotValue, wantValue) {
				return false
			}
		}
		return true
	case *golt.Array:
		want, ok := want.(*golt.Array)
		if !ok || got.Len() != want.Len() {
			return false
		}
		for index := 0; index < got.Len(); index++ {
			gotItem, _ := got.At(index)
			wantItem, _ := want.At(index)
			if !sameJSON(gotItem, wantItem) {
				return false
			}
		}
		return true
	case json.Number:
		want, ok := want.(json.Number)
		return ok && sameNumber(got.String(), want.String())
	default:
		return reflect.DeepEqual(got, want)
	}
}

// sameNumber compares two JSON number literals by value, so that 100 and 1e2 are
// one number. Both are exact decimals, and big.Rat reads both spellings.
func sameNumber(got, want string) bool {
	gotRat, gotOK := new(big.Rat).SetString(got)
	wantRat, wantOK := new(big.Rat).SetString(want)
	if !gotOK || !wantOK {
		return got == want
	}
	return gotRat.Cmp(wantRat) == 0
}

func render(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprintf("%v", value)
	}
	return string(encoded)
}

// containsComment reports whether s holds a comment outside a string. It is only
// used to count the corpus, so it can be simple: a "//" or "/*" that no quote
// precedes on its line.
func containsComment(s string) bool {
	inString, escaped := false, false
	for index := 0; index+1 < len(s); index++ {
		switch {
		case escaped:
			escaped = false
		case s[index] == '\\' && inString:
			escaped = true
		case s[index] == '"':
			inString = !inString
		case !inString && s[index] == '/' && (s[index+1] == '/' || s[index+1] == '*'):
			return true
		}
	}
	return false
}

func readJSONCorpus(t *testing.T) []jsonRecord {
	t.Helper()
	file, err := os.Open(jsonCorpusPath)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	var records []jsonRecord
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var record jsonRecord
		if err := json.Unmarshal(line, &record); err != nil {
			t.Fatalf("record %d: %v", len(records)+1, err)
		}
		records = append(records, record)
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	return records
}
