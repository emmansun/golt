# Performance

What a call costs, where the time goes, and what may change without changing an
answer. The numbers belong to the machine that produced them — a 13th Gen Intel
Core i7-13700 running windows/amd64 and Go 1.26 — so treat the shares as the
design input and the absolute values as one sample.

## The baseline

`go test -run '^$' -bench . -benchmem`, one `-benchtime=300ms` run each. The
transform table includes the `doc.Clone` every iteration needs, because a call
may rewrite the document it is handed.

The three `Decode` rows are what the reader cost before D1; the rest of the
tables still stand. The after is in D1's own section.

| Transform | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `default` | 1,796 | 1,912 | 32 |
| `modify-define-beta` | 1,674 | 2,265 | 39 |
| `cardinality` | 2,041 | 1,960 | 34 |
| `modify-default-beta` | 2,568 | 2,685 | 47 |
| `sort` | 2,976 | 2,920 | 64 |
| `remove` | 4,740 | 2,871 | 34 |
| `modify-overwrite-beta` | 5,432 | 4,253 | 83 |
| `shift` | 7,286 | 5,095 | 80 |
| `chainr` | 7,795 | 6,774 | 99 |

| Compile (`Registry.New`) | ns/op |
| --- | ---: |
| `sort` | 14.6 |
| `default` | 1,660 |
| `remove` | 1,820 |
| `cardinality` | 1,931 |
| `modify-default-beta` | 2,860 |
| `modify-define-beta` | 2,824 |
| `shift` | 5,089 |
| `chainr` | 7,040 |
| `modify-overwrite-beta` | 8,830 |

| Decode | ns/op | throughput | allocs/op |
| --- | ---: | ---: | ---: |
| 54 bytes | 4,052 | 11.6 MB/s | 96 |
| 4 KiB | 285,004 | 14.3 MB/s | 5,457 |
| 64 KiB | 4,368,825 | 15.0 MB/s | 87,804 |

## Where the time goes

### The reader

A 64 KiB document takes 3.65 ms of CPU (17.9 MB/s) and 87,804 allocations.

| Position | Share of CPU |
| --- | ---: |
| `encoding/json.(*Decoder).Token` | 60.7% |
| `doc.decodeValue` in total | 69.2% |
| everything else in `doc.Decode` | under 3% |

`Token` is the whole problem, and for a reason worth writing down: for every
scalar it calls `Decode(&value)` internally, which is the reflection path. A
document of N scalars therefore pays N reflection calls, one per token, and
`decodeValue` asks for tokens one at a time.

Allocation says the same thing from the other end: `Object.Set` is 23% of bytes,
`NewObject` and `NewArray` 16%, `encoding/json`'s own string handling about 12%,
and `stripComments` 3% — because it copies the input even when there is no
comment in it.

### A transform

`shift`, 5.9 µs per call:

