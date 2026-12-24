# Proposing conservative spec rewrites

A chainr spec that grew over time often carries steps and rules that can be
written more compactly: an empty `remove` or `modify-*` step that changes
nothing, two adjacent `remove` steps that could be one, or stock lookup rules
that repeat the same literal dictionary on every rule. The `optimize` package
proposes such rewrites without applying them. Every pass either applies a
rewrite whose static conditions it can prove, reports a `candidate` it
recognized but refused to apply, with the reason, or reports that it `skipped`
a form it cannot prove equivalent.

`cmd/goltverify -optimize` is a thin command line wrapper around the package.
It pairs the proposal with a strict behaviour comparison of the original spec
and the candidate on fixtures, so a proposal is a reviewed suggestion that
still has to be verified on the caller's inputs.

The browser playground's Optimize tab calls the same proposal and strict
comparison on the current chainr spec and fixtures. It shows the gate and each
fixture result and offers to adopt the candidate as the spec only when the gate
is `verified`; `verified` there has the same meaning as in
[verify.md](verify.md): verified on those fixtures, not an equivalence proof.

## API

```go
proposal, err := optimize.ProposeJSON(specJSON, optimize.Options{})
if err != nil {
	return err
}
if proposal.Candidate == nil {
	// no pass applied a rewrite; proposal.Passes explains why
}
```

```go
const SchemaVersion = 1

func Propose(spec any, opts Options) (*Proposal, error)
func ProposeJSON(data []byte, opts Options) (*Proposal, error)

// Statuses a pass result can report.
const (
	PassApplied   = "applied"
	PassCandidate = "candidate"
	PassSkipped   = "skipped"
)

type Options struct{} // reserved; the zero value runs every pass

type Stats struct {
	Steps        int `json:"steps"`
	CompactBytes int `json:"compactBytes"`
	SourceBytes  int `json:"sourceBytes,omitempty"`
}

type PassResult struct {
	Name       string   `json:"name"`
	Version    int      `json:"version"`
	Status     string   `json:"status"`
	Location   string   `json:"location"`
	Conditions []string `json:"conditions,omitempty"`
	Rewrite    string   `json:"rewrite,omitempty"`
	Reason     string   `json:"reason,omitempty"`
}

type Proposal struct {
	SchemaVersion int          `json:"schemaVersion"`
	Before        Stats        `json:"before"`
	After         Stats        `json:"after"`
	Passes        []PassResult `json:"passes"`
	Candidate     any          `json:"candidate,omitempty"`
}
```

`ProposeJSON` decodes the JSON text and calls `Propose`. A document that is not
valid JSON fails with the `decode-error` code. `Propose` expects a chainr spec
array and compiles it with `golt.Chain` first, so an invalid program is
reported as an error rather than optimized; a non-array value fails with a
`*golt.SpecError` and a spec the chain refuses fails as a compile error.

Each pass works on an independent copy of the spec, and the caller's value is
never modified. `Propose` decides which rewrites are applied by the static
conditions of each pass; a rewrite is never adopted only because it looks
smaller. `Candidate` is the rewritten spec value and is present only when at
least one pass applied a rewrite. Before `Propose` returns a candidate it
compiles it with `golt.Chain`, so a non-nil `Candidate` is a valid chainr spec.
`Propose` never runs a fixture comparison and never writes anything.

`Passes` has one entry per applied rewrite, candidate or skipped form, in step
order within a pass. When a pass matched nothing it reports one `skipped` entry
at location `$` with reason `no matching steps`.

## Passes

The first batch of passes is listed in the order they run. Each result carries
the pass `name` and rule `version` so a report can be read after the rules
change, and the JSON path in the spec it refers to as `location` (`$[i]` for
step `i`, `$[i].spec.a` for a lookup dispatch node).

### `empty-step` (version 1)

Removes a step whose operation and empty spec are proven to be the identity on
every document. The proof comes from the operation implementations:

| Operation with `{}` spec | Result |
| --- | --- |
| `modify-overwrite-beta`, `modify-default-beta`, `modify-define-beta` | `applied`: no children to write, every document is returned unchanged |
| `remove` | `applied`: no key to delete, every document is returned unchanged |
| `default` | `skipped`: an empty default replaces a `null` document with `{}` |
| `shift` | `skipped`: a shift rebuilds the output document (and an empty spec is refused at compile) |
| `sort` | `skipped`: a sort step still sorts the document |
| `cardinality` | `skipped`: cardinality refuses an empty spec when compiled |

