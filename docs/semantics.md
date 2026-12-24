# Compatibility semantics contract

This document is the normative contract between golt and JOLT Community Edition
(`io.joltcommunity`, Apache-2.0). Every entry describes a behaviour where a naive Go
implementation would *look* correct and *be* wrong. An entry is closed only when a
differential test against the Java implementation proves it.

Rules:
- A new entry is added before the code that depends on it is written, not after.
- Each entry names the Java source that defines the behaviour.
- "Guaranteed" entries block release. "Best effort" entries must publish their residual
  deviation set.

Legend for the status box: `[ ]` open, `[x]` verified by differential test.

---

## Part 1 — Value model

### S1. Numbers carry a type tag, not just a value

**Java:** `Math.*` and `Objects.toInteger/toLong/toDouble` dispatch on
`instanceof Integer | Long | Double | BigDecimal | BigInteger`. `intSubtract` returns empty
unless *both* operands are `Integer`, so a value of `5000000000` (parsed as `Long`) makes the
whole spec node silently skip. `Math.max` compares with `maxInt.longValue() >=
maxDouble.longValue()`, so `max(2, 2.5)` returns `2` while `max(1, 2.5)` returns `2.5`.

**golt:** a `number` struct carrying `kind` (`numInt`, `numLong`, `numBigInt`, `numDouble`,
`numDecimal`) plus the value. Arithmetic dispatches on `kind`, never on the Go type alone.
JSON decoding uses `json.Number`, never `float64`, so the range rules that pick Integer, Long
or BigInteger on both sides are the same rules.

**Verified by:** `testdata/functions.jsonl` — 1,762 calls answered by the reference
implementation and replayed by `TestTheStockFunctionMatrix`. The arguments are built by
parsing JSON on both sides, so the matrix holds the type a loaded document gives the
function rather than a type that is convenient to write down. The comparison is on the text
a result prints: Integer 5 and Long 5 are the same document, and the document is what a
caller sees. The recorded `kind` is kept for diagnosis, not asserted. A container is the
one exception, and it is compared as a decoded document instead, because the reference
implementation hands those back as a `HashMap` and the order its members come out in is not
part of the answer. `TestContainerComparison` pins that rule directly: the corpus holds a
single map result and that map has a single member, so the corpus alone cannot tell an
order-blind comparison from an order-sensitive one.

- [x] S1 verified (`testdata/functions.jsonl`, `internal/modifier/matrix_test.go`)

### S2. Number → text rendering

**Java:** `Objects.toString` delegates to `java.util.Objects.toString`, i.e. the value's own
`toString`. `Double.toString` uses plain decimal for `1e-3 <= |v| < 1e7` and scientific
notation outside it: `2.0` → `"2.0"`, `1e7` → `"1.0E7"`, `1e-4` → `"1.0E-4"`.

**golt:** `strconv.FormatFloat` with any flag does not match. A dedicated `javaDoubleText`
reproduces the Java thresholds, including the trailing `.0` and the `E` notation without a
`+` sign or leading zeros.

**Verified by:** the matrix's `toString` rows, which carry every boundary a document can
hold (`1e-3`, `9.0E-4`, `1e7`, `0.0`, `-0.0`), plus `TestJavaDoubleText` for the three
renderings no JSON text can reach: `NaN`, `Infinity` and `-Infinity`.

- [x] S2 verified (`testdata/functions.jsonl`, `internal/modifier/matrix_test.go`)

### S3. Deep equality for `squashDuplicates`

**Java:** `inputList.stream().distinct()` uses `equals`/`hashCode`: `Integer(1) != Long(1)`,
`1.0 != 1`, lists ordered, maps compared by content ignoring key order.

**golt:** `javaEquals(a, b any) bool`, type-tag aware, with map comparison order-insensitive
and list comparison order-sensitive. `reflect.DeepEqual` is not a substitute (it disagrees on
number kinds and on `NaN`).

**Verified by:** the matrix's `squashDuplicates` rows. `[1,1.0,"1",true,null,null]` keeps one
`null` and treats `1`, `1.0` and `"1"` as three members; `[{"a":1,"b":2},{"b":2,"a":1}]`
collapses to one map; `[[1],[1.0],[1]]` stays two lists; and a map where a list is expected
comes back as it stands, because only a `List` takes the `distinct()` path.

- [x] S3 verified (`testdata/functions.jsonl`, `internal/modifier/matrix_test.go`)

### S23. Reading a document: a comment is whitespace

