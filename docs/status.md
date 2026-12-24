# Capability matrix

Reference implementation: JOLT Community Edition (99 main sources / 11,784 lines in
`jolt-core`, 48 test classes / 168 `@Test`, 164 fixtures in `src/test/resources/json`).

Status legend: `[ ]` not started · `[~]` in progress · `[x]` implemented and differential-green · `[-]` closed by design / out of scope

`shift` closed first, and P3 added `default`, `cardinality` and the three `modify-*`
modes on top of the same path-element layer. P4 added `remove`, `sort` and the `chainr` that
runs them, which closes the corpus: every record passes, none unimplemented. P5 closed the
semantics contract — the entries still open were the numeric type model and the
`java.util.regex` dialect — and added a second corpus for the first of those. P6 added the
records the corpus was missing entirely: what the reference implementation *refuses*, now 67
of the 250. P7 turned the measuring instrument on specs nobody wrote: a fuzz target over the
spec space, which found two crashes the corpus could not have described. P8 ported
`JoltUtils`, the helpers a caller uses beside the transformers, and gave it a corpus of its own,
because no fixture calls it. `v0.2.0` is tagged at that point; `v0.2.1` is the patch its corpus
found on the first run. P9 read `json-utils` and ported its one decision of substance — the
reader's comment tolerance — and left the Jackson facade that surrounds it alone. P10 turned to
what a caller does with the package rather than with the spec language: the two entry points
that had no one-line form, and a concurrency note that said the opposite of what the code does.
P11 finished the chain: the sublist call, and the two reports about its steps, which had no
counterpart because a Go transform has no second interface to implement. `v0.2.2` is the patch
that narrowed the regex and reflection entries; `v0.3.0` is the minor release that carries P9
and P10; `v0.4.0` is the minor release that carries P11 and the performance work of P12 to P14,
whose three defects a review then found. P15 and later turn from the reference implementation
to the person writing and changing a mapping table: compile, trace, lint, review at the
rule level and inspect the rules' relations. `v0.5.0` is the minor release that carries P15
to P20, with the playground, the rewritten README and the portable agent skill.
`v0.6.0` turns the playground into a review workspace, ships the mapping table JSON
Schema, applies `reverseOf` normalization to derived lookup keys and publishes prebuilt
CLI archives with `-version` reporting.
`v0.7.0` adds the `verify`, `optimize` and `lift` packages and the `goltverify`
command, turns lint suggestions into guarded text edits, adds path-scoped trace reports
and chainr spec witnesses, shares report schema versions and structured CLI errors, and
brings Optimize and Lift into the playground. `v0.8.0` completes M1–M4: candidate preview
with hash-guarded adoption, bounded chainr witness search and guarded fixture export,
lint Problems diagnostics in the editor, and portable review evidence bundles through the
new `review` package and `goltreview` command; extension `0.2.0` consumes the same
contracts and requires CLI `v0.8.0`. `v0.9.0` adds the eight date stock functions as a
documented JSON date subset (S25), the injectable clock `golt.SetClock`, and the
per-program `time/tzdata` choice; extension `0.2.0` is unchanged.

## Operations

11 spec aliases map onto 7 types.

| Alias | Type | Maturity | Notes |
| --- | --- | --- | --- |
| `shift` | Shiftr | `[x]` | Largest surface: left-hand side match + right-hand side write targets, 63 fixtures |
| `default` | Defaultr | `[x]` | `[]` / `\|` / `*` syntax, array padding, precedence chain (13 fixtures) |
| `modify-overwrite-beta` | Modifier.Overwritr | `[x]` | Writes on every key the spec cites (36 fixtures) |
| `modify-overwrite` | Modifier.Overwritr | `[x]` | Same type, different alias |
| `modify-default-beta` | Modifier.Defaultr | `[x]` | Writes on absent or nil (22 fixtures) |
| `modify-default` | Modifier.Defaultr | `[x]` | Same type, different alias |
| `modify-define-beta` | Modifier.Definr | `[x]` | Writes only on absent; uses `CONFLICT` over array indices (21 fixtures) |
| `modify-define` | Modifier.Definr | `[x]` | Same type, different alias |
| `remove` | Removr | `[x]` | Walks the spec, not the input; array indices are collected, then deleted high-to-low (11 fixtures) |
| `sort` | Sortr | `[x]` | No spec; `~`-prefixed keys first, then UTF-16 code-unit order (1 fixture) |
| `cardinality` | CardinalityTransform | `[x]` | ONE/MANY truth table (9 fixtures); a leaf that matches inside a list fails, as in the reference (S17) |

## Path elements

11 types. The last four are the ones a "minimal" port tends to drop and then regret.

| Element | Syntax | Maturity |
| --- | --- | --- |
| Literal | `foo` | `[x]` |
| StarAll | `*` | `[x]` |
| StarSingle | `rating-*` | `[x]` |
| StarDouble | `*-*` | `[x]` |
| StarRegex | `[a-z]+` / `(a\|b)` | `[x]` |
| Amp | `&`, `&0`, `&(0,0)`, `&(1,2)` | `[x]` |
| Array | `[0]`, `[]`, `[&1]`, `[#2]`, `[@3]` | `[x]` |
| Transpose | `@`, `@(2,a.&1)` | `[x]` |
| Hash | `#value` | `[x]` |
| Dollar | `$` | `[x]` |
| At | `@` | `[x]` |

