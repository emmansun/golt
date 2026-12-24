// Package errorreport writes command failures in the text form the golt tools
// have always printed, or as a structured JSON object for editor integrations
// that need a stable code and the location of the problem.
package errorreport

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/emmansun/golt/mapping"
)

// Error output formats accepted by the tools that support -error-format.
const (
	FormatText = "text"
	FormatJSON = "json"
)

// Fallback codes used when an error does not come from the mapping package and
// therefore carries no structured code of its own.
const (
	CodeUsage               = "usage"
	CodeIO                  = "io-error"
	CodeMapping             = "mapping-error"
	CodeDecode              = "decode-error"
	CodeInvalidSpec         = "invalid-spec"
	CodeNoCandidate         = "no-candidate"
	CodeUnverifiedCandidate = "unverified-candidate"
	CodeBlockedCandidate    = "blocked-candidate"
	CodeStalePreview        = "stale-preview"
	CodeOutputExists        = "output-exists"
	CodeNoWitnesses         = "no-witnesses"
	CodeInvalidBundle       = "invalid-bundle"
	CodeTransform           = "transform-error"
	CodeInternal            = "internal-error"
)

// Detail is the JSON form of one command failure. Rule is a pointer so rule 0
// is kept while an absent rule is omitted.
type Detail struct {
	Code     string `json:"code"`
	Message  string `json:"message"`
	Rule     *int   `json:"rule,omitempty"`
	Path     string `json:"path,omitempty"`
	Lookup   string `json:"lookup,omitempty"`
	Template string `json:"template,omitempty"`
	Fixture  string `json:"fixture,omitempty"`
}

type payload struct {
	Error Detail `json:"error"`
}

// ValidFormat reports whether format is a supported -error-format value.
func ValidFormat(format string) bool {
	return format == FormatText || format == FormatJSON
}

// NewDetail builds the structured detail for err. A structured mapping error
// keeps its own code and location; any other error uses fallbackCode.
func NewDetail(fallbackCode string, err error) Detail {
	detail := Detail{Code: fallbackCode, Message: err.Error()}
	if structured, ok := mapping.AsError(err); ok {
		if structured.Code != "" {
			detail.Code = structured.Code
		}
		detail.Rule = structured.Rule
		detail.Path = structured.Path
		detail.Lookup = structured.Lookup
		detail.Template = structured.Template
		detail.Fixture = structured.Fixture
	}
	return detail
}

// Write reports err for command in format. Text output is the line the tools
// always printed, "command: message". JSON output is one compact JSON object
// wrapping the error detail.
func Write(w io.Writer, command, format, fallbackCode string, err error) {
	if format == FormatJSON {
		encoder := json.NewEncoder(w)
		encoder.SetEscapeHTML(false)
		_ = encoder.Encode(payload{Error: NewDetail(fallbackCode, err)})
		return
	}
	fmt.Fprintf(w, "%s: %v\n", command, err)
}

// Prescan returns the -error-format value requested in args before the flag set
// parses them, so even a flag parse error honors a later -error-format json. An
// unrecognized value falls back to text, which is what the command reports its
// own invalid format error in.
func Prescan(args []string) string {
	format := FormatText
	for index := 0; index < len(args); index++ {
		arg := args[index]
		switch {
		case arg == "--":
			return format
		case arg == "-error-format" || arg == "--error-format":
			if index+1 < len(args) {
				format = formatValue(args[index+1])
				index++
			}
		case strings.HasPrefix(arg, "-error-format="):
			format = formatValue(strings.TrimPrefix(arg, "-error-format="))
		case strings.HasPrefix(arg, "--error-format="):
			format = formatValue(strings.TrimPrefix(arg, "--error-format="))
		}
	}
	return format
}

func formatValue(value string) string {
	if value == FormatJSON {
		return FormatJSON
	}
	return FormatText
}
