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

**golt:** a `num` struct carrying `kind` (`kInt`, `kLong`, `kBigInt`, `kDouble`, `kBigDec`)
plus the value. Arithmetic dispatches on `kind`, never on the Go type alone. JSON decoding
must use `json.Number`, never `float64`.

**Verified by:** table-driven tests, one row per `(kindA, kindB)` pair per function.

- [ ] S1 open

### S2. Number → text rendering

**Java:** `Objects.toString` delegates to `java.util.Objects.toString`, i.e. the value's own
`toString`. `Double.toString` uses plain decimal for `1e-3 <= |v| < 1e7` and scientific
notation outside it: `2.0` → `"2.0"`, `1e7` → `"1.0E7"`, `1e-4` → `"1.0E-4"`.

**golt:** `strconv.FormatFloat` with any flag does not match. A dedicated
`javaDoubleToString` reproduces the Java thresholds, including the trailing `.0` and the
`E` notation without a `+` sign or leading zeros.

**Verified by:** boundary table around `1e-3`, `1e7`, `0`, `-0.0`, `NaN`, `Infinity`.

- [ ] S2 open

### S3. Deep equality for `squashDuplicates`

**Java:** `inputList.stream().distinct()` uses `equals`/`hashCode`: `Integer(1) != Long(1)`,
`1.0 != 1`, lists ordered, maps compared by content ignoring key order.

**golt:** `valueEqual(a, b any) bool`, type-tag aware, with map comparison order-insensitive
and list comparison order-sensitive. `reflect.DeepEqual` is not a substitute (it disagrees on
`num` kinds and on `NaN`).

- [ ] S3 open

---

## Part 2 — Transform semantics

### S4. Implicit array creation on write

**Java:** `ShiftrTraversr.handleFinalSet` is a three-state rule: absent or nil → assign
directly; already a `[]any` → append; already a scalar → replace with `[]any{old, new}`.

**golt:** identical three-state rule in the final step of the write path. Order of the
resulting array is observable, so it must not be produced by map iteration.

- [ ] S4 open

### S5. Literal children win; computed children do not retry

**Java:** `ExecutionStrategy.applyKeyToLiteralAndComputed` applies the literal match and stops;
only when no literal matched does it walk the sorted computed list, breaking on the first
success. `CONFLICT` (used by `modify-define` over array indices) never backtracks.

**golt:** same short-circuit. Sorted computed list uses `ComputedKeysComparator`: type order
`Array(1) < StarRegex(2) < StarDouble(3) < StarSingle(4) < StarAll(5)`, then canonical-form
length descending, then lexical.

- [ ] S5 open

### S6. Three-state optional: absent vs present-but-nil

**Java:** `common.Optional` distinguishes "key missing" from "key present with null value".
`default` and `modify-default` only write on the latter two states depending on `OpMode`:
`OVERWRITR` always, `DEFAULTR` only when nil, `DEFINER` only when absent.

**golt:** `val struct { v any; present bool }`. Collapsing this into `any == nil` breaks
`modify-default` on real data.

- [ ] S6 open

### S7. `origSize` and `hashCount`

**Java:** `ArrayMatchedElement.origSize` remembers the array length *before* padding, so
nulls that golt itself inserted are distinguishable from nulls that were always there.
`MatchedElement.hashCount` is mutable: `[#n]` reads the cumulative match count of an ancestor.

**golt:** both fields on the matched element, mutated in the same order as Java.

- [ ] S7 open

### S8. Two different unescape functions

**Java:** `SpecStringParser.removeEscapedValues` is used to *decide* a path element's type
(it strips escapes so `\*` is not seen as a wildcard); `removeEscapeChars` is used to produce
the *actual* key string. Merging them into one function produces correct-looking output for
simple keys and wrong output for every key containing a backslash.

**golt:** two functions with the same split of responsibility.

- [ ] S8 open

### S9. Exception boundaries

**Java:** spec construction failures throw (`SpecException`) and abort the whole chainr.
At transform time, `ModifierLeafSpec.getFirstAvailable` catches all exceptions per evaluator
and moves to the next, and `FunctionEvaluator.evaluate` swallows exceptions and returns empty.
A multi-argument function with a missing argument throws, and is swallowed by that outer
catch, so the whole function yields empty rather than applying a partial value.

**golt:** identical split — errors returned during construction, errors tolerated at transform
time, with the same granularity. Swallowing more than Java does hides real bugs; swallowing
less changes output.

- [ ] S9 open

---

## Part 3 — Known deviations

These are the only places where golt is allowed to differ. Any addition here requires a
release note, not just a commit.

### S10. `java.util.regex` dialect

**Java:** `Strings.split` uses `String.split(regex)` (regex, limit 0, trailing empty strings
dropped) and `Strings.replaceAll` uses `String.replaceAll(regex, replacement)` with `$1`
backreferences.

**golt:** RE2 has no lookaround, no backreferences, no atomic groups. Planned mitigation:
`regexp2` for the compatible subset, plus a construction-time validator that rejects
constructs outside the allowed set, plus a published allow-list.

**Residual deviation:** unavoidable. The goal is to convert silent divergence into a startup
error.

- [ ] S10 open

### S11. Reflective operation loading

**Java:** `"operation": "com.example.CustomTransform"` instantiates an arbitrary class by
fully-qualified name; if it implements `SpecDriven` the spec is injected.

**golt:** explicit registry only. A spec that names an unregistered operation fails at
construction. Documented as not supported in README.

- [x] S11 closed by design

---

## Part 4 — Implementation hazards (not JOLT behaviour, but port-specific)

### S12. Go map iteration is randomised

**Java:** `ModifierCompositeSpec.literalChildren` is a `LinkedHashMap` and
`ExecutionStrategy.ALL_LITERALS` applies *every* literal child, including ones whose key is
absent — so iteration order affects output when literals interact.

**golt:** every ordering-bearing container is an explicit slice of `{key string, spec Spec}`.
Grep-able rule: no `for k := range` over a spec container.

- [ ] S12 open

### S13. `BigDecimal` has two incompatible construction paths in JOLT

**Java:** `Math.multiplyAndRound` uses `BigDecimal.valueOf(double)` (decimal shortest form);
`Math.divideAndRound` uses `new BigDecimal(double)` (exact binary expansion). They differ by
up to 1 ulp on the same input and must not be unified.

**golt:** two distinct rounding helpers, each named after the Java call it reproduces.

- [ ] S13 open

### S14. Transpose path element truncates non-integers

**Java:** `TransposePathElement.evaluate` coerces a numeric result via
`((Number) data).longValue()`, so `@foo` pointing at `2.5` yields `"2"`.

**golt:** reproduce, with a test, and note it as intentional in the function's doc comment.

- [ ] S14 open

---

## Notes on what is *not* in this contract

`Defaultr` iterates its children from a `HashSet`, which looks non-deterministic. It is not:
the precedence comparator returns 0 only between two literal keys, and two distinct literal
keys at the same level write to different target keys, so their order is unobservable. The
deterministic part — `LITERAL` → `OR` (by `orCount`, then raw key) → `STAR` — is what golt
reproduces.
