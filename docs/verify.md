# Verifying one program against another

Changing a mapping table, or replacing a hand-written chainr spec with a table,
raises the same question: does the new program still produce the documents the
old one produced? The `verify` package answers it by running two compiled
programs over the same fixtures and comparing their outputs strictly. It is a
behaviour check, not a rule diff: `mapping.Diff` reads the table, `verify`
runs it.

`cmd/goltverify` is a thin command line wrapper around the package. The browser
playground uses the same comparison for its Optimize and Lift tabs, which show
the gate and per-fixture results for the proposed candidate on the current
fixtures.

## API

```go
before, err := verify.CompileTableJSON(beforeJSON)
if err != nil {
	return err
}
after, err := verify.CompileSpecJSON(afterJSON)
if err != nil {
	return err
}
comparison, err := verify.Compare(before, after, fixtures)
if err != nil {
	return err
}
if comparison.Gate != verify.GateVerified {
	// review comparison.Results before the change is adopted
}
```

A program is one compiled side. Compiling is explicit about the program form,
and each form keeps the errors its compiler already uses:

| Function | Input | Compiler | Failure code |
| --- | --- | --- | --- |
| `CompileSpecJSON` | JSON text of a chainr spec | `golt.Decode` then `golt.Chain` | `decode-error`, `invalid-spec` |
| `CompileSpecValue` | a decoded chainr spec value | `golt.Chain` | `invalid-spec` |
| `CompileTableJSON` | JSON text of a mapping table | `golt.Decode` then `mapping.Chain` | `decode-error`, the table compiler's `*mapping.Error` |
| `CompileTableValue` | a decoded mapping table value | `mapping.Chain` | the table compiler's `*mapping.Error` |
| `CompileJSON` | either, dispatched by shape | as above | as above |

`Program.Kind` reports `spec` or `table`, and `Program.Hash` reports the
canonical SHA-256 of the program document the program was compiled from.
A mapping table compiled with runtime lookups calls `_golt_lookup`, which the
`mapping` package registers for the process, so a table program needs the
`mapping` package linked in — true whenever the table is compiled through any
of the functions above.

`Compare` runs both programs over a list of `Fixture` values — the same
`mapping.Fixture` type (`Name`, `Input`) that `mapping.RunFixtures` and
`goltmap -fixtures` use — and returns a `Comparison`. Fixture names must be
non-empty and unique; a bad fixture list is refused with the `invalid-fixture`
code before any fixture runs. Results are reported in fixture name order.

`CompareJSON` decodes and compiles both sides from JSON text and then calls
`Compare`. Each side is dispatched by JSON shape, so an array is a spec and an
object is a table; a chainr spec can therefore be compared with a mapping
table as well as with another spec.

## Comparison contract

The contract is strict document comparison:

- Each side runs on an independent copy of the fixture input. A program that
  edits its document in place — `default`, `modify`, `remove`, `cardinality` do
  — cannot affect the other side or the caller's fixtures.
- Each side's output is compared as `golt.CanonicalJSON` bytes. Object member
  order is significant, array order is significant, and number literals stay
  significant: `2`, `2.0` and `2.00` are three different outputs. A change that
  reorders members or rewrites a number literal is reported even though a JSON
  parser would load both documents as equal values.
- Whitespace, comments and the way a string is escaped are not significant:
  decoding normalizes them, so `{"a": 1}` and `{/*x*/"a":1}` with the same
  value are the same output, and `\u0061` is the same key as `a`.

