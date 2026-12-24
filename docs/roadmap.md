# Product roadmap

## Direction

Make JSON transformation specs easier to create, maintain, test, trace and
review by both people and AI agents. The roadmap builds on the current
mapping-table compiler, review tools, playground, agent skills and
VS Code-compatible extension for VS Code and Qoder; it does not broaden JOLT
semantics or weaken verification gates.

The capability matrix marks milestones P0–P20 and product milestones M1–M4
complete ([status.md](./status.md)). M1–M4 do not continue the P numbering.
Completion of these milestones does not mean every transformation can be
expressed, every behavior can be proven, or every editor workflow is complete.

## Capability matrix

| Area | Current capability | Status against the project goal |
| --- | --- | --- |
| JOLT execution | 11 operations, 51 built-in functions and six execution strategies are implemented and covered by the compatibility corpus. | **Delivered with boundaries:** remaining deviations are documented in `docs/semantics.md`; the date functions implement a documented JSON date subset rather than all of `java.time` (S25), and reflective Java custom transforms are out of scope. |
| Creating specs | Mapping tables, templates, lookup modes, JSON Schema, CLI and browser playground support common transformations. Agent skills guide table authoring and safe edits. | **Delivered for supported shapes:** transformations outside the table language still require a chainr spec. |
| Maintaining specs | Explain, rule-level diff, graph, compose, lint, guarded suggestion application and a documented edit loop are available. | **Delivered:** these tools make changes inspectable; the user still decides whether business changes are intended. |
| Testing behavior | Fixture replay and strict before/after comparison check member order and number literals. The JOLT differential corpus checks compatibility. | **Delivered, not exhaustive:** `verified` applies only to supplied fixtures, not all possible inputs. |
| Tracing and coverage | Per-step traces, rule provenance, path observations, lookup coverage and witness generation are available. | **Partial:** path reports describe a run; hand-written spec witnesses cover uncovered rules across steps within a deterministic chain-depth, candidate and search-state budget, can be exported as fixtures through `golttrace -witness-fixtures-out`, and keep unsupported, exhausted or unattributed targets explicitly unmeasured. |
| Optimize and lift | Conservative rewrites and strict-subset lifting produce reports with fixture gates and guarded adoption. | **Bounded by design:** not every spec can be optimized or lifted; unsupported lift shapes are rejected rather than partially converted. |
| Human/AI workflow | Skills, machine-readable CLI reports, browser playground and the VS Code-compatible extension for VS Code and Qoder support authoring and review. | **Delivered under M1–M4 (`v0.8.0`):** candidate preview, editor Problems diagnostics and portable review bundles (`goltreview`) shipped; the playground does not consume bundles. |
| Business correctness | Lint, coverage and verification provide evidence for review. | **Human responsibility:** tools cannot infer unstated business intent or certify that a transformation is correct for every production case. |

## Roadmap maintenance and releases

- `status.md` records delivered capability history. This roadmap lists only the
  current capability snapshot and active or future product work. On release,
  move completed milestones into `status.md` and update this roadmap's status.
- M1–M4 shipped in **`v0.8.0`**; `v0.9.0` shipped the date stock functions as a
  documented JSON date subset (S25) and `golt.SetClock`. No active product milestone is
  scheduled. Future milestones will be added here from concrete review friction. The VSIX
  version is managed separately from the CLI version.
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

No active milestone is scheduled. M1–M4 were delivered in `v0.8.0`:

- **M1 — Finish candidate preview:** structural and line preview of Optimize and Lift
  candidates, duplicate-key refusal, bounded diff fallback, and hash-guarded adoption
  through `goltverify -expect-before-hash`, `-expect-after-hash` and
  `-expect-fixtures-hash` with the `stale-preview` error.
- **M2 — Improve evidence and coverage guidance:** deterministic witness search across
  earlier chainr steps within bounded budgets, explicit `unmeasured` reasons, a canonical
  witness `reportHash`, and guarded `golttrace -witness-fixtures-out` export with
  `output-exists`, `no-witnesses` and `stale-preview` errors.
- **M3 — Bring lint findings into the editor:** Problems-panel diagnostics for lint
  findings that map exactly to source ranges, with JSONC, BOM, CRLF and escaped-key
  handling, lifecycle cleanup and multi-root scoping.
- **M4 — Make review evidence portable:** the `review` package, `goltreview` generation
  and strict standalone validation (`invalid-bundle`), deterministic privacy-defaulted
  bundles, and the extension's read-only review bundle viewer.

Their exit criteria and delivery notes are recorded in [status.md](./status.md). The
playground remains outside the bundle consumer set.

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
- A 1.0 release is not scheduled by this roadmap; delivering M1–M4 does not
  itself imply 1.0 readiness.
- Trace and witness reports must distinguish measured evidence from
  unsupported or unmeasured behavior rather than claiming complete lineage or
  reachability.
