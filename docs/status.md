# Capability matrix

Reference implementation: JOLT Community Edition (99 main sources / 11,784 lines in
`jolt-core`, 48 test classes / 168 `@Test`, 164 fixtures in `src/test/resources/json`).

Status legend: `[ ]` not started · `[~]` in progress · `[x]` implemented and differential-green · `[-]` closed by design / out of scope

No row is `[x]` yet. Every implementation row starts open by design — see README "Status: pre-alpha".

## Operations

11 spec aliases map onto 7 types.

| Alias | Type | Maturity | Notes |
| --- | --- | --- | --- |
| `shift` | Shiftr | `[ ]` | Largest surface: LHS match + RHS write path, 63 fixtures |
| `default` | Defaultr | `[ ]` | `[]` / `\|` / `*` syntax, array padding, precedence chain (13 fixtures) |
| `modify-overwrite-beta` | Modifier.Overwritr | `[ ]` | 38 fixtures shared across the three modifier modes |
| `modify-overwrite` | Modifier.Overwritr | `[ ]` | Same type, different alias |
| `modify-default-beta` | Modifier.Defaultr | `[ ]` | Writes on absent or nil |
| `modify-default` | Modifier.Defaultr | `[ ]` | Same type, different alias |
| `modify-define-beta` | Modifier.Definr | `[ ]` | Writes only on absent; uses `CONFLICT` over array indices |
| `modify-define` | Modifier.Definr | `[ ]` | Same type, different alias |
| `remove` | Removr | `[ ]` | Array indices must be deleted high-to-low (11 fixtures) |
| `sort` | Sortr | `[ ]` | No spec; `~`-prefixed keys sort first (2 fixtures) |
| `cardinality` | CardinalityTransform | `[ ]` | ONE/MANY truth table (10 fixtures) |

## Path elements

11 types. The last four are the ones a "minimal" port tends to drop and then regret.

| Element | Syntax | Maturity |
| --- | --- | --- |
| Literal | `foo` | `[ ]` |
| StarAll | `*` | `[ ]` |
| StarSingle | `rating-*` | `[ ]` |
| StarDouble | `*-*` | `[ ]` |
| StarRegex | `[a-z]+` / `(a\|b)` | `[ ]` |
| Amp | `&`, `&0`, `&(0,0)`, `&(1,2)` | `[ ]` |
| Array | `[0]`, `[]`, `[&1]`, `[#2]`, `[@3]` | `[ ]` |
| Transpose | `@`, `@(2,a.&1)` | `[ ]` |
| Hash | `#value` | `[ ]` |
| Dollar | `$` | `[ ]` |
| At | `@` | `[ ]` |

## Built-in functions (43)

Registry lives in `Modifier.STOCK_FUNCTIONS`.

### Strings (11)

- [ ] `toLower` `toUpper` `trim` `concat` `join`
- [ ] `split` `substring` `replace` `replaceAll`
- [ ] `leftPad` `rightPad`

`split` and `replaceAll` are `java.util.regex` based — see semantics S10.

### Math (14)

- [ ] `min` `max` `abs` `avg`
- [ ] `intSum` `longSum` `doubleSum`
- [ ] `intSubtract` `longSubtract` `doubleSubtract`
- [ ] `divide` `divideAndRound` `multiply` `multiplyAndRound`

All 14 depend on the numeric type-tag model — see semantics S1 and S13. `Math.java` is
559 lines and is the single largest function file.

### Objects (6)

- [ ] `toInteger` `toLong` `toDouble` `toBoolean` `toString` `size`

`toString` depends on JVM number formatting — see semantics S2.

### Squash (3)

- [ ] `squashNulls` `recursivelySquashNulls` `squashDuplicates`

`squashDuplicates` depends on Java deep equality — see semantics S3.

### Function base (4)

- [ ] `noop` `isPresent` `notNull` `isNull`

### Lists (5)

- [ ] `firstElement` `lastElement` `elementAt` `toList` `sort`

## Execution strategies (6)

| Strategy | Used by | Maturity |
| --- | --- | --- |
| `AVAILABLE_LITERALS` | Shiftr | `[ ]` |
| `ALL_LITERALS` | Modifier | `[ ]` |
| `COMPUTED` | Shiftr / Modifier | `[ ]` |
| `CONFLICT` | Modifier.Definr over list | `[ ]` |
| `AVAILABLE_LITERALS_WITH_COMPUTED` | Shiftr | `[ ]` |
| `ALL_LITERALS_WITH_COMPUTED` | Modifier | `[ ]` |

## Surrounding packages

| Package | Java size | Planned | Notes |
| --- | --- | --- | --- |
| `chainr` | 433 lines | `[ ]` | Spec compilation, operation registry, context plumbing |
| `json` | 1,025 lines (`json-utils`) | `[ ]` | Only if a first-class JSON helper is needed; `encoding/json` covers most of it |
| `chainr/instantiator` equivalent | 88 lines (`guice`) | `[-]` | Closed by design: explicit registry replaces DI, nothing to port |
| CLI | 499 lines | `[-]` | Out of scope; a `cmd/` binary may follow, not a library concern |
| `JoltUtils` | 553 lines | `[ ]` | `navigate` / `store` / `remove` / `listKeyChains` are public API in Java |

## Milestones

| Milestone | Exit criterion |
| --- | --- |
| P0 | `testdata/golden.jsonl` — 183 records over 141 fixtures, produced by the Java reference |
| P1 | `cmd/goltdiff` reports pass / mismatch / unimplemented for every record, as JSON |
| P2 | `shift` green on all 63 shiftr fixtures and the path-element unit tests |
| P3 | `default` / `cardinality` / three modifier modes green (61 fixtures) |
| P4 | All 11 operations and all 43 functions green |
| P5 | Semantics S1–S14 all `[x]` except S10, whose residual set is published |
