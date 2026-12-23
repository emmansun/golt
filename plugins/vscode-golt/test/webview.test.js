"use strict";

const assert = require("node:assert/strict");
const test = require("node:test");

const { CAVEAT, escapeHtml, gateForReport, renderReportHtml } = require("../src/webview");

const ASSETS = {
  cspSource: "vscode-webview://report",
  nonce: "nonce123",
  reportScriptUri: "vscode-webview://report/media/report.js",
  reportStyleUri: "vscode-webview://report/media/report.css",
};

function lintReport(overrides = {}) {
  return { schemaVersion: 1, findings: [], duplicates: [], largest: [], ...overrides };
}

function verificationResults(gate, fixtures) {
  return Array.from({ length: fixtures }, (_, index) => ({
    name: `fixture-${index + 1}`,
    status: gate === "verified" ? "equal" : "different",
  }));
}

function verificationReport({ gate = "verified", fixtures = 2, results } = {}) {
  return {
    schemaVersion: 1,
    gate,
    beforeHash: "before-hash",
    afterHash: "after-hash",
    fixturesHash: "fixtures-hash",
    fixtures,
    results: results === undefined ? verificationResults(gate, fixtures) : results,
  };
}

function optimizeReport({ gate = "verified", fixtures = 2, candidate = [{ operation: "shift", spec: { a: "b" } }], passes = [] } = {}) {
  const proposal = {
    schemaVersion: 1,
    before: { steps: 2, compactBytes: 80, sourceBytes: 90 },
    after: { steps: 1, compactBytes: 40 },
    passes,
  };
  if (candidate !== null) {
    proposal.candidate = candidate;
  }
  return { schemaVersion: 1, proposal, verification: verificationReport({ gate, fixtures }) };
}

function liftReport({
  gate = "verified",
  fixtures = 2,
  liftable = true,
  candidate = { rules: [] },
  adoptionBlock = null,
  rejections = [],
  steps = [],
} = {}) {
  const proposal = {
    schemaVersion: 1,
    liftable,
    steps,
    metadata: {
      recoverable: ["copy rules"],
      unrecoverable: ["original lookup table names"],
    },
  };
  if (candidate !== null) {
    proposal.candidate = candidate;
  }
  if (adoptionBlock) {
    proposal.adoptionBlock = adoptionBlock;
  }
  if (rejections.length > 0) {
    proposal.rejections = rejections;
  }
  return { schemaVersion: 1, proposal, verification: verificationReport({ gate, fixtures }) };
}

function baseReport(overrides = {}) {
  return {
    schemaVersion: 1,
    mode: "optimize",
    source: { path: "/tmp/spec.json", kind: "spec" },
    inputs: { inputPath: "/tmp/input.json", fixturesPath: "/tmp/fixtures", baselinePath: null },
    tools: { goltverify: { command: "goltverify", version: "0.8.0", binary: "/bin/goltverify" } },
    lint: { ok: true, report: lintReport() },
    trace: null,
    comparison: { ok: true, report: optimizeReport() },
    adoption: null,
    ...overrides,
  };
}

function buttonTag(html) {
  const match = html.match(/<button id="adopt-button"[^>]*>/);
  return match ? match[0] : null;
}

function candidatePreview(overrides = {}) {
  return {
    mode: "optimize",
    gate: { allowed: true, reasons: [], gate: "verified", fixtures: 2 },
    tool: { command: "goltverify", version: "0.8.0" },
    beforeText: '{"big":9007199254740993,"ratio":1.0,"x":"<old>"}\n',
    candidateText: '{"big":9007199254740993,"ratio":1.0,"x":"<new>"}\n',
    beforePretty: '{\n  "big": 9007199254740993,\n  "ratio": 1.0,\n  "x": "<old>"\n}\n',
    afterPretty: '{\n  "big": 9007199254740993,\n  "ratio": 1.0,\n  "x": "<new>"\n}\n',
    changes: [
      { path: "$.x", kind: "changed", before: '"<old>"', after: '"<new>"' },
      { path: "$", kind: "order", before: "big, ratio, x", after: "ratio, big, x" },
    ],
    lineDiff: [
      { kind: "same", text: "{", beforeLine: 1, afterLine: 1 },
      { kind: "remove", text: '  "x": "<old>",', beforeLine: 2, afterLine: null },
      { kind: "add", text: '  "x": "<new>",', beforeLine: null, afterLine: 2 },
      { kind: "same", text: "}", beforeLine: 3, afterLine: 3 },
    ],
    ...overrides,
  };
}