| Position | Share of CPU |
| --- | ---: |
| `shift`'s walk and match | 34% |
| `Traversr.Set` / `Object.Set` (writing the output) | 15% / 14% |
| `doc.Clone` (the benchmark's copy of the input) | 10% |

There is no anomaly here. The money buys exactly what the operation is for. A
transform is not where an optimisation should start, which is why nothing below
touches it except the capacity of the containers it builds.

## What is worth changing

### D1 · A scanner for the reader — landed, 4.1x to 5.2x

Replace the `Token` loop with a recursive-descent scanner over the bytes that
builds `*Object`, `*Array` and `json.Number` directly. Three consequences:

- Numbers are copied straight into a `json.Number`, which is what S1 already
  promises: the literal survives because nothing parses it.
- Comments can be skipped in the same pass, so the separate `stripComments` copy
  disappears (the semantics of S23 stay: a comment becomes a space, so
  `[1/*x*/2]` is still two tokens in one slot).
- Strings need their escapes decoded by hand. `strconv.Unquote` is not usable:
  it accepts `\x` and `\'`, which JSON does not.

The difficulty is not speed, it is agreeing with `encoding/json` on the edge of
the language: surrogate pairs, control characters inside strings, invalid UTF-8
(which `encoding/json` replaces with U+FFFD), and the exact set of refusals. That
is what `FuzzDecodeAgreesWithEncodingJSON` in `internal/doc` is for, and it exists
before this change rather than after it: it asserts that on input without
comments, `doc.Decode` accepts exactly what `encoding/json` accepts and returns
the same value.

Expected: 3.65 ms to well under a millisecond for 64 KiB, and most of the
87,804 allocations gone with the reflection calls. The estimate was deliberately
wide, and the result sits at its bottom. Same machine, same command:

| Decode | before | after | |
| --- | ---: | ---: | ---: |
| 54 bytes | 4,052 ns · 11.6 MB/s · 96 allocs | 977 ns · 48.1 MB/s · 24 allocs | 4.1x |
| 4 KiB | 285,004 ns · 14.3 MB/s · 5,457 allocs | 54,583 ns · 74.5 MB/s · 1,474 allocs | 5.2x |
| 64 KiB | 4,368,825 ns · 15.0 MB/s · 87,804 allocs | 1,018,693 ns · 64.3 MB/s · 23,600 allocs | 4.3x |

The allocations that are left are the document itself: one `*Object` and one
map per object, one `*Array` per array, one string per key and value, one
`json.Number` per number. Re-profiled, `mallocgc` is 31% of a 64 KiB read and
the scanner's own work is 55%, so what is left to win is allocation — which is
the next item.

### D2 · Capacity hints — 5% to 15% of the reader and of Clone, low risk

`Clone` knows `len(keys)` and `len(items)` before it copies anything, and
`decodeValue` does not, but both pay for growth: `Object.Set` appends to `keys`
starting from zero, and `NewObject` allocates an empty map. Add
`NewObjectSize(n)` and `NewArraySize(n)` to `internal/doc`, use the exact size in
`Clone` and a conservative one (four members, four elements) in the scanner.
Nothing observable changes; the allocation profile does.

### D3 · The writer — 5% to 10% of serialising, low risk

`Object.MarshalJSON` and `Array.MarshalJSON` use a `bytes.Buffer` and call
`json.Marshal` for every key. Appending to a `[]byte` and quoting keys with
`strconv.AppendQuote` removes both per-key allocations. The one behaviour to
keep is the refusal of NaN and the infinities, which `json.Marshal` reports as
`UnsupportedValueError`: floats still go through `json.Marshal`, everything else
does not.

## What is not worth changing

- **A `sync.Pool` for documents or containers.** The concurrency contract says a
  compiled transform may serve documents concurrently, one document per call; a
  pool would hand the same container to two calls and make that false.
- **`map[string]any` instead of `Object` in the reader.** Member order is part of
  the contract (S5, S19), and a map does not keep it.
- **The transform's walk.** It is the operation. The only thing a benchmark gets
  from touching it is a regression to explain.

## How a change is verified

1. The corpus: 250 records for the operations, 1,762 for the numeric matrix,
   1,108 for `JoltUtils`, 34 for the reader — all green through `go test ./...`
   and `cmd/goltdiff`.
2. `FuzzDecodeAgreesWithEncodingJSON` for D1 — sixty seconds and 723,525
   executions on the machine that made these numbers, without a disagreement;
   the seeds run on every `go test`.
3. The benchmarks before and after, on one machine, in the same commit message.
4. `go test -race ./...` on CI, because a change that removes allocations is also
   a change that can introduce sharing.

## Order

| Step | Change | Why in this order |
| --- | --- | --- |
| 1 | `FuzzDecodeAgreesWithEncodingJSON` | Done, and in the tree: the net exists before the fall |
| 2 | D1, the scanner | Done: 4.1x to 5.2x, and the reason the reader is no longer the problem |
| 3 | D2, capacity hints | Cheap, independent, measurable on its own, and now the largest single share of a read |
| 4 | D3, the writer | Independent of the reader; helps every caller that marshals a result |

D2 and D3 may go in one commit; D1 is large enough to deserve its own, with the
benchmark numbers in the message.
