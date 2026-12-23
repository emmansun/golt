# golt JSON Transformation for VS Code

A local, read-only review surface for JOLT JSON transformations (mapping tables and chainr specs). The extension is a
thin client over the installed `golt` CLI: it runs `goltlint`, `golttrace` and
`goltverify`, renders their JSON reports in a Webview, and offers to write a
verified optimize or lift candidate or new witness fixtures only after explicit
confirmation. The CLI stays the single source of transformation semantics and
adoption gates.

The extension is an MVP. It does not bundle, download or replace the CLI, and
it does not add syntax or behavior to mapping tables or chainr specs.

## VS Code and Qoder

- **VS Code**: download `vscode-golt-<version>.vsix` from the latest
  [GitHub Release](https://github.com/emmansun/golt/releases) (verify it with
  the release's `SHA256SUMS`), install it, and run the `golt: ...` commands
  from the Command Palette or a JSON file's context menu.
- **Qoder IDE**: Qoder IDE is VS Code-based and can install the same `.vsix`
  through its extension view (Install from VSIX) or its bundled VS Code CLI,
  for example `"%LOCALAPPDATA%\Programs\QoderCN\bin\code.cmd"
  --install-extension vscode-golt-0.2.0.vsix`. The extension uses only standard
  VS Code APIs (commands, workspace documents, dialogs and Webview), so the
  same commands, report view and adoption flow are available in Qoder IDE.
  Qoder's **Plugins** panel itself packages Skills, MCP servers and Agents; use
  the VS Code extension management entry for this `.vsix`.
- **Qoder Agent Skill**: as an alternative without the extension, opening this
  repository in Qoder makes `.qoder/skills/golt-review/SKILL.md` available to
  the agent. For another project, copy that directory to
  `<project>/.qoder/skills/golt-review/` or `~/.qoder-cn/skills/golt-review/`.
  It drives the same CLI commands and gates.
- All paths require golt CLI `v0.8.0` or later.

## Requirements

- golt CLI `v0.8.0` or later on `PATH`, or a directory with the binaries set in
  `golt.cliDirectory`. The needed commands are `goltlint`, `golttrace` and
  `goltverify`.
- The CLI version is checked on every workflow. A local build that answers
  `-version` with `dev` is refused, because the extension cannot prove which
  report and gate contract it implements. Install a tagged release or build
  with a stamped version. Candidate preview and adoption also require `v0.8.0`
  or later because they pass the `-expect-before-hash`, `-expect-after-hash` and
  `-expect-fixtures-hash` preconditions; older releases are refused with
  `cli-version-too-old` before any preview or candidate write.

Install the CLI once from the repository README, then install the extension.

## Commands

The commands are available from the Command Palette, the Explorer context menu and
the editor context menu. The one-click commands use the right-clicked file or the
active JSON editor directly, and discover conventional companion files beside
the source so that the usual review, optimize and lift runs need no dialogs.

| Command | What it does |
| --- | --- |
| `golt: Review Transformation` | Lint the mapping table or chainr spec; trace the discovered input document with `golttrace`; compare against a discovered baseline when baseline and fixture inputs are both present. |
| `golt: Optimize Chainr Spec` | Run `goltverify -optimize` on a chainr spec with discovered fixtures and show the proposal, passes and strict verification gate. |
| `golt: Lift Chainr Spec to Mapping Table` | Run `goltverify -lift` on a chainr spec with discovered fixtures and show the proposal, rejections, metadata and strict verification gate. |
| `golt: Save Witness Fixtures for Uncovered Rules` | Run `golttrace -witness` on a chainr spec, suggest `<source-stem>.witnesses.json` beside the source, and after choosing a new path and confirming, have the CLI write only the reported witnesses as a fixture file. |
| `golt: ... (Choose Inputs...)` / `(Choose Fixtures...)` | The explicit variants open the original file pickers for inputs, fixture files or directories, and baselines. |

Companion discovery is limited to files beside the source file:

- Trace input: `input.json`; if absent, the only sibling `<name> - Input.json` file.
- Fixture source, in priority order: `fixtures.json`, `<source name>.fixtures.json`, a
  `fixtures/` directory containing at least one JSON file, sibling
  `<name> - Input.json` files, or `input.json` as a single fixture.
- Baseline: `baseline.json` or `<source name>.baseline.json`. Review compares only
  when both a baseline and a fixture source are discovered.

A saved `*.witnesses.json` file is not part of companion discovery: it is never
selected automatically as a fixture source. Select it explicitly with the
`Choose Fixtures...` picker, or pass it to `goltverify -fixtures` directly.

A fixture file holds a JSON array of `{"name", "input"}` objects; a fixture
directory holds one input document per `*.json` file, named after the file without
its extension. When fixtures come from `input.json` or sibling `*- Input.json`
files, the extension stages a temporary fixture list for `goltverify` and removes
it when the workflow or adoption finishes. The input files are never modified.
Temporary spec and fixture views embed the original JSON text for values (after
comment removal), preserving number literals such as large integers and `1.0`
instead of re-encoding them through JavaScript numbers.

A JSON object with a top-level `conversionRules` array is accepted directly as a
chainr spec. The extension stages a temporary copy of that array for the CLI and
removes it when the workflow finishes; the wrapper file is never modified.
Reports keep the wrapper path, and optimize/lift adoption stages the same view
for `goltverify -out` while still refusing the wrapper file as a target.

When a selected or discovered source, input, baseline or fixture document has
unsaved editor changes, the command asks to save or cancel before reading files
from disk.

## Saving witness fixtures

`golt: Save Witness Fixtures for Uncovered Rules` turns the witnesses reported
by `golttrace -witness` into a fixture file without hand-writing inputs:

1. The command runs `golttrace -witness` on the chainr spec with the discovered
   fixture source as the covered set and shows an error if the CLI refuses it.
2. When there are no uncovered rule witnesses, it shows an information message
   with the report summary instead and writes nothing: the counts and reasons
   for `gaps` and `unmeasured` are shown, and an `unmeasured` target is not
   evidence that it is unreachable.
3. Otherwise a save dialog suggests `<source-stem>.witnesses.json` beside the
   source. The chosen path must be a new file outside the discovered fixtures
   directory: a path inside that directory is refused before the CLI runs because
   the directory fixture loader would read the exported fixture array as one
   input document, and an existing file, directory, symlink or hard link is
   refused by the CLI with `output-exists`.
4. A modal confirmation names the number of witnesses plus the summary counts
   and reasons for `witnesses`, `gaps` and `unmeasured`, and states that only
   the reported `witnesses` are written; `gaps` and `unmeasured` targets are
   never written and the source spec and existing fixtures are not modified.
5. On confirmation the extension runs `golttrace -witness-fixtures-out <path>`
   with the confirmed report's `reportHash` as `-expect-report-hash`. The CLI
   recomputes the report and compares its `reportHash` before creating the
   fixture file; the fixture array holds `{"name", "input"}` objects with
   deterministic names `witness-001`, `witness-002`, and so on in stable target
   order. If the report changed after confirmation, the CLI fails with
   `stale-preview` and creates no file. The extension then regenerates the
   report, shows the updated summary and requires a fresh confirmation;
   declining writes nothing, and when no witnesses remain it reports that and
   writes nothing.
6. After a successful write the extension compares the written report and its
   `reportHash` with the confirmed one as a defensive guard; if they differ it
   reports the mismatch and asks you to review the file and generate the
   witness fixtures again.
7. The success message shows the saved path, a `goltverify -fixtures "<path>"`
   example and the `Choose Fixtures...` picker as the explicit way to select the
   file.

The extension itself never writes the fixture file: only the CLI does after the
confirmation. A witness fixture is sample evidence for the rule it targets, not
an equivalence proof.

## Settings

| Setting | Default | Meaning |
| --- | --- | --- |
| `golt.cliDirectory` | empty | Directory that contains `goltlint`, `golttrace` and `goltverify`. Leave empty to resolve them from `PATH`. |

## Reading the report

The report is read-only and rendered from the CLI's JSON reports:

- **Lint**: findings, suggestions, duplicates and the largest subtrees.
  `goltlint` exits 1 when it reports error findings or non-intentional
  duplicates; the JSON report is still rendered.
- **Trace and coverage**: unmatched input, unused business rules, unresolved
  writes and lookup table entry coverage for the one traced input. Coverage
  describes that run only: an unlisted path or rule is not proven reachable or
  unreachable.
- **Fixture comparison**: `goltverify` gate (`verified`, `mismatch` or
  `unverified`), the fixture count, per-fixture differences and failures, and
  the input hashes.
- **Optimize proposal**: step and byte stats, every pass result, whether a
  candidate exists, and the strict verification gate.
- **Lift proposal**: liftability, per-step rule counts, rejections, recoverable
  and unrecoverable metadata, any `adoptionBlock`, and the strict verification
  gate.

A `verified` gate means the two programs produced the same output on the
supplied fixtures. It is sample evidence on those inputs, never a proof that
the programs are equivalent on every input. Reports rendered by the extension
state that limit.

## Adoption

The Adopt button is enabled only when the report's own data satisfies both
gates:

- optimize: a candidate exists, at least one fixture was compared, and the
  fixture gate is `verified`;
- lift: the proposal is liftable with a candidate, at least one fixture was
  compared, the fixture gate is `verified`, and the proposal has no
  `adoptionBlock`.

With no fixtures the gate is `unverified` and adoption stays blocked.

Clicking Adopt does not write a candidate into the workspace. It runs
`goltverify -optimize|-lift -out <temporary path>` with the same gates into a
disposable directory, passing the report's canonical `beforeHash`, `afterHash`
and `fixturesHash` as `-expect-before-hash`, `-expect-after-hash` and
`-expect-fixtures-hash`, reads the exact candidate bytes back, removes the
temporary output, and replaces the Adopt button with a candidate preview:

- **Changed locations** (Optimize only): the JSON path of every added,
  removed, changed, reordered or type-changed value, with the before and after
  values.
- **Lift proposal summary** (Lift): step statuses, rule count, `rejections`,
  `metadata` and `adoptionBlock`, labeled as a cross-format rewrite. Lift does
  not show a structural diff; a root-level `type-changed` is not presented as
  a useful comparison.
- **Diff** (Optimize) or **Cross-format line diff** (Lift): a line diff between
  the pretty-printed source and candidate. For Lift the view states that a
  chainr spec is compared with a mapping table and implies no one-to-one rule
  correspondence. Above 4,000,000 line-pair cells the preview discloses a
  `whole-file replacement` fallback that lists every source line as removed
  and every candidate line as added instead of computing a minimal diff.
- **Exact candidate JSON**: the candidate text exactly as `goltverify -out`
  wrote it.
- **Adopt candidate as new file...** asks for a new file path and a modal
  confirmation, then runs `goltverify -out` again before writing.
- **Cancel preview** discards the preview and restores the report; no file or
  fixture changes.

For a wrapped source, the preview states that rules were extracted from the
wrapper and compares only the top-level `conversionRules` array, never the
wrapper object. If either side contains duplicate object member names, the
entire preview is rejected with a `duplicate-key` error and a blocking view is
shown with no adoption action; an older preview is never left actionable. The
preview and diff are built from raw JSON tokens, not by parsing and
re-serializing through JavaScript, so object member order and number literals
such as `9007199254740993` and `1.0` stay exactly as the CLI wrote them.

Confirming a preview re-runs the gated `goltverify -optimize|-lift -out` check
against the current source spec and fixtures with the same hash preconditions,
so an old report is not trusted on its own. Formatting or comment-only edits
that preserve the canonical documents do not stale the preview; a changed
source, candidate or fixture list makes `goltverify` fail with `stale-preview`.
On that error the preview is discarded, the complete Optimize or Lift
comparison is rerun, the refreshed preview is shown and a fresh confirmation
is required before any write. Before writing the chosen target it compares the
fresh candidate bytes with the previewed candidate; if the candidate changed
after the preview, nothing is written, the stale preview is discarded, and the
report asks for a new preview. After `goltverify -out` writes the target, the
extension reads it back and compares the bytes with the preview again; if an
external change raced the write, it reports a `candidate-changed` error,
leaves the mismatched file at the target for inspection instead of succeeding
silently, discards the stale preview, and asks for a new preview. If fresh
verification fails, no fixtures are
available, or the report data is incomplete, the candidate is not written and
the source file and fixtures stay unchanged. The extension never overwrites
the source transformation, never re-encodes the candidate in JavaScript, and
never writes files itself; only `goltverify -out` performs the gate check and
the write, and only `golttrace -witness-fixtures-out` writes a confirmed witness
fixture file. A target path that resolves to, is a symlink or hard link to the
source file or any fixtures file, or that lands inside a fixtures directory,
is refused before the CLI runs. An existing independent output file is
replaced only after the CLI hash checks pass. Previewing or adopting a wrapped
spec stages a temporary copy of `conversionRules` for the CLI and removes it
afterwards; the wrapper file is never modified.

## Agent skills

The repository also ships a `golt-review` skill for Qoder and other agents:
`.agents/skills/golt-review/SKILL.md` (mirrored under `.claude/skills/`,
`.github/skills/` and `.qoder/skills/`). It reuses the same CLI workflow and
machine-readable reports as the extension, with the same adoption gates and
the same wording limits. The `golt` skill covers authoring and editing
transformations; `golt-review` covers reviewing, optimizing and lifting an
existing transformation with a report-driven review.

## Development

The extension has zero third-party dependencies: CommonJS JavaScript, Node's
built-in test runner, and a Webview with a nonce CSP that loads only local
media assets.

```sh
cd plugins/vscode-golt
node --test
```

The integration tests build the local CLI commands with Go and the released
`v0.7.1` CLI from its git tag, and exercise the real reports, gates, previews,
changed-candidate refusal and candidate writes; they skip the tag case when the
tag is not available and skip when `go` is not on `PATH`. The unit tests cover missing tools,
unknown or old CLI versions, CLI failures, unverified gates, lift adoption
blocks, source and fixtures overwrite refusal, changed-candidate refusal,
witness report generation and confirmation, witness export refusals, unsaved
editor changes, companion discovery, temporary fixture staging, exact JSON
previews and report escaping.

To run the extension from a checkout, open the `plugins/vscode-golt` folder in
VS Code and start the Extension Development Host (`F5`). To package a `.vsix`
for local installation, use `npx @vscode/vsce package` from this directory
(require network access for `vsce`) and install the archive with
`code --install-extension vscode-golt-0.2.0.vsix`. Do not commit a packaged
`.vsix` or `node_modules`.

The `.github/workflows/vsix.yml` workflow runs the full extension test suite
(including the Go-built CLI integration tests) and packages the VSIX when
`plugins/vscode-golt/**` changes are pushed to `main`, on pull requests, on
manual runs, and when `release.yml` calls it. It fails on test or packaging
errors, verifies the VSIX contains the runtime files (including `src/diff.js`)
and no tests or dependencies, installs the VSIX into a downloaded VS Code CLI
as a smoke test, and uploads the archive as a workflow artifact. `release.yml`
publishes that same VSIX alongside the CLI archives and `SHA256SUMS`.

## Scope

- The extension renders reports; it does not apply lint suggestions or edit
  transformation files in place.
- `goltlint` has no `-error-format json` flag; the shared CLI contract handles
  its report on exit code 1 and its text stderr on failures.
- `goltverify -optimize` and `-lift` require a chainr spec; selecting a mapping
  table is refused before any CLI runs.
- The extension only ever reports `verified` on the supplied fixtures and shows
  the evidence caveat next to every gate.
