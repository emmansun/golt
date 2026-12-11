package pathelement

import (
	"testing"

	"github.com/emmansun/golt/internal/traversr"
)

// TestParseMatchableCanonicalForm pins the sugar down: every spelling of a
// reference has one canonical form, and the canonical form is what decides
// whether two spec keys mean the same thing.
func TestParseMatchableCanonicalForm(t *testing.T) {
	tests := []struct {
		key       string
		canonical string
	}{
		{"foo", "foo"},
		{"a.b", `a\.b`},
		{`\@context`, "@context"},
		{`a\*b`, "a*b"},
		{"*", "*"},
		{"tag-*", "tag-*"},
		{"*-*", "*-*"},
		{"a-*-*-*", "a-*-*-*"},
		{"&", "&(0,0)"},
		{"&0", "&(0,0)"},
		{"&1", "&(1,0)"},
		{"&(1,1)x", "&(1,1)x"},
		{"&x", "&(0,0)x"}, // the reference ends where the digits do
		{"$", "$(0,0)"},
		{"$1", "$(1,0)"},
		{"#disabled", "#(disabled)"},
		{"#(two words)", "#(two words)"},
		{"[0]", "[0]"},
		{"[]", "[]"},
		{"[&1]", "[&(1,0)]"},
		{"[#2]", "[#2]"},
		{"[@(1,index)]", "[@(1,index)]"},
		{"@", "@"},
		{"@author", "@(0,author)"},
		{"@(author)", "@(0,author)"},
		{"@2", "@(2,)"},
		{"@(2,a.b)", "@(2,a.b)"},
		{"@(a.b)", "@(0,a.b)"},
	}

	for _, test := range tests {
		t.Run(test.key, func(t *testing.T) {
			element, err := ParseMatchable(test.key)
			if err != nil {
				t.Fatalf("parsing %q: %v", test.key, err)
			}
			if got := element.CanonicalForm(); got != test.canonical {
				t.Errorf("canonical form = %q, want %q", got, test.canonical)
			}
		})
	}
}

// TestParseMatchableRejects covers the keys the reference implementation refuses
// to compile. A port that accepted them would disagree on the spec, not just on
// the output.
func TestParseMatchableRejects(t *testing.T) {
	tests := []string{
		"a@b",      // @ may only be first
		"a&*",      // a reference and a star cannot share a key
		"[0][1]",   // one array element per key
		"[0",       // mismatched brackets
		"#",        // a hash needs a value
		"$x",       // a reference needs numbers
		"&()",      // an empty reference
		"&(1,2,3)", // a reference takes at most two numbers
		"@()",      // a transpose that names no path
		"@(1,a@b)", // a nested @
		"@(1,a*)",  // a wildcard inside a transpose
		"@(1,a[])", // so is an array
		"@(1,a",    // mismatched parentheses
	}

	for _, key := range tests {
		t.Run(key, func(t *testing.T) {
			if element, err := ParseMatchable(key); err == nil {
				t.Fatalf("%q compiled to %T, want a spec error", key, element)
			}
		})
	}
}

// TestKindsAreDistinguishable is what the shift operation relies on to know what
// to write: the data is the matched key, the parent's value, a lookup, or the
// input itself.
func TestKindsAreDistinguishable(t *testing.T) {
	tests := []struct {
		key        string
		literal    bool
		keyData    bool
		keyRef     bool
		parentData bool
		transposer bool
		star       bool
	}{
		{key: "foo", literal: true},
		{key: "*", star: true},
		{key: "[0]", star: false},
		{key: "#tag", keyData: true},
		{key: "$", keyRef: true},
		{key: "@", parentData: true},
		{key: "@x", transposer: true},
		{key: "&"},
	}

	for _, test := range tests {
		t.Run(test.key, func(t *testing.T) {
			element, err := ParseMatchable(test.key)
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := element.(Literal); ok != test.literal {
				t.Errorf("literal = %v, want %v", ok, test.literal)
			}
			if _, ok := element.(KeyData); ok != test.keyData {
				t.Errorf("key data = %v, want %v", ok, test.keyData)
			}
			if _, ok := element.(KeyReference); ok != test.keyRef {
				t.Errorf("key reference = %v, want %v", ok, test.keyRef)
			}
			if _, ok := element.(ParentData); ok != test.parentData {
				t.Errorf("parent data = %v, want %v", ok, test.parentData)
			}
			if _, ok := element.(Transposer); ok != test.transposer {
				t.Errorf("transposer = %v, want %v", ok, test.transposer)
			}
			if _, ok := element.(Star); ok != test.star {
				t.Errorf("star = %v, want %v", ok, test.star)
			}
		})
	}
}

