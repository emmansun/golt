package utils_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/utils"
)

// The corpus is written by tools/goldengen/UtilsGen, which calls JoltUtils over
// a spread of documents and paths. It is the machine version of the cases the
// reference's own test classes assert, and it can say things they cannot: a path
// that is a Double, a call that throws, a document that is only nulls.
const utilsCorpusPath = "../testdata/utils.jsonl"

// utilsCorpusRecords is the count the committed file holds. It is asserted so
// that a regenerated corpus that lost records cannot pass for one that has them.
const utilsCorpusRecords = 1108

type utilsRecord struct {
	Call    string            `json:"call"`
	Source  json.RawMessage   `json:"source"`
	Path    []json.RawMessage `json:"path"`
	Value   json.RawMessage   `json:"value"`
	Key     json.RawMessage   `json:"key"`
	Default json.RawMessage   `json:"default"`
	Result  json.RawMessage   `json:"result"`
	After   json.RawMessage   `json:"after"`
	Error   string            `json:"error"`
}

func TestTheUtilsCorpus(t *testing.T) {
	records := readUtilsCorpus(t)
	if len(records) != utilsCorpusRecords {
		t.Fatalf("the corpus holds %d records, want %d", len(records), utilsCorpusRecords)
	}

	for index, record := range records {
		t.Run(fmt.Sprintf("%04d/%s", index, record.Call), func(t *testing.T) {
			result, after, err := callUtils(t, record)

			if record.Error != "" {
				// The reference threw. The kind of failure is golt's to choose,
				// so only the verdict is compared.
				if err == nil {
					t.Fatalf("the reference threw %s, and this answered %s", record.Error, canonicalOf(t, result))
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(record.Result) > 0 {
				if got, want := canonicalOf(t, result), canonicalJSON(t, record.Result); got != want {
					t.Fatalf("got %s, want %s", got, want)
				}
			}
			if len(record.After) > 0 {
				if got, want := canonicalOf(t, after), canonicalJSON(t, record.After); got != want {
					t.Fatalf("document after: got %s, want %s", got, want)
				}
			}
		})
	}
}

// callUtils runs the call the record names and answers the three things a record
// can describe: the value the call returned, the document it left behind, and
// the error it reported.
func callUtils(t *testing.T, record utilsRecord) (result, after any, err error) {
	t.Helper()
	source := decodeSource(t, record.Source)

	switch record.Call {
	case "navigate":
		return utils.Navigate(source, decodePath(t, record.Path)...), nil, nil
	case "navigateStrict":
		value, err := utils.NavigateStrict(source, decodePath(t, record.Path)...)
		return value, nil, err
	case "navigateOrDefault":
		return utils.NavigateOrDefault(decodeValue(t, record.Default), source, decodePath(t, record.Path)...), nil, nil
	case "navigateSafe":
		return utils.NavigateSafe(decodeValue(t, record.Default), source, decodePath(t, record.Path)...), nil, nil
	case "isVacantJson":
		return utils.IsVacantJson(source), nil, nil
	case "isBlankJson":
		blank, err := utils.IsBlankJson(source)
		return blank, nil, err
	case "listKeyChains":
		return utils.ListKeyChains(source), nil, nil
	case "listKeyChainsFrom":
		return utils.ListKeyChainsFrom(decodeValue(t, record.Key), source), nil, nil
	case "toSimpleTraversrPath":
		spelling, err := utils.ToSimpleTraversrPath(decodePath(t, record.Path))
		return spelling, nil, err
	case "compactJson":
		_, err := utils.CompactJson(source)
		return nil, source, err
	case "removeRecursive":
		key, _ := decodeValue(t, record.Key).(string)
		utils.RemoveRecursive(source, key)
		return nil, source, nil
	case "store":
		previous, err := utils.Store(source, decodeValue(t, record.Value), decodePath(t, record.Path)...)
		return previous, source, err
	case "remove":
		removed, err := utils.Remove(source, decodePath(t, record.Path)...)
		return removed, source, err
	}
	t.Fatalf("the corpus names a call this test does not know: %q", record.Call)
	return nil, nil, nil
}

func readUtilsCorpus(t *testing.T) []utilsRecord {
	t.Helper()
	file, err := os.Open(filepath.FromSlash(utilsCorpusPath))
	if err != nil {
		t.Fatalf("open the corpus: %v", err)
	}
	defer file.Close()

	var records []utilsRecord
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for line := 1; scanner.Scan(); line++ {
		text := scanner.Bytes()
		if len(bytes.TrimSpace(text)) == 0 {
			continue
		}
		var record utilsRecord
		if err := json.Unmarshal(text, &record); err != nil {
			t.Fatalf("corpus line %d: %v", line, err)
		}
		records = append(records, record)
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("read the corpus: %v", err)
	}
	return records
}

// decodeSource builds a document the way the library does, so that the numbers
// stay json.Number and a member keeps its place.
func decodeSource(t *testing.T, raw json.RawMessage) any {
	t.Helper()
	if len(raw) == 0 {
		return nil
	}
	document, err := golt.Decode(raw)
	if err != nil {
		t.Fatalf("decode source %s: %v", raw, err)
	}
	return document
}

// decodeValue reads one path step, default or value. A path step is a string, an
// int or — where the record is testing a wrong-typed step — a double, a bool or
// nil, which is exactly the set Java's Object[] holds here.
func decodeValue(t *testing.T, raw json.RawMessage) any {
	t.Helper()
	if len(raw) == 0 {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
	if number, ok := value.(json.Number); ok {
		if !strings.ContainsAny(number.String(), ".eE") {
			if integer, err := number.Int64(); err == nil {
				return int(integer)
			}
		}
		if rational, err := number.Float64(); err == nil {
			return rational
		}
	}
	return value
}

func decodePath(t *testing.T, raw []json.RawMessage) []any {
	t.Helper()
	path := make([]any, len(raw))
	for index, step := range raw {
		path[index] = decodeValue(t, step)
	}
	return path
}

// canonicalOf and canonicalJSON describe a value with its object members in
// sorted order, so that a document can be compared for what it holds rather than
// for the order two implementations happen to write it in. Array order is kept:
// in JSON it means something.
func canonicalOf(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal %v: %v", value, err)
	}
	return canonicalJSON(t, raw)
}

func canonicalJSON(t *testing.T, raw []byte) string {
	t.Helper()
	decoded, err := golt.Decode(raw)
	if err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
	var builder strings.Builder
	writeCanonical(&builder, decoded)
	return builder.String()
}

func writeCanonical(builder *strings.Builder, value any) {
	switch typed := value.(type) {
	case *golt.Object:
		keys := typed.Keys()
		sort.Strings(keys)
		builder.WriteByte('{')
		for index, key := range keys {
			if index > 0 {
				builder.WriteByte(',')
			}
			name, err := json.Marshal(key)
			if err != nil {
				panic(err)
			}
			builder.Write(name)
			builder.WriteByte(':')
			member, _ := typed.Get(key)
			writeCanonical(builder, member)
		}
		builder.WriteByte('}')
	case *golt.Array:
		builder.WriteByte('[')
		for index, item := range typed.Items() {
			if index > 0 {
				builder.WriteByte(',')
			}
			writeCanonical(builder, item)
		}
		builder.WriteByte(']')
	default:
		encoded, err := json.Marshal(typed)
		if err != nil {
			panic(err)
		}
		builder.Write(encoded)
	}
}