All eleven parse. Two of them are narrower than the syntax table suggests, and both
narrownesses are the reference implementation's: `[*]`-style array elements never match on
the left-hand side (the array matched element that would match them is unreachable, see
semantics S7), and `@` and `#` evaluate only as leaves. Array syntax on the right-hand
side — the `Photos[&(0,1)].Url` form — is the one that matters, and it works.

## Built-in functions (51)

The reference registry is `Modifier.STOCK_FUNCTIONS`, a static table with no way in, so a
caller who wants one of its own reaches into it by reflection. golt keeps the same table
and adds a door: `golt.RegisterFunction` names a function a spec may then call. Nothing in
the stock set can be replaced, and a compiled spec keeps the bindings it was built with.
The corpus's `labelsLookupTest` fixture is exactly that case — its Java test installs two
functions — so the measurement installs them and the library does not ship them.

### Strings (11)

- [x] `toLower` `toUpper` `trim` `concat` `join`
- [x] `split` `substring` `replace` `replaceAll`
- [x] `leftPad` `rightPad`

`split` and `replaceAll` are `java.util.regex` based — see semantics S10.

### Math (14)

- [x] `min` `max` `abs` `avg`
- [x] `intSum` `longSum` `doubleSum`
- [x] `intSubtract` `longSubtract` `doubleSubtract`
- [x] `divide` `divideAndRound` `multiply` `multiplyAndRound`

All 14 depend on the numeric type-tag model — see semantics S1 and S13. `Math.java` is
559 lines and is the single largest function file.

### Objects (6)

- [x] `toInteger` `toLong` `toDouble` `toBoolean` `toString` `size`

`toString` depends on JVM number formatting — see semantics S2.

### Squash (3)

- [x] `squashNulls` `recursivelySquashNulls` `squashDuplicates`

`squashDuplicates` depends on Java deep equality — see semantics S3.

### Function base (4)

- [x] `noop` `isPresent` `notNull` `isNull`

### Lists (5)

- [x] `firstElement` `lastElement` `elementAt` `toList` `sort`

### Dates (8)

- [x] `uuid` `fromEpochMilli` `toEpochMilli` `now` `nowEpochMillis` `dateAdd` `dateSubstract` `formatDate`

The dates are a supported JSON date subset, not a port of `java.time` (semantics S25): epoch
milliseconds and fixed ISO 8601 patterns only, UTC by default with fixed offsets and IANA region
IDs resolved by Go's `time` rules from the tz database each program supplies, RFC 3339 offset
output, and ISO 8601 durations that keep calendar days (`P1D`) apart from elapsed time (`PT24H`).
The library leaves `time/tzdata` to the program; the CLI commands and `goltwasm` embed it so
region IDs work without system zoneinfo. Arbitrary Java patterns, locale/CLDR names, legacy
abbreviations and Java's smart date resolution are not promised. `now` and `nowEpochMillis` read
an injectable clock through `golt.SetClock`; `uuid` draws a version 4 UUID from `crypto/rand`.
`testdata/dates.jsonl` replays the 290 deterministic reference calls they share with the subset,
and `internal/modifier/date_test.go` pins the boundaries and deliberate deviations.

## Execution strategies (6)

All six are now reachable: `shift` selects four of them, `default` and `modify-*` the two
`ALL_LITERALS` variants. golt splits `CONFLICT` out under its own name because that is the
strategy Shiftr actually selects when a computed key could otherwise shadow a literal one.

| Strategy | Used by | Maturity |
| --- | --- | --- |
| `AVAILABLE_LITERALS` | Shiftr | `[x]` |
| `ALL_LITERALS` | Modifier | `[x]` |
| `COMPUTED` | Shiftr / Modifier | `[x]` |
| `CONFLICT` | Shiftr (literal shadows computed) | `[x]` |
| `AVAILABLE_LITERALS_WITH_COMPUTED` | Shiftr | `[x]` |
| `ALL_LITERALS_WITH_COMPUTED` | Modifier | `[x]` |

## Surrounding packages

| Package | Java size | Planned | Notes |
| --- | --- | --- | --- |
| `chainr` | 433 lines | `[x]` | Compiles an array of entries and runs them in order, each step receiving the last one's output; the registry is the instantiator. A compiled chain also runs a sublist and reports its contextual steps, as the reference does (S24) |
| `javaregex` | — | `[x]` | The part of `java.util.regex` that RE2 can be made to read the same way: a dialect gate for spec patterns, a rewriting pass for `.` and the `\s` / `\S` classes, and a translator for replacement strings (S10) |
| `json` | 1,025 lines (`json-utils`) | `[x]` | The reader, which is the whole of what is in scope: `JsonUtils` turns Jackson's `ALLOW_COMMENTS` on, 63 of the 164 fixtures need it, so `golt.Decode` drops comments the same way — 34 records in `testdata/json.jsonl`, nine of them refusals (S23). The facade around it is `[-]`: `LinkedHashMap` is `Object` already, `cloneJson` is `doc.Clone`, `customJsonUtil` configures a mapper Go does not have, `classpathTo*` is `embed`, and the exception types are an `error` |
| `chainr/instantiator` equivalent | 88 lines (`guice`) | `[-]` | Closed by design: explicit registry replaces DI, nothing to port |
| CLI | 499 lines | `[-]` | Out of scope; a `cmd/` binary may follow, not a library concern |
| `JoltUtils` | 553 lines | `[x]` | `utils`: `Navigate`, `Store`, `Remove`, `CompactJson`, `ListKeyChains` and the rest — 13 of the 15 public statics, measured by `testdata/utils.jsonl` (1,108 records). The two `cast` overloads are not ported: Go has neither erasure nor overloads, so they would be the identity function twice. `listKeyChains(key, value)` becomes `ListKeyChainsFrom`, for the same reason. |

