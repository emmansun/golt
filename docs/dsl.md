# The JOLT JSON Transform DSL

A JOLT spec is a JSON program: a JSON document that describes how to turn
another JSON document into a third one. This guide explains that language the
way a reader needs to learn it — starting from the shape of the problem, building
the mental model, then walking through every operation, the mapping table form,
one complete worked example and the mistakes that catch people most often.

Every spec, input and output in this guide was run through golt; the outputs
shown are golt's outputs. The language itself is JOLT's. golt adds nothing to it
and silently accepts nothing JOLT would refuse; where a behaviour is subtle, the
compatibility contract in [docs/semantics.md](semantics.md) is the authority, and
the [playground](https://emmansun.github.io/golt/) runs specs and tables in a
browser with no install.

There are two ways to write a transformation for golt:

- a **chainr spec** — JOLT's own format, an array of operations, each with its
  own `spec`. golt targets drop-in compatibility with JOLT Community Edition;
  the known deviations are listed in [docs/semantics.md](semantics.md).
- a **mapping table** — golt's compact rule table (`from` / `to` / `fn` /
  `lookup` / `default` / `drop`). It compiles to a chainr spec before it runs,
  so the two forms produce the same kind of program.

Both are covered here. If you want to write mapping tables, the rename below is
a runnable example you can copy, and the chainr chapters can be read as the
explanation of what a table compiles to: every mapping table is compiled into
these operations, and the quirks of the compiled operations are what the
mapping compiler protects you from.

Contents:

