# golt JSON Transformation for VS Code

A local, read-only review surface for JOLT JSON transformations (mapping tables and chainr specs). The extension is a
thin client over the installed `golt` CLI: it runs `goltlint`, `golttrace` and
`goltverify`, renders their JSON reports in a Webview, displays review evidence
bundles validated by `goltreview -validate-bundle`, and offers to write a
verified optimize or lift candidate or new witness fixtures only after explicit
confirmation. The CLI stays the single source of transformation semantics,
bundle validation and adoption gates.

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
  `golt.cliDirectory`. The needed commands are `goltlint`, `golttrace`,
  `goltverify` and `goltreview`.
- The CLI version is checked on every workflow and before a review bundle is
  validated. A local build that answers `-version` with `dev` is refused,
  because the extension cannot prove which report and gate contract it
  implements. Install a tagged release or build with a stamped version. Older
  releases, including those that predate candidate preview preconditions or the
  `goltreview` command, are refused with `cli-version-too-old` or
  `cli-not-found` before any preview, candidate write or bundle validation.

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
| `golt: Open Review Bundle` | Validate a review evidence bundle with `goltreview -validate-bundle` and display its reports, coverage caveats and privacy markers in a read-only Webview. |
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

## Opening a review bundle

`golt: Open Review Bundle` displays a portable review evidence bundle created by
`goltreview`. It is available from the Command Palette and accepts a path from a
file picker; when invoked with a file resource or with an active JSON editor it
uses that file directly. Unsaved changes in the selected file are saved or the
command is cancelled before validation, matching the other commands.

1. The extension resolves `goltreview` and checks its version, then runs
   `goltreview -validate-bundle <path> -error-format json` on the exact file.
   JavaScript does not implement a second validation: it only parses the JSON
   that the CLI validated and checks that the bundle's `schemaVersion` is the
   version this extension knows how to render.
2. An `invalid-bundle` failure or an unsupported bundle schema is shown as an
   error and the Webview is left unchanged; the selected file is never modified.
3. A valid bundle is rendered read-only: generator and tool versions, the
   bundle hash, privacy markers, source and optional before/after identity,
   recorded fixtures, each of the lint, trace, fixture comparison, optimize and
   lift report slots with `notRun` reasons, trace and verification coverage
   caveats (including `unmeasured` input and uncovered lookup entries), and the
   raw JSON as validated by `goltreview`.

A privacy marker of `included` is displayed when the bundle retains source
names, fixture names or payloads; those fields are excluded by default and are
included only when the bundle was generated with explicit consent. Bundle
hashes detect content mismatches or stale reports; they do not authenticate who
produced the bundle, and the Webview states that limit. Opening or displaying a
bundle never writes files and never imports the bundle into the workspace.
The browser playground is not a bundle consumer: it has no CLI process or
filesystem and does not reimplement bundle validation in JavaScript.

## Settings

| Setting | Default | Meaning |
| --- | --- | --- |
| `golt.cliDirectory` | empty | Directory that contains `goltlint`, `golttrace`, `goltverify` and `goltreview`. Leave empty to resolve them from `PATH`. |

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

## Problems diagnostics

`golt: Review Transformation` also publishes lint findings to the editor's
Problems panel under the `golt` source. The Webview report stays the complete
view: diagnostics are an additional, read-only navigation aid and never edit or
rewrite the source file.

- Finding paths are mapped to source ranges with a source-token scanner that
  follows golt's JSON/JSONC rules, not the editor's JSON parser. JSONC comments,
  a leading BOM and CRLF line endings keep their original offsets; because the
  editor buffer drops a leading BOM, first-line diagnostic columns start at the
  first visible character. Arrays, quoted keys and members nested inside
  escaped JSON strings map to their exact token ranges.
- `related` locations are mapped only when the finding names the same source
  path and the related path resolves to an exact range; other related locations
  stay in the Webview. Findings inside escaped JSON strings also appear in
  Problems only when the nested path maps exactly.
- Findings whose path cannot be resolved in the source (for example a finding
  reported at the root or a path that only exists after transformation) and
  ambiguous locations such as duplicate object member names are not turned into
  diagnostics; no range is guessed and the finding stays in the Webview.
- For a wrapped spec, finding paths are resolved against the top-level
  `conversionRules` array inside the wrapper file.
- Error findings are published as Errors and other findings as Warnings, each
  with the `golt` source, the finding code and the finding message.

