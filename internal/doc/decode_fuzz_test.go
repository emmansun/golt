package doc_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"testing"

	"github.com/emmansun/golt/internal/doc"
)

// FuzzDecodeAgreesWithEncodingJSON is the safety net for replacing the reader's
// token loop with a scanner of its own: on input without comments, doc.Decode
// must accept exactly what encoding/json accepts and give back the same value.
// Comments are skipped here because they are legal for golt and not for
// encoding/json, and that difference is what testdata/json.jsonl measures.
//
// The corpus seeds it with the shapes that matter — empty containers, escapes,
// supplementary characters, repeated keys — so a mutation starts from JSON and
// drifts outwards, which is where the interesting refusals are.
func FuzzDecodeAgreesWithEncodingJSON(f *testing.F) {
	for _, seed := range []string{
		`{}`, `[]`, `{"a":1}`, `[1,2,3]`, `"x"`, `null`, `true`, `0`, `-1.5e3`,
		`{"a":{"b":[1,true,null,"s"]}}`,
		`"\u00e9\uD83D\uDE00"`,
		`{"k":"v","k2":"v2"}`,
	} {
		f.Add([]byte(seed))
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 1<<14 {
			t.Skip("keep the corpus small: size is not what this target measures")
		}
		if bytes.Contains(data, []byte("//")) || bytes.Contains(data, []byte("/*")) {
			t.Skip("a comment is legal here and not to encoding/json")
		}

		want, wantErr := decodeWithEncodingJSON(data)
		got, gotErr := doc.Decode(data)

		if (wantErr == nil) != (gotErr == nil) {
			t.Fatalf("encoding/json refused with %v, doc.Decode with %v, for %q",
				wantErr, gotErr, data)
		}
		if wantErr != nil {
			return
		}
		if normalised := normalise(got); !reflect.DeepEqual(normalised, want) {
			t.Fatalf("doc.Decode gave %#v, encoding/json gave %#v, for %q",
				normalised, want, data)
		}
	})
}

// decodeWithEncodingJSON is the reference reading, with the two decisions that
// make it comparable: numbers stay json.Number, and trailing data is refused
// the way Decode refuses it.
func decodeWithEncodingJSON(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("trailing data")
	}
	return value, nil
}

// normalise turns the document model into the shapes encoding/json produces, so
// that the two can be compared without teaching reflect about order: objects
// become maps, which do not remember it.
func normalise(value any) any {
	switch typed := value.(type) {
	case *doc.Object:
		out := make(map[string]any, typed.Len())
		for _, key := range typed.Keys() {
			member, _ := typed.Get(key)
			out[key] = normalise(member)
		}
		return out
	case *doc.Array:
		out := make([]any, typed.Len())
		for index := range out {
			item, _ := typed.At(index)
			out[index] = normalise(item)
		}
		return out
	}
	return value
}