Removing every step of a chain would leave an empty array, which `golt.Chain`
refuses, so when every step is a removable identity each of those results is
reported `skipped` with reason `removing every step would leave an empty
chain` and no candidate is produced.

### `merge-steps` (version 1)

Merges each adjacent run of two or more steps of the same operation into one
step. It only merges `remove` and `default` runs, and only when all of these
static conditions hold:

- every step in the run has only `operation` and `spec` fields;
- the spec is a non-empty object whose keys are plain literal segments
  (`[A-Za-z0-9_-]`, not a numeric array index), with no wildcard, escape,
  array index or pattern key;
- a `remove` leaf value is an empty or whitespace-only string, and a `default`
  leaf value is any non-object value (a nested empty object is refused, since
  it has no meaning to merge);
- no target path repeats across the run and no target path is a prefix of
  another target path in the run.

The merged spec keeps the first step's member order and appends members that
only later steps had. With disjoint target paths, merging adjacent `remove`
steps deletes the same keys, and merging adjacent `default` steps fills the
same missing or null targets with the same first-wins values, so the output is
unchanged. A run that fails any condition is reported `skipped` with the reason
at the location of its first step.

### `lookup-shape-dedupe` (version 2)

Rewrites repeated literal lookup dispatch nodes inside a `shift` step into
gather, dictionary and scatter `shift` steps. The step may mix lookup nodes
with ordinary rules and other shift rules; only nodes that satisfy every
condition below are rewritten, and everything else stays in place, replayed
through a staged input member in the scatter step.

A lookup node is recognized in two shapes that share one recognizer and
grouping logic:

- the mapping compiler's `stockExpansion` shape (`mapping/compile.go`): a
  literal source path of plain keys ends in a node with literal entry keys
  mapping to one `{"#(<escaped value>)": "<target>"}` writer, optional
  placeholder keys (`#(_golt_p<rule>)` to a temporary worker path) and an
  optional `*` fallback with `{"@(1)": "<target>"}` (unknown `keep`) or
  `{"#(<escaped default>)": "<target>"}` (unknown `default`);
- a legacy constant dispatch shape: the same node without placeholders whose
  keys are literal constants (`US`, `FR`, or their escaped forms) and whose
  fallback may also be `{"@(1)": "<target>"}` or
  `{"#(<escaped value>)": "<target>"}`.

The two shapes are kept distinct: a stock node keeps its placeholder children
and writers, and a legacy node gains no placeholder children, so the rewrite
does not import the placeholder container-seeding difference that lifting a
legacy dispatch to a stock lookup has. In both shapes every entry and fallback
writer in one node must write to the same plain literal target path. Within one
node, entry keys must decode to distinct literal keys; the shift compiler
refuses a spec whose keys decode to the same canonical key, so a node that
repeats a decoded literal never reaches the optimizer. Across nodes, entry keys
are compared by their decoded literal so escaped and plain spellings can share
one dictionary; the signature uses the decoded entries in their original order
plus the unknown policy and default value, because entry order is observable for
some container inputs.

The static conditions for rewriting a `shift` step are:

- source paths, targets and placeholder paths are plain literal paths
  (`[A-Za-z0-9_-]` segments), and source, target and placeholder paths do not
  use the staging members `_golt_input`, `_golt_dict` and `_golt_codes`;
- dictionary entry keys and constants round-trip through the shift parser
  escaping, contain no `|`, do not use placeholder or wildcard keys, and decode
  to distinct literals within one node;
- every recognized node is valid, its dictionary group has at least two
  nodes, and every node of the group shares the same ordered signature; nodes
  that are invalid or occur once stay in place and are reported as
  `candidate`;
- selected targets do not overlap each other or any placeholder writer, both
  within a node and across nodes;
- selected targets are disjoint from every writer that stays in the step:
  plain writers are compared directly, and a writer with dynamic parts is
  accepted only when its fixed literal prefix differs from the target before
  either path ends;
- any remaining rule key or writer that keeps its place resolves to the same
  level after the step is nested under the staging input, so top-level key
  references (`$` or `&1`), top-level value references (`@(1,..)`) and other
  references that would change meaning make the step a `candidate` instead;