*Added after S22, and filed here rather than in Part 3 because it is not a deviation: golt reads
a document the way the reference implementation's own reader does. Entries are numbered in the
order they were written down, not in the order they appear.*

**Java:** `JsonUtils` reads through a Jackson `ObjectMapper` with `ALLOW_COMMENTS` on, so `//`
to the end of the line and `/* */` are whitespace wherever whitespace is allowed, and nowhere
else. Inside a string they are text; a block comment that never closes is a parse error; a
comment between two tokens separates them rather than joining them, so `[1/*x*/2]` is two
numbers in one slot and is refused. A line comment ends at a line feed or a carriage return,
whichever comes first. The feature is used, not merely offered: 63 of the 164 fixtures in
`src/test/resources/json` carry comments and cannot be read without it.

**golt:** `golt.Decode` reads the bytes itself and treats both forms as whitespace: a comment is
skipped where whitespace is allowed and nowhere else, so it separates tokens instead of
concatenating them; within a string it is text, so `"http://x"` is a value; an unclosed block
comment is an error, and so is a source that is only a comment. `DecodeReader` follows
`Decode`. What is not ported is the rest of the facade — `customJsonUtil` (a module system for
configuring a mapper golt does not have), `classpathTo*` (what `embed` is for), the
`Json*Exception` types (an `error` is enough) — and Jackson's rendering of numbers on the way
in, which golt replaces with the literal (S1).

**Verified by:** `testdata/json.jsonl` — thirty comment positions plus four fixtures quoted
verbatim, each of them read by `JsonUtils` itself. Nine of the thirty are refusals, so the
boundary is measured on both sides, and one of them is a line comment ended by a bare carriage
return, which is where a reading of the syntax would have gone wrong.

- [x] S23 verified (`testdata/json.jsonl`, `internal/doc/comments.go`)

### S24. What a chain reports about its steps

*Added after S23. It is not a deviation either: the reference has these calls, and golt answers
them from what a Go transform can say about itself.*

**Java:** `Chainr` answers three questions beyond transforming. `transform(from, to, input,
context)` runs a sublist of the steps, 0-based with `to` exclusive, and refuses `from < 0 ||
to > size || to <= from` with a `TransformException` naming both numbers; `transform(to,
input)` is `transform(0, to, input, null)`. `hasContextualTransforms()` and
`getContextualTransforms()` report the steps that implement `ContextualTransform`: `Modifier`
implements it, the other stock operations do not. Whether a chainr entry may omit `spec` is
decided the same way, by whether the class implements `SpecDriven`; `sort` is the stock one
that does not.

**golt:** `*Chainr` carries all three. `TransformRange(start, end, input, ctx)` runs the sublist
and refuses the same ranges word for word; `Transform` is `TransformRange(0, len(steps), ...)`.
A Go transform cannot implement an interface to say it reads the context, so `Contextual` is a
marker method — `modifyTransform` implements it — and `ContextualTransforms` returns indices
where the reference returns the transforms themselves, because an index is what a caller
filling a context can act on. A spec is optional per operation through
`Registry.RegisterNoSpec`, which is how `sort` is registered; `Register` stays the default and
still demands one.

**Verified by:** `chainr_range_test.go` — the four ranges and four refusals of
`chainr/increments` — and `chainr_context_test.go`, which runs both cases of `chainr/context`
through Go transforms registered under the class names the fixture uses.

- [x] S24 implemented (`chainr.go`, `registry.go`)

---

## Part 2 — Transform semantics

### S4. Implicit array creation on write

**Java:** `ShiftrTraversr.handleFinalSet` is a three-state rule: absent or nil → assign
directly; already a `[]any` → append; already a scalar → replace with `[]any{old, new}`.

**golt:** identical three-state rule in the final step of the write path. Order of the
resulting array is observable, so it must not be produced by map iteration. Arrays are
`*doc.Array`, a pointer, because appending to a `[]any` field would replace the header the
parent container holds.

- [x] S4 implemented (`internal/traversr`, `internal/doc`)

### S5. Literal children win; computed children do not retry

**Java:** `ExecutionStrategy.applyKeyToLiteralAndComputed` applies the literal match and stops;
only when no literal matched does it walk the sorted computed list, breaking on the first
success. This is the `CONFLICT` strategy, which both Shiftr (when a literal could be
shadowed) and `modify-define` over array indices select, and it never backtracks.

