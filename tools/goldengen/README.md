# goldengen

Produces the six corpora `testdata/golden.jsonl`, `testdata/functions.jsonl`,
`testdata/dates.jsonl`, `testdata/utils.jsonl`, `testdata/json.jsonl` and
`testdata/stock.jsonl`: JOLT's own behaviour, captured as data.

A Go port cannot ask the reference implementation what a spec should do, or which JVM number
type it works in. This tool answers both questions by running the reference implementation
and writing down what came out. The port is then tested against those files instead of
against prose.

## Prerequisites

- JDK 21 or newer. JOLT is compiled for a recent JDK, so an older one cannot load it.
- Maven 3.9 or newer: `pom.xml` is where this tool's dependency versions live.
- A `jolt-community` checkout.
- The dependencies in the local Maven repository: `jolt-community-core` (or its
  `target/classes`), `json-community-utils` (or its `target/classes`, needed by `JsonGen`
  alone), Jackson, commons-lang3, jakarta.inject. Running `mvn install` in the JOLT
  checkout satisfies all of this.

## Usage

```powershell
./generate.ps1 -JoltHome D:\github\jolt-community
```

`-JavaHome` defaults to `JAVA_HOME`. `-Out` defaults to `<repo root>/testdata/golden.jsonl`,
or `functions.jsonl` / `dates.jsonl` / `utils.jsonl` / `json.jsonl` / `stock.jsonl` for the
other five corpora:

```powershell
./generate.ps1 -Corpus functions -JoltHome D:\github\jolt-community
./generate.ps1 -Corpus dates -JoltHome D:\github\jolt-community
./generate.ps1 -Corpus utils -JoltHome D:\github\jolt-community
./generate.ps1 -Corpus json -JoltHome D:\github\jolt-community
./generate.ps1 -Corpus stock -JoltHome D:\github\jolt-community
```

`-Corpus functions`, `-Corpus dates` and `-Corpus utils` do not read the fixtures, so
`-JoltHome` is optional for them; the classes or the installed jar are enough. `-Corpus
golden` and `-Corpus json` read them, and `json` also quotes four of the smallest commented
ones into its corpus. `-Corpus stock` also needs the Go toolchain: it first runs
`./tools/stockcases` to compile the synthetic mapping tables into stock chainr specs, then
runs `StockGen` on them.

Dependency versions are declared in `pom.xml` beside the script and nowhere else: the
script asks Maven for the classpath rather than picking the newest jar in the local
repository. That is the difference between a corpus you can reproduce and one that
quietly changes when the machine is upgraded.

Maven can run the generator itself, which is the shortest path:

```powershell
mvn -q compile exec:java -Djolt.home=D:\github\jolt-community
```

The script prefers `<JoltHome>/jolt-core/target/classes` over the installed jar, so the
corpus tracks the checkout you built rather than whichever version was published last;
`-UseJar` selects the other path. `json-utils` is a module of its own — `jolt-core` does not
depend on it — so `<JoltHome>/json-utils/target/classes` is preferred the same way when it
exists. All three — the checkout, the jar, and `mvn exec:java` — produce
`testdata/golden.jsonl` byte for byte, which is how the corpus is checked before a commit.

## Record format

One JSON object per line, sorted by `id`.

