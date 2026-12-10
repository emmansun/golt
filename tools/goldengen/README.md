# goldengen

Produces the two corpora `testdata/golden.jsonl` and `testdata/functions.jsonl`: JOLT's own
behaviour, captured as data.

A Go port cannot ask the reference implementation what a spec should do, or which JVM number
type it works in. This tool answers both questions by running the reference implementation
and writing down what came out. The port is then tested against those files instead of
against prose.

## Prerequisites

- JDK 21 or newer. JOLT is compiled for a recent JDK, so an older one cannot load it.
- Maven 3.9 or newer: `pom.xml` is where this tool's dependency versions live.
- A `jolt-community` checkout.
- The dependencies in the local Maven repository: `jolt-community-core` (or its
  `target/classes`), Jackson, commons-lang3, jakarta.inject. Running `mvn install` in
  the JOLT checkout satisfies all of this.

## Usage

```powershell
./generate.ps1 -JoltHome D:\github\jolt-community
```

`-JavaHome` defaults to `JAVA_HOME`. `-Out` defaults to `<repo root>/testdata/golden.jsonl`,
or `functions.jsonl` for `-Corpus functions`:

```powershell
./generate.ps1 -Corpus functions -JoltHome D:\github\jolt-community
```

`-Corpus functions` does not read the fixtures, so `-JoltHome` is optional for it; the
classes or the installed jar are enough.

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
`-UseJar` selects the other path. All three — the checkout, the jar, and `mvn exec:java`
— produce `testdata/golden.jsonl` byte for byte, which is how the corpus is checked
before a commit.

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
the exception. The corpus is 1,714 records.

`kind` is one of `int`, `long`, `bigint`, `double`, `bigdec`, `string`, `bool`, `null`,
`list`, `map` or `empty`. The text of a number is its own `toString`; a list or a map is
written with sorted keys, so that a container compares on content.

## Coverage

183 records over 141 fixtures in `golden.jsonl`, covering all seven chainr operations:

| op | records |
|---|---|
| `shift` | 63 |
| `default` | 13 |
| `remove` | 11 |
| `modify-overwrite-beta` | 36 |
| `modify-default-beta` | 22 |
| `modify-define-beta` | 21 |
| `cardinality` | 9 |
| `chainr` | 7 |
| `sort` | 1 |
| **total** | **183** |

## What is not covered

22 fixtures are not transform cases and are deliberately skipped:

- `chainr/{context,increments,specformat,specloading,transforms}` — spec loading and
  chain sequencing, asserted from Java code rather than from `{input, spec, expected}`
- `deepcopy`, `sample`, `utils` — exercise Java API helpers (`DeepCopy`, `JoltUtils`)
  rather than transformer behaviour
- `cardinality/failCardinalityType`, `modifier/validation/specThatShouldFail` — negative
  cases that each need their own driver

Rejection behaviour is currently covered by exactly one record, `removr/negativeTestCases`,
which carries `expectError: true`. The mechanism works; the list of expected-rejection
fixtures is not yet complete. Widening it is the next piece of work, ahead of any port.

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