## Milestones

| Milestone | Exit criterion | Reached |
| --- | --- | --- |
| P0 | `testdata/golden.jsonl` — 183 records over 141 fixtures, produced by the Java reference | `[x]` |
| P1 | `cmd/goltdiff` reports pass / mismatch / unimplemented for every record, as JSON | `[x]` |
| P2 | `shift` green on all 63 shiftr fixtures and the path-element unit tests | `[x]` |
| P3 | `default` / `cardinality` / three modifier modes green (61 fixtures) | `[x]` |
| P4 | All 11 operations green: `remove`, `sort` and `chainr` added, the whole corpus | `[x]` |
| P5 | Semantics S1–S19 all `[x]`, every deviation published | `[x]` |
| P6 | Rejection coverage: 67 records for malformed specs, each refused at the phase JOLT picks, or one step earlier where JOLT crashed (S20) | `[x]` |
| P7 | Fuzzing: a target over the spec space, seeded from the corpus, plus the two crashes it found (S21, S22) | `[x]` |
| P8 | `JoltUtils` ported to `utils`, and `testdata/utils.jsonl` — 1,108 records from calling it directly — replaying green | `[x]` |
| P9 | The reader: `testdata/json.jsonl` — 34 records from `JsonUtils` itself, comments included — replaying green | `[x]` |
| P10 | The library surface: `DecodeReader` and `Chain` as one-line entry points, and the concurrency contract stated correctly and run under `-race` | `[x]` |
| P11 | The rest of `Chainr`: `TransformRange` for a sublist, `Contextual` and the two reports built on it, and `RegisterNoSpec` so a step can omit its spec (S24) | `[x]` |
| P12 | Benchmarks: a compiled transform over each operation's corpus records, `Registry.New` over their specs, and `Decode` at three sizes | `[x]` |
| P13 | The reader's scanner: `doc.Decode` off `json.Decoder.Token`, 4.9x to 6.9x, with `FuzzDecodeAgreesWithEncodingJSON` holding it to `encoding/json` | `[x]` |
| P14 | The rest of the design: capacity hints for the reader and `Clone` (D2), and a writer that appends into one buffer instead of marshalling every key (D3) | `[x]` |
| P15 | Mapping tables: `mapping` compiles a rule table of `from`/`to`/`fn`/`lookup`/`default`/`drop` entries (with templates and both runtime and stock lookup modes) into a chainr spec, with `cmd/goltmap` and `docs/mapping.md` | `[x]` |
| P16 | Trace and coverage: `Chainr.Trace` reports every step's changes and rule statistics, with `cmd/golttrace` and `docs/trace.md` | `[x]` |
| P17 | Provenance, fragments and lint: compiled chains keep rule provenance and lookup entry coverage, `mapping.Compose` joins fragments, `golt.CanonicalJSON`/`CanonicalHash` give stable content identity, and `lint` / `cmd/goltlint` check specs before they run | `[x]` |
| P18 | Stock lookups without repetition: `"mode": "stock"` expands lookups into portable shift literals, `"dedupe": true` shares one dictionary per rule group, and `testdata/stock.jsonl` replays the 117 Java-produced records | `[x]` |
| P19 | Rule-level review and the edit loop: `mapping.Diff`, `Explain`, `Witnesses` and `AffectedFixtures`, `goltmap` review flags, optional table metadata, lint replace suggestions and `docs/editing.md` | `[x]` |
| P20 | Rule relation graph: `mapping.Graph`/`GraphJSON` and `Mermaid()`/`DOT()`, with `goltmap -graph` in json, mermaid or dot form | `[x]` |
| M1 | Candidate preview: structural and line views of Optimize and Lift candidates, duplicate-key refusal, bounded diff fallback and hash-guarded adoption through `goltverify -expect-*-hash` and `stale-preview` | `[x]` |
| M2 | Evidence and coverage guidance: chainr witness search across earlier steps with bounded budgets and explicit `unmeasured` reasons, plus guarded `-witness-fixtures-out` export (`output-exists`, `no-witnesses`, `stale-preview`) | `[x]` |
| M3 | Editor diagnostics: lint findings mapped to exact source ranges in the Problems panel, with JSONC, BOM, CRLF, escaped-key and multi-root lifecycle handling | `[x]` |
| M4 | Portable review evidence bundles: `goltreview` generation, strict standalone validation (`invalid-bundle`), privacy defaults and the extension's read-only bundle viewer | `[x]` |