Diagnostics follow the report lifecycle: a new report replaces that source's
diagnostics, and a report with no mappable findings or a failed lint step clears
them. A report describes the file as the workflow read it, so if the source
changes on disk while the workflow runs, the report is still shown in the
Webview but its diagnostics are cleared rather than published against the newer
text. Editing or closing the document or removing its workspace folder while a
run is in flight cancels that run's diagnostics; the completed report is still
shown in the Webview. A newer run for the same source supersedes an older one so
an older run finishing late can neither overwrite the newer Webview report nor
publish or clear its diagnostics. A stale preview refresh snapshots the source
only after saving unsaved editor
changes. Rendering a preview, cancelling a preview or adopting a candidate never
republishes cleared diagnostics, and a workflow that fails, before or after a
previous report, clears that source's diagnostics. Editing or closing a source
document clears its diagnostics without touching other files,
workspace-folder changes clear diagnostics outside the remaining folders (each
root stays scoped to its own files), and deactivating the extension clears all
diagnostics.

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
changed-candidate refusal, candidate writes, bundle generation and validation,
and Problems diagnostics; they skip the tag case when the tag is not available
and skip when `go` is not on `PATH`. The unit tests cover missing tools, unknown
or old CLI versions, CLI failures, unverified gates, lift adoption blocks,
source and fixtures overwrite refusal, changed-candidate refusal, witness
report generation and confirmation, witness export refusals, bundle validation
invocation and refusal of tampered or older bundles, bundle rendering and
escaping, unsaved editor changes, companion discovery, temporary fixture
staging, exact JSON previews, report escaping, lint path-to-range mapping
(nested objects, arrays, escaped keys, duplicate keys, embedded JSON, JSONC
comments, BOM, CRLF and unresolved fallback) and the diagnostic lifecycle
(creation, replacement, edit/close cleanup, multi-root scoping and deactivation).

To run the extension from a checkout, open the `plugins/vscode-golt` folder in
VS Code and start the Extension Development Host (`F5`). To package a `.vsix`
for local installation, use `npx @vscode/vsce package` from this directory
(require network access for `vsce`) and install the archive with
`code --install-extension vscode-golt-0.2.0.vsix`. Do not commit a packaged
`.vsix` or `node_modules`.

### Local Problems-panel smoke test

Automated CI stays on `node --test`; verify Problems-panel rendering locally in
an extension host:

1. Build a stamped local CLI that the extension accepts (a `dev` build is
   refused), for example
   `go build -ldflags "-X github.com/emmansun/golt/internal/buildinfo.Version=v0.8.0" -o <dir> ./cmd/goltlint ./cmd/golttrace ./cmd/goltverify ./cmd/goltreview`
   from the repository root, and set `golt.cliDirectory` to `<dir>`.
2. Open `plugins/vscode-golt` in VS Code and start the Extension Development
   Host (`F5`).
3. In the Extension Development Host open a folder containing a spec such as
   `[{"operation":"bogus","spec":{}}]` and an `input.json`, then run
   `golt: Review Transformation` on the spec.
4. Confirm the Problems panel lists `golt` diagnostics with the finding code
   and message, clicking one jumps to the exact key or array element, and a
   JSONC spec with comments or CRLF keeps its line positions. A finding that
   cannot be mapped appears only in the Webview report.
5. Edit the document and confirm its diagnostics clear; run the command again
   to refresh them, and confirm diagnostics from another reviewed file are not
   affected.

The `.github/workflows/vsix.yml` workflow runs the full extension test suite
(including the Go-built CLI integration tests) and packages the VSIX when
`plugins/vscode-golt/**` changes are pushed to `main`, on pull requests, on
manual runs, and when `release.yml` calls it. It fails on test or packaging
errors, verifies the VSIX contains the runtime files (including `src/bundle.js`,
`src/diff.js` and `src/diagnostics.js`) and no tests or dependencies, installs
the VSIX into
a downloaded VS Code CLI as a smoke test, and uploads the archive as a workflow
artifact. `release.yml`
publishes that same VSIX alongside the CLI archives and `SHA256SUMS`.

## Scope

- The extension renders reports; it does not apply lint suggestions or edit
  transformation files in place. Problems diagnostics are read-only and only
  mark findings that map exactly to source ranges; unmapped or ambiguous
  findings stay in the Webview report.
- Review bundles are validated only by `goltreview -validate-bundle`; the
  extension presents the validated JSON read-only and never writes, signs or
  imports a bundle. Bundle hashes detect content mismatches or staleness and do
  not authenticate who produced the bundle. The browser playground does not
  consume review bundles.
- `goltlint` has no `-error-format json` flag; the shared CLI contract handles
  its report on exit code 1 and its text stderr on failures.
- `goltverify -optimize` and `-lift` require a chainr spec; selecting a mapping
  table is refused before any CLI runs.
- The extension only ever reports `verified` on the supplied fixtures and shows
  the evidence caveat next to every gate.
