package shift

import (
	"fmt"
	"strconv"

	"github.com/emmansun/golt/internal/doc"
	"github.com/emmansun/golt/internal/pathelement"
	"github.com/emmansun/golt/internal/trace"
)

// Transformer is a compiled shift spec. It is immutable, so one Transformer can
// serve any number of transforms, but not two at the same time.
type Transformer struct {
	root  *composite
	rules []string
}

// New compiles a shift spec, which must be a JSON object.
func New(specTree any) (*Transformer, error) {
	if specTree == nil {
		return nil, fmt.Errorf("Shiftr expected a spec of Map type, got 'null'.")
	}
	object, ok := specTree.(*doc.Object)
	if !ok {
		return nil, fmt.Errorf("Shiftr expected a spec of Map type, got %T", specTree)
	}
	var rules []string
	root, err := newComposite(rootKey, object, "", &rules)
	if err != nil {
		return nil, err
	}
	return &Transformer{root: root, rules: rules}, nil
}

// RulePaths returns the left hand side path of every leaf of the spec, in the
// order the spec lists them. The paths name the rules a trace reports on.
func (t *Transformer) RulePaths() []string {
	return append([]string(nil), t.rules...)
}

// Transform shifts input, and returns the member of the output the spec wrote to
// the root. A spec that writes nothing at the root yields nil, which is how an
// output document with no root is reported.
func (t *Transformer) Transform(input any) any {
	return t.transform(input, nil)
}

// TransformWithRecorder is Transform that also reports the matches and writes
// of every rule to recorder. A nil recorder makes it Transform.
func (t *Transformer) TransformWithRecorder(input any, recorder *trace.Recorder) any {
	return t.transform(input, recorder)
}

func (t *Transformer) transform(input any, recorder *trace.Recorder) any {
	out := doc.NewObject()

	// The root is part of the walked path, so that "#" has a level to count
	// against even at the top of the document.
	walked := &pathelement.WalkedPath{}
	walked.SetRecorder(recorder)
	walked.Add(input, pathelement.NewMatched(rootKey))

	t.root.apply(rootKey, input, walked, out)

	value, _ := out.Get(rootKey)
	return value
}

// outputPath renders where a write landed, starting from the whole document.
// keys is the path the writer resolved: its first key is the root member the
// output is wrapped in, which is not part of the document path.
func outputPath(out *doc.Object, keys []string) string {
	path := trace.Root
	var current any = out
	for index, key := range keys {
		if index == 0 {
			if object, ok := current.(*doc.Object); ok {
				current, _ = object.Get(key)
			}
			continue
		}
		switch container := current.(type) {
		case *doc.Array:
			// An auto-expanding "[]" step appends, so after the write the slot
			// it produced is the last one; name that index rather than the
			// step's placeholder.
			if key == "[]" {
				key = strconv.Itoa(container.Len() - 1)
			}
			path = trace.JoinIndexText(path, key)
			if position, err := strconv.Atoi(key); err == nil && position >= 0 {
				current, _ = container.At(position)
			} else {
				current = nil
			}
		default:
			path = trace.JoinKey(path, key)
			if object, ok := container.(*doc.Object); ok {
				current, _ = object.Get(key)
			} else {
				current = nil
			}
		}
	}
	return path
}
