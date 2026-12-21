# golt

[![CI](https://github.com/emmansun/golt/actions/workflows/ci.yml/badge.svg)](https://github.com/emmansun/golt/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/emmansun/golt.svg)](https://pkg.go.dev/github.com/emmansun/golt)
[![License](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](LICENSE)

**Status: `v0.4.0` is released.** All 11 spec aliases —
`shift`, `default`, `remove`, `sort`, `cardinality` and the six `modify-*` names — plus the
`chainr` that runs them in sequence are implemented, and the differential corpus is green in
full: 250 records, none unimplemented, none mismatching. 67 of them pin what JOLT *refuses*,
so a malformed spec is measured as well as a correct one. `v0.2.0` added `utils`, the port of
`JoltUtils`, with a corpus of its own — 1,108 records the reference answered — and `v0.2.1` is
the patch that corpus found. `v0.2.2` narrowed what the compatibility contract leaves open: the
`java.util.regex` constructs RE2 reads differently (`.`, `\s` and `\S` now read as Java reads
them, leaving `$` the one residual), and the reflection boundary, which two records now measure
instead of a paragraph in the semantics contract. `v0.3.0` is the first minor release since
`v0.2.0`: it adds `DecodeReader` and `Chain` as one-line entry points, reads a spec file the way
`JsonUtils` does — comments included, measured by 34 records in `testdata/json.jsonl` — and states
the concurrency contract correctly, with CI running the suite under `-race`. `v0.4.0` is the third
minor release: it finishes the chain — the `Chainr` type, the sublist call, the two reports about
a chain's steps and `RegisterNoSpec` — and changes what a call costs, with reading a 64 KiB
document going from 4.9 ms to 0.68 ms and a round trip from 9.3 ms to 1.5 ms. Of `json-utils`,
the one part a caller depends on is the reader; the rest of the module is a Jackson facade. What
the library still does not contain is stated in
[the v0.4.0 release notes](docs/release-notes/v0.4.0.md),
[the v0.3.0 ones](docs/release-notes/v0.3.0.md),
[the v0.2.2 ones](docs/release-notes/v0.2.2.md),
[the v0.2.1 ones](docs/release-notes/v0.2.1.md),
[the v0.2.0 ones](docs/release-notes/v0.2.0.md),
[the v0.1.0 ones](docs/release-notes/v0.1.0.md) and [docs/status.md](docs/status.md), rather
than left to be discovered.

`golt` is a Go implementation of [JOLT](https://github.com/bazaarvoice/jolt) — spec-driven
JSON-to-JSON transformation, where the transformation rules are themselves a JSON document.
It targets drop-in compatibility with
[JOLT Community Edition](https://github.com/jolt-community/jolt-community), so an existing
JOLT chainr spec can be executed from Go without hand-converting it.

Try it in the browser: **[playground](https://emmansun.github.io/golt/)** — the same library
compiled to WebAssembly, so the spec and the document never leave the page. Switch the rules
between a chainr spec and a mapping table, open the Trace tab to see what each step changed
and which input leaves no rule claimed, or show the spec a table compiles to.

> **Unofficial.** golt is not affiliated with, endorsed by, or sponsored by Bazaarvoice, Inc.
> or the Jolt Community project. The names "JOLT" and "Jolt" are used only to state which
> specification dialect this project implements. See [NOTICE](NOTICE).

## Why

JOLT is widely used to reshape JSON at the edge of systems that were never designed to know
about each other — mapping partner-specific payloads, normalising document schemas, reshaping
events before they hit a search index. Its specs are configuration, often written by people
who are not programmers, and often maintained long after the code that originally consumed
them is gone.

Rewriting the surrounding service in Go currently means one of three bad options: keep a JVM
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

## Status

See [docs/status.md](docs/status.md) for the full capability matrix (11 operations,
43 built-in functions, 11 path element types). Construction order is driven by
testability, not by feature count:

- [x] P0 — Java golden generator: 183 records over 141 fixtures, committed as `testdata/golden.jsonl`
- [x] P1 — Go differential runner (`cmd/goltdiff`): diffs golt against the corpus, writes a JSON report
- [x] P2 — Core: dot-notation parser, 11 path elements, `TraversalStep` chain, `shift` (63/63 fixtures green)
- [x] P3 — `modify-overwrite` / `modify-default` / `modify-define`, `default`, `cardinality`, plus all 43 built-in functions
- [x] P4 — `remove`, `sort` and `chainr`: the whole corpus green, none unimplemented
- [x] P5 — Compatibility hardening: the numeric matrix (`testdata/functions.jsonl`, 1,762 records) and the regex dialect gate
- [x] P6 — Rejection coverage: 67 records for malformed specs, so refusing the wrong spec is measured too
- [x] P7 — Fuzzing: a target over the spec space, seeded from the corpus, and the two crashes it found
- [x] P8 — `JoltUtils`: `utils.Navigate`, `Store`, `Remove`, `CompactJson` and the key-chain walks, plus `testdata/utils.jsonl`
- [x] P9 — The reader: `golt.Decode` reads a spec file the way `JsonUtils` does, comments included, plus `testdata/json.jsonl`
- [x] P10 — The library surface: `golt.DecodeReader` and `golt.Chain` as one-line entry points, and the concurrency contract stated correctly
- [x] P11 — The rest of `Chainr`: `TransformRange` for a sublist, `Contextual` and the two reports built on it, and `RegisterNoSpec` for a step that takes no spec
- [x] P12 — Benchmarks: a compiled transform per operation, `Registry.New` on the same specs, and `Decode`, so that an optimisation has a before
- [x] P13 — The reader's scanner: `doc.Decode` no longer goes through `json.Decoder.Token`, 4.9x to 6.9x, with a fuzz target holding it to `encoding/json`
- [x] P14 — Capacity hints in the reader and `Clone`, and a writer that appends once instead of marshalling every key: a 64 KiB round trip from 9.3 ms to 1.5 ms
- [x] P15 — Mapping tables: `mapping` compiles a rule table of `from`/`to`/`fn`/`lookup`/`default`/`drop` entries into a chainr spec, with `cmd/goltmap` and [docs/mapping.md](docs/mapping.md)
- [x] P16 — Trace and coverage: `Chainr.Trace` reports every step's changes and rule statistics, with `cmd/golttrace` and [docs/trace.md](docs/trace.md)
- [x] P17 — Provenance, fragments and lint: compiled chains keep rule provenance and lookup entry coverage, `mapping.Compose` joins fragments, `golt.CanonicalJSON`/`CanonicalHash` give stable content identity, and `lint` / `cmd/goltlint` check specs before they run
- [x] P18 — Stock lookups without repetition: `"mode": "stock"` expands lookups into portable shift literals, `"dedupe": true` shares one dictionary per rule group, and `testdata/stock.jsonl` replays the 117 Java-produced records
- [x] P19 — Rule-level review and the edit loop: `mapping.Diff`, `Explain`, `Witnesses` and `AffectedFixtures` project a table and its changes at business rule level, with `goltmap` review flags, optional top-level metadata, lint replace suggestions and [docs/editing.md](docs/editing.md)
- [x] P20 — Rule relation graph: `mapping.Graph` exports input, rule, lookup, template and output nodes with typed edges as JSON, Mermaid or DOT, with `goltmap -graph`

P0 covers every fixture that describes a transform. The 21 that do not — spec-loading
assertions and Java API helpers — are enumerated in
[tools/goldengen/README.md](tools/goldengen/README.md#what-is-not-covered). The
twenty-second, `modifier/validation/specThatShouldFail.json`, is the suite's own list of
specs JOLT asserts are refused; P6 turned it into records, alongside 43 probes for the shapes
a spec can be wrong in. Both are run through the reference implementation, so the corpus
records what JOLT did rather than what a table assumed — which is how one probe turned out to
be legal after all.

P1 is the measuring instrument, not a result. Every record now passes, so the
`unimplemented` count — the coverage figure — reached zero with P4;
[docs/runner.md](docs/runner.md) describes the comparison rules and the report format.

P5 closed the semantics contract. `testdata/functions.jsonl` holds 1,762 calls the reference
implementation answered, replayed by `TestTheStockFunctionMatrix`, and `internal/javaregex`
refuses the patterns RE2 cannot read the way `java.util.regex` does — and rewrites the three
that it can, so a dialect gap is a construction error instead of a silent "no value".

P7 added the instrument a corpus cannot be. `FuzzSpecAndDocument` feeds arbitrary specs and
documents to all nine operations and asserts the one property no record can state: the answer
is a `*SpecError`, an `ErrUnknownOp` or a document, never a panic. Two crashes fell out of the
first minutes, both a write that would have made the document contain itself — something JSON
cannot express and the reference implementation only notices while serialising — and the
third finding was a spec key whose path names no element. They are closed and written down as
S21 and S22; the crashing inputs are committed under `testdata/fuzz/`, and CI fuzzes for 30
seconds on every push.

P8 ported `JoltUtils` to `utils`, the one part of the reference implementation a caller reaches
for without writing a spec. No fixture calls it, so it got the treatment the stock functions got
in P5: `tools/goldengen/UtilsGen.java` calls `JoltUtils` itself over seventeen documents and the
paths that name nothing, and `testdata/utils.jsonl` holds the 1,108 answers, replayed by
`TestTheUtilsCorpus`. That corpus found a behaviour on its first run that no fixture could have
described — `Remove` past the end of an array pads it there, so the removal *lengthens* the
array — and `v0.2.1` is that fix. Where the reference throws, `utils` returns one of three errors
a caller can branch on with `errors.Is`; the reference's oddities — the dot before an index in a
`SimpleTraversr` path, an empty container that is an object member but not an array element — are
kept, because a caller relying on them is relying on the reference's behaviour.

`v0.2.2` is the patch those two corpora made possible, and it deals with the two entries the
contract still carried as prose. `internal/javaregex` rewrites what the two dialects read
differently wherever Java's meaning has an exact spelling in RE2 — `.` outside a DOTALL scope,
and the `\s` and `\S` classes — and `testdata/functions.jsonl` grew forty-eight records to
measure it: eight texts, the five Java line terminators plus a vertical tab, a tab and a space,
through six calls each. `$` is the one residual no zero-width rewrite can express, and it stays
published. S11 got the same treatment from the other side: the two `chainr` records that name a
Java class are the cases JOLT's own `chainr/specformat` fixtures assert, and they carry
`reflection`, so golt's unregistered-name refusal is measured as the same verdict at the same
phase rather than described in a paragraph.

P9 came from reading `json-utils` instead of assuming it. The module is a facade over Jackson,
and all but one decision is `encoding/json` in a line — except that `JsonUtils` turns
`ALLOW_COMMENTS` on, and 63 of JOLT's 164 fixtures cannot be read without it. A spec file
written for JOLT may therefore carry `//` and `/* */` notes, and `golt.Decode` now drops both
forms the way Jackson does: a comment becomes whitespace, so it separates two tokens instead
of joining them; a string and its escapes are copied untouched; an unclosed block comment is
an error. `testdata/json.jsonl` holds 34 answers from `JsonUtils` itself — thirty comment
positions, nine of them refusals because the boundary matters on both sides, and four fixtures
quoted verbatim — and `TestTheJSONCorpus` replays them. The rest of the module stays out:
`customJsonUtil` needs a module system to configure a mapper golt does not have, `classpathTo*`
is what `embed` is for, and an `error` already says what `JsonMarshalException` says.

P10 left the spec language alone and looked at the two calls every program makes. Reading a
spec was `os.ReadFile` followed by `Decode`, and compiling a chain was
`StandardRegistry().New(ChainrOp, chainSpec)`; `golt.DecodeReader` and `golt.Chain` now do each
in one line. The concurrency paragraph in the `Transform` documentation was describing the wrong
object as well: a compiled transform holds its spec read only and can serve any number of
documents at once, while the *document* is what a call may rewrite in place.
`TestOneChainServesManyDocuments` runs one compiled chain from eight goroutines, and CI runs the
suite under `-race`.

P11 returned to `Chainr` for the three calls it had left out. `transform(from, to, input,
context)` runs a sublist of the steps, which the reference offers for testing a chain one
stretch at a time; it is `TransformRange` now, refusing the four ranges the reference's own test
expects a `TransformException` for. `hasContextualTransforms` and `getContextualTransforms`
needed a distinction Go does not share: Java decides what a step reads by the interfaces it
implements, while every golt step gets the context because the interface carries one, so
`Contextual` is a marker method and `modifyTransform` implements it. The same file answered a
third question the same way — whether an entry may omit `spec`, which is `SpecDriven` on the Java
side — and `Registry.RegisterNoSpec` now says so for `sort` and for anything else that takes
none. The two fixtures the reference has for this, `chainr/increments` and `chainr/context`, are
the cases in `chainr_range_test.go` and `chainr_context_test.go`.

P15 and P16 turn from the reference implementation to the person writing a spec.
`mapping` compiles a compact table of source-to-target rules, with functions,
lookups and defaults, into a chainr spec built from the stock operations. Copy,
function, default and drop rules are portable JOLT behaviour. Lookup rules
follow the table's optional `mode`: the default `"runtime"` calls
`_golt_lookup`, a modifier function the package registers for the process, so
the spec must be run through golt rather than handed to another JOLT
implementation; `"stock"` expands each lookup at compile time into literal shift
rules, a portable stock spec with a larger size and exact string entries (see
[docs/mapping.md](docs/mapping.md)). The result can still be inspected, traced,
or replaced by a hand written spec. `Chainr.Trace` runs a chain on copies and
reports what each step changed, where every rule wrote, which input leaves no rule
claimed and which rules the data never exercised; `docs/trace.md` gives the report
format and the coverage rules, and `cmd/golttrace -strict` turns either gap into a
failing exit status.

P17 answers the questions after "does it transform?": why a generated rule
exists, what a chain is made of, and what is wrong with a spec before it runs.
A mapping compiled chain attaches `Provenance` to its `Chainr`, so `Trace`
reports each rule's business rules and lookup table entry and `Coverage.Tables`
says which lookup entries a run used and which it did not, in both runtime and
stock mode; `UnusedRules` leaves generated table rules to that report instead
of hiding a business rule among dictionary entries. `mapping.Compose` combines
mapping tables and chainr fragments into one chain, shifting provenance steps
and renaming colliding lookup table names in the report. `golt.CanonicalJSON`
and `CanonicalHash` write one compact encoding that keeps member order and
number literals, which `goltmap -hash` uses as a stable content hash. The
`lint` package and `cmd/goltlint` check specs, tables and documents for unknown
operations and functions, undefined lookup tables, nested chainr, duplicate
`ruleSetId`/`version` pairs, specs hidden in escaped JSON strings, duplicate
subtrees and the largest subtree contributors; [docs/lint.md](docs/lint.md) has
the details.

P18 made stock-mode lookup specs portable without letting their size grow linearly with every
rule that reads a table. `"dedupe": true` (stock mode only) groups scalar lookup rules by
table, `unknown` policy and default text and compiles a group of at least two rules into a
gather shift, one dictionary shift and the main scatter shift; the staging members never
reach the output, and tests compare deduped and plain stock output over every corpus case.
The generated stock specs are measured against Java: the synthetic tables in
`mapping/testdata/stock_cases.json` pass through `tools/stockcases` and `StockGen.java` to
produce `testdata/stock.jsonl` (117 records from 24 tables), and `TestStockGolden` requires
both the frozen spec and the Java output to match. A read-only measurement against a private
rule set, whose names and data are not committed, recorded the practical effect: its 84-kB
forward table was 82.1% lookup dictionaries and compiled to 46,283 bytes, with dedupe
reducing that by 92.8% to 3,310 bytes (96.1% smaller than the original); its 46-kB reverse
table compiled to 34,866 bytes and dedupe reduced that by 90.6% to 3,272 bytes (92.9% smaller
than the original), with Java JOLT and golt agreeing on every fixture run.

P19 turned to changing a table safely. `mapping.Diff` and `DiffJSON` compare two tables
at the business rule level after template expansion: rule identity survives insertion and
removal (`added`, `removed`, `changed`, `moved`), lookup renames are only asserted when
the value identifies one key, and generated spec changes are kept apart so an option or
compiler change cannot hide as a business rule change. `mapping.Explain` projects one
table into its rules, lookups, templates, generated spec rules and compiled chain hash
without running input, while `Witnesses` and `AffectedFixtures` answer which gaps remain
and which fixtures a change touched. A table may carry optional top-level `title`,
`description` and `intent` strings for readers; compilation ignores them and they never
enter the spec or hash. `lint` findings carry structured replace suggestions for near
misses, and [docs/editing.md](docs/editing.md) writes the edit loop down: edit the table,
diff it, lint it, replay fixtures, fill gaps with witnesses and report the result.
`goltmap` exposes the views through `-before`/`-after`, `-explain`, `-witness`,
`-fixtures`, `-text` and `-fail-on-diff`.

P20 exported the relations between those rules. `mapping.Graph` and `GraphJSON` return a
deterministic graph of input paths, rules, lookup tables, templates and output paths,
with typed `reads`, `writes`, `lookup`, `reverseOf`, `expands` and `fills` edges; a lookup
table is one node however many entries it holds. `Mermaid()` and `DOT()` render the graph
with positional node IDs and escaped labels, and `goltmap -graph json|mermaid|dot`
writes either form. Both views derive from the same parse and validation as `Compile`,
so a table the compiler refuses has no graph or explanation either.

The effort model for the full-parity target is roughly 9,500 to 9,900 lines of Go; scope lives in the milestone table of [docs/status.md](docs/status.md).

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

## Usage

Every operation is compiled into `StandardRegistry`, including `chainr`. A single
operation is compiled by name:

```go
file, err := os.Open("spec.json")
if err != nil {
	return err
}
defer file.Close()

spec, err := golt.DecodeReader(file)  // *golt.Object: member order kept, comments dropped
if err != nil {
	return err
}

shift, err := golt.StandardRegistry().New("shift", spec)
if err != nil {
	return err                       // *golt.SpecError: malformed spec
}

document, err := golt.Decode(input)  // any JSON-shaped input
if err != nil {
	return err
}

out, err := shift.Transform(document, nil)  // *golt.Object, *golt.Array, json.Number
if err != nil {
	return err
}

return json.Marshal(out)
```

A chain is compiled from the array of entries a chainr spec is:

```go
chain, err := golt.Chain(chainSpec) // []entry: operation + spec
if err != nil {
	return err                       // *golt.SpecError: the chain or one of its steps is malformed
}

out, err := chain.Transform(document, nil)  // each step receives what the previous one produced
```

A compiled `Transform` holds its spec read only, so a chain compiled once serves any
number of documents: several goroutines may call `Transform` at the same time, each
with a document of its own. The document is what cannot be shared — `default`,
`modify`, `remove` and `cardinality` edit the container they are handed, while `shift`
and `sort` build a new output — so a caller that needs the input afterwards passes a
copy. Documents are `*golt.Object` / `*golt.Array` rather than `map[string]any` /
`[]any`: JOLT keeps object member order and grows arrays in place, so neither Go
built-in can carry the contract.

`golt.Chain` compiles with the standard registry; a spec that names an operation of
your own needs the `Chain` method of the `Registry` you registered it on.

A spec cannot call a function the library does not know, unless the caller says so:
`golt.RegisterFunction(name, fn)` adds one to the table a `modify-*` spec may call, for a
case where the reference implementation expects its test to reach in by reflection.
Registration belongs in `init`; a stock name cannot be replaced, and a spec compiled
before the call keeps the bindings it was built with.

The helpers that sit beside the transformers are in `utils`, under the names `JoltUtils` gave
them. They walk and write the same documents `Decode` produces:

```go
value := utils.Navigate(document, "a", "b", 0)          // the value, or nil
previous, err := utils.Store(document, 9, "a", "b", 0)  // writes, answers what was there
if err != nil {
	return err                       // ErrNoPath, ErrNilSource or ErrUnsupported
}
```

### Mapping tables

Writing a JOLT spec by hand is most of the work of using JOLT, and most real
specs are a handful of copies, conversions, lookups and defaults. The `mapping`
package compiles a declarative table into a chainr spec of the stock operations —
adding nothing to the DSL and changing nothing in the compatibility contract for
copy, function, default and drop rules:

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

```go
chain, err := mapping.ChainJSON(table) // or mapping.CompileJSON for the chainr spec
if err != nil {
	return err // names the rule the table got wrong
}
out, err := chain.Transform(document, nil)
```

By default a lookup rule calls `mapping.LookupFunctionName` (`_golt_lookup`), a
modifier function the package registers with `golt` for the process, and its
table data stays in that process rather than in the generated spec. A compiled
spec with a runtime lookup rule must therefore run through golt, not be handed
to another JOLT implementation; keep the table and run it through `mapping`.
Add `"mode": "stock"` to expand lookups at compile time into literal shift
rules: the compiled spec is portable stock JOLT, at the cost of a larger spec
and the limits listed in [docs/mapping.md](docs/mapping.md) (exact string
entries and defaults, no `normalize`, scalar source values). For a table whose
scalar lookup rules share a table, `"dedupe": true` compiles each group as one
dictionary shift instead of repeating the entries in every rule; the output is
identical and the spec shrinks accordingly.

The table is validated as it is compiled: conflicting paths, a target written
twice, an unknown function or lookup table, an unused lookup table, or a
malformed path is an error before any document arrives. Repeated rule groups can
be declared under `templates` and inserted with
`{"expand": name, "with": {...}}`: parameters are declared explicitly and
substituted as strings when the table is compiled, and templates cannot expand
other templates. Paths, wildcard alignment, function arguments, lookup tables,
templates, defaults and the generated chain are described in
[docs/mapping.md](docs/mapping.md); `goltmap` on the command line prints the
spec a table compiles to or transforms a document with it.

`mapping.Compose` joins mapping tables and chainr specs into one chain and
returns its spec and compiled chain; `goltmap -compose` does the same from JSON
and `goltmap -hash` prints the canonical spec hash. A compiled chain keeps
provenance, so a trace reports which business rule or lookup entry produced
each generated rule and which entries of each lookup table a run used.

Reviewing a table uses the same source of truth. Optional top-level `title`,
`description` and `intent` members document the table for readers and never
change the compiled spec, its hash or diff equality. `goltmap -table mapping.json
-explain` prints the static rule, lookup, template and generated-spec view, and
`-graph json`, `-graph mermaid` or `-graph dot` prints the rule relation graph.
`goltmap -before old.json -after mapping.json -text` compares two tables at the
business rule level, adding `-fixtures fixtures/` replays every fixture through
both tables to report which outputs changed, and `goltmap -table mapping.json
-witness -fixtures fixtures/` proposes an input for each rule or lookup entry the
fixtures did not cover. [docs/editing.md](docs/editing.md) describes the full
edit protocol.

### Tracing and coverage

A trace runs a chain the way `Transform` does, on copies, and reports what each
step did — so a spec can be checked against real input without the input being
rewritten, and every write can be attributed to the rule that made it:

```go
report, err := chain.Trace(document, nil)
if err != nil {
	return err
}
// report.Steps: each step's input, output and changes
// report.Steps[i].Writes: rule, from and to of every write
// report.Coverage.UnmatchedInput: input leaves no rule claimed
// report.Coverage.UnusedRules(): rules the input never exercised
// report.Coverage.Tables: lookup entries the run used, for compiled mappings
```

Only `shift` and `modify-*` report rules, since those walk a spec tree against
the document. The report format, the meaning of changes, provenance and table
coverage are in [docs/trace.md](docs/trace.md); `golttrace` runs the same report
from the command line, for a spec or a mapping table, and `-strict` fails on
unmatched input or unused business rules.

### Checking specs with lint

`lint` finds spec problems before a document arrives: unknown operations or
modifier functions, undefined lookup tables, nested chainr, duplicate
`ruleSetId`/`version` pairs, specs hidden in escaped JSON strings, canonical
duplicate subtrees and the largest subtree contributors. `CheckSpec`,
`CheckTable` and `CheckDocument` return a JSON-serializable `Report`, and
`cmd/goltlint` wraps the same checks over files:

```sh
go run ./cmd/goltlint -table mapping.json -json config.json
go run ./cmd/goltlint -spec chainr.json -out report.json
```

The command exits 1 on error findings or non-intentional duplicates, 2 on usage
or file errors, and 0 otherwise; warnings about escaped JSON and duplicates
marked intentional are reported without failing. Findings for unknown
operations and functions, undefined lookup tables and escaped JSON carry a
structured `suggestions` list proposing a replacement value; lint never applies
them. See [docs/lint.md](docs/lint.md) for the finding codes, duplicate kinds,
suggestions and the `intentionalDuplicate` marker.

## Performance

Principle 1 puts the differential suite first, so nothing was measured until it was green. What
is measured now:

```
go test -run '^$' -bench . -benchmem
```

`BenchmarkTransform` runs each operation's corpus records through one compiled transform,
cycling through them, and clones the document every iteration because a call may rewrite its
input. `BenchmarkCompile` measures `Registry.New` on the same specs, which is the once-per-chain
cost a server pays at startup. `BenchmarkDecode` reads a small document and two larger ones and
reports megabytes a second, and `BenchmarkEncode` writes them back out through `json.Marshal`,
which is the path a program takes when it answers in JSON. The numbers belong to the machine
that ran them; CI runs the benchmarks with `-benchtime=10x` only to keep them compiling.

Where the time goes, and what may change without changing an answer, is in
[docs/performance.md](docs/performance.md). The three changes it argued for have been made: the
reader no longer goes through `json.Decoder.Token`, which called the reflection decoder once per
scalar; `Clone` and the reader size their containers instead of growing them; and the writer
appends into one buffer instead of marshalling every key. Reading a 64 KiB document went from
4.9 ms to 0.68 ms, writing one from 4.4 ms to 0.84 ms, so a round trip is 1.5 ms where it was
9.3 ms. The reader and the writer are each held to `encoding/json` by a fuzz target.

## Requirements

Go 1.26 or later. No cgo.

## Versioning

`v0.1.0` is the first tag, so it is also the first promise. `v0.2.0` is the first minor release
to extend it, and both are deliberately narrow. `v0.2.1` is a patch, and it does change an
answer: `utils.Remove` now pads an array the way the reference does. `v0.3.0` is the second minor
release, and the first to use the clause below: it adds two names and removes or renames none.
`v0.4.0` is the third: it finishes the chain with `Chainr`, `Contextual` and `RegisterNoSpec`, and
changes what a call costs rather than what it returns.
The promise is compatibility with the reference, so where the two disagree it is the port that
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
- `mapping` carries the same promise for its entry points: `Compile`,
  `CompileJSON`, `Chain`, `ChainJSON`, `Compose`, `ComposeJSON`, `Explain`,
  `ExplainJSON`, `Diff`, `DiffJSON`, `Witnesses`, `WitnessesJSON`,
  `AffectedFixtures`, `AffectedFixturesJSON`, `Graph`, `GraphJSON` and
  `LookupFunctionName`, and for their result types and status constants.
- `lint` carries the same promise for `Check`, `CheckSpec`, `CheckTable`,
  `CheckDocument`, `Options`, `Spec`, `Table`, `Document`, `Report`, `Finding`,
  `Suggestion`, `Duplicate`, `SizeEntry`, `Location`, the finding, suggestion
  and duplicate code constants and the severity constants.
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
differential test.

## License

Apache License 2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).

golt is a derivative work of JOLT and JOLT Community Edition, both Apache-2.0:
Copyright 2013-2023 Bazaarvoice, Inc., Copyright 2025 Jolt Community.