1. [What a spec is](#what-a-spec-is)
2. [The mental model](#the-mental-model)
3. [The chainr pipeline](#the-chainr-pipeline)
4. [shift](#shift)
5. [default](#default)
6. [modify-*](#modify-)
7. [remove](#remove)
8. [cardinality](#cardinality)
9. [sort](#sort)
10. [Mapping tables](#mapping-tables)
11. [A worked example](#a-worked-example)
12. [Choosing the form](#choosing-the-form)
13. [Common pitfalls](#common-pitfalls)
14. [Checking a spec with the tools](#checking-a-spec-with-the-tools)
15. [Cheat sheet](#cheat-sheet)
16. [Further reading](#further-reading)

## What a spec is

The smallest useful chainr spec has one step: `shift`. Its `spec` is a tree
whose keys describe where to find data in the input and whose string values say
where the data goes in the output.

Spec:

```json
[{"operation":"shift","spec":{
  "customer":{"name":"clientName"},
  "order":{"amount":"total"}
}}]
```

Input:

```json
{"customer":{"name":"ACME"},"order":{"amount":42}}
```

Output:

```json
{"clientName":"ACME","total":42}
```

There is no loop, no condition and no variable to declare. The spec is data, so
a machine can compile it, trace it, diff two of them and check it before it ever
sees production input.

### Two spellings, one program

```mermaid
flowchart LR
  table["mapping table"] --> compiler["mapping compiler"]
  compiler --> spec["chainr spec: an array of operations"]
  hand["hand-written chainr spec"] --> chain["compiled chain"]
  spec --> chain
  input["input document"] --> chain
  chain --> output["output document"]
```

The same rename as a mapping table:

```json
{"rules":[
  {"from":"customer.name","to":"clientName"},
  {"from":"order.amount","to":"total"}
]}
```

Both produce `{"clientName":"ACME","total":42}` for the input above. Save the
table as `mapping.json` and the input as `input.json`, and run:

```sh
goltmap -table mapping.json -input input.json        # prints the transformed document
```

The command comes from the CLI tools; see
[Install the CLI tools once](../README.md#install-the-cli-tools-once) for
prebuilt binaries or `go install`.

The mapping table is shorter to read; the chainr spec can express things a
table cannot (see [Choosing the form](#choosing-the-form)). Either form runs
through `golttrace`, `goltlint` and `goltverify`; mapping tables also get
`goltmap`'s explain, graph and rule-level diff views.

### Compile time and transform time

A spec lives through two phases and the phases fail differently.

```mermaid
flowchart LR
  text["spec text"] --> decode["decode: comments are whitespace"]
  decode --> compile["compile: operations, paths and call syntax are checked"]
  compile -->|"unknown operation name"| bad["ErrUnknownOp: the name is not registered"]
  compile -->|"malformed spec, path or call"| refused["SpecError (mapping: error for a table): nothing runs"]
  compile --> chain["compiled chain"]
  chain --> run["Transform on a document"]
  run -->|"a path or function yields no value"| skip["that write is skipped; the next alternative may run"]
  run --> output["output document"]
```

- **Compile time** is strict. An unknown operation name fails with an error
  wrapping `ErrUnknownOp`: the name is simply not registered, and a caller can
  register one. A malformed spec fails with a `SpecError` — an unbalanced
  `@(...)` parenthesis, an unparsable `&` reference, an unclosed function
  argument list, a step missing its `spec` — while a table reports a
  structured `mapping:` error. Nothing gets to run with a broken rule. One
  chainr case is deliberately different: a modify step naming a function no
  one registered is accepted, and following JOLT it evaluates to its first
  argument (or writes nothing when it has none); `goltlint` reports the
  unknown name, and a mapping table refuses it at compile time.
- **Transform time** is forgiving. A rule whose path does not resolve, or a
  function that cannot make a value out of the data it was given, is simply "no
  value": that write does not happen, an alternatives list may try the next
  entry, and the transform still succeeds. A missing optional field is not an
  error in JOLT.

This split is deliberate. It means a spec is caught when you write it, while a
document that does not match the expected shape degrades one field at a time
instead of failing the whole pipeline.

### The document model

golt reads JSON the way the reference implementation's own reader does:

- **Object member order is part of the data.** The output keeps the order in
  which keys were written, and `sort` exists precisely because that order is
  real. That is also why golt's own document types (`*golt.Object`,
  `*golt.Array`) replace `map[string]any`.
- **Number literals are preserved.** `42`, `42.0` and `4.2e1` are three
  different literals and survive a pass-through unchanged; numbers are not
  forced through a float and reprinted.
- **Comments are whitespace.** `// line` and `/* block */` comments are allowed
  in specs and inputs wherever whitespace is allowed, and nowhere else — inside
  a string they are text.

## The mental model

Almost all of JOLT is one idea stated three ways:

> A rule has a **left-hand side** that selects something in the input and a
> **right-hand side** that says where that something is written in the output.
> The spec is a tree shaped like the input, mirrored onto a tree shaped like the
> output.

```mermaid
flowchart LR
  subgraph IN_DOC ["input document"]
    I1["customer.name: ACME"]
    I2["order.amount: 42"]
  end
  subgraph RULES ["shift spec"]
    L1["customer"] --> L2["name"]
    L3["order"] --> L4["amount"]
  end
  subgraph OUT_DOC ["output document"]
    O1["clientName"]
    O2["total"]
  end
  I1 -->|"matched at customer.name"| L2
  I2 -->|"matched at order.amount"| L4
  L2 -->|"writes to clientName"| O1
  L4 -->|"writes to total"| O2
```

Two consequences follow immediately, and most spec bugs are a violation of one
of them:

1. **`shift` is a whitelist.** The output contains only what some rule wrote.
   Anything in the input that no left-hand side claims is dropped, silently.
   You do not remove fields from a shift; you simply never copy them.
2. **`default`, `modify-*`, `remove` and `cardinality` walk the spec, not the
   input.** Their spec names the keys to act on and the operation looks them up
   in the document it was handed. `shift` is the one operation that walks the
   input and is driven by it. `sort` needs no spec; it walks the whole document
   and orders every object it visits.

Keep that table in mind:

| Operation | Walks | Result |
| --- | --- | --- |
| `shift` | the input, guided by the spec | a new document containing only what was written |
| `default` | the spec | edits the document it was given |
| `modify-overwrite-beta`, `modify-default-beta`, `modify-define-beta` | the spec | edits the document it was given |
| `remove` | the spec | edits the document it was given |
| `sort` | the whole document — no spec needed | a sorted copy |
| `cardinality` | the spec | edits the document it was given |

## The chainr pipeline

A chainr spec is a JSON array. Each entry is an object with an `operation` and —
for every operation except `sort` — a `spec`:

```json
[
  {"operation":"shift","spec":{...}},
  {"operation":"modify-overwrite-beta","spec":{...}},
  {"operation":"default","spec":{...}},
  {"operation":"sort"}
]
```

The chain runs the steps top to bottom. Each step receives what the previous
step returned, so the last step's output is the transform's output. Steps
cannot see earlier inputs and a chainr cannot contain another chainr; to compose
programs, concatenate their step arrays (or use `mapping.Compose`).

```mermaid
flowchart LR
  src["input"] --> s1["step 1 shift: builds a new document"]
  s1 --> s2["step 2 modify-*-beta: edits in place"]
  s2 --> s3["step 3 default: fills gaps in place"]
  s3 --> s4["step 4 sort: returns a sorted copy"]
  s4 --> out["output"]
```

Eleven operation names map onto seven implementations. The `-beta` and plain
names are aliases of the same step:

| Operation (aliases) | Role in one sentence |
| --- | --- |
| `shift` | copy, rename, reshape, restructure — the only step that builds a new document |
| `default` | put a value where the document has no usable one |
| `modify-overwrite-beta` / `modify-overwrite` | compute and write a field whatever is there now |
| `modify-default-beta` / `modify-default` | compute and write only when the field is absent or `null` |
| `modify-define-beta` / `modify-define` | compute and write only when the key does not exist at all |
| `remove` | delete the keys the spec names |
| `cardinality` | force a field to always be a list (`MANY`) or always a single value (`ONE`) |
| `sort` | reorder every object's keys; takes no `spec` |

Order matters. A step only sees what the steps before it left behind: a `shift`
at the front decides what everything later can still work on, and `default`
usually sits after the reshaping steps so it fills the reshaped document's gaps,
not the input's. Each operation's chapter below explains its own rules; the
[worked example](#a-worked-example) shows them composed.

## shift

`shift` is the largest and most used operation. Its spec has two sides — the
**left-hand side** (**LHS**), matched against the input, and the
**right-hand side** (**RHS**), which decides what is written to the output:

- **Left-hand side keys** form a tree that is matched against the input, level
  by level. Structure in the tree follows structure in the input: an object key
  follows an object member, `*` follows any member or array index.
- **Right-hand side values** are write targets in the output, written in dot
  notation: a path string such as `lines[&1].code` means "field `code` of
  object at index `&1` of array `lines`". `null` discards the matched value,
  and an array of paths writes the same value to several places.

When a left-hand side node is reached with a value, the right-hand side at that
node says where — or whether — to write that value. Literal keys in the tree
copy the same key to the same depth; computed keys and computed write paths
are what make the language worth learning.

A few subsections below include a looping animated diagram. When animation is
unavailable, the still frame shows the finished state, and the caption under it
states the result.

### The plain case

```json
[{"operation":"shift","spec":{"id":"id","name":"name"}}]
```

with input `{"id":7,"name":"ACME","secret":"do not ship"}` produces
`{"id":7,"name":"ACME"}`. `secret` is absent because no rule claimed it — that
is the whitelist at work, and it is why a shift spec doubles as a schema.

### Wildcards and how a key is chosen

A left-hand side key can be literal or computed. The computed forms:

| Left-hand side key | Matches | Captures |
| --- | --- | --- |
| `*` | any single key, at an object or as an array index | nothing |
| `rating-*` | any key starting with `rating-` (at least one character after it) | one capture: the suffix |
| `*-*` | any key with a dash; the earliest middle match wins | two captures |
| `a*b*c*` (three or more `*`) | a reluctant regular-expression pattern | one capture per `*` |
| `a\|b` | either literal key `a` or `b` | nothing |
| `\*` | the literal key `*` — a backslash escapes a special character | — |

When an input key could be claimed by more than one left-hand side key, the
order of decision is fixed:

```mermaid
flowchart TB
  Q["an input key arrives at a spec node"] --> A{"does a literal key of the node equal it?"}
  A -->|"yes"| L["run only that literal branch, whatever it writes"]
  A -->|"no"| C["try computed keys most specific first; the first match runs"]
```

Precisely:

1. **A literal key wins and short-circuits.** If the spec has a literal key
   equal to the input key, that branch runs and no computed key gets a second
   try, whatever the result ([semantics S5](semantics.md#s5-literal-children-win-computed-children-do-not-retry)).
2. **Otherwise computed keys are tried most-specific first**: `&` references
   first, then patterns with three or more stars, then `*-*`, then `prefix-*`,
   then the bare `*`. Within one class the longer canonical form comes first,
   then the lexicographically smaller one; only identical keys fall back to
   spec order. So `{"a*":"a","*b":"b"}` on `{"axb":1}` produces
   `{"b":1}`, whatever order the two keys were written in: `*b` sorts before
   `a*`.

The short-circuit in rule 1 is worth an example. Input
`{"rating-primary":1,"rating-quality":2}` with:

```json
[{"operation":"shift","spec":{
  "rating-*":"captured[]",
  "rating-primary":"explicit"
}}]
```

produces `{"explicit":1,"captured":[2]}`. `rating-primary` matches the literal
key and is written to `explicit`; it is not also written to `captured[]`.

![Animated walkthrough: a literal key beats a wildcard](images/shift-wildcard-precedence.svg)

*Animation — `rating-primary` hits the literal rule and writes `explicit`; the
pattern rule `rating-*` is not tried for it. Only `rating-quality` falls through
to `rating-*`, which appends `2` to `captured`. Output:
`{"explicit":1,"captured":[2]}`.*

### Wildcard copies, and why `*` is not recursion

The most common two-line spec in JOLT is a deep copy: `{"*":"&"}`. On input
`{"a":1,"b":{"c":2}}` it produces exactly `{"a":1,"b":{"c":2}}` — `*` matches
one level, the whole sub-document at `b` is copied as one value, and `&` on the
right means "the key that just matched". A shift does not recurse on its own;
the copied subtree is copied whole and is not re-examined by other rules.

### Following array elements: `&1` and alignment

Arrays are matched like objects: `*` matches an index. What makes array
handling work is the write path.

Spec:

```json
[{"operation":"shift","spec":{
  "items":{"*":{
    "sku":"lines[&1].code",
    "qty":"lines[&1].qty"
  }}
}}]
```

Input `{"items":[{"sku":"X","qty":2},{"sku":"Y","qty":5}]}` produces
`{"lines":[{"code":"X","qty":2},{"code":"Y","qty":5}]}`.

Read the write path `lines[&1].code` from the leaf `sku`:

- `&1` — the key matched one node up the spec tree: the `*` above `sku`, which
  is the array index `0` or `1`. It is the only reference the path uses.
- `&0` — would be the key matched at the node where a reference is used, here
  `sku`; this path does not use it, `code` is a literal key. Outside an array,
  `&` and `&0` are the same thing.

So every item's `sku` is written to `lines[0].code`, `lines[1].code`, ... in
place, and `qty` with the same `&1` lands in the same element. That is the
whole alignment mechanism: the index that matched the input is reused as the
output index.

```mermaid
flowchart TB
  subgraph IN_DOC["input"]
    DOC0["items 0: sku X, qty 2"]
    DOC1["items 1: sku Y, qty 5"]
  end
  subgraph WALK["levels matched for the sku of item 0"]
    L0["spec root"] --> L1["items"]
    L1 --> L2["star matched the key 0"]
    L2 --> L3["sku matched the key sku, value X"]
  end
  DOC0 --> L0
  DOC1 -.->|"same walk with key 1"| L2
  L3 -->|"value X"| W1["key code, a literal in the write path"]
  L2 -->|"&1 = 0"| W2["index of lines taken from the match"]
  W1 --> OUT_DOC["lines 0: code X"]
  W2 --> OUT_DOC
  L3 -.->|"&0 here would be sku"| N0["not used by this path"]
  L2 -->|"the qty rule also uses &1 = 0"| OUT2["lines 0: qty 2"]
```

![Animated walkthrough: &1 keeps array elements aligned](images/shift-array-alignment.svg)

*Animation — item 0 matches with `&1 = 0`, so `sku` goes to `lines[0].code` and
`qty` to `lines[0].qty`; item 1 matches with `&1 = 1` and fills `lines[1]`.
Output: `{"lines":[{"code":"X","qty":2},{"code":"Y","qty":5}]}`.*

Two other ways to write an array, and when to use which:

- **`suffix[]`** takes the next free slot, whatever the input index was. The
  same input with `{"items":{"*":{"sku":"codes[]"}}}` produces
  `{"codes":["X","Y"]}`. Use `[]` when the output array is just a list of
  values in input order; use `[&1]` when fields from the same input element
  must stay together.
- **`suffix[0]`** is an explicit fixed index: every write lands in the same
  position.

General references:

| Reference on the write path | Value |
| --- | --- |
| `&`, `&0`, `&(0,0)` | the key matched at the current node |
| `&n` | the key matched n nodes above the current node |
| `&(n,m)` | capture group `m` of the key matched n nodes above (`m = 0` is the whole key) |
| `[&n]` | the same reference used as an array index |

Capture groups only exist on pattern keys. With input
`{"label-en":"Hello","label-fr":"Bonjour"}`:

```json
[{"operation":"shift","spec":{"label-*":{"@":"names.&(0,1)"}}}]
```

produces `{"names":{"en":"Hello","fr":"Bonjour"}}` — `@` copies the value at
the current node, and `&(0,1)` is capture group 1 (the suffix after `label-`)
of the key matched at the current node.

### Reading elsewhere: `@` and `@(n,path)`

A key starting with `@` is a **transpose** key. It does not consume an input
key; it reads data from another place in the input:

- **`@`** — the value at the current node. In `{"order":{"@":"snapshot"}}`
  against `{"order":{"id":"A1"}}`, the whole `order` object is copied to
  `snapshot`: `{"snapshot":{"id":"A1"}}`.
- **`@(n,path)`** — climb `n` matched levels (0 is the current node, 1 its
  parent) and then read `path`. `n` is the number of spec levels to go up; the
  path can itself be a traversal (`a.b`, `a[0]`).

This is how data from a higher level is copied into every element of a lower
one. Input:

```json
{"order":{"id":"A1","items":[{"sku":"X"},{"sku":"Y"}]}}
```

Spec:

```json
[{"operation":"shift","spec":{
  "order":{
    "id":"orderId",
    "items":{"*":{
      "sku":"lines[&1].sku",
      "@(2,id)":"lines[&1].orderId"
    }}
  }
}}]
```

Output:

```json
{"orderId":"A1","lines":[
  {"orderId":"A1","sku":"X"},
  {"orderId":"A1","sku":"Y"}
]}
```

`@(2,id)` sits at the item node: level 0 is the item, level 1 is `items`,
level 2 is `order`; reading `id` there yields `"A1"`. Notice that `orderId`
appears before `sku` in each line although the spec lists `sku` first: `@`
keys are synthetic children and are run before the normal children of a node.

![Animated walkthrough: @(2,id) reads an ancestor value](images/shift-transpose-lookup.svg)

*Animation — at each item, `@(2,id)` climbs item → `items` → `order`, reads
`id`, and writes `A1` to `lines[&1].orderId` before `sku` is written. Output:
`{"orderId":"A1","lines":[{"orderId":"A1","sku":"X"},{"orderId":"A1","sku":"Y"}]}`.*

### Synthetic children: `$` and `#`

Two more keys do not read the input at all; they produce a value from the walk
itself. Both may only be leaves (they have no children of their own).

- **`$`** — the key that was matched. Input `{"a":1,"b":2}` with
  `{"*":{"$":"keys[]"}}` produces `{"keys":["a","b"]}`. `$` is how you turn
  object keys into data.
- **`#TEXT` or `#(TEXT)`** — the constant `TEXT`, written as a string. It is
  how a conditional becomes a value: pick a branch by matching a literal key
  and write a fixed label from that branch. Parentheses are needed when the
  text could be confused with the key syntax (`#(A B)`).

```json
[{"operation":"shift","spec":{
  "status":{
    "active":{"#(ACTIVE)":"statusLabel"},
    "*":{"#(OTHER)":"statusLabel"}
  }
}}]
```

With `{"status":"active"}` this produces `{"statusLabel":"ACTIVE"}`; with
`{"status":"paused"}` it produces `{"statusLabel":"OTHER"}`. The literal key
`active` beat the `*` branch and wrote its constant; any other value falls to
the wildcard. Children of a scalar are matched against its text — that is how
`true` can be written as a literal key in the worked example later on.

`#` also has a counting form used inside array indexes: `[#n]` is the number of
matches seen so far at level `n`. It is how a spec generates its own indexes
(`a[#2]`) instead of copying one from the input.

![Animated walkthrough: $ emits the matched key](images/shift-synthetic-dollar.svg)

*Animation — `$` appends the key that matched, not the value: `a`, then `b`.
Output: `{"keys":["a","b"]}`; the values `1` and `2` are never read.*

![Animated walkthrough: # writes a constant per branch](images/shift-synthetic-constant.svg)

*Animation — with `status` = `active` the literal branch writes the constant
`ACTIVE`; with `status` = `paused` the `*` branch writes `OTHER`. Outputs:
`{"statusLabel":"ACTIVE"}` and `{"statusLabel":"OTHER"}`.*

### Write paths in detail

A right-hand side value is usually a string path in the output. The same path
syntax works for every element:

| Write path | Meaning |
| --- | --- |
| `total` | key `total` at the current output position |
| `a.b.c` | nested objects, created as needed |
| `&` | a key built from the matched key |
| `a[&1].b` | index taken from the match one level up |
| `a[]` | append to the array `a`, creating it if absent |
| `a[0]` | fixed index 0 |
| `a[#2]` | index from the match counter at level 2 |
| `a[@(2,id)]` | index taken from a value elsewhere in the input |
| `""` | the root of the output document |

Three right-hand sides are special cases:

- **`""`** writes the value at the output root. Input
  `{"wrap":{"contents":{"a":1}}}` with `{"wrap":{"contents":""}}` produces
  `{"a":1}`, not `{"":{"a":1}}`. It unwraps a nested document.
- **`null`** matches the input but writes nothing. In `{"a":null,"b":"b"}` on
  `{"a":1,"b":2}`, only `b` appears in the output. `null` is how a rule claims a
  key it deliberately discards.
- **an array of paths** writes the same value to several places:
  `{"id":["id","ids[]"]}` on `{"id":"A1"}` produces
  `{"id":"A1","ids":["A1"]}`.

![Animated walkthrough: "" and null on the right-hand side](images/shift-special-rhs.svg)

*Animation — top row: `""` writes `{"a":1}` at the output root, so the wrapper
keys disappear. Bottom row: `null` claims key `a` and writes nothing, so only
`b` reaches the output. Outputs: `{"a":1}` and `{"b":2}`.*

### Two rules, one path: the implicit array

When several writes land on the same final place, `shift` merges them with a
three-state rule:

```mermaid
flowchart LR
  W["write value v to path P"] --> X{"what is at P now?"}
  X -->|"absent or null"| A["set P = v"]
  X -->|"already an array"| B["append v to the array"]
  X -->|"already a scalar or object"| C["set P = [old, v]"]
```

Input `{"a":"x","b":"y"}` with `{"a":"both","b":"both"}` produces
`{"both":["x","y"]}` — the first write sets `"x"`, the second turns that scalar
into `["x","y"]`. Writes happen in input order, so the array is in input order,
not in spec order.

![Animated walkthrough: two writes to one path build an array](images/shift-implicit-array.svg)

*Animation — first write: `both` is absent, so it becomes the scalar `"x"`.
Second write: `both` already holds a scalar, so it becomes `[old, v]`, which is
`["x","y"]`. Output: `{"both":["x","y"]}`.*

A write path that names an array slot creates the array on the first write
instead:

| Spec | Input | Output |
| --- | --- | --- |
| `{"a":"out[]"}` | `{"a":"x"}` | `{"out":["x"]}` |
| `{"a":"out[]","b":"out[]"}` | `{"a":"x","b":"y"}` | `{"out":["x","y"]}` |
| `{"a":"out[0]"}` | `{"a":"x"}` | `{"out":["x"]}` |

So `[]` never produces a bare scalar for a single write: it appends into an
array, creating the array on first use. Writing twice to a plain path such as
`both` is what turns a scalar into a two-element array.

## default

`default` sets a value wherever the document has no usable one. Its spec is a
tree of keys in the document; a leaf value is written when the key is missing
or its value is `null`, and a key that already holds anything else is left
alone.

With `[{"operation":"default","spec":{"currency":"USD"}}]`:

| Input | Output |
| --- | --- |
| `{"currency":"EUR"}` | `{"currency":"EUR"}` |
| `{"currency":null}` | `{"currency":"USD"}` |
| `{}` | `{"currency":"USD"}` |

Note the second row. An explicit `null` counts as "no usable value" and is
overwritten; if you need to preserve an intentional `null`, use
`modify-define-beta` (below) instead.

A literal spec builds the objects it names. On `{"id":7}` with:

```json
[{"operation":"default","spec":{
  "audit":{"source":"api","version":1}
}}]
```

the output is `{"id":7,"audit":{"source":"api","version":1}}`. This is why
`default` usually comes after `shift`: the reshaping step produces the new
shape, then `default` fills the fields the input did not supply.

### The order inside one spec level

At one level of a default spec there are three kinds of keys, applied in this
fixed order:

```mermaid
flowchart LR
  a["literal keys: create missing objects and fill missing values"] --> b["alternation keys: choose among keys that already exist"] --> c["star: apply the sub-spec to every element that already exists"]
```

1. **Literal keys** create and fill. A literal key is also the only way to
   create a nested object or a new element.
2. **Alternation keys** such as `customer|client` choose among keys that
   already exist. Among several alternations at one level, the one with fewer
   candidates is tried first, then alphabetical order.
3. **`*`** applies its sub-spec to every member (or array element) that is
   already there. It never creates a key.

An alternation does not invent a branch. Input `{"record":{"client":{"id":1}}}`
with:

```json
[{"operation":"default","spec":{
  "record":{"customer|client":{"tier":"basic"}}
}}]
```

produces `{"record":{"client":{"id":1,"tier":"basic"}}}`: `client` exists,
so it is the branch that gets the default, and no `customer` member appears.

### Arrays in a default spec

A key ending in `[]` says the target is an array.

- **Numeric children build the array by index.** With
  `{"tags[]":{"0":"first","1":"second"}}` on `{}`, the output is
  `{"tags":["first","second"]}`. Missing positions are padded with `null`.
- **`*` under `[]` fixes every existing element.** With
  `{"items[]":{"*":{"currency":"USD"}}}` on
  `{"items":[{"id":1},{"id":2,"currency":"EUR"}]}`, the output is
  `{"items":[{"id":1,"currency":"USD"},{"id":2,"currency":"EUR"}]}`.
- **The two combine.** The classic array example:

  Input `{"photos":[{"url":"http://slashdot.org"}]}` with

  ```json
  [{"operation":"default","spec":{"photos[]":{
    "*":{"url":"http://default.com"},
    "3":{"url":"http://tuna.com","caption":"The Best"}
  }}}]
  ```

  produces

  ```json
  {"photos":[
    {"url":"http://slashdot.org"},
    {"url":"http://default.com"},
    {"url":"http://default.com"},
    {"url":"http://tuna.com","caption":"The Best"}
  ]}
  ```

  The literal index `3` pads the array to four elements and fills the last one;
  the wildcard gives every element that still lacks a `url` the default, while
  the first element's own `url` is kept.

When the whole document is an array, the top-level keys of a default spec are
numeric indexes, because the spec is walking an array at the top.

## modify-*

`modify-overwrite-beta`, `modify-default-beta` and `modify-define-beta` edit the
document in place. Their spec names the fields to write and each right-hand
side is a value to place there or a function call that computes one. The
`-beta` names are the stock JOLT spelling; the plain names
(`modify-overwrite`, ...) are aliases of the same operation.

The three disagree only about *when* a key may be written:

| Operation | Key missing | Key present with `null` | Key present with a value |
| --- | --- | --- | --- |
| `modify-overwrite-beta` | write | write | write |
| `modify-default-beta` | write | write | leave |
| `modify-define-beta` | write | leave | leave |

```mermaid
flowchart LR
  K["a key named by the spec"] --> D{"is the key missing?"}
  D -->|"yes"| W["all three modes write"]
  D -->|"no"| N{"is its value null?"}
  N -->|"yes"| W2["overwrite and default write; define leaves it"]
  N -->|"no"| O["only overwrite writes; default and define leave it"]
```

`modify-overwrite-beta` does the work when the document already has the
fields. Input `{"email":"ACME@Example.COM","name":"  ACME  "}` with:

```json
[{"operation":"modify-overwrite-beta","spec":{
  "email":"=toLower(@(1,email))",
  "name":"=trim(@(1,name))"
}}]
```

produces `{"email":"acme@example.com","name":"ACME"}`.

The `default` and `define` modes differ on `null`. With the spec
`{"a":"x"}`:

| Mode | Input | Output |
| --- | --- | --- |
| `modify-default-beta` | `{"a":null}` | `{"a":"x"}` |
| `modify-define-beta` | `{"a":null}` | `{"a":null}` |
| `modify-define-beta` | `{}` | `{"a":"x"}` |

Because a key missing from the document is always written, `modify-default-beta`
is also a way to add computed fields that did not exist before. On
`{"first":"Ada","last":"Lovelace"}`:

```json
[{"operation":"modify-default-beta","spec":{
  "displayName":"=concat(@(1,first),' ',@(1,last))"
}}]
```

produces `{"first":"Ada","last":"Lovelace","displayName":"Ada Lovelace"}`.

### Spec keys

Matchable keys in a modify spec are limited to three forms — a literal key,
`*` for every member or element of a level, and an explicit array index `[n]`:

```json
[{"operation":"modify-overwrite-beta","spec":{
  "customerName":"=trim(@(1,customerName))",
  "lines":{"*":{
    "quantity":"=toInteger",
    "label":"=concat(@(1,code),'-',@(1,unit))"
  }}
}}]
```

Two key decorations change per-key behaviour without changing the operation:

- **A trailing `?`** makes the key optional: the entry runs only when the input
  has the key. The node still claims the key, so a wildcard sibling will not
  pick it up as a fallback. With `{"nickname?":"=toUpper(@(0))"}`:
  `{"name":"x"}` stays `{"name":"x"}` (no `nickname` is created), while
  `{"nickname":"ada"}` becomes `{"nickname":"ADA"}`. Presence is the only
  test: a key present with `null` counts as present, so under
  `modify-default-beta` the entry `{"currency?":"USD"}` still turns
  `{"currency":null}` into `{"currency":"USD"}`. Use `modify-define-beta` or
  the `_` prefix when a `null` must survive.
- **A leading `+`, `~` or `_`** overrides the mode for that one key: `+` acts
  like overwrite, `~` like default, `_` like define. That is how one step can
  both fill a missing field and recompute an existing one. With
  `modify-default-beta` and spec
  `{"a":"=toUpper(@(0))","+b":"=toUpper(@(0))"}` on `{"a":"x","b":"y"}` the
  output is `{"a":"x","b":"Y"}`: `a` is left alone by the mode, `+b` is
  forced to overwrite. (A key whose prefix is followed by `?` takes both
  effects.)

### The right-hand side

This is the part people underestimate. A right-hand side entry is one of:

| Right-hand side | Meaning |
| --- | --- |
| a non-string value, or the empty array `[]` | written as a literal value |
| a non-empty array, e.g. `["=toInteger",-1]` | a list of alternatives, tried left to right; the first one that produces a value wins |
| a string `=fn` with no parentheses | call `fn` on the value the key already holds, e.g. `=toInteger`, `=trim` |
| a string `=fn(arg, ...)` | evaluate the arguments and call `fn` |
| any other string | an argument expression, resolved as described below |

The alternatives list is how a modify step copes with bad input in one line.
With `{"qty":["=toInteger",-1]}`:

| Input | Output |
| --- | --- |
| `{"qty":"2"}` | `{"qty":2}` |
| `{"qty":"two"}` | `{"qty":-1}` |

`=toInteger` cannot make an integer out of `"two"`, which is a "no value"
rather than an error, so the next entry — the literal `-1` — is tried. An empty
array `[]` is not an alternatives list, it is the literal empty array, so
`{"empty":[]}` writes `{"empty":[]}` and does not mean "use nothing".

Literals need no function at all: `{"count":3,"dir":"left","flag":true,"empty":[]}`
on `{}` writes exactly those four members.

### Arguments and where values come from

Function arguments and plain string right-hand sides share one small expression
language:

| Argument text | Value |
| --- | --- |
| `@(0)` or `@` | the value at the field being modified |
| `@(n,path)` | climb `n` levels from the field and read `path` |
| `^name` | read `name` from the context object passed to `Transform` |
| `'text'` | literal text; the single quotes are stripped and cannot be escaped |
| `true`, `false`, a number, empty | the literal of that type (empty is the empty argument) |
| anything else | a literal string, as written |

`@(1,x)` is the workhorse: the spec names a field and the function reads
another field of the same object. `@(1,code)` inside the `label` entry reads
`code`; `@(1,parts)` reads a sibling array. A plain string right-hand side uses
the same rules. On `{"name":"ada"}`:

```json
[{"operation":"modify-overwrite-beta","spec":{"copy":"@(1,name)"}}]
```

produces `{"name":"ada","copy":"ada"}`.

Arguments can be combined freely. `{"parts":["ACME","2026","07"]}` with
`{"label":"=join('-',@(1,parts))"}` produces `"label":"ACME-2026-07"`.
What an argument cannot be is another function call; that is the next
subsection.

### Functions do not nest

This is the single most common `modify` mistake. The expression language has no
nested function calls: the arguments of `=fn(...)` are *values*, and a text that
looks like a call is just text.

Spec `{"name":"=toUpper(trim(@(1,name)))"}` on `{"name":"  acme  "}` does
not trim and then upper-case. It calls `toUpper` with one argument, the literal
text `trim(@(1,name))`, and writes the upper-case of that text:

```json
{"name":"TRIM(@(1,NAME))"}
```

Two correct ways to do it:

- **Two steps**, which is what the worked example does: one
  `modify-overwrite-beta` with `=trim(@(1,name))`, then another with
  `=toUpper(@(1,name))`. Each step writes a field the next step can read with
  `@(1,name)`.
- **Two keys in one step**, when the intermediate value may live in the output:
  trim into a helper field, then upper-case from that helper field.

The same rule limits `mapping` tables: a `fn` rule is one function per rule.

## remove

`remove` deletes the keys its spec names. The spec is a tree shaped like the
document; a leaf is the empty string `""` and means "delete this key". Like
`default` and `modify-*`, it walks the spec, so a path that is not in the
document simply does nothing.

| Spec | Input | Output |
| --- | --- | --- |
| `{"password":""}` | `{"user":"acme","password":"s3cret"}` | `{"user":"acme"}` |
| `{"customer":{"token":""}}` | `{"customer":{"name":"ACME","token":"abc"}}` | `{"customer":{"name":"ACME"}}` |
| `{"customers":{"*":{"secret":""}}}` | `{"customers":{"a":{"secret":1,"id":"a"},"b":{"id":"b"}}}` | `{"customers":{"a":{"id":"a"},"b":{"id":"b"}}}` |

Spec keys may be literal keys, `*`, pattern keys such as `tag-*` and `*-*`, and
`a|b` alternations, just as on the left-hand side of `shift`. Pattern keys
match object member names; a numeric key reaches an array element:

- **A numeric key deletes that index.** Spec `{"tags":{"1":""}}` on
  `{"tags":["a","b","c"]}` produces `{"tags":["a","c"]}`.
- **`*` under an array deletes every element.** Pattern keys such as `tag-*`
  match member names and do not apply to array elements.

Deleting from an array has the usual index-shift hazard, and `remove` solves it
with a two-pass rule:

```mermaid
flowchart LR
  a["collect every matched index in one array: for example 1 and 2"] --> b["sort them from highest to lowest"] --> c["delete 2, then 1: earlier deletions never shift a later index"]
```

So a spec matching several indexes of one array removes all the intended
elements, not half of them followed by the wrong neighbour (this is
[semantics S18](semantics.md)).

## cardinality

`cardinality` forces a field to always be a list or always be a single value.
The spec names the field and its leaf is `"ONE"` or `"MANY"`:

| Value in the document | `ONE` | `MANY` |
| --- | --- | --- |
| an array | its first element; an empty array becomes `null` | unchanged |
| a scalar or an object | unchanged | wrapped as `[value]` |
| `null` | unchanged | `[]` |
| key missing | untouched | untouched |

| Spec | Input | Output |
| --- | --- | --- |
| `{"tags":"MANY"}` | `{"tags":"urgent"}` | `{"tags":["urgent"]}` |
| `{"tags":"MANY"}` | `{"tags":null}` | `{"tags":[]}` |
| `{"tags":"MANY"}` | `{"tags":{"a":1}}` | `{"tags":[{"a":1}]}` |
| `{"tag":"ONE"}` | `{"tag":["urgent"]}` | `{"tag":"urgent"}` |
| `{"tag":"ONE"}` | `{"tag":[]}` | `{"tag":null}` |

A node can also adjust its own value before its children are walked: the special
child `@` takes `ONE` or `MANY` exactly like a leaf, and it is applied first.
Spec `{"rating":{"@":"ONE","value":"MANY"}}` on
`{"rating":[{"value":3,"label":"x"},{"value":4}]}` produces
`{"rating":{"value":[3],"label":"x"}}`: `@: "ONE"` took the first element
of the `rating` array, then `value: "MANY"` wrapped `3`; `label` has no
cardinality rule and was left alone.

One limitation is inherited from the reference implementation: a leaf that
would land directly on an element of a list rather than on a member of an
object does not write ([semantics S17](semantics.md)).

## sort

`sort` needs no spec — `{"operation":"sort"}` and
`{"operation":"sort","spec":{}}` are both valid — and it touches no values.
It returns a copy of the document in which every object's members are
reordered:

- keys whose name starts with `~` come first, among themselves;
- all other keys follow in UTF-16 code unit order;
- array element order is untouched; nested objects are sorted too, because the
  sort walks the whole document.

Input `{"zebra":1,"apple":2,"mango":3}` produces
`{"apple":2,"mango":3,"zebra":1}`; input `{"z":1,"~a":2,"a":3}` produces
`{"~a":2,"a":3,"z":1}`.

It exists because member order is preserved and observable ([S19](semantics.md)):
golt and JOLT never silently sort keys for you, so a stable output is a `sort`
step you add on purpose — usually last in the chain.

## Mapping tables

A mapping table writes the same kind of program as a chainr spec, but as a flat
list of business rules. It is the recommended form for copies, renames,
functions, defaults, lookups and drops, and golt compiles it to a chainr spec
before running it.

```json
{
  "title": "order summary",
  "description": "optional reader notes; compilation ignores them",
  "rules": [
    {"from": "order.id", "to": "orderId"},
    {"from": "items[].sku", "to": "lines[].code"},
    {"to": "lines[].quantity", "fn": "toInteger", "from": "items[].qty"},
    {"to": "lines[].label", "fn": "concat",
      "args": [{"from": "items[].sku"}, {"value": "-"}, {"from": "items[].unit"}]},
    {"to": "currency", "default": "USD"},
    {"from": "order.secret", "drop": true}
  ]
}
```

On input
`{"order":{"id":"A1","secret":"hidden"},"items":[{"sku":"X","qty":"2","unit":"kg"},{"sku":"Y","qty":"5","unit":"box"}]}`
this table produces:

```json
{"orderId":"A1",
 "lines":[{"code":"X","label":"X-kg","quantity":2},
           {"code":"Y","label":"Y-box","quantity":5}],
 "currency":"USD"}
```

`title`, `description` and `intent` are optional strings for readers; they never
change compilation, the generated spec or its hash.

### Rule kinds

A rule entry is one of these shapes, and any other member is refused:

| Rule | Meaning |
| --- | --- |
| `{"from": path, "to": path}` | copy the value at `from` to `to` |
| `{"to": path, "fn": name, "from": path}` | copy `from` to `to`, then call `name` on the value in place |
| `{"to": path, "fn": name, "args": [arg, ...]}` | compute `to` by calling `name` over the arguments |
| `{"from": path, "to": path, "lookup": name, "unknown": policy}` | map `from` through lookup table `name` |
| `{"to": path, "default": scalar}` | fill `to` when it is missing or `null` |
| `{"from": path, "drop": true}` | claim `from` and write nothing |
| `{"expand": name, "with": {...}}` | insert a template's rules |

Like `shift`, a table is a whitelist: only paths a rule names reach the output.
A table must also contain at least one rule that computes output from input —
a table of only defaults and drops has nothing to produce an output from and is
refused.

### Paths and `[]`

A table path is a dot-separated list of literal keys, each optionally ending in
`[]` to walk an array: `order.id`, `items[].sku`, `a[][].b`. The first segment
is always a literal key, and a key may not contain whitespace or any of the JOLT
path characters `. * @ $ & [ ] | # ? \ ' , ( ) "`.

`[]` means "each element, index aligned":

```mermaid
flowchart LR
  subgraph SRC ["source paths"]
    A["items[].sku"]
    B["items[].qty"]
  end
  subgraph DST ["target paths"]
    C["lines[].code"]
    D["lines[].quantity"]
  end
  A -->|"index i aligns with index i"| C
  B -->|"index i aligns with index i"| D
```

When the two sides disagree about `[]`:

| Source | Target | Result |
| --- | --- | --- |
| `a[].x` | `b[].x` | aligned index by index |
| `items[].sku` | `codes` | gathered into one list, always a list even for one value: `{"codes":["X","Y"]}` |
| `items.sku` | `lines[].code` | refused for a copy or an in-place function; in a function's `args` the single value is a *broadcast* read by every target element |
| different non-zero counts | | refused |

In a function rule each source argument is classified against the target's
`[]` count: **aligned** (same count), **broadcast** (source has none, target
has some) or **collect** (source has some, target has none, gathered into one
list). A target with `[]` needs at least one aligned argument, because
something has to decide how many elements there are.

### Functions, defaults and drops

`fn` names a stock function from [status.md](status.md) or one registered with
`golt.RegisterFunction` before the table is compiled. `{"to", "fn", "from"}`
places the copied value and applies the function to it in place; a missing
source leaves no target member, and a conversion that fails keeps what the copy
placed. `{"to", "fn", "args"}` takes arguments that are either
`{"from": path}` or `{"value": constant}` (string, number, boolean or null).
A string constant may not contain a single quote, because the modifier
argument language quotes text with `'` and has no escape for it.

`{"to", "default": value}` fills a member that is missing or `null` and leaves
a present value alone; the target may not contain `[]`. `{"from", "drop": true}`
is how a table says out loud that a field is deliberately excluded.

### Lookup tables

Lookups are shared data-driven mappings. They live under the top-level `lookups`
object, and each definition holds either `entries` or `reverseOf`, plus an
optional `normalize` list:

| Member | Meaning |
| --- | --- |
| `entries` | non-empty object mapping each key to a string, number or boolean |
| `reverseOf` | name of a forward table in the same `lookups` object; its entries become `{value: key}` |
| `normalize` | steps applied to the input text before lookup, in order: `trim`, `lower`, `upper` |

```json
{
  "lookups": {
    "country": {"entries": {"United States": "US", "Hong Kong, China": "HK"}},
    "countryName": {"reverseOf": "country"}
  },
  "rules": [
    {"from": "origin", "to": "originCode", "lookup": "country", "unknown": "drop"},
    {"from": "destinationCode", "to": "destinationName", "lookup": "countryName", "unknown": "keep"}
  ]
}
```

On `{"origin":"Hong Kong, China","destinationCode":"US"}` this produces
`{"originCode":"HK","destinationName":"United States"}`: the first rule looks
up the origin, the second walks the reversed table from code back to name.

`unknown` is required and decides what a present value without an entry does:
`drop` writes nothing, `keep` writes the source value unchanged, and `default`
writes the rule's `default` (which may be given only when `unknown` is
`default`). A missing or `null` source is never looked up, whatever `unknown`
says. A definition and a lookup rule have no members beyond the ones listed
here, and an unused lookup table is refused.

#### Runtime and stock lookup modes

`mode` at the top of the table decides how every lookup rule is compiled:

```mermaid
flowchart LR
  t["table: rules, lookups, templates, options"] --> x["expand templates"]
  x --> v["validate rules, paths, lookups and options"]
  v -->|"a violation"| err["structured compile error naming the rule"]
  v --> c["compile rules into steps"]
  c --> lk{"lookup mode"}
  lk -->|"runtime, the default"| rt["a modify step that calls the _golt_lookup function"]
  lk -->|"stock"| st["literal shift rules expanded from the entries"]
  rt --> spec["chainr spec"]
  st --> spec
```

- **`runtime` (default)** compiles each lookup rule to a `modify-overwrite-beta`
  call to `_golt_lookup`, a function the `mapping` package registers in the
  golt process. This is the flexible mode, but the generated spec runs only with
  golt and the `mapping` package. On an engine without that function the call
  does not fail loudly: an unknown modify function quietly evaluates to its
  first argument, so the target receives the lookup table's id string instead
  of the mapped value (a rule `code` to `status` on `{"code":"A"}` yields
  `{"status":"<table id>"}` rather than `{"status":"Active"}`). Do not hand
  such a spec to another JOLT engine.
- **`stock`** expands each lookup rule into literal `shift` children — one
  literal key per entry writing a `#(constant)`, plus a `*` child for the
  `unknown` policy — so the lookup steps are portable stock JOLT. Only lookup
  rules change: other rules compile to the usual `shift`, `default`,
  `modify-overwrite-beta` and `remove` steps, and a function rule may still
  call a function registered with `golt.RegisterFunction`, which another JOLT
  implementation will not know. It supports scalar
  entries and reverse tables, but not `normalize`, only string values, and not
  entry keys or values containing `|`; a container source value is matched one
  level deep instead of being treated as unknown. `"dedupe": true` (only with
  `mode: "stock"`) shares one dictionary per group of rules instead of repeating
  the entries for each rule; the output is identical to `"dedupe": false`.

### Templates

A template is a named group of rules with parameters, reused through `expand`.
Parameters are written `{name}` inside strings, and the `with` object supplies
them:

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

On `{"shipper":{"id":"S1"},"consignee":{"id":"C2"}}` this produces
`{"parties":{"shipper":{"id":"S1","name":"shipper:S1"},"consignee":{"id":"C2","name":"consignee:C2"}}}`.
Templates expand into rules at compile time; they do not nest, and they do not
create any runtime construct.

The full table syntax, every refusal and each review view are documented in
[docs/mapping.md](mapping.md).

## A worked example

This example exercises `shift`, two `modify-overwrite-beta` steps, `default`
and `sort` in one chain, and shows the document after every step.

Input:

```json
{
  "order": {
    "id": "A1",
    "currency": "usd",
    "customer": {"name": "  acme  ", "vip": true},
    "items": [
      {"sku": "X", "qty": "2", "unit": "kg"},
      {"sku": "Y", "qty": "5", "unit": "box"}
    ],
    "debug": "verbose"
  },
  "debug": "noise"
}
```

Spec:

```json
[
  {"operation":"shift","spec":{
    "order":{
      "id":"orderId",
      "currency":"currency",
      "customer":{
        "name":"customerName",
        "vip":{
          "true":{"#(VIP)":"customerTier"},
          "*":{"#(STANDARD)":"customerTier"}
        }
      },
      "items":{"*":{
        "sku":"lines[&1].code",
        "qty":"lines[&1].quantity",
        "unit":"lines[&1].unit"
      }}
    }
  }},
  {"operation":"modify-overwrite-beta","spec":{
    "customerName":"=trim(@(1,customerName))",
    "lines":{"*":{
      "quantity":"=toInteger",
      "label":"=concat(@(1,code),'-',@(1,unit))"
    }}
  }},
  {"operation":"modify-overwrite-beta","spec":{
    "customerName":"=toUpper(@(1,customerName))"
  }},
  {"operation":"default","spec":{"currency":"USD","channel":"API"}},
  {"operation":"sort"}
]
```

```mermaid
flowchart LR
  subgraph BEFORE["input"]
    B1["order.id = A1"]
    B2["order.currency = usd"]
    B3["order.customer.name = padded acme"]
    B4["order.customer.vip = true"]
    B5["order.items 0: X, 2, kg"]
    B6["order.items 1: Y, 5, box"]
    B7["debug members"]
  end
  subgraph AFTER["output"]
    A1["orderId = A1"]
    A2["currency = usd"]
    A3["customerName = ACME"]
    A4["customerTier = VIP"]
    A5["lines 0: code X, quantity 2, unit kg, label X-kg"]
    A6["lines 1: code Y, quantity 5, unit box, label Y-box"]
    A7["channel = API"]
  end
  B1 --> A1
  B2 --> A2
  B3 --> A3
  B4 -->|"true becomes a constant"| A4
  B5 --> A5
  B6 --> A6
  B7 -.->|"no rule claims them"| D["absent"]
  DEF["default fills what is missing"] --> A7
```

```mermaid
flowchart TB
  src["input: order.id, currency usd, customer name padded, vip true, 2 items, debug noise"] --> s1["1 shift: orderId A1, currency usd, customerName padded, customerTier VIP, lines with code quantity unit"]
  s1 --> s2["2 modify-overwrite-beta: customerName acme, quantity 2 and 5, label X-kg and Y-box"]
  s2 --> s3["3 modify-overwrite-beta: customerName ACME"]
  s3 --> s4["4 default: adds channel API, currency usd stays"]
  s4 --> s5["5 sort: members ordered, arrays keep their order"]
  s5 --> out["output: channel, currency, customerName, customerTier, lines, orderId"]
```

**Step 1 — `shift`** builds the new document. Both `debug` members are dropped
because no rule claims them (whitelist). `customer.vip` holds the boolean
`true`; its literal child `true` matches the scalar's text and writes the
constant `VIP`, while any other value would fall to `*` and write `STANDARD`.
Each item's index becomes `&1` for `lines[&1].*`:

```json
{
  "orderId": "A1",
  "currency": "usd",
  "customerName": "  acme  ",
  "customerTier": "VIP",
  "lines": [
    {"code": "X", "quantity": "2", "unit": "kg"},
    {"code": "Y", "quantity": "5", "unit": "box"}
  ]
}
```

**Step 2 — `modify-overwrite-beta`** edits in place. `=trim(@(1,customerName))`
cleans the name. Under `lines.*`, the bare `=toInteger` turns the current
value `"2"` into the number `2`, and `=concat(@(1,code),'-',@(1,unit))` reads
the two sibling fields to write `label`. New keys appear after the existing
ones:

```json
{
  "orderId": "A1",
  "currency": "usd",
  "customerName": "acme",
  "customerTier": "VIP",
  "lines": [
    {"code": "X", "quantity": 2, "unit": "kg", "label": "X-kg"},
    {"code": "Y", "quantity": 5, "unit": "box", "label": "Y-box"}
  ]
}
```

**Step 3 — `modify-overwrite-beta`** upper-cases `customerName` to `"ACME"`.
It is a separate step because functions do not nest: the previous step trimmed,
this one upper-cases.

**Step 4 — `default`** writes `channel: "API"` and leaves `currency: "usd"`
as it is, because the key already exists. If the input had no `currency`, this
is where `"USD"` would be filled in. Note that `usd` was mapped, not
normalised — a `default` does not replace a present value with a prettier one;
that is `modify-overwrite-beta`'s job.

**Step 5 — `sort`** puts every object's keys in order, including inside
`lines`. The final output:

```json
{
  "channel": "API",
  "currency": "usd",
  "customerName": "ACME",
  "customerTier": "VIP",
  "lines": [
    {"code": "X", "label": "X-kg", "quantity": 2, "unit": "kg"},
    {"code": "Y", "label": "Y-box", "quantity": 5, "unit": "box"}
  ],
  "orderId": "A1"
}
```

## Choosing the form

```mermaid
flowchart TB
  q["what does the transformation need?"] --> a{"only copies, renames, array gathers and alignment, functions, defaults, lookups and drops?"}
  a -->|"yes"| t["write a mapping table"]
  a -->|"no"| c["write a chainr spec: cardinality, sort, custom computed shift paths, conditional constants, several steps"]
  t --> t2["the table is the source of truth; compile it with goltmap"]
  t2 --> t3["explain, diff, graph, fixtures and witnesses are available"]
  c --> c2["goltlint, golttrace and spec witnesses are available"]
```

- **Mapping table** whenever the job is field-to-field: rename, gather, compute
  a field with a function, apply defaults, map values through a lookup table,
  drop unwanted members. It is compact, reviewable rule by rule, and gets the
  richest review tools (`-explain`, `-graph`, `-before`/`-after` diff, fixture
  impact, witnesses).
- **chainr spec** when the job needs what a table cannot express: `cardinality`,
  `sort`, computed shift write paths beyond plain source-to-target alignment
  (for example `a[#2]`, or an index taken from a level other than the aligned
  source array), `@(n,path)` transposes, conditional constants via `#`, manual
  control over `[]` appends, or a sequence of steps where each reads what the
  previous wrote. Plain alignment is not a reason to leave tables: the table
  rule `{"from":"items[].sku","to":"lines[].code"}` compiles to a shift
  step that writes `lines[&1].code`. `golttrace` and `goltlint` work on specs
  too.
- The forms are not exclusive. Compiling a table shows you the chainr spec it
  degenerates to; a hand-written spec that happens to use only those shapes can
  be proposed as a table with `goltverify -lift`. A table compiled with
  `"mode": "stock"` expands its lookup rules into stock literal `shift`
  shapes instead of calling `_golt_lookup`, which is the lookup shape
  `goltverify -lift` recognizes; a runtime lookup rule is rejected as
  `lookup-runtime`. Stock mode changes only lookup rules: copies, defaults and
  function rules still compile to their usual `shift`, `default` and
  `modify-overwrite-beta` steps, and a function rule calling a function
  registered with `golt.RegisterFunction` is still not portable.

## Common pitfalls

Each of these was run through golt; the wrong outputs shown are golt's, not
opinions.

1. **Functions do not nest.** For `{"name":"  acme  "}`,
   `{"name":"=toUpper(trim(@(1,name)))"}` writes
   `{"name":"TRIM(@(1,NAME))"}`. Split into two modify steps, or into a
   helper field and a second entry.
2. **A literal key beats a wildcard and stops.** `{"rating-*":"captured[]","rating-primary":"explicit"}`
   on `{"rating-primary":1,"rating-quality":2}` writes `1` to `explicit` and
   `[2]` to `captured`; the literal match does not also reach the wildcard.
   Among wildcards the pick is fixed by class, then longer canonical form, then
   lexicographic order, not by the order written in the spec: `{"a*":"a","*b":"b"}`
   on `{"axb":1}` writes `{"b":1}`.
3. **`shift` is a whitelist.** A field nobody claimed silently disappears; it
   is not an error and it is not reported in the output. Use `golttrace` to see
   which input leaves nothing claimed.
4. **`default` overwrites `null`, and `?` does not stop it.** Input
   `{"currency":null}` with the spec `{"currency":"USD"}` becomes
   `{"currency":"USD"}`. A `?` suffix only requires the key to be present,
   and a present `null` counts, so `modify-default-beta` with
   `{"currency?":"USD"}` still writes `"USD"`. Use `modify-define-beta` (or
   the `_` prefix) when an explicit `null` must be preserved.
5. **`a|b` in `default` does not create a branch.** It chooses among keys that
   already exist, so a missing `customer` stays missing when the spec says
   `customer|client` and only `client` is there.
6. **`*` in `default` never creates anything.** It visits existing members or
   elements only; use literal keys or numeric indexes to create.
7. **`[]` appends, `[&1]` aligns.** `codes[]` collects values in visit order;
   `lines[&1].code` keeps values from the same input element together. Mixing
   an append with a fixed index into one array is usually a bug.
8. **A non-empty array right-hand side in `modify-*` is alternatives, not a
   value.** `["=toInteger",-1]` tries `=toInteger`, falls back to `-1`. An
   empty array `[]` is the literal empty array.
9. **`@(0)` is the current value, `@(1,x)` is a sibling read.** `=toUpper(@(0))`
   transforms what is already at the key; `=concat(@(1,code),...)` reads the
   field `code` of the same object. `@(n,path)` counts levels up from the field
   being written.
10. **Synthetic children run before normal children.** `@`, `@(n,path)`, `$`
    and `#` do not consume input keys and are processed before ordinary keys
    of the same node, so output member order can differ from how the spec
    reads. Add a final `sort` when order matters.
11. **`remove` indexes are not adjusted by hand.** Matching indexes of one array
    are collected, sorted and deleted from the highest down, so write the
    indexes you want gone as they are in the input.
12. **Steps only see the previous step's output.** A `shift` early in the chain
    drops what no rule kept; a later `modify-*` cannot read a field that an
    earlier `shift` did not map. And `modify-*` does not sort keys; only `sort`
    does.
13. **Runtime lookups are golt-only.** A table with lookup rules compiled
    without `"mode": "stock"` turns each lookup into a call to `_golt_lookup`.
    On another JOLT implementation that call does not fail: an unknown modify
    function quietly returns its first argument, so the target receives the
    lookup table's id string instead of the mapped value. Compile with
    `"mode": "stock"` to expand lookups into literal `shift` rules; that makes
    the lookups portable, but function rules calling functions registered with
    `golt.RegisterFunction` still need that registration on the other side.

## Checking a spec with the tools

A spec is worth checking before it sees production data. The tools cover both
forms; tables additionally have the explain, graph and rule-level diff views.

| Task | Command |
| --- | --- |
| transform a document with a table | `goltmap -table mapping.json -input input.json` |
| see the chainr spec a table compiles to | `goltmap -table mapping.json -out spec.json` |
| run a chainr spec and trace it | `golttrace -spec spec.json -input input.json -strict` |
| check a spec or table statically | `goltlint -spec spec.json` / `goltlint -table mapping.json` |
| explain a table rule by rule | `goltmap -table mapping.json -explain -text` |
| draw the rule relations | `goltmap -table mapping.json -graph mermaid` |
| diff two versions by rule | `goltmap -before old.json -after mapping.json -text` |
| compare behaviour on fixtures | `goltverify -before old.json -after mapping.json -fixtures fixtures/` |
| find inputs for uncovered rules | `golttrace -spec spec.json -witness -fixtures fixtures/ -text` |
| compose table and spec fragments | `goltmap -compose fragments.json -input input.json` |

The trace report answers the questions a spec author asks while writing rules:
what each step changed, which rule wrote which value, which input leaves no
rule claimed, and which rules no input ever exercised. The
[playground](https://emmansun.github.io/golt/) shows the same report under its
**Trace** tab, with **Review**, **Graph** and **Diff** for tables.

## Cheat sheet

In the tables below, **LHS** (left-hand side) is the match side of a `shift`
rule's spec tree, and **RHS** (right-hand side) is its write target in the
output: a path string, `null` to discard, or an array of paths.

### Operations

| Operation | Spec walks | Notes |
| --- | --- | --- |
| `shift` | input | LHS match tree -> RHS write targets; output is only what was written |
| `default` | spec | literal, then `a\|b`, then `*`; overwrites `null` |
| `modify-overwrite-beta` | spec | writes always |
| `modify-default-beta` | spec | writes when missing or `null` |
| `modify-define-beta` | spec | writes only when missing |
| `remove` | spec | leaf `""` deletes; array indexes deleted high to low |
| `cardinality` | spec | `ONE` / `MANY`; `@` adjusts the node itself |
| `sort` | the document (no spec) | `~` keys first, then UTF-16 code unit order |

### `shift` tokens

| Token | Where | Meaning |
| --- | --- | --- |
| `literal` | LHS | matches that key; beats any computed key and stops |
| `*` | LHS | any single key or array index |
| `prefix-*` | LHS | one capture group, at least one character |
| `*-*` | LHS | two capture groups |
| `a*b*c*` | LHS | three or more stars form a reluctant pattern |
| `a\|b` | LHS | either literal key |
| `&`, `&0` | RHS | the key matched at the current node |
| `&n`, `&(n,m)` | RHS | key matched n levels up; capture group m |
| `@` | LHS | the value at the current node |
| `@(n,path)` | LHS | value found n levels up at path |
| `$` | LHS | the matched key as a value |
| `#TEXT`, `#(TEXT)` | LHS | the constant `TEXT` |
| `path[]` | RHS | append to an array |
| `path[&n]`, `path[0]` | RHS | write to an index |
| `path[#n]` | RHS | index from the match counter at level n |
| `""` | RHS | write to the root of the output |
| `null` | RHS | claim the key, write nothing |
| `["a","b"]` | RHS | write the same value to several paths |

### `modify-*` tokens

| Token | Meaning |
| --- | --- |
| `key?` | act only when the input has the key (a present `null` counts); the key is still claimed |
| `+key`, `~key`, `_key` | override the mode for one key: overwrite, default, define |
| `*`, `[n]` | every member or element; one explicit array index |
| `=fn` | call `fn` on the current value |
| `=fn(args)` | evaluate arguments and call `fn`; arguments do not nest |
| `@(0)` / `@` | the current value |
| `@(n,path)` | read the document n levels up |
| `^path` | read the context object passed to `Transform` |
| `'text'` | literal text argument |
| `["=fn", fallback]` | alternatives: the first that produces a value wins |
| `[]` | the literal empty array |

### Stock functions (51)

| Group | Functions |
| --- | --- |
| Strings (11) | `toLower` `toUpper` `trim` `concat` `join` `split` `substring` `replace` `replaceAll` `leftPad` `rightPad` |
| Math (14) | `min` `max` `abs` `avg` `intSum` `longSum` `doubleSum` `intSubtract` `longSubtract` `doubleSubtract` `divide` `divideAndRound` `multiply` `multiplyAndRound` |
| Objects (6) | `toInteger` `toLong` `toDouble` `toBoolean` `toString` `size` |
| Squash (3) | `squashNulls` `recursivelySquashNulls` `squashDuplicates` |
| Function base (4) | `noop` `isPresent` `notNull` `isNull` |
| Lists (5) | `firstElement` `lastElement` `elementAt` `toList` `sort` |
| Dates (8) | `uuid` `fromEpochMilli` `toEpochMilli` `now` `nowEpochMillis` `dateAdd` `dateSubstract` `formatDate` |

The date functions accept a fixed JSON date subset, not arbitrary Java `DateTimeFormatter`
patterns: `yyyy-MM-dd`, `yyyy-MM-dd'T'HH:mm:ss`, `yyyy-MM-dd'T'HH:mm:ss.SSS`, and the same
offset-bearing forms `yyyy-MM-dd'T'HH:mm:ssX` / `XXX` and `.SSSX` / `.SSSXXX`. Offset output
is RFC 3339 (`Z` or `±HH:MM`); `X` is treated as an alias for `XXX`. Epoch inputs and outputs
are Unix milliseconds, and years are `0001..9999`. The default zone is UTC; a zone argument
accepts `Z`/`UTC`/`GMT`, a strict `±HH:MM` offset, or an IANA region ID such as
`America/New_York`, resolved with Go `time` rules — no abbreviations or locale names.
The CLI binaries and the browser build embed the standard library tz database so region IDs
work without system zoneinfo; a program using the library chooses whether to import
`time/tzdata`. Durations use ISO 8601 `P...`/`PT...` syntax: date fields (`Y M W D`) are
calendar arithmetic on the local wall clock, while time fields (`H M S`, optional fractional
seconds) are elapsed `time` added to the instant, so `P1D` and `PT24H` differ across a
daylight saving change. `now` and `nowEpochMillis` read the clock set by `golt.SetClock`. See
semantics S25 for the exact contract and deliberate deviations from `java.time`.

### Mapping table members

| Member | Meaning |
| --- | --- |
| `rules` | the rule list; `from`, `to`, `fn`, `args`, `lookup`, `unknown`, `default`, `drop`, `expand`, `with` |
| `lookups` | named tables: `entries` or `reverseOf`, optional `normalize` of `trim` / `lower` / `upper` |
| `templates` | named rule groups: `params` and `rules`, expanded with `{name}` placeholders |
| `mode` | `runtime` (default) or `stock` |
| `dedupe` | boolean, stock mode only: share one dictionary per rule group |
| `title`, `description`, `intent` | reader notes; never change compilation |

## Further reading

- [docs/mapping.md](mapping.md) — every mapping table feature, compiler
  refusal and review view
- [docs/semantics.md](semantics.md) — the compatibility contract: exact rules,
  edge cases and the short list of known deviations
- [docs/status.md](status.md) — operations, path elements, path syntax and the
  stock function registry
- [docs/trace.md](trace.md) — trace report schema, path observations, witnesses
  and coverage
- [docs/lint.md](lint.md) — lint findings, suggestions and applying them to the
  original text
- [docs/verify.md](verify.md) — strict behaviour comparison and its gates
- [docs/editing.md](editing.md) — the safe edit protocol for changing an
  existing table
- [docs/optimize.md](optimize.md) — conservative chainr spec rewrites
- [docs/lift.md](lift.md) — lifting a legacy chainr spec to a mapping table