Forward-looking product priorities are tracked in [roadmap.md](./roadmap.md).
This matrix records delivered capability milestones; the roadmap records the
current capability snapshot and future work.

P2 closed with 63 of 183 records passing and 120 still unimplemented; `go test ./...` holds
the exit criterion as `TestShiftIsGreen`, so it cannot regress quietly.

P3 closed with 164 passing and 19 still unimplemented — 11 `remove`, 7 `chainr` and 1
`sort`. `TestModifyIsGreen` and `TestDefaultAndCardinalityAreGreen` hold that position, and
`internal/modifier` carries the unit tests for the modes, the function call paths, the spec
errors and function registration.

P4 closed with every record passing and nothing unimplemented, held by
`TestEveryOperationIsGreen` — the whole exit criterion, not one operation's share of it. The
corpus cannot prove two things the unit tests cover instead. `sort` has a single record and the
diff deliberately ignores member order, so `internal/sortr` compares serialised output and pins
the collation to UTF-16 code units. And `remove`'s ordering hazard — a level has to have all of
its indices collected before any of them is deleted — only shows with a spec that names two
indices of the same list, which no fixture does; `internal/removr` covers it directly, along
with the spec forms the reference implementation rejects.

P5 closed with every entry in the semantics contract verified. Two of them needed evidence a
fixture cannot carry. S1–S3 describe which JVM number type a value is, and a JSON document
cannot say `3` and `3L` apart, so `tools/goldengen/FunctionGen.java` calls the reference
implementation's stock functions over a typed matrix and writes `testdata/functions.jsonl`:
1,762 records, every argument built through the JSON parser so that both sides see the value a
loaded document holds. `TestTheStockFunctionMatrix` replays them and compares the text each
result prints, which is the only part of a number a caller can see. The comparison is itself
held by `TestContainerComparison`, because the matrix carries one map result and that map
has one member: without that test, a comparison that read members in order would be green.
The corpus caught no behaviour the port had wrong; it did catch a generator bug, where a
one-element argument list was splatted as a string and the output path arrived one character
at a time, and it is now the rule that every argument goes through the parser rather than
through a hand-built type.

S10 is the other entry a fixture cannot pin, because the fixtures use the regex features both
dialects share. `internal/javaregex` refuses the ones they do not, and the refusal is at two
depths on purpose: a pattern written in the spec is checked for dialect when the spec is
compiled, while a merely malformed one waits for the transform, where Java also only fails
when it asks for a match. The gate found two constructs that would otherwise have diverged
silently: `\v` means a vertical whitespace class in Java and a vertical tab in RE2, and
`(?U)` means Unicode character classes in Java and lazy quantifiers in RE2.

The constructs both dialects accept but read differently are translated rather than published
where Java's meaning has an exact spelling in RE2: `.` outside a DOTALL scope becomes a class
over Java's five line terminators, DOTALL being tracked per scope, and `\s` / `\S` become
classes over Java's six whitespace characters (`\S` inside a character class is refused —
there is no set difference to write it with). `testdata/functions.jsonl` measures the
rewriting with eight texts — the five line terminators, a vertical tab, a tab and a space —
through `split` and `replaceAll`. `$` is the one residual left, published in semantics S10:
RE2 has no zero-width spelling for "before a final terminator".

P6 closed the one gap the corpus had left. Every fixture described what a *correct* spec
produces, so nothing measured what the reference does with a wrong one: a port was free to
accept a spec JOLT rejects, or to reject one it accepts, and the corpus would have stayed
green either way. 67 records now cover it — the eight specs in
`modifier/validation/specThatShouldFail.json` through each of the three modify modes (24), and
43 probes for the shapes a spec can be wrong in: a spec that is not a map, a right hand side
that is not a string, `@` in the middle of a key, `|` repeating itself, `*` mixed with `&`, a
function name that does not exist, a chainr entry with no operation. Every probe runs through
the reference like any fixture, so the verdict is what JOLT did rather than what the table
assumed; one probe came back legal — `=noSuchFunction(...)` is silently skipped, not refused —
which is the direction where a port could be too strict.

Three probes needed a change in the port: `Defaultr` never checks that its spec is a map, so
the reference accepts a spec of the wrong shape and dies with a `NullPointerException` during
the transform. Those records carry `referenceCrashed`, and the harness accepts a refusal while
the chain is built instead — the same verdict one step earlier, written down as S20 rather
than left as a quiet divergence. The other 61 records golt already answered the way JOLT did,
which is what the coverage was supposed to establish.

Two of the probes are what makes S11 measured rather than stated. `chainr` loads an operation
by reflection when the name is not one it knows, so a spec can name a class, and the two
records are the cases JOLT's own `chainr/specformat` fixtures assert: a class that does not
exist, and one that is not a `JoltTransform`. Both are refused at phase `spec`, which is also
the phase golt refuses an unregistered name in. They carry `reflection`, so the harness reads
that refusal as agreement: the name is unknown on purpose, and falling short of Java's
flexibility here is the published answer, not a gap. Every other unknown name still reports as
unimplemented.

