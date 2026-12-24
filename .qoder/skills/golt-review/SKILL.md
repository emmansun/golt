---
name: golt-review
description: Reviews, verifies, optimizes and lifts existing golt JSON-to-JSON transformations with the golt CLI and its machine-readable JSON reports, and builds and validates portable review evidence bundles with goltreview. Use when asked to review a mapping table or chainr spec, check trace coverage, compare a baseline and candidate on fixtures, propose spec rewrites, lift a legacy chainr spec to a mapping table, or share and validate review evidence as a bundle, with gated adoption of a candidate.
---

# golt transformation review

Review an existing transformation with the same CLI commands and JSON reports
the VS Code extension renders. The review is read-only until the user
explicitly confirms writing a new candidate file. The CLI stays the single
source of transformation semantics and adoption gates; this skill never
reimplements them and never adds syntax to mapping tables or chainr specs.

The `golt` skill covers authoring and editing transformations. Use this skill
when the task is to review one, measure coverage, compare behaviour on
fixtures, or propose an optimized spec or lifted mapping table.

## Requirements

Use `golt` CLI `v0.8.0` or later (`goltlint`, `golttrace`, `goltverify`,
`goltreview`; add `goltmap` when the task needs compilation, explain or
rule-level diff). Check the version first:

```sh
goltreview -version
```

A version printed as `dev` is a local build without a stamped release version.
Refuse to proceed and ask for a tagged release or a build with a stamped
version; the report and gate contract cannot be proven from `dev`. Install
prebuilt archives from <https://github.com/emmansun/golt/releases> or run
`go install github.com/emmansun/golt/cmd/<command>@latest`.

Paths are chosen explicitly by the user or from the task context. Do not
invent repository directory conventions or discover fixtures, inputs or
baselines on your own. If a path is missing, ask for it; a review without
fixtures is valid but stays `unverified` and blocks adoption.

## Inputs

Classify the selected source by shape after skipping a BOM, whitespace and
comments: a top-level array is a chainr spec, a top-level object is a mapping
table. `goltverify -optimize` and `goltverify -lift` require a chainr spec;
refuse a mapping table for those modes before running the CLI.

A review can use up to four explicit inputs:

- the source transformation (mapping table or chainr spec);
- an optional input document for `golttrace`;
- optional fixtures (a fixture JSON file or a directory of `*.json` fixture
  files) for `goltverify`;
- an optional baseline transformation, needed only for a fixture comparison
  through `goltverify -before <baseline> -after <source> -fixtures <path>`.

## Review workflow

Run the steps that the inputs support and keep their JSON reports; do not
paraphrase a report that was not produced.

1. **Lint** the source:

   ```sh
   goltlint -spec spec.json
   goltlint -table table.json
   ```

   `goltlint` has no `-error-format` flag. It exits 1 when it reports error
   findings or non-intentional duplicates, and still writes a valid JSON report
   to stdout; parse that report and show the findings instead of treating the
   exit code as a crash. Exit 2 or empty or invalid stdout is a real failure.
   Lint is static and does not replace tracing. Show `findings` (severity,
   code, path, message, suggestions, related), `duplicates` (kind, size,
   `intentional`, paths) and `largest` subtrees. Suggestions are advisory:
   never apply them on your own, and never edit the source file in place.

