package golt

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
)

func canonicalValue(t *testing.T, text string) any {
	t.Helper()
	value, err := Decode([]byte(text))
	if err != nil {
		t.Fatalf("decoding %s: %v", text, err)
	}
	return value
}

// TestCanonicalJSONIgnoresWhitespaceAndComments: formatting that does not
// change the JSON value does not change the canonical bytes or the hash.
func TestCanonicalJSONIgnoresWhitespaceAndComments(t *testing.T) {
	left := canonicalValue(t, `{"b": 1, /* note */ "a": {"x": true, "y": null}}`)
	right := canonicalValue(t, "{\n  \"b\":1,\n  \"a\": {\"x\":true, \"y\": null}\n}")
	leftJSON, err := CanonicalJSON(left)
	if err != nil {
		t.Fatalf("CanonicalJSON: %v", err)
	}
	rightJSON, err := CanonicalJSON(right)
	if err != nil {
		t.Fatalf("CanonicalJSON: %v", err)
	}
	if string(leftJSON) != string(rightJSON) {
		t.Errorf("canonical JSON is %s and %s, want the same bytes", leftJSON, rightJSON)
	}
	if string(leftJSON) != `{"b":1,"a":{"x":true,"y":null}}` {
		t.Errorf("canonical JSON is %s, want compact JSON in member order", leftJSON)
	}
	leftHash, err := CanonicalHash(left)
	if err != nil {
		t.Fatalf("CanonicalHash: %v", err)
	}
	rightHash, err := CanonicalHash(right)
	if err != nil {
		t.Fatalf("CanonicalHash: %v", err)
	}
	if leftHash != rightHash {
		t.Errorf("hashes are %s and %s, want the same", leftHash, rightHash)
	}
	sum := sha256.Sum256(leftJSON)
	if leftHash != hex.EncodeToString(sum[:]) {
		t.Errorf("hash is %s, want the SHA-256 of the canonical JSON %s", leftHash, hex.EncodeToString(sum[:]))
	}
}

// TestCanonicalJSONKeepsMeaning: member order, array order, number spelling and
// string escapes that change the value all change the canonical bytes.
func TestCanonicalJSONKeepsMeaning(t *testing.T) {
	tests := []struct {
		name  string
		left  string
		right string
	}{
		{"member order", `{"a":1,"b":2}`, `{"b":2,"a":1}`},
		{"array order", `[1,2]`, `[2,1]`},
		{"number literal", `2`, `2.0`},
		{"list versus object", `[1]`, `{"0":1}`},
		{"string value", `"a"`, `"b"`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			leftHash, err := CanonicalHash(canonicalValue(t, test.left))
			if err != nil {
				t.Fatalf("CanonicalHash(%s): %v", test.left, err)
			}
			rightHash, err := CanonicalHash(canonicalValue(t, test.right))
			if err != nil {
				t.Fatalf("CanonicalHash(%s): %v", test.right, err)
			}
			if leftHash == rightHash {
				t.Errorf("%s and %s hash to the same value %s, want different hashes", test.left, test.right, leftHash)
			}
		})
	}

	// Different spellings of the same string value are the same string once
	// decoded, so they canonicalize to the same bytes.
	escaped, err := CanonicalJSON(canonicalValue(t, `"\u0041\/B"`))
	if err != nil {
		t.Fatalf("CanonicalJSON: %v", err)
	}
	if string(escaped) != `"A/B"` {
		t.Errorf("escaped string canonicalizes to %s, want %q", escaped, "A/B")
	}
	// The canonical writer does not HTML-escape characters that encoding/json
	// escapes by default.
	angle, err := CanonicalJSON("<a&b>")
	if err != nil {
		t.Fatalf("CanonicalJSON: %v", err)
	}
	if string(angle) != `"<a&b>"` {
		t.Errorf("angle brackets canonicalize to %s, want the literal characters", angle)
	}
}

// TestCanonicalJSONMapsAndNumbers: a map has no order so its members are sorted,
// and an invalid number literal is refused rather than written as broken JSON.
func TestCanonicalJSONMapsAndNumbers(t *testing.T) {
	encoded, err := CanonicalJSON(map[string]any{"b": 2, "a": []any{true, nil}})
	if err != nil {
		t.Fatalf("CanonicalJSON: %v", err)
	}
	if string(encoded) != `{"a":[true,null],"b":2}` {
		t.Errorf("canonical map is %s", encoded)
	}
	if _, err := CanonicalJSON(json.Number("not-a-number")); err == nil {
		t.Error("CanonicalJSON accepted an invalid number literal")
	}
	hash, err := CanonicalHash(nil)
	if err != nil {
		t.Fatalf("CanonicalHash(nil): %v", err)
	}
	if len(hash) != 64 || strings.ToLower(hash) != hash {
		t.Errorf("hash is %q, want 64 lowercase hexadecimal digits", hash)
	}
}
