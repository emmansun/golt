# Portable review evidence bundles

A review of a transformation produces several independent reports: lint,
trace, verification, and for a chainr spec an Optimize or Lift proposal with
its verification. Sharing a review result means sharing all of that evidence
together with the limitations needed to read it honestly — which reports ran,
which did not and why, which fixtures backed a gate, and what a one-run trace
did not measure.

The `review` package builds and validates one deterministic JSON document for
that evidence, and `cmd/goltreview` is its command line. The bundle is a
**full review evidence bundle**, not a verification-only bundle: every report
slot records its own `schemaVersion` and whether it ran. A report that was not
requested is recorded as `notRun` with a reason; it is never omitted or shown
as successful.

The VS Code extension and the agent skills consume the same versioned bundle
contract. The browser playground is not a bundle consumer: it has no CLI
process or filesystem, does not reimplement bundle validation in JavaScript,
and does not import or display bundles in this milestone.

## Generating a bundle

`goltreview` generates every report in process from explicit inputs. It does
not accept arbitrary pre-generated report files, so the bundle's reports are
always produced by the CLI that owns the contract.

```sh
goltreview -source table.json -bundle-out bundle.json
goltreview -source table.json -input order.json -bundle-out bundle.json
goltreview -source old-table.json -before old-table.json -after new-table.json -fixtures fixtures/ -bundle-out bundle.json
goltreview -source spec.json -optimize -fixtures fixtures/ -bundle-out bundle.json
goltreview -source spec.json -lift -fixtures fixtures/ -bundle-out bundle.json
```

| Flag | Meaning |
| --- | --- |
| `-source` | the chainr spec or mapping table to review (required); linted on every run |
| `-bundle-out` | write the bundle to this new file (required); an existing file, directory or link is refused, and the destination may not resolve to the `-fixtures` path, to a path inside the `-fixtures` directory or to the same file as a fixture entry |
| `-input` | trace the source on this one document; the trace report runs only when supplied and needs no fixtures |
| `-before`, `-after` | earlier and later program documents for before/after verification; they must be supplied together |
| `-fixtures` | a fixture file or a directory of fixture documents; required non-empty for before/after verification and proposals |
| `-optimize` | propose conservative rewrites of the source spec and verify the candidate on the fixtures |
| `-lift` | propose a mapping table for the source spec and verify the candidate on the fixtures |
| `-include-source-names` | include the base names of the source, before and after documents |
| `-include-fixture-names` | include the original fixture names instead of generated fixture IDs |
| `-include-payloads` | include canonical source, comparison and fixture payloads, and payloads inside embedded reports |
| `-validate-bundle` | validate an existing strict JSON bundle at this path; a standalone mode that accepts no generation flags |
| `-error-format` | `text` (default) or `json` for failures |
| `-version` | print the command version and exit |

The source is always linted. Trace runs only when `-input` is supplied,
before/after verification only when both `-before` and `-after` are supplied,
and a proposal only when exactly one of `-optimize` or `-lift` is selected.
The flag combinations are checked before any input is read:

- `-before` and `-after` must be supplied together.
- `-optimize` and `-lift` are mutually exclusive.
- `-optimize` and `-lift` cannot be combined with `-before` or `-after`: a
  proposal's own verification is the verification evidence for that proposal.
- A proposal requires `-source` to be a chainr spec, not a mapping table.
- Before/after verification and proposals require a non-empty `-fixtures`.
  `-fixtures` is refused in any other mode, including trace-only runs.
- `-bundle-out` is refused when the target already exists, including a file,
  directory, symlink or hard link. The bundle is created exclusively, so an
  existing file is never replaced.
- `-bundle-out` cannot resolve to the same target as `-fixtures`, to a path
  inside the `-fixtures` directory or to the same file as a fixture entry,
  following symlinks and hard links in existing ancestors and the paths
  themselves. The guard runs before any input is read or the output is created,
  so a bundle can never be picked up as a fixture input on a later run.
- `-include-source-names` is refused when a document has no file base name.

The CLI generates the lint, trace, verification and proposal reports, validates
the assembled bundle through the same invariants as `-validate-bundle` before
writing, and only then creates the target file. A failure writes no bundle.
On success stdout is empty and stderr prints one line naming the bundle hash:

