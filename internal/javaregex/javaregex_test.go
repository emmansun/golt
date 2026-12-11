package javaregex

import (
	"errors"
	"strings"
	"testing"
)

// TestSharedSubsetCompiles: the patterns a spec usually holds are in both
// dialects, and none of them is disturbed by the walk that guards them.
func TestSharedSubsetCompiles(t *testing.T) {
	patterns := []string{
		"",
		"a+",
		"(a|b)c",
		"[a-z0-9_]+",
		"[^]]",
		`\d{2,4}`,
		`\p{Lu}\p{L}`,
		`\Q(a.b)\E`,
		`\Qnever closed`,
		"(?i)abc",
		"(?<year>[0-9]{4})",
		`[\d\s]`,
		`a(?i)b`,
		"^x$",
		"([]])",
	}
	for _, pattern := range patterns {
		if _, err := Compile(pattern); err != nil {
			t.Errorf("Compile(%q) refused it: %v", pattern, err)
		}
	}
}

// TestRefusesTheDialectGap: every construct java.util.regex has and RE2 does
// not is refused by name, so the refusal says what to rewrite rather than
// failing somewhere inside a transform with "no value".
func TestRefusesTheDialectGap(t *testing.T) {
	tests := []struct {
		pattern string
		want    string
	}{
		{`a(?=b)`, "lookahead"},
		{`a(?!b)`, "lookahead"},
		{`(?<=a)b`, "lookbehind"},
		{`(?<!a)b`, "lookbehind"},
		{`(?>ab)`, "atomic group"},
		{`a(?#note)b`, "comment group"},
		{`(?(1)a|b)`, "conditional group"},
		{`(a)\1`, "backreference"},
		{`\Gabc`, `\G`},
		{`abc\Z`, `\Z`},
		{`a\Rb`, `\R`},
		{`\X`, `\X`},
		{`\h`, `\h`},
		{`\e`, `\e`},
		{`\cA`, `\c`},
		{`\u0041`, `\u`},
		{`a*+`, "possessive"},
		{`a{2,3}+`, "possessive"},
		{`[[:alpha:]]`, "POSIX bracket class"},
		{`[a-z&&[^b]]`, "intersection"},
		{`(?P<name>a)`, "java.util.regex names a group"},
		{`\p{IsGreek}`, "general category"},
		{`\p{javaLowerCase}`, "general category"},
		{`[\b]`, "backspace"},
		{`[\S]`, "negated class inside a character class"},
		{`[\Qa-z\E]`, "quote inside a character class"},
		{`\v`, `\v`},
		{`(?U)a`, "(?U)"},
		{`(?u)a`, "flag"},
		{`(?x)a b`, "flag"},
		{`(?d)a`, "flag"},
		{`a\`, "backslash"},
	}
	for _, test := range tests {
		t.Run(test.pattern, func(t *testing.T) {
			_, err := Compile(test.pattern)
			if err == nil {
				t.Fatalf("Compile(%q) accepted it", test.pattern)
			}
			if !errors.Is(err, ErrOutsideSubset) {
				t.Errorf("Compile(%q) returned %v, which is not an ErrOutsideSubset", test.pattern, err)
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Errorf("Compile(%q) said %q, want it to mention %q", test.pattern, err, test.want)
			}
		})
	}
}

// TestDotAndWhitespaceReadAsJava: the two constructs both dialects accept but
// read differently are spelled the way java.util.regex reads them, because Java's
// meaning of each has an exact RE2 spelling. A port that kept RE2's meaning would
// split a value on the wrong characters, which is a divergence no fixture holds.
func TestDotAndWhitespaceReadAsJava(t *testing.T) {
	tests := []struct {
		pattern string
		text    string
		want    bool
	}{
		// "." in Java excludes every line terminator; in RE2 only \n.
		{".", "a", true},
		{".", "\n", false},
		{".", "\r", false},
		{".", "\u0085", false},
		{".", "\u2028", false},
		{".", "\u2029", false},

		// DOTALL means the same thing in both, so it turns the rewrite off...
		{`(?s).`, "\r", true},
		{`(?s:.)`, "\u0085", true},
		// ...and only for as long as its scope lasts.
		{`(?s)(?-s).`, "\r", false},
		{`(?s:.).`, "\u0085\u0085", false},
		{`(?s:.)(?s:.)`, "\u0085\u0085", true},
		{`((?s)a.b)x`, "a\rbx", true},
		{`((?s)a.b).`, "a\rb\r", false},

		// A quoted or escaped dot is a character, not a rewrite site.
		{`\Q.\E`, "a", false},
		{`\Q.\E`, ".", true},
		{`\.`, "\r", false},
		{`[.]`, "a", false},

		// \s is [ \t\n\x0B\f\r] in Java, which is where the vertical tab lives.
		{`\s`, "\u000b", true},
		{`\s`, " ", true},
		{`\s`, "a", false},
		{`\S`, "\u000b", false},
		{`\S`, "a", true},
		{`[\s]`, "\u000b", true},
		{`[^\s]`, "\u000b", false},
	}
	for _, test := range tests {
		t.Run(test.pattern+"/"+test.text, func(t *testing.T) {
			compiled, err := Compile(test.pattern)
			if err != nil {
				t.Fatalf("Compile(%q) failed: %v", test.pattern, err)
			}
			if got := compiled.MatchString(test.text); got != test.want {
				t.Errorf("%q against %q = %v, want %v", test.pattern, test.text, got, test.want)
			}
		})
	}
}

// TestRewritingLeavesTheRestOfThePatternAlone: the rewrite has to change what it
// translates and nothing else, so every pattern that holds no dot and no
// whitespace class is compiled from the text it was given.
func TestRewritingLeavesTheRestOfThePatternAlone(t *testing.T) {
	for _, pattern := range []string{
		``, `a+`, `(a|b)c`, `[a-z0-9_]+`, `[^]]`, `\d{2,4}`, `\p{Lu}\p{L}`,
		`\Q(a.b)\E`, `(?i)abc`, `(?<year>[0-9]{4})`, `^x$`, `([]])`, `[\d\w]`,
	} {
		if got := rewrite(pattern); got != pattern {
			t.Errorf("rewrite(%q) = %q, want it unchanged", pattern, got)
		}
	}
}

// TestQuotedTextIsNotSyntax: a \Q...\E run is literal, so the constructs inside
// it are characters rather than the syntax the walk is looking for.
func TestQuotedTextIsNotSyntax(t *testing.T) {
	if _, err := Compile(`\Q(?= and [[:alpha:]]\E`); err != nil {
		t.Errorf("refused a quoted run: %v", err)
	}
	// A class holding the same characters is literal too, and it is not a group.
	if _, err := Compile(`[(?=]`); err != nil {
		t.Errorf("refused a class of literal characters: %v", err)
	}
}

// TestMalformedPatternsAreStillMalformed: what both dialects reject is rejected
// with the parser's own reason, so a typo is not blamed on the dialect.
func TestMalformedPatternsAreStillMalformed(t *testing.T) {
	for _, pattern := range []string{"a(", "[a-", "*a"} {
		if _, err := Compile(pattern); err == nil {
			t.Errorf("Compile(%q) accepted it", pattern)
		}
	}
}

// TestSyntaxErrorsAreNotDialectErrors: a pattern Java also rejects must survive
// the gate, because the reference implementation accepts the spec that holds it
// and only fails when it asks for a match.
func TestSyntaxErrorsAreNotDialectErrors(t *testing.T) {
	for _, pattern := range []string{"[abc", "a("} {
		if err := Unsupported(pattern); err != nil {
			t.Errorf("Unsupported(%q) refused a pattern that is merely malformed: %v", pattern, err)
		}
	}
}

// TestReplacementTranslatesGroups: Java writes "$1abc" and means group one then
// "abc"; Go reads the longest name it can, which would be a group called
// "1abc". The translation is what keeps the two apart.
func TestReplacementTranslatesGroups(t *testing.T) {
	tests := []struct {
		text string
		want string
	}{
		{`$1`, `${1}`},
		{`$1abc`, `${1}abc`},
		{`$12`, `${12}`},
		{`${name}`, `${name}`},
		{`plain`, `plain`},
		{`\$1`, `$$1`},
		{`a\\b`, `a\b`},
		{`$0`, `${0}`},
	}
	for _, test := range tests {
		got, err := Replacement(test.text)
		if err != nil {
			t.Errorf("Replacement(%q) failed: %v", test.text, err)
			continue
		}
		if got != test.want {
			t.Errorf("Replacement(%q) = %q, want %q", test.text, got, test.want)
		}
	}
}

// TestReplacementRefusesWhatJavaRefuses: a "$" that starts neither a number nor
// a name raises IllegalArgumentException in Java, which the reference
// implementation swallows into "no value".
func TestReplacementRefusesWhatJavaRefuses(t *testing.T) {
	for _, text := range []string{`$`, `$x`, `${unclosed`, `trailing\`} {
		if _, err := Replacement(text); err == nil {
			t.Errorf("Replacement(%q) accepted it", text)
		}
	}
}

// TestReplacementRunsInOrder: the translated pair has to produce the answer the
// reference implementation produces, not just a plausible one.
func TestReplacementRunsInOrder(t *testing.T) {
	compiled, err := Compile(`(a)-(b)`)
	if err != nil {
		t.Fatal(err)
	}
	replacement, err := Replacement(`$2-$1`)
	if err != nil {
		t.Fatal(err)
	}
	if got := compiled.ReplaceAllString("a-b", replacement); got != "b-a" {
		t.Errorf("replaced as %q, want %q", got, "b-a")
	}
}
