# Product roadmap

## Direction

Make JSON transformation specs easier to create, maintain, test, trace and
review by both people and AI agents. The roadmap builds on the current
mapping-table compiler, review tools, playground, agent skills and
VS Code-compatible extension for VS Code and Qoder; it does not broaden JOLT
semantics or weaken verification gates.

The capability matrix marks milestones P0–P20 complete
([status.md](./status.md)). These are delivered capability milestones; M1–M4
below are forward-looking product milestones and do not continue the P numbering.
Completion of P20 does not mean every transformation can be expressed, every
behavior can be proven, or every editor workflow is complete.

## Capability matrix

| Area | Current capability | Status against the project goal |
| --- | --- | --- |
| JOLT execution | 11 operations, 43 built-in functions and six execution strategies are implemented and covered by the compatibility corpus. | **Delivered with boundaries:** remaining deviations are documented in `docs/semantics.md`; reflective Java custom transforms are out of scope. |
| Creating specs | Mapping tables, templates, lookup modes, JSON Schema, CLI and browser playground support common transformations. Agent skills guide table authoring and safe edits. | **Delivered for supported shapes:** transformations outside the table language still require a chainr spec. |
| Maintaining specs | Explain, rule-level diff, graph, compose, lint, guarded suggestion application and a documented edit loop are available. | **Delivered:** these tools make changes inspectable; the user still decides whether business changes are intended. |
| Testing behavior | Fixture replay and strict before/after comparison check member order and number literals. The JOLT differential corpus checks compatibility. | **Delivered, not exhaustive:** `verified` applies only to supplied fixtures, not all possible inputs. |
| Tracing and coverage | Per-step traces, rule provenance, path observations, lookup coverage and witness generation are available. | **Partial:** path reports describe a run; hand-written spec witnesses cover uncovered rules across steps within a deterministic chain-depth, candidate and search-state budget, can be exported as fixtures through `golttrace -witness-fixtures-out`, and keep unsupported, exhausted or unattributed targets explicitly unmeasured. |
| Optimize and lift | Conservative rewrites and strict-subset lifting produce reports with fixture gates and guarded adoption. | **Bounded by design:** not every spec can be optimized or lifted; unsupported lift shapes are rejected rather than partially converted. |
| Human/AI workflow | Skills, machine-readable CLI reports, browser playground and the VS Code-compatible extension for VS Code and Qoder support authoring and review. | **In progress under M1/M3/M4:** candidate preview is not release-complete; editor Problems diagnostics are under M3; portable review bundles (`goltreview`) are implemented under M4, while the playground does not consume bundles. |
| Business correctness | Lint, coverage and verification provide evidence for review. | **Human responsibility:** tools cannot infer unstated business intent or certify that a transformation is correct for every production case. |

## Roadmap maintenance and releases

- `status.md` records delivered capability history. This roadmap lists only the
  current capability snapshot and active or future product work. On release,
  move completed milestones into `status.md` and update this roadmap's status.
- M1 targets the next minor release, **proposed `v0.8.0`**. M2 is
  assigned `v0.8.0` as a combined release with M1; M3–M4 have no assigned
  release version. The VSIX version is managed separately from the CLI version.
- Every release that changes the extension updates its package version, minimum
  supported CLI version and compatibility tests as needed; publishes the VSIX
  with the matching release assets and checksums; and updates
  `docs/release-notes/<version>.md`, `README.md`, the plugin README and
  `status.md`.
- Every milestone that changes CLI behavior, report fields or agent workflows
  updates the canonical `.agents/skills/` instructions and all mirrored skill
  copies, then verifies their CI consistency.
- Every new stable CLI error code is added to `internal/errorreport` and the
  stable code table in `docs/mapping.md`; invalid flag combinations reuse the
  existing `usage` code.

## Roadmap

### M1 — Finish candidate preview

**Status:** In progress; implementation is not release-complete.
**Target release:** Proposed `v0.8.0`.

Before Optimize or Lift adoption, let users inspect the proposed candidate and
decide whether to write it.

#### Views

- The structural view compares JSON values and preserves member order and
  number tokens. JSONC comments are removed for parsing.
- The line view compares pretty-printed JSON, not the original source lines.
  Optimize compares spec to spec; Lift compares a chainr spec to a mapping
  table, so it is a cross-format diff and does not imply one-to-one rule
  correspondence.
