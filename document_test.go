package golt

import (
	"strings"
	"testing"
)

// TestDecodeReaderReadsWhatDecodeReads: a reader reaches the same document a
// byte slice does, comments included, and a broken document fails rather than
// being swallowed by the read.
func TestDecodeReaderReadsWhatDecodeReads(t *testing.T) {
	raw := `{"a": 1, // one
	"b": [1, 2]}`
	fromReader, err := DecodeReader(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("DecodeReader: %v", err)
	}
	fromBytes, err := Decode([]byte(raw))
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if got, want := renderDocument(fromReader), renderDocument(fromBytes); got != want {
		t.Errorf("DecodeReader gave %s, Decode gave %s", got, want)
	}

	if _, err := DecodeReader(strings.NewReader(`{"a":`)); err == nil {
		t.Error("DecodeReader accepted a truncated document")
	}
}
