package mapping

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/emmansun/golt"
)

// FixtureResult is the outcome of replaying one fixture through a compiled
// chain. Out is the encoded output document on success; Error explains why
// that fixture failed while the other fixtures still run.
type FixtureResult struct {
	Name  string `json:"name"`
	OK    bool   `json:"ok"`
	Out   string `json:"out,omitempty"`
	Error string `json:"error,omitempty"`
}

// FixtureRunReport is the result of [RunFixtures]: one result per fixture in
// the order the fixtures were supplied.
type FixtureRunReport struct {
	SchemaVersion int             `json:"schemaVersion"`
	Results       []FixtureResult `json:"results"`
}

// FixtureInput is one fixture whose input is still raw JSON text. Tools that
// edit fixtures as text use it so decoding never rewrites number literals or
// member order, and so a malformed fixture can be reported without stopping
// the others.
type FixtureInput struct {
	Name  string `json:"name"`
	Input string `json:"input"`
}

// RunFixtures replays every fixture through the compiled chain and reports the
// result per fixture. Fixture names must be non-empty and unique, like
// [Witnesses] and [AffectedFixtures]; the results keep the order the fixtures
// were supplied in. A fixture whose transform or encoding fails becomes that
// fixture's error instead of failing the whole run.
//
// The table is validated and compiled exactly as [Compile] would; a table that
// compilation refuses fails the call before any fixture runs.
func RunFixtures(table any, fixtures []Fixture) (*FixtureRunReport, error) {
	if err := validateFixtureNames(fixtures); err != nil {
		return nil, err
	}
	_, chain, err := build(table)
	if err != nil {
		return nil, err
	}
	report := &FixtureRunReport{
		SchemaVersion: SchemaVersion,
		Results:       make([]FixtureResult, 0, len(fixtures)),
	}
	for _, fixture := range fixtures {
		report.Results = append(report.Results, runFixture(chain, fixture.Name, fixture.Input))
	}
	return report, nil
}

// RunFixturesJSON is RunFixtures for the JSON text of a table.
func RunFixturesJSON(data []byte, fixtures []Fixture) (*FixtureRunReport, error) {
	table, err := golt.Decode(data)
	if err != nil {
		return nil, enrich(CodeDecode, err, "mapping: decoding table: %v", err)
	}
	return RunFixtures(table, fixtures)
}

// RunChainFixtureInputs replays fixtures whose inputs are raw JSON text through
// an already compiled chain. It is the entry point for tools that hold fixture
// documents as text: every fixture is decoded on its own, and a fixture with no
// input or input that is not JSON becomes that fixture's error instead of
// failing the call. The fixtures keep the order they were supplied in.
func RunChainFixtureInputs(chain *golt.Chainr, fixtures []FixtureInput) *FixtureRunReport {
	report := &FixtureRunReport{
		SchemaVersion: SchemaVersion,
		Results:       make([]FixtureResult, 0, len(fixtures)),
	}
	for _, fixture := range fixtures {
		result := FixtureResult{Name: fixture.Name}
		input, err := decodeFixtureInput(fixture)
		if err != nil {
			result.Error = err.Error()
			report.Results = append(report.Results, result)
			continue
		}
		report.Results = append(report.Results, runFixture(chain, fixture.Name, input))
	}
	return report
}

// decodeFixtureInput decodes one fixture's text with golt.Decode, so the
// fixture keeps the member order and the number literals it was written with.
func decodeFixtureInput(fixture FixtureInput) (any, error) {
	if strings.TrimSpace(fixture.Input) == "" {
		return nil, fmt.Errorf("fixture %q has no input", fixture.Name)
	}
	input, err := golt.Decode([]byte(fixture.Input))
	if err != nil {
		return nil, fmt.Errorf("fixture %q input is not JSON: %w", fixture.Name, err)
	}
	return input, nil
}

func runFixture(chain *golt.Chainr, name string, input any) FixtureResult {
	result := FixtureResult{Name: name}
	out, err := chain.Transform(input, nil)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	encoded, err := json.Marshal(out)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	result.OK = true
	result.Out = string(encoded)
	return result
}

// Text renders a fixture run report as a compact review summary.
func (r *FixtureRunReport) Text() string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "fixtures: %d\n", len(r.Results))
	for _, result := range r.Results {
		if result.OK {
			fmt.Fprintf(&builder, "  ok %q: %s\n", result.Name, result.Out)
		} else {
			fmt.Fprintf(&builder, "  error %q: %s\n", result.Name, result.Error)
		}
	}
	return builder.String()
}

// validateFixtureNames rejects a missing or duplicated fixture name.
func validateFixtureNames(fixtures []Fixture) error {
	seen := make(map[string]bool, len(fixtures))
	for _, fixture := range fixtures {
		if fixture.Name == "" {
			return newError(CodeInvalidFixture, "mapping: fixture name must not be empty")
		}
		if seen[fixture.Name] {
			return newError(CodeInvalidFixture, "mapping: duplicate fixture name %q", fixture.Name).atFixture(fixture.Name)
		}
		seen[fixture.Name] = true
	}
	return nil
}