```text
bundle: <bundleHash>
```

## Bundle schema

The bundle carries `"schemaVersion": 1` (`review.SchemaVersion`), has no
timestamps, and encodes the same input identically on every run. Top-level
members:

| Field | Meaning |
| --- | --- |
| `schemaVersion` | `review.SchemaVersion` (1) |
| `bundleHash` | canonical SHA-256 of the bundle object without `bundleHash` |
| `generator` | `{command, version}`; `command` is `goltreview` |
| `tools` | `{goltlint, golttrace, goltverify}` builds whose report contracts are embedded |
| `privacy` | `{sourceNamesIncluded, fixtureNamesIncluded, payloadIncluded}` markers |
| `source` | the reviewed document: `{kind, hash}` plus optional `name` and `payload` |
| `comparison` | present only for before/after verification: `{before, after}` documents |
| `fixtures` | present only when verification or a proposal ran: `{count, hash, items}` |
| `reports` | the five report slots below |
| `coverage` | `{trace, verification}` caveats for the reports that ran |

`goltreview` generates every report in process from the same build, so the
three `tools` versions and `generator.version` carry the generator's build
version.

A document is `{"kind": "spec"|"table", "hash": "<sha256>"}`. When the privacy
marker enables it, `name` is the file's base name and `payload` is the decoded
document encoded as canonical JSON. A mapping table is a JSON object and a
chainr spec is a JSON array; `kind` records which shape the document had.

### Report slots

`reports` has one slot for each report a review can produce, and every slot has
the same shape:

| Member | Meaning |
| --- | --- |
| `schemaVersion` | the embedded report's schema version: lint `1`, trace `golt.TraceSchemaVersion`, verify `1`, optimize `1`, lift `1` |
| `status` | `run` or `notRun` |
| `reason` | present only on `notRun`: why the report did not run |
| `report` | present only on `run`: the report itself |

The five slots are `lint`, `trace`, `verification`, `optimize` and `lift`.
Lint always runs on the source. A `notRun` slot explains itself with one of
the following reasons:

| Slot | Reason | When |
| --- | --- | --- |
| `trace` | `-input was not supplied` | no `-input` document was given |
| `verification` | `no before/after comparison or proposal was requested` | no `-before`/`-after` and no proposal ran |
| `optimize`, `lift` | `not requested` | no proposal was requested |
| the other proposal slot | `not requested; only one of -optimize and -lift may be selected per bundle` | the other proposal mode ran |

A `notRun` slot never carries a `report`. Embedded reports are the same
documents the standalone commands write (`goltlint`, `golttrace`,
`goltverify`, `goltverify -optimize|-lift`), with their existing fields and
schema versions, except that without payload consent the embedded reports are
redacted: lint reports clear every diagnostic path (finding, related,
suggestion, duplicate and largest paths) because those JSON paths repeat
source member names, suggestions omit `value` and `expected`, and diagnostic
messages that quote source literals use fixed wording while duplicate kinds,
hashes, sizes, byte counts and entry counts are kept; trace reports keep step
identities and change kinds, with `input`, `output` and each change's
`before`, `after` and `path` cleared (change paths become `""`), step
`writes` and `unresolved` omitted, unmatched input paths replaced by one `""`
per path, and coverage keeping rule counts, origins by kind and business rule
indices while rule paths, lookup table names and entry lists are omitted;
verification reports keep the gate, hashes, fixture statuses, difference kinds
and error evidence, while equal results omit `output`, differences omit
`before`, `after` and `path`, and trace summaries omit `ruleWrites` and
`unresolvedWrites`; and optimize or lift proposals keep their stats, passes,
liftability, metadata, rejection codes and adoption block, while `candidate`
is omitted, pass `location` fields are cleared because they quote source spec
paths, and pass or rejection reasons that quote source content are replaced
by fixed wording; lift rejection `path` fields are cleared for the same
reason. With `-include-payloads` the embedded reports are written
unredacted. For before/after verification the embedded verification
report is the comparison report; its `beforeHash`, `afterHash` and
`fixturesHash` are also recorded on the bundle identities below.

### Fixtures

`fixtures` lists the effective fixture list the verification compared, in
effective name order:

