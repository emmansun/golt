// Package javaregex compiles the regular expressions a JOLT spec carries.
//
// A spec is written against java.util.regex, and golt runs its patterns on RE2
// through Go's regexp package. The two dialects agree on most of what a spec
// uses and disagree in ways that do not look like disagreements: a lookahead
// cannot be parsed at all, which is at least loud in a compiler but silent in a
// transform, and "[[:alpha:]]" is a character class in one dialect and a
// handful of literal characters in the other.
//
// So the two halves are treated differently. A construct RE2 has no equivalent
// for is refused, by name. A construct the two dialects both accept but read
// differently is spelled the way java.util.regex reads it, when Java's meaning
// can be written in RE2 exactly — "." outside a DOTALL scope, and the \s and \S
// classes. What is left is the shared subset, and that is what this package
// hands out.
package javaregex

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

// ErrOutsideSubset is wrapped by every refusal here, so a caller can tell "this
// pattern is not something golt can run the way JOLT would" apart from a
// malformed pattern of its own making.
var ErrOutsideSubset = errors.New("outside the subset of java.util.regex that RE2 implements")

// Compile compiles pattern in the shared subset of java.util.regex and RE2.
//
// It never silently compiles something else: a construct the two dialects read
// differently is an error, unless Java's meaning has an exact spelling in RE2, in
// which case that spelling is what gets compiled. A pattern that matches the
// wrong thing is worse than one that is refused.
func Compile(pattern string) (*regexp.Regexp, error) {
	if err := Unsupported(pattern); err != nil {
		return nil, err
	}
	compiled, err := regexp.Compile(rewrite(pattern))
	if err != nil {
		return nil, fmt.Errorf("javaregex: %w: %v", ErrOutsideSubset, err)
	}
	return compiled, nil
}

// Unsupported reports a construct java.util.regex has and RE2 does not, and
// nothing else.
//
// That is what a spec can be refused for while it is being compiled: a syntax
// error in Java is not a reason to refuse the spec, because the reference
// implementation only discovers it when the transform asks for a match, and
// answers with no value.
func Unsupported(pattern string) error {
	return check(pattern)
}

// check walks the pattern and refuses the constructs where java.util.regex and
// RE2 mean different things. What is left for regexp.Compile to reject is the
// syntax the two dialects share, which is the error a user would expect.
func check(pattern string) error {
	inClass := false
	for index := 0; index < len(pattern); index++ {
		switch pattern[index] {
		case '\\':
			next := index + 1
			if next == len(pattern) {
				return refusal(index, pattern[index:], "a pattern cannot end with a backslash")
			}
			if err := checkEscape(pattern, next, inClass); err != nil {
				return err
			}
			// \Q quotes everything up to \E, so nothing inside it is syntax. RE2
			// supports the quote outside a class and not inside one, so that is
			// where the two dialects part company.
			if pattern[next] == 'Q' {
				if inClass {
					return refusal(index, `\Q`, "a quote inside a character class has no equivalent in RE2")
				}
				end := strings.Index(pattern[next+1:], `\E`)
				if end < 0 {
					return nil
				}
				index = next + 1 + end + 1
				continue
			}
			index = next
		case '[':
			if inClass {
				if name, ok := posixClass(pattern, index); ok {
					return refusal(index, name, "a POSIX bracket class is a set of literal characters in java.util.regex")
				}
				return refusal(index, "[", "a character class inside a character class is a union in java.util.regex")
			}
			inClass = true
			// A leading "]" is a literal in both dialects.
			if index+1 < len(pattern) && pattern[index+1] == ']' {
				index++
			}
		case ']':
			inClass = false
		case '&':
			if inClass && index+1 < len(pattern) && pattern[index+1] == '&' {
				return refusal(index, "&&", "a class intersection in java.util.regex is a literal \"&&\" in RE2")
			}
		case '(':
			if inClass {
				continue
			}
			if err := checkGroup(pattern, index); err != nil {
				return err
			}
		case '*', '+', '?', '}':
			if inClass {
				continue
			}
			if index+1 < len(pattern) && pattern[index+1] == '+' {
				return refusal(index, pattern[index:index+2], "a possessive quantifier has no equivalent in RE2")
			}
		}
	}
	return nil
}