2. **Trace and measure coverage** for one input document:

   ```sh
   golttrace -spec spec.json -input input.json -error-format json
   golttrace -table table.json -input input.json -error-format json
   ```

   Omit `-strict` during review so coverage gaps are reported in the report
   rather than folded into exit status 1; add it only when the user asks for a
   CI-style pass/fail on gaps (the report is still written when it exits 1).
   Read `coverage`:

   - `unmatchedInput`: `null` means the first step does not report rules and
     unmatched input was not measured; `[]` means every leaf was claimed; a
     list names input leaf paths no first-step rule claimed.
   - `coverage.rules`: business rules with `matches`, `writes` and
     `unresolved`. `matches == 0` is an unused rule (dead rule or missing
     fixture); `unresolved > 0` is a defect. Ignore rules whose `origin.kind`
     is `table-entry`, `table-fallback` or `generated` when reporting unused
     business rules; lookup usage is reported under `tables`.
   - `coverage.tables`: per lookup table, `usedEntries` out of `totalEntries`,
     `coveredEntries` and `uncoveredEntries`. Report uncovered entries as
     gaps; a `*` or unknown value is a fallback, not an entry.

   Coverage describes that one traced run only. An unlisted path or rule is
   not proven reachable or unreachable, and `unmatchedInput: null` must be
   reported as not measured, never as covered.

   For a hand-written chainr spec, measure uncovered rule witnesses with:

   ```sh
   golttrace -spec spec.json -witness -fixtures fixtures/ -error-format json
   ```

   Read `witnesses`, `gaps` and `unmeasured`. A `witnesses` entry was traced
   through the compiled chain to cover its named rule; a `gaps` entry carries
   `trace-failed` or `not-covered`; an `unmeasured` entry carries
   `unsupported-path`, `requires-earlier-steps`, `budget-exhausted` or
   `no-rule-attribution` and says the generator could not measure the target,
   never that it is unreachable. The search over earlier steps is
   deterministic within its chain-depth, candidate and search-state budget.

   When the user explicitly asks to save witnesses as fixtures, write them
   only through the CLI after confirmation, to a new path such as
   `<source-stem>.witnesses.json` beside the source:

   ```sh
   golttrace -spec spec.json -witness -fixtures fixtures/ -witness-fixtures-out spec.witnesses.json -error-format json
   ```

   Only reported `witnesses` are written (never `gaps` or `unmeasured`), in
   stable target order with deterministic names `witness-001`, `witness-002`,
   and so on. An existing file, directory, symlink or hard link is refused
   with `output-exists` (exit 2), and an empty witness set writes no file and
   fails with `no-witnesses` (exit 1) while the report is still written. The
   report carries a canonical `reportHash`; pass the confirmed report's hash as
   `-expect-report-hash <reportHash>` so the CLI checks it before creating the
   fixture file: a mismatch fails with `stale-preview` (exit 1), creates no
   fixture file, and still writes the current report so it can be reviewed and
   confirmed again. In witness mode `-out` must not resolve to `-spec`,
   `-fixtures` or `-witness-fixtures-out`, lie inside a `-fixtures` directory,
   or resolve to the same file as an entry of that directory (`usage`, exit 2).
   When
   `-fixtures` names a directory, a destination inside it is refused with
   `usage` (exit 2): the directory loader would later read the exported array
   as one input document, so save the file outside the fixtures directory. Do
   not select a saved `.witnesses.json` file automatically: choose it
   explicitly with `goltverify -fixtures <path>`. Report the saved path and
   that `goltverify -fixtures` command, and state that witness fixtures are
   sample evidence, not an equivalence proof.

3. **Compare behaviour on fixtures** when a baseline is selected:

   ```sh
   goltverify -before baseline.json -after current.json -fixtures fixtures/ -error-format json
   ```

   Read `gate`, `fixtures`, `beforeHash`, `afterHash`, `fixturesHash` and
   `results`. A result is `equal`, `different` or `error`; a `different`
   result lists `differences` with `kind` (`order`, `literal`, `value`, `type`,
   `length`, `added`, `removed`), `path`, `before` and `after`. `order` and
   `literal` are real differences: member order and number literals are
   significant. With no fixtures the gate is `unverified`.

4. **Optimize a chainr spec** (proposal and strict verification):

   ```sh
   goltverify -optimize -spec spec.json -fixtures fixtures/ -error-format json
   ```

   Read `proposal` (`before`, `after`, `passes`, optional `candidate`) and
   `verification` (the strict comparison above). Each pass is `applied`,
   `candidate` or `skipped`; review every pass's `name`, `version`,
   `location`, `rewrite`, `reason` and `conditions`. Step count and byte
   savings are information for the reviewer, not the adoption rule. A pass
   reporting nothing is not a claim that the spec cannot be optimized.

5. **Lift a legacy chainr spec** to a mapping table:

   ```sh
   goltverify -lift -spec spec.json -fixtures fixtures/ -error-format json
   ```

   Read `proposal.liftable`, `steps`, `rejections`, `metadata`, any
   `adoptionBlock`, and `verification`. Lifting is a strict subset with no
   partial lift and no raw pass-through: one rejection makes `liftable` false
   and there is no candidate. Report every rejection (`step`, `operation`,
   `path`, `code`, `reason`) and the `metadata.recoverable` /
   `metadata.unrecoverable` lists. An `adoptionBlock` records a known
   behaviour difference that matched fixtures cannot clear.

## Portable review bundle

When the user wants to share a review result or reproduce its evidence, build
a portable review evidence bundle through the CLI:

```sh
goltreview -source spec.json -input input.json -bundle-out review.json -error-format json
goltreview -source spec.json -before baseline.json -after spec.json -fixtures fixtures/ -bundle-out review.json -error-format json
goltreview -source spec.json -optimize -fixtures fixtures/ -bundle-out review.json -error-format json
goltreview -source spec.json -lift -fixtures fixtures/ -bundle-out review.json -error-format json
```