P7 is the only milestone that did not come from the reference implementation's own suite.
Every record before it describes a spec somebody wrote, and a port can be right about all of
them while panicking on the first spec that is merely strange. `FuzzSpecAndDocument` feeds
arbitrary bytes to `Decode` and then to all nine operations, and asserts the one thing a
corpus cannot: whatever arrives, the answer is a `*SpecError`, an `ErrUnknownOp` or a
document — never a panic, and never an error a caller cannot branch on. Its seeds are the 250
corpus records, so it starts from the shapes that matter and mutates them.

It found two crashes within minutes, and neither is a wrong answer the corpus could hold. A
`modify-*` spec can call a function whose answer is a list holding the document, and a
`shift` spec can write one input array to a path that already holds it, so the output
contains itself: JSON cannot express that, and the reference implementation only finds out
while serialising, where the stack runs out. Both are now refused at the write (S21). The
third finding is a spec key of the shape `@(1,.)`, whose path names no element at all — the
reference does not check the length and dies compiling it with an unchecked exception, so golt
refuses the spec at the same phase with a spec error (S22). The target runs in CI for 30
seconds on every push, and the three inputs that crashed it are committed under
`testdata/fuzz/`; three probes under `rejections/shift` measure the same shape against the
reference.

P8 is the first package that came from the reference implementation's *public* surface rather
than from its transformers. No fixture calls `JoltUtils`, so the document corpus says nothing
about it, and the three test classes that do — `JoltUtilsNavigateTest`, `JoltUtilsRemoveTest`
and `JoltUtilsTest` — assert a handful of cases each. It therefore got the treatment the stock
functions got in P5: `tools/goldengen/UtilsGen.java` calls `JoltUtils` itself and writes
`testdata/utils.jsonl`, 1,108 records over seventeen documents — the two the reference's tests
build, then the shapes the helpers branch on: a scalar, an empty container, containers holding
nothing but empty containers, and one document with a null, an empty object and an empty array
at the same level, which is where `compactJson` stops being symmetric. Each document is asked
about up to twelve paths: the eight that name nothing or name it the wrong way — including a
Double, a Boolean and a nil step, which Java's `Object[]` allows and which is what makes a
wrong-typed step testable — followed by the prefixes of its own key chains. `TestTheUtilsCorpus`
replays them, comparing the value returned and the document left behind in a canonical form, so
that member order, which neither side promises, is not what is being measured.

The cases the reference's own test classes assert are still written out as Go tests beside it,
because a test says what it is checking and a corpus record does not: the 25 paths through the
two sample documents, the shapes `removeRecursive` is asked to leave alone, and the
store-remove-compact chain, spelled as separate cases in `utils/store_test.go` because the
fixture behind it (`joltUtils-store-remove-compact.json`) holds a few dozen entries and is
compared with the reference's tolerant diff.

The corpus found a behaviour on its first run that the port had wrong, and it is one no fixture
could have described. Removing past the end of an array: the reference pads the array up to the
index and then removes that index, so what is left is index nulls — the removal *lengthens* the
array. golt left it alone. Six of the 1,108 records disagreed; `utils/store.go` pads the same
way now, and because `v0.2.0` was already tagged the fix arrives as `v0.2.1` rather than inside
the minor release.

Where the reference throws, `utils` returns an error, and the three kinds are `ErrNoPath`,
`ErrNilSource` and `ErrUnsupported`, so a caller can branch on them with `errors.Is`. One branch
is narrowed rather than copied: `navigateStrict` checks `index > size` and lets `index == size`
reach `List.get`, which fails there — both are an error here, and the verdict agrees even though
the kind of failure does not. Three behaviours are the reference's own and are kept rather than
corrected: `ToSimpleTraversrPath` writes a dot before an index as well (`a.b.[0]`), `CompactJson`
removes an empty container that is an object member but not one that is an array element, and
`Remove` creates the levels it walks through, so removing from a path that is not there leaves
the empty containers it made behind — `Store` with a nil value is the way to keep a member's
place instead.

P9 is the one part of `json-utils` a caller depends on. The module is 1,025 lines of Jackson
facade; almost all of it is `encoding/json` in a line, and porting it wholesale would have
undone a decision the port already made deliberately — golt keeps a number's literal
(`json.Number`, S1) where Jackson hands back the `Double` it parsed. The part worth having is
the reader, and its one substantive choice is that `ALLOW_COMMENTS` is on: 63 of the 164
fixtures carry comments, and `GoldenGen` cannot read them without the same setting.
`internal/doc` now drops `//` and `/* */` before the decoder sees the bytes, replacing each
comment with a space rather than deleting it, so that `[1/*x*/2]` stays the two tokens Jackson
refuses instead of becoming `[12]`. `tools/goldengen/JsonGen.java` asks `JsonUtils` itself
about thirty comment positions — nine of which it refuses, including an unclosed block, a
source that is only a comment, and two values on either side of one — and quotes four commented
fixtures verbatim; `TestTheJSONCorpus` replays the 34 records. Generating both ways — checkout
and installed jar — produces the file byte for byte, json-utils' own `target/classes` included.

