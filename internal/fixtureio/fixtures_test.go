package fixtureio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
	return path
}

// TestLoadFixtureFile: a fixture file holds a JSON array of {"name", "input"}
// objects and keeps the order it lists them in.
func TestLoadFixtureFile(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, dir, "fixtures.json", `[
		{"name": "second", "input": {"a": 2}},
		{"name": "first", "input": {"a": 1}}
	]`)
	fixtures, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(fixtures) != 2 || fixtures[0].Name != "second" || fixtures[1].Name != "first" {
		t.Fatalf("fixtures are %+v, want second then first", fixtures)
	}
}

// TestLoadFixtureDirectory: a directory holds one input document per *.json
// file, named after the file without the extension; other files are ignored
// and the order is sorted by file name.
func TestLoadFixtureDirectory(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "b.json", `{"b": 1}`)
	writeFile(t, dir, "a.json", `{"a": 1}`)
	writeFile(t, dir, "notes.txt", `not a fixture`)
	fixtures, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(fixtures) != 2 || fixtures[0].Name != "a" || fixtures[1].Name != "b" {
		t.Fatalf("fixtures are %+v, want a then b", fixtures)
	}
}

// TestLoadShapeErrors: malformed fixture sources report a decode error, which
// maps to exit status 1 and the decode error code, while a source that cannot
// be read stays an I/O error (exit status 2).
func TestLoadShapeErrors(t *testing.T) {
	dir := t.TempDir()
	emptyDir := filepath.Join(dir, "empty")
	if err := os.Mkdir(emptyDir, 0o700); err != nil {
		t.Fatalf("creating empty directory: %v", err)
	}
	badDir := filepath.Join(dir, "bad")
	if err := os.Mkdir(badDir, 0o700); err != nil {
		t.Fatalf("creating bad directory: %v", err)
	}
	writeFile(t, badDir, "one.json", `{`)

	tests := []struct {
		name       string
		path       string
		wantDecode bool
	}{
		{"malformed file", writeFile(t, dir, "broken.json", `[`), true},
		{"not an array", writeFile(t, dir, "object.json", `{"name": "a", "input": {}}`), true},
		{"entry not an object", writeFile(t, dir, "entry.json", `["x"]`), true},
		{"entry missing input", writeFile(t, dir, "missing.json", `[{"name": "a"}]`), true},
		{"entry extra member", writeFile(t, dir, "extra.json", `[{"name": "a", "input": {}, "other": 1}]`), true},
		{"entry name not a string", writeFile(t, dir, "name.json", `[{"name": 1, "input": {}}]`), true},
		{"malformed directory fixture", badDir, true},
		{"directory without json files", emptyDir, false},
		{"missing path", filepath.Join(dir, "absent.json"), false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := Load(test.path)
			if err == nil {
				t.Fatal("Load succeeded, want an error")
			}
			if IsDecodeError(err) != test.wantDecode {
				t.Errorf("IsDecodeError is %v, want %v", IsDecodeError(err), test.wantDecode)
			}
			wantExit := 2
			wantCode := "io-error"
			if test.wantDecode {
				wantExit = 1
				wantCode = "decode-error"
			}
			if ExitCode(err) != wantExit {
				t.Errorf("ExitCode is %d, want %d", ExitCode(err), wantExit)
			}
			if ErrorCode(err) != wantCode {
				t.Errorf("ErrorCode is %q, want %q", ErrorCode(err), wantCode)
			}
		})
	}

	if _, err := Load(writeFile(t, dir, "strings.json", `[{"name": "a", "input": {}}]`)); err != nil {
		t.Errorf("Load valid file: %v", err)
	}
	if msg := "fixtures: no .json files in"; !strings.Contains(loadDirectoryError(t, emptyDir), msg) {
		t.Errorf("empty directory message is %q, want it to contain %q", loadDirectoryError(t, emptyDir), msg)
	}
}

func loadDirectoryError(t *testing.T, path string) string {
	t.Helper()
	_, err := Load(path)
	if err == nil {
		t.Fatal("Load succeeded, want an error")
	}
	return err.Error()
}
