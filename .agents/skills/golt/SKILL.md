---
name: golt
description: Writes and verifies JOLT JSON-to-JSON transformations with golt, including mapping tables, chainr specs, trace reports and coverage checks. Use when reshaping or converting JSON documents, authoring a mapping table or chainr spec, debugging transform output, or verifying that every input leaf and rule is covered.
---

# golt transformations

golt is a Go implementation of JOLT. It turns a declarative rule document into
a JSON-to-JSON transformation.

Start with a **mapping table**. Reach for a hand-written **chainr spec** only
when a table cannot express the transform.

Reference documents are under `docs/` in a golt checkout; outside one, read
them at <https://github.com/emmansun/golt/tree/main/docs> (also listed under
References).

## Mapping table first

A table is a JSON object with a non-empty `rules` array. Use it for renaming,
nested path copies, row-wise array transforms, function calls, defaults and
drops:

```json
{
  "rules": [
    {"from": "order.id", "to": "orderId"},
    {"from": "items[].sku", "to": "lines[].code"},
    {"to": "lines[].quantity", "fn": "toInteger", "from": "items[].qty"},
    {"to": "lines[].label", "fn": "concat", "args": [
      {"from": "items[].sku"}, {"value": "-"}, {"from": "items[].unit"}
    ]},
    {"to": "currency", "default": "USD"},
    {"from": "order.secret", "drop": true}
  ]
}
```

Rule kinds:

- `{"from": path, "to": path}` copies a value.
- `{"to": path, "fn": name, "from": path}` copies and converts in place.
- `{"to": path, "fn": name, "args": [arg, ...]}` computes from arguments;
  each argument is `{"from": path}` or a scalar `{"value": constant}`.
- `{"to": path, "default": scalar}` fills a missing or null member.
- `{"from": path, "drop": true}` claims input and writes nothing.
- `{"from": path, "to": path, "lookup": name, "unknown": policy}` maps the
  value through a shared table in the top-level `lookups` object; `unknown` is
  `keep`, `drop` or `default` (with a scalar `default`).
- `{"expand": name, "with": {param: value}}` inserts a named rule list from
  the top-level `templates` object at compile time. A template declares
  `params` and writes `{param}` placeholders in rule strings; every declared
  parameter must be supplied as a string and no other name is accepted.
  Templates cannot expand other templates.

A lookup table is defined under `lookups` with `entries` (scalar values) or
`reverseOf` (a forward table), and optional `normalize` steps `trim`, `lower`,
`upper`. A lookup source and target need the same `[]` count, the target must
end in a literal member, and missing or null sources are not looked up.

A table's optional `"mode"` picks how lookup rules compile. `"runtime"` (the
default) calls `_golt_lookup`, a modifier function `mapping` registers for the
process, so its compiled spec must run through golt and not another JOLT
implementation. `"stock"` expands each lookup at compile time into literal
shift rules: the spec is portable stock JOLT and calls no function, but entry
values and defaults must be strings, `normalize`, `|` in keys/values/defaults,
and an entry key `"*"` with `keep`/`default` are refused, and source values
should be scalars (containers are matched by shift, not treated as unknown).
Without dedupe the spec grows with every rule's entries; `"dedupe": true`
(stock mode only) shares one dictionary per group of scalar lookup rules with
the same table, `unknown` policy and default, keeping the output identical and
shrinking the spec. Array lookup rules and single-rule groups stay inline.

A table may carry optional top-level `title`, `description` and `intent` string
members for readers. They document what the table is for; compilation ignores
them, they never change output, the spec hash or diff equality, and they are
not configuration. Put them only at the top level of the table.

Paths are dot-separated literal keys. A segment may end in one or more `[]`
to walk or build an array. The first segment must be literal, and a key may
not be empty, contain whitespace, or contain any of
``. * @ $ & [ ] | # ? \ ' , ( ) "``.

Template expansion runs before the table is compiled and its rule numbers
count expanded rules, so every expanded rule shares the path, function,
lookup and conflict checks of a written rule.

`[]` on the target takes its index from a matching `[]` on the source. A
source `[]` with a target without `[]` gathers matches into one array.
Function arguments are aligned (same `[]` count), broadcast (source 0, target
more), or collect (source more, target 0). A target with `[]` needs at least
one aligned source argument.