P10 is what a caller does with the package rather than what the spec language says: compile
once, run in a server. The two calls every program makes had no one-line form — reading a spec
from an `io.Reader`, and compiling a chain — so `golt.DecodeReader` and `golt.Chain` now sit
beside `Decode` and `StandardRegistry`, the latter being a package-level call into the method
`Registry` already had.

The concurrency note was wrong in the way a note most damagingly can be: it said the opposite
of what the code does. The `Transform` documentation said a compiled transform is not safe for
concurrent use, which is true of the *document* and not of the transform — every stock
`Transformer` holds nothing but the compiled, read-only spec tree, and a chain holds its steps.
What a call rewrites is the container it is handed: `default`, `modify`, `remove` and
`cardinality` edit in place, while `shift` and `sort` build a new output. Both halves now
appear in the interface documentation and in the README, and `TestOneChainServesManyDocuments`
runs one compiled chain from eight goroutines, one document each, comparing every result with
the single-threaded one. CI runs the suite under `-race`, which is where the claim is checked
rather than merely stated.

P11 is the part of `Chainr` that had been left out rather than the part that was thought
through: `transform(from, to, ...)`, `hasContextualTransforms` and `getContextualTransforms`.
The first is now `TransformRange`, refusing the four ranges the reference's own test expects a
`TransformException` for. The other two needed a language feature Go does not share: Java
decides what a step reads by the interfaces it implements, while every golt step gets the
context because the interface carries one. `Contextual` is a marker method that restores the
distinction for the steps that want it, `modifyTransform` implements it, and
`Registry.RegisterNoSpec` settles the other question the same file answered by interface —
whether an entry may omit `spec`, as `sort` does. Both are pinned by `chainr_range_test.go` and
`chainr_context_test.go`, whose cases are the reference's own `increments` and `context`
fixtures.

P12 is the half of principle 1 that had not been written down: the suite came first, so nothing
has been optimised, and now there is a baseline for an optimisation to have a before. It
measures what a caller pays per call — a compiled transform over each operation's corpus
records, with the document cloned every iteration because the contract lets a call rewrite it;
`Registry.New` on the same specs, which a server pays once per chain; and `Decode` at three
sizes. `go test -run '^$' -bench . -benchmem` reproduces it, and CI runs the same benchmarks
with `-benchtime=10x` for one reason: to keep them compiling.

P13 is the first change made for a number rather than for a fixture, and the profile said where
to make it: `json.Decoder.Token` was 60.7% of reading a document, because for every scalar it
hands out it calls `Decode`, which is the reflection path. `internal/doc` now reads the bytes
itself — a recursive-descent `scanner` in `scan.go` that builds `*Object` and `*Array`
directly, keeps a number's literal by copying its bytes instead of parsing them, skips a comment
where whitespace is allowed (so `stripComments` and its copy of the whole input are gone, and
S23 keeps its meaning), and decodes string escapes by hand, since `strconv.Unquote` accepts `\x`
and `\'` and JSON does not. The risk was never speed but agreeing with `encoding/json` on the
edge of the language — surrogate pairs, control characters, invalid UTF-8, the exact set of
refusals — which is why `FuzzDecodeAgreesWithEncodingJSON` went into the tree a commit before
the scanner did. 64 KiB went from 4.89 ms to 0.71 ms and from 87,804 allocations to 23,600; the
before, the after and what is left are in `docs/performance.md`.

P14 is the rest of that document, and it corrected one of its own estimates by measuring first.
D2 is the capacity hint: `NewObjectSize` and `NewArraySize` in `internal/doc`, given the exact
size by `Clone` and a conservative four by the scanner, which took a 64 KiB read from 23,600
allocations to 19,669 and the time by 5% to 16%, and lowered the allocations of every
transform, because `Clone` is inside each of them. D3 was written down as replacing the
`bytes.Buffer` and quoting keys with `strconv.AppendQuote`, worth an estimated 5% to 10%;
measuring said otherwise on both counts. Writing a 64 KiB document cost 4.4 ms, as much as the
reader had before D1, so the writer was half of a round trip rather than a rounding error. And
`AppendQuote` is the wrong function: it leaves `<`, `>`, `&`, U+2028 and U+2029 alone where
`json.Marshal` escapes them, so a caller moving a document between `*Object` and
`map[string]any` would have seen the bytes change. `appendJSON` and `appendString` copy
encoding/json's spelling instead, including `\ufffd` for a byte that is not valid UTF-8, and
nothing outside the model is written by hand: a float64 still goes through `json.Marshal`, which
is where NaN and the infinities are refused. 4.4 ms became 0.84 ms and 22,293 allocations became
21; a 64 KiB round trip went from 9.3 ms to 1.5 ms. `BenchmarkEncode` and
`FuzzAppendStringMatchesJSONMarshal` came with it, the second comparing the string each spelling
stands for rather than its bytes so that `GOEXPERIMENT=jsonv1` stays a difference in the encoder.

A review of P6 to P14, reading for the public API, the reader and concurrency, found three
defects. None of them changed the answer of a single call, which is why the corpus stayed green
through all of them.

