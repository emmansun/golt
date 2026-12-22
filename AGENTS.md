# AGENTS.md

This file guides AI agents working in the golt repository.

## Repository

golt is a Go implementation of JOLT JSON-to-JSON transformation, targeting
drop-in compatibility with JOLT Community Edition. The module path is
`github.com/emmansun/golt`. The library has zero third-party dependencies;
keep it that way.

Key entry points:

- Root package `golt`: `Decode`, `Chain`, `Chainr`, `Chainr.Trace`, `Registry`,
  `CanonicalJSON`, `CanonicalHash`, `Provenance`
- `mapping`: mapping table compiler (`Compile`, `CompileJSON`, `Chain`,
  `ChainJSON`), fragment composition (`Compose`, `ComposeJSON`), review views
  (`Explain`, `Diff`, `Witnesses`, `AffectedFixtures`, `Graph`), fixture replay
  (`RunFixtures`, `RunFixturesJSON`, `RunChainFixtureInputs`) and structured
  errors (`Error`, `AsError`)
- `lint`: spec and document checks (`Check`, `CheckSpec`, `CheckTable`,
  `CheckDocument`) with structured replace suggestions
- `cmd/goltmap`: compile a mapping table, compose fragments, run over a document,
  or review or replay a table (`-explain`, `-graph`, `-before`/`-after`,
  `-witness`, `-fixtures`)
- `cmd/golttrace`: run a chain or table and write the trace/coverage report
- `cmd/goltlint`: check specs, tables and documents and write the lint report
- `cmd/goltdiff`: differential corpus runner over `testdata/`
- `cmd/goltwasm` and `web/`: browser playground
- `internal/`: operations, document model, modifier functions, path elements,
  trace recorder and the golden harness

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
  `target/`, `build/`); they are ignored locally.

## Commands

Run from the repository root.

```sh
gofmt -l .                                   # must print nothing
go vet ./...
go test -count=1 ./...
go test -run '^$' -bench . -benchtime=10x ./...   # keep benchmarks running
go build ./cmd/goltdiff ./cmd/goltmap ./cmd/golttrace ./cmd/goltlint
go run ./cmd/goltdiff                            # differential corpus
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
`goltCompileTable` first, and every trace must agree with the transform.

## Writing transformations

When the task is to author or debug a JSON transformation rather than modify
the library, follow the project skill at `.agents/skills/golt/SKILL.md`. The
same file is copied to `.claude/skills/`, `.github/skills/` and
`.qoder/skills/` for the agents that read those paths; edit the `.agents`
copy, refresh the three copies, and CI checks that they match:

1. Prefer a mapping table for copies, functions, defaults and drops.
2. Compile with `goltmap`; fix every `mapping:` error before running input.
3. Run `goltlint` over the table or spec; fix every error and review warnings
   such as escaped JSON before proceeding.
4. Verify with `golttrace` and treat `unmatchedInput`, unused business rules,
   unused lookup entries and unresolved writes as findings, not noise.
5. When editing an existing transformation, follow the safe edit protocol in
   `docs/editing.md`: read it with `goltmap -explain -text` and `-graph mermaid`
   when relations are unclear, edit the table (not a table-generated spec), diff
   with `goltmap -before old.json -after table.json`, replay fixtures with
   `-fixtures`, use `-witness` to fill coverage gaps, then lint, trace and report
   the business rule changes and coverage gaps. Optional top-level `title`,
   `description` and `intent` members document a table for readers and never
   change compilation.

## Documentation map

- `README.md`: overview, usage, milestone checklist, versioning promise
- `docs/semantics.md`: JOLT compatibility contract
- `docs/mapping.md`: mapping table syntax, compiler refusals, structured errors, provenance, composition, rule-level diff, coverage witnesses, fixture replay and impact, rule relation graph, metadata, generated chain
- `docs/editing.md`: safe edit protocol for agents and reviewers changing mapping tables
- `docs/trace.md`: trace report schema, provenance/table coverage, CLI
- `docs/lint.md`: lint findings, duplicate kinds, intentional markers and CLI
- `docs/status.md`: implementation status and stock functions
- `docs/runner.md`: corpus runner
- `docs/performance.md`: measured performance notes