// TestPrecedence pins the order competing computed children are tried in: the
// key that pins down most of the input key wins.
func TestPrecedence(t *testing.T) {
	keys := []string{"&", "a-*-*-*", "a-*-*", "a-*", "*"}
	for i := 1; i < len(keys); i++ {
		earlier, err := ParseMatchable(keys[i-1])
		if err != nil {
			t.Fatal(err)
		}
		later, err := ParseMatchable(keys[i])
		if err != nil {
			t.Fatal(err)
		}
		if Precedence(earlier) >= Precedence(later) {
			t.Errorf("%q is not tried before %q", keys[i-1], keys[i])
		}
	}
}

// TestNewTraversalFixesBracketSugar: "a[0]" has to split into two steps, even
// though the spec wrote it without a dot.
func TestNewTraversalFixesBracketSugar(t *testing.T) {
	tests := []struct {
		path      string
		canonical string
	}{
		{"root", "root"},
		{"root.foo", "root.foo"},
		{"root.foo[0].bar", "root.foo.[0].bar"},
		{"root.foo[]", "root.foo.[]"},
		{"root.[#2]", "root.[#2]"},
	}

	for _, test := range tests {
		t.Run(test.path, func(t *testing.T) {
			traversal, err := NewTraversal(test.path, traversr.Shift{})
			if err != nil {
				t.Fatal(err)
			}
			if got := traversal.CanonicalForm(); got != test.canonical {
				t.Errorf("canonical form = %q, want %q", got, test.canonical)
			}
		})
	}
}

// TestNewTraversalRejectsWriteOnlyWildcards: a star or a "$" would have no input
// key to resolve against on the right hand side.
func TestNewTraversalRejectsWriteOnlyWildcards(t *testing.T) {
	tests := []string{
		"root.*",
		"root.rating-*",
		"root.$",
		"root.@",
	}

	for _, path := range tests {
		t.Run(path, func(t *testing.T) {
			if traversal, err := NewTraversal(path, traversr.Shift{}); err == nil {
				t.Fatalf("%q compiled to %v, want a spec error", path, traversal.CanonicalForm())
			}
		})
	}
}

// TestNewTraversalRejectsAPathWithNoElement: a dot notation that splits into
// nothing describes no walk at all, and the reference implementation does not check
// the length either — it dies while the spec is compiled, with an unchecked
// exception where a SpecException was due. Refusing here is the same phase, with an
// error the caller can branch on (S22).
func TestNewTraversalRejectsAPathWithNoElement(t *testing.T) {
	tests := []string{
		".",
		"..",
		"\\",
	}

	for _, path := range tests {
		t.Run(path, func(t *testing.T) {
			if traversal, err := NewTraversal(path, traversr.Shift{}); err == nil {
				t.Fatalf("%q compiled to %v, want a spec error", path, traversal.CanonicalForm())
			}
		})
	}
}

// TestNewTraversalEscapesStar: an escaped star is a literal star, not a
// wildcard, so a write path may hold one.
func TestNewTraversalEscapesStar(t *testing.T) {
	traversal, err := NewTraversal(`root.a\*b`, traversr.Shift{})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := traversal.CanonicalForm(), "root.a*b"; got != want {
		t.Errorf("canonical form = %q, want %q", got, want)
	}
}