**golt:** same short-circuit. Sorted computed list uses `ComputedKeysComparator`: type order
comes from the order map of the spec that uses it — Shiftr ranks `Amp(1) < StarRegex(2) <
StarDouble(3) < StarSingle(4) < StarAll(5)`, Modifier puts `Array` first and shifts the rest
down by one — then canonical-form length descending, then lexical. Ties keep spec order
(`sort.SliceStable`), because Java's `List.sort` is stable.

`ShiftrCompositeSpec.determineExecutionStrategy` returns `CONFLICT` — not merely
"literals with computed" — as soon as a computed child is not a star, or a star's
`stringMatch` accepts one of the literal keys. golt keeps that distinction as a separate
strategy because it changes the loop shape: `CONFLICT` tries the literal first per input
key and stops there, the with-computed variant runs the literal pass and then the computed
pass over the whole input.

- [x] S5 implemented (`internal/shift/strategy.go`)

### S6. Three-state optional: absent vs present-but-nil

**Java:** `common.Optional` distinguishes "key missing" from "key present with null value".
`default` and `modify-default` only write on the latter two states depending on `OpMode`:
`OVERWRITR` always, `DEFAULTR` only when nil, `DEFINER` only when absent.

**golt:** `val struct { v any; present bool }`. Collapsing this into `any == nil` breaks
`modify-default` on real data. The modifier keeps the three states as `optional`, and a
checkValue sibling (`key?`) makes the third state observable: the node claims the key but
writes nothing.

- [x] S6 implemented (`internal/modifier`)

### S7. `origSize` and `hashCount`

**Java:** `ArrayMatchedElement.origSize` remembers the array length *before* padding, so
nulls that golt itself inserted are distinguishable from nulls that were always there.
`MatchedElement.hashCount` is mutable: `[#n]` reads the cumulative match count of an ancestor.

**golt:** both fields on the matched element, mutated in the same order as Java. Two
consequences of the same code are worth writing down: a matched element created for a star
or array element also carries the parent's `origSize`, and the only elements that create an
`ArrayMatchedElement` are those two. Since the root of a walk is a plain `MatchedElement`,
no `ArrayMatchedElement` is ever reachable in a shift walk, so an array key such as `[0]` on
the left-hand side of a shift spec never matches anything. golt reproduces that —
`array.Match` returns nil and says why — rather than fixing a case no spec can depend on
and every future test would have to be reconciled with.

The modifier is where the other side of this shows. Its composite re-matches a level it
walks into as an `ArrayMatchedElement` whenever the value is a list, carrying the size the
list had before the spec padded it. A leaf that writes without an `origSize` writes
nothing, so this is what makes `*` and `[2]` write into a list at all; a spec that only
finds an `ArrayMatchedElement` above it, but writes below through a plain match, silently
drops the write.

- [x] S7 implemented (`internal/pathelement`, `internal/shift`, `internal/modifier`)

### S8. Two different unescape functions

**Java:** `SpecStringParser.removeEscapedValues` is used to *decide* a path element's type
(it strips escapes so `\*` is not seen as a wildcard); `removeEscapeChars` is used to produce
the *actual* key string. Merging them into one function produces correct-looking output for
simple keys and wrong output for every key containing a backslash.

**golt:** two functions with the same split of responsibility.

- [x] S8 implemented (`internal/pathelement/parse.go`)

### S9. Exception boundaries

**Java:** spec construction failures throw (`SpecException`) and abort the whole chainr.
At transform time, `ModifierLeafSpec.getFirstAvailable` catches all exceptions per evaluator
and moves to the next, and `FunctionEvaluator.evaluate` swallows exceptions and returns empty.
A multi-argument function with a missing argument throws, and is swallowed by that outer
catch, so the whole function yields empty rather than applying a partial value.

**golt:** identical split. Construction returns errors for every operation: a spec that
names an unknown function, an unparsable path or an unregistered operation fails there.
At transform time nothing returns an error — a function that cannot make a value answers
"nothing", and `leaf.firstAvailable` moves to the next expression, which is how
`FunctionEvaluator` swallows an exception. S10's gate applies the same split to one more
input: the dialect is checked while the spec is compiled, and a merely malformed pattern
waits for the transform, where it is "nothing" rather than a spec error.

- [x] S9 implemented (`internal/modifier`, `internal/javaregex`)

---

## Part 3 — Known deviations

These are the only places where golt is allowed to differ. Any addition here requires a
release note, not just a commit.

### S10. `java.util.regex` dialect

