# AGENTS.md

This file guides AI agents working in the golt repository.

## Repository

golt is a Go implementation of JOLT JSON-to-JSON transformation, targeting
drop-in compatibility with JOLT Community Edition. The module path is
`github.com/emmansun/golt`. The library has zero third-party dependencies;
keep it that way.

Key entry points:

- Root package `golt`: `Decode`, `Chain`, `Chainr`, `Chainr.Trace`,
  `Chainr.ObservePath`, `SpecWitnesses`, `SpecWitnessesJSON`, `Registry`,
  `CanonicalJSON`, `CanonicalHash`, `Provenance`
- `mapping`: mapping table compiler (`Compile`, `CompileJSON`, `Chain`,
  `ChainJSON`), fragment composition (`Compose`, `ComposeJSON`), review views
  (`Explain`, `Diff`, `Witnesses`, `AffectedFixtures`, `Graph`), fixture replay
  (`RunFixtures`, `RunFixturesJSON`, `RunChainFixtureInputs`) and structured
  errors (`Error`, `AsError`)
- `lint`: spec and document checks (`Check`, `CheckSpec`, `CheckTable`,
  `CheckDocument`) with structured `replace` and `replace-function`
  suggestions, source digests and suggestion application on the original JSON
  text (`Apply`, `ApplyOptions`, `SuggestionRef`, `ApplyReport`)
- `verify`: strict behaviour comparison of two compiled programs over fixtures
  (`CompileSpecJSON`, `CompileSpecValue`, `CompileTableJSON`,
  `CompileTableValue`, `Compare`, `CompareJSON`, `SortFixtures`,
  `HashFixtures`), with object member order and number literals significant
  and a gate of `verified`, `mismatch` or `unverified`
- `review`: portable review evidence bundles (`Build`, `Encode`, `Validate`):
  one deterministic JSON document with the lint report, an optional one-run
  trace, an optional before/after verification or Optimize/Lift proposal with
  its verification, fixtures, `notRun` report slots with reasons and coverage
  caveats; source and fixture names and payloads are excluded by default
  behind `sourceNamesIncluded`, `fixtureNamesIncluded` and `payloadIncluded`;
  reuses the `verify` hashes, which detect mismatch or staleness and never
  authenticate the producer
- `optimize`: conservative chainr spec rewrite proposals (`Propose`, `ProposeJSON`),
  reporting applied, candidate and skipped forms with step and byte stats and an unapplied
  candidate spec; adoption is gated by `verify` over fixtures
- `lift`: strict lift of legacy chainr specs to mapping tables (`Propose`, `ProposeJSON`),
  recognizing the shapes the mapping compiler emits (a spec generated from a table is
  always recognized) and rejecting everything else with reason codes; no partial lift and
  no raw pass-through, adoption is gated by `verify` over fixtures and can be refused by an
  `adoptionBlock` for a known behaviour difference
- `cmd/goltmap`: compile a mapping table, compose fragments, run over a document,
  or review or replay a table (`-explain`, `-graph`, `-before`/`-after`,
  `-witness`, `-fixtures`)
- `cmd/golttrace`: run a chain or table and write the trace/coverage report;
  `-path` reports the events that touched one document path of that run,
  `-spec` with `-witness` (or `-fixtures`) reports minimal inputs for uncovered
  rules, searching earlier steps deterministically within a chain-depth,
  candidate and search-state budget, and `-witness-fixtures-out` writes only the
  reported witnesses as a new fixture file outside a `-fixtures` directory after
  checking an optional `-expect-report-hash` precondition (`stale-preview`, exit
  1, with no file on mismatch); witness-mode `-out` never overwrites `-spec`
  or `-fixtures`
- `cmd/goltlint`: check specs, tables and documents and write the lint report
- `cmd/goltverify`: compare a before and an after program over fixtures
  (`-before`, `-after`, `-fixtures`, `-fail-on-mismatch`) and report the gate;
  `-optimize -spec S` proposes conservative spec rewrites and verifies the candidate
  (`-fixtures`, `-out`, `-fail-on-unverified`); `-lift -spec S` proposes a mapping
  table for a compiled chainr spec and verifies the candidate table
- `cmd/goltreview`: generate a portable review evidence bundle from explicit
  inputs (`-source`, `-bundle-out`, optional `-input`, paired `-before`/`-after`,
  non-empty `-fixtures` for verification or proposals, exactly one of
  `-optimize` or `-lift`, and the privacy flags), refuse an existing bundle
  target, and validate an existing bundle with `-validate-bundle <path>` without
  generation inputs; validation failures report `invalid-bundle` (exit 1)
- `cmd/goltdiff`: differential corpus runner over `testdata/`
- `cmd/goltwasm` and `web/`: browser playground; its Optimize and Lift tabs call the
  same `verify`, `optimize` and `lift` wrappers as `goltverify`