| Field | Meaning |
| --- | --- |
| `count` | number of fixtures, at least 1 |
| `hash` | canonical SHA-256 of the sorted effective fixture list (`verify.HashFixtures`) |
| `items` | one entry per fixture in sorted order: `{id}` plus optional `name` and `input` |

Each entry carries a deterministic position ID: `fixture-001`, `fixture-002`,
and so on, zero-padded to at least three digits and widened when the fixture
count has more digits. The original fixture name appears as `name` only when
`fixtureNamesIncluded` is true; the fixture payload appears as `input` only
when `payloadIncluded` is true.

The effective name is the original name when fixture names are included and
the generated ID otherwise. Verification results and `fixtures.hash` use those
effective names, so the report and the fixture list stay tied together under
either privacy choice. Payload inclusion is independent of fixture names:
with `-include-payloads` alone, fixture inputs are included while names stay
redacted behind generated IDs and results use those IDs.

### Coverage

`coverage` summarizes the limitations a reader must keep in mind. Entries are
derived from the embedded reports, never supplied separately.

`coverage.trace` is `{"status": "notRun"}` when no trace ran. When a trace
ran:

| Field | Meaning |
| --- | --- |
| `status` | `run` |
| `scope` | `one-run`: the trace describes the single `-input` document, not every input the transformation can see |
| `unmatchedInput` | `measured` when the first step reported rules and paths could be compared; `unmeasured` when the trace could not measure unmatched input |
| `unmatchedPaths` | present only when measured and non-empty: input leaf paths the first step did not claim; each path is `""` when `payloadIncluded` is false |
| `unusedRules` | rules that matched nothing in this run: `{step, operation, rule}`; `rule` is present only when `payloadIncluded` is true |
| `unresolvedRules` | rules that attempted a write that could not be placed: `{step, operation, rule}`; `rule` is present only when `payloadIncluded` is true |
| `tables` | lookup tables with entries this run did not use: `{name, totalEntries, usedEntries, uncoveredEntries}`; `name` and `uncoveredEntries` are present only when `payloadIncluded` is true |

When `payloadIncluded` is false the caveats are derived from the redacted trace
report, so rule paths, lookup table names, entry keys and input leaf paths are
omitted from the summary as well; the remaining step, operation, path and entry
counts still record that a rule, input leaf or table was not fully covered.
`unmatchedPaths` keeps one empty string per unclaimed input leaf so the count is
preserved, and `-include-payloads` restores the actual paths.

`coverage.verification` is `{"status": "notRun"}` when no verification ran.
When verification ran it records `{"status": "run", "gate": "<gate>",
"fixtures": <n>}`, matching the embedded verification report's gate and
fixture count. The gate label is never stored apart from its per-fixture
evidence: the embedded report carries the results, and validation recomputes
the gate from them.

### Example

A lint-only bundle with defaults (no names, no payloads), abbreviated:

```json
{
  "schemaVersion": 1,
  "bundleHash": "<sha256>",
  "generator": {
    "command": "goltreview",
    "version": "<version>"
  },
  "tools": {
    "goltlint": "<version>",
    "golttrace": "<version>",
    "goltverify": "<version>"
  },
  "privacy": {
    "sourceNamesIncluded": false,
    "fixtureNamesIncluded": false,
    "payloadIncluded": false
  },
  "source": {
    "kind": "table",
    "hash": "<sha256>"
  },
  "reports": {
    "lint": {
      "schemaVersion": 1,
      "status": "run",
      "report": { "schemaVersion": 1, "findings": [], "duplicates": [], "largest": [] }
    },
    "trace": {
      "schemaVersion": 1,
      "status": "notRun",
      "reason": "-input was not supplied"
    },
    "verification": {
      "schemaVersion": 1,
      "status": "notRun",
      "reason": "no before/after comparison or proposal was requested"
    },
    "optimize": {
      "schemaVersion": 1,
      "status": "notRun",
      "reason": "not requested"
    },
    "lift": {
      "schemaVersion": 1,
      "status": "notRun",
      "reason": "not requested"
    }
  },
  "coverage": {
    "trace": { "status": "notRun" },
    "verification": { "status": "notRun" }
  }
}
```

## Hashes

The bundle reuses the `goltverify` hash semantics. Every hash is the canonical
SHA-256 of a decoded document (`golt.CanonicalHash`), so reformatting or
commenting a program does not change its hash, while changing a rule, a
member order or a number literal does.

