// Package fixtureio loads the named fixture documents shared by the golt
// commands.
//
// A fixture is one named input document. Commands accept fixtures either from
// a single JSON file holding an array of {"name", "input"} objects, or from a
// directory holding one input document per *.json file, named after the file
// without the extension. Fixture names must be non-empty and unique when they
// are replayed; the loader keeps the order it found them in, sorted by file
// name for a directory.
package fixtureio

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/doc"
	"github.com/emmansun/golt/internal/errorreport"
	"github.com/emmansun/golt/mapping"
)

// DecodeError marks a fixture source that could be read but whose JSON shape
// is wrong, so a command can tell a decode failure (exit 1) from a source that
// could not be read (exit 2).
type DecodeError struct {
	err error
}

// Error returns the underlying message.
func (e *DecodeError) Error() string { return e.err.Error() }

// Unwrap returns the underlying error.
func (e *DecodeError) Unwrap() error { return e.err }

// Load reads fixtures from a file or a directory.
//
// A file holds a JSON array of {"name", "input"} objects. A directory holds
// one input document per *.json file, named after the file without the
// extension; other files are ignored. A directory without *.json files is an
// error, because pointing at an empty or wrong directory should not silently
// turn into "no fixtures".
func Load(path string) ([]mapping.Fixture, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return loadDirectory(path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return decodeList(data)
}

func loadDirectory(path string) ([]mapping.Fixture, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	if len(names) == 0 {
		return nil, fmt.Errorf("fixtures: no .json files in %q", path)
	}
	fixtures := make([]mapping.Fixture, 0, len(names))
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(path, name))
		if err != nil {
			return nil, err
		}
		input, err := golt.Decode(data)
		if err != nil {
			return nil, &DecodeError{err: fmt.Errorf("fixture %q: %w", name, err)}
		}
		fixtures = append(fixtures, mapping.Fixture{
			Name:  strings.TrimSuffix(name, ".json"),
			Input: input,
		})
	}
	return fixtures, nil
}

func decodeList(data []byte) ([]mapping.Fixture, error) {
	value, err := golt.Decode(data)
	if err != nil {
		return nil, &DecodeError{err: fmt.Errorf("fixtures: %w", err)}
	}
	array, ok := value.(*doc.Array)
	if !ok {
		return nil, &DecodeError{err: fmt.Errorf("fixtures: expected a JSON array of {\"name\", \"input\"} objects")}
	}
	fixtures := make([]mapping.Fixture, 0, array.Len())
	for index, item := range array.Items() {
		object, ok := item.(*doc.Object)
		if !ok {
			return nil, &DecodeError{err: fmt.Errorf("fixtures: entry %d must be an object", index)}
		}
		rawName, hasName := object.Get("name")
		input, hasInput := object.Get("input")
		if !hasName || !hasInput || object.Len() != 2 {
			return nil, &DecodeError{err: fmt.Errorf("fixtures: entry %d must have exactly \"name\" and \"input\"", index)}
		}
		name, ok := rawName.(string)
		if !ok {
			return nil, &DecodeError{err: fmt.Errorf("fixtures: entry %d name must be a string", index)}
		}
		fixtures = append(fixtures, mapping.Fixture{Name: name, Input: input})
	}
	return fixtures, nil
}

// ExitCode maps a [Load] error to the command exit status: 1 for a fixture
// source whose JSON shape is wrong, 2 for a source that could not be read.
func ExitCode(err error) int {
	if IsDecodeError(err) {
		return 1
	}
	return 2
}

// ErrorCode maps a [Load] error to the structured error code commands report:
// errorreport.CodeDecode for malformed fixture content and
// errorreport.CodeIO for anything else.
func ErrorCode(err error) string {
	if IsDecodeError(err) {
		return errorreport.CodeDecode
	}
	return errorreport.CodeIO
}

// IsDecodeError reports whether err marks malformed fixture content.
func IsDecodeError(err error) bool {
	var decodeErr *DecodeError
	return errors.As(err, &decodeErr)
}
