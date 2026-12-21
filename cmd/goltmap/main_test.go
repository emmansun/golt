package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/diff"
)

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
	return path
}

func decodeDocument(t *testing.T, raw []byte) any {
	t.Helper()
	value, err := golt.Decode(raw)
	if err != nil {
		t.Fatalf("decoding %s: %v", raw, err)
	}
	return value
}

func checkDocument(t *testing.T, want string, got any) {
	t.Helper()
	if differences := diff.Compare(decodeDocument(t, []byte(want)), got); len(differences) != 0 {
		t.Errorf("got %v, want %s: %+v", got, want, differences)
	}
}

// TestCompileWritesTheChainrSpec: a mapping table becomes the chainr spec the
// mapping package compiles it to, written as JSON to stdout.
func TestCompileWritesTheChainrSpec(t *testing.T) {
	dir := t.TempDir()
	table := writeFile(t, dir, "table.json", `{"rules": [{"from": "a", "to": "b"}]}`)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-table", table}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
	}
	checkDocument(t, `[{"operation": "shift", "spec": {"a": "b"}}]`, decodeDocument(t, stdout.Bytes()))
	if stderr.Len() != 0 {
		t.Errorf("stderr is %q, want empty", stderr.String())
	}
}

// TestInputTransformsTheDocument: with -input the table runs over a document
// and the transformed document is written instead of the spec.
func TestInputTransformsTheDocument(t *testing.T) {
	dir := t.TempDir()
	table := writeFile(t, dir, "table.json", `{"rules": [
		{"from": "a", "to": "a"},
		{"from": "n", "to": "n", "fn": "toInteger"},
		{"to": "currency", "default": "USD"}
	]}`)
	input := writeFile(t, dir, "input.json", `{"a": 1, "n": "2"}`)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-table", table, "-input", input}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
	}
	checkDocument(t, `{"a": 1, "n": 2, "currency": "USD"}`, decodeDocument(t, stdout.Bytes()))
}

// TestOutWritesAFile: -out redirects the result to a file and leaves stdout
// empty.
func TestOutWritesAFile(t *testing.T) {
	dir := t.TempDir()
	table := writeFile(t, dir, "table.json", `{"rules": [{"from": "a", "to": "b"}]}`)
	out := filepath.Join(dir, "spec.json")

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-table", table, "-out", out}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit is %d, want 0: %s", code, stderr.String())
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout is %q, want empty", stdout.String())
	}
	written, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("reading the output file: %v", err)
	}
	checkDocument(t, `[{"operation": "shift", "spec": {"a": "b"}}]`, decodeDocument(t, written))
}

// TestExitCodes: usage and I/O failures exit 2, a rejected table or a bad
// document exits 1, and -h exits 0.
func TestExitCodes(t *testing.T) {
	dir := t.TempDir()
	goodTable := writeFile(t, dir, "good.json", `{"rules": [{"from": "a", "to": "b"}]}`)
	badTable := writeFile(t, dir, "bad.json", `{"rules": []}`)
	badInput := writeFile(t, dir, "broken.json", `{"a":`)

	tests := []struct {
		name string
		args []string
		code int
	}{
		{"missing table flag", nil, 2},
		{"unknown argument", []string{"-table", goodTable, "extra"}, 2},
		{"unreadable table", []string{"-table", filepath.Join(dir, "absent.json")}, 2},
		{"unreadable input", []string{"-table", goodTable, "-input", filepath.Join(dir, "absent.json")}, 2},
		{"rejected table", []string{"-table", badTable}, 1},
		{"malformed table", []string{"-table", writeFile(t, dir, "syntax.json", `{`)}, 1},
		{"malformed input", []string{"-table", goodTable, "-input", badInput}, 1},
		{"help", []string{"-h"}, 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(test.args, &stdout, &stderr); code != test.code {
				t.Errorf("exit is %d, want %d: %s", code, test.code, stderr.String())
			}
		})
	}

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-table", badTable}, &stdout, &stderr); code != 1 {
		t.Fatalf("exit is %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "goltmap: mapping:") {
		t.Errorf("stderr is %q, want a mapping error", stderr.String())
	}
}