`modify` wrote a value the spec had written down as an array or an object into the document as
it stood, so the document and the compiled spec were the same container. Two calls from one
transform shared it, a later step's write into the output rewrote the spec, and the spec grew
with every call — which makes the concurrency paragraph of the `Transform` documentation false
for that path. `argument.copied` now marks such a literal and `evaluate` hands out
`doc.Clone` of it, which is what `defaultr` has always done for the same reason.
`TestALiteralContainerIsCopied` runs two calls and checks the second result and the spec.

`utils.CompactJson` panicked on a container that is a nil pointer inside a list: the walk
entered it, and `Object.Keys` dereferences the receiver. Such a value is written as null, so
`isNull` now treats the two alike and a list loses it the way it loses a null;
`TestCompactJsonTreatsANilContainerAsNull` covers both containers.

The writer of P14 refused `json.Number("")` where `json.Marshal` writes `0`, a regression
against the path it replaced, for the one value of the type a caller gets without writing
anything. `appendJSON` writes the zero literal as `0` now, and
`TestEncodingWritesTheZeroNumber` compares with the marshaller rather than with a fixed string.

P15 turned from the reference implementation to the person writing a spec. `mapping` compiles
a declarative table of `from`/`to`/`fn`/`lookup`/`default`/`drop` rules into a chainr spec of
the stock operations, so copy, function, default and drop rules behave like any hand written
spec and can still be inspected, traced or replaced. `templates` expand reusable rule lists
at compile time; `lookups` hold shared entries or `reverseOf` tables, with an optional
`normalize` list. Lookup rules have two compilation modes chosen by `mode`: the default
`runtime` calls `_golt_lookup`, a modifier function `mapping` registers with `golt`, keeping
table data in the process; `stock` expands each lookup at compile time into escaped literal
shift rules, producing a portable JOLT spec with exact string entries and its own stated
limits. `testdata`-backed unit tests and `docs/mapping.md` pin the compiler's refusals, and
`cmd/goltmap` prints the spec, composes fragments, transforms a document or hashes the spec.

P16 made a transform explain itself. `Chainr.Trace` runs a chain on copies and reports every
step's input, output and changes, the rule and paths of every write, every unresolved write,
the input leaves no rule claimed (`Coverage.UnmatchedInput`), the rules the data never
exercised (`Coverage.UnusedRules`) and, for compiled mappings, which lookup entries were used.
`cmd/golttrace` wraps that report and `-strict` turns either coverage gap into a failing exit
status, so a fixture can be a coverage gate. `docs/trace.md` defines the report shape and
coverage rules; only `shift` and `modify-*` report rules, while every operation still appears
with snapshots and changes.

P17 answered the questions after "does it transform?": why a generated rule exists, what a
chain is made of, and what is wrong with a spec before it runs. A mapping chain attaches
`Provenance` to its `Chainr`, so `Trace` reports each rule's business rules, lookup table and
entries and `Coverage.Tables` reports used and uncovered entries for both runtime and stock
lookups, while `UnusedRules` leaves generated table rules to that report. `mapping.Compose`
joins mapping tables and chainr fragments into one chain, shifting provenance steps and
renaming colliding table names in the report. `golt.CanonicalJSON` and `CanonicalHash` write
one compact encoding that keeps member order and number literals, which `goltmap -hash`
exposes. The `lint` package and `cmd/goltlint` check specs, tables and documents for unknown
operations and functions, undefined lookup tables, nested chainr, duplicate
`ruleSetId`/`version` pairs, specs hidden in escaped JSON strings, duplicate canonical
subtrees and the largest subtree contributors, with `docs/lint.md` defining the findings.

P18 made stock-mode lookup specs portable without letting their size grow linearly with every
rule that reads a table. `"dedupe": true` (stock mode only) groups scalar lookup rules by
table, `unknown` policy and default text; a group of at least two rules compiles to a gather
shift, one dictionary shift that maps all slots of the group through a single copy of the
entries, and the main shift that scatters codes to targets. The staging members
`_golt_input`, `_golt_dict` and `_golt_codes` exist only between steps. Differential tests
compare the deduped and plain stock chains over missing, null, typed, special-key and
staging-name inputs, and a table with no group compiles byte for byte like `"dedupe": false`.
The generated stock specs are measured against Java: the synthetic tables in
`mapping/testdata/stock_cases.json` pass through `tools/stockcases` and `StockGen.java` to
produce `testdata/stock.jsonl` (117 records from 24 tables), and `TestStockGolden` requires
both the frozen spec and the Java output to match. A read-only measurement against a private
rule set, whose names and data are not committed, recorded the practical effect: its 84-kB
forward table was 82.1% lookup dictionaries (11 tables of 83 entries), which stock mode
compiled to 46,283 bytes; dedupe reduced that by 92.8% to 3,310 bytes (96.1% smaller than the
original). Its 46-kB reverse table was 83.3% dictionaries; stock mode produced 34,866 bytes
and dedupe 3,272 bytes, 90.6% smaller than the non-deduped stock spec and 92.9% smaller than
the original. Java JOLT and golt agreed on every fixture run for both tables.