- groups do not have to be contiguous. Each selected node writes its mapped
  code at its original position through an embedded transpose
  (`@(<depth>,_golt_codes.g<id>.r<slot>)`), so the scatter step replays the
  staged values in original node order and output member order is preserved.

When every condition holds, the step is replaced by three `shift` steps: a
gather shift that copies the sources into `_golt_input` and stages node
values into `_golt_dict.g<id>.r<slot>`, one dictionary shift that holds
`_golt_dict.g<id>` once per group and writes matched values to
`_golt_codes.g<id>.&2`, and a scatter shift that applies the reduced original
spec (selected nodes replaced by their placeholder children and the embedded
transpose, all other rules untouched) to `_golt_input`. A transpose that
cannot read a code match writes nothing and creates no container, so misses,
missing fields, `null` inputs, container values and same-level wildcards keep
the original dispatch behaviour. Top-level staging members are ignored, so an
already deduped chain is not rewritten again.

Anything the shape does not prove — a dictionary used only once, differing
unknown policies, entries and fallback writing to different targets, a
wildcard source or target, a dispatch at the root of the step, a target
conflict, an ambiguous writer prefix or a reference that would move level — is
reported as `candidate` with the reason at the relevant location and the step
is left alone.

## Byte counts and cost

`Stats` is reported for both sides of a proposal:

- `compactBytes` is the length of the canonical compact JSON of the spec value,
  so both sides are measured with the same encoding and formatting cannot
  masquerade as a saving;
- `sourceBytes` is present only on `before` when the spec came from
  `ProposeJSON`, and is the length of the original input text.

A rewrite can increase the number of steps or the byte count; the report shows
that honestly. `lookup-shape-dedupe` replaces a rewritten shift step with
three, so it adds two steps per rewritten step, and on a small spec the
gather, dictionary and scatter scaffolding can be larger than the repeated
dispatch it replaces even though the shared dictionary appears once. A byte
saving from lookup deduplication is not a promise of faster execution.
`merge-steps` and `empty-step` reduce steps and bytes. Step count and size are
information for a reviewer, not the adoption rule.

## Report schema

`Proposal` is the report `Propose` returns and the `proposal` member of the
`goltverify -optimize` report. It carries `"schemaVersion": 1`
(`optimize.SchemaVersion`) and has no timestamps.

- `before` / `after`: `Stats` for the spec before and after the applied
  rewrites;
- `passes`: one `PassResult` per applied rewrite, candidate or skipped form;
- `candidate`: the rewritten spec value, omitted when no pass applied a
  rewrite.

`Proposal.Text` renders a compact review summary: the step and byte stats, one
line per pass result with its version, status, location, rewrite or reason and
conditions, and whether a candidate was proposed.

## Adoption gate

`optimize` only proposes. A candidate may be adopted only when all of these
hold:

1. the static conditions of the pass held (the pass applied, not reported
   `candidate` or `skipped`);
2. the candidate compiles (`golt.Chain`, which `Propose` already checks);
3. a strict behaviour comparison of the original spec against the candidate
   over a non-empty set of fixtures returns the `verified` gate from `verify`.

A skipped or candidate form is not proven to be an improvement; a pass that
reports nothing is not a claim that the spec cannot be optimized.

## Command line

```sh
goltverify -optimize -spec spec.json -fixtures fixtures/
goltverify -optimize -spec spec.json -fixtures fixtures/ -out candidate.json
goltverify -optimize -spec spec.json -text
```

| Flag | Meaning |
| --- | --- |
| `-optimize` | propose conservative rewrites for the spec given with `-spec` and verify the candidate |
| `-spec` | the chainr spec file to optimize (`-optimize` only) |
| `-fixtures` | a fixture file or a directory of `*.json` fixture files (optional) |
| `-text` | write the proposal and verification summaries instead of JSON |
| `-out` | write the candidate spec to this file only when the verification gate is `verified`; refuses to name the input spec or an alias of it (usage error, exit 2) |
| `-expect-before-hash` | expected canonical SHA-256 of the original spec; only with `-out`, and only as part of the all-or-none hash group |
| `-expect-after-hash` | expected canonical SHA-256 of the candidate spec; only with `-out`, and only as part of the all-or-none hash group |
| `-expect-fixtures-hash` | expected canonical SHA-256 of the fixture list; only with `-out`, and only as part of the all-or-none hash group |
| `-fail-on-unverified` | exit 1 when the verification gate is not `verified`, after writing the report |
| `-error-format` | `text` (default) or `json` for failures |
| `-version` | print the command version and exit |

