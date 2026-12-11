package golt_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/emmansun/golt"
	"github.com/emmansun/golt/internal/doc"
	"github.com/emmansun/golt/internal/golden"
)

// BenchmarkTransform measures a compiled transform over every corpus record of
// its operation, cycling through them so that one unusual record does not decide
// the number. The document is cloned each iteration because a call may rewrite
// its input in place: that copy is part of what a caller pays to reuse a chain.
func BenchmarkTransform(b *testing.B) {
	ops, byOp := corpusByOp(b)
	for _, op := range ops {
		b.Run(op, func(b *testing.B) {
			transforms := make([]golt.Transform, len(byOp[op]))
			inputs := make([]any, len(byOp[op]))
			for index, record := range byOp[op] {
				spec, err := record.SpecValue()
				if err != nil {
					b.Fatal(err)
				}
				transform, err := golt.StandardRegistry().New(record.Op, spec)
				if err != nil {
					b.Fatal(err)
				}
				input, err := record.InputValue()
				if err != nil {
					b.Fatal(err)
				}
				transforms[index], inputs[index] = transform, input
			}
			b.ReportAllocs()
			b.ResetTimer()
			for iteration := 0; iteration < b.N; iteration++ {
				index := iteration % len(transforms)
				if _, err := transforms[index].Transform(doc.Clone(inputs[index]), nil); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkCompile measures compiling a spec, which a program does once per
// chain and then reuses. Every operation of the corpus is measured on its own
// spec, cycling through the records again.
func BenchmarkCompile(b *testing.B) {
	ops, byOp := corpusByOp(b)
	for _, op := range ops {
		b.Run(op, func(b *testing.B) {
			specs := make([]any, len(byOp[op]))
			for index, record := range byOp[op] {
				spec, err := record.SpecValue()
				if err != nil {
					b.Fatal(err)
				}
				specs[index] = spec
			}
			registry := golt.StandardRegistry()
			b.ReportAllocs()
			b.ResetTimer()
			for iteration := 0; iteration < b.N; iteration++ {
				if _, err := registry.New(op, specs[iteration%len(specs)]); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkDecode measures reading a document, which every caller does once per
// document before transforming it. The sizes are approximate: the large ones are
// the same entry repeated, so the cost per byte is what the number shows.
func BenchmarkDecode(b *testing.B) {
	for _, document := range documents() {
		b.Run(document.name, func(b *testing.B) {
			b.SetBytes(int64(len(document.data)))
			b.ReportAllocs()
			b.ResetTimer()
			for iteration := 0; iteration < b.N; iteration++ {
				if _, err := golt.Decode(document.data); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkEncode measures writing a document back out. json.Marshal reaches
// Object.MarshalJSON, so the number is the model's own writer plus the dispatch
// through encoding/json, which is the path a program that answers in JSON takes.
func BenchmarkEncode(b *testing.B) {
	for _, document := range documents() {
		value, err := golt.Decode(document.data)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(document.name, func(b *testing.B) {
			b.SetBytes(int64(len(document.data)))
			b.ReportAllocs()
			b.ResetTimer()
			for iteration := 0; iteration < b.N; iteration++ {
				if _, err := json.Marshal(value); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// documents is the set Decode and Encode are measured on: one shape a spec node
// looks like, and the same entry repeated to two sizes.
func documents() []struct {
	name string
	data []byte
} {
	return []struct {
		name string
		data []byte
	}{
		{"typical", []byte(`{"a":1,"b":[1,2,3],"c":{"d":"e"},"f":{"g":"h"}}`)},
		{"4kib", repeatedDocument(4 << 10)},
		{"64kib", repeatedDocument(64 << 10)},
	}
}

// corpusByOp groups the records a transform can be benchmarked on, in the order
// the corpus first names each operation.
func corpusByOp(b *testing.B) ([]string, map[string][]*golden.Record) {
	b.Helper()
	records, err := golden.Load(corpusPath)
	if err != nil {
		b.Fatal(err)
	}
	byOp := make(map[string][]*golden.Record)
	var ops []string
	for _, record := range records {
		if record.ExpectError || !record.HasExpected() {
			continue
		}
		if _, seen := byOp[record.Op]; !seen {
			ops = append(ops, record.Op)
		}
		byOp[record.Op] = append(byOp[record.Op], record)
	}
	return ops, byOp
}

// repeatedDocument returns a document of about size bytes: one object wrapped in
// an array, repeated whole times.
func repeatedDocument(size int) []byte {
	entry := `{"id":1,"name":"item","tags":["a","b"],"ok":true},`
	return []byte(fmt.Sprintf(`{"items":[%s{}]}`, strings.Repeat(entry, size/len(entry))))
}