- Show the structural diff only for Optimize, where both sides are spec
  arrays. For Lift, show a labeled lift-proposal summary (step statuses, rule
  count, `rejections`, `metadata` and `adoptionBlock`) plus the line diff.
  Identify it as a cross-format rewrite; do not present a root-level
  `type-changed` as a useful structural comparison.

For a wrapped source, use only its top-level `conversionRules` array as the
original-spec side and label the view as rules extracted from the wrapper.
Optimize candidates remain spec arrays; Lift candidates are mapping-table
objects. Compare each candidate with the extracted rules, never with the
wrapper object, and do not imply one-to-one rule correspondence for Lift.

#### Constraints

- Preserve object member order and number literals; do not parse and re-encode
  candidate JSON through JavaScript numbers.
- If either input contains duplicate object member names, reject structural
  preview with a stable `duplicate-key` error and an actionable message. Reject
  the entire preview, show a blocking error in the report view, and provide no
  adoption action; do not leave an older preview actionable or fall back to a
  text view that could be mistaken for a structural comparison.
- Bound line-diff work. The current implementation falls back to a whole-file
  replacement above 4,000,000 line-pair cells; disclose that fallback in the
  UI and test the threshold and large-spec responsiveness.
- Preview creates or modifies no user file. Temporary candidate staging, if
  used, is removed and never becomes an adoption target. Require explicit
  confirmation to write a new file.
- Keep the existing adoption gate: a candidate, at least one fixture, a
  `verified` gate, and no Lift `adoptionBlock`.
- Use the report's canonical `beforeHash`, `afterHash` and `fixturesHash` as the
  preview identity; do not substitute raw file-byte hashes. Extend
  `goltverify -optimize|-lift -out` with optional
  `-expect-before-hash`, `-expect-after-hash` and `-expect-fixtures-hash`
  preconditions. They are an all-or-none group; use them only when exactly one
  of `-optimize` or `-lift` and `-out` are present. Using them with ordinary
  report output, with both proposal modes, or without candidate output returns
  the existing stable `usage` error code (exit 2), including in JSON error
  mode. At adoption, pass all three. The CLI computes hashes from the exact
  program and fixtures it will compare, and must check them before creating or
  modifying the output. An existing output file may be replaced after the
  preconditions pass, except when it resolves or aliases to the source; source
  protection includes symlink and hard-link aliases. A mismatch returns a
  stable `stale-preview` error (exit 1, including in JSON error mode) and
  writes no candidate. On that error, discard the preview, rerun the complete
  Optimize or Lift comparison, show the refreshed preview and require fresh
  confirmation. Formatting or comment-only changes that preserve canonical
  hashes do not stale the preview.

**Exit criteria:** Tests cover additions, removals, type changes, member-order
changes, large integers, decimal/exponent spellings, JSONC comments, BOM, CRLF,
duplicate-key rejection, wrapped `conversionRules` comparison, malformed input
and the large-file fallback. Lift preview tests assert the proposal summary and
cross-format line view are readable and do not reduce to a root-only
`type-changed`. Tests distinguish preview close, target-dialog
cancellation and declining the final write confirmation; each leaves files
unchanged. Tests also cover source/fixture hash changes forcing a fresh preview
and formatting-only edits preserving it. CLI tests cover all three expected
hashes, the `stale-preview` error, and prove a mismatch creates or changes no
output. Tests also assert `usage` (exit 2) for invalid flag combinations.
Update `docs/verify.md`, `docs/optimize.md`, `docs/lift.md`, the
extension documentation and tests, and canonical/mirrored agent skills for the
new flags and error. Register `stale-preview` under the shared stable error-code
rule above. Tests prove an existing independent output may be replaced only
after hash checks, while source aliases remain refused. Performance tests
exercise the diff bound without blocking the extension host. Real-CLI tests
and VSIX packaging pass.

### M2 — Improve evidence and coverage guidance

**Status:** In progress.
**Target release:** `v0.8.0` (combined with M1).

Extend coverage assistance where the tool can produce and verify a meaningful
input, while keeping unknown cases explicitly unmeasured.