`-optimize` requires `-spec` and cannot be combined with `-before`, `-after`
or `-fail-on-mismatch`. Without `-optimize`, `-spec` and `-fail-on-unverified`
are usage errors, and the command behaves exactly as the behaviour diff in
[docs/verify.md](verify.md).

With `-optimize` the JSON report goes to stdout and carries:

```json
{
  "schemaVersion": 1,
  "proposal": {"schemaVersion": 1, "before": {}, "after": {}, "passes": []},
  "verification": {"schemaVersion": 1, "gate": "verified", "results": []}
}
```

`proposal` is the `optimize.Proposal` above. `verification` is the strict
`verify.Comparison` of the original spec against the candidate bytes (the
canonical JSON of `Candidate`, or the original spec when no candidate exists)
on the fixtures supplied. With no fixtures the gate is `unverified` and the
report still describes the proposal; when the candidate compiles and is
compared on fixtures, the gate is `verified` only if every fixture produced
the same output, and `mismatch` if any fixture differs.

`-out` writes the candidate spec as compact canonical JSON with a trailing
newline, and only when the verification gate is `verified` on the fixtures
supplied. It refuses to name the input spec path or an alias of it (symlink or
hard link; usage error, exit 2), and the input spec is never overwritten in
place. An existing independent output file may be replaced once the hash
preconditions below pass. When no pass applied a rewrite there
is no candidate: `-out` writes nothing and the command fails with the
`no-candidate` code and exit 1 after printing the report. When a candidate
exists but the gate is not `verified` (no fixtures, a fixture error or a
mismatch), `-out` writes nothing and the command fails with the
`unverified-candidate` code and exit 1 after printing the report; a candidate
must be verified before it is written out.

### Candidate hash preconditions

`goltverify -optimize -out` accepts the optional `-expect-before-hash`,
`-expect-after-hash` and `-expect-fixtures-hash` flags. They are an all-or-none
group, used with exactly one of `-optimize` or `-lift` and `-out`: giving only
some of them, using them with ordinary report output, with both proposal modes,
or without `-out` is the existing `usage` error (exit 2, including with
`-error-format json`).

The CLI computes each canonical hash from the exact program and fixture list it
compares before creating or modifying the output. A mismatch returns the
stable `stale-preview` error (exit 1, including with `-error-format json`) and
writes no candidate; an existing output file is left untouched. The values are
the report's `beforeHash`, `afterHash` and `fixturesHash` (see
[docs/verify.md](verify.md#report-schema)) — not raw file-byte hashes — so
formatting, comment or line-ending changes that preserve the canonical
documents do not stale a preview, while a changed program or fixture list
does.

`-fail-on-unverified` exits 1 when the verification gate is not `verified`,
after the report has been written.

| exit | meaning |
|---|---|
| 0 | the report was written and the gate is not being enforced, or `-fail-on-unverified` saw `verified` (`-h` included) |
| 1 | the spec was refused or failed to decode, a fixture failed to decode or transform, `-fail-on-unverified` saw a gate other than `verified`, `-out` was asked for without a candidate or without a verified gate, or an `-expect-*-hash` precondition did not match (`stale-preview`) |
| 2 | the arguments are wrong, or a file cannot be read or written |

## What a proposal does not prove

A verified candidate is verified on the N fixtures supplied, not proven
equivalent to the original spec. Two programs can agree on every fixture and
still differ on an input no fixture covers; a rewrite marked `applied` passed
the pass's static proof and compile check, and the fixture comparison is the
evidence that it preserves behaviour on those inputs. Report it as "verified on
N fixtures", never as "equivalent". The text summary of a proposal is
descriptive only.

## Review bundles

`goltreview -source spec.json -optimize -fixtures fixtures/ -bundle-out
bundle.json` embeds the proposal as the `reports.optimize` slot and its
verification as `reports.verification`, tied to `source` and the candidate
hash. The `lift` slot is recorded as `notRun` with a reason. See
[review.md](review.md).