test("renderReportHtml locks the webview down with a nonce CSP and local assets", () => {
  const html = renderReportHtml(baseReport(), ASSETS);
  assert.match(html, /http-equiv="Content-Security-Policy"/);
  assert.match(html, /default-src 'none'/);
  assert.match(html, /style-src vscode-webview:\/\/report/);
  assert.match(html, /script-src 'nonce-nonce123'/);
  assert.match(html, /<link rel="stylesheet" href="vscode-webview:\/\/report\/media\/report\.css">/);
  assert.match(html, /<script nonce="nonce123" src="vscode-webview:\/\/report\/media\/report\.js"><\/script>/);
  assert.equal(html.includes("http://"), false);
  assert.equal(html.includes("https://"), false);
});

test("renderReportHtml labels discovered fixture inputs without temporary paths", () => {
  const single = renderReportHtml(
    baseReport({
      inputs: {
        inputPath: "/tmp/input.json",
        fixturesPath: null,
        fixturesSource: { kind: "input-file", inputPath: "/tmp/input.json" },
        baselinePath: null,
      },
    }),
    ASSETS
  );
  assert.match(single, /fixtures: <code>\/tmp\/input\.json<\/code> <span class="badge badge-neutral">single input<\/span>/);

  const paired = renderReportHtml(
    baseReport({
      inputs: {
        inputPath: null,
        fixturesPath: null,
        fixturesSource: { kind: "paired-inputs", inputPaths: ["/tmp/one - Input.json", "/tmp/two - Input.json"] },
        baselinePath: null,
      },
    }),
    ASSETS
  );
  assert.match(paired, /fixtures: <code>one - Input\.json, two - Input\.json<\/code> <span class="badge badge-neutral">paired inputs<\/span>/);
});

test("renderReportHtml escapes every report value it renders", () => {
  const html = renderReportHtml(
    baseReport({
      source: { path: "/tmp/<script>alert(1)</script>.json", kind: "spec" },
      lint: {
        ok: true,
        report: lintReport({
          findings: [
            {
              code: "unknown-operation",
              severity: "error",
              message: "<img src=x onerror=alert(1)>",
              path: "$.<b>",
              suggestions: [{ kind: "replace", message: "<svg onload=alert(2)>", value: "shift" }],
            },
          ],
        }),
      },
    }),
    ASSETS
  );
  assert.equal(html.includes("<script>alert(1)</script>"), false);
  assert.equal(html.includes("<img src=x"), false);
  assert.equal(html.includes("<svg onload"), false);
  assert.equal(html.includes("&lt;script&gt;alert(1)&lt;/script&gt;"), true);
  assert.equal(html.includes("&lt;img src=x onerror=alert(1)&gt;"), true);
  assert.equal(html.includes("&lt;svg onload=alert(2)&gt;"), true);
  assert.equal(escapeHtml(`<&>"'`), "&lt;&amp;&gt;&quot;&#39;");
});