Use a chainr spec when the transform needs `cardinality`, `sort`,
`modify-define-beta`, indexed or transpose shift paths, or multi-step logic
that the table shapes do not cover. A compiled table is a chainr spec of
`shift`, `modify-overwrite-beta`, `default` and `remove` steps, so it can be
inspected, exported or run. A table-generated spec is build output: edit the
table, not the spec. A runtime lookup rule calls `_golt_lookup`, a
modifier function `mapping` registers for the process, so a spec with runtime
lookup rules must run through golt and not another JOLT implementation; a stock
lookup rule expands into stock shift rules instead, sharing one dictionary per
group when `"dedupe": true`.

## Editing an existing table

When changing an existing transformation, keep the mapping table as the single
source of truth and follow the protocol in `docs/editing.md`:

1. Read before editing: `goltmap -table mapping.json -explain -text` lists the
   rules, lookups, templates and generated spec rules, and `-graph mermaid`
   (or `-graph json` / `-graph dot`) shows which rules read and write which
   paths, which lookups they use and which defaults fill which rules. These
   views are read-only. Keep a copy of the starting table, make the smallest
   intended change in the table only, and never hand-edit a table-generated
   spec. A hand-written spec is the source only when a table cannot express
   the transform, and should say why.
2. Compile it (`goltmap -table mapping.json`) and fix every `mapping:` error in
   the table before running inputs.
3. Compare at the rule level before fixtures:

   ```sh
   goltmap -before old.json -after mapping.json -text
   ```

   Confirm every reported rule, lookup and template change is intended:
   `changed` names differing fields (including `template` and `with`),
   `added`/`removed`/`moved` cover the rule list, lookup `renamed` is only
   asserted for a unique value (treat an added/removed pair as a rename
   candidate), `optionsChanged` covers `mode`/`dedupe`, and `generatedOnly`
   means the spec hash moved without any business change. After removing or
   renaming a lookup entry, check the rule's `unknown` policy and fixtures that
   used the old value. Replay fixtures through both tables with
   `-fixtures fixtures/` to see which outputs changed (`changed`), which
   touched a changed target but produced the same output (`candidate`) or
   neither (`unaffected`); matches are advisory, so review a candidate rather
   than editing it blindly. Then compare the behaviour of the two programs on
   the same fixtures:

   ```sh
   goltverify -before old.json -after mapping.json -fixtures fixtures/
   ```

   The report's `gate` is `verified`, `mismatch` or `unverified`. Passing is
   verified on those fixtures, not an equivalence proof: a pair that agrees on
   every fixture can still differ on an input no fixture covers. A `mismatch`
   lists differences in member order (`order`), number literals (`literal`),
   values, types, lengths and added or removed members; the trace summary is
   diagnostic only and does not show both programs ran the same path.
4. Run the same lint, trace and coverage loop as below for every affected
   fixture, update fixtures whose output changed on purpose, and report the
   business changes and any remaining coverage gaps. `goltmap -table
   mapping.json -fixtures fixtures/ -text` runs every fixture through the
   table and reports one result per fixture, exiting 1 when one fails. Where a
   rule or lookup entry has no fixture, `goltmap -table mapping.json -witness`
   with `-fixtures fixtures/` and `-text` proposes a verified input; a target
   no input can reach appears under `gaps` with the reason. Keep a witness
   only after checking its output is the intended one. For a hand-written
   chainr spec, `golttrace -spec spec.json -witness -fixtures fixtures/ -text`
   proposes inputs for uncovered rules, searching earlier steps
   deterministically within a chain-depth, candidate and search-state budget,
   and lists unsupported paths, missing earlier-step mappings, budget
   exhaustion and steps without rule attribution under `unmeasured` with a
   reason (not a claim that they are unreachable); every witness is traced
   through the compiled chain before it is reported.
   `-witness-fixtures-out <path>` saves only the reported witnesses as a new
   fixture file (`witness-001`, ...) that `goltverify -fixtures` accepts; it
   refuses an existing destination with `output-exists` and a destination
   inside the `-fixtures` directory with `usage` (a directory loader would read
   the exported array as one input document), writes no file and fails with
   `no-witnesses` when there is nothing to write, and is sample evidence, not
   an equivalence proof. Pass the confirmed report's `reportHash` as
   `-expect-report-hash <reportHash>` so a report that changed after
   confirmation fails with `stale-preview` (exit 1) and creates no fixture
   file; witness-mode `-out` must not resolve to `-spec`, `-fixtures` or
   `-witness-fixtures-out`, lie inside the `-fixtures` directory, or resolve to
   the same file as an entry of that directory.
   `golttrace -spec spec.json -input fixture.json -path '$.target' -text`
   shows which steps wrote, changed or failed to write one path in that run,
   which is not a complete lineage of the final value.