| Hash | Over |
| --- | --- |
| `source.hash`, `comparison.before.hash`, `comparison.after.hash` | the canonical program document |
| `fixtures.hash`, `reports.verification.report.fixturesHash` | the canonical sorted fixture list, as `[{"name", "input"}]` objects |
| `bundleHash` | the bundle object with `bundleHash` removed |
| 64-character lowercase hex | required syntax for every hash |

The hashes tie the reports to the inputs they were computed from. A changed
table, spec or fixture list changes its hash and makes the old report stale;
the embedded verification `beforeHash`, `afterHash` and `fixturesHash` are
checked against the `source`, `comparison`, proposal candidate and `fixtures`
identities.

These hashes detect content mismatches or stale reports. A bundle is not
signed and nothing in it authenticates who produced it: anyone can build a
bundle with valid hashes over their own content.

## Privacy

Source and fixture names and payloads are excluded by default. Every marker
in `privacy` is false unless the matching flag was given, and the bundle never
contains absolute paths, user names or machine names.

| Flag / marker | Included only with consent |
| --- | --- |
| `-include-source-names` / `sourceNamesIncluded` | base names of the source, before and after documents |
| `-include-fixture-names` / `fixtureNamesIncluded` | original fixture names, and results keyed by them |
| `-include-payloads` / `payloadIncluded` | canonical source, comparison and fixture payloads, and payloads inside embedded reports |

The choices are independent. With names excluded, documents carry only `kind`
and `hash`, fixture entries carry only their generated `id`, and the lint
report's `source` fields are empty. When `sourceNamesIncluded` is true, the
lint report's `source` fields carry the source base name. When
`payloadIncluded` is true, `source.payload`, `comparison.before.payload`,
`comparison.after.payload` and each fixture entry's `input` are present, and
the embedded reports are unredacted. When `payloadIncluded` is false the
embedded reports use the redacted shape described under Report slots: lint
diagnostic paths (finding, related, suggestion, duplicate and largest paths),
suggestion values and diagnostic messages that quote source literals, trace
document snapshots, change values and change paths, write paths, rule paths,
lookup table names, entry lists and unmatched input paths, verification
outputs, difference values and paths, traced rule write paths, optimize pass
locations and reasons, lift rejection paths and reasons that quote source
content, and proposal candidates are removed, while identities, hashes,
statuses, counts, coverage caveats, duplicate kinds, hashes and sizes, largest
byte counts, pass results and rejection codes are retained.
`-include-payloads` consents to both the document and fixture payloads and the
payloads inside embedded reports.

## Standalone validation

`goltreview -validate-bundle <path>` validates an existing bundle without
generating one. It accepts no report-generation flags (`-source`,
`-bundle-out`, `-input`, `-before`, `-after`, `-fixtures`, `-optimize`,
`-lift` or the privacy flags) and no positional arguments.

```sh
goltreview -validate-bundle bundle.json > /dev/null
goltreview -validate-bundle bundle.json -error-format json > /dev/null
```

The input must be strict JSON: comments, a byte order mark and trailing content
are rejected with `invalid-bundle`, so bytes that validation accepts can always
be parsed by a strict JSON parser such as the VS Code extension's
`JSON.parse`. On success the validated bytes are written to stdout unchanged
and the exit status is 0. Validation checks the same schema, identity and
evidence invariants generation relies on:

- the bundle schema version, strict members on the bundle and every nested
  report object (unknown members and missing required members are rejected),
  `bundleHash` syntax, and that `bundleHash` matches the recomputed content
  hash;
- every report slot's `schemaVersion`, `run`/`notRun` shape and reason, and
  that lint always ran;
- that a `run` report satisfies its own schema contract, including the
  verification gate recomputed from the per-fixture results with
  `verify.GateFor` and the evidence each `equal`, `different` or `error`
  result must carry;
- mode consistency: comparison and proposals are mutually exclusive, optimize
  and lift cannot both run, proposals require `source.kind` to be `spec`, and
  verification can only run from a comparison or a proposal;