test("verified optimize reports enable the adopt button and state the limit of the evidence", () => {
  const html = renderReportHtml(
    baseReport({
      comparison: {
        ok: true,
        report: optimizeReport({
          passes: [
            { name: "empty-step", version: 1, status: "applied", location: "$[1]", rewrite: "removed empty step" },
          ],
        }),
      },
    }),
    ASSETS
  );
  assert.equal(html.includes("Adoption allowed"), true);
  assert.equal(html.includes("Adoption blocked"), false);
  assert.equal(html.includes("verified on 2 fixture(s)"), true);
  assert.equal(html.includes("not a proof that they are equivalent"), true);
  assert.equal(html.includes(CAVEAT), true);
  assert.equal(html.includes("Steps: 2 → 1"), true);
  assert.equal(html.includes("empty-step"), true);
  assert.equal(html.includes("removed empty step"), true);
  const tag = buttonTag(html);
  assert.ok(tag);
  assert.equal(tag.includes('data-adopt-allowed="true"'), true);
  assert.equal(tag.includes("disabled"), false);
});

test("reports without fixtures block adoption and disable the adopt button", () => {
  const html = renderReportHtml(
    baseReport({ comparison: { ok: true, report: optimizeReport({ gate: "unverified", fixtures: 0 }) } }),
    ASSETS
  );
  assert.equal(html.includes("Adoption allowed"), false);
  assert.equal(html.includes("Adoption blocked"), true);
  assert.equal(html.includes("no-fixtures"), true);
  const tag = buttonTag(html);
  assert.ok(tag);
  assert.equal(tag.includes("disabled"), true);
  assert.equal(tag.includes("data-adopt-allowed"), false);
});

test("lift adoptionBlock keeps adoption blocked even with a verified gate", () => {
  const html = renderReportHtml(
    baseReport({
      mode: "lift",
      comparison: {
        ok: true,
        report: liftReport({
          adoptionBlock: { code: "placeholder-container-seeding", reason: "known behaviour difference" },
          steps: [
            { step: 0, operation: "shift", status: "rejected", rules: 1, mappedRules: 0 },
            { step: 1, operation: "modify", status: "lifted", rules: 2, mappedRules: 2 },
          ],
          rejections: [
            { step: 0, operation: "shift", path: "$[0].spec", code: "unsupported-path", reason: "alternation" },
          ],
        }),
      },
    }),
    ASSETS
  );
  assert.equal(html.includes("Adoption blocked"), true);
  assert.equal(html.includes("adoption-block"), true);
  assert.equal(html.includes("placeholder-container-seeding"), true);
  assert.equal(html.includes("known behaviour difference"), true);
  assert.equal(html.includes("unsupported-path"), true);
  assert.equal(html.includes("alternation"), true);
  assert.equal(html.includes("copy rules"), true);
  assert.equal(html.includes("original lookup table names"), true);
  const tag = buttonTag(html);
  assert.ok(tag);
  assert.equal(tag.includes("disabled"), true);
  assert.equal(tag.includes("data-adopt-allowed"), false);
});

test("the adopt button is derived from the comparison report, not from a mutable adoption field", () => {
  const report = baseReport({
    comparison: { ok: true, report: optimizeReport({ gate: "unverified", fixtures: 0 }) },
    adoption: { mode: "optimize", allowed: true, reasons: [], gate: "verified", fixtures: 2 },
  });
  const gate = gateForReport(report);
  assert.equal(gate.allowed, false);
  assert.equal(gate.reasons[0].code, "no-fixtures");
  const html = renderReportHtml(report, ASSETS);
  assert.equal(html.includes("Adoption allowed"), false);
  assert.equal(html.includes("Adoption blocked"), true);
});

test("review mode shows the comparison gate without any adopt action", () => {
  const verified = renderReportHtml(
    baseReport({
      mode: "review",
      source: { path: "/tmp/mapping.json", kind: "table" },
      comparison: { ok: true, report: verificationReport({ gate: "verified", fixtures: 2 }) },
    }),
    ASSETS
  );
  assert.equal(verified.includes("Fixture comparison: verified"), true);
  assert.equal(verified.includes('id="adopt-button"'), false);
  assert.equal(verified.includes("2 fixture(s)"), true);
  assert.equal(verified.includes("not a proof that they are equivalent"), true);

  const mismatch = renderReportHtml(
    baseReport({
      mode: "review",
      comparison: { ok: true, report: verificationReport({ gate: "mismatch", fixtures: 2 }) },
    }),
    ASSETS
  );
  assert.equal(mismatch.includes("Fixture comparison: mismatch"), true);

  const skipped = renderReportHtml(
    baseReport({
      mode: "review",
      inputs: { inputPath: null, fixturesPath: null, baselinePath: null },
      trace: null,
      comparison: null,
    }),
    ASSETS
  );
  assert.equal(skipped.includes("Not run: no baseline transformation was selected."), true);
  assert.equal(skipped.includes("Not run: no input document was selected for golttrace."), true);
});