| field | meaning |
|---|---|
| `id` | `<fixture dir>/<fixture name>`, plus `.<mode>` for modifier |
| `op` | JOLT chainr operation name |
| `fixture` | the fixture file this case came from |
| `input` | the value handed to the transform, before any mutation |
| `spec` | the spec, verbatim |
| `context` | modifier only, when the fixture carries one |
| `expected` | **what JOLT actually produced** |
| `expectError` | the spec is supposed to be rejected; see `error` |
| `error` | `{phase, type, message}`, where `phase` is `spec` or `transform` |
| `referenceCrashed` | JOLT died while transforming instead of refusing; see [Rejection coverage](#rejection-coverage) |
| `reflection` | the operation name is a Java class, which JOLT loads by reflection; see [Rejection coverage](#rejection-coverage) |
| `typeDiff` | fixture and JOLT agree on JSON text but not on Java types |
| `valueDiff` | fixture and JOLT disagree on JSON text |
| `diffs` | at most five `path: fixture=… actual=…` strings |

`expected` is JOLT's output, never the fixture's stated expectation. The two differ in
a few places because JOLT's own suite compares with Diffy, which tolerates integer
width and, in some tests, array order. Where they differ the record is flagged, so the
difference is visible instead of silently baked into the corpus.

Two records are currently flagged, both from `modifier/functions`:

- `arrayTests.overwrite` and `mathTests.overwrite` report `typeDiff` on a `long` field:
  the fixture writes `2`, JOLT produces `Long.valueOf(2)`. Same JSON text, different
  Java type.
- `mathTests.overwrite` also reports `valueDiff` on `bigIntMulBigDec` and
  `bigIntMulDouble`: the fixture records a `double`-precision literal such as
  `1.5241578753238838E58`, JOLT produces the full `BigDecimal` expansion
  `1.52415787532388368861454036885992987901082152E+58`.

Both are the reason `expected` records the actual value: a port that used `float64`
for everything would pass the fixture and fail JOLT.

## Object key order

`expected` is re-serialised with sorted object keys before it is written. This is not
cosmetic: the key order of JOLT's own output is not stable across builds. Generating the
corpus from the installed 1.0.0 jar and from that checkout's `target/classes` produced
byte-identical values but eight `defaultr` records that differed only in key order.
`Diffy` does not care, so JOLT's suite never noticed.

Key order is therefore not part of the contract, and the corpus must not record it;
otherwise a correct port would fail on a difference JOLT itself does not guarantee.
Value order inside arrays is preserved untouched — that *is* observable.

Sorting happens on the object graph, not by re-parsing the JSON. Round-tripping through
`readTree` looks equivalent and is not: Jackson reads an untyped floating point literal
back as a `double`, so it silently rounds JOLT's `BigDecimal` output to double precision
and erases exactly the digits the corpus exists to capture. If this is ever refactored
into a serializer plus a parser, check `bigIntMulBigDec` in `mathTests.overwrite` first.

With keys sorted, both dependency paths produce byte-identical output, which is how the
generator is checked before a commit (`-UseJar` selects the other path).

## The function matrix

`golden.jsonl` cannot reach the numeric dispatch. A spec has to be written to exercise a
function, and the interesting cases are about which JVM number type an argument is, which a
JSON text cannot say: `3` and `3L` are the same text and the functions answer differently.
`FunctionGen` therefore calls `Modifier.STOCK_FUNCTIONS` (by reflection, as JOLT's own tests
do) over a typed matrix and writes one record per call:

| field | meaning |
|---|---|
| `function` | the stock function's registry name |
| `args` | the arguments, each `{kind, text}` |
| `result` | `{kind, text}`, or `{"kind": "empty"}` when the call produced nothing |

Every argument is built by parsing a JSON text, so the matrix holds the type a loaded
document gives the function rather than a type that is convenient to write down. A function
that throws is recorded as `empty`, which is what a spec sees: `FunctionEvaluator` swallows
the exception. The corpus is 1,762 records.

Forty-eight of them are the evidence behind the `java.util.regex` rewriting in semantics S10:
eight texts — the five line terminators `java.util.regex` knows, a vertical tab, a tab and a
space, each between two letters — go through `split` with `.`, `\s` and `\S` and through
`replaceAll` with the same three patterns. Each pair of dialects would answer at least one of
them differently, so a `.` or `\s` that was left to RE2's reading fails the replay.

`kind` is one of `int`, `long`, `bigint`, `double`, `bigdec`, `string`, `bool`, `null`,
`list`, `map` or `empty`. The text of a number is its own `toString`; a list or a map is
written with sorted keys, so that a container compares on content.

## The date corpus

`testdata/dates.jsonl` measures the eight date functions the same way the function matrix
measures the rest: `DateGen` calls `Modifier.STOCK_FUNCTIONS` by reflection and records what
the reference implementation answered. The record shape is the function matrix's
(`function`, `args`, `result`), and the corpus is 290 records.

The corpus is deliberately limited to the intersection of `java.time` and the JSON date
subset golt supports: deterministic calls whose pattern, zone, date text and duration are
accepted by both, plus refusals both answer empty. Cases where the reference accepts
something the subset refuses — an arbitrary Java pattern, a literal `'Z'` pattern, `GMT+0`,
and `ResolverStyle.SMART` clamping such as `2021-02-29` — are not in the corpus; they are
pinned by `internal/modifier/date_test.go`, and the deviations are listed in S25 of
[docs/semantics.md](../../docs/semantics.md). `uuid`, `nowEpochMillis` and successful `now`
calls are not deterministic against a recorded result, so they are covered by the same test
file, which asserts the UUID shape and runs the clock functions through
`modifier.SetClock` at a fixed instant. Regenerate the corpus with
`./generate.ps1 -Corpus dates -JoltHome D:\github\jolt-community`.

## The helper corpus

`JoltUtils` is public API, and no fixture calls it: a helper is not a transform, so
`golden.jsonl` says nothing about the package. `UtilsGen` therefore calls `JoltUtils` itself,
the way `FunctionGen` calls the stock functions, over seventeen documents — the two its own
tests build, then a scalar, an empty container, containers holding nothing but empty
containers, and a document with a null, an empty object and an empty array at the same level —
and up to twelve paths each: the eight that name nothing or name it the wrong way (including a
Double, a Boolean and a nil step, which `Object[]` allows), then the prefixes of the document's
own key chains. `pathSpellings` and `keyChainRoots` add the cases that need no document.

| field | meaning |
|---|---|
| `call` | which helper: `navigate`, `navigateStrict`, `navigateOrDefault`, `navigateSafe`, `store`, `remove`, `compactJson`, `removeRecursive`, `isVacantJson`, `isBlankJson`, `listKeyChains`, `listKeyChainsFrom`, `toSimpleTraversrPath` |
| `source` | the document, freshly parsed for every call |
| `path` | the arguments after the document, with their Java types: a string, an integer, a double, a boolean or null |
| `value` / `key` / `default` | the other arguments the call takes, where it takes them |
| `result` | what the call answered |
| `after` | the document afterwards, for the calls that mutate |
| `error` | the class of the exception the call threw, instead of a result |

The corpus is 1,108 records. Member order is not recorded — the Go side canonicalises both
sides before comparing — because neither implementation promises it; array order is.

## The JSON corpus

`JsonUtils` is not a transform either, and no fixture calls it: it is how a caller turns bytes
into a document. Its one decision of substance is that Jackson's `ALLOW_COMMENTS` is on — 63 of
the 164 fixtures carry comments and cannot be read without it — and that is a decision a port
has to make too. `JsonGen` therefore reads each source with `JsonUtils` itself and records what
came back.

| field | meaning |
|---|---|
| `id` | `comments/<case>`, or `fixtures/<dir>/<file>` for a quoted fixture |
| `fixture` | the fixture the source was copied from, where there is one |
| `source` | the bytes handed to `JsonUtils.jsonToObject`, verbatim |
| `result` | the document it answered |
| `error` | the class of the exception it threw, instead of a result |

The corpus is 34 records: thirty comment positions and four fixtures quoted verbatim. Nine of
the thirty are refusals — an unclosed block comment, a source that is only a comment, two
numbers on either side of one — because a boundary is only measured if both sides of it are.
The cases also pin what a reading of the syntax would get wrong: a line comment ends at a bare
carriage return, `"http://x"` is a value, and `/*/` is an unclosed comment rather than an
empty one.

## The stock corpus

`testdata/stock.jsonl` measures the specs `mapping` generates in `"mode": "stock"`, which
are ordinary stock JOLT specs but are written by golt rather than by a person. The source
tables are the synthetic cases in `mapping/testdata/stock_cases.json` — generated names and
values, no production data — covering copy, function, default and drop rules, inline and
deduped stock lookups, reverse tables, special keys and values, arrays and staging-name
collisions. `tools/stockcases` compiles each table with `mapping.CompileJSON` and writes one
intermediate record per input document; `StockGen` runs the compiled spec through the Java
reference and writes the output as `expected`.

Each record carries `id` (`<case>/<input>`), `op` (`chainr`), `fixture` (`stock/<case>`),
`input`, `table`, `spec` and `expected` (the value JOLT produced, with object keys sorted).
The corpus is 117 records from 24 tables. `TestStockGolden` compiles every table again,
requires the compiled spec to equal the frozen `spec`, and checks the transform output both
from the table and from the frozen spec against `expected`. Regenerate it with
`./generate.ps1 -Corpus stock -JoltHome D:\github\jolt-community`.

## Coverage

183 records over 141 fixtures in `golden.jsonl`, plus 67 records that pin what JOLT refuses.
Every one of the seven chainr operations is covered:

| op | fixtures | rejection cases |
|---|---|---|
| `shift` | 63 | 16 |
| `default` | 13 | 5 |
| `remove` | 11 | 3 |
| `modify-overwrite-beta` | 36 | 12 |
| `modify-default-beta` | 22 | 8 |
| `modify-define-beta` | 21 | 8 |
| `cardinality` | 9 | 5 |
| `chainr` | 7 | 10 |
| `sort` | 1 | 0 |
| **total** | **183** | **67** |

## Rejection coverage

A fixture describes what a correct spec produces. Nothing in JOLT's suite described what
happens to a *wrong* one — the whole corpus held a single `expectError` record — so a port had
nothing to be measured against there, and was free to accept a spec JOLT rejects or to reject
one JOLT accepts. Both are bugs, and both are the kind that only surface in production,
because the spec that is wrong is written by whoever configures the deployment.

Two things fill that gap, and neither writes down an expected verdict by hand:

- **The suite's own negative fixtures.** `modifier/validation/specThatShouldFail.json` is a
  list of specs `ModifierTest` runs through all three modify modes and asserts are refused;
  that is 8 specs × 3 modes = 24 records.
- **A probe table in `GoldenGen`.** 43 spec/input pairs, one per way a spec can be malformed:
  a spec that is not a map, a right hand side that is not a string, an `@` in the middle of a
  key, a `|` that repeats itself, a `*` mixed with `&`, a path that names no element, a function
  name that does not exist, a chainr entry without an operation. Each is compiled and run
  through the reference exactly like a fixture, so what the corpus records is what JOLT did — a
  refusal at a particular phase, or an output, if the probe turns out to be legal after all. A
  probe that JOLT accepts is just as useful as one it refuses: it is the direction where a port
  could be too strict.

The three `*path-names-no-element` probes are the one place where the reference refuses at the
right phase with the wrong kind of error: a dot notation that parses to nothing reaches
`TransposePathElement`, whose constructor asks the empty sub-path for its canonical form, and
`PathEvaluatingTraversal.getCanonicalForm` calls `substring(1)` on an empty builder. The
records therefore carry a `StringIndexOutOfBoundsException` at phase `spec` rather than a
`SpecException`; a port that answers with a spec error is at the same phase, which is S22 in
[docs/semantics.md](../../docs/semantics.md).

Names under `rejections/` are probes rather than fixture files, which is why their `fixture`
field repeats the id.

### `referenceCrashed`

Three probes end in a `NullPointerException` rather than a refusal: `Defaultr` never checks
that the spec is a map, so a spec of the wrong shape builds a tree that matches nothing and
dies during the transform. A crash names no rule, so it is not a contract a port has to
reproduce — refusing the same spec while the chain is built is the same verdict one step
earlier, and the harness accepts that only where the record says `referenceCrashed`. The
deviation itself is written down as S20 in [docs/semantics.md](../../docs/semantics.md).

### `reflection`

`chainr` loads an operation by reflection when the name is not one of its own, so a spec can
name a class. Two probes are the cases JOLT's own `chainr/specformat` fixtures assert: a class
that does not exist (`operation-names-a-missing-class`) and one that exists but is not a
`JoltTransform` (`operation-names-a-class-that-is-no-transform`). Both are refused at phase
`spec`, as a `SpecException`.

golt has no reflection, so the same spec is refused for an unregistered name — the same phase,
and the same thing the caller has to do about it. The two records carry `reflection`, which is
how they tell the harness that an unknown name is the answer here rather than a gap: without
the mark a port that has not built an operation reports as `unimplemented`, and falling short
of Java's flexibility is a published answer (S11).

## What is not covered

21 fixtures are not transform cases and are deliberately skipped:

- `chainr/{context,increments,specformat,specloading,transforms}` — spec loading and
  chain sequencing, asserted from Java code rather than from `{input, spec, expected}`
- `deepcopy`, `sample`, `utils` — exercise Java API helpers (`DeepCopy`, `JoltUtils`)
  rather than transformer behaviour. `JoltUtils` has [a corpus of its own](#the-helper-corpus).
- `cardinality/failCardinalityType` — a negative case whose driver asserts the exception
  type from Java code

The twenty-second, `modifier/validation/specThatShouldFail.json`, contains no transformation
at all: it is the list of specs `ModifierTest` asserts are refused, and reading it is what
[Rejection coverage](#rejection-coverage) does.

## Two fixture-only functions

`modifier/functions/labelsLookupTest.json` calls `minLabelComputation` and
`maxLabelComputation`, which `ModifierTest` installs into `Modifier.STOCK_FUNCTIONS`
through reflection before running. The generator installs the same two functions, ported
verbatim, so the fixture can run at all. They are not part of JOLT's function set and a
port should not ship them; the case exists to pin down what happens when a caller
registers a function of its own.

## Why the output is committed

So that `go test` needs nothing but Go. Regenerating requires a JVM; running the tests
must not.

## Licence

The fixtures are JOLT's, distributed under Apache-2.0. See `../../NOTICE`.