- `plugins/vscode-golt/`: zero-dependency VS Code extension that renders the CLI JSON
  reports, validates and displays review evidence bundles through
  `goltreview -validate-bundle` (JavaScript handles presentation, not a second
  validation), adopts verified optimize or lift candidates through `goltverify -out`
  and saves confirmed witness fixtures through `golttrace -witness-fixtures-out`
  with the confirmed report's `reportHash` as `-expect-report-hash`; its
  tests run with Node's built-in test runner
- `internal/`: operations, document model, modifier functions, path elements,
  trace recorder, shared fixture loading (`internal/fixtureio`) and the golden
  harness

## Ground rules

- Do not invent JOLT DSL extensions and do not silently accept a spec JOLT
  would refuse. The compatibility contract is in `docs/semantics.md`.
- Keep semantics compatibility with the corpus in `testdata/`. A behavior
  change needs a test that measures it.
- Preserve member order and number literals (`json.Number` in the document
  model); do not route documents through JavaScript or another JSON parser
  when preserving them matters.
- Code, comments and documentation are in English, written in the existing
  plain explanatory style. Explain why, not what.
- Never put internal or customer project names, company names or private
  payloads in this repository. Use generic names such as `order`, `items`,
  `currency`.
- Keep public API promises aligned with the versioning section of `README.md`:
  additions to exported capabilities follow the documented rules, and existing
  signatures stay stable.
- Do not commit build artifacts (`web/golt.wasm*`, `web/wasm_exec.js`, `*.exe`,
  `target/`, `build/`, `*.vsix`, `node_modules/`); they are ignored locally.

## Commands

Run from the repository root.

```sh
gofmt -l .                                   # must print nothing
go vet ./...
go test -count=1 ./...
go test -run '^$' -bench . -benchtime=10x ./...   # keep benchmarks running
go build ./cmd/goltdiff ./cmd/goltmap ./cmd/golttrace ./cmd/goltlint ./cmd/goltverify ./cmd/goltreview
go run ./cmd/goltdiff                            # differential corpus
(cd plugins/vscode-golt && node --test)          # extension unit and real-CLI tests
```

The differential corpus should report 250 records, 250 pass, 0 mismatch,
0 unimplemented. `go test -race ./...` needs CGO and a C toolchain; CI runs it
on Linux. On Windows without gcc, note that it was skipped and rely on CI.

Playground build and example check:

```sh
GOOS=js GOARCH=wasm go build -trimpath -o web/golt.wasm ./cmd/goltwasm
cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" web/wasm_exec.js
gzip -9 -k -f web/golt.wasm
node tools/checkplayground/check-examples.js web/golt.wasm
```

Every example in `web/examples.js` must run. Mapping examples go through
`goltCompileTable` first, and every trace must agree with the transform. Spec
examples also go through `goltOptimize` and `goltLift`, and the check asserts
that the verify, optimize and lift exports keep number literals as text and
gate candidates on the fixtures.

## Writing transformations

When the task is to review, optimize or lift an existing transformation,
follow `.agents/skills/golt-review/SKILL.md`: it reuses the same CLI JSON
reports and adoption rules as the VS Code extension, reports a gate only as
verified on the supplied fixtures, and blocks adoption without fixtures or
with a lift `adoptionBlock`. A review result can be shared as a portable
review evidence bundle built and validated with `goltreview` (see
`docs/review.md`); source and fixture names and payloads stay excluded unless
explicitly requested.

When the task is to author or debug a JSON transformation rather than modify
the library, follow the project skill at `.agents/skills/golt/SKILL.md`. When
the user starts from a natural-language goal and input/output samples instead
of a complete spec, use its guided authoring workflow: collect the goal and
samples, ask about output-changing ambiguities, summarize rules and assumptions
for explicit confirmation, choose a mapping table or a chainr spec, then compile,
lint, trace and verify with the CLI. Each
skill is copied to `.claude/skills/`, `.github/skills/` and `.qoder/skills/`
for the agents that read those paths; edit the `.agents` copy, refresh the
three copies, and CI checks that they match:

1. Prefer a mapping table for copies, functions, defaults, drops and lookups.
2. Compile with `goltmap`; fix every `mapping:` error before running input.
3. Run `goltlint` over the table or spec; fix every error and review warnings
   such as escaped JSON before proceeding. When a finding carries a suggestion,
   `goltlint -apply -out fixed.json` applies them on the original text without
   touching the input; review any `skipped` entries and move the edited file
   over the source only after the lint rerun is clean.