- Extend chainr-spec witness generation beyond first-step rules where earlier
  steps can be safely exercised to reach a later rule. Define deterministic
  search and chain-depth budgets before implementation; budget exhaustion,
  unsupported paths and failed candidate traces remain distinct unmeasured or
  gap results with reasons, never reachability claims. Repeated intermediate
  search states are visited once and bounded, so branching earlier steps that
  converge on the same required input cannot multiply the work. The extension
  shows gaps and unmeasured counts and reasons when no witness is found, and
  asks for fresh confirmation when the report changes before writing. The
  witness report carries a canonical `reportHash`; the extension binds the
  confirmed hash to the CLI write as a precondition (see below), so a report
  that changes before the write is refused instead of written.
- Keep operations without rule attribution explicit: `default`, `remove`,
  `cardinality` and `sort` cannot currently supply rule-level witnesses.
- Let users save confirmed witnesses through a CLI-owned
  `golttrace -witness-fixtures-out <path>` option. It writes only generated and
  reported `witnesses` as a JSON fixture array of `{"name","input"}` items,
  compatible with `goltverify -fixtures`; `gaps` are never written. Give each
  exported fixture a deterministic, non-empty, unique name (`witness-001`,
  `witness-002`, ...) in stable target order. The option requires
  `-witness -spec` and rejects combinations with `-input`, `-path`, `-strict`
  or `-table`. It may be combined with `-out` for the witness report, but the
  fixture destination and report destination must be distinct; if they resolve
  to the same target, return `usage` (exit 2). The report destination `-out`
  must also not resolve to `-spec` or `-fixtures` (including symlink and
  hard-link aliases), lie inside a `-fixtures` directory, or resolve to the same
  file as an entry of that directory through a hard link or a symlink stored
  there; those are `usage`
  (exit 2) before anything is read or written.
- Bind a confirmed witness report to the write with `-expect-report-hash
  <reportHash>` on `-witness-fixtures-out`. It requires a non-empty value and
  `-witness-fixtures-out`; the CLI compares the generated report's canonical
  `reportHash` before creating the fixture file and fails with
  `stale-preview` (exit 1) without creating a file when it differs, while
  still writing the current report to stdout or `-out`. The extension passes
  the confirmed report's hash and, on `stale-preview`, regenerates the report
  and requires fresh confirmation.
- If the witness report has no `witnesses` (including when all candidates are
  gaps or there are no uncovered rules), do not create an empty fixture file;
  report `no-witnesses` and exit 1 while still writing the witness report to
  stdout or `-out`.
- Refuse any existing fixture destination, including a file, directory,
  symlink or hard-link path, and create a new destination exclusively to avoid
  races. When `-fixtures` names a directory, also refuse a destination inside
  that directory with `usage` (exit 2), because the directory loader would
  read the exported fixture array as one input document. Use the existing
  `usage` error code (exit 2) for unsupported flag
  combinations, `output-exists` (exit 2) for an existing destination, and
  `no-witnesses` (exit 1) for an empty export. Emit structured errors through
  `-error-format json` as well as text errors. Register the new codes under the
  shared stable error-code rule above; do not introduce a second usage code.
  The extension only requests the CLI write after explicit user confirmation.
- Suggest `<source-stem>.witnesses.json` beside the source. Do not add this
  suffix to automatic companion discovery in M2; show the saved path and a
  `goltverify -fixtures <path>` example, and let users select it through the
  explicit fixture picker.

**Exit criteria:** Every new witness is run through the compiled chain and
reported as a witness only when it covers its named target. Tests include both
successful and unmeasured cases, `gaps` omission, no-witness refusal, `usage`
errors for invalid flag combinations, existing-target refusal for files and
links, and no modification of existing fixtures. Tests cover `-out` report
coexistence, same-target rejection, fixture serialization with non-empty unique
names, and JSON/text error output with the specified codes
(`usage`, `output-exists`, `no-witnesses` and `stale-preview`) and exit
statuses. Tests prove a witness report hash mismatch creates no fixture file
and a report destination cannot overwrite the spec or fixtures. Documentation
continues to state that fixture
verification is sample evidence, not an equivalence proof;
`docs/trace.md`, `docs/verify.md`, `docs/mapping.md`, the extension README and
agent skills explain the new option and explicit fixture-selection workflow.
Any report schema change has additive compatibility tests for the CLI,
playground and extension; agent skills and their mirrors are updated.

### M3 — Bring lint findings into the editor

