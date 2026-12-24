# Tracing a chain

`Chainr.Trace` answers the questions a spec author asks while writing rules:
which rule wrote what, where did the document change, which parts of the input
no rule claimed, and which rules the input never exercised. It runs a chain the
way `Transform` does and returns a report instead of only the output.

The chain still runs the same stock operations — a trace observes them, it does
not change what they do — so the output of a traced run is always the output of
the same untraced one.

The [playground](https://emmansun.github.io/golt/) shows this report under its
**Trace** tab for every example, whether the rules are a chainr spec or a
mapping table.

Two companions answer narrower questions about the same traced run.
[Path observations](#path-observations) (`Trace.ObservePath`) list the events
that touched one document path or a parent or child of it; the report describes
this run only and is not a complete lineage of the final value.
[Spec witnesses](#spec-witnesses) (`SpecWitnesses` and `SpecWitnessesJSON`)
generate minimal inputs for the uncovered rules of a chainr spec, searching
earlier steps deterministically within a budget and tracing every candidate
before reporting it; a target the generator does not model, cannot reach within
its budget or cannot verify is listed as unmeasured or as a gap, never as
unreachable. `golttrace -witness-fixtures-out` can save the reported witnesses
as a new fixture file for `goltverify -fixtures`; `-expect-report-hash` binds a
confirmed witness report's `reportHash` to that write so a changed report is
refused instead of written.

## API

```go
report, err := chain.Trace(document, nil)
if err != nil {
	return err
}

fmt.Println(report.Output)                  // what Transform would return
fmt.Println(report.Coverage.UnusedRules())  // rules that matched nothing
fmt.Println(report.Coverage.Tables)         // lookup table entry coverage, for compiled mappings
```

The document passed in is left untouched: the trace runs on a copy, and every
snapshot in the report is its own copy, so a later step rewriting the working
document cannot rewrite an earlier snapshot and the caller may still read its
own input after the call.

A traced run is what tests and debugging are for, not a hot path: each step
clones its input and output and diffs the two to produce `Changes`, and a
traced call allocates a recorder. A compiled chain stays read only, so several
goroutines may trace different documents on one chain.

## Report

```json
{
  "schemaVersion": 1,
  "input": {
    "order": {"id": "A1", "secret": "hidden", "note": "keep?"},
    "items": [{"sku": "X", "qty": "2", "unit": "kg"}]
  },
  "output": {
    "orderId": "A1",
    "lines": [{"code": "X", "label": "X-kg", "quantity": 2}],
    "currency": "USD"
  },
  "steps": [
    {
      "index": 0,
      "operation": "shift",
      "input": {"...": "the document the step received"},
      "output": {"...": "what the step produced"},
      "changes": [
        {"path": "$.order", "kind": "removed", "before": {"id": "A1", "secret": "hidden", "note": "keep?"}, "after": null},
        {"path": "$.items", "kind": "removed", "before": [{"sku": "X", "qty": "2", "unit": "kg"}], "after": null},
        {"path": "$.orderId", "kind": "added", "before": null, "after": "A1"},
        {"path": "$.lines", "kind": "added", "before": null, "after": [{"code": "X", "label": "X", "quantity": "2"}]}
      ],
      "writes": [
        {"rule": "$.order.id", "from": "$.order.id", "to": "$.orderId"},
        {"rule": "$.items.*.sku", "from": "$.items[0].sku", "to": "$.lines[0].code"}
      ]
    }
  ],
  "coverage": {
    "unmatchedInput": ["$.order.note"],
    "rules": [
      {"step": 0, "operation": "shift", "rule": "$.order.id", "matches": 1, "writes": 1, "unresolved": 0},
      {"step": 0, "operation": "shift", "rule": "$.order.secret", "matches": 1, "writes": 0, "unresolved": 0}
    ]
  }
}
```

The example is a [`golttrace -table`](#command-line) run of the mapping table in
[mapping.md](mapping.md), abbreviated. The shift step also adds the temporary
`_golt_mapping` member that holds the function arguments, and a later remove
step deletes it. The report carries `"schemaVersion": 1`
(`golt.TraceSchemaVersion`) so a consumer can tell which report shape it is
reading.

| Type | Field | Meaning |
| --- | --- | --- |
| `Trace` | `input`, `output` | the document the chain was given, and the one it produced |
| | `steps` | one `StepTrace` per step, in order |
| | `coverage` | rule statistics and unclaimed input |
| `StepTrace` | `index`, `operation` | the 0-based position and the operation name the spec gave the step |
| | `input`, `output` | snapshots before and after the step |
| | `changes` | every place the step added, removed or changed a value |
| | `writes` | writes of the rules, only for steps that report rules (`omitempty`) |
| | `unresolved` | writes a matched rule attempted but could not place (`omitempty`) |
| `Change` | `path` | the document path changed |
| | `kind` | `added`, `removed` or `changed` |
| | `before`, `after` | the values on each side; `before` is null for an addition, `after` is null for a removal |
| `TraceWrite` | `rule` | the left hand side path of the rule that wrote |
| | `from` | the document path a shift rule read; absent for a modify rule |
| | `to` | the document path written |
| `UnresolvedWrite` | `rule`, `from` | the rule that matched and the document path it matched |
| `Coverage` | `unmatchedInput` | input leaves the first step claimed nothing for; `null` when the first step does not report rules |
| | `rules` | every rule of every traced step, in step order then spec order |
| | `tables` | lookup table entry coverage for a compiled mapping (`omitempty`) |
| `RuleCoverage` | `step`, `operation` | where the rule lives |
| | `rule` | the left hand side path of the rule in the spec |
| | `matches`, `writes`, `unresolved` | how often the rule claimed, wrote and failed to place |
| | `origin` | the business rule or lookup entry that produced the rule, when the chain carries provenance (`omitempty`) |

`Coverage.UnusedRules()` returns the entries of `Coverage.Rules` with
`matches == 0`, in the same order, except generated table rules (see
[Provenance and table coverage](#provenance-and-table-coverage)).
`json.Marshal` of a `*Trace` is what `golttrace` writes.

### Paths in a report

A document path starts at `$`. An object member that is a plain identifier
(letters, digits, `_` or `$`) is joined with a dot, any other key is quoted —
`$.order["line items"]`, so a key containing a dot cannot be read as two
levels. An array element is `[0]`, `[1]`, in document order.

A rule path is the left hand side of a spec key in canonical form, written
from `$`: `$.order.id`, `$.items.*.sku`. A modify key's mode prefix (`+`, `~`,
`_`) and its `?` suffix are spec syntax, not part of the path, so a rule is
named `$.lines.*.quantity` whether its key is `quantity` or `quantity?`. In a
mapping compiled from a table, a source path written `items[].sku` becomes the
shift rule `$.items.*.sku`; the same table rule may appear once as a shift
rule and again as a modify rule when the table both places and converts the
value.

### Changes

A step's `changes` lists the difference between its `input` and `output`
snapshots:

- An added subtree is reported once, at the member or element that was added;
  a removed subtree once, at the member or element removed. A changed value is
  followed down to the scalar that differs.
- Object members are walked in the `before` document's order, so removals come
  first; members only in `after` follow, in their own order, as additions.
  Arrays compare their common prefix element by element: additions past the
  end come before removals past the end.
- A container that changed type (for example an object replaced by null) is
  reported as `changed` at that path.
- Scalars compare by JSON value, and numbers by their literal text: the
  modification `"2"` to `2` is a `changed` at the leaf, and so would be `2` to
  `2.0` — the document model keeps the spelling of a number.

### Writes and unresolved writes

Only the `shift` and `modify-*` operations report rules. They walk a spec tree
against the document, so a rule can be named. `default`, `remove`,
`cardinality` and `sort` still appear as steps with snapshots and changes, but
contribute no `writes` and no `RuleCoverage` entries.

A `shift` write names the source path (`from`) and the output path (`to`); one
matched rule can write several places, because a single shift leaf may have
more than one output path — a compiled mapping does this whenever a value is
both placed and copied to a temporary member. A `modify-*` write has no `from`
— its source is an expression, not a path — and `to` is where it matched.

Write paths are concrete document paths. A shift rule that appends through `[]`
reports the index the element landed at (`$.codes[0]`, `$.codes[1]`), just as a
resolved `[&1]` reports the matched index as a number.

An **unresolved** write is a matched rule whose output path could not be
resolved, because a path reference such as `&5` named a level that was never
walked. The rule still counts as matched, the write is abandoned (so `writes`
does not count it and `unresolved` does), `StepTrace.Unresolved` names it, and
`changes` usually shows the abandoned path at the container that failed to be
written (for example the whole output turning null when the shift wrote
nothing). A rule with unresolved writes is worth fixing: it matched input the
document never received.

### Coverage

`Coverage.Rules` holds one `RuleCoverage` for every rule of every traced step,
whether or not it fired. `matches` counts the document levels the rule claimed;
`writes` counts the places it wrote. The two differ when a rule claims input
and writes nothing by design: a drop rule (a shift leaf whose right hand side
is `null`) claims its source and writes nothing, leaving `matches` 1 and
`writes` 0, and a modify rule that matched where its mode refused the write
leaves the document as it was. A modify target key ending in `?` whose key is
absent is not applied at all, so it reports no match.

`Coverage.UnmatchedInput` lists the leaf paths of the **first** step's input
that no rule claimed:

- A leaf is a scalar, an empty object or an empty array; non-empty containers
  are walked.
- A leaf counts as claimed when a path a rule matched is the leaf itself or an
  ancestor of it (a prefix followed by `.` or `[`), or the whole document `$`.
  A rule that matched `$.order` therefore covers everything under `$.order`.
- Only the first step walks the document the chain was given; later steps walk
  what the previous one produced, so their paths do not name input locations.
- The field is `nil` when the first step does not report rules (`default`,
  `remove`, `cardinality`, `sort` or a caller's own transform), and an empty
  slice when it does and every leaf was claimed. The distinction is why a
  `json` report writes `null` for "not measured" and `[]` for "measured, all
  claimed".

A compiled stock table with `"dedupe": true` starts with a generated gather
shift whose root `*` rule copies every top-level member, so its
`Coverage.UnmatchedInput` is normally `[]` even when a business path is missing;
the missing path shows up under `Coverage.Tables` and `UnusedRules()` instead.

`Coverage.UnusedRules()` complements it from the other side: a rule that
matched nothing is a rule the input never exercised, which on a fixture that is
supposed to cover a mapping means the mapping names a path the data no longer
has, or the table has a rule left over. `golttrace -strict` fails on either
gap.

### Provenance and table coverage

A chain compiled from a mapping table carries provenance, available as
`chain.Provenance()`; a chain compiled from a hand written spec has none. For
every generated spec rule a trace can report, the provenance names the business
rules of the mapping table that produced it (`businessRules`, 0-based positions
after template expansion), the lookup tables it reads or belongs to (`tables`),
the specific lookup entries it stands for (`tableEntries`), and its kind:

| Kind | Meaning |
| --- | --- |
| `rule` | an ordinary business rule of the table |
| `table-entry` | a generated rule for one entry of a lookup table whose expansion named the entry |
| `table-fallback` | a generated rule for values that match no entry (`keep` or `default`) |
| `generated` | a compiler helper that creates or removes intermediate paths |

`RuleCoverage.Origin` carries that origin for each rule of the trace; it is
`null` for a hand written spec. `Coverage.Tables` reports one `TableCoverage`
per lookup table the chain's mapping defined and used, in table order:

```json
"tables": [
  {
    "name": "country",
    "mode": "runtime",
    "businessRules": [0],
    "totalEntries": 3,
    "usedEntries": 1,
    "coveredEntries": ["France"],
    "uncoveredEntries": ["United States", "Hong Kong, China"]
  }
]
```

| `TableCoverage` field | Meaning |
| --- | --- |
| `name` | the lookup table's name |
| `mode` | `runtime` or `stock`: how lookup rules reading the table were compiled |
| `businessRules` | the table's mapping rules that read it, in rule order |
| `totalEntries` | the number of entries the table defines |
| `usedEntries` | how many entries the run used |
| `coveredEntries` | the used entries, in table order |
| `uncoveredEntries` | the entries the run never used, in table order |

A runtime lookup marks an entry used when a `_golt_lookup` call matched it; a
stock lookup marks an entry used when the generated shift rule for that entry
claimed input. Fallback rules are not entries, so they never appear in these
lists, and a value matching no entry leaves `usedEntries` unchanged.

With stock dedupe (`"dedupe": true`), the gather and scatter rules and the
dictionary root copy have kind `generated`; each dictionary entry rule is
`table-entry` and each fallback rule is `table-fallback`, both carrying every
business rule of their group in `businessRules`, so one matched entry or
fallback covers the group's rules. The business rules keep their origins in the
main shift under the `$._golt_input` prefix; the gather shift is step 0, the
dictionary shift step 1 and the main shift step 2.

`Coverage.UnusedRules()` skips rules whose origin kind is `table-entry`,
`table-fallback` or `generated`: generated dictionary rules are reported through
`Coverage.Tables` instead of as unused business rules, because a dictionary
with hundreds of entries would hide a table rule the input missed. A `rule`
kind rule that matched nothing is still listed, and `golttrace -strict` fails
on those as before.

### Path observations

`Trace.ObservePath` takes a document path and returns the events of the traced
run that wrote, changed or failed to write that path, a parent of it or a child
of it, in step order:

```go
report, err := chain.Trace(document, nil)
if err != nil {
	return err
}
observed := report.ObservePath("$.lines[0].code")
fmt.Println(observed.Text())
```

The report encodes as `"schemaVersion": 1` (`golt.PathSchemaVersion`):

```json
{
  "schemaVersion": 1,
  "path": "$.orderId",
  "events": [
    {
      "step": 0,
      "operation": "shift",
      "kind": "rule-write",
      "rule": "$.order.id",
      "from": "$.order.id",
      "to": "$.orderId",
      "relation": "exact",
      "change": {"path": "$.orderId", "kind": "added", "before": null, "after": "A1"},
      "attributed": true
    }
  ]
}
```

| `PathReport` / `PathEvent` field | Meaning |
| --- | --- |
| `path` | the document path the report observed |
| `events` | the matching events in step order; never `null`, an untouched path encodes `[]` |
| `step`, `operation` | which step the event belongs to |
| `kind` | `rule-write`, `unresolved-write` or `step-change` |
| `rule` | the left hand side path of the rule, for `rule-write` and `unresolved-write` |
| `from` | the document path a shift rule read, or the path an unresolved write matched; absent for a modify rule |
| `to` | the document path written, for `rule-write` |
| `relation` | how the observed path relates to the path that matched: `exact`, `ancestor` (the event path is a strict ancestor, so a subtree holding the observed path was added, removed or replaced) or `descendant` (the event path is below the observed path) |
| `change` | the step change at the matched path, or the nearest ancestor change when a whole subtree was added, removed or replaced; absent for `unresolved-write` |
| `attributed` | `true` for events of shift and modify-* rules; `false` for a `step-change`, because default, remove, cardinality and sort report no rules |

How events are chosen:

- A `shift` or `modify-*` step only yields rule events. A write whose target or
  read path is the observed path or a parent or child of it becomes a
  `rule-write`; the closest relation wins (an exact match beats an ancestor,
  which beats a descendant), and the change attached is the one at the matched
  path. A match through the read side is how observing an input member that a
  shift rule consumed reports that consumption.
- A matched rule whose output path could not be resolved becomes an
  `unresolved-write`, matched on its `from` path or, failing that, its rule
  path. It carries no change.
- The other operations (`default`, `remove`, `cardinality`, `sort`) yield
  `step-change` events from their `changes`, with `attributed` false.
- Relation and prefix checks respect path-segment boundaries: `$.a` never
  matches `$.ab`.

The report describes **this traced run only**. It is not a complete lineage of
the value at the observed path: a later step may rewrite, remove or rebuild the
path, and a `rule-write` names only the rule that wrote at the matched path, not
the rules behind the value it carried. A path the run never touched yields an
empty `events` list — that says nothing about other inputs. `golttrace -path`
prints the same report and `-text` prints it one step per line:

```
path: $.orderId
events: 1
  step 0 shift
    rule-write $.order.id: $.order.id -> $.orderId (exact, added)
```

### Spec witnesses

`SpecWitnesses` compiles a chainr spec, traces the supplied fixtures and
generates a minimal input for every rule no fixture covered:

```go
report, err := golt.SpecWitnesses(spec, []golt.Fixture{{"order", document}})
if err != nil {
	return err
}
report, err = golt.SpecWitnessesJSON(rawSpec, fixtures)
```

`golt.Fixture` is `{Name, Input}` and is the root package's own type;
`mapping.Fixture` and `mapping.Witnesses` are unchanged. Fixtures are traced in
name order. A fixture name that is empty or duplicated, and a fixture whose
trace fails, are refused with a `*golt.FixtureError` whose message starts with
`invalid-fixture:`; `SpecWitnessesJSON` returns a decoding error for malformed
JSON and the compilation error for an invalid spec.

The report encodes as `"schemaVersion": 1` (`golt.SpecWitnessSchemaVersion`):

| `SpecWitnessReport` / entry field | Meaning |
| --- | --- |
| `reportHash` | 64 lowercase hex characters: the canonical SHA-256 of `schemaVersion`, `witnesses`, `gaps` and `unmeasured` in reported order, without `reportHash` itself |
| `witnesses` | one traced minimal input per uncovered rule the generator supports; always a list, possibly empty |
| `gaps` | uncovered rules whose generated candidate did not verify (`omitempty`) |
| `unmeasured` | targets the generator does not model or could not reach within its search budget (`omitempty`) |
| `SpecWitness`: `step`, `operation`, `rule`, `input` | the rule the witness covers and the input that was traced to confirm it |
| `SpecWitnessGap`: `step`, `operation`, `rule`, `code`, `reason` | `code` is `trace-failed` when tracing the candidate failed, or `not-covered` when it traced cleanly but the target rule did not match |
| `UnmeasuredTarget`: `step`, `operation`, `rule`, `reason` | `rule` is absent for a step that reports no rules; `reason` is `unsupported-path`, `requires-earlier-steps`, `budget-exhausted` or `no-rule-attribution` |

`reportHash` identifies the report content deterministically: the same
`witnesses`, `gaps` and `unmeasured` in the same order give the same hash,
while a changed witness, gap, unmeasured target or `schemaVersion` gives a
different one. Fixture names do not affect it. Pass the hash of the confirmed
report as `-expect-report-hash` when saving witnesses so the CLI can refuse a
write when the report changed after confirmation.

What is measured, and what is not:

- A first-step rule runs on the input the chain was given. For an uncovered
  rule of a later step, the earlier steps are exercised through a deterministic
  backward search: shift rules are inverted by their literal output paths
  (including a prefix of the required target path), while modify rules and
  steps without rule attribution are passed through as guesses. Every candidate
  is still traced end to end, so a guess only becomes a witness when the target
  rule is covered. A later rule that no supported earlier-step mapping could
  reach is listed with reason `requires-earlier-steps`, because it runs on the
  previous step's output rather than on the input; fixtures that cover it
  remove it from the report.
- The search stops after at most 8 earlier steps, 32 candidate inputs or 256
  distinct intermediate search states for one target, visiting rules in spec
  order. An intermediate state is one earlier step together with the path it
  must supply; revisiting the same state is a no-op, so branching earlier steps
  that converge on the same required input do not multiply the work. Hitting
  any budget leaves the target under `unmeasured` with reason
  `budget-exhausted`; it is not evidence that the target is unreachable.
- Only a rule whose left hand side is made of literal keys, escaped literal keys
  and `[]` segments gets a candidate input. A star, a constant `#(...)`, a path
  reference, an explicit index, a transpose or an alternation puts the rule and
  its subtree under `unmeasured` with reason `unsupported-path`. An earlier
  step whose path to a later rule is unsupported leaves the later rule under
  `unmeasured` with reason `unsupported-path` as well.
- Every candidate is built as the smallest document that has the rule's path
  (`"x"` at the leaf, one element per `[]` segment) and then traced through the
  compiled chain. A trace failure is a gap with `trace-failed`; a trace that
  does not make the target rule match is a gap with `not-covered`. An `[]`
  segment is a supported candidate but `[]` does not match an array index on a
  shift left hand side, so such a rule lands in `gaps` rather than `witnesses`.
- Steps whose operation reports no rules (`default`, `remove`, `cardinality`,
  `sort`) appear once per step with reason `no-rule-attribution`. It says the
  tool cannot measure them; it is not a statement that their targets are
  unreachable.

A witness is confirmed against the compiled chain before it is reported, but
only for the rule it names and only in that traced run. An `unmeasured` or
`gaps` entry is not evidence that a target is unreachable, and a report with an
empty `witnesses` list only says the fixtures covered every rule this version
can measure.

```json
{
  "schemaVersion": 1,
  "reportHash": "0e4a73a20cb573a761509b1e74c303f2d5097e53c29d9dd0cc67fe9fd52f24a3",
  "witnesses": [
    {"step": 0, "operation": "shift", "rule": "$.order.id", "input": {"order": {"id": "x"}}}
  ],
  "unmeasured": [
    {"step": 0, "operation": "shift", "rule": "$.items.*.sku", "reason": "unsupported-path"},
    {"step": 1, "operation": "default", "reason": "no-rule-attribution"}
  ]
}
```

The same report with `golttrace -spec chainr.json -witness -text`:

```
witnesses: 1
  step 0 shift $.order.id: {"order":{"id":"x"}}
unmeasured: 2
  step 0 shift $.items.*.sku: unsupported-path
  step 1 default: no-rule-attribution
```

## Command line

`cmd/golttrace` runs a spec or a mapping table over one document:

```sh
go run ./cmd/golttrace -spec chainr.json -input in.json          # trace a spec
go run ./cmd/golttrace -table mapping.json -input in.json        # compile a table first
go run ./cmd/golttrace -spec chainr.json -input in.json -out report.json
go run ./cmd/golttrace -spec chainr.json -input in.json -strict
go run ./cmd/golttrace -table mapping.json -input in.json -error-format json
go run ./cmd/golttrace -spec chainr.json -input in.json -path $.orderId
go run ./cmd/golttrace -spec chainr.json -input in.json -path $.orderId -text
go run ./cmd/golttrace -spec chainr.json -witness -fixtures fixtures/
go run ./cmd/golttrace -spec chainr.json -witness -text
go run ./cmd/golttrace -spec chainr.json -witness -witness-fixtures-out chainr.witnesses.json -expect-report-hash <reportHash>
go run ./cmd/golttrace -spec chainr.json -witness -out witness-report.json -witness-fixtures-out chainr.witnesses.json
```

| flag | meaning |
| --- | --- |
| `-spec` | a chainr spec to trace |
| `-table` | a mapping table to compile and trace; give exactly one of `-spec` and `-table` |
| `-input` | the document to transform (required unless `-witness` is given) |
| `-out` | write the report to this file instead of stdout; with `-witness` it must not resolve to the same target as `-spec`, `-fixtures` or `-witness-fixtures-out`, lie inside a `-fixtures` directory, or resolve to the same file as an entry of that directory (`usage`, exit 2) |
| `-strict` | exit 1 when the trace has unmatched input or unused rules |
| `-path` | report the events that touched one document path instead of the trace report |
| `-witness` | with `-spec`, report minimal inputs for uncovered rules, searching earlier steps within a deterministic budget; refuses `-table`, `-path`, `-input` and `-strict` |
| `-fixtures` | fixture file or directory of fixture documents for `-witness`; requires `-witness` |
| `-witness-fixtures-out` | write the reported `witnesses` as a new fixture file (`-witness -spec` only); refuses an existing destination or a destination inside the `-fixtures` directory, writes no `gaps`, creates no file when there are no witnesses, and must not resolve to the same target as `-out` |
| `-expect-report-hash` | with `-witness-fixtures-out`, require the generated witness report's `reportHash` to equal this value before creating the fixture file; requires `-witness-fixtures-out` and a non-empty value, and a mismatch fails with `stale-preview` (exit 1) and creates no file |
| `-text` | write the report as text instead of JSON; requires `-path` or `-witness` |
| `-error-format` | write failures to stderr as `text` (the default) or as one JSON object with a stable code and location; see [mapping.md](mapping.md#structured-errors) |
| `-version` | print the command version and exit |

The JSON report goes to stdout, or to `-out`. A human summary always goes to
stderr, so the report can be piped somewhere without it in the way:

```
steps: 4, writes: 8, unresolved: 0
unmatched input (1):
  $.order.note
unused rules: none
```

`unmatched input` reads `none` when the first step reported rules and every
leaf was claimed, `not reported (the first step does not report rules)` when
`unmatchedInput` is null, and otherwise lists the paths. `unused rules` reads
`none` or lists `step <n> <operation> <rule>` per unused rule. A compiled
mapping table with lookup tables adds a `tables` section after the
unused rules:

```
tables:
  country (runtime): 1/3 entries used
```

A hand written spec prints no `tables` section.

With `-path` the report written to stdout or `-out` is the `PathReport` of that
path, and the trace summary on stderr is followed by one line:

```
path: $.orderId, events: 1
```

With `-witness` no document is traced as the report subject: the fixtures name
covered rules, every uncovered candidate is traced internally, and the witness
report is written to stdout or `-out`. The stderr summary is one line:

```
witnesses: 1, gaps: 0, unmeasured: 2
```

With `-witness-fixtures-out` the reported `witnesses` are also written to that
path as a JSON fixture array of `{"name", "input"}` objects, which
`goltverify -fixtures` accepts directly. Only `witnesses` are written; `gaps`
and `unmeasured` targets never become fixtures. Each exported fixture gets a
deterministic, non-empty, unique name in stable target order: `witness-001`,
`witness-002`, and so on. The option requires `-witness -spec` and refuses
`-input`, `-path`, `-strict`, `-table`, and `-expect-report-hash` without
`-witness-fixtures-out` or with an empty value, with `usage` (exit 2). The
fixture destination and the `-out` report destination must be distinct; an
`-out` that resolves to the same target as `-witness-fixtures-out`, `-spec` or
`-fixtures`, including through a symlink or hard link, is refused with `usage`
(exit 2) before anything is read or written. An `-out` outside a directory given
to `-fixtures` that resolves to the same file as an entry of that directory,
through a hard link or a symlink inside the directory, is refused with `usage`
(exit 2) as well. A destination inside a directory
given to `-fixtures` is refused with `usage`
(exit 2) too: the directory loader reads every `*.json` file as one input
document, so the exported fixture array would later be read as a single
document. Save the file outside the fixtures directory and select it explicitly
with `goltverify -fixtures <path>`, or merge it into a fixture source yourself.
An existing file, directory, symlink or hard link at the destination is refused
with `output-exists` (exit 2), and the file is created exclusively to avoid
races. With `-expect-report-hash <reportHash>`, the CLI computes the
`reportHash` of the report it just generated and compares it before creating
the fixture file. A mismatch fails with `stale-preview` (exit 1), writes no
fixture file, and still writes the current witness report to stdout or `-out`
so the caller can review the changed report and confirm it again. The stale
check runs before the empty-witness check, so a stale confirmation is reported
as `stale-preview` even when the current report has no witnesses. If the report
has no `witnesses` (every candidate is a gap, or there are
no uncovered rules), no file is created; the witness report is still written to
stdout or `-out`, and the command fails with `no-witnesses` (exit 1). All of
these failures use the requested `-error-format` (text or JSON). Saving witnesses
only adds fixtures; it does not change the source spec or any existing fixture.
A witness fixture is sample evidence for the rules it covers, not an
equivalence proof of the two programs it is used to verify.

With `-error-format json` a failure is written to stderr as one compact JSON
object instead of the text line, with the same exit status; the codes, location
fields and fallback codes are listed in
[mapping.md](mapping.md#structured-errors). A flag parse error in text mode
keeps the standard flag error and usage output (exit 2).

| exit | meaning |
|---|---|
| 0 | the run completed (`-h` and `-version` included); with `-strict`, also no coverage gaps |
| 1 | the spec or table was rejected, the input or a fixture source could not be decoded, a fixture name is invalid or a fixture failed to trace, the transform failed, `-strict` found unmatched input or unused rules, `-witness-fixtures-out` found no witnesses to write, or `-expect-report-hash` did not match the generated witness report (`stale-preview`) |
| 2 | the arguments are wrong, `-out` or `-witness-fixtures-out` resolves to a protected target, inside the `-fixtures` directory or the same file as a `-fixtures` directory entry, `-witness-fixtures-out` names an existing destination, or a file could not be read or written |

With `-strict` the report is still written before the command exits 1, so a CI
step can keep the report and fail on it at the same time.

## Review bundles

`goltreview` embeds a trace report when `-input` is supplied and records its
one-run scope and coverage caveats (`unmatchedInput`, `unmatchedPaths`,
`unusedRules`, `unresolvedRules` and lookup table gaps) in the bundle's
`coverage.trace`. A bundle without `-input` records the trace slot as `notRun`
with a reason. See [review.md](review.md).
