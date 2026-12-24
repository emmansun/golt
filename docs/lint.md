# Checking specs with lint

`lint` finds the spec problems that are hard to see by reading JSON: an
operation or modifier function name that is misspelled, a lookup table or
template referenced but never defined, a `chainr` nested inside a `chainr`,
duplicate `ruleSetId`/`version` pairs, specs hidden inside escaped JSON strings,
and repeated rule subtrees that bloat a spec.

The package is a library first: a build step or test passes decoded values and
gets a `Report` back, and `cmd/goltlint` is a thin command line wrapper around
it. It knows nothing about any particular project; a string holding escaped
JSON is recognised by its shape — an array of step objects, or an object with a
non-empty `rules` array whose entries have a rule key — not by the name of the
member that holds it.

## API

```go
table, err := golt.DecodeReader(file) // or golt.Decode
if err != nil {
	return err
}

report := lint.CheckTable(lint.Table{Name: "mapping.json", Value: table}, lint.Options{})
if report.HasErrors() {
	for _, finding := range report.Findings {
		location := lint.Location{Source: finding.Source, Path: finding.Path}
		fmt.Printf("%s: %s %s\n", finding.Code, location, finding.Message)
	}
}
```

`Check` inspects specs, tables and documents in order and returns one combined
report; `CheckSpec`, `CheckTable` and `CheckDocument` wrap it for one input.
`Spec`, `Table` and `Document` each carry a `Name` and a decoded `Value`
(`*golt.Object`, `*golt.Array`, `string`, `bool`, `json.Number`, `nil`), plus an
optional `Text`, the original JSON bytes `Value` was decoded from. When `Text`
is set, `Report.SourceDigests` maps the source name to the SHA-256 of those
bytes so [Apply](#applying-suggestions) can refuse a stale report. A document
is not validated as a spec or table, but its duplicates, rule set identities
and escaped JSON strings are checked.

`Options` tunes the check:

| Field | Meaning |
| --- | --- |
| `MinDuplicateBytes` | smallest canonical subtree, in bytes, that takes part in duplicate detection; zero or less uses `DefaultMinDuplicateBytes` (256) |
| `Registry` | decides which operation names are known; nil means `golt.StandardRegistry()` |
| `Intentional` | duplicate hashes that are deliberately kept; such a group is still reported with `Intentional` set and does not fail `HasErrors` |
| `TopSizes` | how many entries `Largest` holds; zero or less uses `DefaultTopSizes` (10) |

`Report.HasErrors` is true when the report holds an error finding or a duplicate
that is not marked intentional. Warnings alone do not fail it. When encoded to
JSON, `Report` carries `"schemaVersion": 1` (`lint.SchemaVersion`) so a
consumer can tell which report shape it is reading. `Report.SourceDigests` is
omitted when no source `Text` was supplied.

## Findings

Paths in a finding use the same style as a trace: `$` for the root, plain keys
with dots, other keys quoted (`$.config["line items"]`), array elements as
`[0]`. A finding from a string holding escaped JSON continues the path from the
string's location.

| Code | Severity | Meaning |
| --- | --- | --- |
| `invalid-spec` | error | the spec is not a JSON array, is empty, has a step that is not an object, or a step without a non-empty string `operation` |
| `invalid-table` | error | the table is not a JSON object |
| `unknown-operation` | error | a step's `operation` is not in the registry |
| `nested-chainr` | error | a step's operation is `chainr`; golt refuses a chain inside a chain, so flatten the inner steps |
| `unknown-function` | error | a `modify-*` expression names a function that is not registered, or a mapping rule's `fn` is not a known function |
| `undefined-table` | error | a mapping rule's `lookup` or a lookup definition's `reverseOf` names a table not defined in the same `lookups` object |
| `duplicate-rule-set` | error | two objects share the same `ruleSetId` and `version`; `related` lists the earlier locations |
| `escaped-json` | warning | a string holds escaped JSON shaped like a chainr spec or a mapping table; the decoded content is checked recursively too |

A template rule may use `{param}` placeholders in `lookup` and `fn`; a value
containing braces is not reported as an undefined table or unknown function.
Escaped JSON is followed up to 16 levels deep so a string inside a decoded
string cannot loop.

### Suggestions

A finding may carry `Suggestions`, a list of proposed edits. They are advice
only: lint never applies them, and the input value is not modified. The JSON
field is omitted when a finding has no suggestion.

```json
{"code": "unknown-operation", "severity": "error", "message": "unknown operation \"shif\"",
 "path": "$[0].operation",
 "suggestions": [{"kind": "replace", "message": "replace \"shif\" with \"shift\"",
                  "path": "$[0].operation", "value": "shift", "expected": "shif"}]}
```

| Field | Meaning |
| --- | --- |
| `Kind` | `replace`: set the value at `Path` to `Value`; `replace-function`: replace only the function name inside a `modify-*` expression, with `Value` holding the whole new expression |
| `Path` | the same location as the finding's `Path` |
| `Value` | the proposed replacement value, or the whole rewritten expression for `replace-function` |
| `Expected` | the value the path held when the suggestion was produced; `Apply` refuses to edit a value that no longer equals it |
| `Message` | a one-line description of the edit |

`unknown-operation`, `unknown-function` and `undefined-table` suggest the
nearest known name: an operation from the registry, a modifier function, or a
lookup table defined in the same `lookups` object. Matching ignores case, uses
Levenshtein distance counted in runes, and allows at most one edit for names of
three characters or fewer, two for up to eight, and three for longer names. A
tie breaks on the lexicographically smaller name, so the suggestion does not
depend on map order. When nothing is that close there is no suggestion rather
than a wild guess.

For a misspelled function inside a `modify-*` expression such as
`=concatt('a',@(1,unit))`, the suggestion is `replace-function`: `Value` is the
complete expression with only the function name replaced
(`=concat('a',@(1,unit))`), so the leading `=`, the arguments and the rest of
the text are kept. Rewriting the whole value with `replace` would wipe out the
arguments as well.

`escaped-json` proposes replacing the string with the decoded JSON value, which
is the edit the warning describes; the value is carried as nested JSON, not as a
string. A suggestion only rewrites a value; findings that need a decision, such
as `nested-chainr`, `duplicate-rule-set` and duplicate subtrees, carry none.

## Applying suggestions

`lint.Apply` applies selected suggestions to the original JSON text on request;
the command line `-apply` flag is a thin wrapper around it.

```go
text, err := os.ReadFile("spec.json")
// ... decode text, build report with Spec{Name: "spec.json", Value: value, Text: text}
edited, result, err := lint.Apply(text, report, lint.ApplyOptions{})
```

```go
type SuggestionRef struct {
	Finding    int `json:"finding"`
	Suggestion int `json:"suggestion"`
}

type ApplyOptions struct {
	Refs []SuggestionRef // empty selects every suggestion in the report
}

type SkippedEdit struct {
	Finding    int    `json:"finding"`
	Suggestion int    `json:"suggestion"`
	Path       string `json:"path,omitempty"`
	Reason     string `json:"reason"`
}

type ApplyReport struct {
	SchemaVersion int             `json:"schemaVersion"`
	Applied       []SuggestionRef `json:"applied"`
	Skipped       []SkippedEdit   `json:"skipped"`
}

func Apply(data []byte, report Report, opts ApplyOptions) (edited []byte, result *ApplyReport, err error)
```

The text is edited in place, not decoded and re-encoded: `Apply` walks the raw
JSON, locates the value token at each suggestion's path, and replaces exactly
that byte range. Comments, whitespace, number literals such as `1e2` or `2.00`
and every unedited member stay byte for byte as they were.

| Rule | Behaviour |
| --- | --- |
| selection | `ApplyOptions.Refs` picks suggestions by finding and suggestion index; empty `Refs` selects all. Unselected suggestions take no part and are not reported. An out-of-range reference is an error |
| staleness | every selected suggestion's finding source must have a digest in `Report.SourceDigests` equal to the SHA-256 of `data`; a missing or different digest refuses the whole batch as `stale` and returns the input unchanged, because a report without `SourceDigests` (built without `Text`) cannot prove which bytes it describes |
| target check | the path must exist in the text and the value token there must equal the suggestion's `Expected` value; otherwise the edit is skipped as `missing-target` |
| overlap | edits sharing bytes — duplicate suggestions on one path, or an edit of a parent value and an edit inside it — are all skipped as `overlap`; edits that only touch end to end do not overlap |
| unsupported | an unknown `Kind`, a suggestion with no `Expected`, a `replace` with no `Value`, or a `replace-function` whose `Value` is not a string is skipped as `unsupported` |

There is no silent partial success: every selected suggestion ends in `Applied`
or in `Skipped` with a reason, and edits in the same batch that do not conflict
with a skipped one are still applied. The reason constants are `SkipStale`,
`SkipOverlap`, `SkipMissingTarget` and `SkipUnsupported`.

`Apply` does not re-run lint and never edits a file; a caller that wants the
proof that the edited text is clean checks it again with `Check*` and its own
`Text`.

`ApplyReport` encodes as:

```json
{"schemaVersion": 1,
 "applied": [{"finding": 0, "suggestion": 0}],
 "skipped": [{"finding": 1, "suggestion": 0, "path": "$.rules[0].lookup", "reason": "missing-target"}]}
```

`Applied` and `Skipped` are never null. `schemaVersion` is `lint.SchemaVersion`.

## Duplicates and size

Every object and array subtree in every input is encoded in canonical JSON —
compact, member order and array order preserved, number literals as written,
one fixed string escaping — and grouped by hash. `golt.CanonicalJSON` and
`golt.CanonicalHash` expose the same encoding.

| Kind | When two subtrees share it |
| --- | --- |
| `exact` | canonical JSON is identical |
| `template` | only string literal values differ; member names, member order, array shape and other scalar literals are the same |
| `structure` | shape, member names and member order are the same, but scalar literals differ (including strings, which `template` already covers) |

The strongest kind wins: subtrees in an `exact` group are not reported again as
a `template` or `structure` group. An `exact` duplicate already reported at a
parent path suppresses its descendants, so copying a whole dictionary reports
the copy once rather than once per member. A `template` or `structure` group
lists one representative path per distinct stronger group, keeping the report
readable. `Duplicate.Hash` is the canonical hash of the stripped group content,
`Size` is the canonical size in bytes, and `Paths` holds every location for an
exact group or the representatives for the weaker kinds.

A duplicate group is `Intentional` when every member is marked, or when
`Options.Intentional` lists the group's hash. Marking uses an
`"intentionalDuplicate": true` member on an object subtree:

```json
{"copyA": {"intentionalDuplicate": true, "payload": {"x": 1}},
 "copyB": {"intentionalDuplicate": true, "payload": {"x": 1}}}
```

The marker is stripped before hashing and propagates to descendants; it marks
the subtree, it does not remove it from duplicate detection.

`Report.Largest` ranks the largest subtrees by canonical byte length, largest
first, excluding each input's root. It is a map of where a spec's size comes
from, for cutting a table or finding a dictionary that dominated a compiled
output.

## Command line

`cmd/goltlint` runs the same checks over files:

```sh
go run ./cmd/goltlint -spec chainr.json
go run ./cmd/goltlint -table mapping.json -json config.json
go run ./cmd/goltlint -table mapping.json -out report.json
go run ./cmd/goltlint -json document.json -min-duplicate-bytes 512 -intentional <hash>
go run ./cmd/goltlint -spec chainr.json -apply -out fixed.json
```

| Flag | Meaning |
| --- | --- |
| `-spec` | a chainr spec file to check (repeatable) |
| `-table` | a mapping table file to check (repeatable) |
| `-json` | a JSON document to scan (repeatable) |
| `-intentional` | a duplicate hash to treat as intentional (repeatable) |
| `-min-duplicate-bytes` | ignore duplicate subtrees smaller than this many canonical bytes |
| `-out` | write the JSON report to this file instead of stdout; with `-apply`, write the edited JSON text here instead |
| `-apply` | apply the suggestions to the one input on the original JSON text; stdout carries the `ApplyReport` JSON |
| `-version` | print the command version and exit |

The JSON report goes to stdout unless `-out` is given. A short summary goes to
stderr:

```
findings: 1 error(s), 0 warning(s)
duplicates: 2 (1 intentional)
largest:
  412 mapping.json:$.lookups.country
```

The `largest` section is printed only when the ranking has entries.

### Applying suggestions from the command line

`-apply` takes exactly one of `-spec`, `-table` and `-json`, so it is clear which
file is being edited. The `ApplyReport` JSON goes to stdout, the edited text goes
to `-out` when given, and the input file is never written: `-out` naming the
input path is a usage error (exit 2). Without `-out` the edited text is only
computed and the report still describes what would be applied.

After applying, the edited text is decoded and linted again, and a summary goes
to stderr:

```
applied: 1, skipped: 1
  skipped $.config.rules[0].operation: missing-target
findings after apply: 1 error(s), 0 warning(s)
```

| exit | meaning |
|---|---|
| 0 | no error findings and no non-intentional duplicates (`-h` included); with `-apply`, every selected suggestion was applied and the edited text has no error finding |
| 1 | an error finding or non-intentional duplicate was reported, or an input is not valid JSON; with `-apply`, at least one suggestion was skipped or an error finding remains after the edit |
| 2 | the arguments are wrong, or a file cannot be read or written |

Warnings and intentional duplicates are still reported, but do not make the
command exit 1. Without `-apply` the command behaves exactly as before and
never edits a file.

## Review bundles

`goltreview` embeds this report as the `reports.lint` slot of a review evidence
bundle and lints the bundle source on every run. Without
`-include-source-names` the report's `source` fields are left empty. See
[review.md](review.md).
