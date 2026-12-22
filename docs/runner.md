# Differential runner

`cmd/goltdiff` answers one question: where does golt disagree with the reference
implementation? It reads `testdata/golden.jsonl`, runs each record through golt,
compares the two documents, and writes the result as JSON.

The corpus is committed, so this needs no JVM. See
[tools/goldengen](../tools/goldengen/README.md) for how it is produced.

Release archives ship `goltdiff` with `testdata/golden.jsonl` beside it, so
`./goltdiff` runs from the extracted directory without a Go toolchain; the
other commands in the archive do not need the corpus.

## Usage

```sh
go run ./cmd/goltdiff                    # report on stdout, summary on stderr
go run ./cmd/goltdiff -out report.json   # report to a file
go run ./cmd/goltdiff -v                 # list every record that did not pass
go run ./cmd/goltdiff -v -maxdiffs 5     # keep a very different record readable
go run ./cmd/goltdiff -version           # print the version and exit
```

The JSON report goes to stdout, or to `-out`. The human summary always goes to
stderr, so the report can be piped somewhere without it in the way.

| exit | meaning |
|---|---|
| 0 | nothing mismatched (`-h` and `-version` included) |
| 1 | at least one record mismatched |
| 2 | the arguments are wrong (including an unexpected positional argument), the corpus could not be read, or the report could not be written |

An **unimplemented** record does not fail the run. Not having built an operation
yet is not the same as getting it wrong; the count is reported instead, so the
coverage figure stays visible rather than being mistaken for a pass rate. A
record marked `reflection` is the one exception: its operation name is a Java
class, which the reference loads by reflection and golt cannot, so the unknown
name is the answer rather than a gap, and a refusal counts as a pass.

## Report

```json
{
  "golden": "testdata/golden.jsonl",
  "totals": { "records": 250, "pass": 250, "mismatch": 0, "unimplemented": 0 },
  "byOp": { "shift": { "records": 79, "pass": 79, "mismatch": 0, "unimplemented": 0 } },
  "results": [
    { "id": "shiftr/identity", "op": "shift", "status": "pass" }
  ]
}
```

This is the run as it stands. While only `shift` existed it read `records: 183, pass: 63,
unimplemented: 120`, which is what the third count is for: the corpus is written before the port
is, so "not built yet" has to be told apart from "wrong".

`results` holds one entry per record, in corpus order.

| field | meaning |
|---|---|
| `status` | `pass`, `mismatch` or `unimplemented` |
| `mismatch` | why: `output`, `unexpected-error`, `missing-error`, `wrong-phase` |
| `diffs` | where the documents differ, at most 20 unless `-maxdiffs` changes it |
| `diffsTruncated` | more differences existed than were recorded |
| `error` | what golt did: `{phase, message}`, phase is `spec` or `transform` |
| `wantError` | what the reference did, when the record expected a failure |

The four mismatch kinds exist because a runner that only says "failed" cannot be
triaged:

- `output` — both produced a document, and they differ. `diffs` says where.
- `unexpected-error` — the reference produced a document, golt returned an error.
- `missing-error` — the reference rejected the spec, golt accepted it.
- `wrong-phase` — both rejected, at different points. A spec the reference
  refuses to compile must not be accepted and then fail during a transform: the
  caller who wrote it needs to hear about it when the chain is built. The one exception is
  directional: where a record carries `referenceCrashed`, the reference did not refuse the spec
  at all — it died inside the transform — so golt refusing it while the chain is built is the
  same verdict one step earlier, and passes. See S20 in [semantics.md](semantics.md) and
  [`referenceCrashed`](../tools/goldengen/README.md#referencecrashed) in the record format.

## Comparison rules

These are the rules the differential test enforces, and they are the reason the
runner exists rather than a simple `reflect.DeepEqual`:

- **Object member order is ignored.** The reference does not guarantee it, so
  neither does the comparison. Arrays are different: their order and length are
  significant, and a length difference is reported once at the array instead of
  element by element.
- **Numbers compare by exact value, not by the Go type carrying them.**
  `json.Number("2")`, `int(2)` and `int64(2)` are the same number. Spelling does
  not matter either: `1.5E58` equals `1.5e58`.
- **Numbers must agree on being integral or floating point.** `2` and `2.0` are
  equal in value but not interchangeable: the reference writes an Integer as `2`
  and a Double as `2.0`. A port that loses the distinction has lost part of the
  contract, so the comparison flags it as a `number` difference even though the
  values match.
- **Nothing is rounded on the way in.** Documents are decoded with
  `json.Number`, so the 40-digit decimal expansion the reference produces for a
  `BigDecimal` survives to the comparison. A `float64` cannot hold it, and the
  corpus records one such value precisely so that a port cannot pretend
  otherwise.
- **A null is not an empty object.**

A number difference names the side of the integral/floating line each value fell
on — `2 (integer)` against `2 (floating point)` — because the value alone does
not explain why the comparison failed.

## Using it while porting

Register an operation in `golt.StandardRegistry` and its records stop being
unimplemented. The report is the working list: `-v` shows each failing record
with the paths that differ, and the exit status makes it usable as a CI gate as
soon as something is registered.
