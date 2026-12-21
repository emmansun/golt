package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/doc"
	"github.com/emmansun/golt/mapping"
)

// fixtureDecodeError marks a fixture file that could be read but whose JSON
// shape is wrong, so the command can tell a decode failure (exit 1) from a
// file that could not be read (exit 2).
type fixtureDecodeError struct {
	err error
}

func (e *fixtureDecodeError) Error() string { return e.err.Error() }
func (e *fixtureDecodeError) Unwrap() error { return e.err }

// loadFixtures reads fixtures from a file or a directory.
//
// A file holds a JSON array of {"name", "input"} objects. A directory holds
// one input document per *.json file, named after the file without the
// extension; other files are ignored. A directory without *.json files is an
// error, because pointing at an empty or wrong directory should not silently
// turn into "no fixtures".
func loadFixtures(path string) ([]mapping.Fixture, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return loadFixtureDirectory(path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return decodeFixtureList(data)
}

func loadFixtureDirectory(path string) ([]mapping.Fixture, error) {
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
			return nil, &fixtureDecodeError{err: fmt.Errorf("fixture %q: %w", name, err)}
		}
		fixtures = append(fixtures, mapping.Fixture{
			Name:  strings.TrimSuffix(name, ".json"),
			Input: input,
		})
	}
	return fixtures, nil
}

func decodeFixtureList(data []byte) ([]mapping.Fixture, error) {
	value, err := golt.Decode(data)
	if err != nil {
		return nil, &fixtureDecodeError{err: fmt.Errorf("fixtures: %w", err)}
	}
	array, ok := value.(*doc.Array)
	if !ok {
		return nil, &fixtureDecodeError{err: fmt.Errorf("fixtures: expected a JSON array of {\"name\", \"input\"} objects")}
	}
	fixtures := make([]mapping.Fixture, 0, array.Len())
	for index, item := range array.Items() {
		object, ok := item.(*doc.Object)
		if !ok {
			return nil, &fixtureDecodeError{err: fmt.Errorf("fixtures: entry %d must be an object", index)}
		}
		rawName, hasName := object.Get("name")
		input, hasInput := object.Get("input")
		if !hasName || !hasInput || object.Len() != 2 {
			return nil, &fixtureDecodeError{err: fmt.Errorf("fixtures: entry %d must have exactly \"name\" and \"input\"", index)}
		}
		name, ok := rawName.(string)
		if !ok {
			return nil, &fixtureDecodeError{err: fmt.Errorf("fixtures: entry %d name must be a string", index)}
		}
		fixtures = append(fixtures, mapping.Fixture{Name: name, Input: input})
	}
	return fixtures, nil
}

// fixtureExitCode maps a loadFixtures error to the command exit status.
func fixtureExitCode(err error) int {
	var decodeErr *fixtureDecodeError
	if errors.As(err, &decodeErr) {
		return 1
	}
	return 2
}
