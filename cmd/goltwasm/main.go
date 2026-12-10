//go:build js && wasm

// Command goltwasm is the browser build of the library: the engine behind the
// playground in web/, compiled to WebAssembly so that a spec and a document
// never leave the page.
//
// It exports three globals and nothing else:
//
//	goltCompile(spec)     -> {"ok":true} | {"ok":false,"error":"..."}
//	goltRun(spec, input)  -> {"ok":true,"out":...} | {"ok":false,"error":"..."}
//	goltVersion           -> the build the page is running
//
// Every answer is a string, and every argument is a string: the page hands over
// the raw text it displays and gets raw text back. Parsing in JavaScript first
// would discard member order and the literal a number was written with, which
// are the two things this library exists to preserve.
package main

import (
	"encoding/json"
	"fmt"
	"syscall/js"

	"github.com/emmansun/golt"
)

// version is set by the build: -ldflags "-X main.version=<commit>".
var version = "dev"

// reply carries the result as a string rather than as an embedded JSON value.
// Embedded, the page would have to parse it and re-encode it to display it, and
// that round trip silently rewrites number literals and the order of integer
// members. A string survives untouched.
type reply struct {
	OK    bool   `json:"ok"`
	Out   string `json:"out,omitempty"`
	Error string `json:"error,omitempty"`
}

func encode(r reply) string {
	body, err := json.Marshal(r)
	if err != nil {
		// A reply that cannot encode is a fault in this file, not in the spec.
		// Saying so beats returning an empty string, which the page would show
		// as a transform that produced nothing.
		return `{"ok":false,"error":"the wasm build could not encode its reply"}`
	}
	return string(body)
}

func refused(err error) string { return encode(reply{Error: err.Error()}) }

// compile answers the question the editor asks while the spec is typed: does
// this load, and if not, why not. It compiles but does not transform, so a
// half-written spec costs nothing to check.
func compile(specJSON string) string {
	spec, err := golt.Decode([]byte(specJSON))
	if err != nil {
		return refused(fmt.Errorf("spec is not JSON: %w", err))
	}
	if _, err := golt.StandardRegistry().New(golt.ChainrOp, spec); err != nil {
		return refused(err)
	}
	return encode(reply{OK: true})
}

// run compiles the spec and applies it to one document, reporting a refusal
// rather than throwing: the page shows the reason next to the pane that caused
// it.
func run(specJSON, inputJSON string) string {
	spec, err := golt.Decode([]byte(specJSON))
	if err != nil {
		return refused(fmt.Errorf("spec is not JSON: %w", err))
	}
	transform, err := golt.StandardRegistry().New(golt.ChainrOp, spec)
	if err != nil {
		return refused(err)
	}
	input, err := golt.Decode([]byte(inputJSON))
	if err != nil {
		return refused(fmt.Errorf("input is not JSON: %w", err))
	}
	out, err := transform.Transform(input, nil)
	if err != nil {
		return refused(err)
	}
	encoded, err := json.Marshal(out)
	if err != nil {
		return refused(err)
	}
	return encode(reply{OK: true, Out: string(encoded)})
}

func main() {
	register := func(name string, fn func(args []js.Value) any) {
		js.Global().Set(name, js.FuncOf(func(_ js.Value, args []js.Value) any { return fn(args) }))
	}

	register("goltCompile", func(args []js.Value) any {
		if len(args) != 1 {
			return encode(reply{Error: "goltCompile needs (spec)"})
		}
		return compile(args[0].String())
	})

	register("goltRun", func(args []js.Value) any {
		if len(args) != 2 {
			return encode(reply{Error: "goltRun needs (spec, input)"})
		}
		return run(args[0].String(), args[1].String())
	})

	js.Global().Set("goltVersion", version)

	if ready := js.Global().Get("goltReady"); ready.Type() == js.TypeFunction {
		ready.Invoke()
	}

	// Returning from main ends the Go program and with it every function
	// registered above, so main waits for as long as the page lives.
	select {}
}