test("lint section renders findings, suggestions, duplicates and section errors", () => {
  const html = renderReportHtml(
    baseReport({
      lint: {
        ok: true,
        report: lintReport({
          findings: [
            {
              code: "unknown-function",
              severity: "error",
              message: "unknown function",
              path: "$[0].spec.a",
              suggestions: [{ kind: "replace", message: "replace foo with bar" }],
              related: [{ source: "spec.json", path: "$[0]" }],
            },
            { code: "escaped-json", severity: "warning", message: "escaped json", path: "$[1].spec.x" },
          ],
          duplicates: [
            {
              kind: "exact",
              hash: "abc",
              size: 120,
              intentional: false,
              paths: [{ source: "spec.json", path: "$[0]" }, { source: "spec.json", path: "$[1]" }],
            },
            { kind: "template", hash: "def", size: 90, intentional: true, paths: [] },
          ],
          largest: [{ source: "spec.json", path: "$[0].spec", bytes: 300 }],
        }),
      },
    }),
    ASSETS
  );
  assert.equal(html.includes("1 error(s), 1 warning(s), 2 duplicate group(s), 1 non-intentional"), true);
  assert.equal(html.includes("unknown-function"), true);
  assert.equal(html.includes("replace foo with bar"), true);
  assert.equal(html.includes("spec.json:$[0]"), true);
  assert.equal(html.includes("escaped-json"), true);
  assert.equal(html.includes("intentional"), true);
  assert.equal(html.includes("Largest subtrees (1)"), true);

  const failed = renderReportHtml(
    baseReport({ lint: { ok: false, error: { code: "decode-error", message: "invalid JSON at line 1" } } }),
    ASSETS
  );
  assert.equal(failed.includes("decode-error"), true);
  assert.equal(failed.includes("invalid JSON at line 1"), true);
});

test("trace section renders coverage gaps, lookup coverage and unmeasured input", () => {
  const html = renderReportHtml(
    baseReport({
      trace: {
        ok: true,
        report: {
          schemaVersion: 1,
          steps: [{ index: 0, operation: "shift", changes: [] }],
          coverage: {
            unmatchedInput: ["$.extra"],
            rules: [
              { step: 0, operation: "shift", rule: "a", matches: 0, writes: 0, unresolved: 0 },
              { step: 0, operation: "shift", rule: "b", matches: 0, writes: 0, unresolved: 0, origin: { kind: "table-entry" } },
              { step: 0, operation: "shift", rule: "d", matches: 1, writes: 0, unresolved: 1 },
            ],
            tables: [
              {
                name: "country",
                mode: "stock",
                totalEntries: 2,
                usedEntries: 1,
                coveredEntries: ["US"],
                uncoveredEntries: ["FR"],
              },
            ],
          },
        },
      },
    }),
    ASSETS
  );
  assert.equal(html.includes("$.extra"), true);
  assert.equal(html.includes("step 0 shift"), true);
  assert.equal(html.includes("<code>a</code>"), true);
  assert.equal(html.includes("<code>b</code>"), false);
  assert.equal(html.includes("Uncovered entries:"), true);
  assert.equal(html.includes("<code>FR</code>"), true);
  assert.equal(html.includes("1/2 entries used"), true);
  assert.equal(html.includes("describes this one traced run only"), true);

  const unmeasured = renderReportHtml(
    baseReport({
      trace: {
        ok: true,
        report: { schemaVersion: 1, steps: [], coverage: { unmatchedInput: null, rules: [] } },
      },
    }),
    ASSETS
  );
  assert.equal(unmeasured.includes("Unmatched input was not measured for this trace"), true);

  const traceError = renderReportHtml(
    baseReport({ trace: { ok: false, error: { code: "decode-error", message: "bad input" } } }),
    ASSETS
  );
  assert.equal(traceError.includes("decode-error"), true);
  assert.equal(traceError.includes("bad input"), true);
});

