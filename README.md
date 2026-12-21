# golt

[![CI](https://github.com/emmansun/golt/actions/workflows/ci.yml/badge.svg)](https://github.com/emmansun/golt/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/emmansun/golt.svg)](https://pkg.go.dev/github.com/emmansun/golt)
[![License](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](LICENSE)

`golt` is a Go implementation of [JOLT](https://github.com/bazaarvoice/jolt) — spec-driven
JSON-to-JSON transformation, where the transformation rules are themselves a JSON document.
It targets drop-in compatibility with
[JOLT Community Edition](https://github.com/jolt-community/jolt-community), so an existing
JOLT chainr spec can be executed from Go without hand-converting it. On top of that it
provides a compact **mapping table** format for the common cases and command-line tools for
compiling, reviewing and tracing rules.

Try it in the browser: **[playground](https://emmansun.github.io/golt/)** — the same library
compiled to WebAssembly, so the spec and the document never leave the page. Switch the rules
between a chainr spec and a mapping table, open the Trace tab to see what each step changed
and which input leaves no rule claimed, or show the spec a table compiles to.

> **Unofficial.** golt is not affiliated with, endorsed by, or sponsored by Bazaarvoice, Inc.
> or the Jolt Community project. The names "JOLT" and "Jolt" are used only to state which
> specification dialect this project implements. See [NOTICE](NOTICE).

## TL;DR

golt has two audiences:

1. **Authoring a mapping table or chainr spec** — start with the bundled AI skill inside a
   clone, or write the table by hand and check it with the command-line tools. See
   [Authoring a mapping table or spec](#authoring-a-mapping-table-or-spec).
2. **Running a spec or mapping table** — call the Go library from a service, or run
   `goltmap` / `golttrace` from a shell. See
   [Running a spec or mapping table](#running-a-spec-or-mapping-table).

Capability status and implementation history are kept in [docs/status.md](docs/status.md);
per-release changes are in [docs/release-notes/](docs/release-notes/).

## Authoring a mapping table or spec

Most real transformations are a handful of copies, conversions, lookups and defaults, which a
**mapping table** expresses far more compactly than a raw JOLT spec. A hand-written
**chainr spec** remains the source of truth when a table cannot express the transform, such
as `cardinality`, `sort`, indexed or transpose shift paths, or multi-step logic.

### Use the bundled agent skill

The repository ships a `golt` skill that teaches an AI coding agent the mapping table
syntax, the compiler's refusals, the safe edit protocol and the lint/trace/coverage loop.
The canonical file is `.agents/skills/golt/SKILL.md`; it is copied to the paths agents read
at `.claude/skills/golt/SKILL.md`, `.github/skills/golt/SKILL.md` and
`.qoder/skills/golt/SKILL.md`, and [AGENTS.md](AGENTS.md) points to the same skill.

The intended setup for the skill as written is a clone of this repository:

```sh
git clone https://github.com/emmansun/golt.git
cd golt
```

Open the checkout in a coding agent that reads project instructions or skills (Claude Code,
Codex, Copilot, Qoder and similar), or tell the agent to read `AGENTS.md` /
`.agents/skills/golt/SKILL.md`. Then ask for what you need in natural language, for example
"write a mapping table that renames `order.id` to `orderId` and drops `order.secret`", or
"change the currency default and show the rule-level diff". The agent compiles and validates
the table, runs lint, trace and coverage checks, and follows
[docs/editing.md](docs/editing.md) when changing an existing table. The skill assumes a
checkout: its commands use `go run ./cmd/...` and its references point at `docs/` in this
repository. Authoring with an agent therefore needs Go 1.26 or later for those commands.

To use the skill from another project, copy `.agents/skills/golt/SKILL.md` into that
project's agent skill directory and install the command-line tools below so the skill can
call `goltmap`, `goltlint` and `golttrace` directly; copy the referenced docs alongside it
or point the agent at this repository for the details.

### Write and check a table by hand

Install the command-line tools (inside a checkout, use `go run ./cmd/goltmap` instead of
`goltmap`):

```sh
go install github.com/emmansun/golt/cmd/goltmap@latest
go install github.com/emmansun/golt/cmd/goltlint@latest
go install github.com/emmansun/golt/cmd/golttrace@latest
```

Write `mapping.json`:

```json
{"lookups": {
  "country": {"entries": {"US": "United States", "FR": "France"}}
},
 "rules": [
  {"from": "order.id", "to": "orderId"},
  {"from": "items[].sku", "to": "lines[].code"},
  {"to": "lines[].quantity", "fn": "toInteger", "from": "items[].qty"},
  {"from": "origin", "to": "originCountry", "lookup": "country", "unknown": "drop"},
  {"to": "currency", "default": "USD"},
  {"from": "order.secret", "drop": true}
]}
```

Then compile, transform and check it:

```sh
goltmap -table mapping.json -explain -text               # rules, lookups, templates and generated spec rules
goltmap -table mapping.json -graph mermaid               # rule relation graph (also json or dot)
goltmap -table mapping.json                              # compiled chainr spec
goltlint -table mapping.json                             # static checks and suggestions
golttrace -table mapping.json -input input.json -strict  # trace and coverage
goltmap -table mapping.json -input input.json            # transform one document
```

When changing an existing table, keep the table as the source of truth and use the review
flags:

```sh
goltmap -before old.json -after mapping.json -text
goltmap -before old.json -after mapping.json -fixtures fixtures/ -text  # fixture impact
goltmap -table mapping.json -witness -fixtures fixtures/ -text         # inputs for uncovered targets
```

`-before`/`-after` compares business rules, lookups and templates after template expansion
and reports option, template and generated-spec changes separately. `-fixtures` replays
fixtures through both tables and marks each `changed`, `candidate` or `unaffected`.
`-witness` proposes a traced input for each rule or lookup entry the fixtures missed and
lists unreachable targets as gaps. See [docs/editing.md](docs/editing.md) for the full edit
protocol, [docs/mapping.md](docs/mapping.md) for table syntax, lookup modes, templates,
explain/diff/witness/graph and every compiler refusal, [docs/lint.md](docs/lint.md) for lint
findings and suggestions, and [docs/trace.md](docs/trace.md) for trace and coverage.

By default a lookup rule compiles to a call to `_golt_lookup`, a modifier function the
`mapping` package registers in the golt process, so its compiled spec runs through golt and
not another JOLT implementation. `"mode": "stock"` expands each lookup at compile time into
literal shift rules, making the compiled spec portable stock JOLT at the cost of size and
the limits listed in [docs/mapping.md](docs/mapping.md#lookup-modes); `"dedupe": true`
shares one dictionary per group of scalar lookup rules in stock mode.

To try rules without installing anything, use the
[playground](https://emmansun.github.io/golt/) in mapping table mode.

## Running a spec or mapping table

### From Go

`go get github.com/emmansun/golt` and compile a chainr spec once; the compiled chain serves
any number of documents:

```go
file, err := os.Open("chainr.json")
if err != nil {
	return err
}
defer file.Close()

spec, err := golt.DecodeReader(file) // *golt.Object; comments allowed, member order kept
if err != nil {
	return err
}
chain, err := golt.Chain(spec) // chainr spec: an array of operation entries
if err != nil {
	return err // *golt.SpecError: the chain or one of its steps is malformed
}

document, err := golt.Decode(input) // *golt.Object, *golt.Array, json.Number
if err != nil {
	return err
}
out, err := chain.Transform(document, nil) // each step receives what the previous one produced
if err != nil {
	return err
}
return json.Marshal(out)
```

A single operation compiles by name with `golt.StandardRegistry().New("shift", spec)`. A
mapping table compiles with the `mapping` package:

```go
import "github.com/emmansun/golt/mapping"

chain, err := mapping.ChainJSON(table) // or mapping.CompileJSON for the chainr spec
if err != nil {
	return err // names the rule the table got wrong
}
out, err := chain.Transform(document, nil)
```

`mapping.Compose` joins mapping tables and chainr fragments into one chain and returns its
spec and compiled chain; `goltmap -compose` does the same from JSON.

A compiled `Transform` holds its spec read only, so several goroutines may call `Transform`
on one chain at the same time, each with a document of its own. The document is what cannot
be shared: `default`, `modify`, `remove` and `cardinality` edit the container they are
handed, while `shift` and `sort` build a new output, so pass a copy if you need the input
afterwards. Documents are `*golt.Object` / `*golt.Array` rather than `map[string]any` /
`[]any` because JOLT keeps object member order and grows arrays in place; number literals
stay `json.Number`. `golt.RegisterFunction` lets a `modify-*` spec call a custom function,
and a custom operation is compiled from a `Registry` of your own. The `utils` package
carries the `JoltUtils` helpers (`Navigate`, `Store`, `Remove`, `CompactJson`, ...).

`chain.Trace(document, nil)` runs the same chain on copies and returns the output, every
step's changes and writes, the input leaves no rule claimed, the rules the input never
exercised and lookup entry coverage for compiled mappings. A compiled mapping chain also
carries provenance back to the business rule and lookup entry that produced each generated
rule. A mapping table compiled with runtime lookups calls `_golt_lookup`, which the
`mapping` package registers for the process; do not hand that spec to another JOLT
implementation. Compile the table with `"mode": "stock"` for a portable spec (see
[docs/mapping.md](docs/mapping.md#lookup-modes)).

### From the command line

```sh
goltmap -table mapping.json -input input.json              # transform one document
goltmap -table mapping.json -out spec.json                 # export the compiled chainr spec
goltmap -compose fragments.json -input input.json          # compose tables/chainr fragments and run
goltmap -compose fragments.json -out chainr.json           # export the composed chainr spec
goltmap -table mapping.json -hash                          # canonical spec SHA-256
goltlint -spec spec.json                                   # lint a chainr spec
golttrace -spec spec.json -input input.json -strict        # trace a chainr spec
golttrace -table mapping.json -input input.json -strict    # trace a mapping table
```

`fragments.json` is a JSON array whose entries are mapping table objects or chainr spec
arrays. `goltmap -hash` prints a stable content hash (`golt.CanonicalHash`) suitable for a
build or deployment step. Flags, exit codes and report shapes are documented in
[docs/mapping.md](docs/mapping.md), [docs/lint.md](docs/lint.md) and
[docs/trace.md](docs/trace.md).

## Why

JOLT is widely used to reshape JSON at the edge of systems that were never designed to know
about each other — mapping partner-specific payloads, normalising document schemas, reshaping
events before they hit a search index. Its specs are configuration, often written by people
who are not programmers, and often maintained long after the code that originally consumed
them is gone.

Rewriting the surrounding service in Go otherwise means one of three bad options: keep a JVM
sidecar, maintain a second parallel rule set, or discover that the Go replacement silently
diverges on the edge cases the original handled. golt exists to remove that last risk, by
making "does the Go port produce the same document" a testable question instead of a hope.

## Compatibility contract

This is what golt promises, and what it explicitly does not. The detailed, testable form of
this contract lives in [docs/semantics.md](docs/semantics.md).

| Level | Meaning |
| --- | --- |
| **Guaranteed** | Given the same spec and the same input document, golt produces the same JSON *structure* (same keys, same array order, same nesting) as JOLT Community Edition. Every guarantee here is backed by a differential test against the Java implementation. |
| **Best effort** | Number-to-text rendering, `java.util.regex` dialect coverage, and JVM-specific numeric type dispatch. golt reproduces the JVM behaviour by default, but the residual deviation list is finite, published, and will never silently change. |
| **Not supported** | The `"operation": "some.pkg.CustomTransform"` reflective loading path. Go has no equivalent of loading an arbitrary class by fully-qualified name. Custom operations are registered explicitly instead. |

Two things golt will never do: invent DSL extensions that JOLT does not have, and silently
accept a spec that JOLT would reject.

## Documentation

- [docs/mapping.md](docs/mapping.md) — mapping table syntax, lookups, templates, compiler
  refusals, explain, diff, witnesses, fixture impact, relation graph and metadata
- [docs/editing.md](docs/editing.md) — safe edit protocol for changing a mapping table
- [docs/lint.md](docs/lint.md) — lint findings, replace suggestions, duplicate kinds and CLI
- [docs/trace.md](docs/trace.md) — trace report schema, provenance, coverage and CLI
- [docs/semantics.md](docs/semantics.md) — JOLT compatibility contract and deviations
- [docs/status.md](docs/status.md) — capability matrix and milestone history
- [docs/release-notes/](docs/release-notes/) — per-version release notes
- [docs/performance.md](docs/performance.md) — measured performance notes
- [docs/runner.md](docs/runner.md) — differential corpus runner
- [AGENTS.md](AGENTS.md) and `.agents/skills/golt/SKILL.md` — instructions for AI agents
  working with or authoring golt mappings

## Design principles

1. **Semantics before performance.** A fast wrong answer is worse than a slow right one.
   Optimisation happens only after the differential suite is green.
2. **Every behaviour has a Java counterpart test.** If a behaviour cannot be pinned to a
   fixture or a unit test from the Java project, it is a design decision that must be
   written down in [docs/semantics.md](docs/semantics.md) before it is coded.
3. **No silent fallbacks.** Unsupported syntax fails at spec-construction time, not at
   transform time on production data.
4. **Explicit iteration order.** Go map iteration is randomised; every internal container
   that carries ordering semantics uses an explicit slice.

## Requirements

Go 1.26 or later. No cgo.

## Versioning

golt is on `0.x`. Version history is in [docs/release-notes/](docs/release-notes/). The
promise is compatibility with the reference, so where the two disagree it is the port that
moves — in any release, since a difference is a bug rather than a promise.

- The exported names of the root package — `Decode`, `DecodeReader`, `NewObject`, `NewArray`,
  `Object`, `Array`, `Transform`, `Contextual`, `Context`, `SpecError`, `Factory`, `Registry`,
  `NewRegistry`, `StandardRegistry`, `Chain`, `Chainr`, `ErrUnknownOp`, `ChainrOp`,
  `RegisterFunction`, `Function`, `Trace`, `StepTrace`, `ChangeKind`, `ChangeAdded`,
  `ChangeRemoved`, `ChangeChanged`, `Change`, `TraceWrite`, `UnresolvedWrite`, `Coverage`,
  `RuleCoverage`, `TableCoverage`, `CanonicalJSON`, `CanonicalHash`, `Provenance`,
  `RuleOrigin`, `TableOrigin`, `Origin`, `OriginKind`, `OriginRule`, `OriginTableEntry`,
  `OriginTableFallback`, `OriginGenerated`, `TableEntryRef` and `LookupCall` — do not change
  within `0.x`. One may be added in a minor release; one may be removed or renamed only by
  raising the minor version.
- `mapping` carries the same promise for its entry points: `Compile`, `CompileJSON`, `Chain`,
  `ChainJSON`, `Compose`, `ComposeJSON`, `Explain`, `ExplainJSON`, `Diff`, `DiffJSON`,
  `Witnesses`, `WitnessesJSON`, `AffectedFixtures`, `AffectedFixturesJSON`, `Graph`,
  `GraphJSON` and `LookupFunctionName`, and for their result types and status constants.
- `lint` carries the same promise for `Check`, `CheckSpec`, `CheckTable`, `CheckDocument`,
  `Options`, `Spec`, `Table`, `Document`, `Report`, `Finding`, `Suggestion`, `Duplicate`,
  `SizeEntry`, `Location`, the finding, suggestion and duplicate code constants and the
  severity constants.
- `internal/` carries no promise, and neither does the shape of the report `cmd/goltdiff`
  writes.
- `utils` carries the same promise, and its names froze with `v0.2.0`: `Navigate`,
  `NavigateStrict`, `NavigateOrDefault`, `NavigateSafe`, `Store`, `Remove`, `RemoveRecursive`,
  `CompactJson`, `IsVacantJson`, `IsBlankJson`, `ListKeyChains`, `ListKeyChainsFrom`,
  `ToSimpleTraversrPath`, `ErrNoPath`, `ErrNilSource` and `ErrUnsupported`.
- Behaviour is promised by [docs/semantics.md](docs/semantics.md). Its deviation list may
  shrink; widening one is a breaking change and needs a minor version.
- A spec the reference implementation accepts will not start failing at spec-construction
  time in a patch release.

## Contributing

The most useful thing to send is an issue containing a JOLT spec plus the input and output
golt gets wrong — a failing case is worth more than a patch, because it becomes a permanent
differential test. The differential corpus, benchmarks and reference comparison live in
`tools/` and [docs/runner.md](docs/runner.md); run `gofmt -l .`, `go vet ./...` and
`go test ./...` before sending a change.

## License

Apache License 2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).

golt is a derivative work of JOLT and JOLT Community Edition, both Apache-2.0:
Copyright 2013-2023 Bazaarvoice, Inc., Copyright 2025 Jolt Community.