**Java:** `Strings.split` uses `String.split(regex)` (regex, limit 0, trailing empty strings
dropped) and `Strings.replaceAll` uses `String.replaceAll(regex, replacement)`, where the
replacement reads `$1` as a group reference and `\` as an escape for the next character.

**golt:** RE2 through `internal/javaregex`, in two layers, because a spec and a document
have to be answered differently. `javaregex.Unsupported` scans a pattern for constructs
`java.util.regex` has and RE2 does not; `javaregex.Compile` adds the syntax check on top of
it. A pattern the spec spells out is refused at construction by the first layer only: a
pattern that is merely malformed fails at transform time in Java too, and refusing the spec
would reject a document the reference implementation loads. At transform time the second
layer runs, so a pattern read from the document gets the same answer either way.
`javaregex.Replacement` translates the replacement string, because `$1abc` is group one
followed by `abc` in Java and a group named `1abc` in Go.

Refused at construction: lookaround (`(?=`, `(?!`, `(?<=`, `(?<!`), atomic, comment and
conditional groups (`(?>`, `(?#`, `(?(`, Python-style names (`(?P<`), backreferences
(`\1`–`\9`), `\G \Z \R \X \h \H \V \v \e \c \N \u`, inside a character class
both `\b` (RE2 has no backspace escape there) and `\Q` (RE2 quotes only outside one), `\S`
(there is no set difference to respell it with), a
character class nested in another (a union in Java), possessive
quantifiers (`*+`, `++`, `?+`, `{n,m}+`), POSIX bracket names (`[[:alpha:]]`), class
intersection (`&&`), `\p{Is…}` / `\p{java…}` / script names — `\p` accepts only a general
category — and the flags `(?u)`, `(?x)`, `(?d)` and `(?U)`. `(?U)` is the one that would
otherwise compile: Java reads it as Unicode character classes and RE2 as lazy quantifiers.

The allow-list is that refusal list's complement. Where Java's meaning has an exact spelling in
RE2, `Compile` rewrites the pattern to that spelling rather than publishing a difference:

- `.` outside a DOTALL scope becomes a class of everything but the five line terminators
  `java.util.regex` excludes (`\n`, `\r`, U+0085, U+2028, U+2029). Inside a DOTALL scope the
  two dialects already agree, so it is left alone. DOTALL is tracked per scope: `(?s)` reaches
  the end of its group and no further, and `(?s:` reaches only to its own `)`.
- `\s` and `\S` become classes over Java's six whitespace characters. Inside a character
  class `\s` is expanded to those six; `\S` there is refused, above.

`\Q...\E` is copied through untouched: nothing inside it is syntax in either dialect.

One difference survives, because no zero-width spelling of Java's `$` exists in RE2:

- `$` matches before a final line terminator in Java and only at the very end in RE2.

`testdata/functions.jsonl` measures the rewriting: eight texts — a carriage return, U+0085,
U+2028, U+2029, a newline, a vertical tab, a tab and a space, each between two letters — go
through `split` and `replaceAll` with `.`, `\s` and `\S`. Each is a value a pattern sees, and
RE2's reading of `.` or `\s` would have split or replaced it differently. `$` is the residue:
neither corpus anchors it against a value that ends in a line terminator.

- [x] S10 verified (`testdata/functions.jsonl`, `internal/javaregex/javaregex_test.go`)

### S11. Reflective operation loading

**Java:** `"operation": "com.example.CustomTransform"` instantiates an arbitrary class by
fully-qualified name; if it implements `SpecDriven` the spec is injected. A name that resolves
to no class, or to a class that is not a `Transform`, is a `SpecException` while the chain is
built.

**golt:** explicit registry only, so there is no class to load. A spec that names an
unregistered operation fails while the chain is built: the same phase, and the same thing the
caller has to do about it. The error wraps `ErrUnknownOp`, so a runner can tell a name the port
has not built yet from a spec the caller got wrong. Documented as not supported in README.

**Verified by:** the two cases JOLT's own `chainr/specformat` fixtures assert, as records
`rejections/chainr/operation-names-a-missing-class` and
`rejections/chainr/operation-names-a-class-that-is-no-transform` in `testdata/golden.jsonl`.
Both carry `"reflection": true`, which is how the corpus says that an unknown name is the
answer here rather than a gap: the harness counts golt's refusal as agreement, and counts
ordinary unknown names as unimplemented exactly as before.

- [x] S11 verified (`testdata/golden.jsonl`, `internal/harness/harness.go`)

### S20. A spec of the wrong shape is refused one step earlier than the reference

*Added after S19, and filed here rather than in Part 4 because it is a deviation: entries are
numbered in the order they were written down, not in the order they appear.*

**Java:** `Defaultr` does not check that its spec is a `Map`. It wraps whatever it was given
under a `root` key, builds a tree whose only child is that spec, and dies inside `transform`
with `NullPointerException: Cannot invoke "java.util.Collection.toArray()" because "c" is
null`. The spec is refused eventually, but only once a document is handed over, and with an
exception that names no rule.

**golt:** `defaultr.New` refuses a spec that is neither `nil` nor `*doc.Object`, with the
verdict the other four operations already give: a `*SpecError` naming the type it expected.
What a caller can observe changes only in *when* the error arrives, and nothing that works
today is affected, because every spec that runs is a map. The earlier arrival is what the
corpus accepts: the three records for this case carry `referenceCrashed`, and the harness
treats a spec-phase refusal as a pass only where the reference crashed instead of refusing a
spec ("The reference implementation dies here rather than refusing"). Reproducing the crash
would only keep the mistake hidden from the caller for longer.

**Verified by:** `testdata/golden.jsonl` — `rejections/default/spec-is-null`, `-is-a-list`,
`-is-a-string`; the harness rule itself is pinned by `TestFailures` in `internal/harness`.

- [x] S20 implemented (`internal/defaultr`, `internal/harness`)

### S21. A value that would make a document contain itself is not written

*Added after S20, and filed here for the same reason: it is a deviation, numbered when it was
written down.*

**Java:** nothing stops a transform from storing a container inside itself, and two shipped
code paths do exactly that:

- `Function.BaseFunction.apply` answers a call with two or more arguments with
  `Arrays.asList(args)`, and `SingleFunction.applyList` keeps an element it cannot convert. At
  a level shallow enough, `=toLower(@2, 'x')` therefore answers a list whose first element is
  the document being modified, and the leaf writes that list under a key of that document.
- `Shiftr` stores the subtree the input holds rather than a copy, and its final set appends
  when the destination already holds a list. A spec that writes one array to the same output
  path twice appends that array to itself.

Neither is checked. Jackson finds out while serialising the output, where it recurses until
its stack runs out and throws `StackOverflowError`. A crash names no rule, so there is no
output to match and no record the corpus could carry.

**golt:** `doc.Contains` says whether one container is reachable from another, by identity
rather than by value, and every write asks it first.

- `internal/modifier` asks about each value a function produced; one that contains the level
  it would be written into counts as no result, exactly like a function that could not make a
  value, so a list of alternatives moves on to the next expression.
- `internal/traversr` asks at the write itself, because a shift can reach the same place with
  no function involved. A write whose value contains the container it would go into is
  skipped, and the member keeps what it had.

A scalar never contains anything, so the usual write pays one type switch. What changes is
only the unrepresentable case: the output stays a tree, which is the only shape JSON can
spell, and a caller never meets a document that cannot be serialised.

**Verified by:** `TestRefusesToWriteTheDocumentIntoItself` (`internal/modifier`),
`TestShiftRefusesToWriteAContainerIntoItself` (`internal/shift`), `TestContains` and
`TestContainsTerminatesOnACycle` (`internal/doc`), plus the seeds the fuzz target wrote into
`testdata/fuzz/FuzzSpecAndDocument` when it found each case.

- [x] S21 implemented (`internal/doc`, `internal/modifier`, `internal/traversr`)

### S22. A path that names no element is refused while the spec is compiled

*Added after S21.*

**Java:** `SpecStringParser.parseDotNotation` answers an empty list for a notation such as
`.`, and nothing checks the length. `TransposePathElement` — the element that parses
`@(n,subPath)` — builds a `TransposeReader` for the sub-path and immediately asks it for its
canonical form; `PathEvaluatingTraversal.getCanonicalForm` appends a dot before every element
and then strips the first character of the builder, so an empty path makes that `substring(1)`
of an empty string. The spec dies while it is compiled, with
`StringIndexOutOfBoundsException: Range [1, 0) out of bounds for length 0` — an unchecked
exception at the phase a spec error was due. The write-key form (`"a": "@."`) takes a
different route through `parseAtPathElement` and does come out as a `SpecException`.

**golt:** `pathelement.NewTraversal` refuses a notation that parses to no element, with the
`*SpecError` a malformed path gets anyway: the same phase as the reference, with an error a
caller can branch on. Before that, golt compiled the path and handed the transform a traverser
with no root, which panicked on the first read — the fuzz target found it. Nothing that works
is affected: a path with no element describes no walk, and the only way to reach one is a spec
key that names no path.

**Verified by:** `TestNewTraversalRejectsAPathWithNoElement` (`internal/pathelement`), the
three records named `*path-names-no-element` under `rejections/shift`, and the fuzz seed that
found the panic.

- [x] S22 implemented (`internal/pathelement`)

### S25. Date functions: a supported JSON date subset

*Added after S24, and filed here rather than in Part 4 because it is a deviation: entries are
numbered in the order they were written down, not in the order they appear.*

**Java:** `Dates.java` implements the eight functions over `java.time`.
`java.time.format.DateTimeFormatter` accepts any Java pattern, parsing uses the default
`ResolverStyle.SMART` (so `2021-02-29` becomes `2021-02-28`), `ZoneId.of` takes abbreviations
and legacy offsets such as `GMT+0` and `EST`, `dateAdd` and `dateSubstract` apply duration and
period arithmetic, and `now` and `nowEpochMillis` read the system clock.

**golt:** the eight functions keep the reference names, argument shapes and the rule that any
failure answers empty, but they speak a fixed JSON date subset instead of the whole of
`java.time`. There is no general pattern language, abbreviation table, locale formatting or
resolver configuration to port.

- Formats. Seven fixed Java pattern strings are accepted: `yyyy-MM-dd`,
  `yyyy-MM-dd'T'HH:mm:ss`, `yyyy-MM-dd'T'HH:mm:ss.SSS`, `yyyy-MM-dd'T'HH:mm:ssX`,
  `yyyy-MM-dd'T'HH:mm:ssXXX`, `yyyy-MM-dd'T'HH:mm:ss.SSSX` and
  `yyyy-MM-dd'T'HH:mm:ss.SSSXXX`. The one-argument `fromEpochMilli` form and `now` default to
  `yyyy-MM-dd'T'HH:mm:ssX`. Offset output is RFC 3339 (`Z` or `±HH:MM`), and `X` is an alias
  for `XXX` on both input and output. Text is matched strictly: fixed field widths, exactly
  three millisecond digits where the pattern has them, a real calendar date, years
  `0001..9999`, and offsets up to `±18:00`. Any other pattern, including a literal `'Z'`
  pattern, is refused.
- Zones. The default is UTC. A zone argument accepts `Z`, `UTC` or `GMT`, a strict `±HH:MM`
  fixed offset up to `±18:00`, or an IANA region ID containing `/`, resolved by Go's
  `time.LoadLocation` with whatever database the running program provides (`ZONEINFO`,
  operating system zoneinfo, `$GOROOT/lib/time/zoneinfo.zip`, or the copy embedded by
  `time/tzdata`). The library does not import `time/tzdata`, because Go's guidance is that
  each program's main package chooses: every command in `cmd/` blank imports it so the CLI
  and the browser build stay self-contained, while a program linking golt imports it
  itself or sets `ZONEINFO` if it needs region zones without system tzdata. The module
  still has no third-party dependencies and ships no extra `tzdata.zip`. Abbreviations and
  one-word legacy names (`EST`, `CET`, `Local`, `GMT+0`, `Europe`, `utc`) are refused. An
  offset-bearing input names its instant by its own offset, but the zone argument is
  still validated as written.
- Arithmetic. A duration uses ISO 8601 `P...`/`PT...` syntax: optional leading sign, optional
  per-component sign, case-insensitive units, `Y M W D` in that order at most once each
  before `T` and `H M S` after it, a fractional seconds field of up to nine digits written
  with `.` or `,` inside the number, and a bound of `1_000_000_000` per component (`W`
  counts seven days). Date fields are calendar arithmetic on the local wall clock in the
  target zone: years and months are combined into one month step with one end-of-month
  clamp, days move the local date without touching the wall clock, and local time is rebuilt
  once. Time fields are elapsed time added to the instant. `P1D` and `PT24H` therefore differ
  across a daylight saving change, and a duration with no date fields never rebuilds the
  local time, so an instant in an overlap keeps the offset it arrived with.
- Identity. `uuid` draws from `crypto/rand` and answers a lower-case version 4 UUID,
  ignoring its arguments. `nowEpochMillis` answers the current epoch in milliseconds as a
  Long and also ignores its arguments. The clock that `now` and `nowEpochMillis` read can be
  replaced through `modifier.SetClock`, re-exported as `golt.SetClock`, which returns a
  function that restores the previous clock; the clock is read atomically.

**Deliberate deviations from `java.time`:**

- `X` formats and parses `±HH:MM`, where `java.time` writes `±HH` under `X` and refuses
  `±HH:MM` input under it.
- Arbitrary Java patterns and a literal `'Z'` pattern are refused rather than delegated to
  `DateTimeFormatter`.
- Parsing is strict where `java.time` defaults to `ResolverStyle.SMART`: `2021-02-29` is
  refused, not clamped to the 28th.
- An offset-bearing input still requires a valid zone argument, so `GMT+0` is refused even
  though `java.time` accepts it.
- Time fields are elapsed time on the instant, not wall-clock fields; only date fields
  rebuild the local time.
- A daylight saving gap or overlap follows Go's `time.Date` rules: `2026-03-08T02:30:00` in
  `America/New_York` normalises backwards to `2026-03-08T01:30:00-05:00`, and the ambiguous
  `2026-11-01T01:30:00` takes the earlier offset `-04:00`.
- A zone whose offset is not a whole number of minutes is refused when the pattern has to
  print that offset; date and local outputs still work.

**Verified by:** `testdata/dates.jsonl` — 290 calls `DateGen` ran through the reference
implementation and `TestTheDateMatrix` replays. The corpus holds only deterministic calls on
which the subset and `java.time` agree; the calls that differ (arbitrary patterns, `GMT+0`,
SMART dates) are pinned by `internal/modifier/date_test.go`, as are `uuid`,
`nowEpochMillis` and successful `now` calls, which assert shape or run against an injected
clock.

- [x] S25 implemented (`internal/modifier/isodate.go`, `internal/modifier/date.go`,
  `internal/modifier/date_test.go`)

---

## Part 4 — Implementation hazards (not JOLT behaviour, but port-specific)

### S12. Go map iteration is randomised

**Java:** `ModifierCompositeSpec.literalChildren` is a `LinkedHashMap` and
`ExecutionStrategy.ALL_LITERALS` applies *every* literal child, including ones whose key is
absent — so iteration order affects output when literals interact.

**golt:** every ordering-bearing container is an explicit slice of `{key string, spec Spec}`, and
a document object keeps its member order in a `keys` slice next to its value map (S15).
Grep-able rule: no `for k := range` over a spec container or over an object's values.

- [x] S12 implemented (`internal/doc`, `internal/shift`)

### S13. `BigDecimal` has two incompatible construction paths in JOLT

**Java:** `Math.multiplyAndRound` uses `BigDecimal.valueOf(double)` (decimal shortest form);
`Math.divideAndRound` uses `new BigDecimal(double)` (exact binary expansion). They differ by
up to 1 ulp on the same input and must not be unified.

**golt:** two distinct rounding helpers, each named after the Java call it reproduces:
`decimalFromDouble` for the exact binary expansion, `decimalValueOf` for the shortest
form. A `BigInteger` multiplied by a `Double` widens the double with `decimalValueOf`,
which is the pairing `Math.multiply` itself chooses, rather than falling through to the
`long` branch and saturating.

One visible consequence: the corpus records what Jackson writes, and
`JsonNodeFactory.numberNode(BigDecimal)` strips trailing zeros unless configured otherwise.
So a product keeps 46 digits in golt and loses its trailing zero in the corpus text — the
same number, and the comparison is by value, not by spelling.

- [x] S13 implemented (`internal/modifier/number.go`)

### S14. Transpose path element truncates non-integers

**Java:** `TransposePathElement.evaluate` coerces a numeric result via
`((Number) data).longValue()`, so `@foo` pointing at `2.5` yields `"2"`.

**golt:** reproduce, with a test, and note it as intentional in the function's doc comment.

- [x] S14 implemented (`internal/pathelement/transpose.go`)

### S15. Object member order is part of the output contract

**Java:** documents are `LinkedHashMap`, so an input object's members keep their document
order, and a wildcard that turns an object into an array produces that order. `set` on an
existing key keeps its position; a new key is appended. Reordering members is therefore not
a cosmetic difference — it is a different output.

**golt:** `doc.Object` holds `values map[string]any` plus `keys []string`; `Set` keeps the
position of an existing key, `Delete` removes it from the slice, and `MarshalJSON` writes in
`keys` order. Decoding builds those two types directly for the same reason: a `map[string]any`
would lose the order before the transform ever sees it.

- [x] S15 implemented (`internal/doc`)

### S16. `&x` is two path elements, not one

**Java:** `AmpPathElement.findEndOfReference` stops at the first character that is not a
digit, `,`, `(` or `)`, and returns `0` when that character is the one right after `&`. So
`&x` parses as the reference `&(0,0)` followed by the literal text `x` — it is accepted, it
canonicalises to `&(0,0)x`, and it means "the matched key, then the character x". `&()` and
`&(1,2,3)` are the ones that throw.

**golt:** the same split, kept deliberately. A port that treats `&` followed by a
non-reference as a single malformed element rejects specs the reference implementation runs.

- [x] S16 implemented and pinned by a parse test (`internal/pathelement`)

### S17. Cardinality writes only into objects

**Java:** `CardinalityLeafSpec.performCardinalityAdjustment` takes the parent container as a
`Map`, and the cast happens before the relationship is looked at. A leaf that matches inside a
list therefore throws `ClassCastException` whether or not it would have written anything:
`{"payload":{"*":"ONE"}}` over `{"payload":[1,2]}` fails even though `ONE` leaves a scalar
alone. The same cast is a legal no-op at the root, where the parent is `null`; there the
failure, if any, arrives later as a `NullPointerException` when a value has to be written.

**golt:** the same boundary, expressed as an error: `checkContainer` rejects any container that
is neither `nil` nor `*doc.Object`, before the adjustment is worked out. Rewriting the element
in place instead would be an improvement on the reference implementation — and an improvement
here means a document a JOLT user cannot migrate.

- [x] S17 implemented and pinned by a test (`internal/cardinality`)

### S18. `remove` collects array indices, then deletes them high-to-low

**Java:** `RemovrCompositeSpec.processChildren` gathers the indices every child wants gone into
a `HashSet`, sorts them with `Comparator.reverseOrder()`, and only then calls `remove(index)`.
A leaf reads its key as an index with `Integer.parseInt`; a negative number or a
`NumberFormatException` yields null, so `{"a":""}` against `[1,2]` removes nothing instead of
failing, and an index past the end is dropped at the same place. Against a list only a literal
index and the lone `*` mean anything — `tuna*` is a key of an object and has nothing to say about
a list — and a composite never deletes anything itself: it changes the list below it and
returns an empty answer.

**golt:** the same three-part shape, in `composite.processChildren`: collect, dedupe, sort
descending, delete. `arrayIndex` reproduces the `parseInt`/non-negative rule. Deleting index 0
then index 3 removes the original 0 and 4 instead, and that error is invisible in every fixture,
because each one names a single index at a level; the tests name two.

A second detail of the same constructor: Java splits a spec key on `"\\|"` with `String.split`'s
default limit, so trailing empty alternatives go and a leading one stays — `"a|"` is `a`, while
`""` is one empty literal key rather than none.

- [x] S18 implemented and pinned by a test (`internal/removr`)

### S19. `sort` orders keys by UTF-16 code unit

**Java:** `Sortr.JsonKeyComparator` returns -1 when only `a` starts with `~` and otherwise
returns `a.compareTo(b)`, which compares UTF-16 code units. The tilde test comes before the
comparison of the keys themselves, so `~` sorts before `~a`, and both sort before `""`. `sortJson`
copies every `Map` into a new `LinkedHashMap` and every `List` into a new `ArrayList` without
reordering it: the order of a list is intent, the order of a map is not.

**golt:** `sortr.Sort` returns a copy, applies the same comparator, and recurses through list
elements without moving them. Comparing bytes would look right on ASCII and be wrong on exactly
the keys this is for: a supplementary character is a surrogate pair (0xD83D…) there, so it sorts
before U+E000, while its UTF-8 encoding (0xF0 0x9F…) sorts after. `utf16.Encode` follows the JVM.

Note that `diff.Compare` ignores member order, deliberately, because no other operation promises
it — so this operation's correctness is asserted on the serialised document, not on the diff.

- [x] S19 implemented and pinned by a test (`internal/sortr`)

---

## Notes on what is *not* in this contract

`Defaultr` iterates its children from a `HashSet`, which looks non-deterministic. It is not:
the precedence comparator returns 0 only between two literal keys, and two distinct literal
keys at the same level write to different target keys, so their order is unobservable. The
deterministic part — `LITERAL` → `OR` (by `orCount`, then raw key) → `STAR` — is what golt
reproduces.
