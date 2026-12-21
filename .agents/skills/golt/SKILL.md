---
name: golt
description: Writes and verifies JOLT JSON-to-JSON transformations with golt, including mapping tables, chainr specs, trace reports and coverage checks. Use when reshaping or converting JSON documents, authoring a mapping table or chainr spec, debugging transform output, or verifying that every input leaf and rule is covered.
---

# golt transformations

golt is a Go implementation of JOLT. It turns a declarative rule document into
a JSON-to-JSON transformation.

Start with a **mapping table**. Reach for a hand-written **chainr spec** only
when a table cannot express the transform.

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

Paths are dot-separated literal keys. A segment may end in one or more `[]`
to walk or build an array. The first segment must be literal, and a key may
not be empty, contain whitespace, or contain any of
``. * @ $ & [ ] | # ? \ ' , ( ) "``.

`[]` on the target takes its index from a matching `[]` on the source. A
source `[]` with a target without `[]` gathers matches into one array.
Function arguments are aligned (same `[]` count), broadcast (source 0, target
more), or collect (source more, target 0). A target with `[]` needs at least
one aligned source argument.

Use a chainr spec when the transform needs `cardinality`, `sort`,
`modify-define-beta`, indexed or transpose shift paths, or multi-step logic
that the table shapes do not cover. A compiled table is an ordinary chainr
spec of `shift`, `modify-overwrite-beta`, `default` and `remove` steps, so it
can be inspected, exported and edited.

## Workflow

The commands below assume the golt repository. With the commands installed,
use `goltmap` and `golttrace` directly instead of `go run ./cmd/...`.

1. Read the input and the desired output. Name every source and target path
   before writing rules.
2. Write the table to a temporary JSON file, for example `table.json`.
3. Compile it without an input:

   ```sh
   go run ./cmd/goltmap -table table.json
   ```

   Fix every `mapping: rule N: ...` error before continuing. The compiler
   refuses target conflicts, source conflicts and malformed rules at compile
   time; do not work around a refusal by editing the generated spec unless
   the table genuinely cannot express the intent.
4. Run it over a representative document:

   ```sh
   go run ./cmd/goltmap -table table.json -input input.json
   ```

5. Trace it and treat coverage as part of the answer:

   ```sh
   go run ./cmd/golttrace -table table.json -input input.json -strict
   ```

   The JSON report goes to stdout (or `-out`) and a summary to stderr. Read
   the three coverage signals:

   - `unmatchedInput`: input leaves no rule claimed. Usually a missing rule,
     a misspelled path, or intentionally ignored input.
   - `unused rules` (`matches == 0`): rules the input never exercised. Usually
     a dead rule or a fixture that does not cover the rule yet.
   - `unresolved`: a matched rule whose output path could not be resolved.
     Always a defect: it claimed input that never reached the output.

   `unmatchedInput: null` means the first step does not report rules (for
   example a chain starting with `default`); `[]` means it was measured and
   every leaf was claimed. Only `shift` and `modify-*` steps report rule
   coverage; `default`, `remove`, `cardinality` and `sort` still appear as
   steps with snapshots and changes.

6. Iterate until the output is right and `-strict` exits 0 for the fixture.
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
  are stashed there and removed by the final step.

## References

- Mapping table syntax and compiler refusals: `docs/mapping.md`
- Trace report schema, coverage semantics and CLI: `docs/trace.md`
- JOLT compatibility contract and supported operations: `docs/semantics.md`
- Repository status, stock functions and release notes: `docs/status.md`
- Quick manual check without a local build:
  <https://emmansun.github.io/golt/> (Mapping table mode has a Compiled spec
  and a Trace tab)
