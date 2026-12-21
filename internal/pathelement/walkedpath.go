package pathelement

import (
	"github.com/emmansun/golt/internal/doc"
	"github.com/emmansun/golt/internal/trace"
)

// MatchedElement is what an element captured when it matched a key.
//
// It is mutable for one reason: hashCount. A composite increments the count of
// its parent every time one of its children matches, which is how "[#2]" can ask
// two levels up how many matches there have been and use that as an array index.
// That turns a map into a list without the spec having to know the keys.
type MatchedElement struct {
	key       string
	subKeys   []string
	hashCount int

	// origSize is the size an array had when the walk entered it. A modifier
	// needs it to tell "this index was in the input" from "this index was
	// padded on to the end", which is the whole difference between the
	// operations that may add a value and the ones that may only overwrite.
	origSize int
	isArray  bool
}

// NewMatched returns a match for key with no captured sub keys.
func NewMatched(key string) *MatchedElement {
	return &MatchedElement{key: key, subKeys: []string{key}}
}

// NewArrayMatched returns the match of one index of an array, remembering the
// size the array had when it was entered.
func NewArrayMatched(key string, origSize int) *MatchedElement {
	return &MatchedElement{key: key, subKeys: []string{key}, origSize: origSize, isArray: true}
}

// NewMatchedWithSubKeys returns a match for key whose wildcard captured subKeys.
// The full key is always sub key 0.
func NewMatchedWithSubKeys(key string, subKeys []string) *MatchedElement {
	keys := make([]string, 0, len(subKeys)+1)
	keys = append(keys, key)
	keys = append(keys, subKeys...)
	return &MatchedElement{key: key, subKeys: keys}
}

// Key is the key that matched.
func (m *MatchedElement) Key() string { return m.key }

// OrigSize returns the size the array had when it was entered, and whether this
// match is an array index at all.
func (m *MatchedElement) OrigSize() (int, bool) {
	if m == nil || !m.isArray {
		return 0, false
	}
	return m.origSize, true
}

// SubKeyRef returns sub key index: "tag-Foo-Bar" matched by "tag-*-*" has
// sub key 0 "tag-Foo-Bar", 1 "Foo" and 2 "Bar".
func (m *MatchedElement) SubKeyRef(index int) (string, bool) {
	if index < 0 || index >= len(m.subKeys) {
		return "", false
	}
	return m.subKeys[index], true
}

// SubKeyCount returns how many sub keys there are, the full key included.
func (m *MatchedElement) SubKeyCount() int { return len(m.subKeys) }

// HashCount returns how many children have matched so far.
func (m *MatchedElement) HashCount() int { return m.hashCount }

// IncrementHashCount records one more match below this element.
func (m *MatchedElement) IncrementHashCount() { m.hashCount++ }

// PathStep is one level of a walk: the input at that level, and what matched it.
type PathStep struct {
	// TreeRef is the value of that level of the document.
	TreeRef any
	// Matched is what the spec element captured.
	Matched *MatchedElement
}

// WalkedPath is the stack of levels walked so far, used to resolve references.
type WalkedPath struct {
	steps    []PathStep
	recorder *trace.Recorder
}

// SetRecorder hands the walk a recorder to report matches and writes to. A
// recorder belongs to one call, so the compiled spec never holds one; the walk
// created for a call carries it for as long as that call runs.
func (w *WalkedPath) SetRecorder(recorder *trace.Recorder) { w.recorder = recorder }

// Recorder returns the recorder of the call, or nil when the call is untraced.
func (w *WalkedPath) Recorder() *trace.Recorder { return w.recorder }

// Add pushes one level.
func (w *WalkedPath) Add(treeRef any, matched *MatchedElement) {
	w.steps = append(w.steps, PathStep{TreeRef: treeRef, Matched: matched})
}

// RemoveLast pops the level just walked.
func (w *WalkedPath) RemoveLast() {
	if len(w.steps) > 0 {
		w.steps = w.steps[:len(w.steps)-1]
	}
}

// Len returns how deep the walk currently is.
func (w *WalkedPath) Len() int { return len(w.steps) }

// Last returns the level just walked.
func (w *WalkedPath) Last() (PathStep, bool) { return w.FromEnd(0) }

// At returns the level at index, counting from the bottom of the walk.
func (w *WalkedPath) At(index int) (PathStep, bool) {
	if index < 0 || index >= len(w.steps) {
		return PathStep{}, false
	}
	return w.steps[index], true
}

// DocumentPath renders the document path the walk reached, starting at step
// start. The first steps are the wrapper and the spec root the operations add
// before they touch the document, so the path the document sees begins at
// index 2.
//
// A key is joined as an index when the level above it held an array, which is
// the only way to tell "0" the index apart from "0" the member name.
func (w *WalkedPath) DocumentPath(start int) string {
	path := trace.Root
	for index := start; index < len(w.steps); index++ {
		step := w.steps[index]
		if step.Matched == nil {
			continue
		}
		key := step.Matched.Key()
		if index > 0 {
			if _, isArray := w.steps[index-1].TreeRef.(*doc.Array); isArray {
				path = trace.JoinIndexText(path, key)
				continue
			}
		}
		path = trace.JoinKey(path, key)
	}
	return path
}

// FromEnd returns the level fromEnd levels up, counting the level just walked as
// zero. That is the numbering the "&" and "$" references use.
func (w *WalkedPath) FromEnd(fromEnd int) (PathStep, bool) {
	index := len(w.steps) - 1 - fromEnd
	if index < 0 || index >= len(w.steps) {
		return PathStep{}, false
	}
	return w.steps[index], true
}
