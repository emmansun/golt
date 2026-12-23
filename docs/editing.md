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
   When a finding carries a suggestion, apply it on the original text instead
   of retyping the name:

   ```sh
   goltlint -table mapping.json -apply -out fixed.json
   ```

   `-apply` never edits the input: the `ApplyReport` JSON goes to stdout, the
   edited text goes to `-out`, and the edited text is linted again. Review the
   report; anything listed under `skipped` (`overlap`, `missing-target`,
   `stale` or `unsupported`) needs a manual edit, and exit 1 means a suggestion
   was skipped or an error finding remains. Comments, whitespace, number
   literals and unedited members stay exactly as written.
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

   For a hand written chainr spec the same question is answered by
   `golttrace -spec spec.json -witness -fixtures fixtures/ -text`. Witnesses
   cover uncovered rules across steps: earlier steps are searched
   deterministically within a chain-depth, candidate and search-state budget,
   while unsupported paths, missing earlier-step mappings, exhausted searches
   and steps without rule attribution appear under `unmeasured` with a reason.
   An unmeasured target is not a claim that it is unreachable. Add
   `-witness-fixtures-out spec.witnesses.json` outside the fixtures directory
   to save only the reported witnesses as a new fixture file (an existing
   destination, one inside the `-fixtures` directory, or an `-out` report
   destination that names the spec or fixtures is refused); pass the confirmed
   report's `reportHash` as `-expect-report-hash` to refuse the write if the
   report changed in the meantime (`stale-preview`, with no file created). The
   saved file is sample evidence for `goltverify -fixtures`, not an equivalence
   proof. When a fixture
   produces a value you did not expect, observe one path with `golttrace -spec
   spec.json -input fixture.json -path '$.target' -text` to see which steps
   wrote, changed or failed to write it; the report describes that one run only
   and is not a complete lineage of the final value.
8. Compare the before and after behaviour on the fixtures before calling the
   change done, then report the gate as it is: `verified` means verified on
   those fixtures, never equivalent, while `mismatch` or `unverified` is
   reported as that gate with its differences or reason, never as verified:

   ```sh
   goltverify -before old.json -after mapping.json -fixtures fixtures/ -text
   ```

   Either side may be a mapping table or a chainr spec. Use `-fail-on-mismatch`
   when a script should exit 1 for a gate other than `verified` after writing
   the report. For a hand-written chainr spec, `goltverify -optimize -spec
   spec.json -fixtures fixtures/ -out candidate.json` proposes conservative
   rewrites (empty identity steps, adjacent literal `remove`/`default` steps,
   repeated stock lookup dispatch) and reports the candidate with the same
   strict gate. Review every pass result, adopt only a verified candidate,
   never adopt on byte savings alone, and remember that lookup staging can add
   steps even when the spec gets smaller; `-out` never writes the input spec
   and writes nothing unless the gate is `verified`.
   When a legacy hand-written chainr spec uses only the shapes a mapping table
   compiles to, `goltverify -lift -spec spec.json -fixtures fixtures/ -out
   table.json` proposes the equivalent mapping table (a spec generated from a
   table is the canonical case) and verifies the candidate table with the same
   strict gate. Lifting is a strict subset: a rejections list means the spec is
   not recognized, no candidate exists and `-out` writes nothing, so keep the
   chainr spec rather than working around the refusal. Review the proposal and
   adopt a candidate only when it verifies on the fixtures; `-out` writes
   nothing unless the gate is `verified`.
9. Report the change: the intended business rule differences, lookup and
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
- Strict behaviour diff and gates: [verify.md](verify.md)
- Conservative spec rewrite passes and `goltverify -optimize`: [optimize.md](optimize.md)
- Lifting a legacy chainr spec to a mapping table: [lift.md](lift.md)