## Workflow

The commands below use the installed `goltmap`, `golttrace`, `goltlint` and
`goltverify` commands so this skill works outside a golt checkout. If they are not on PATH,
install them once: download a prebuilt archive
(`golt_<version>_<os>_<arch>.tar.gz`, or `.zip` on Windows, for Linux, macOS and
Windows on `amd64` and `arm64`) from
https://github.com/emmansun/golt/releases and put the binaries on PATH, or
with Go 1.26 or later run:

```sh
go install github.com/emmansun/golt/cmd/goltmap@latest
go install github.com/emmansun/golt/cmd/goltlint@latest
go install github.com/emmansun/golt/cmd/golttrace@latest
go install github.com/emmansun/golt/cmd/goltverify@latest
```

Inside a golt checkout without the commands installed, use
`go run ./cmd/goltmap` and the matching `go run ./cmd/...` form instead.

1. Read the input and the desired output. Name every source and target path
   before writing rules.
2. Write the table to a temporary JSON file, for example `table.json`.
3. Compile it without an input:

   ```sh
   goltmap -table table.json
   ```

   Fix every `mapping: rule N: ...` error before continuing. The compiler
   refuses target conflicts, source conflicts and malformed rules at compile
   time; do not work around a refusal by editing the generated spec unless
   the table genuinely cannot express the intent.
4. Lint the table, and the compiled spec when it is written to a file:

   ```sh
   goltlint -table table.json
   goltmap -table table.json -out spec.json
   goltlint -spec spec.json
   ```

   `goltlint` exits 1 on error findings and non-intentional duplicate
   subtrees. Findings for unknown operations or functions, undefined lookup
   tables and escaped JSON carry `suggestions` proposing a replacement value;
   lint never applies them on its own. When a finding has a suggestion, apply
   it on the original text instead of retyping the name:

   ```sh
   goltlint -table table.json -apply -out fixed.json
   ```

   `-apply` takes exactly one input, writes the `ApplyReport` JSON to stdout
   and the edited text to `-out`, and never writes the input file. Every
   suggestion ends under `applied` or `skipped` with a reason (`overlap`,
   `missing-target`, `stale`, `unsupported`); review anything skipped and exit
   1 (a skip or a remaining error finding). Comments, whitespace, number
   literals and unedited members are kept byte for byte. Fix remaining errors;
   review warnings such as `escaped-json` (a spec hidden in a string) and use
   `intentionalDuplicate` or `-intentional` for repeated subtrees that are
   deliberate. Lint is static, so it does not replace tracing.
5. Run it over a representative document:

   ```sh
   goltmap -table table.json -input input.json
   ```