4. Verify with `golttrace` and treat `unmatchedInput`, unused business rules,
   unused lookup entries and unresolved writes as findings, not noise. For a
   hand written chainr spec, `golttrace -spec spec.json -witness -fixtures
   fixtures/ -text` proposes traced inputs for uncovered rules, searching
   earlier steps deterministically within a chain-depth, candidate and
   search-state budget, and lists unsupported paths, missing earlier-step
   mappings, exhausted searches and steps without rule attribution as
   `unmeasured` with a reason (not a claim that they are unreachable).
   `-witness-fixtures-out <path>` saves only the reported witnesses as a new
   fixture file that `goltverify -fixtures` accepts; an existing destination is
   refused with `output-exists`, a destination inside a `-fixtures` directory is
   refused with `usage`, and an empty witness set writes no file and fails with
   `no-witnesses`. Pass the confirmed report's `reportHash` as
   `-expect-report-hash <reportHash>` to compare it before the fixture file is
   created: a mismatch fails with `stale-preview` (exit 1), writes no fixture
   file, and still writes the current report so it can be reviewed and
   confirmed again. In witness mode `-out` must not resolve to `-spec`,
   `-fixtures` or `-witness-fixtures-out`, lie inside a `-fixtures` directory, or
   resolve to the same file as an entry of that directory (`usage`, exit 2).
   `golttrace -path` shows which steps wrote,
   changed or failed to write one path in a traced run, describing that run only
   and not a complete lineage of the final value.
5. When editing an existing transformation, follow the safe edit protocol in
   `docs/editing.md`: read it with `goltmap -explain -text` and `-graph mermaid`
   when relations are unclear, edit the table (not a table-generated spec), diff
   with `goltmap -before old.json -after table.json`, check the behaviour
   change with `goltverify -before old.json -after table.json -fixtures
   fixtures/` (verified on those fixtures, not an equivalence proof), replay
   fixtures with `-fixtures`, use `-witness` to fill coverage gaps, then lint,
   trace and report the business rule changes and coverage gaps. For a hand-written
   chainr spec, `goltverify -optimize -spec spec.json -fixtures fixtures/ -out
   candidate.json` proposes conservative rewrites (empty identity steps, adjacent literal
   `remove`/`default` steps, repeated stock lookup dispatch) and verifies the candidate
   strictly on those fixtures; review every pass result, adopt only a verified candidate
   and report it as verified on those fixtures (never equivalent), and never adopt on
   byte savings alone. `-out` writes neither an optimized nor a lifted candidate unless
   the verification gate is `verified`. When a legacy hand-written chainr spec uses only
   the shapes a mapping table compiles to (a spec generated from a table is the canonical
   case), `goltverify -lift -spec spec.json -fixtures fixtures/ -out table.json` proposes
   the equivalent mapping table; lifting is a strict subset with no partial lift and no
   raw pass-through, so a rejections list means the spec stays a chainr spec, and a lifted
   candidate is adopted only after the strict verification passes on non-empty fixtures.
   Optional
   top-level `title`, `description` and `intent` members document a table for
   readers and never change compilation.

## Documentation map

- `README.md`: overview, usage, milestone checklist, versioning promise
- `CONTRIBUTING.md`, `SECURITY.md`, `CODE_OF_CONDUCT.md`: where contributions go, development setup and CI checks, private vulnerability reporting and community standards
- `docs/dsl.md`: guided tour of the JOLT JSON Transform DSL for golt readers: mental model, chainr operations, mapping tables, diagrams, worked example, pitfalls, cheat sheet
- `docs/semantics.md`: JOLT compatibility contract
- `docs/mapping.md`: mapping table syntax, compiler refusals, structured errors, provenance, composition, rule-level diff, coverage witnesses, fixture replay and impact, rule relation graph, metadata, generated chain
- `docs/editing.md`: safe edit protocol for agents and reviewers changing mapping tables
- `docs/trace.md`: trace report schema, path observations, spec witnesses, provenance/table coverage, CLI
- `docs/verify.md`: strict behaviour diff, gates, report schema and `goltverify` CLI
- `docs/review.md`: portable review evidence bundles, `goltreview` CLI, bundle schema,
  hashes, privacy defaults, coverage caveats and `-validate-bundle`
- `docs/optimize.md`: conservative spec rewrite passes, conditions, report schema,
  adoption gate and `goltverify -optimize`
- `docs/lift.md`: strict lift of legacy chainr specs to mapping tables, support and
  rejection matrix, report schema, adoption gate and `goltverify -lift`
- `docs/lint.md`: lint findings, suggestion kinds, applying suggestions on the original text, duplicate kinds, intentional markers and CLI
- `docs/status.md`: implementation status and stock functions
- `docs/roadmap.md`: current capability snapshot, release mapping, continuing quality gates and boundaries
- `docs/runner.md`: corpus runner
- `docs/performance.md`: measured performance notes
- `plugins/vscode-golt/README.md`: VS Code extension commands, review bundle display,
  report reading, adoption gates and development
- `.agents/skills/golt-review/SKILL.md`: report-driven review, optimize, lift and
  portable review bundle workflow for agents
