# Mapping tables

`mapping` compiles a declarative mapping table — "this input path goes to that
output path, optionally through a function, with defaults and drops" — into an
ordinary chainr spec.

The generated spec uses only the stock `shift`, `modify-overwrite-beta`,
`default` and `remove` operations, so a compiled mapping is JOLT behaviour like
any hand written spec: it can be inspected, written out, traced, or replaced. A
table adds no DSL extension and changes nothing in the
[compatibility contract](semantics.md); what the generated spec does is what a  
JOLT implementation does with it.

The [playground](https://emmansun.github.io/golt/) runs the same compiler in
the browser: switch the rules select to **Mapping table**, open **Compiled
spec** to read the chainr the table expands to, and **Trace** to see the run.

## The table

A table is a JSON object with one member, `rules`, holding a non-empty array of
rule objects:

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

A rule has one of four kinds — copy, function, default or drop — and any other member is refused:

| Rule | Meaning |
| --- | --- |
| `{"from": path, "to": path}` | copy the value at `from` to `to` |
| `{"to": path, "fn": name, "from": path}` | copy `from` to `to` and call `name` on the value in place |
| `{"to": path, "fn": name, "args": [arg, ...]}` | compute `to` by calling `name` over the arguments |
| `{"to": path, "default": scalar}` | fill `to` when it is missing or null |
| `{"from": path, "drop": true}` | claim `from` and write nothing |

A table must contain at least one rule that maps input to output — a copy, a
function with `from`, or a function with a source argument. A table of only
defaults and drops has nothing to compute its output from and is refused.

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

Every error returned by `mapping` begins with `mapping: ` and names the rule
index (`mapping: rule 1: ...`) where the rule is the problem. `CompileJSON` and
`ChainJSON` wrap a malformed table document as `mapping: decoding table: ...`.

## The generated chain

The steps appear in a fixed order, each only when the table needs it:

1. **shift** — always present. Carries every copy, the value a function rule
   converts in place, and the source arguments a function rule reads. A drop
   rule becomes a leaf whose right hand side is `null`, which claims the input
   and writes nothing.
2. **default** with an empty spec — only when a function rule has no source
   argument. It turns a null shift output (nothing matched) into `{}` so the
   modify step can create the target instead of walking `null`.
3. **modify-overwrite-beta** — when the table has any function rule. Each
   target key carries a `?` suffix when the level is driven by the shift
   output, so a missing source leaves no empty containers behind; a target
   created from constants is written without `?`. A literal key beginning with
   `+`, `~` or `_`, which modify would read as a write mode prefix, is escaped
   with a leading `\`.
4. **default** — when the table has default rules.
5. **remove** — only when a function rule has source arguments. The arguments
   are stashed under a temporary member, `_golt_mapping` (with `_` appended
   while the table itself targets that name), at paths shaped
   `_golt_mapping.r<rule>.a<arg>`, and this step deletes it.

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

## Command line

`cmd/goltmap` compiles a table, either to its chainr spec or over one document:

```sh
go run ./cmd/goltmap -table mapping.json                  # the chainr spec on stdout
go run ./cmd/goltmap -table mapping.json -out spec.json   # write it to a file
go run ./cmd/goltmap -table mapping.json -input in.json   # transform one document
```

`-out` redirects the JSON result; without it the result goes to stdout. The
command writes indented JSON.

| exit | meaning |
|---|---|
| 0 | success (`-h` included) |
| 1 | the table was rejected, the input could not be decoded, or the transform failed |
| 2 | the arguments are wrong, or a file could not be read or written |

## Checking a table before you ship it

A compiled mapping is traced like any other chain: `golttrace -table` compiles
the table first, then reports every step, the input leaves no rule claimed and
the rules the input did not exercise. `-strict` turns a gap into a non-zero
exit status, which makes a full-coverage fixture a gate. The report format and
the coverage rules are in [trace.md](trace.md).

```sh
go run ./cmd/golttrace -table mapping.json -input in.json -strict
```