6. Trace it and treat coverage as part of the answer:

   ```sh
   golttrace -table table.json -input input.json -strict
   ```

   The JSON report goes to stdout (or `-out`) and a summary to stderr. Read
   the coverage signals:

   - `unmatchedInput`: input leaves no rule claimed. Usually a missing rule,
     a misspelled path, or intentionally ignored input. A deduped stock chain
     starts with a gather shift that claims every top-level member, so expect
     `[]` there and read table coverage and unused rules for gaps instead.
   - `unused rules` (`matches == 0`): rules the input never exercised. Usually
     a dead rule or a fixture that does not cover the rule yet. Generated
     lookup rules for a compiled mapping table are reported under `tables`
     instead, so an unused entry is not listed here.
   - `unresolved`: a matched rule whose output path could not be resolved.
     Always a defect: it claimed input that never reached the output.
   - `coverage.tables` (mapping tables with lookups): per lookup table,
     `usedEntries` out of `totalEntries`, with `coveredEntries` and
     `uncoveredEntries`. An uncovered entry usually means a fixture value
     never exercised that branch. Stock mode reports entries too; a `*` or
     unknown value counts as a fallback, not an entry.

   `unmatchedInput: null` means the first step does not report rules (for
   example a chain starting with `default`); `[]` means it was measured and
   every leaf was claimed. Only `shift` and `modify-*` steps report rule
   coverage; `default`, `remove`, `cardinality` and `sort` still appear as
   steps with snapshots and changes. When one output value looks wrong, add
   `-path '$.target'` to the trace command (or pass `-text`) to see the
   events of that run that wrote, changed or failed to write that path or a
   parent or child of it. Attribution is rule-level for `shift` and
   `modify-*` steps; events of `default`, `remove` and other steps are step
   changes marked `attributed: false`. The report covers that run only and
   never claims a complete lineage of the final value. For a hand-written
   spec, `golttrace -spec spec.json -witness -fixtures fixtures/ -text`
   proposes inputs for uncovered rules, searching earlier steps
   deterministically within a chain-depth, candidate and search-state budget,
   and lists unsupported paths, missing earlier-step mappings, exhausted
   searches and steps without rule attribution as `unmeasured` with a reason,
   which is not a claim that they are unreachable. Save confirmed witnesses
   with `golttrace -spec spec.json -witness -witness-fixtures-out
   spec.witnesses.json -expect-report-hash <reportHash>`: only reported
   `witnesses` are written as a new fixture file (existing destinations are
   refused with `output-exists`, a path inside the `-fixtures` directory is
   refused with `usage`, empty sets fail with `no-witnesses` and write
   nothing). The report's `reportHash` is a canonical hash of `witnesses`,
   `gaps` and `unmeasured`; passing the confirmed hash makes a changed report
   fail with `stale-preview` (exit 1) and create no fixture file. The saved
   fixture is sample evidence selected explicitly with `goltverify -fixtures`.

7. When changing an existing program, compare the before and after behaviour
   on the fixtures before calling the change done:

   ```sh
   goltverify -before old.json -after mapping.json -fixtures fixtures/ -text
   ```

   Either side may be a mapping table or a chainr spec. Report the result as
   verified on those fixtures; never as equivalent. Use `-fail-on-mismatch`
   when a script should exit 1 for a gate other than `verified` after writing
   the report. For a hand-written chainr spec,
   `goltverify -optimize -spec spec.json -fixtures fixtures/ -out
   candidate.json` proposes conservative rewrites (empty identity steps,
   adjacent literal `remove`/`default` steps, repeated stock lookup dispatch)
   and reports the candidate with the same strict gate; review every pass
   result, adopt only a verified candidate, never adopt on byte savings alone,
   and note that adding lookup staging can add steps even when the spec gets
   smaller. `-out` writes nothing unless the verification gate is `verified`
   and refuses to name the input spec or a symlink or hard-link alias of it.
   When a report supplies canonical `beforeHash`, `afterHash` and `fixturesHash`,
   pass them with `-out` as the all-or-none group `-expect-before-hash`,
   `-expect-after-hash` and `-expect-fixtures-hash`; the flags are accepted
   only with exactly one of `-optimize` or `-lift` and `-out`, and any other
   combination is the `usage` error (exit 2, including JSON error mode). A
   mismatch returns `stale-preview` (exit 1, including JSON error mode) and
   writes no candidate, while formatting or comment-only edits that preserve
   the canonical documents do not stale it; on `stale-preview`, rerun the
   comparison, show the refreshed candidate and confirm again before writing.
   When a legacy hand-written chainr spec uses only the shapes a
   mapping table compiles to (a spec generated from a table is the canonical
   case), `goltverify -lift -spec spec.json -fixtures fixtures/ -out
   table.json` proposes the equivalent mapping table with the same strict
   gate. Lifting is a strict subset with no partial lift and no raw
   pass-through: a rejections list means the spec stays a chainr spec and
   `-out` writes nothing, and a lifted candidate is adopted only after it
   verifies on non-empty fixtures.
8. Iterate until the output is right and `-strict` exits 0 for the fixture.
   If a gap is intentional, record why in the test or comment rather than
   hiding it.

## Details worth knowing

- A mapping table must have at least one rule that maps input to output (a
  copy or a function with a source). Defaults and drops alone are refused.
- Defaults accept only a string, number or boolean, and their target may not
  contain `[]`. A default may share its leaf with a producing rule.
- A constant string in a function argument may not contain a single quote;
  a `null` constant becomes an empty argument.
- `fn` must be a known modifier function name (a stock function or one
  registered before compilation) and a valid identifier.
- Only paths named by rules reach the mapping output. Output member order and
  number literals are preserved by golt; do not re-encode JSON through a
  language runtime when checking a transform, compare text or use the
  playground.
