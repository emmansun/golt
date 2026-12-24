# Contributing to golt

golt is a Go implementation of JOLT JSON-to-JSON transformation, written against the
behaviour of JOLT Community Edition. The most valuable contribution is a case where golt and
the reference disagree, or where golt fails on a spec JOLT accepts.

## Where to start

| What you have | Where it goes |
| --- | --- |
| A question about writing a table or spec, or running a command | [Q&A discussions](https://github.com/emmansun/golt/discussions/categories/q-a) |
| An idea or early feature proposal | [Ideas discussions](https://github.com/emmansun/golt/discussions/categories/ideas) |
| A mapping table, spec, review bundle or write-up worth reading | [Show and tell](https://github.com/emmansun/golt/discussions/categories/show-and-tell) |
| A spec, table or bundle golt gets wrong | [Bug report form](https://github.com/emmansun/golt/issues/new?template=bug_report.yml) |
| A concrete feature request | [Feature request form](https://github.com/emmansun/golt/issues/new?template=feature_request.yml) |
| A wrong, unclear or missing documentation page | [Documentation form](https://github.com/emmansun/golt/issues/new?template=docs.yml) |
| A security problem | Report it privately; see [SECURITY.md](SECURITY.md) |

All participation is covered by [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md).

## Reporting a failing spec

A failing case is worth more than a patch, because it becomes a permanent differential test
in `testdata/`. Before filing:

1. Reproduce it in the [playground](https://emmansun.github.io/golt/) when you can; it runs
   the same library compiled to WebAssembly.
2. Reduce it to the smallest spec and input that still show the problem.
3. Check [docs/semantics.md](docs/semantics.md). A published deviation is not a bug, though a
   report that it is too narrow is still useful.

The bug form asks for the spec, the input, the output you expected and where it comes from,
the output golt produced, whether Java JOLT was compared, and the golt version and platform.
Use generic names such as `order`, `items` and `currency`; never paste private payloads,
customer names or internal project names.

## Development

Go 1.26 or later is required; no C toolchain is needed for the default test run. Node.js 22
or later is used in CI for the playground check and the VS Code extension tests. Neither the
Go module nor the Node tools have third-party dependencies, and keeping it that way is part
of the contract.

Run from the repository root:

```sh
gofmt -l .                                        # must print nothing
go vet ./...
go test -count=1 ./...
go test -run '^$' -bench . -benchtime=10x ./...   # keeps the benchmarks compiling and running
go run ./cmd/goltdiff                             # differential corpus: 250 records, 250 pass, 0 mismatch, 0 unimplemented
(cd plugins/vscode-golt && node --test)           # extension unit and real-CLI tests
go test -race ./...                               # needs cgo and a C toolchain; CI runs it on Linux
```

Playground build and example check (every example in `web/examples.js` must run):

```sh
GOOS=js GOARCH=wasm go build -trimpath -o web/golt.wasm ./cmd/goltwasm
cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" web/wasm_exec.js
node tools/checkplayground/check-examples.js web/golt.wasm
```

Animated documentation: `node tools/anim/build.mjs` regenerates the SVGs in `docs/images/`
from the scene scripts in `tools/anim/`. `node tools/anim/preview.mjs <svg> <seconds>
<out.png>` renders one frame with headless Chrome (set `CHROME` when it is not in the
default location).

## Contribution rules

- **Compatibility first.** The contract is [docs/semantics.md](docs/semantics.md). Do not
  invent DSL extensions JOLT does not have, and do not silently accept a spec JOLT would
  refuse. A behaviour change needs a test that measures it, or a written deviation before it
  is coded.
- **No silent fallbacks.** Unsupported syntax fails at spec-construction time, not on
  production data, and errors carry a stable code.
- **Preserve order and literals.** Object member order and number literals are part of the
  output; do not route documents through `map[string]any` or another JSON parser where they
  matter.
- **Public API.** Exported names follow the versioning section of [README.md](README.md#versioning):
  additions may arrive in a minor release, removals and renames wait for a minor bump.
- **Writing.** Code, comments and documentation are in English in the existing plain
  explanatory style: explain why, not what.
- **Names and payloads.** Never put internal or customer project names, company names or
  private payloads in the repository, in issues or in pull requests. Use generic names.
- **Skills.** The canonical skills are under `.agents/skills/`; they are copied to
  `.claude/skills/`, `.github/skills/` and `.qoder/skills/`. Edit the `.agents` copy, refresh
  the three copies, and keep them byte-identical — CI checks that they match.
- **Artifacts.** Do not commit build output (`web/golt.wasm*`, `web/wasm_exec.js`, `*.exe`,
  `target/`, `build/`, `*.vsix`, `node_modules/`); it is ignored locally.

## Pull requests

Keep a pull request focused on one change and say why it is needed. Describe which checks
you ran, and list any new fixtures or corpus records. Use conventional commit prefixes
(`feat:`, `fix:`, `docs:`, `test:`, `ci:`) with an optional scope such as `feat(lift):`.
When a change adds or moves documentation, update the documentation map in
[AGENTS.md](AGENTS.md) and the list in [README.md](README.md#documentation) where it fits.