This differs on purpose from `mapping.AffectedFixtures`, which keeps its own
semantic comparison contract (see [mapping.md](mapping.md#replaying-fixtures-against-a-change)).
A rule diff says which rules changed; a fixture impact says which fixtures
touched a changed rule; only `verify` says whether the outputs are identical
down to member order and number literals.

## Differences

A `different` result carries `differences`, computed from the two canonical
documents rather than from a generic JSON comparison, so the report can name
what an order- and literal-sensitive comparison found. Each difference has a
`path` (the same style as a trace: `$` for the root, plain keys with dots,
other keys quoted, array elements as `[0]`), a `kind`, and the `before` and
`after` text where one applies:

| Kind | Meaning | `before` / `after` |
| --- | --- | --- |
| `order` | the object at `path` holds the same keys in a different order | the two key sequences as JSON arrays of strings |
| `literal` | the numbers at `path` are equal in value but written differently (`2.0` vs `2`) | the two number literals as written |
| `value` | the scalars at `path` have different values (including two numbers that differ in value) | the two canonical texts |
| `type` | the values at `path` have different JSON types | the two canonical texts |
| `length` | the arrays at `path` have different lengths | the two lengths |
| `added` | an object member or array element present only on the after side | empty |
| `removed` | an object member or array element present only on the before side | empty |

An object's `order` difference is reported once for the object, comparing only
the key sequence the two sides share, so a member that is only added or removed
is reported as `added` or `removed` instead of distorting the order. Both sides
are walked in member order, so a report is deterministic.

## Gates

A comparison ends in one of four gates, and a gate is the answer to "may this
change be adopted on this evidence". A caller can still have an independent
known-behaviour caveat — `lift` reports one as an `adoptionBlock` — and that
block overrides a `verified` gate; the gate itself is only the fixture result.

| Gate | When | Meaning |
| --- | --- | --- |
| `verified` | at least one fixture, every fixture `equal` | every fixture that ran produced the same output on both sides |
| `mismatch` | any fixture `different` | at least one fixture proves the outputs differ |
| `unverified` | no fixture, or no `different` but at least one fixture `error` | nothing was proved either way |
| `rejected` | a side could not be compiled | reported as the error of the call, never as a returned comparison |

A fixture is `equal` when both sides produced the same canonical output,
`different` when both produced an output and the outputs differ, and `error`
when at least one side failed — a transform error on the fixture input, or an
output that cannot be encoded as canonical JSON. A side that failed before
producing a trace has no summary. When both sides fail, `errors` lists both
failures in before, after order and `error` repeats the before one; a single
side failure fills only `error`.

## Report schema

`Comparison` is the report `Compare` returns and the JSON `goltverify` writes.
It carries `"schemaVersion": 1` (`verify.SchemaVersion`) so a consumer can tell
which report shape it is reading, and it has no timestamps.

| Field | Meaning |
| --- | --- |
| `schemaVersion` | `verify.SchemaVersion` (1) |
| `gate` | the gate above |
| `beforeHash` | canonical SHA-256 of the before program document |
| `afterHash` | canonical SHA-256 of the after program document |
| `fixturesHash` | canonical SHA-256 of the sorted fixture list |
| `fixtures` | number of fixtures compared |
| `results` | one entry per fixture, in fixture name order |

The three hashes pin the report to the inputs it was computed from. A caller
that stores a report beside the programs and fixtures can recompute the hashes
and tell a stale report from a current one: a changed table, spec or fixture
list changes its hash even when the report's gate would not have moved. The
hashes are `golt.CanonicalHash` values of the decoded documents, so reformatting
or commenting a program does not make its report stale. They are also the
values a candidate preview passes back to `goltverify -optimize|-lift -out`
through `-expect-before-hash`, `-expect-after-hash` and
`-expect-fixtures-hash` to guard the write (see
[docs/optimize.md](optimize.md#candidate-hash-preconditions) and
[docs/lift.md](lift.md#candidate-hash-preconditions)).

Each entry of `results` has:

| Field | Meaning |
| --- | --- |
| `name` | fixture name |
| `status` | `equal`, `different` or `error` |
| `output` | on `equal`, the canonical output embedded verbatim so member order and number literals survive |
| `differences` | on `different`, the differences above |
| `error` | the side failure: `side` (`before`/`after`), `phase` (`decode`/`compile`/`transform`/`encode`), `message` |
| `errors` | both side failures when both sides failed, in before, after order |
| `trace` | a diagnostic summary of the two runs |

`trace` holds `before` and `after`, each a summary of that side's trace: the
number of `steps`, `writes`, `unresolved` writes and `changes`, plus
`ruleWrites` (`step`, `operation`, `rule`, `from`, `to`) and
`unresolvedWrites` (`step`, `operation`, `rule`, `from`) in step order. It
exists to explain a difference — which rules ran, where they wrote — and it is
diagnostic only: equal outputs do not show that the two programs executed the
same path, and different traces do not show that the outputs differ.

`Comparison.Text` renders a compact review summary: the gate, the fixture
count, then one line per fixture with its status and name, a line per
difference and a line per failure.

## Command line

```sh
goltverify -before old.json -after mapping.json -fixtures fixtures/
goltverify -before spec.json -after table.json -fixtures fixtures.json -text
goltverify -before old.json -after mapping.json -fixtures fixtures/ -fail-on-mismatch
```

| Flag | Meaning |
| --- | --- |
| `-before` | the before program: a chainr spec or a mapping table file |
| `-after` | the after program: a chainr spec or a mapping table file |
| `-fixtures` | a fixture file or a directory of `*.json` fixture files (optional) |
| `-text` | write the review summary instead of JSON |
| `-out` | write the report to this file instead of stdout |
| `-fail-on-mismatch` | exit 1 when the gate is not `verified`, after writing the report |
| `-error-format` | `text` (default) or `json` for failures |
| `-version` | print the command version and exit |

The same command also proposes conservative spec rewrites with `-optimize -spec
S` and verifies the candidate on the fixtures; that mode and its report are
documented in [optimize.md](optimize.md).

Witnesses for an uncovered chainr-spec rule can become additional fixtures
without hand-writing them:

```sh
golttrace -spec spec.json -witness -fixtures fixtures/ -witness-fixtures-out spec.witnesses.json -out witness-report.json
goltverify -before old.json -after spec.json -fixtures spec.witnesses.json
```

`-witness-fixtures-out` writes only the reported `witnesses` as a fixture array
of `{"name", "input"}` objects in stable target order, named `witness-001`,
`witness-002`, and so on; `gaps` and `unmeasured` targets are never written.
It requires `-witness -spec` and a new destination: an existing file, directory,
symlink or hard link is refused with `output-exists` (exit 2), and an empty
witness list writes no file and fails with `no-witnesses` (exit 1) while the
witness report is still written to stdout or `-out`. The witness report carries
a `reportHash`; passing the confirmed report's hash with
`-expect-report-hash <reportHash>` makes the CLI compare it after generating
the report and before creating the fixture file. A mismatch fails with
`stale-preview` (exit 1), writes no fixture file, and still writes the current
report to stdout or `-out` so it can be reviewed and confirmed again. When
`-fixtures` names a
directory, a destination inside that directory is refused with `usage` (exit
2): the directory loader reads every `*.json` file as one input document, so
the exported fixture array would be read as a single document. The report
destination given to `-out` must not resolve to the same target as `-spec`,
`-fixtures` or `-witness-fixtures-out`, lie inside a `-fixtures` directory, or
resolve to the same file as an entry of that directory, including through a hard
link or a symlink stored there;
those are `usage` (exit 2) as well, so the source and existing fixtures are
never overwritten. Save the witness file outside
the fixtures directory and pass the file explicitly with `goltverify
-fixtures <path>`, or merge it into a fixture source yourself. See
[trace.md](trace.md#command-line) for the full flag contract.

A witness fixture is sample evidence for the rule it targets, not an
equivalence proof; adding it widens the fixtures `goltverify` compares and
nothing more.

`-before` and `-after` are required; each is dispatched by shape, so either
may be a spec or a table. A fixture file holds a JSON array of `{"name",
"input"}` objects; a directory contributes its `*.json` files in file name
order, and each file holds one fixture. A missing or empty fixture list is not
an error: the report is written with `"gate": "unverified"`.

The JSON report goes to stdout unless `-out` is given. Failures with
`-error-format json` are written as one JSON object with a stable code, and the
message names the side whose program was refused.

| exit | meaning |
|---|---|
| 0 | the report was written and the gate is not being enforced, or `-fail-on-mismatch` saw `verified` (`-h` included) |
| 1 | a program was refused, a document or fixture failed to decode, a candidate hash precondition did not match (`stale-preview`), or `-fail-on-mismatch` saw a gate other than `verified` |
| 2 | the arguments are wrong, or a file cannot be read or written |

## What verification does not prove

Verification passing on fixtures is verification on those fixtures, not an
equivalence proof. Report it that way: "verified on 12 fixtures", never
"equivalent". Two programs can agree on every fixture supplied and still
differ on an input no fixture covers — a literal a lookup table has no entry
for, an empty array, a member the fixtures never carried. The gate says what
the evidence covers; widening the evidence means adding fixtures, and a
difference the fixtures do catch is a defect in the change.

A witness fixture exported by `golttrace -witness-fixtures-out` is also only
sample evidence: it was traced to cover one target rule and does not prove the
programs agree on other inputs. `gaps` and `unmeasured` targets are not
written, and an `unmeasured` reason says the generator could not measure the
target, not that it is unreachable.

The same caution applies to the trace summaries: they describe the runs that
happened, not the runs that can happen. Do not read equal outputs as equal
execution paths, and do not use a trace summary as a merge gate in place of the
fixture comparison.

## Review bundles

`goltreview` embeds this comparison as the `reports.verification` slot for a
before/after review or as the verification evidence of an Optimize or Lift
proposal. The bundle repeats the gate and fixture count in
`coverage.verification` and ties the report to the `source`, `comparison` and
`fixtures` identities by their canonical hashes. `goltreview -validate-bundle`
recomputes the gate from the per-fixture results. See [review.md](review.md).