**Status:** In progress; implementation is complete, no release assigned.
**Target release:** Not assigned.

Offer VS Code Problems-panel diagnostics for lint findings that can be mapped
to an exact source range.

- Map finding paths to source ranges without changing source text. Preserve
  JSONC comments, BOM and CRLF offsets; handle arrays and escaped keys.
- Map `related` locations when they identify a source and exact range;
  otherwise keep them in the Webview. Findings inside escaped JSON strings are
  diagnostic only when their nested path can be mapped exactly.
- Use a source-token scanner consistent with golt's JSON/JSONC behavior rather
  than trusting the editor's JSON parser. If a location is ambiguous, keep the
  finding in the Webview and do not invent a range.
- Make diagnostics navigable and retain the current Webview report as the
  complete view.
- Clear or refresh diagnostics on document edits, a new report, document close
  and workspace changes. Keep diagnostics scoped correctly in multi-root
  workspaces.

**Exit criteria:** Tests verify correct ranges for nested objects, arrays,
escaped keys, duplicate keys, embedded JSON, JSONC comments, BOM and CRLF, plus
safe fallback for unresolved locations. Tests cover primary `Location` and
resolvable `Related` locations; unresolved related paths remain in the Webview.
Unit tests cover range mapping;
extension lifecycle tests cover diagnostic creation, refresh and cleanup.
Use a documented local VS Code extension-host smoke test for Problems-panel
rendering; keep automated CI on the existing zero-dependency `node --test`
suite. Adding an extension-host test dependency requires an explicit roadmap
revision and CI/development documentation update.

### M4 — Make review evidence portable

**Status:** In progress; implementation is complete, no release assigned.
**Target release:** Not assigned.

Make it easier for a human or AI agent to share a review result and reproduce
the evidence behind it.

- This is a **full review evidence bundle**, not a verification-only bundle.
  Include lint and trace reports when run, the Optimize/Lift proposal when
  applicable, and the verification report. Record each report's schema version
  and whether it was run; include coverage limitations such as `unmeasured`,
  uncovered rules and one-run trace scope.
- Add a CLI-owned `goltreview` command that generates reports from explicit
  inputs and assembles the bundle; it does not accept arbitrary pre-generated
  report files. Require `-source <spec-or-table>` and `-bundle-out <path>`.
  Lint the source every run; run trace only when `-input <document>` is
  supplied; run before/after verification only when both `-before` and
  `-after` are supplied; and produce an Optimize or Lift proposal only when
  exactly one of `-optimize` or `-lift` is selected. `-before` and `-after`
  must be supplied together. A proposal requires `-source` to be a chainr spec;
  a proposal's own verification is the verification evidence for that
  proposal, and `-before`/`-after` cannot be combined with either proposal
  mode. Trace needs no fixtures; before/after verification and proposals
  require a non-empty `-fixtures <file-or-dir>`. Reports not requested are
  marked `notRun` with a reason, not omitted or represented as successful. The
  CLI validates its generated reports and their input identities before
  writing the bundle, and refuses an existing `-bundle-out` target.
- The new command follows repository CLI conventions: `-version`,
  `-error-format text|json`, shared `internal/errorreport` codes and documented
  exit statuses. Provide `goltreview -validate-bundle <path>` as a standalone
  validation mode; it accepts no report-generation inputs. It validates schema
  versions, hash syntax and consistency between bundle identities and embedded
  reports, and consistency between gates and their fixture evidence. If
  payloads are included, recompute their content hashes; without payloads,
  validation cannot prove source/fixture contents or producer authenticity.
  Validation failure returns stable `invalid-bundle` (exit 1), with text output
  by default and structured JSON under `-error-format json`. Add
  `invalid-bundle` under the shared stable error-code rule above.
- The VS Code extension and agents consume the same versioned bundle contract.
  The extension invokes `goltreview -validate-bundle` before displaying or
  importing a bundle; JavaScript handles presentation, not a second validation
  implementation. The browser playground is not a bundle consumer in M4: it
  has no CLI process or filesystem, and will not reimplement bundle validation
  in JavaScript. Playground bundle import/display is deferred to a later
  milestone.
- Reuse `goltverify` hash semantics: SHA-256 over canonical program documents
  and the canonical sorted fixture list. Document that these hashes can detect
  content/report mismatch or staleness, but do not authenticate who produced
  the bundle. Include tool versions, fixture count, per-fixture results, gate
  and any Lift `adoptionBlock`; do not store a gate label without its evidence.