`-source` and `-bundle-out` are required; the output must be a new file
(`output-exists`, exit 2). Lint runs on every invocation, `-input` adds one
trace, paired `-before`/`-after` adds before/after verification, and exactly
one of `-optimize` or `-lift` adds a proposal with its verification. A
proposal requires a chainr spec source and non-empty `-fixtures`; it cannot be
combined with `-before`/`-after`. Reports that were not requested are recorded
as `notRun` with a reason, never omitted. Read the bundle's `reports`,
`fixtures`, `coverage`, `tools` and `privacy` markers; `coverage.trace`
records the one-run scope and uncovered paths, rules and lookup entries, and
`coverage.verification` repeats the gate with its fixture count.

Source and fixture names and payloads are excluded by default:
`-include-source-names`, `-include-fixture-names` and `-include-payloads`
retain them only when the user explicitly chooses, with the matching
`sourceNamesIncluded`, `fixtureNamesIncluded` and `payloadIncluded` markers.
Payload inclusion does not require fixture names; without names, fixtures use
generated IDs (`fixture-001`, ...). The bundle reuses the `goltverify`
canonical hashes, which detect content mismatch or staleness only; they do
not authenticate who produced the bundle.

Validate a bundle with the standalone CLI mode before consuming or sharing it:

```sh
goltreview -validate-bundle review.json -error-format json
```

It accepts no generation flags and checks the same schema, identity and
evidence invariants as generation, including the gate recomputed from fixture
results. With payloads it recomputes content hashes; without payloads it
cannot prove what the excluded source or fixtures contained. A failure
reports `invalid-bundle` (exit 1); report its code and do not consume the
bundle. The VS Code extension also invokes `goltreview -validate-bundle`
before displaying a bundle; JavaScript only presents it and never implements
a second validation.

## Adoption gate

A proposal may be written to a new file only when the user explicitly asks to
adopt it, and only when a fresh report satisfies the gate:

- optimize: `proposal.candidate` exists, at least one fixture was compared,
  and `verification.gate` is `verified`;
- lift: `proposal.liftable` is true, `proposal.candidate` exists, at least one
  fixture was compared, `verification.gate` is `verified`, and
  `proposal.adoptionBlock` is absent.

With no fixtures the gate is `unverified` and adoption stays blocked. A report
without canonical `beforeHash`, `afterHash` and `fixturesHash` cannot be
previewed or adopted (`missing-hashes`).

Preview the candidate before writing it: run the same gated command into a
disposable temporary directory (never a user path), read the candidate bytes
back and remove the temporary output:

```sh
goltverify -optimize -spec spec.json -fixtures fixtures/ -out <temp>/candidate.json -error-format json
```

When the report carries canonical hashes, pass them as the all-or-none group
`-expect-before-hash <beforeHash> -expect-after-hash <afterHash>
-expect-fixtures-hash <fixturesHash>`. The flags are accepted only with
exactly one of `-optimize` or `-lift` and `-out`; any other combination returns
the existing `usage` error (exit 2, including in JSON error mode). The CLI
computes the hashes from the exact program and fixtures it compares and checks
them before creating or modifying the output. A mismatch returns
`stale-preview` (exit 1, including in JSON error mode) and writes no candidate;
formatting or comment-only edits that preserve the canonical documents do not
stale a preview. On `stale-preview`, discard the preview, rerun the complete
Optimize or Lift comparison, show the refreshed preview and ask the user to
confirm again.

Review the preview before asking to write it:

- For Optimize, show the structural changed locations (path, kind, before,
  after) built from raw JSON tokens, not re-encoded through numbers. If either
  side contains duplicate object member names, reject the entire preview with
  `duplicate-key` and an actionable message, offer no adoption action, and do
  not fall back to a text view or leave an older preview actionable.
- For Lift, show a proposal summary (step statuses, rule count, `rejections`,
  `metadata`, `adoptionBlock`) and a cross-format line diff against the
  pretty-printed candidate table; state that it is a cross-format rewrite with
  no one-to-one rule correspondence, and do not present a root `type-changed`
  as a structural comparison.
- For a wrapped chainr spec (top-level `conversionRules`), compare only that
  array and label the preview as rules extracted from the wrapper.
- Bound line-diff work; above 4,000,000 line-pair cells disclose the
  whole-file replacement fallback instead of computing a minimal diff.

