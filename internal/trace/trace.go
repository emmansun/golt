// Package trace holds the per-run recorder that the stock operations fill in
// and the path rendering helpers they share.
//
// A compiled transform is read only and may serve several calls at once, so the
// recorder is created per call by the trace entry point and handed to the
// transform through the walked path. Nothing about a traced call is stored on
// the compiled spec.
package trace

import (
	"strconv"
	"strings"
	"unicode"
)

// RuleStat is what one rule of a spec did during a traced run.
type RuleStat struct {
	// Rule identifies the rule by the path its left hand side spells.
	Rule string
	// Matches counts the document levels the rule claimed.
	Matches int
	// Writes counts the places the rule wrote. A matched rule may write
	// nothing: a shift leaf with a null right hand side only claims its input.
	Writes int
	// Unresolved counts writes whose output path could not be resolved, which
	// the operations abandon silently.
	Unresolved int
}

// Write is one value a rule placed at a document path.
type Write struct {
	// Rule identifies the rule that wrote, by its left hand side path.
	Rule string
	// From is the source path for a shift write; it is empty for an in-place
	// modify, whose source is an expression rather than a path.
	From string
	// To is the document path written.
	To string
}

// Unresolved is a write a matched rule attempted but could not place, because
// an output path reference such as "&3" named a level that was not walked.
type Unresolved struct {
	Rule string
	From string
}

// Recorder collects the matches and writes of one run of one step.
type Recorder struct {
	rules      []string
	stats      []RuleStat
	writes     []Write
	unresolved []Unresolved
	matched    []string
	callHook   func(rule int, name string, args []any, result any, present bool)
}

// NewRecorder returns a recorder for a spec whose rules are named by rules, in
// the order the spec listed them. The slice is copied: the caller's rule table
// belongs to the compiled transform and outlives the call.
func NewRecorder(rules []string) *Recorder {
	recorder := &Recorder{
		rules: append([]string(nil), rules...),
		stats: make([]RuleStat, len(rules)),
	}
	for index, rule := range rules {
		recorder.stats[index].Rule = rule
	}
	return recorder
}

// Match records that a rule claimed a document path.
func (r *Recorder) Match(rule int, path string) {
	if r == nil {
		return
	}
	if rule >= 0 && rule < len(r.stats) {
		r.stats[rule].Matches++
	}
	r.matched = append(r.matched, path)
}

// Write records that a rule placed a value on a document path. from is the
// source path for a shift; it may be empty for a modify.
func (r *Recorder) Write(rule int, from, to string) {
	if r == nil {
		return
	}
	name := ""
	if rule >= 0 && rule < len(r.stats) {
		r.stats[rule].Writes++
		name = r.stats[rule].Rule
	}
	r.writes = append(r.writes, Write{Rule: name, From: from, To: to})
}

// UnresolvedWrite records a write a rule attempted but could not resolve.
func (r *Recorder) UnresolvedWrite(rule int, from string) {
	if r == nil {
		return
	}
	name := ""
	if rule >= 0 && rule < len(r.stats) {
		r.stats[rule].Unresolved++
		name = r.stats[rule].Rule
	}
	r.unresolved = append(r.unresolved, Unresolved{Rule: name, From: from})
}

// SetCallHook installs a callback for modifier function calls. The hook gets
// the rule index of the leaf making the call, the function name, the evaluated
// arguments, and the result and whether a result was present. A hook belongs to
// one traced run; a compiled spec never holds one.
func (r *Recorder) SetCallHook(hook func(rule int, name string, args []any, result any, present bool)) {
	if r == nil {
		return
	}
	r.callHook = hook
}

// Call reports one modifier function call. It does nothing when no hook is
// installed, so an ordinary traced run paid no cost for provenance.
func (r *Recorder) Call(rule int, name string, args []any, result any, present bool) {
	if r == nil || r.callHook == nil {
		return
	}
	r.callHook(rule, name, args, result, present)
}

// Rules returns a copy of every rule's statistics.
func (r *Recorder) Rules() []RuleStat {
	stats := make([]RuleStat, len(r.stats))
	copy(stats, r.stats)
	return stats
}

// Writes returns the writes in the order they happened.
func (r *Recorder) Writes() []Write {
	writes := make([]Write, len(r.writes))
	copy(writes, r.writes)
	return writes
}

// Unresolved returns the abandoned writes in the order they happened.
func (r *Recorder) Unresolved() []Unresolved {
	unresolved := make([]Unresolved, len(r.unresolved))
	copy(unresolved, r.unresolved)
	return unresolved
}

// MatchedPaths returns the document paths rules claimed, in order. A leaf that
// only fed a function argument is in the list too: the path was read.
func (r *Recorder) MatchedPaths() []string {
	paths := make([]string, len(r.matched))
	copy(paths, r.matched)
	return paths
}

// Root is the path of the whole document.
const Root = "$"

// JoinKey appends an object member to a document path. A key that is not a
// plain identifier is quoted, the way cmd/goltdiff quotes one, so a path with a
// dot in a key cannot be confused with two levels.
func JoinKey(prefix, key string) string {
	if plainIdentifier(key) {
		if prefix == "" {
			return key
		}
		return prefix + "." + key
	}
	quoted := "[" + strconv.Quote(key) + "]"
	if prefix == "" {
		return quoted
	}
	return prefix + quoted
}

// JoinIndexText appends an array index to a document path. The text is kept as
// written so that an unresolved auto-expanding "[]" stays visible rather than
// being guessed at.
func JoinIndexText(prefix, index string) string {
	if prefix == "" {
		return "[" + index + "]"
	}
	return prefix + "[" + index + "]"
}

func plainIdentifier(key string) bool {
	if key == "" {
		return false
	}
	for _, r := range key {
		if r != '_' && r != '$' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// JoinSpecPath appends one left hand side key of a spec to the path naming it.
// The root of a spec is "$"; keys are joined with dots because the canonical
// form of an element already escapes dots inside a literal key.
func JoinSpecPath(prefix, key string) string {
	if prefix == "" {
		return Root
	}
	if key == "" {
		return prefix
	}
	return prefix + "." + key
}

// PlainJoin joins raw path segments with dots, used for the temp paths the
// mapping compiler writes inside the document.
func PlainJoin(segments ...string) string {
	return strings.Join(segments, ".")
}