P19 turned from compiling a table to changing one safely. `mapping.Diff` and
`DiffJSON` validate and compile both tables exactly as `Compile` does and compare
business rules after template expansion: rules are matched by identity so an
insertion does not renumber every later rule, an in-place field change is
`changed` with the differing fields named, and moves are `moved`. Lookup renames
are only asserted when the old and new tables each have one key holding the same
value; a derived `reverseOf` table reports its entries once on the source table.
Options, templates and the compiled spec hash are reported separately, so a
`generatedOnly` change cannot hide as a business rule change. `mapping.Explain`
returns the static view of one table — metadata, options, chain hash and steps,
rules with their `fillsRule`/`defaults` links and folded `generated` spec rules,
lookups and templates — from the same parse and compile steps, so a rejected
table has no explanation. `mapping.Witnesses` proposes a minimal input for every
business rule and lookup entry the supplied fixtures did not cover, tracing each
candidate through the compiled chain before reporting it and recording
unreachable targets (a lookup key changed by `normalize`) as gaps.
`mapping.AffectedFixtures` replays fixtures through both tables and classifies each as
`changed`, `candidate` (same output but touched a changed target) or
`unaffected`. Tables may carry optional top-level `title`, `description` and
`intent` strings: they are validated as plain strings, ignored by compilation
and never enter the spec, hash or diff equality. `lint` findings for unknown
operations and functions, undefined lookup tables and escaped JSON now carry a
structured `suggestions` list naming the nearest known name by rune edit
distance, with deterministic ties. `docs/editing.md` writes the resulting edit
protocol down; `goltmap` exposes every view through `-before`/`-after`,
`-explain`, `-witness`, `-fixtures`, `-text` and `-fail-on-diff`.

P20 exported the relations a table describes as a deterministic graph.
`mapping.Graph` and `GraphJSON` validate the table as `Compile` does and build
nodes for input paths, business rules, lookup tables (one node per table, not
per entry), templates and output paths, with typed edges: `reads` from an input
path to a rule (including function source arguments), `writes` from a rule to
an output path, `lookup` from a rule to its lookup table, `reverseOf` from a
derived table to its forward table, `expands` from a template to the rules it
produced and `fills` from a default rule to the producing rule whose target it
fills. Node order is deterministic (sorted input paths, rule order, lookup and
template declaration order, sorted output paths) and edges are sorted by source,
kind rank and target. `Mermaid()` renders a `flowchart LR` and `DOT()` a
Graphviz digraph, both with positional node IDs (`n0`, `n1`, ...) and escaped
labels so path characters stay in quoted text; neither output carries
timestamps. `goltmap -graph json|mermaid|dot` writes the same forms.

M1–M4 shipped in `v0.8.0`, completing the review workflow across the CLI and the
VS Code-compatible extension `0.2.0`, which now requires CLI `v0.8.0`. M1 lets
Optimize and Lift adoption preview the candidate before writing:
`goltverify -optimize|-lift -out` accepts all-or-none `-expect-before-hash`,
`-expect-after-hash` and `-expect-fixtures-hash` preconditions and fails with
`stale-preview` without writing on a mismatch; the extension stages the gated
write in a disposable directory, renders changed locations, the Lift proposal
summary, a line or cross-format diff and the exact candidate JSON, rejects
duplicate keys with `duplicate-key`, discloses its 4,000,000 cell whole-file
fallback, and rechecks the hashes on confirmation. M2 extends `golttrace
-witness` across earlier chainr steps within 8-step, 32-candidate and 256-state
budgets, keeps unsupported, exhausted and unattributed targets under
`unmeasured`, adds the canonical `reportHash`, and exports only reported
witnesses through `-witness-fixtures-out` (refusing existing targets with
`output-exists`, writing nothing for `no-witnesses` and guarding a confirmed
write with `-expect-report-hash` and `stale-preview`); the extension adds
`golt: Save Witness Fixtures for Uncovered Rules`. M3 maps lint findings to
exact source ranges and publishes them as Problems diagnostics with JSONC, BOM,
CRLF, escaped-key and multi-root handling and a full clear/supersede lifecycle,
while the Webview stays the complete view. M4 adds the `review` package and
`goltreview` command for deterministic full review evidence bundles with
`schemaVersion` 1, five report slots whose unrequested runs are `notRun` with
reasons, `goltverify`-compatible hashes, privacy defaults with independent name
and payload consent markers, redacted embedded reports by default, and strict
standalone validation that checks nested report members, gate evidence and
payload hashes, preserving large number literals via `json.Number` and
reporting `invalid-bundle`; extension `golt: Open Review Bundle` validates
through the CLI and renders the bundle read-only.

`v0.9.0` adds `uuid`, `fromEpochMilli`, `toEpochMilli`, `now`, `nowEpochMillis`, `dateAdd`,
`dateSubstract` and `formatDate` — the reference implementation's date group — as a
supported JSON date subset rather than a port of `java.time` (S25), taking the registry
from 43 to 51 functions. `now` and `nowEpochMillis` read an injectable clock exposed as
`golt.SetClock`; `uuid` draws a version 4 UUID from `crypto/rand`; `testdata/dates.jsonl`
replays 290 deterministic reference calls and `internal/modifier/date_test.go` pins the
boundaries and deliberate deviations. The library leaves `time/tzdata` to the program:
every `cmd/` command and `goltwasm` embed it so region IDs work without system zoneinfo.