test("verification renders differences, side errors and comparison failures", () => {
  const html = renderReportHtml(
    baseReport({
      mode: "review",
      comparison: {
        ok: true,
        report: verificationReport({
          gate: "mismatch",
          fixtures: 2,
          results: [
            {
              name: "one",
              status: "different",
              differences: [{ path: "$.amount", kind: "literal", before: "2.0", after: "2" }],
            },
            {
              name: "two",
              status: "error",
              errors: [
                { side: "before", phase: "transform", message: "before failed" },
                { side: "after", phase: "transform", message: "after failed" },
              ],
            },
          ],
        }),
      },
    }),
    ASSETS
  );
  assert.equal(html.includes("Fixture gate"), true);
  assert.equal(html.includes("mismatch"), true);
  assert.equal(html.match(/badge-bad">verified<\/span>/) === null, true);
  assert.equal(html.includes("$.amount"), true);
  assert.equal(html.includes("2.0"), true);
  assert.equal(html.includes("before failed"), true);
  assert.equal(html.includes("after failed"), true);
  assert.equal(html.includes("before-hash"), true);

  const failed = renderReportHtml(
    baseReport({
      comparison: { ok: false, error: { code: "invalid-fixture", message: "bad fixture" } },
    }),
    ASSETS
  );
  assert.equal(failed.includes("invalid-fixture"), true);
  assert.equal(failed.includes("bad fixture"), true);
  assert.equal(failed.includes("Adoption blocked"), true);
  assert.equal(failed.includes("comparison-failed"), true);
  const tag = buttonTag(failed);
  assert.ok(tag);
  assert.equal(tag.includes("disabled"), true);
});

test("candidate preview renders changed locations, line diff, exact candidate bytes and confirm/cancel actions", () => {
  const html = renderReportHtml(baseReport(), ASSETS, candidatePreview());
  assert.equal(html.includes('id="preview"'), true);
  assert.equal(html.includes("Candidate preview"), true);
  assert.equal(html.includes("Preview only: nothing has been written."), true);
  assert.equal(html.includes("Adoption allowed"), false);
  assert.equal(html.includes('id="adopt-button"'), false);

  assert.equal(html.includes("<code>$.x</code>"), true);
  assert.equal(html.includes("<code>&quot;&lt;old&gt;&quot;</code>"), true);
  assert.equal(html.includes("<code>&quot;&lt;new&gt;&quot;</code>"), true);
  assert.equal(html.includes('"<old>"'), false, "raw token text is escaped");
  assert.equal(html.includes("big, ratio, x"), true);
  assert.equal(html.includes("ratio, big, x"), true);

  assert.equal(html.includes('class="diff-line diff-remove"'), true);
  assert.equal(html.includes('class="diff-line diff-add"'), true);
  assert.equal(html.includes('class="diff-line diff-same"'), true);
  assert.equal(html.includes('<span class="diff-gutter">- 2</span>'), true);
  assert.equal(html.includes('<span class="diff-gutter">+ 2</span>'), true);
  assert.equal(html.includes("&quot;x&quot;: &quot;&lt;old&gt;&quot;"), true);

  assert.equal(html.includes("Exact candidate JSON from goltverify"), true);
  assert.equal(html.includes("9007199254740993"), true);
  assert.equal(html.includes("1.0"), true);

  const confirm = html.match(/<button id="confirm-adopt-button"[^>]*>/);
  assert.ok(confirm);
  assert.equal(confirm[0].includes('data-adopt-allowed="true"'), true);
  assert.equal(confirm[0].includes("disabled"), false);
  assert.match(html, /<button id="cancel-preview-button"[^>]*>/);

  const injected = renderReportHtml(
    baseReport(),
    ASSETS,
    candidatePreview({ candidateText: '{"x":"<script>alert(1)</script>"}\n' })
  );
  assert.equal(injected.includes("<script>alert(1)</script>"), false);
  assert.equal(injected.includes("&lt;script&gt;alert(1)&lt;/script&gt;"), true);
});

test("candidate preview is not offered when the gate is blocked or the preview belongs to another mode", () => {
  const blocked = renderReportHtml(
    baseReport({ comparison: { ok: true, report: optimizeReport({ gate: "unverified", fixtures: 0 }) } }),
    ASSETS,
    candidatePreview()
  );
  assert.equal(blocked.includes("Adoption blocked"), true);
  assert.equal(blocked.includes('id="preview"'), false);
  assert.equal(blocked.includes('id="confirm-adopt-button"'), false);
  const adopt = buttonTag(blocked);
  assert.ok(adopt);
  assert.equal(adopt.includes("disabled"), true);

  const mismatched = renderReportHtml(
    baseReport({ mode: "lift", comparison: { ok: true, report: liftReport() } }),
    ASSETS,
    candidatePreview({ mode: "optimize" })
  );
  assert.equal(mismatched.includes('id="preview"'), false);
  assert.equal(mismatched.includes('id="adopt-button"'), true);

  const review = renderReportHtml(
    baseReport({ mode: "review", comparison: { ok: true, report: verificationReport() } }),
    ASSETS,
    candidatePreview()
  );
  assert.equal(review.includes('id="preview"'), false);
  assert.equal(review.includes('id="adopt-button"'), false);
});

test("candidate preview handles an unchanged candidate with muted placeholders", () => {
  const html = renderReportHtml(baseReport(), ASSETS, candidatePreview({ changes: [], lineDiff: [] }));
  assert.equal(html.includes("The candidate JSON is unchanged from the source."), true);
  assert.equal(html.includes("No line differences."), true);
  assert.equal(html.includes('id="confirm-adopt-button"'), true);
});

test("optimize candidate preview labels the structural diff as changed locations", () => {
  const html = renderReportHtml(baseReport(), ASSETS, candidatePreview());
  assert.equal(html.includes("<h3>Changed locations</h3>"), true);
  assert.match(html, /<table class="diff-changes">/);
  assert.equal(html.includes("Lift proposal summary"), false);
  assert.equal(html.includes("Cross-format line diff"), false);
  assert.equal(html.includes("cross-format rewrite"), false);
  assert.equal(html.includes("<h3>Diff</h3>"), true);
});

test("lift candidate preview shows the proposal summary and a cross-format line diff without a root type-changed row", () => {
  const lift = liftReport({
    steps: [
      { step: 0, operation: "shift", status: "rejected", rules: 2, mappedRules: 1 },
      { step: 1, operation: "modify", status: "lifted", rules: 3, mappedRules: 3 },
    ],
    rejections: [
      { step: 0, operation: "shift", path: "$[0].spec.a", code: "unsupported-path", reason: "alternation" },
    ],
  });
  const report = baseReport({
    mode: "lift",
    comparison: { ok: true, report: lift },
  });
  const preview = candidatePreview({
    mode: "lift",
    changes: [
      { path: "$", kind: "type-changed", before: "[{\"operation\":\"shift\"}]", after: '{"rules":[]}' },
    ],
    lineDiff: [
      { kind: "remove", text: '[', beforeLine: 1, afterLine: null },
      { kind: "add", text: '{', beforeLine: null, afterLine: 1 },
      { kind: "add", text: '  "rules": [', beforeLine: null, afterLine: 2 },
    ],
  });
  const html = renderReportHtml(report, ASSETS, preview);

  assert.equal(html.includes("<h2>Candidate preview</h2>"), true);
  assert.equal(html.includes("badge-neutral\">cross-format rewrite</span>"), true);
  assert.equal(html.includes("<h3>Lift proposal summary</h3>"), true);
  assert.equal(
    html.includes("2 step(s), 5 rule(s) total, 4 rule(s) mapped."),
    true
  );
  assert.equal(html.includes("<h4>Step statuses</h4>"), true);
  assert.equal(html.includes("mapped 1 of 2 rule(s)"), true);
  assert.equal(html.includes("mapped 3 of 3 rule(s)"), true);
  assert.equal(html.includes("badge-bad\">rejected</span>"), true);
  assert.equal(html.includes("badge-ok\">lifted</span>"), true);
  assert.equal(html.includes("<h4>Rule count</h4>"), true);
  assert.equal(
    html.includes("5 rule(s) across 2 step(s); 4 rule(s) mapped into the candidate mapping table."),
    true
  );
  assert.equal(html.includes("<h4>Rejections</h4>"), true);
  assert.equal(html.includes("unsupported-path"), true);
  assert.equal(html.includes("alternation"), true);
  assert.equal(html.includes("<h4>Metadata</h4>"), true);
  assert.equal(html.includes("Recoverable: copy rules"), true);
  assert.equal(html.includes("Unrecoverable: original lookup table names"), true);
  assert.equal(html.includes("<h4>Adoption block</h4>"), true);
  assert.equal(html.includes("No adoption block was reported."), true);

  assert.equal(html.includes("<h3>Cross-format line diff</h3>"), true);
  assert.equal(
    html.includes("This compares a chainr spec with a mapping table. The line view is a cross-format rewrite and does not imply one-to-one rule correspondence."),
    true
  );
  assert.equal(html.includes("<h3>Changed locations</h3>"), false);
  assert.equal(html.includes("type-changed"), false, "the root type change of a chainr-vs-table diff is never shown");
  assert.equal(html.includes("diff-changes"), false);
  assert.equal(html.includes("Preview only: nothing has been written."), true);
  assert.match(html, /<button id="confirm-adopt-button"[^>]*>/);
  assert.match(html, /<button id="cancel-preview-button"[^>]*>/);
});

test("lift candidate preview reports missing rejections, metadata and adoption blocks explicitly", () => {
  const report = baseReport({ mode: "lift", comparison: { ok: true, report: liftReport() } });
  report.comparison.report.proposal.metadata = { recoverable: [], unrecoverable: [] };
  const html = renderReportHtml(report, ASSETS, candidatePreview({ mode: "lift" }));
  assert.equal(html.includes("0 step(s), 0 rule(s) total, 0 rule(s) mapped."), true);
  assert.equal(html.includes("No steps were reported."), true);
  assert.equal(html.includes("No lift rejections were reported."), true);
  assert.equal(html.includes("Recoverable: none reported"), true);
  assert.equal(html.includes("Unrecoverable: none reported"), true);
  assert.equal(html.includes("No adoption block was reported."), true);
});

test("candidate preview labels a wrapped source without exposing the wrapper object", () => {
  const fromPreview = renderReportHtml(baseReport(), ASSETS, candidatePreview({ wrapped: true }));
  assert.equal(fromPreview.includes("Rules extracted from the wrapper"), true);
  assert.equal(fromPreview.includes("badge-neutral\">wrapped source</span>"), true);
  assert.equal(
    fromPreview.includes("only the top-level <code>conversionRules</code> array is compared as the original-spec side"),
    true
  );

  const fromReport = renderReportHtml(
    baseReport({ source: { path: "/tmp/rule.json", kind: "spec", wrapped: true } }),
    ASSETS,
    candidatePreview({ wrapped: false })
  );
  assert.equal(fromReport.includes("Rules extracted from the wrapper"), true);
  assert.equal(fromReport.includes("badge-neutral\">wrapped spec</span>"), true);

  const plain = renderReportHtml(baseReport(), ASSETS, candidatePreview({ wrapped: false }));
  assert.equal(plain.includes("Rules extracted from the wrapper"), false);
});

test("candidate preview discloses a whole-file replacement when the line diff fell back", () => {
  const fallback = renderReportHtml(
    baseReport(),
    ASSETS,
    candidatePreview({ lineDiffFallback: true, lineDiffCellLimit: 4000000 })
  );
  assert.equal(fallback.includes("badge-warn\">whole-file replacement</span>"), true);
  assert.equal(
    fallback.includes(
      "The line diff exceeded the 4,000,000 line-pair cell limit, so this view falls back to listing every source line as removed and every candidate line as added instead of computing a minimal diff."
    ),
    true
  );

  const customLimit = renderReportHtml(
    baseReport(),
    ASSETS,
    candidatePreview({ lineDiffFallback: true, lineDiffCellLimit: 2500000 })
  );
  assert.equal(customLimit.includes("2,500,000 line-pair cell limit"), true);

  const normal = renderReportHtml(baseReport(), ASSETS, candidatePreview({ lineDiffFallback: false }));
  assert.equal(normal.includes("whole-file replacement"), false);
});

test("a preview blocked by duplicate keys shows the error and offers no adoption action", () => {
  const message =
    'Duplicate object member name "a" at $.rules<0> (offset 40; first defined at offset 12). ' +
    "Rename or remove the duplicate member so the JSON structure has no ambiguous keys. <script>alert(1)</script>";
  const html = renderReportHtml(baseReport(), ASSETS, null, { code: "duplicate-key", message });
  assert.equal(html.includes("<h2>Preview blocked</h2>"), true);
  assert.equal(html.includes("badge-bad\">duplicate-key</span>"), true);
  assert.equal(html.includes("Duplicate object member name"), true);
  assert.equal(html.includes("Rename or remove the duplicate member"), true);
  assert.equal(html.includes("$.rules&lt;0&gt;"), true);
  assert.equal(html.includes("<script>alert(1)</script>"), false, "the error message is escaped");
  assert.equal(html.includes("&lt;script&gt;alert(1)&lt;/script&gt;"), true);
  assert.equal(
    html.includes(
      "No candidate preview is available and no adoption action is offered. Fix the reported JSON error, then rerun the comparison to preview a new candidate."
    ),
    true
  );
  assert.equal(html.includes(CAVEAT), true);
  assert.equal(html.includes("Candidate preview"), false);
  assert.equal(html.includes("Preview only: nothing has been written."), false);
  assert.equal(html.includes('id="confirm-adopt-button"'), false);
  assert.equal(html.includes('id="adopt-button"'), false);
  assert.equal(html.includes('id="cancel-preview-button"'), false);
  assert.equal(html.includes("Adoption allowed"), false);
});

test("candidate preview keeps large integers and decimal literals byte-for-byte in every view", () => {
  const html = renderReportHtml(
    baseReport(),
    ASSETS,
    candidatePreview({
      beforeText: '{"big":9007199254740993,"ratio":1.0}\n',
      candidateText: '{"big":9007199254740993,"ratio":1.0}\n',
      beforePretty: '{\n  "big": 9007199254740993,\n  "ratio": 1.0\n}\n',
      afterPretty: '{\n  "big": 9007199254740993,\n  "ratio": 1.0\n}\n',
      changes: [],
      lineDiff: [
        { kind: "same", text: "{", beforeLine: 1, afterLine: 1 },
        { kind: "same", text: '  "big": 9007199254740993,', beforeLine: 2, afterLine: 2 },
        { kind: "same", text: '  "ratio": 1.0', beforeLine: 3, afterLine: 3 },
        { kind: "same", text: "}", beforeLine: 4, afterLine: 4 },
      ],
    })
  );
  assert.equal(html.includes("9007199254740993"), true);
  assert.equal(html.includes("9007199254740992"), false, "the large integer must not be rounded through a JavaScript number");
  assert.equal(html.includes("&quot;big&quot;: 9007199254740993"), true);
  assert.equal(html.includes("&quot;ratio&quot;: 1.0"), true);
  assert.equal(html.includes("&quot;ratio&quot;:1.0"), true);
});