Do not write a candidate by copying JSON through a parser and serializer:
number literals, member order and the canonical text would be re-encoded.
Write a candidate only through the CLI and only to a new path, with the same
hash preconditions:

```sh
goltverify -optimize -spec spec.json -fixtures fixtures/ -expect-before-hash <beforeHash> -expect-after-hash <afterHash> -expect-fixtures-hash <fixturesHash> -out new-spec.json -error-format json
goltverify -lift -spec spec.json -fixtures fixtures/ -expect-before-hash <beforeHash> -expect-after-hash <afterHash> -expect-fixtures-hash <fixturesHash> -out new-table.json -error-format json
```

`-out` performs the gate and `adoptionBlock` check and refuses to name the
input file or an alias of it (resolved path, symlink or hard link; `usage`
error, exit 2). When the gate is not met it writes nothing and fails with
`no-candidate`, `unverified-candidate` or `blocked-candidate`. An existing
independent output file may be replaced only after the hash checks pass. Before
running it, verify the target path resolves to a different file than the
source (compare resolved paths case-insensitively on Windows, and reject
symlink or hard-link aliases) and confirm the new path with the user. Never
overwrite the source transformation. After `-out` succeeds, report the written
path and that the source is unchanged.

## Reporting limits

- Say "verified on N fixtures", never "equivalent". A `verified` gate means
  the two programs produced the same output on the supplied fixtures; it is
  sample evidence on those inputs and does not prove equivalence on every
  input.
- Report trace coverage as one run's observations, not reachability proof;
  an `unmeasured` witness reason says the generator could not measure the
  target, never that it is unreachable.
- A witness fixture is sample evidence for the rule it targets, not an
  equivalence proof.
- Report lint as static checks; it does not run the transformation.
- Report the difference kinds literally: `order` and `literal` matter even
  when a JSON parser would consider both sides equal.
- A review bundle's hashes identify content and detect mismatch or staleness;
  they do not authenticate the producer or prove what excluded payloads
  contained. A `notRun` report says only that the CLI was not asked to run it.

## Failures

Check stderr for the structured error object
(`{"error":{"code","message",...}}`) where a command supports
`-error-format json`, and quote the code and message in the review. Fail
closed on missing commands (`cli-not-found` style failures), unknown versions,
unsupported report `schemaVersion` (expect `1`), and invalid JSON reports.
Report partial results only for the sections that succeeded, and label the
failed section with its error; do not turn a failed comparison into
`unverified` evidence or a passed gate. A preview or adoption failure such as
`stale-preview`, `duplicate-key` or `missing-hashes` is reported with its code
and leaves the workspace unchanged. A witness export refusal such as
`output-exists` or `no-witnesses` is reported with its code and leaves the
workspace unchanged. A bundle generation or validation failure such as
`output-exists` or `invalid-bundle` is reported with its code and leaves an
existing bundle unconsumed.

## Review output

Present a concise report to the user:

1. the source path and shape, plus the CLI versions used;
2. lint summary and findings (errors, warnings, duplicate groups, non-intentional);
3. trace coverage gaps, unused rules, unresolved writes, lookup entry coverage,
   and whether unmatched input was measured;
4. fixture comparison gate and per-fixture differences or failures (if run);
5. optimize pass results or lift rejections and metadata (if run);
6. the adoption verdict: allowed with its evidence, or blocked with every
   reason code (`no-candidate`, `no-fixtures`, `gate-not-verified`,
   `not-liftable`, `adoption-block`, `comparison-failed`, `missing-hashes`,
   `duplicate-key`);
7. the next action that would reduce uncertainty (add fixtures, add an input
   to cover a rule, fix a lint error, keep the spec as a chainr spec);
8. for a generated bundle, its path, `bundleHash`, privacy markers and any
   `notRun` report reasons.

## References

In a golt checkout these files are under `docs/`; outside one, read the same
paths under <https://github.com/emmansun/golt/tree/main/docs>.

- Strict behaviour diff and gates: `docs/verify.md`
- Portable review evidence bundles, `goltreview` and `-validate-bundle`:
  `docs/review.md`
- Conservative spec rewrite passes and adoption gate: `docs/optimize.md`
- Strict lift, rejection codes and adoption block: `docs/lift.md`
- Trace report schema and coverage semantics: `docs/trace.md`
- Lint findings, suggestions and duplicates: `docs/lint.md`
- Mapping table syntax and safe edit protocol: `docs/mapping.md`,
  `docs/editing.md`
- VS Code extension that renders the same reports: `plugins/vscode-golt/`
