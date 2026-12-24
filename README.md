# golt

[![CI](https://github.com/emmansun/golt/actions/workflows/ci.yml/badge.svg)](https://github.com/emmansun/golt/actions/workflows/ci.yml)
[![Latest tag](https://img.shields.io/github/v/tag/emmansun/golt.svg?sort=semver&label=latest%20tag)](https://github.com/emmansun/golt/tags)
[![Go Reference](https://pkg.go.dev/badge/github.com/emmansun/golt.svg)](https://pkg.go.dev/github.com/emmansun/golt)
[![License](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](LICENSE)

`golt` is a Go implementation of [JOLT](https://github.com/bazaarvoice/jolt) — spec-driven
JSON-to-JSON transformation, where the transformation rules are themselves a JSON document.
golt works with two rule formats:

- **chainr spec** — JOLT's own format: an array of operations. Existing JOLT chainr specs
  run through golt without hand-conversion, targeting drop-in compatibility with
  [JOLT Community Edition](https://github.com/jolt-community/jolt-community).
- **mapping table** — a compact JSON table of source-to-target rules, functions, lookups,
  defaults and drops, compiled to a chainr spec. Ordinary rules use stock operations; lookup
  rules call golt's registered `_golt_lookup` function by default, or expand into pure stock
  shift rules with `"mode": "stock"`. It is easier to write and review for most everyday
  transformations.

The library, the `goltmap` / `golttrace` / `goltlint` / `goltverify` / `goltreview` commands and
the browser playground all work with both formats.

Try it in the browser: **[playground](https://emmansun.github.io/golt/)** — the same library
compiled to WebAssembly, so the spec and the document never leave the page. Switch the rules
between a chainr spec and a mapping table, open the Trace tab to see what each step changed
and which input leaves no rule claimed, Review to lint the rules, get witness inputs for the
rules and lookup entries the input and fixtures miss (load one into the Input pane or save it
as a fixture) and compare affected fixtures, Fixtures to keep a local list of inputs and
replay them in one run,
Explain to read every business rule with the spec rules it generates, Graph to draw the
relations between input paths, rules, lookups, templates and outputs as a diagram with kind
filters and neighbour highlighting (or switch to Mermaid or DOT text), Diff to compare the
pinned baseline with the current table by rule, lookup, template, option and compiled chain
alongside the affected fixtures, Optimize to propose conservative rewrites of a hand-written
spec and see the strict verification gate on the current fixtures, Lift to propose a mapping
table for a legacy spec (with its rejections when a shape is not supported) and adopt a
verified candidate as the table, or show the spec a table compiles to. The pane
headers also format or compact JSON without changing member order or number
literals, copy the exact text of the current view, share the whole
workspace (rules, input, mode, fixtures and pinned baseline) as a link, and export or
import it as a `golt-workspace.json` file.

> **Unofficial.** golt is not affiliated with, endorsed by, or sponsored by Bazaarvoice, Inc.
> or the Jolt Community project. The names "JOLT" and "Jolt" are used only to state which
> specification dialect this project implements. See [NOTICE](NOTICE).

## TL;DR

- **New to golt?** Install the CLI tools once and add the single-file
  [bundled agent skill](#shortest-path-let-an-agent-write-it) to your project — no clone —
  to go from natural language to a linted, traced table, or try the
  [playground](https://emmansun.github.io/golt/) with no install.
- **Writing a table by hand** — install the CLI tools and follow
  [Shortest path: write and check a table by hand](#shortest-path-write-and-check-a-table-by-hand).
- **Running an existing spec or table** — call the Go library from a service or use
  `goltmap` / `golttrace` from a shell; see
  [Running a spec or mapping table](#running-a-spec-or-mapping-table).
- **Reviewing or changing a table** — explain, graph, rule-level diff, fixture impact,
  witnesses and strict behaviour diff are grouped in
  [Reviewing and changing a table](#reviewing-and-changing-a-table).
- **Questions, ideas or something to share?** Use
  [GitHub Discussions](https://github.com/emmansun/golt/discussions) — Q&A, Ideas and
  Show and tell — and open an issue with the bug report form when a spec, table or input
  comes out wrong.

## Authoring a mapping table or spec

Start with a mapping table when copies, functions, lookups and defaults cover the job;
templates keep repeated groups short. Tables also support index-aligned array mappings.
Write a chainr spec by hand when a table cannot express the transform — `cardinality`,
`sort`, custom index or transpose shift paths, or multi-step logic. Both forms support lint
and trace; mapping tables additionally offer explain,
diff, witnesses and graph. A table file can be completed and checked structurally in an
editor with the shipped JSON Schema,
[schema/mapping-table.schema.json](schema/mapping-table.schema.json) (see
[Editor schema](docs/mapping.md#editor-schema)); the compiler stays the authority for
cross-rule checks.

### Install the CLI tools once

Both authoring paths use the same commands: `goltmap`, `goltlint`, `golttrace`,
`goltverify` and `goltreview`. Tagged [releases](https://github.com/emmansun/golt/releases) carry
prebuilt binaries for Linux, macOS and Windows on `amd64` and `arm64`; `v0.6.0`
is the first tag with archives. No Go toolchain is needed.

Download `golt_<version>_<os>_<arch>.tar.gz` (`.zip` on Windows), check it
against `SHA256SUMS`, and put the binaries on `PATH`. For example, on Linux
`amd64`:

```sh
version=$(curl -fsSL https://api.github.com/repos/emmansun/golt/releases/latest \
  | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p')
curl -fsSLO "https://github.com/emmansun/golt/releases/download/${version}/golt_${version}_linux_amd64.tar.gz"
curl -fsSLO "https://github.com/emmansun/golt/releases/download/${version}/SHA256SUMS"
grep "golt_${version}_linux_amd64.tar.gz" SHA256SUMS | sha256sum -c -
mkdir golt && tar -xzf "golt_${version}_linux_amd64.tar.gz" -C golt
mkdir -p ~/.local/bin
install -m 0755 golt/goltmap golt/goltlint golt/golttrace golt/goltverify golt/goltreview ~/.local/bin/
```

On macOS use `shasum -a 256 -c -` for the checksum step; on Windows extract the
`.zip` archive with `Expand-Archive`. Each archive holds the authoring commands
plus `goltdiff`, the differential corpus runner with its
`testdata/golden.jsonl` corpus, and `LICENSE`, `NOTICE` and `README.md`.
Prebuilt binaries answer `-version` with `<command> <tag>`.

With Go 1.26 or later the same commands install from source, and `-version`
reports the module version:

```sh
go install github.com/emmansun/golt/cmd/goltmap@latest
go install github.com/emmansun/golt/cmd/goltlint@latest
go install github.com/emmansun/golt/cmd/golttrace@latest
go install github.com/emmansun/golt/cmd/goltverify@latest
go install github.com/emmansun/golt/cmd/goltreview@latest
```

Inside a golt checkout, `go run ./cmd/goltmap`, `go run ./cmd/goltlint`,
`go run ./cmd/golttrace`, `go run ./cmd/goltverify` and `go run ./cmd/goltreview`
work without installing them.

### Shortest path: let an agent write it

The repository ships a `golt` skill that teaches an AI coding agent guided
authoring from a goal and samples, the mapping table syntax, the compiler's
refusals, the safe edit protocol and the lint/trace/coverage loop.
The canonical file is `.agents/skills/golt/SKILL.md`; it is copied to the paths agents read
at `.claude/skills/golt/SKILL.md`, `.github/skills/golt/SKILL.md` and
`.qoder/skills/golt/SKILL.md`, and [AGENTS.md](AGENTS.md) points to the same skill.

Using the skill does not require cloning golt. Put `SKILL.md` in your project or user agent
skills directory — for example `.agents/skills/golt/SKILL.md` (or the matching `.claude/`,
`.github/`, `.qoder/` path your agent reads). Downloading the one file is enough:

```sh
mkdir -p .agents/skills/golt
curl -fsSL https://raw.githubusercontent.com/emmansun/golt/main/.agents/skills/golt/SKILL.md \
  -o .agents/skills/golt/SKILL.md
```

Open your project in a coding agent that reads project instructions or skills (Claude Code,
Codex, Copilot, Qoder and similar), or tell the agent to read the `SKILL.md` path. Then ask
for what you need in natural language, for example "write a mapping table that renames
`order.id` to `orderId` and drops `order.secret`", or "change the currency default and show
the rule-level diff". When you only have a goal and a sample input/output, the skill guides
you through collecting samples, asking about ambiguities that change the result, summarizing
the rules and assumptions for confirmation, choosing a mapping table or chainr spec, then
compiling, linting, tracing and verifying with the CLI. The agent compiles and validates the
table, runs lint, trace and coverage checks, and uses the edit protocol from `docs/editing.md`
when changing an existing table. The skill calls the installed `goltmap`, `goltlint`,
`golttrace`, `goltverify` and `goltreview` commands and links the reference docs on GitHub, so it works
outside this repository. Clone this repository only if you want the full local documentation,
to contribute, or to work without installing the tools.

### Reviewing an existing transformation with Qoder, another agent or VS Code

The `golt-review` skill covers the review side: lint, trace coverage, fixture comparison,
`goltverify -optimize`, `goltverify -lift` and portable review evidence bundles through
`goltreview`, using the same CLI JSON reports and adoption gates. Its canonical file is
`.agents/skills/golt-review/SKILL.md` (mirrored to `.claude/`, `.github/` and `.qoder/`), and
the `golt` skill still covers authoring and editing.
In Qoder, open this repository and ask Qoder to use `golt-review`; opening this repository
already exposes `.qoder/skills/golt-review/SKILL.md`. For another project, copy that directory
to `<project>/.qoder/skills/golt-review/` or `~/.qoder-cn/skills/golt-review/`. The skill
uses the installed CLI and does not need the VS Code extension.

The VS Code-compatible extension in [plugins/vscode-golt](plugins/vscode-golt/README.md) renders the
same reports and review evidence bundles in a local Webview. Tagged GitHub Releases include
its `.vsix`; it can be installed in VS Code or Qoder IDE from that archive (or a locally
packaged build). It requires golt CLI `v0.8.0` or later on `PATH` (or configured with
`golt.cliDirectory`); it does not bundle or download the CLI. Before displaying or importing
a review bundle it invokes `goltreview -validate-bundle`, and JavaScript only presents the
validated bundle rather than reimplementing validation. Reports are read-only and
adoption writes a new file only through `goltverify -out` after explicit confirmation, with
at least one fixture and a `verified` gate, and never overwrites the source transformation.
A `verified` gate means verified on the supplied fixtures, not proven equivalent on every
input.

### Shortest path: write and check a table by hand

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
goltmap -table mapping.json                              # compiled chainr spec
goltmap -table mapping.json -input input.json            # transform one document
goltlint -table mapping.json                             # static checks and suggestions
golttrace -table mapping.json -input input.json -strict  # trace and coverage
```

### Lookup modes: runtime vs stock

By default a lookup rule compiles to a call to `_golt_lookup`, a modifier function the
`mapping` package registers in the golt process, so its compiled spec runs through golt and
not another JOLT implementation. `"mode": "stock"` expands each lookup at compile time into
literal shift rules, making the compiled spec portable stock JOLT at the cost of size and
the limits listed in [docs/mapping.md](docs/mapping.md#lookup-modes); `"dedupe": true`
shares one dictionary per group of scalar lookup rules in stock mode.

## Reviewing and changing a table

When a table exists or starts to grow, use the read-only views before editing and the change
checks after editing. All of them derive from the same compiler validation as `Compile`, so
a refused table has no views either.

```sh
goltmap -table mapping.json -explain -text               # rules, lookups, templates and generated spec rules
goltmap -table mapping.json -graph mermaid               # rule relation graph (also json or dot)
goltmap -before old.json -after mapping.json -text       # rule-level diff
goltmap -table mapping.json -fixtures fixtures/ -text                 # every fixture through the table
goltmap -before old.json -after mapping.json -fixtures fixtures/ -text  # fixture impact
goltmap -table mapping.json -witness -fixtures fixtures/ -text         # inputs for uncovered targets
golttrace -spec spec.json -witness -fixtures fixtures/ -text          # inputs for uncovered rules of a spec
golttrace -spec spec.json -witness -witness-fixtures-out spec.witnesses.json  # new fixture file from reported witnesses
golttrace -spec spec.json -input input.json -path '$.target' -text    # events that touched one path
goltverify -before old.json -after mapping.json -fixtures fixtures/    # strict behaviour diff
goltverify -optimize -spec spec.json -fixtures fixtures/ -out candidate.json  # proposed spec rewrites, verified on fixtures
goltverify -lift -spec spec.json -fixtures fixtures/ -out table.json           # proposed mapping table, verified on fixtures
goltreview -source table.json -input input.json -bundle-out review.json       # portable review evidence bundle
goltreview -source spec.json -optimize -fixtures fixtures/ -bundle-out review.json  # bundle with a proposal and its verification
goltreview -validate-bundle review.json                                       # standalone bundle validation
```

- `-explain -text` projects the table into business rules, lookup entries, templates and
  generated spec rules without running input.
- `-graph` exports input paths, rules, lookups, templates and output paths with typed
  `reads`, `writes`, `lookup`, `reverseOf`, `expands` and `fills` edges.
- `-before`/`-after` compares business rules, lookups and templates after template
  expansion and reports option, template and generated-spec changes separately.
- `-fixtures` with `-before`/`-after` replays fixtures through both tables and marks each
  `changed`, `candidate` or `unaffected`; with `-table` alone it runs every fixture through
  the table, reports one result per fixture and exits 1 when any fixture fails.
- `-witness` proposes a traced input for each rule or lookup entry the fixtures missed and
  lists unreachable targets as gaps. `golttrace -spec spec.json -witness` does the same for
  the uncovered rules of a hand written chainr spec: earlier steps are searched
  deterministically within an 8-step, 32-candidate and 256-search-state budget,
  unsupported paths, missing earlier-step mappings, budget exhaustion and steps without
  rule attribution appear under `unmeasured` with a reason (not a claim that they are
  unreachable), and every witness is traced through the compiled chain before it is
  reported. Adding `-witness-fixtures-out <path>` writes only the reported witnesses as a
  new fixture file that `goltverify -fixtures` accepts, and refuses an existing destination
  with `output-exists` or a destination inside the `-fixtures` directory with `usage`; pass
  the confirmed report's `reportHash` as `-expect-report-hash` to fail with `stale-preview`
  and create no file when the report changed after confirmation. The report `-out` must not
  overwrite the spec or fixtures.
- `golttrace -path` reports the events of the traced run that wrote, changed or failed to
  write one document path or a parent or child of it, with rule attribution for shift and
  modify-* steps; the report describes that one run and is not a complete lineage of the
  final value (see [docs/trace.md](docs/trace.md)).
- `goltverify` runs a before and an after program — a chainr spec or a mapping table on
  either side — over the same fixtures and compares the outputs strictly, with object member
  order, array order and number literals significant, into a gate of `verified`, `mismatch`
  or `unverified`. Passing verifies on the fixtures supplied, not equivalence: see
  [docs/verify.md](docs/verify.md).
- `goltverify -optimize -spec spec.json -fixtures fixtures/` proposes conservative rewrites of a
  hand written chainr spec: empty identity steps removed, adjacent literal `remove` or `default`
  steps merged, and repeated literal lookup dispatches rewritten to gather, dictionary and
  scatter shifts where the stock expansion shape and grouping conditions hold. The report pairs
  the proposal with the strict verification of the candidate on the fixtures; `-out` writes the
  candidate only when the gate is `verified`, without touching the input, and nothing is
  adopted on byte savings alone. See
  [docs/optimize.md](docs/optimize.md).
- `goltverify -lift -spec spec.json -fixtures fixtures/` proposes a mapping table for a
  legacy chainr spec that uses only the shapes a mapping table compiles to; a spec
  generated from a mapping table is the canonical case and is always recognized. Lifting is
  a strict subset with no partial lift and no raw pass-through: every unsupported construct
  is listed with a reason code and leaves the spec non-liftable with no candidate. The
  report pairs the proposal with the strict verification of the candidate table on the
  fixtures, and `-out` writes the table only when liftable and the gate is `verified`,
  without touching the input. See
  [docs/lift.md](docs/lift.md).
- `goltreview` assembles a portable review evidence bundle from explicit inputs: lint always
  runs, `-input` adds a one-run trace, paired `-before`/`-after` adds a strict comparison, and
  exactly one of `-optimize` or `-lift` adds a proposal with its verification on a non-empty
  `-fixtures`. Reports that did not run are recorded as `notRun` with a reason. Source and
  fixture names and payloads are excluded by default; `-include-source-names`,
  `-include-fixture-names` and `-include-payloads` retain them with matching privacy markers,
  and the bundle never contains absolute paths, user names or machine names. The bundle reuses
  the `goltverify` hashes over canonical program documents and the sorted fixture list; those
  hashes detect content mismatch or staleness and do not authenticate the producer.
  `-bundle-out` must name a new file. `goltreview -validate-bundle <path>` validates a bundle
  without generation inputs and reports `invalid-bundle` (exit 1) on failure; see
  [docs/review.md](docs/review.md).
- `goltmap`, `golttrace`, `goltverify` and `goltreview` accept `-error-format json` to write a
  failure as one JSON object with a stable code and the rule index or path involved, and every
  JSON review report carries `"schemaVersion": 1` for consumers.

Optional top-level `title`, `description` and `intent` strings document a table for readers;
compilation ignores them, and they never change the spec, hash or diff. The full edit
protocol is in [docs/editing.md](docs/editing.md); [docs/mapping.md](docs/mapping.md)
documents table syntax, lookup modes, templates, metadata, compiler refusals and each view.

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

The built-in operations compile to read-only transforms, so one chain may serve several
goroutines at the same time, each with a document of its own. A custom `Transform`
registered by the caller may keep state of its own and must guarantee its own concurrent
safety. The document is what cannot be shared: `default`, `modify`, `remove` and
`cardinality` edit the container they are handed, while `shift` and `sort` build a new
output, so pass a copy if you need the input afterwards. Documents are `*golt.Object` /
`*golt.Array` rather than `map[string]any` / `[]any` because JOLT keeps object member order
and grows arrays in place; number literals stay `json.Number`. `golt.RegisterFunction`
lets a `modify-*` spec call a custom function, and a custom operation is compiled from a
`Registry` of your own. The `utils` package carries the `JoltUtils` helpers (`Navigate`,
`Store`, `Remove`, `CompactJson`, ...).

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
goltlint -spec spec.json -apply -out fixed.json            # apply suggestions to a copy
golttrace -spec spec.json -input input.json -strict        # trace a chainr spec
golttrace -table mapping.json -input input.json -strict    # trace a mapping table
golttrace -spec spec.json -input input.json -path '$.a' -text   # events that touched one path
golttrace -spec spec.json -witness -fixtures fixtures/ -text    # inputs for uncovered rules
golttrace -spec spec.json -witness -witness-fixtures-out spec.witnesses.json  # new fixture file from reported witnesses
goltverify -before old.json -after mapping.json -fixtures fixtures/   # strict behaviour diff
goltverify -optimize -spec spec.json -fixtures fixtures/ -out candidate.json   # proposed spec rewrites
goltverify -lift -spec spec.json -fixtures fixtures/ -out table.json            # proposed mapping table
goltreview -source table.json -input input.json -bundle-out review.json         # portable review evidence bundle
goltreview -validate-bundle review.json                                        # validate a review bundle
```

`fragments.json` is a JSON array whose entries are mapping table objects or chainr spec
arrays. `goltmap -hash` prints a stable content hash (`golt.CanonicalHash`) suitable for a
build or deployment step. Flags, exit codes and report shapes are documented in
[docs/mapping.md](docs/mapping.md), [docs/lint.md](docs/lint.md),
[docs/trace.md](docs/trace.md), [docs/verify.md](docs/verify.md),
[docs/optimize.md](docs/optimize.md), [docs/lift.md](docs/lift.md) and
[docs/review.md](docs/review.md).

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

- [docs/dsl.md](docs/dsl.md) — guided tour of the JOLT JSON Transform DSL for golt
  readers: mental model, every operation, mapping tables, diagrams, a worked
  example, pitfalls and a cheat sheet
- [docs/mapping.md](docs/mapping.md) — mapping table syntax, lookups, templates, compiler
  refusals, structured errors, explain, diff, witnesses, fixture replay and impact, relation
  graph and metadata
- [schema/mapping-table.schema.json](schema/mapping-table.schema.json) — JSON Schema
  (draft-07) for mapping table files, for editor completion and structural validation
- [docs/editing.md](docs/editing.md) — safe edit protocol for changing a mapping table
- [docs/lint.md](docs/lint.md) — lint findings, suggestion kinds, applying suggestions on the original text, duplicate kinds and CLI
- [docs/trace.md](docs/trace.md) — trace report schema, path observations, spec witnesses,
  provenance, coverage and CLI
- [docs/verify.md](docs/verify.md) — strict behaviour diff between two programs, gates,
  report schema and `goltverify`
- [docs/optimize.md](docs/optimize.md) — conservative spec rewrite passes, conditions, byte
  counts, report schema, adoption gate and `goltverify -optimize`
- [docs/lift.md](docs/lift.md) — strict lift of legacy chainr specs to mapping tables, support
  and rejection matrix, report schema, adoption gate and `goltverify -lift`
- [docs/review.md](docs/review.md) — portable review evidence bundles: `goltreview` inputs,
  bundle schema, hashes, privacy defaults, `notRun` slots, coverage caveats and
  `goltreview -validate-bundle`
- [docs/semantics.md](docs/semantics.md) — JOLT compatibility contract and deviations
- [docs/status.md](docs/status.md) — capability matrix and milestone history
- [docs/roadmap.md](docs/roadmap.md) — current capability snapshot, release mapping and continuing quality gates
- [docs/release-notes/](docs/release-notes/) — per-version release notes
- [docs/performance.md](docs/performance.md) — measured performance notes
- [docs/runner.md](docs/runner.md) — differential corpus runner
- [AGENTS.md](AGENTS.md), `.agents/skills/golt/SKILL.md` and
  `.agents/skills/golt-review/SKILL.md` — instructions for AI agents authoring or reviewing
  golt mappings
- [plugins/vscode-golt/README.md](plugins/vscode-golt/README.md) — VS Code extension that
  renders lint, trace, verification, optimize and lift reports, validates and displays review
  bundles through `goltreview -validate-bundle`, and adopts verified candidates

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
  `RegisterFunction`, `Function`, `SetClock`, `Trace`, `TraceSchemaVersion`, `StepTrace`,
  `ChangeKind`, `ChangeAdded`, `ChangeRemoved`, `ChangeChanged`, `Change`, `TraceWrite`,
  `UnresolvedWrite`, `Coverage`, `RuleCoverage`, `TableCoverage`, `CanonicalJSON`,
  `CanonicalHash`, `Provenance`,
  `RuleOrigin`, `TableOrigin`, `Origin`, `OriginKind`, `OriginRule`, `OriginTableEntry`,
  `OriginTableFallback`, `OriginGenerated`, `TableEntryRef`, `LookupCall`, `ObservePath`,
  `PathSchemaVersion`, `PathEvent`, `PathReport`, `PathEventRuleWrite`,
  `PathEventUnresolvedWrite`, `PathEventStepChange`, `PathRelationExact`,
  `PathRelationAncestor`, `PathRelationDescendant`, `SpecWitnessSchemaVersion`, `Fixture`,
  `FixtureError`, `SpecWitness`, `SpecWitnessGap`, `UnmeasuredTarget`, `SpecWitnessReport`,
  `SpecWitnesses`, `SpecWitnessesJSON`, `UnmeasuredUnsupportedPath`,
  `UnmeasuredRequiresEarlierSteps`, `UnmeasuredNoRuleAttribution`,
  `UnmeasuredBudgetExhausted`, `SpecWitnessTraceFailed` and `SpecWitnessNotCovered` — do
  not change within `0.x`. One may be added in a minor
  release; one may be removed or renamed only by raising the minor version.
- `mapping` carries the same promise for its entry points: `Compile`, `CompileJSON`, `Chain`,
  `ChainJSON`, `Compose`, `ComposeJSON`, `Explain`, `ExplainJSON`, `Diff`, `DiffJSON`,
  `Witnesses`, `WitnessesJSON`, `AffectedFixtures`, `AffectedFixturesJSON`, `RunFixtures`,
  `RunFixturesJSON`, `RunChainFixtureInputs`, `Graph`, `GraphJSON`, `Error`, `AsError` and
  `LookupFunctionName`, and for their result types, `SchemaVersion` and the error code and
  status constants.
- `lint` carries the same promise for `Check`, `CheckSpec`, `CheckTable`, `CheckDocument`,
  `Apply`, `Options`, `ApplyOptions`, `Spec`, `Table`, `Document`, `Report`, `Finding`,
  `Suggestion`, `SuggestionRef`, `SkippedEdit`, `ApplyReport`, `Duplicate`, `SizeEntry`,
  `Location`, `SchemaVersion`, the finding, suggestion, duplicate and skip reason
  constants and the severity constants.
- `verify` carries the same promise for `CompileSpecJSON`, `CompileSpecValue`,
  `CompileTableJSON`, `CompileTableValue`, `CompileJSON`, `Compare`, `CompareJSON`, `GateFor`,
  `SortFixtures`, `HashFixtures`, `Program` (`Kind`, `Hash`), `Fixture`, `SchemaVersion`,
  `Comparison`, `Result`, `Difference`, `SideError`, `TraceReport`, `TraceSummary`, `RuleWrite`,
  `UnresolvedWrite`, and the status, gate, side, phase and difference kind constants.
- `review` carries the same promise for `SchemaVersion`, `Command`, the status, kind, scope,
  unmatched-input and not-run reason constants, `Bundle`, `Generator`, `Tools`, `Privacy`,
  `Document`, `Comparison`, `Fixtures`, `FixtureEntry`, `Reports`, `LintReport`, `TraceReport`,
  `VerificationReport`, `OptimizeReport`, `LiftReport`, `Coverage`, `TraceCoverage`, `RuleRef`,
  `TableCaveat`, `VerificationCoverage`, `Input`, `Build`, `Encode` and `Validate`.
- `optimize` carries the same promise for `Propose`, `ProposeJSON`, `SchemaVersion`,
  `Options`, `Stats`, `PassResult`, `Proposal`, and the pass applied, candidate and skipped
  status constants.
- `lift` carries the same promise for `Propose`, `ProposeJSON`, `SchemaVersion`, `Options`,
  `Rejection`, `StepReport`, `Metadata`, `Proposal`, and the step status and rejection code
  constants.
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
differential test. The bug report form asks for the minimum spec, the input, the expected and
actual output, whether Java JOLT was compared, and the golt version.

- Questions and usage help: [Discussions Q&A](https://github.com/emmansun/golt/discussions/categories/q-a)
- Ideas and early feature proposals: [Discussions Ideas](https://github.com/emmansun/golt/discussions/categories/ideas)
- Mappings, specs, review bundles and write-ups: [Discussions Show and tell](https://github.com/emmansun/golt/discussions/categories/show-and-tell)
- Wrong output, feature requests and documentation gaps: [issues](https://github.com/emmansun/golt/issues/new/choose)
- Security problems: report them privately as described in [SECURITY.md](SECURITY.md)

[CONTRIBUTING.md](CONTRIBUTING.md) covers the development setup, the checks CI runs, the
contribution rules and the corpus, benchmarks and reference comparison in `tools/` and
[docs/runner.md](docs/runner.md); run `gofmt -l .`, `go vet ./...` and `go test ./...` before
sending a change. Participation is covered by [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md).

## License

Apache License 2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).

golt is a derivative work of JOLT and JOLT Community Edition, both Apache-2.0:
Copyright 2013-2023 Bazaarvoice, Inc., Copyright 2025 Jolt Community.
