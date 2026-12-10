package pathelement

import (
	"regexp"
	"strings"
)

// starAll is the lone "*": it matches any key and captures nothing of its own.
type starAll struct{}

func (s *starAll) RawKey() string        { return "*" }
func (s *starAll) CanonicalForm() string { return "*" }

func (s *starAll) isAnyKey() {}

func (s *starAll) StringMatch(string) bool { return true }

func (s *starAll) Match(key string, walked *WalkedPath) *MatchedElement {
	// Matching a member of a list is a write to an index, and only an array
	// matched element carries the size the list had on entry, which is what a
	// default or a define needs to decide. An object member has no such size, so
	// the plain match is right there.
	if walked != nil {
		if last, ok := walked.Last(); ok {
			if size, isArray := last.Matched.OrigSize(); isArray {
				return NewArrayMatched(key, size)
			}
		}
	}
	return NewMatched(key)
}

// starSingle is a single "*" inside a key, such as "tag-*". It matches on prefix
// and suffix, so no regular expression is needed.
type starSingle struct {
	raw    string
	prefix string
	suffix string
}

func newStarSingle(key string) (*starSingle, error) {
	if countMatches(key, "*") != 1 {
		return nil, specError("StarSinglePathElement should have exactly one '*' in its key. Was: " + key)
	}
	if key == "*" {
		return nil, specError("StarSinglePathElement should not be a lone '*'. Was: " + key)
	}
	switch {
	case strings.HasPrefix(key, "*"):
		return &starSingle{raw: key, suffix: key[1:]}, nil
	case strings.HasSuffix(key, "*"):
		return &starSingle{raw: key, prefix: key[:len(key)-1]}, nil
	default:
		parts := strings.SplitN(key, "*", 2)
		return &starSingle{raw: key, prefix: parts[0], suffix: parts[1]}, nil
	}
}

func (s *starSingle) RawKey() string        { return s.raw }
func (s *starSingle) CanonicalForm() string { return s.raw }

// StringMatch reports whether literal matches, with the star capturing at least
// one character.
func (s *starSingle) StringMatch(literal string) bool {
	return strings.HasPrefix(literal, s.prefix) &&
		strings.HasSuffix(literal, s.suffix) &&
		len(literal) > len(s.prefix)+len(s.suffix)
}

func (s *starSingle) Match(key string, _ *WalkedPath) *MatchedElement {
	if !s.StringMatch(key) {
		return nil
	}
	captured := key[len(s.prefix) : len(key)-len(s.suffix)]
	return NewMatchedWithSubKeys(key, []string{captured})
}

// starDouble is two stars inside a key, such as "tag-*-*". Each star captures at
// least one character, and the middle literal is found as early as possible.
type starDouble struct {
	raw    string
	prefix string
	mid    string
	suffix string
}

func newStarDouble(key string) (*starDouble, error) {
	if countMatches(key, "*") != 2 {
		return nil, specError("StarDoublePathElement should have two '*' in its key. Was: " + key)
	}
	parts := strings.SplitN(key, "*", 3)
	switch {
	case strings.HasPrefix(key, "*") && strings.HasSuffix(key, "*"):
		return &starDouble{raw: key, mid: parts[1]}, nil
	case strings.HasSuffix(key, "*"):
		return &starDouble{raw: key, prefix: parts[0], mid: parts[1]}, nil
	case strings.HasPrefix(key, "*"):
		return &starDouble{raw: key, mid: parts[1], suffix: parts[2]}, nil
	default:
		return &starDouble{raw: key, prefix: parts[0], mid: parts[1], suffix: parts[2]}, nil
	}
}

func (s *starDouble) RawKey() string        { return s.raw }
func (s *starDouble) CanonicalForm() string { return s.raw }

func (s *starDouble) StringMatch(literal string) bool {
	if !strings.HasPrefix(literal, s.prefix) || !strings.HasSuffix(literal, s.suffix) {
		return false
	}
	return s.midIndex(literal) > 0
}

// midIndex finds the first place the middle literal can sit, given that each star
// has to capture at least one character. -1 means it does not fit.
func (s *starDouble) midIndex(literal string) int {
	start := len(s.prefix) + 1
	end := len(literal) - len(s.suffix) - 1
	if start >= end {
		return -1
	}
	offset := strings.Index(literal[start:end], s.mid)
	if offset < 0 {
		return -1
	}
	return offset + start
}

func (s *starDouble) Match(key string, _ *WalkedPath) *MatchedElement {
	if !s.StringMatch(key) {
		return nil
	}
	midStart := s.midIndex(key)
	midEnd := midStart + len(s.mid)
	return NewMatchedWithSubKeys(key, []string{
		key[len(s.prefix):midStart],
		key[midEnd : len(key)-len(s.suffix)],
	})
}

// starRegex is three or more stars, such as "a-*-*-*". It falls back to a
// reluctant regular expression: each star captures as little as it can.
type starRegex struct {
	raw     string
	pattern *regexp.Regexp
}

func newStarRegex(key string) (*starRegex, error) {
	pattern, err := regexp.Compile("^" + strings.ReplaceAll(escapeMetachars(key), "*", "(.+?)") + "$")
	if err != nil {
		return nil, specError("invalid star key " + key + ": " + err.Error())
	}
	return &starRegex{raw: key, pattern: pattern}, nil
}

func (s *starRegex) RawKey() string        { return s.raw }
func (s *starRegex) CanonicalForm() string { return s.raw }

func (s *starRegex) StringMatch(literal string) bool { return s.pattern.MatchString(literal) }

func (s *starRegex) Match(key string, _ *WalkedPath) *MatchedElement {
	found := s.pattern.FindStringSubmatch(key)
	if found == nil {
		return nil
	}
	return NewMatchedWithSubKeys(key, found[1:])
}

// escapeMetachars quotes the characters that would otherwise mean something to
// the regular expression. Each one is replaced once, however often it occurs.
func escapeMetachars(key string) string {
	seen := make(map[rune]bool, 4)
	for _, c := range key {
		switch c {
		case '(', '[', '{', '\\', '^', '$', '|', ')', '?', '+', '.':
			if !seen[c] {
				key = strings.ReplaceAll(key, string(c), "\\"+string(c))
				seen[c] = true
			}
		}
	}
	return key
}
