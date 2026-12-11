# Performance

What a call costs, where the time goes, and what may change without changing an
answer. The numbers belong to the machine that produced them — a 13th Gen Intel
Core i7-13700 running windows/amd64 and Go 1.26 — so treat the shares as the
design input and the absolute values as one sample.

## The baseline

`go test -run '^$' -bench . -benchmem`, one `-benchtime=300ms` run each to begin
with. Every comparison below is worse than that: a median of three runs, taken by
alternating the two builds, because one run on this machine can be a third off
from the next. The transform table includes the `doc.Clone` every iteration
needs, because a call may rewrite the document it is handed.

The three `Decode` rows are what the reader cost before D1; the rest of the
tables still stand. The after is in D1's own section. `BenchmarkEncode`, which
measures the writer, was added for D3, and its before is in D3.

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
| 54 bytes | 4,120 | 11.4 MB/s | 96 |
| 4 KiB | 261,774 | 15.5 MB/s | 5,457 |
| 64 KiB | 4,891,506 | 13.4 MB/s | 87,804 |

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

### D1 · A scanner for the reader — landed, 4.9x to 6.9x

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
87,804 allocations gone with the reflection calls. The estimate was wide, and
the result lands above it: three runs of each build, alternating them.

| Decode | before | after | |
| --- | ---: | ---: | ---: |
| 54 bytes | 4,120 ns · 11.4 MB/s · 96 allocs | 838 ns · 56.1 MB/s · 24 allocs | 4.9x |
| 4 KiB | 261,774 ns · 15.5 MB/s · 5,457 allocs | 50,363 ns · 80.7 MB/s · 1,474 allocs | 5.2x |
| 64 KiB | 4,891,506 ns · 13.4 MB/s · 87,804 allocs | 708,262 ns · 92.5 MB/s · 23,600 allocs | 6.9x |

The allocations that are left are the document itself: one `*Object` and one
map per object, one `*Array` per array, one string per key and value, one
`json.Number` per number. Re-profiled, `mallocgc` was 31% of a 64 KiB read and
the scanner's own work 55%, so what was left to win was allocation — which is
the next item.

### D2 · Capacity hints — landed: 5% to 16% of a read, and fewer allocations everywhere

`Clone` knows `len(keys)` and `len(items)` before it copies anything, and the
scanner does not, but both paid for growth: `Object.Set` appended to `keys`
starting from zero, and `NewObject` allocated an empty map. `NewObjectSize(n)`
and `NewArraySize(n)` are now in `internal/doc`; `Clone` passes the exact size
and the scanner a conservative four. Nothing observable changed.

| Decode | D1 | D1 and D2 | |
| --- | ---: | ---: | ---: |
| 54 bytes | 838 ns · 24 allocs | 744 ns · 20 allocs | 1.13x |
| 4 KiB | 50,363 ns · 1,474 allocs | 43,492 ns · 1,230 allocs | 1.16x |
| 64 KiB | 708,262 ns · 23,600 allocs | 675,070 ns · 19,669 allocs | 1.05x |

`Clone` is in every transform benchmark, which pays the hint twice: once per
iteration inside the benchmark's copy of the input, and once for whatever
container the transform builds. Allocations per call therefore fell across the
table — `default` 32 to 31, `cardinality` 34 to 30, `remove` 34 to 28, `sort` 64
to 57, `shift` 80 to 75, `chainr` 99 to 92 — and time by 3% to 20% depending on
how much of the call the clone is. On this machine the allocation counts are the
part of that to trust.

### D3 · The writer — landed, 3.6x to 5.3x

`Object.MarshalJSON` and `Array.MarshalJSON` built a `bytes.Buffer` and called
`json.Marshal` for every key and every member, so a document allocated once per
key, once per scalar and once more per nested container. They now append into
one `[]byte` through `appendJSON`, with `appendString` for a string and the
literal copied straight out for a `json.Number`. Nothing outside the model is
written by hand: a float64 or an int still goes through `json.Marshal`, which is
where NaN and the two infinities are refused.

The plan said `strconv.AppendQuote` for keys and 5% to 10%. That would have been
both too small and wrong: a round trip is read-then-write, and writing a 64 KiB
document cost 4.4 ms against the reader's 4.9 ms, so the writer was half the
pipeline. `AppendQuote` was also the wrong function — it does not escape `<`,
`>`, `&`, U+2028 or U+2029 the way `json.Marshal` does, so a caller switching
between a `*Object` and a `map[string]any` would have seen the bytes change.
`appendString` copies encoding/json's spelling instead, down to `\ufffd` for a
byte that is not valid UTF-8, and `TestAppendStringMatchesJSONMarshal` plus
`FuzzAppendStringMatchesJSONMarshal` hold it there.

| Encode | before | after | |
| --- | ---: | ---: | ---: |
| 54 bytes | 1,683 ns · 537 B · 26 allocs | 403 ns · 128 B · 2 allocs | 4.2x |
| 4 KiB | 136,626 ns · 48,588 B · 1,392 allocs | 37,894 ns · 15,305 B · 11 allocs | 3.6x |
| 64 KiB | 4,413,724 ns · 793,444 B · 22,293 allocs | 837,922 ns · 350,672 B · 21 allocs | 5.3x |

The bytes that remain are the output buffer and the copy `json.Marshal` makes of
what a `Marshaler` returns, which is not golt's to remove. A round trip of the
64 KiB document went from 9.3 ms to 1.5 ms.

## What is not worth changing

- **A `sync.Pool` for documents or containers.** The concurrency contract says a
  compiled transform may serve documents concurrently, one document per call; a
  pool would hand the same container to two calls and make that false.
- **`map[string]any` instead of `Object` in the reader.** Member order is part of
  the contract (S5, S19), and a map does not keep it.
- **The transform's walk.** It is the operation. The only thing a benchmark gets
  from touching it is a regression to explain.
- **Interning the keys a document shares.** A read of 64 KiB now pays 19,669
  allocations, and most of them are one string per key and one `json.Number` per
  number. Interning would replace them with a lookup table and a lifetime the
  caller did not ask for; the reader is 97 MB/s and the walk is not the cost.

## How a change is verified

1. The corpus: 250 records for the operations, 1,762 for the numeric matrix,
   1,108 for `JoltUtils`, 34 for the reader — all green through `go test ./...`
   and `cmd/goltdiff`.
2. `FuzzDecodeAgreesWithEncodingJSON` for D1 — sixty seconds and 723,525
   executions on the machine that made these numbers, without a disagreement —
   and `FuzzAppendStringMatchesJSONMarshal` for D3, which compares the string
   each spelling stands for rather than its bytes, so that
   `GOEXPERIMENT=jsonv1` is a difference in the encoder rather than a failure
   here. The seeds of both run on every `go test`.
3. The benchmarks before and after, on one machine, in the same commit message,
   with the two builds alternating: a single run here can be a third off.
4. `go test -race ./...` on CI, because a change that removes allocations is also
   a change that can introduce sharing.

## Order

| Step | Change | Why in this order |
| --- | --- | --- |
| 1 | `FuzzDecodeAgreesWithEncodingJSON` | Done, and in the tree: the net exists before the fall |
| 2 | D1, the scanner | Done: 4.9x to 6.9x, and the reason the reader is no longer the problem |
| 3 | D2, capacity hints | Done: 5% to 16% of a read, and every transform allocates less |
| 4 | D3, the writer | Done: 3.6x to 5.3x, and a round trip of 64 KiB is now 1.5 ms rather than 9.3 ms |

D2 and D3 may go in one commit; D1 is large enough to deserve its own, with the
benchmark numbers in the message.