- Serialize deterministically. Never include absolute paths, usernames or
  machine names. Exclude source and fixture names by default; retaining either
  requires explicit user choice and the corresponding `sourceNamesIncluded` or
  `fixtureNamesIncluded` marker.
- Exclude source and fixture payloads by default. Payload inclusion requires
  explicit user consent and a `payloadIncluded` marker. Payload inclusion does
  not require fixture names: the two choices are independent, and generated
  fixture IDs remain in use unless names are separately enabled.

**Exit criteria:** `goltreview` generates and validates bundles from the
specified source, input, fixtures and optional comparison/proposal inputs; its
standalone validation mode works without the extension and checks the same
schema, identity and evidence invariants as generation. Tests cover paired
`-before`/`-after` validation, proposal/source and fixture requirements,
mutually exclusive modes, `notRun` reports, existing bundle-target refusal,
invalid-bundle behavior and text/JSON errors. Add `goltreview` to
`.github/workflows/ci.yml` build list; `.github/workflows/release.yml` build,
package and smoke-test command lists; the README install instructions;
`AGENTS.md` command and documentation maps; and canonical/mirrored skill
command references. Register `invalid-bundle` under the shared stable
error-code rule. Follow CLI `-version` and `-error-format` conventions and test
both. Add
`goltreview` to `plugins/vscode-golt/src/cli.js` command discovery and the
plugin README's `golt.cliDirectory` requirements. Raise and test the extension's
minimum supported CLI version, and cover command discovery, invocation of
`-validate-bundle` and bundle compatibility in plugin tests and docs. Do not
list the playground as an M4 bundle consumer.
Tests prove deterministic output, hash and schema validation, privacy defaults,
source/fixture-name redaction, each of `sourceNamesIncluded`,
`fixtureNamesIncluded` and `payloadIncluded`, and faithful preservation of
`verified`, `mismatch` and `unverified` evidence. Tests verify payload
inclusion with fixture names still redacted. The bundle contains the reports
and coverage caveats needed to reproduce a full review. Update the CLI
reference, bundle schema documentation, relevant lint/trace/verify/optimize/lift
docs, extension consumer and canonical/mirrored agent skills. The playground
does not consume bundles in M4.

## Continuing quality gates

These are release requirements for every milestone, not separate feature
projects:

- The CLI remains the authority for transformation semantics, verification and
  candidate writes.
- Unsupported JOLT behavior is refused or documented; no silent fallback or
  invented DSL extension is introduced.
- Adoption never overwrites a source transformation; candidate writes remain
  explicit, fixture-gated and performed only through `goltverify -out`.
- Other exports (including witness fixture files and review bundles) require an
  explicit CLI request, are written by the CLI rather than the extension, and
  refuse to overwrite existing targets. Witness export never changes a user's
  existing fixture file.
- Changes preserve number literals and member order wherever strict
  verification or candidate review depends on them.
- Keep JOLT compatibility fixes in the differential corpus and semantics
  contract; they do not wait for a feature milestone.
- Preserve bounded behavior on large inputs: every quadratic review operation
  has a deterministic work limit and a documented fallback.
- Update report consumers and skill mirrors whenever CLI reports or workflows
  change; raise the extension's minimum CLI version when compatibility requires
  it.
- Run the focused tests for each change, the plugin's real-CLI suite, and the
  repository CI checks before release.

## Deliberate boundaries

- `verified` means the programs matched on the supplied fixtures. This roadmap
  does not promise formal equivalence over every possible JSON document.
- Mapping tables remain a deliberately smaller authoring language than JOLT;
  unsupported transformations stay as chainr specs.
- Full compatibility with reflective Java custom transforms is out of scope.
- Hashes in a review bundle identify content; the bundle is not signed and
  provides no producer identity or authenticity guarantee.
- Compatibility fixes are handled through the differential corpus and
  `docs/semantics.md`; they are not deferred to a feature milestone.
- A 1.0 release is not scheduled by this roadmap; completing M1–M4 does not
  itself imply 1.0 readiness.
- Trace and witness reports must distinguish measured evidence from
  unsupported or unmeasured behavior rather than claiming complete lineage or
  reachability.