// checkEscape inspects the escape that starts at index, which is the character
// after the backslash.
func checkEscape(pattern string, index int, inClass bool) error {
	switch pattern[index] {
	case '1', '2', '3', '4', '5', '6', '7', '8', '9':
		return refusal(index-1, `\N`, "a backreference has no equivalent in RE2")
	case 'G':
		return refusal(index-1, `\G`, "an end-of-previous-match anchor has no equivalent in RE2")
	case 'Z':
		return refusal(index-1, `\Z`, "the end-of-input-before-final-terminator anchor has no equivalent in RE2")
	case 'R':
		return refusal(index-1, `\R`, "a linebreak sequence has no equivalent in RE2")
	case 'X':
		return refusal(index-1, `\X`, "a grapheme cluster has no equivalent in RE2")
	case 'h', 'H', 'V':
		return refusal(index-1, `\`+string(pattern[index]), "this Java character class has no equivalent in RE2")
	case 'v':
		return refusal(index-1, `\v`, "a vertical whitespace class in java.util.regex is a vertical tab escape in RE2")
	case 'e':
		return refusal(index-1, `\e`, "the escape character has no equivalent in RE2")
	case 'c':
		return refusal(index-1, `\c`, "a control character escape has no equivalent in RE2")
	case 'N':
		return refusal(index-1, `\N`, "this Java class has no equivalent in RE2")
	case 'u':
		return refusal(index-1, `\u`, "write \\x{...} instead: RE2 has no \\uFFFF escape")
	case 'b':
		if inClass {
			return refusal(index-1, `\b`, "a backspace in a character class has no equivalent in RE2")
		}
	case 'S':
		// Outside a class \S can be respelled; inside one there is no set
		// difference to write it with, so the pattern is refused rather than
		// matched with RE2's idea of what whitespace is.
		if inClass {
			return refusal(index-1, `\S`, "a negated class inside a character class cannot be respelled in RE2")
		}
	case 'p', 'P':
		return checkProperty(pattern, index-1)
	}
	return nil
}

// checkProperty inspects a "\p{...}" Unicode property. Only a general category
// is shared: java.util.regex also takes script, block and binary property names,
// and accepts none of them in the form RE2 requires.
func checkProperty(pattern string, start int) error {
	name, end, ok := braces(pattern, start+2)
	if !ok {
		return nil // regexp.Compile reports the malformed escape.
	}
	if !isGeneralCategory(name) {
		return refusal(start, pattern[start:end], "only a Unicode general category name is shared with java.util.regex")
	}
	return nil
}

// isGeneralCategory reports whether name is a Unicode general category such as
// "L" or "Lu", which both dialects spell the same way.
func isGeneralCategory(name string) bool {
	if len(name) == 0 || len(name) > 2 {
		return false
	}
	if !strings.ContainsRune("LMNPSZC", rune(name[0])) {
		return false
	}
	return len(name) == 1 || unicode.IsLower(rune(name[1]))
}

// checkGroup refuses the group syntax java.util.regex has and RE2 does not, and
// the one piece of RE2-only syntax Java would reject.
func checkGroup(pattern string, index int) error {
	if index+1 >= len(pattern) || pattern[index+1] != '?' {
		return nil
	}
	rest := pattern[index+2:]
	construct := func(width int) string { return pattern[index:min(index+2+width, len(pattern))] }
	switch {
	case strings.HasPrefix(rest, "="):
		return refusal(index, construct(1), "a lookahead has no equivalent in RE2")
	case strings.HasPrefix(rest, "!"):
		return refusal(index, construct(1), "a negative lookahead has no equivalent in RE2")
	case strings.HasPrefix(rest, "<="), strings.HasPrefix(rest, "<!"):
		return refusal(index, construct(2), "a lookbehind has no equivalent in RE2")
	case strings.HasPrefix(rest, ">"):
		return refusal(index, construct(1), "an atomic group has no equivalent in RE2")
	case strings.HasPrefix(rest, "#"):
		return refusal(index, construct(1), "a comment group has no equivalent in RE2")
	case strings.HasPrefix(rest, "("):
		return refusal(index, construct(1), "a conditional group has no equivalent in RE2")
	case strings.HasPrefix(rest, "P<"):
		return refusal(index, construct(2), "java.util.regex names a group (?<name>...), not (?P<name>...)")
	}
	return checkFlags(pattern, index, rest)
}

// checkFlags refuses the flag letters the dialects do not share, and the one
// they share with opposite meanings: java.util.regex reads (?U) as Unicode
// character classes, RE2 as "make quantifiers lazy", so a pattern that asks for
// it would run with the opposite intent rather than not run at all.
func checkFlags(pattern string, index int, rest string) error {
	end := strings.IndexAny(rest, ":)")
	if end < 0 {
		return nil
	}
	for _, flag := range rest[:end] {
		switch flag {
		case 'U':
			return refusal(index, pattern[index:min(index+2+end+1, len(pattern))], "java.util.regex reads (?U) as Unicode character classes and RE2 as ungreedy quantifiers")
		case 'u', 'x', 'd':
			return refusal(index, pattern[index:min(index+2+end+1, len(pattern))], "this java.util.regex flag has no equivalent in RE2")
		}
	}
	return nil
}

// posixClass reports whether a "[:name:]" bracket class starts at index, and
// returns it as written. RE2 reads such a class as one of its named classes and
// java.util.regex reads it as the characters between the brackets, so the two
// disagree about what it matches rather than about whether it is valid.
func posixClass(pattern string, index int) (string, bool) {
	if index+1 >= len(pattern) || pattern[index] != '[' || pattern[index+1] != ':' {
		return "", false
	}
	end := strings.Index(pattern[index+2:], ":]")
	if end < 0 {
		return "", false
	}
	name := strings.TrimPrefix(pattern[index+2:index+2+end], "^")
	if !isPOSIXName(name) {
		return "", false
	}
	return pattern[index : index+2+end+2], true
}

// isPOSIXName reports whether name is one of the bracket class names RE2 knows.
// java.util.regex has no bracket classes at all, so every one of them is a
// disagreement about meaning rather than a syntax error.
func isPOSIXName(name string) bool {
	switch name {
	case "alnum", "alpha", "ascii", "blank", "cntrl", "digit", "graph",
		"lower", "print", "punct", "space", "upper", "word", "xdigit":
		return true
	}
	return false
}

// braces reads a "{name}" that starts at index and returns the name and the
// offset just past the closing brace.
func braces(pattern string, index int) (string, int, bool) {
	if index >= len(pattern) || pattern[index] != '{' {
		return "", 0, false
	}
	end := strings.IndexByte(pattern[index:], '}')
	if end < 0 {
		return "", 0, false
	}
	return pattern[index+1 : index+end], index + end + 1, true
}

func refusal(offset int, construct, why string) error {
	return fmt.Errorf("javaregex: %q at offset %d: %s: %w", construct, offset, why, ErrOutsideSubset)
}

// What java.util.regex means by whitespace, without its Unicode flag, is
// [ \t\n\x0B\f\r]. RE2 leaves the vertical tab out of that set, and so its \S
// matches one. These are the two spellings the rewrite substitutes for it.
const (
	javaSpaceMembers = `\t\n\x0b\f\r `
	javaSpace        = `[` + javaSpaceMembers + `]`
	javaNonSpace     = `[^` + javaSpaceMembers + `]`
)

// javaDot is what "." matches while DOTALL is off: every character except a line
// terminator. java.util.regex counts five of those, RE2 counts one.
const javaDot = `[^\n\r\x{85}\x{2028}\x{2029}]`

// rewrite spells "." and the \s and \S classes the way java.util.regex reads
// them. It runs after check, so the pattern is known to be in the subset, and it
// is exact both ways: no rewrite matches a text the reference implementation
// would not, and none misses one it would.
func rewrite(pattern string) string {
	var builder strings.Builder
	builder.Grow(len(pattern) + 8)
	// DOTALL is a scope, not a switch: "(?s)" turns it on to the end of the
	// enclosing group, and both dialects agree on "." while it is on, so nothing
	// has to be rewritten there. scopes holds what each open group restores.
	dotAll := false
	var scopes []bool
	inClass := false
	for index := 0; index < len(pattern); index++ {
		switch pattern[index] {
		case '\\':
			next := index + 1
			if next == len(pattern) {
				builder.WriteString(pattern[index:])
				return builder.String()
			}
			switch pattern[next] {
			case 'Q':
				// Quoted text is characters, so nothing inside it is a dot or a
				// class to rewrite. check has already refused the closed forms
				// inside a character class.
				end := strings.Index(pattern[next+1:], `\E`)
				if end < 0 {
					builder.WriteString(pattern[index:])
					return builder.String()
				}
				builder.WriteString(pattern[index : next+1+end+2])
				index = next + 1 + end + 1
			case 's':
				if inClass {
					builder.WriteString(javaSpaceMembers)
				} else {
					builder.WriteString(javaSpace)
				}
				index = next
			case 'S':
				builder.WriteString(javaNonSpace)
				index = next
			default:
				builder.WriteString(pattern[index : next+1])
				index = next
			}
		case '[':
			if !inClass {
				inClass = true
				// A leading "]" is a literal, as check reads it.
				if index+1 < len(pattern) && pattern[index+1] == ']' {
					builder.WriteString("[]")
					index++
					continue
				}
			}
			builder.WriteByte('[')
		case ']':
			inClass = false
			builder.WriteByte(']')
		case '.':
			if inClass || dotAll {
				builder.WriteByte('.')
			} else {
				builder.WriteString(javaDot)
			}
		case '(':
			if inClass {
				builder.WriteByte('(')
				continue
			}
			last := flagGroupEnd(pattern, index)
			if last >= 0 {
				flags := pattern[index+2 : last]
				builder.WriteString(pattern[index : last+1])
				index = last
				if pattern[last] == ')' {
					// "(?s)" is not a group of its own: it sets the flag and is
					// the end of it, so there is nothing to restore.
					dotAll = applyFlags(flags, dotAll)
					continue
				}
				scopes = append(scopes, dotAll)
				dotAll = applyFlags(flags, dotAll)
				continue
			}
			scopes = append(scopes, dotAll)
			builder.WriteByte('(')
		case ')':
			if !inClass {
				if last := len(scopes) - 1; last >= 0 {
					dotAll = scopes[last]
					scopes = scopes[:last]
				}
			}
			builder.WriteByte(')')
		default:
			builder.WriteByte(pattern[index])
		}
	}
	return builder.String()
}

// flagGroupEnd reports where the flag run of a "(?..." group ends: the offset of
// the ":" that opens its body or the ")" that closes it. It answers -1 when the
// group is another form, such as a named group.
func flagGroupEnd(pattern string, index int) int {
	for scan := index + 2; scan < len(pattern); scan++ {
		switch pattern[scan] {
		case ':', ')':
			return scan
		case 'i', 'd', 'm', 's', 'u', 'x', 'U', '-':
			continue
		default:
			return -1
		}
	}
	return -1
}

// applyFlags is the one flag the rewrite has to follow. java.util.regex and RE2
// agree on what DOTALL means when it is on, but not on what "." means when it is
// off, so the walk has to know which one it is in.
func applyFlags(flags string, dotAll bool) bool {
	turningOff := false
	for _, flag := range flags {
		switch flag {
		case '-':
			turningOff = true
		case 's':
			dotAll = !turningOff
		}
	}
	return dotAll
}
