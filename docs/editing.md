# Editing mapping tables safely

This protocol is for an agent or reviewer changing an existing transformation.
It keeps the mapping table as the single source of truth and makes every change
visible as a business rule difference before it reaches a fixture or a spec.

## Source of truth

- For a transformation compiled from a mapping table, edit the table, never the
  generated chainr spec. The spec is build output meant for inspecting or
  running; hand edits are lost on the next compile and leave two answers to the
  same question.
- A hand-written chainr spec is the source of truth only when a table cannot
  express the transform (see [mapping.md](mapping.md)). Say why in a test or
  comment, and lint, trace and review it like any table.
- Lookups and templates are part of the table. Change a shared lookup table or
  template once instead of repeating entries or rules. Rule numbers in compile
  errors, provenance, trace and diff count expanded rules after template
  expansion, so name the template call (`template`, `with`) when reporting a
  change to an expanded rule.
- Optional top-level `title`, `description` and `intent` members document the
  table for readers. Compilation ignores them and they never change output,
  the spec hash or diff equality; they are not configuration. Update them when
  the table's purpose changes, not as a substitute for a rule change.
- Before editing, read the table with `goltmap -table mapping.json -explain
  -text` and, when the relations are hard to follow, `goltmap -table
  mapping.json -graph mermaid` (or `-graph json` / `-graph dot`). These views
  are read-only; edit the table, never the report.

## Edit loop

1. Keep a copy of the starting table, for example `old.json`.
2. Make the smallest change in the table that achieves the intent. Do not mix
   in unrelated reformatting, renames or option changes.
3. Compile it:

   ```sh
   goltmap -table mapping.json
   ```

   Fix every `mapping:` error before running any input. Do not work around a
   refusal (a target conflict, a source conflict, a malformed rule) by editing
   the generated spec; resolve it in the table or report that the table cannot
   express the intent. Editors and scripts can add `-error-format json` to
   `goltmap` or `golttrace` to read a failure as one JSON object with a stable
   code and the rule index, path, lookup, template or fixture involved.
4. Compare at the rule level:

   ```sh
   goltmap -before old.json -after mapping.json -text
   goltmap -before old.json -after mapping.json   # stable JSON for a report
   ```

   Confirm that every reported rule, lookup and template change is intended:

   - `changed` names the differing fields (`from`, `to`, `fn`, `args`,
     `lookup`, `unknown`, `default`, `template`, `with`) between the before and
     after snapshots.
   - `added`, `removed` and `moved` report changes to the rule list itself; a
     rule whose identity is unchanged but whose position moved is `moved`, not a
     delete plus an add.
   - Lookup `renamed` is only asserted when the old and new tables each have
     exactly one key holding the same value; anything less certain is reported
     as a removal plus an addition, so treat an added/removed pair as a rename
     candidate and update fixtures that use the old value.
   - A `reverseOf` lookup is derived; the diff reports the source table and
     leaves the derived table out.
   - `optionsChanged` reports `mode` or `dedupe` changes. `generatedOnly` means
     the compiled spec hash changed while no business rule, lookup or template
     changed; normally that is an option change or compiler output, not a
     business change. Never wave through a generated-only diff that you did not
     expect.

   Then replay the fixtures through both tables to see which need attention:

   ```sh
   goltmap -before old.json -after mapping.json -fixtures fixtures/ -text
   ```

   A `changed` fixture produced a different output and needs its expectation
   reviewed; a `candidate` fixture touched a changed rule or lookup target but
   produced the same output, so check whether it should be kept as a regression
   case. The match list is advisory, not proof of impact.
5. Look at lookup consequences. A removed or renamed entry means input values
   used to map through it now follow the rule's `unknown` policy. Confirm the
   policy (`keep`, `drop`, `default`) is still deliberate, check fixtures for
   the removed value, and keep the runtime/stock portability boundary in mind:
   a runtime lookup spec calls `_golt_lookup` and must run through golt, while a
   stock lookup spec is ordinary JOLT with the documented limits.
6. Lint the table and the compiled spec:

   ```sh
   goltlint -table mapping.json
   goltmap -table mapping.json -out spec.json
   goltlint -spec spec.json
   ```

   Fix errors and review warnings such as `escaped-json` or duplicate subtrees;
   use the intentional markers only for duplicates that really are deliberate.
7. Trace representative fixtures and treat gaps as findings:

   ```sh
   goltmap -table mapping.json -fixtures fixtures/ -text   # every fixture through the table
   golttrace -table mapping.json -input fixture.json -strict
   ```

   `unmatchedInput`, unused rules, unused lookup entries and `unresolved`
   writes are findings, not noise. A deduped stock chain starts with a gather
   shift that claims every top-level member, so read table coverage and unused
   rules there instead. Update existing fixtures whose output changed on
   purpose and add a fixture that exercises a new rule or lookup entry when one
   is missing. To get a starting input for a rule or lookup entry your fixtures
   do not cover, ask for witnesses instead of guessing:

   ```sh
   goltmap -table mapping.json -witness -fixtures fixtures/ -text
   ```

   A witness is traced before it is reported, so it really covers the target;
   a target with no witness appears under `gaps` with the reason (for example a
   lookup entry key that `normalize` changes, which no input can match). Keep a
   witness only after checking that its output is the intended one.
8. Report the change: the intended business rule differences, lookup and
   template effects, options changes, fixtures traced and any remaining coverage
   gaps with the reason they are intentional. Include the commands run and the
   failures fixed.

## Rules of thumb

- Keep the rules array order and lookup entry order unless reordering is the
  change: rule order decides output order and pairing, and entry order shows up
  in reverse tables and report listings.
- Preserve number literal spelling (`2` and `2.0` stay distinct) in tables and
  fixtures; golt keeps JSON number literals as written.
- Do not delete an "unused" rule or entry without checking trace coverage and
  fixtures first: it may only be untested, not dead.
- Do not switch `mode` or enable `dedupe` as a side effect of another edit;
  those are portability and spec-size decisions with their own trade-offs.
- Do not invent JOLT DSL extensions or silently accept a spec JOLT would
  refuse. If the table cannot express the transform, say so and use a reviewed
  chainr spec or ask.
- Use generic example names and payloads; never put internal project names,
  customer names or real production data in tables, fixtures or reports.

## Related

- Mapping table syntax, refusals and the compiler: [mapping.md](mapping.md)
- Lint findings, duplicates and size ranking: [lint.md](lint.md)
- Trace report schema, coverage semantics and CLI: [trace.md](trace.md)