- identities: comparison hashes match `comparison.before`/`after`;
  proposal verification hashes match `source` and the candidate, or for a
  redacted optimize candidate a `beforeHash` equal to `source.hash` and an
  `afterHash` that differs from `source.hash` when a pass applied and equals it
  otherwise, or for a redacted liftable lift candidate an `afterHash` that
  differs from `source.hash`; a non-liftable lift requires `source.hash` on
  both sides and an unverified empty-fixture comparison; verification
  `fixtures` and `fixturesHash` match the `fixtures` block and its effective
  names;
- privacy markers: included names are base names, excluded fields are absent,
  included lint `source` fields match `source.name`, and when payloads are
  excluded the embedded reports have their redacted shape (empty lint finding,
  related, suggestion, duplicate and largest paths, no lint suggestion `value`
  or `expected`, fixed diagnostic messages for findings that quote source
  literals, null trace inputs, outputs and change values, empty change paths
  and unmatched input paths in trace reports, no trace step `writes` or
  `unresolved`, empty rule paths and lookup table names with no table entry
  lists in trace coverage, no verification equal output, difference values or
  difference paths, empty optimize pass locations with fixed pass reasons and
  empty lift rejection paths with fixed rejection reasons chosen by rejection
  code, and no optimize or lift `candidate`);
- when payloads are included, an optimize report carries `candidate` exactly
  when a pass has status `applied`, and a liftable lift report requires
  `candidate`;
- `coverage` matches what the embedded trace and verification reports imply.

When payloads are included, validation recomputes the source and comparison
document hashes and the fixture list hash from the payloads. Without payloads
it checks hash syntax, consistency between bundle identities and embedded
reports and the redacted shape of the embedded lint, trace, verification,
optimize and lift reports, but it cannot prove what the excluded source,
fixtures or candidates contained. For an applied optimize rewrite whose
candidate is redacted, or a liftable lift whose candidate is redacted,
validation can only check that the verification `afterHash` differs from
`source.hash`; it cannot recompute the hidden candidate hash. Validation never
authenticates the producer, with or without payloads.

A validation failure reports the shared stable `invalid-bundle` code and
exits 1. Text errors go to stderr with the `goltreview:` prefix; with
`-error-format json` the failure is one JSON object carrying the stable code.
See [mapping.md](mapping.md#structured-errors) for the error contract.

## Drivers

The bundle is produced only by the CLI:

- **VS Code extension**: invokes `goltreview -validate-bundle` before
  displaying or importing a bundle and handles presentation only; JavaScript
  does not implement a second validation.
- **Agent skills**: use `goltreview` to create bundles and
  `goltreview -validate-bundle` to validate them, and read the bundle's
  `notRun` reasons and coverage caveats as part of the evidence.
- **Playground**: not a bundle consumer; bundle import and validation are not
  reimplemented in JavaScript.

## What a bundle does not prove

A bundle is evidence about the inputs the CLI was given. The verification gate
means the two programs matched on the supplied fixtures, not that they are
equivalent on every input. A trace covers one run of one input document: its
coverage caveats say what that run did not measure or did not use, and unlisted
paths or rules are not proven reachable or unreachable. An Optimize or Lift
proposal's verification is sample evidence on those fixtures, and a Lift
`adoptionBlock` overrides a `verified` gate for candidate adoption. A
`notRun` report says only that the CLI was not asked to run it.

## Exit status

| Exit | Meaning |
| --- | --- |
| 0 | the bundle was written, validated, or `-version` was printed (`-h` included) |
| 1 | an input failed to decode, a source, fixture or mapping was refused, an input identity was invalid, or `-validate-bundle` rejected the bundle (`invalid-bundle`) |
| 2 | the arguments are wrong (`usage`), a `-bundle-out` target exists (`output-exists`), or a file cannot be read or written (`io-error`) |

`goltreview` uses the shared `internal/errorreport` codes and follows the
repository CLI conventions for `-version` and `-error-format`.

## See also

- [lint.md](lint.md): the lint report embedded in every bundle
- [trace.md](trace.md): the trace report and its coverage caveats
- [verify.md](verify.md): strict comparison, gates and the verification report
- [optimize.md](optimize.md): Optimize proposals, passes and candidate gates
- [lift.md](lift.md): Lift proposals, rejections, metadata and `adoptionBlock`
- [mapping.md](mapping.md): structured errors and stable CLI error codes