- The generated spec's temporary member is `_golt_mapping`; a table that
  targets that name gets an extra `_` appended. Function source arguments
  are stashed there and removed by the final step. A deduped stock chain
  stages through `_golt_input`, `_golt_dict` and `_golt_codes` inside its
  gather and dictionary shifts; they never reach the output.
- A compiled table carries provenance: `chain.Provenance()` lists the
  lookup tables and which business rule and table entry produced each
  rule, and tracing reports it per rule as `origin`.
- `goltmap -hash` prints the canonical SHA-256 of the spec (the same hash
  `goltlint` uses to group duplicates), for a build step to store beside
  the generated spec. `goltmap -compose` and `mapping.Compose` assemble a
  mapping table and hand-written chainr fragments into one chain; when
  fragments reuse a lookup name it becomes `name#2`, `name#3`, and each
  keeps its own provenance. `goltmap -before old.json -after mapping.json`
  writes the rule-level diff as JSON, `-text` renders it for review and
  `-fail-on-diff` exits 1 on a difference after writing the report.
  `goltmap -table mapping.json -explain` writes the static rule, lookup,
  template and generated-spec view, and `-graph json`, `-graph mermaid` or
  `-graph dot` writes the rule relation graph. `goltmap -table mapping.json
  -fixtures fixtures/` runs every fixture through the table and exits 1 when
  one fails. With `-fixtures`, `-before` and `-after` replay fixtures through
  both tables, and `-witness` narrows its witness report to the gaps the
  fixtures left. `-error-format json` on `goltmap`, `golttrace` and
  `goltverify` writes failures as one JSON object with a stable code and
  location, and JSON reports carry `"schemaVersion": 1`. `goltverify -before
  old.json -after mapping.json -fixtures fixtures/` compares the outputs of a
  before and an after program strictly — object member order, array order and
  number literals significant, whitespace, comments and string escapes not —
  and reports a gate of `verified`, `mismatch` or `unverified`. Its report
  embeds the canonical output of each equal fixture and the trace summary of
  each side for diagnosis only; passing verifies on the supplied fixtures and
  is not an equivalence proof. `goltverify -optimize -spec spec.json
  -fixtures fixtures/` proposes conservative spec rewrites and pairs the
  proposal with that strict verification; `-out candidate.json` writes the
  candidate only when the gate is `verified`, without touching the input,
  `-fail-on-unverified` exits 1 unless the gate is `verified`, and `-text`
  prints the pass results with the verification summary. `goltverify -lift
  -spec spec.json -fixtures fixtures/` proposes a mapping table for a legacy
  chainr spec built from the shapes a mapping table compiles to (a
  table-generated spec is always recognized) and pairs the proposal with the
  same strict verification; a spec outside the strict subset reports its
  rejections, has no candidate and keeps the gate `unverified`, and `-out
  table.json` writes only a liftable candidate whose gate is `verified`,
  without touching the input. An existing independent output file may be
  replaced only after the hash checks pass, while input spec aliases stay
  refused. A lifted candidate is reported as verified on
  those fixtures, never as equivalent.

## References

In a golt checkout these files are under `docs/`; outside one, read the same
paths under <https://github.com/emmansun/golt/tree/main/docs>.

- Mapping table syntax and compiler refusals: `docs/mapping.md`
- Mapping table JSON Schema (editor completion and structural checks only; the
  compiler remains the authority): `schema/mapping-table.schema.json`, outside a
  checkout
  <https://raw.githubusercontent.com/emmansun/golt/main/schema/mapping-table.schema.json>
- Safe edit protocol and rule-level diff: `docs/editing.md`, `docs/mapping.md`
- Lint findings, suggestion kinds and applying suggestions: `docs/lint.md`
- Trace report schema, path observations, spec witnesses, coverage semantics and CLI: `docs/trace.md`
- Strict behaviour diff, gates, report schema and `goltverify`: `docs/verify.md`
- Conservative spec rewrite passes, report schema and `goltverify -optimize`:
  `docs/optimize.md`
- Strict lift of legacy chainr specs to mapping tables, support and rejection
  matrix, and `goltverify -lift`: `docs/lift.md`
- JOLT compatibility contract and supported operations: `docs/semantics.md`
- Repository status, stock functions and release notes: `docs/status.md`
- Quick manual check without a local build:
  <https://emmansun.github.io/golt/> (Mapping table mode has a Compiled spec
  and a Trace tab)
