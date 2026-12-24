# Mapping tables

`mapping` compiles a declarative mapping table — "this input path goes to that
output path, optionally through a function or a lookup table, with defaults and
drops" — into a chainr spec.

The generated spec uses only the stock `shift`, `modify-overwrite-beta`,
`default` and `remove` operations, so copy, function, default and drop rules are
JOLT behaviour like any hand written spec: they can be inspected, written out,
traced, or replaced. A table adds no DSL extension and changes nothing in the
[compatibility contract](semantics.md).

Lookup rules have two compilation modes, selected by the table's top-level
`"mode"` member. The default, `"runtime"`, calls `_golt_lookup`, a modifier
function this package registers with `golt.RegisterFunction` for the process.
The table entries stay in the process, not in the generated spec, so a runtime
compiled spec must run through golt in a process where `mapping` has been used.
Do not hand it to another JOLT implementation — it does not know the function
and treats the call as returning its first argument, writing the internal table
id instead of a mapped value. With `"mode": "stock"` the lookup is expanded at
compile time into literal shift rules: the generated spec calls no function, so
it is ordinary stock JOLT and can run anywhere, at the cost of a larger spec and
the limitations described under [Lookup modes](#lookup-modes). For a stock
table whose lookup rules have no `[]` in either `from` or `to` and share a
table, `"dedupe": true` compiles each group of such rules as one dictionary
instead of repeating the entries in every rule; the output is unchanged (see
[Stock dictionary sharing](#stock-dictionary-sharing)).

The [playground](https://emmansun.github.io/golt/) runs the same compiler in
the browser: switch the rules select to **Mapping table**, open **Compiled
spec** to read the chainr the table expands to, **Explain** to see every
business rule with the spec rules it generates, **Graph** to draw the
relations between input paths, rules, lookups, templates and outputs (with
kind filters, neighbour highlighting and Mermaid or DOT text), **Diff** to
compare the pinned baseline with the current table by rule, lookup, template,
option and compiled chain together with the affected fixtures, and **Trace**
or **Review** to see the run, lint findings, witnesses and affected fixtures.
In **Review**,
**Witness candidates** lists a minimal input for each reachable rule or lookup
entry the Input pane and fixtures miss: **use as input** loads it into the Input
pane and reruns, **save as fixture** keeps it in the fixture list, and a target
no input can cover is listed under **without a witness** with its reason (see
[Coverage witnesses](#coverage-witnesses)). The pane
headers format or compact JSON without changing member order or number
literals, and a share link or exported workspace carries the rules, input,
mode, fixtures and pinned baseline.

## The table

A table is a JSON object with a required `rules` member holding a non-empty
array of rule objects, an optional `lookups` member holding shared lookup
tables (see [Lookup tables](#lookup-tables)), an optional `templates` member
holding reusable rule lists (see [Templates](#templates)), an optional
`dedupe` boolean choosing whether stock lookup rules share dictionaries (see
[Lookup modes](#lookup-modes)), and an optional `mode` member choosing how
lookup rules are compiled:

```json
{"rules": [
  {"from": "order.id", "to": "orderId"},
  {"from": "items[].sku", "to": "lines[].code"},
  {"to": "lines[].quantity", "fn": "toInteger", "from": "items[].qty"},
  {"to": "lines[].label", "fn": "concat", "args": [
    {"from": "items[].sku"}, {"value": "-"}, {"from": "items[].unit"}
  ]},
  {"to": "currency", "default": "USD"},
  {"from": "order.secret", "drop": true}
]}
```

A table may also carry up to three optional top-level string members for
readers: `title`, `description` and `intent`. They document what the table is
for; they are not part of the transformation and are not a configuration
language. Compilation ignores them, so they never enter the generated spec or
its canonical hash, and two tables that differ only in metadata compare equal
in [Diff](#diffing-two-tables). `mapping.Explain` reports them in its
`metadata` field and at the top of `Text()`. They are plain strings allowed
only at the top level of the table; metadata on rules, lookup tables or
templates is refused like any other unknown field.

Run over this input:

```json
{
  "order": {"id": "A1", "secret": "hidden"},
  "items": [
    {"sku": "X", "qty": "2", "unit": "kg"},
    {"sku": "Y", "qty": "5", "unit": "box"}
  ]
}
```

it produces:

```json
{
  "orderId": "A1",
  "lines": [
    {"code": "X", "quantity": 2, "label": "X-kg"},
    {"code": "Y", "quantity": 5, "label": "Y-box"}
  ],
  "currency": "USD"
}
```

Only the paths the table names reach the output. A member the table does not
map is neither copied nor reported; a trace can tell you which members nobody
claimed (see [trace.md](trace.md)).

A rule entry has one of five kinds — copy, function, lookup, default or
drop — or is an `expand` entry that inserts a template's rules. Any other
member is refused:

| Rule | Meaning |
| --- | --- |
| `{"from": path, "to": path}` | copy the value at `from` to `to` |
| `{"to": path, "fn": name, "from": path}` | copy `from` to `to` and call `name` on the value in place |
| `{"to": path, "fn": name, "args": [arg, ...]}` | compute `to` by calling `name` over the arguments |
| `{"from": path, "to": path, "lookup": name, "unknown": policy}` | map `from` through the lookup table `name` |
| `{"to": path, "default": scalar}` | fill `to` when it is missing or null |
| `{"from": path, "drop": true}` | claim `from` and write nothing |
| `{"expand": name, "with": {...}}` | replace the entry with the template's rules (see [Templates](#templates)) |

A table must contain at least one rule that maps input to output — a copy, a
lookup, a function with `from`, or a function with a source argument. A table of
only defaults and drops has nothing to compute its output from and is refused.

### Paths

A path is a dot separated list of literal keys, each optionally ending in `[]`
to walk an array:

- The first segment is always a literal key; `[].a` and `a.[].b` are refused.
- A segment may end in more than one `[]` (`a[][].b` walks two array levels
  after `a`).
- A literal key may not be empty, contain whitespace, or contain any of the
  JOLT path characters `. * @ $ & [ ] | # ? \ ' , ( ) "`.

`[]` on the output side takes its index from the matching `[]` on the input
side, so `items[].sku` to `lines[].code` aligns index by index. When the counts
would differ:

- **source with `[]`, target without**: the matched values are gathered into one
  array, the way shift writes several values to one output path. The target is
  always a list, even when only one value matched.
- **source without `[]`, target with `[]`**: refused for a copy or shorthand
  function. In a function's `args` a source with no `[]` is a *broadcast* — the
  one value is read by every target instance.
- **different non-zero counts**: refused.

### Functions

`fn` names a function the modifier can call: a stock function from
[status.md](status.md) or one registered with `golt.RegisterFunction` before
the table is compiled. The name must be an identifier (`[A-Za-z_][A-Za-z0-9_]*`).

`{"to", "fn", "from"}` copies the source value into the target and applies the
function to it in place. The copy is placed by the shift step, so a missing
source leaves no target member behind, and a value the function cannot convert
keeps what the copy placed there.

`{"to", "fn", "args"}` calls the function with one or more arguments. An
argument is either `{"from": path}` or `{"value": constant}`, where a constant
is a string, number, boolean or null:

- A string constant may not contain a single quote; the modifier expression
  language quotes string literals with `'` and does not escape it.
- A null constant is an empty argument, so `fn` called with only null is
  generated as `fn()`.

Each source argument is classified against the target's `[]` count:

| Class | Source `[]` | Target `[]` | Meaning |
| --- | --- | --- | --- |
| aligned | same as target | same as source | each target instance reads the value at its own index |
| broadcast | 0 | > 0 | the one value is read by every target instance |
| collect | > 0 | 0 | all matched values are gathered into one list |

A target with `[]` needs at least one aligned source argument: something has to
decide how many target instances exist. A function rule whose arguments are all
constants has no source value to seed its target, so the modify step creates
the target itself — even when the shift step matched nothing (see below).

### Defaults

`{"to": path, "default": value}` fills a member that is missing or null and
leaves a value that is present. The value is a string, number or boolean, and
the target may not contain `[]`.

A default may share its leaf with a rule that produces it — that is how a
mapped member gets a fallback when the input lacks it — but it may not collide
with any other shape.

### Lookup tables

A lookup table is data-driven mapping shared by rules. It lives in the top-level
`lookups` object under an identifier name and maps keys to output scalars:

```json
{
  "lookups": {
    "country": {"entries": {
      "United States": "US",
      "Hong Kong, China": "HK"
    }},
    "countryName": {"reverseOf": "country"}
  },
  "rules": [
    {"from": "origin", "to": "originCode", "lookup": "country", "unknown": "drop"},
    {"from": "destinationCode", "to": "destinationName", "lookup": "countryName", "unknown": "keep"}
  ]
}
```

A table definition has either `entries` or `reverseOf`, and an optional
`normalize` array:

| Member | Meaning |
| --- | --- |
| `entries` | non-empty object; each key is a non-empty lookup key, each value a string, number or boolean |
| `reverseOf` | name of a forward table in the same `lookups` object; its entries become `{value: key}` |
| `normalize` | array of steps applied to the input text before lookup, in order: `trim`, `lower`, `upper` |

- `reverseOf` may only name a forward table (`entries`), not itself or another
  `reverseOf`; every value of the forward table must be a non-empty string and
  unique, because it becomes a key.
- Keys of `entries` are matched exactly as written. `normalize` changes the
  text of the input value, not the table keys or values. On a `reverseOf`
  table, `normalize` is applied to the keys it derives, because a lookup
  normalizes its input before matching; the forward table's own `normalize`
  does not change its values. Derived keys must stay non-empty and unique after
  normalizing.
- Every lookup table must be used by a rule or referenced by `reverseOf`; an
  unused table is refused.
- A definition has no other members.

A lookup rule reads one source member, maps its value and writes the result to
one target member:

```json
{"from": "origin", "to": "originCode", "lookup": "country", "unknown": "drop"}
```

`from` and `to` follow the path syntax; they must have the same number of `[]`,
and `to` must end in a literal member (`codes[]` is refused). A lookup rule has
no other members.

The source value is turned into text for lookup: a string as it is, a boolean
as `true` or `false`, a number as its JSON literal, then `normalize` steps run
in order. An object or array has no key text and is always unknown.

`unknown` is required and chooses what happens to a present value with no
entry:

| `unknown` | Result |
| --- | --- |
| `drop` | write no member |
| `keep` | write the source value unchanged (a container is copied) |
| `default` | write the rule's `default`, a string, number or boolean |

A `default` member is allowed only when `unknown` is `default`.

A missing or null source is not looked up, whatever `unknown` says:

- A missing source writes nothing. When no rule matched anything, the output is
  `null`, the same as a copy of a missing path.
- A null source also writes nothing, but the input member is present, so the
  container the shift step seeded for the target stays: an all-null input to a
  root-level lookup leaves `{}` rather than `null`.

### Lookup modes

`"mode"` at the top of the table chooses how every lookup rule is compiled:

| `mode` | Lookup rule compiles to | Generated spec |
| --- | --- | --- |
| `"runtime"` (default) | a `modify-overwrite-beta` call to `_golt_lookup` | needs golt and the `mapping` package; not portable |
| `"stock"` | literal shift rules expanded from the table entries | stock `shift`, `default` and `remove`; no function call |

Stock mode is the portable choice. Each lookup rule expands the table entries
into escaped literal children of its source node, with a `#(constant)` key
writing each entry value and a `*` child for the `unknown` policy: `keep`
writes the source value back with `@(1)` and `default` writes its constant. It
supports scalar keys and values, numbers and booleans matched by their text,
empty and nested arrays (`&` alignment), reverse tables, shared tables, several
rules on one source, and a lookup rule sharing a source with copy or function
rules. By default every rule gets its own expanded literals, so a table used by
many rules makes a correspondingly larger spec. Setting `"dedupe": true` shares
one dictionary among the rules of a group; see
[Stock dictionary sharing](#stock-dictionary-sharing).

Stock mode imposes these restrictions, refused when the table is compiled:

- `normalize` is not available; the shift step matches keys exactly. Use
  runtime mode.
- Entry values and an `unknown: "default"` value must be strings; numbers and
  booleans are written only by runtime mode.
- Entry keys, entry values and defaults may not contain `|`, which the shift
  parser reads as its key alternation separator.
- An entry key `"*"` cannot be combined with `unknown: "keep"` or `"default"`
  because the fallback literals also use `*`; `"*"` works as a literal key with
  `unknown: "drop"`.
- Entry keys are escaped so every character matches literally, and hash
  constants are escaped so `@`, `$`, `[`, `]`, `&` and `*` in a value do not
  change how the key is classified while backslashes and parentheses survive.
  A value that cannot be expressed is refused; runtime mode handles every
  string.
- The top-level `"dedupe"` member must be a boolean and is allowed only with
  `"mode": "stock"`. With `true`, lookup rules whose `from` and `to` paths
  contain no `[]` that share a table, an `unknown` policy and (for `default`) the
  same default text form groups; only a group of at least two rules shares a
  dictionary. Lookup rules with `[]` on either side stay inline, and a table
  where no group forms compiles byte for byte as `"dedupe": false` (see
  [Stock dictionary sharing](#stock-dictionary-sharing)).
- A source node that has both a stock lookup and an ordinary writer cannot use
  both `@` and `@(0,)` as entry keys, because both forms the ordinary writer
  could take are already used.

Stock mode matches the source one level deep in the shift tree, so a container
source value is not treated as unknown the way runtime mode treats it. An
object value offers its member names to the literal entries and the `*`
fallback: a member matching an entry writes that entry's constant, other
members follow the fallback, several members can write several results, and an
empty object writes nothing. An array value matches none of the literal entry
keys, while the `*` fallback may still produce output. Use runtime mode when
the source value can be an object or an array; stock mode is meant for scalar
input values. Scalar keep and default, missing and null sources, empty and
nested arrays behave like runtime mode.

### Stock dictionary sharing

Stock mode expands a lookup rule's entries at its source node. When several
rules read the same lookup table, `"dedupe": true` in a stock table emits one
copy of the entries per group instead of one per rule:

- A rule joins a group when it is a lookup rule without `[]` in its `from` or
  `to` path, and its table, `unknown` policy and (when `unknown` is `default`)
  default text match the other rules of the group. Rules with arrays stay
  inline, as does a group with a single rule, because nothing is shared.
- Each group keeps its declaration order and is named `g0`, `g1`, ... in the
  order its first rule appears in the table; a rule's slot is `r<rule index>`.
  The generated spec is deterministic.
- The chain gains two shifts before the business shift: a **gather** shift
  copies the whole input under `_golt_input` and writes every deduped rule's
  source value to `_golt_dict.g<group>.r<rule>`; a **dictionary** shift keeps
  `_golt_input` and maps each slot through the group's single copy of the
  entries into `_golt_codes.g<group>.r<rule>`, using the same `#(constant)`
  entry leaves and `keep`/`default` fallback as the inline expansion; the
  **main** shift then runs the business rules and copies each mapped code from
  `_golt_codes` to its rule target. The final output contains only rule
  targets: the staging members never reach it.
- The output is identical to the table compiled with `"dedupe": false`. Tests
  compare the two chains over every corpus case, including missing, null,
  typed, special-key and staging-name inputs; a table whose rules form no
  group compiles to the exact same bytes either way.
- The dictionary shift has one entry rule per table entry per group, so a table
  with hundreds of entries read by several rules shrinks and a large table is
  not repeated per rule. `goltlint` reports duplicate subtrees; a stock table
  with repeated dictionaries is the shape `dedupe` removes.

## Templates

A table may declare reusable rules under a top-level `templates` object. Each
template is named by an identifier and lists its parameters and rules:

```json
{
  "templates": {
    "party": {
      "params": ["source", "label"],
      "rules": [
        {"from": "{source}.id", "to": "parties.{label}.id"},
        {"to": "parties.{label}.name", "fn": "concat", "args": [
          {"value": "{label}"}, {"value": ":"}, {"from": "{source}.id"}
        ]}
      ]
    }
  },
  "rules": [
    {"expand": "party", "with": {"source": "shipper", "label": "shipper"}},
    {"expand": "party", "with": {"source": "consignee", "label": "consignee"}}
  ]
}
```

A template definition has a non-empty `rules` array and an optional `params`
array:

- Every parameter name is a unique identifier.
- In a template rule, `{name}` in a string value is a placeholder for a
declared parameter. Placeholders are substituted in every string value,
including paths, function constants, defaults and lookup names; object keys
are structural and not substituted.
- Braces in a template rule string must form placeholders. A stray brace or a
placeholder naming an undeclared parameter is refused.
- Every declared parameter must be used by at least one rule.
- A template may not use `expand` in its rules, so expansion cannot nest or loop.

A rule `{"expand": name}` or `{"expand": name, "with": {...}}` is replaced at
compile time by the template's rules with the parameters substituted:

- `with` may only carry parameters the template declares, every declared
parameter must be supplied, and each value must be a string. A template without
parameters may be expanded with no `with` or an empty object.
- Parameter values are written once and are not scanned for placeholders again,
so braces in a supplied value stay literal text.
- The substituted rules are validated and compiled like rules written directly:
path syntax, function and lookup names, wildcard alignment, source and target
conflicts, stock lookup restrictions and the requirement that the table produce
something all apply after substitution. Rule numbers in compiler errors count
the rules after expansion.
- Every template must be used by an expand rule.
- Expansion happens before the chain is built, so the generated chain contains
no template, no parameter and no trace of the expansion.

The example above expands the two `expand` entries into four ordinary rules,
and creates no runtime object for the template.

## What the compiler refuses

Everything that a stock operation could not express is refused while the table
is compiled, not on the first document:

- **target conflicts**: two rules writing the same leaf; a target that is both a
  value and an object (`x` and `x.y`); a target mixing an object member beside
  `[]` (`lines[].code` and `lines.tag`); two defaults on one leaf; a default
  under a produced target.
- **source conflicts**: one source path both a value and an object; a source
  that is a prefix of another; a source both mapped and dropped; a source
  dropped twice; a drop under or above another source.
- **rule shapes**: unknown fields, wrong types, a function name that is not an
  identifier or not known, both or neither of `from` and `args`, an empty
  `args` array, a path that is empty or malformed, a constant of a type the
  modifier cannot spell.
- **lookup tables**: a `lookups` member that is not an object, an invalid lookup
  name, a definition with extra fields, neither or both of `entries` and
  `reverseOf`, empty `entries`, an empty key, a `null` or container entry value,
  a malformed `normalize`, a `reverseOf` naming itself, an unknown table or a
  reverse table, reversing a non-string, empty or duplicated value, a derived
  key that is empty or collides after `normalize`, and an unused table. A
  lookup rule missing `from`, `to`, `lookup` or `unknown`, an unknown policy, a
  misplaced `default`, mismatched `[]` counts, or a target ending in `[]` is
  refused too.
- **table options**: a `mode` that is not `"runtime"` or `"stock"`, a `dedupe`
  that is not a boolean or appears outside stock mode, every stock lookup
  restriction listed under [Lookup modes](#lookup-modes), a `title`,
  `description` or `intent` that is not a string, and metadata placed on a
  rule, lookup table or template.
- **templates**: a `templates` member that is not an object, an invalid template
  name, a definition with extra fields, a `params` array that is not an array of
  unique identifiers, a missing, malformed or empty `rules` array, a template
  rule using `expand`, a stray brace or a placeholder naming an undeclared
  parameter, an unused parameter, an unused template, and an expand rule naming
  an unknown template, carrying extra fields, supplying a missing, undeclared or
  non-string parameter, or producing a rule that the checks above refuse.

Every error returned by `mapping` begins with `mapping: ` and names the rule
index (`mapping: rule 1: ...`) or template (`mapping: template "x": ...`) where
the problem is. Rule numbers count the rules after template expansion.
`CompileJSON` and `ChainJSON` wrap a malformed table document as
`mapping: decoding table: ...`.

## Editor schema

[schema/mapping-table.schema.json](../schema/mapping-table.schema.json) is a
JSON Schema (draft-07) for a table file. Editors that read JSON Schema — VS Code
with `json.schemas`, JetBrains IDEs, or an AI agent handed the file — use it for
completion and structural diagnostics: members, rule kinds, path syntax,
identifier spelling, lookup and template shapes, and the `dedupe`/`mode`
pairing. It is a syntax aid only. Cross-rule checks are not expressible in a
JSON Schema, so the compiler remains the authority: a table the schema accepts
can still be refused for wildcard alignment, source or target conflicts, an
unknown function or lookup, an unused lookup table or template, a placeholder
naming an undeclared parameter, or a stock lookup restriction. Compile every
table before trusting it.

A table file carries no `"$schema"` member because the compiler refuses unknown
fields; associate the schema from the editor instead. In VS Code:

```json
{
  "json.schemas": [
    {
      "fileMatch": ["**/*.mapping.json"],
      "url": "./schema/mapping-table.schema.json"
    }
  ]
}
```

Outside a checkout, use
<https://raw.githubusercontent.com/emmansun/golt/main/schema/mapping-table.schema.json>.
Inside templates, string values may hold `{param}` placeholders whose
substituted text is only checked at compile time, so the schema accepts those
strings as non-empty strings instead of paths or identifiers.

## The generated chain

The steps appear in a fixed order, each only when the table needs it. When
`"mode": "stock", "dedupe": true` has at least one shared group, the first
three steps are the gather shift, the dictionary shift and the main shift
described below; the optional steps follow them and their step indices shift
accordingly.

1. **gather shift** — deduped stock only. A root `*` rule copies every input
   member under `_golt_input`; each top-level member a deduped rule reads gets
   a literal branch whose `@` child copies it and whose literal children write
   each deduped rule's source value to `_golt_dict.g<group>.r<rule>` (one slot
   per rule sharing a source path).
2. **dictionary shift** — deduped stock only. A root `*` rule keeps
   `_golt_input`; each group maps every gathered slot through one copy of the
   table entries into `_golt_codes.g<group>.r<rule>`, with the group's
   `keep`/`default` fallback under `*`.
3. **shift** — always present. Carries every copy, the value a function rule
   converts in place, the source arguments a function rule reads, and each
   lookup rule's source and target placeholder. In runtime mode a lookup rule
   stashes its source under `_golt_mapping` and writes a placeholder. In stock
   mode the source node becomes a composite: each entry is an escaped literal
   child with a `#(constant)` leaf, the `unknown` policy adds a `*` child, and a
   `#(_golt_p<rule>)` special key writes the placeholder. A drop rule becomes a
   leaf whose right hand side is `null`, which claims the input and writes
   nothing. In deduped stock mode this is the main shift: its `_golt_input`
   branch holds the business shift tree, its `_golt_codes` branch copies each
   mapped code to its rule target, and a deduped lookup rule contributes only
   its placeholder (the dictionary did the lookup).
4. **default** with an empty spec — only when a function rule has no source
   argument. It turns a null shift output (nothing matched) into `{}` so the
   modify step can create the target instead of walking `null`.
5. **modify-overwrite-beta** — when the table has a function rule or a runtime
   lookup rule; stock lookups produce no modify step. Each target key carries a
   `?` suffix when the level is driven by the shift output, so a missing source
   leaves no empty containers behind; a target created from constants is
   written without `?`. A runtime lookup rule calls
   `=_golt_lookup('<table-id>',@(depth,path))` at its leaf; its ancestors carry
   `?` like function rules, while the leaf itself is written into the container
   the shift placeholder created. A literal key beginning with `+`, `~` or `_`,
   which modify would read as a write mode prefix, is escaped with a leading
   `\`.
6. **default** — when the table has default rules.
7. **remove** — when a function rule has source arguments or the table has
   lookup rules. Runtime lookup sources are stashed at paths shaped
   `_golt_mapping.r<rule>.a<arg>`. Runtime and stock lookups both write a
   placeholder, `_golt_mapping_p<rule>` inside the target's parent (or
   `_golt_mapping.p<rule>` at the root), to create the target containers
   without writing the leaf. The temporary member is `_golt_mapping` (with `_`
   appended while the table itself targets that name). This step deletes the
   arguments, placeholders and temporary member.

The compiled spec is validated with `golt.Chain` before it is returned, so a
compiler bug surfaces as `mapping: generated spec could not be compiled: ...`
rather than as a chain that fails at run time.

The documented table compiles to:

```json
[
  {
    "operation": "shift",
    "spec": {
      "order": {
        "id": "orderId",
        "secret": null
      },
      "items": {
        "*": {
          "sku": [
            "lines[&1].code",
            "_golt_mapping.r3.a0[&1]",
            "lines[&1].label"
          ],
          "qty": "lines[&1].quantity",
          "unit": "_golt_mapping.r3.a2[&1]"
        }
      }
    }
  },
  {
    "operation": "modify-overwrite-beta",
    "spec": {
      "lines?": {
        "*?": {
          "quantity?": "=toInteger",
          "label?": "=concat(@(3,_golt_mapping.r3.a0[&1]),'-',@(3,_golt_mapping.r3.a2[&1]))"
        }
      }
    }
  },
  {
    "operation": "default",
    "spec": {"currency": "USD"}
  },
  {
    "operation": "remove",
    "spec": {"_golt_mapping": ""}
  }
]
```

In the shift step each `items.*` instance writes its own instance of
`lines[&1]`, and the source arguments of the `concat` rule are stashed beside
it. The modify step then overwrites the label and quantity at the level the
shift created. A JSON writer that follows `encoding/json` spells `&` as
`\u0026` in the text; that is the same string, and `golt.Decode` reads it back
as `&`.

## Lifting a legacy chainr spec to a table

A legacy chainr spec — hand-written or inherited — can be proposed as a mapping
table with the `lift` package when it uses the shapes the compiler emits or the
legacy constant dispatch form: shift copies, literal keys, wildcard alignment
and aggregation, null writers for drops, default steps, modify-overwrite-beta
expressions, stock literal lookup dispatch, and literal entry keys whose values
hold `#VALUE` writers, including the dedupe layout. A spec generated from a
mapping table is the canonical case and is always recognized. Everything else is
rejected with a reason code: lifting is a strict subset with no partial lift
and no raw pass-through, and a lifted candidate must still be verified on
fixtures before adoption. A lifted legacy constant dispatch becomes a stock
lookup whose placeholder can leave an empty container on a null input or an
unmatched input without a keep or default fallback; the lift records that known
difference as an `adoptionBlock`, so a verified fixture gate on other inputs
still does not authorize automatic adoption. `goltverify -lift
-spec spec.json -fixtures fixtures/` pairs the proposal with the strict `verify`
comparison; see [lift.md](lift.md).

## Provenance

A chain returned by `Compile` or `Chain` keeps the mapping from its generated
spec rules back to the table that produced them, available as
`chain.Provenance()`:

```go
provenance := chain.Provenance() // *golt.Provenance; nil for a hand written spec
```

`Provenance.Rules` holds one `RuleOrigin` per reportable rule, keyed by the
step index and the canonical rule path a trace uses. Its `Origin` says which
business rules (`businessRules`, 0-based rule positions after template
expansion) and lookup tables (`tables`) produced the rule, which table entries
a generated entry rule stands for (`tableEntries`), and its kind: `rule` for an
ordinary business rule, `table-entry` for one expanded lookup entry,
`table-fallback` for the `keep`/`default` fallback of a lookup, and `generated`
for a helper the compiler added. `Provenance.Tables` describes each lookup
table the table defines and uses: its name, its compile mode, the business
rules that read it, and its entries in table order.

A trace of the compiled chain copies that origin onto each `RuleCoverage` and
reports per-table entry coverage under `Coverage.Tables` (covered and uncovered
entries, total and used counts) for both runtime and stock mode;
`Coverage.UnusedRules` skips generated table, fallback and helper rules so a
dictionary does not hide an unused business rule. See [trace.md](trace.md) for
the report shape.

With stock dedupe the gather and scatter rules and the dictionary's root copy
have kind `generated`; each dictionary entry rule is `table-entry` and each
fallback rule is `table-fallback`, both listing every business rule in their
group, so one matched entry or fallback covers all of them. The business rules
keep their origins in the main shift under the `$._golt_input` prefix, and the
step indices are the gather shift (0), the dictionary shift (1) and the main
shift (2), with later optional steps following. Because the gather shift's
root `*` rule claims every top-level member, `Coverage.UnmatchedInput` normally
reports nothing for a deduped chain; table coverage and unused rules are where
a data gap shows.

## API

```go
table, err := os.ReadFile("mapping.json")
if err != nil {
	return err
}

// The chainr spec the table stands for, as a *golt.Array.
spec, err := mapping.CompileJSON(table)
if err != nil {
	return err // *golt.SpecError or a plain error naming the rule
}

// Or compile straight to the Chainr that runs it.
chain, err := mapping.ChainJSON(table)
if err != nil {
	return err
}

out, err := chain.Transform(document, nil)
```

`Compile` and `Chain` take a table already decoded by `golt.Decode`, and
`CompileJSON` / `ChainJSON` read the JSON text directly (comments included,
through `golt.Decode`). The compiled chain is a stock `*golt.Chainr`, so
`Transform`, `TransformRange`, `Trace` and the rest work on it unchanged, and
several goroutines can share it.

When a table has runtime lookup rules, compiling it registers the modifier
function `mapping.LookupFunctionName` (`_golt_lookup`) with `golt` for the
process. The resolved table data is kept behind a content-derived id carried in
the spec, so an identical lookup rule shares one entry, and the function reads
it safely from concurrent transforms. A compiled spec containing `_golt_lookup`
is not a portable JOLT spec: another JOLT implementation treats the unknown
function as returning its first argument. Run such tables through `mapping` in
golt rather than exporting the generated spec.

A stock lookup rule registers nothing and produces no `_golt_lookup` call. Its
compiled spec is stock JOLT (apart from any function rule, which calls a
modifier function the way a hand written spec would), so it can be exported,
run elsewhere, or replace the table. The entries are expanded into the spec
itself, once per rule; with `"dedupe": true` the rules of a shared group keep
one dictionary in the spec instead.

## Composing fragments

`mapping.Compose` assembles several mapping tables and chainr specs into one
chain and returns both the combined chainr spec and the compiled chain:

```go
spec, chain, err := mapping.Compose(tableA, steps, tableB) // *golt.Array, *golt.Chainr
if err != nil {
	return err
}
```

A fragment is either a mapping table — a `*golt.Object` holding `rules` the way
`Compile` takes it — or a chainr spec, a `*golt.Array` of step objects. Mapping
table fragments are compiled first and their steps follow the fragments in
order; chainr spec fragments contribute their steps as written. The combined
spec is validated as one chain with `golt.Chain`, so a fragment that only
worked alone but conflicts with another is refused.

Provenance survives composition: mapping fragment rule origins are shifted to
the step indices they have in the combined chain, and when two fragments define
a lookup table with the same name the later one is renamed with a `#2` suffix
(`#3` when that is taken) in provenance and trace coverage. The generated specs
already carry content-derived ids rather than table names, so renaming changes
only the report names. Fragments that read lookup tables each keep their own
lookup observer, tried in fragment order. `ComposeJSON` is the same for the
JSON text of an array of fragments (`[{table}, [step, ...], ...]`).

## Command line

`cmd/goltmap` compiles a table, composes fragments, or runs the result over one
document:

```sh
go run ./cmd/goltmap -table mapping.json                  # the chainr spec on stdout
go run ./cmd/goltmap -table mapping.json -out spec.json   # write it to a file
go run ./cmd/goltmap -table mapping.json -input in.json   # transform one document
go run ./cmd/goltmap -table mapping.json -hash             # lowercase SHA-256 of the canonical spec
go run ./cmd/goltmap -compose fragments.json              # one chainr spec from fragments
go run ./cmd/goltmap -compose fragments.json -input in.json
go run ./cmd/goltmap -compose fragments.json -hash
go run ./cmd/goltmap -table mapping.json -explain                   # static rule, lookup and template view
go run ./cmd/goltmap -table mapping.json -explain -text            # readable review listing
go run ./cmd/goltmap -before old.json -after mapping.json          # rule-level diff as JSON
go run ./cmd/goltmap -before old.json -after mapping.json -text   # review summary
go run ./cmd/goltmap -table mapping.json -graph json               # rule relation graph
go run ./cmd/goltmap -table mapping.json -graph mermaid            # Mermaid flowchart
go run ./cmd/goltmap -table mapping.json -graph dot                # Graphviz digraph
go run ./cmd/goltmap -table mapping.json -witness                 # witness inputs for coverage gaps
go run ./cmd/goltmap -table mapping.json -witness -fixtures fixtures/  # only gaps the fixtures miss
go run ./cmd/goltmap -table mapping.json -fixtures fixtures/         # replay fixtures through the table
go run ./cmd/goltmap -before old.json -after mapping.json -fixtures fixtures/  # fixture impact report
go run ./cmd/goltmap -table mapping.json -error-format json         # errors as one JSON object on stderr
```

`-out` redirects the JSON result; without it the result goes to stdout. The
command writes indented JSON, except with `-hash`, which writes only the
lowercase hexadecimal SHA-256 of the canonical spec JSON (`golt.CanonicalHash`)
and a newline, ready for a build or seed step. With `-before` and `-after` it
writes the rule-level diff instead of a compiled spec; adding `-fixtures`
replays those fixtures through both tables and writes the fixture impact
report instead. `-text` renders either comparison as text, and `-fail-on-diff`
exits 1 when the tables differ after writing the report. With `-graph` it
writes the rule relation graph in the named format instead of a compiled spec.
With `-explain` it writes the static rule, lookup and template view of the
table. With `-witness` it writes the witness report of the table, optionally
narrowed by `-fixtures`. With only `-table` and `-fixtures` it replays every
fixture through the compiled chain and writes one result per fixture; a fixture
whose transform fails is reported in its own result and the command exits 1
after writing the report.

`-fixtures` names either a file or a directory. A file holds a JSON array of
`{"name", "input"}` objects; fixture names must be non-empty and unique. A
directory holds one input document per `*.json` file, named after the file
without the extension, and other files are ignored; an empty directory is an
error rather than a silent "no fixtures".

Every JSON review report — `-explain`, `-graph json`, `-witness`, the rule diff
and the fixture reports — carries `"schemaVersion": 1`
(`mapping.SchemaVersion`) so a consumer can tell which report shape it is
reading.

| flag | meaning |
| --- | --- |
| `-table` | the mapping table to compile |
| `-compose` | a JSON array of mapping table or chainr fragments to combine; give exactly one of `-table` and `-compose` |
| `-input` | a document to transform with the table or composed chain instead of writing the spec |
| `-hash` | write only the canonical spec content hash; cannot be combined with `-input` |
| `-explain` | write the static rule, lookup and template view of the table; needs `-table` |
| `-graph` | write the rule relation graph of the table as `json` (the edge list), `mermaid` (a flowchart) or `dot` (a Graphviz digraph); needs `-table` and cannot be combined with `-compose`, `-input`, `-hash`, `-explain`, `-witness`, `-before`/`-after`, `-text`, `-fixtures` or `-fail-on-diff` |
| `-witness` | write witness inputs for the rules and lookup entries the fixtures did not cover; needs `-table` and cannot be combined with `-input`, `-hash`, `-fail-on-diff`, `-explain`, `-graph` or `-before`/`-after` |
| `-fixtures` | a fixture file or directory of fixture documents; used with `-witness`, with `-before` and `-after`, or with `-table` alone to replay the fixtures through one table |
| `-before`, `-after` | compare two mapping tables at the rule level, or replay fixtures when `-fixtures` is given; cannot be combined with `-table`, `-compose`, `-input`, `-hash`, `-explain`, `-graph` or `-witness` |
| `-text` | with `-explain`, `-witness`, `-fixtures` or `-before` and `-after`, write the text summary instead of JSON |
| `-fail-on-diff` | with `-before` and `-after`, exit 1 when the tables differ, after writing the report |
| `-out` | write the result to this file instead of stdout |
| `-error-format` | write failures to stderr as `text` (the default) or as one JSON object with a stable code and location; see [Structured errors](#structured-errors) |
| `-version` | print the command version and exit |

| exit | meaning |
|---|---|
| 0 | success (`-h` and `-version` included) |
| 1 | the table or fragments were rejected, the input or a fixture could not be decoded, the transform failed, one fixture failed in a `-fixtures` run or `-fail-on-diff` saw a difference |
| 2 | the arguments are wrong, or a file could not be read or written, including a fixture directory with no `*.json` files |

### Structured errors

Every error returned by `mapping` is a `*mapping.Error`: it keeps the stable
text as `Error()` and carries a machine readable `Code` plus, when known, the
business rule index (`Rule`), the JSON path in the table (`Path`), and the
`Lookup`, `Template` or `Fixture` it concerns. `mapping.AsError` returns it from
an error chain, and `errors.As` works too. The codes are:

| code | meaning |
| --- | --- |
| `decode-error` | JSON text could not be decoded |
| `invalid-table` | table level shape or value is wrong |
| `invalid-rule` | a rule is malformed or names something the compiler does not have |
| `rule-conflict` | two rules read or write the same place incompatibly |
| `invalid-lookup` | a lookup table definition or use is wrong |
| `invalid-template` | a template definition or expansion is wrong |
| `invalid-path` | a mapping path a stock operation cannot express |
| `invalid-fixture` | a fixture list or fixture replay is wrong |
| `invalid-fragments` | fragments cannot be combined |
| `internal-error` | the generated output failed, not the table |

Rule indexes count expanded rules, and paths point into the table document
(`$.rules[0].fn`, `$.lookups.country.entries`, `$.templates.line.rules[0].from`),
with `$[i]` for a fragment. With `-error-format json` `goltmap` and `golttrace`
write a failure to stderr as one compact line:

```json
{"error":{"code":"invalid-rule","message":"mapping: rule 0: unknown function \"nope\"","rule":0,"path":"$.rules[0].fn"}}
```

Fields that do not apply are omitted; `rule` is present for rule 0. Failures
outside the mapping package use a fallback code: `usage`, `io-error`,
`mapping-error`, `decode-error`, `invalid-spec`, `invalid-bundle`,
`no-candidate`, `unverified-candidate`, `blocked-candidate`, `stale-preview`,
`output-exists`, `no-witnesses`, `transform-error` or `internal-error`.
`output-exists` refuses an existing bundle or witness fixture destination
(exit 2), `no-witnesses` reports a `golttrace -witness-fixtures-out` run with
no witnesses to write (exit 1), `stale-preview` refuses a witness write whose
`-expect-report-hash` does not match the generated witness report (exit 1, no
file created; see [trace.md](trace.md#command-line)), and `invalid-bundle`
reports a `goltreview -validate-bundle` bundle that fails validation (exit 1;
see [review.md](review.md#standalone-validation)). `-error-format text` is
the default and
prints the same
`command: message` line the commands always printed for failures after flag
parsing. A flag parse error keeps the standard flag error and usage text on
stderr (exit 2); with `-error-format json` it becomes one `usage` JSON object
instead.

## Explaining a table

`mapping.Explain` and `mapping.ExplainJSON` return a static, read-only view of
a table: what each business rule means, which lookups and templates it uses,
and which generated spec rules it compiles to, without running any input. The
view is derived from the same parse and compile steps as `Compile`, so it never
accepts a table compilation would refuse, and it never modifies the table.

`TableExplanation` carries:

- `metadata` when the table sets any of `title`, `description` or `intent`;
  the metadata is documentation only and never changes the compiled spec.
- `options` (`mode`, `dedupe`) and `chain` (canonical spec hash and the step
  operations in order).
- `rules`: one entry per business rule after template expansion. Each carries
  the rule summary fields, `fillsRule` on a default that fills another rule's
  target, `defaults` on the producing rule naming those defaults, and
  `generated` listing the spec rules the business rule became. Repeated lookup
  entry rules are folded into one `generated` entry with `count` and `entries`
  so a large lookup does not turn the explanation into the generated spec.
- `lookups`: each table in declaration order with its entries, `normalize`,
  `reverseOf` and the business rules that read it.
- `templates`: each definition in declaration order with its parameters,
  rules and the expanded rule indexes that used it.

`Text()` renders the same view as a compact listing for reading or review;
the JSON form is the stable interchange format. Coverage, matched rules and
lookup entries a document used are runtime facts and belong to `Trace`, not
here. On the command line use `goltmap -table mapping.json -explain`, with
`-text` for the readable listing.

```go
explanation, err := mapping.ExplainJSON(tableJSON)
if err != nil {
        return err
}
fmt.Print(explanation.Text())
```

## Diffing two tables

`mapping.Diff` and `mapping.DiffJSON` compare two tables at the business rule
level. Both tables are validated and compiled exactly as `Compile` does, so a
diff never accepts a table compilation would refuse. The result (`*TableDiff`)
reports rule, lookup, template and option changes, and keeps the compiled chain
difference in `Chain` instead of mixing generated output into the rule list:

- `Rules` lists one entry per changed business rule after template expansion.
  `status` is `added`, `removed`, `changed` or `moved`; `beforeIndex` and
  `afterIndex` are the 0-based expanded rule positions used by provenance and
trace. Unchanged rules are matched by their identity (copy source and target,
  function target and name, default target, drop source, lookup source, target
  and table), so an insertion does not renumber every later rule. A rule whose
  identity changed in place is paired by its stable half (copy source, function
  or default target, lookup source and target) or by position; `changes` names
  the differing fields of the before and after snapshots (`from`, `to`, `fn`,
  `args`, `lookup`, `unknown`, `default`, `template`, `with`).
- `Lookups` lists added and removed lookup tables and changed definitions
  (`reverseOf`, `normalize`, entry order) with entry changes. An entry value
  change is `changed`; a rename is reported only when the old and new tables
  each have exactly one key holding that value, otherwise the change is a
  removal plus an addition. A `reverseOf` table is derived, so when both sides
  are reverse tables only their definitions are compared; the entries are
  reported once on the source table.
- `Templates` lists template definition changes by name; changes caused by an
  expand rule's arguments show up on the expanded `Rules` entries through
  `template` and `with`.
- `OptionsChanged` compares `mode` and `dedupe`. `Chain.SpecChanged` compares
  the canonical spec hashes and lists the step operations on each side;
  `Chain.GeneratedOnly` is true when the spec hash changed while no rule,
  lookup or template changed (for example an option change). `Equal` is true
  only when options, business rules and the compiled spec all match.
- `Text()` renders a compact review summary; the JSON form is the stable
  interchange format. Both are deterministic: no timestamps and fixed order.

```go
diff, err := mapping.DiffJSON(beforeJSON, afterJSON)
if err != nil {
        return err
}
fmt.Print(diff.Text())
```

The same comparison is available from the command line with `-before` and
`-after`, and in the playground **Diff** tab: pin the current table as the
baseline, edit the table, and the tab lists changed rules with their before and
after text, lookup, template and option changes, the compiled chain, and the
fixtures the change affects. The report's copy button returns the JSON view.
See [editing.md](editing.md) for how it fits into a safe edit loop.

## Replaying fixtures against a change

`mapping.AffectedFixtures` and `mapping.AffectedFixturesJSON` take two tables
and a list of fixtures, compile both tables exactly as `Diff` does, and trace
every fixture through both chains. Each fixture gets one status:

- `changed`: the before and after outputs differ. The fixture needs its
expected output reviewed.
- `candidate`: the outputs match, but the fixture touched a changed business
  rule, a changed lookup entry, or a lookup table whose definition changed
  (`normalize`, `reverseOf` or entry order). The rule or entry may only
  produce the same output for this input; the match is advisory and meant for
  review, not a proof of impact.
- `unaffected`: the outputs match and the fixture touched no changed target.

`matches` names the changed target and the side that exercised it: `rule` with
its expanded rule index on the before or after side, `lookup` for a table level
change, and `table-entry` for a specific entry. Changed rules come from `Diff`,
so moved rules and template effects match the same way as changed fields.
Lookup entries are compared on each resolved table, so changes to a forward
table also show up as entry changes on a table derived with `reverseOf` even
though the diff reports the derived entries on the source table.

```go
report, err := mapping.AffectedFixturesJSON(beforeJSON, afterJSON, fixtures)
if err != nil {
        return err
}
fmt.Print(report.Text())
```

Fixtures are reported in name order and their matches are sorted by kind, side,
rule index, table and entry. The report carries no timestamps and does not
modify the tables or fixture inputs. On the command line use `-before` and
`-after` together with `-fixtures`; `-text` and `-fail-on-diff` work the same
way as for the rule diff.

The comparison contract of `AffectedFixtures` is unchanged: it keeps comparing
both tables with the semantic comparison it has always used, so a difference
only in object member order or in how a number is written is not on its own a
`changed` fixture, and its purpose is to point at the fixtures that touched a
changed rule. For a strict output comparison between two programs — object
member order and number literals significant, with a gate for adoption and a
trace summary for diagnosis — use the `verify` package and the `goltverify`
command; see [verify.md](verify.md).

## Running fixtures through a table

`mapping.RunFixtures` and `mapping.RunFixturesJSON` replay a list of fixtures
through one table and return a `FixtureRunReport`:

- `schemaVersion` is `mapping.SchemaVersion` (1).
- `results` holds one `FixtureResult` per fixture, in the order supplied: `name`,
  `ok`, and `out` (the encoded output document as a string) on success, or
  `error` when that fixture's transform or encoding failed. One failing fixture
  never stops the others; a table that compilation refuses fails the call
  before any fixture runs, and a missing or duplicate fixture name is refused
  with `invalid-fixture` naming the fixture.

`Text()` renders a compact summary. `RunChainFixtureInputs` is the same report
for tools that already hold a compiled chain and raw fixture input text: each
input is decoded on its own, and a fixture with no input or malformed JSON
becomes that fixture's error instead of failing the call.

```go
report, err := mapping.RunFixturesJSON(tableJSON, fixtures)
if err != nil {
        return err
}
for _, result := range report.Results {
        // result.Name, result.OK, result.Out or result.Error
}
```

On the command line use `goltmap -table mapping.json -fixtures fixtures/`;
`-text` writes the summary, and any fixture that fails sets exit status 1 after
the report is written.

## Coverage witnesses

`mapping.Witnesses` and `mapping.WitnessesJSON` look at the business rules and
lookup entries the supplied fixtures did not exercise and return one minimal
input document for each gap. The witness is advice for the caller, not a
fixture file: with no fixtures every reachable rule and lookup entry gets a
witness. In the playground this report appears in **Review** under **Witness
candidates**, where a candidate can be loaded into the Input pane or saved as
a fixture.

- A witness for a rule uses the rule's source path, one scalar string for the
  value and one element for each array wildcard. Function arguments merge into
  one document along their shared prefixes; a function whose arguments are all
  constants is reached with `{}`. A lookup rule uses the first reachable entry
  key as its source value. Default rules are not traced as rules and get no
  witness.
- A witness for a lookup entry uses the first rule that reads the table and the
  entry key as the value. Entry keys are reachable when the table's `normalize`
  steps leave the key unchanged, because normalization steps are idempotent.
- Every generated witness is traced through the compiled chain before it is
  reported. A target whose generated input does not cover it, or a lookup entry
  whose key is changed by `normalize`, is reported in `gaps` with a reason
  instead of a witness. A witness therefore never names a target it does not
  cover.
- Reports follow rule order, then table order and entry order. `Text()` renders
the witnesses and gaps as a compact summary; the JSON form is the stable
interchange format. The table and fixture inputs are not modified.

```go
report, err := mapping.WitnessesJSON(tableJSON, fixtures)
if err != nil {
        return err
}
for _, witness := range report.Witnesses {
        // witness.Kind is "rule" or "table-entry"; witness.Input is the document
}
```

On the command line use `goltmap -table mapping.json -witness`; with `-fixtures`
the report lists only the gaps the fixtures left, and `-text` writes the summary.

## Rule relation graph

`mapping.Graph` and `mapping.GraphJSON` export the relations between a table's
rules and the paths, lookup tables and templates they touch. The graph is
derived from the same parse as `mapping.Explain`, validates the table exactly
as `mapping.Compile` does, and does not modify the table or expand lookup
entries. A lookup table is one node regardless of its entry count.

Nodes are grouped by kind, each with a stable `id`, `kind`, `label` and the
value that identifies it (`path`, `rule`, `table` or `template`):

| node kind | id form | meaning |
| --- | --- | --- |
| `input` | `input:<path>` | an input path read by at least one rule |
| `rule` | `rule:<index>` | one business rule after template expansion |
| `lookup` | `lookup:<name>` | one lookup table, aggregated over its entries |
| `template` | `template:<name>` | one reusable template definition |
| `output` | `output:<path>` | a target path written by at least one rule |

Edges are directed `from`/`to` node IDs with a `kind`:

| edge kind | from -> to | meaning |
| --- | --- | --- |
| `reads` | input -> rule | a rule source path, including each source argument of a function rule |
| `writes` | rule -> output | the target of a copy, function, lookup or default rule |
| `lookup` | rule -> lookup | a lookup rule reading that lookup table |
| `reverseOf` | lookup -> lookup | a derived lookup table naming its forward table |
| `expands` | template -> rule | the business rule an `expand` entry produced |
| `fills` | rule -> rule | a default rule filling the target of the producing rule |

Drop rules read a path and write none. Constant arguments of a function rule
create no input node. `GraphJSON` returns the graph in JSON, the stable
interchange form:

```go
graph, err := mapping.GraphJSON(tableJSON)
if err != nil {
        return err
}
fmt.Print(graph.Mermaid()) // flowchart LR
```

`Graph.Mermaid()` renders a `flowchart LR` and `Graph.DOT()` renders a Graphviz
`digraph`. Both use positional node IDs (`n0`, `n1`, ...) so path characters
stay in quoted labels; Mermaid labels are escaped with numeric entity codes and
DOT labels with backslash escapes. Node order is input paths sorted
lexicographically, rules in rule order, lookup tables and templates in table
order, then output paths sorted; edges are sorted by their source node, kind
and target node. JSON, Mermaid and DOT output are deterministic and carry no
timestamps. In the playground the **Graph** tab draws the same graph as a
deterministic SVG diagram with kind filters and neighbour highlighting;
**Mermaid** and **DOT** switch to the exact text renderings above, which the
copy button copies. On the command line use
`goltmap -table mapping.json -graph json`, `-graph mermaid` or `-graph dot`;
`-out` writes the result to a file.

## Checking a table before you ship it

A compiled mapping is traced like any other chain: `golttrace -table` compiles
the table first, then reports every step, the input leaves no rule claimed and
the rules the input did not exercise, plus which entries of each lookup table
the run used. `-strict` turns a gap into a non-zero exit status, which makes a
full-coverage fixture a gate. The report format and the coverage rules are in
[trace.md](trace.md).

```sh
go run ./cmd/golttrace -table mapping.json -input in.json -strict
```

Before running it, `goltlint` checks the table or a compiled spec for unknown
functions and lookup tables, duplicate dictionary subtrees, colliding
`ruleSetId`/`version` pairs and specs hidden in escaped JSON strings; see
[lint.md](lint.md).

```sh
go run ./cmd/goltlint -table mapping.json
go run ./cmd/goltmap -table mapping.json -out spec.json && go run ./cmd/goltlint -spec spec.json
```
