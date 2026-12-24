"use strict";

const assert = require("node:assert/strict");
const path = require("node:path");
const test = require("node:test");

const { loadBundle } = require("../src/bundle");
const { CliError } = require("../src/cli");
const { CAVEAT, renderBundleHtml } = require("../src/webview");

const ASSETS = {
  cspSource: "vscode-webview://bundle",
  nonce: "nonce456",
  reportScriptUri: "vscode-webview://bundle/media/report.js",
  reportStyleUri: "vscode-webview://bundle/media/report.css",
};

function versionResult(command) {
  return { command, args: ["-version"], exitCode: 0, stdout: `${command} 0.8.0\n`, stderr: "" };
}

function validateRunner(validateResult) {
  const calls = [];
  const runCommand = async (command, args, options) => {
    calls.push({ command, args: [...args], options });
    if (args.length === 1 && args[0] === "-version") {
      return versionResult(command);
    }
    return { command, args: [...args], ...validateResult };
  };
  return { calls, runCommand };
}

function notRun(reason) {
  return { schemaVersion: 1, status: "notRun", reason };
}

function runSlot(report) {
  return { schemaVersion: 1, status: "run", report };
}

function lintReport() {
  return {
    schemaVersion: 1,
    findings: [{ code: "lint-rule", severity: "error", message: "bad rule", source: "spec", path: "$.a" }],
    duplicates: [],
    largest: [],
  };
}

function traceReport() {
  return {
    schemaVersion: 1,
    input: { a: 1 },
    output: { b: 1 },
    steps: [{ index: 0, operation: "shift", changes: [{ path: "$.b", kind: "added" }] }],
    coverage: {
      unmatchedInput: ["$.a"],
      rules: [
        { rule: "a", operation: "shift", matches: 1 },
        { rule: "b", operation: "shift", matches: 0 },
        { rule: "c", operation: "shift", matches: 1, unresolved: 1 },
      ],
      tables: [{ name: "lookup", usedEntries: 1, totalEntries: 2, uncoveredEntries: ["missing-key"] }],
    },
  };
}

function redactedTraceReport() {
  return {
    schemaVersion: 1,
    input: null,
    output: null,
    steps: [{ index: 0, operation: "shift", input: null, output: null, changes: [{ path: "", kind: "added", before: null, after: null }] }],
    coverage: {
      unmatchedInput: [""],
      rules: [
        { step: 0, operation: "shift", rule: "", matches: 1, writes: 1, unresolved: 0 },
        { step: 0, operation: "shift", rule: "", matches: 0, writes: 0, unresolved: 0 },
        { step: 0, operation: "shift", rule: "", matches: 1, writes: 1, unresolved: 1 },
      ],
      tables: [{ mode: "stock", totalEntries: 2, usedEntries: 1, coveredEntries: [], uncoveredEntries: [] }],
    },
  };
}

function verificationReport({ gate = "verified", fixtures = 2 } = {}) {
  return {
    schemaVersion: 1,
    gate,
    beforeHash: "before-hash",
    afterHash: "after-hash",
    fixturesHash: "fixtures-hash",
    fixtures,
    results: Array.from({ length: fixtures }, (_, index) => ({
      name: `fixture-${index + 1}`,
      status: gate === "verified" ? "equal" : "different",
    })),
  };
}

function optimizeReport() {
  return {
    schemaVersion: 1,
    before: { steps: 2, compactBytes: 80, sourceBytes: 90 },
    after: { steps: 1, compactBytes: 40 },
    passes: [{ name: "compact", version: 1, location: "steps[0]", status: "applied", rewrite: "merged steps" }],
    candidate: [{ operation: "shift", spec: { a: "b" } }],
  };
}

function liftReport() {
  return {
    schemaVersion: 1,
    liftable: false,
    steps: [{ step: 0, operation: "lookup", status: "rejected", mappedRules: 0, rules: 1 }],
    metadata: { recoverable: ["copy rules"], unrecoverable: ["lookup table order"] },
    rejections: [{ step: 0, operation: "lookup", code: "lookup-table", reason: "lookup tables do not lift" }],
  };
}

function optimizeRedactedReport() {
  return {
    schemaVersion: 1,
    before: { steps: 2, compactBytes: 80, sourceBytes: 90 },
    after: { steps: 1, compactBytes: 40 },
    passes: [{ name: "compact", version: 1, location: "", status: "applied", rewrite: "merged steps" }],
  };
}

function liftRedactedReport() {
  return {
    schemaVersion: 1,
    liftable: true,
    steps: [{ step: 0, operation: "shift", status: "lifted", mappedRules: 1, rules: 1 }],
    metadata: { recoverable: ["copy rules"], unrecoverable: [] },
  };
}

function liftRedactedRejectedReport() {
  return {
    schemaVersion: 1,
    liftable: false,
    steps: [{
      step: 0,
      operation: "shift",
      status: "rejected",
      mappedRules: 0,
      rules: 1,
      rejections: [{ step: 0, operation: "shift", path: "", code: "unsupported-path", reason: "path syntax is not supported by mapping tables" }],
    }],
    metadata: { recoverable: [], unrecoverable: [] },
    rejections: [{ step: 0, operation: "shift", path: "", code: "unsupported-path", reason: "path syntax is not supported by mapping tables" }],
  };
}

function lintRedactedReport() {
  return {
    schemaVersion: 1,
    findings: [
      {
        code: "duplicate-rule-set",
        severity: "error",
        message: "duplicate ruleSetId and version",
        path: "",
        related: [{ path: "" }],
      },
      {
        code: "unknown-function",
        severity: "error",
        message: "unknown modifier function",
        path: "",
        suggestions: [
          {
            kind: "replace-function",
            message: "replace the function name, keeping the arguments and the rest of the expression",
            path: "",
          },
        ],
      },
    ],
    duplicates: [{ kind: "exact", hash: "abc", size: 308, paths: [{ path: "" }, { path: "" }], intentional: false }],
    largest: [{ path: "", bytes: 308 }],
  };
}

function liftPayloadReport() {
  return {
    schemaVersion: 1,
    liftable: true,
    steps: [{ step: 0, operation: "shift", status: "lifted", mappedRules: 1, rules: 1 }],
    metadata: { recoverable: ["copy rules"], unrecoverable: [] },
    candidate: [{ operation: "shift", spec: { a: "b" } }],
    adoptionBlock: { code: "placeholder-container-seeding", reason: "array containers need placeholder seeding" },
  };
}

function baseBundle(overrides = {}) {
  return {
    schemaVersion: 1,
    bundleHash: "a".repeat(64),
    generator: { command: "goltreview", version: "0.8.0" },
    tools: { goltlint: "0.8.0", golttrace: "0.8.0", goltverify: "0.8.0" },
    privacy: { sourceNamesIncluded: false, fixtureNamesIncluded: false, payloadIncluded: false },
    source: { kind: "spec", hash: "source-hash" },
    comparison: { before: { kind: "spec", hash: "before-hash" }, after: { kind: "spec", hash: "after-hash" } },
    fixtures: { count: 1, hash: "fixtures-hash", items: [{ id: "fixture-001" }] },
    reports: {
      lint: runSlot(lintReport()),
      trace: notRun("-input was not supplied"),
      verification: notRun("no before/after comparison or proposal was requested"),
      optimize: notRun("not requested"),
      lift: notRun("not requested; only one of -optimize and -lift may be selected per bundle"),
    },
    coverage: {
      trace: { status: "notRun" },
      verification: { status: "notRun" },
    },
    ...overrides,
  };
}

test("loadBundle invokes goltreview -version and -validate-bundle before returning the validated bundle", async () => {
  const bundle = baseBundle();
  const raw = `${JSON.stringify(bundle, null, 2)}\n`;
  const { calls, runCommand } = validateRunner({ exitCode: 0, stdout: raw, stderr: "" });

  const loaded = await loadBundle("evidence/bundle.json", {
    binary: "/fake/goltreview",
    runCommand,
  });

  assert.equal(loaded.bundle.bundleHash, bundle.bundleHash);
  assert.equal(loaded.raw, raw.trim());
  assert.equal(loaded.bundlePath, path.resolve("evidence/bundle.json"));
  assert.equal(loaded.tool.command, "goltreview");
  assert.equal(loaded.tool.version, "0.8.0");
  assert.equal(calls.length, 2);
  assert.equal(calls[0].command, "goltreview");
  assert.deepEqual(calls[0].args, ["-version"]);
  assert.equal(calls[1].command, "goltreview");
  assert.deepEqual(calls[1].args, [
    "-validate-bundle",
    path.resolve("evidence/bundle.json"),
    "-error-format",
    "json",
  ]);
  assert.equal(calls[1].options.binary, "/fake/goltreview");
});

test("loadBundle requires a bundle path without invoking the CLI", async () => {
  let called = false;
  await assert.rejects(
    () => loadBundle("", { runCommand: async () => { called = true; } }),
    (err) => err instanceof CliError && err.code === "missing-bundle"
  );
  assert.equal(called, false);
});

test("loadBundle surfaces the CLI invalid-bundle error as a failed validation", async () => {
  const { calls, runCommand } = validateRunner({
    exitCode: 1,
    stdout: "{\"schemaVersion\":1}",
    stderr: JSON.stringify({
      error: { code: "invalid-bundle", message: "review: invalid bundle: bundleHash does not match content" },
    }),
  });

  await assert.rejects(
    () => loadBundle("tampered.json", { binary: "/fake/goltreview", runCommand }),
    (err) =>
      err instanceof CliError &&
      err.code === "invalid-bundle" &&
      err.exitCode === 1 &&
      /bundleHash does not match content/.test(err.message) &&
      err.detail &&
      err.detail.code === "invalid-bundle"
  );
  assert.equal(calls.length, 2);
  assert.equal(calls[1].args[0], "-validate-bundle");
});

test("loadBundle refuses an older CLI before running -validate-bundle", async () => {
  const calls = [];
  const runCommand = async (command, args) => {
    calls.push({ command, args: [...args] });
    return { command, args: [...args], exitCode: 0, stdout: `${command} 0.7.1\n`, stderr: "" };
  };

  await assert.rejects(
    () => loadBundle("bundle.json", { binary: "/fake/goltreview", runCommand }),
    (err) =>
      err instanceof CliError &&
      err.code === "cli-version-too-old" &&
      err.version === "0.7.1" &&
      /required golt v0\.8\.0/.test(err.message)
  );
  assert.equal(calls.length, 1);
  assert.deepEqual(calls[0].args, ["-version"]);
});

test("loadBundle rejects non-JSON, non-object and unsupported schema output", async () => {
  const invalidJson = validateRunner({ exitCode: 0, stdout: "not json\n", stderr: "" });
  await assert.rejects(
    () => loadBundle("bundle.json", { binary: "/fake/goltreview", runCommand: invalidJson.runCommand }),
    (err) => err instanceof CliError && err.code === "invalid-report"
  );

  const commentedJson = validateRunner({
    exitCode: 0,
    stdout: `// not strict JSON\n${JSON.stringify(baseBundle())}\n`,
    stderr: "",
  });
  await assert.rejects(
    () => loadBundle("bundle.json", { binary: "/fake/goltreview", runCommand: commentedJson.runCommand }),
    (err) => err instanceof CliError && err.code === "invalid-report"
  );

  const arrayJson = validateRunner({ exitCode: 0, stdout: "[]\n", stderr: "" });
  await assert.rejects(
    () => loadBundle("bundle.json", { binary: "/fake/goltreview", runCommand: arrayJson.runCommand }),
    (err) => err instanceof CliError && err.code === "invalid-report"
  );

  const futureSchema = validateRunner({
    exitCode: 0,
    stdout: JSON.stringify({ schemaVersion: 2, bundleHash: "x" }),
    stderr: "",
  });
  await assert.rejects(
    () => loadBundle("bundle.json", { binary: "/fake/goltreview", runCommand: futureSchema.runCommand }),
    (err) =>
      err instanceof CliError &&
      err.code === "unsupported-report-schema" &&
      err.actual === 2
  );
});

test("renderBundleHtml locks the page down and reports every notRun slot with its reason", () => {
  const bundle = baseBundle();
  const raw = `${JSON.stringify(bundle, null, 2)}\n`;
  const html = renderBundleHtml(bundle, raw, ASSETS);

  assert.match(html, /http-equiv="Content-Security-Policy"/);
  assert.match(html, /default-src 'none'/);
  assert.match(html, /style-src vscode-webview:\/\/bundle/);
  assert.match(html, /script-src 'nonce-nonce456'/);
  assert.match(html, /<link rel="stylesheet" href="vscode-webview:\/\/bundle\/media\/report\.css">/);
  assert.match(html, /<script nonce="nonce456" src="vscode-webview:\/\/bundle\/media\/report\.js"><\/script>/);
  assert.equal(html.includes("http://"), false);
  assert.equal(html.includes("https://"), false);

  assert.match(html, /<h1>golt review bundle<\/h1>/);
  assert.match(html, /<code>goltreview<\/code> 0\.8\.0/);
  assert.match(html, new RegExp(`Bundle hash <code>${"a".repeat(64)}</code>`));
  assert.match(html, /Bundle schemaVersion 1/);
  assert.match(html, /<code>goltlint<\/code> 0\.8\.0/);
  assert.match(html, /Validated by <code>goltreview -validate-bundle<\/code> before display/);
  assert.match(html, /do not authenticate who produced the bundle/);
  assert.match(html, /does not implement a second validation/);

  assert.match(html, /source names.*excluded/);
  assert.match(html, /fixture names.*excluded/);
  assert.match(html, /payloads.*excluded/);
  assert.match(html, /payload excluded/);
  assert.match(html, /<code>fixture-001<\/code>/);
  assert.match(html, /fixtures hash <code>fixtures-hash<\/code>/);

  assert.match(html, /Lint <span class="badge badge-ok">run<\/span>/);
  assert.match(html, /bad rule/);
  assert.match(html, /Not run: -input was not supplied/);
  assert.match(html, /Not run: no before\/after comparison or proposal was requested/);
  assert.match(html, /Not run: not requested; only one of -optimize and -lift may be selected per bundle/);
  assert.match(html, /Trace coverage: not run\./);
  assert.match(html, /Verification coverage: not run\./);
  assert.match(html, /Raw JSON as validated by goltreview/);
  assert.match(html, /&quot;bundleHash&quot;:\s*&quot;a{64}&quot;/);
  assert.match(html, /Opening a review bundle never writes files and never modifies the bundle\./);
  assert.equal(html.includes("badge-ok\">verified"), false);
});

test("renderBundleHtml renders run reports and coverage caveats from the validated bundle", () => {
  const bundle = baseBundle({
    reports: {
      lint: runSlot(lintReport()),
      trace: runSlot(traceReport()),
      verification: runSlot(verificationReport({ gate: "mismatch", fixtures: 1 })),
      optimize: runSlot(optimizeReport()),
      lift: runSlot(liftReport()),
    },
    coverage: {
      trace: {
        status: "run",
        scope: "one-run",
        unmatchedInput: "measured",
        unmatchedPaths: ["$.a", "$.deep"],
        unusedRules: [{ step: 0, operation: "shift", rule: "b" }],
        unresolvedRules: [{ step: 0, operation: "shift", rule: "c" }],
        tables: [{ name: "lookup", totalEntries: 2, usedEntries: 1, uncoveredEntries: ["missing-key"] }],
      },
      verification: { status: "run", gate: "unverified", fixtures: 0 },
    },
  });
  const html = renderBundleHtml(bundle, JSON.stringify(bundle), ASSETS);

  assert.match(html, /Fixture gate <span class="badge badge-bad">mismatch<\/span>/);
  assert.match(html, /badge-neutral">1 fixture\(s\)/);
  assert.match(html, /badge-ok">candidate proposed/);
  assert.match(html, /merged steps/);
  assert.match(html, /badge-warn">not liftable/);
  assert.match(html, /badge-warn">no candidate/);
  assert.equal(html.includes("adoptionBlock"), false);
  assert.match(html, /lookup tables do not lift/);
  assert.match(html, /lookup-table/);

  assert.match(html, /scope: one-run/);
  assert.match(html, /one input it was given, not every input/);
  assert.match(html, /unmatched input measured/);
  assert.match(html, /<code>\$\.deep<\/code>/);
  assert.match(html, /unused rules/);
  assert.match(html, /unresolved rules/);
  assert.match(html, /lookup/);
  assert.match(html, /1\/2 entries used/);
  assert.match(html, /<code>missing-key<\/code>/);
  assert.match(html, /unverified/);
  assert.match(html, /badge-warn">unverified/);
  assert.match(html, /0 fixture\(s\)/);
  assert.match(html, new RegExp(CAVEAT.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")));
});

test("renderBundleHtml renders redacted trace reports and coverage without rule paths, change paths, unmatched paths or lookup keys", () => {
  const bundle = baseBundle({
    reports: {
      lint: runSlot(lintReport()),
      trace: runSlot(redactedTraceReport()),
      verification: notRun("not requested"),
      optimize: notRun("not requested"),
      lift: notRun("not requested"),
    },
    coverage: {
      trace: {
        status: "run",
        scope: "one-run",
        unmatchedInput: "measured",
        unmatchedPaths: [""],
        unusedRules: [{ step: 0, operation: "shift" }],
        unresolvedRules: [{ step: 0, operation: "shift" }],
        tables: [{ totalEntries: 2, usedEntries: 1 }],
      },
      verification: { status: "notRun" },
    },
  });
  const html = renderBundleHtml(bundle, JSON.stringify(bundle), ASSETS);

  assert.match(html, /rule path omitted/);
  assert.match(html, /path omitted/);
  assert.match(html, /1 input leaf path\(s\) were not claimed by the first step/);
  assert.equal(html.includes("<code>$.b</code>"), false);
  assert.match(html, /<strong>lookup table<\/strong>/);
  assert.match(html, /1\/2 entries used/);
  assert.match(html, /1 lookup entry was not exercised; entry keys are omitted\./);
  assert.equal(html.includes("<code>undefined</code>"), false);
  assert.equal(html.includes("Every lookup entry was exercised"), false);
});

test("renderBundleHtml marks omitted difference paths when payloads are excluded", () => {
  const bundle = baseBundle({
    reports: {
      lint: runSlot(lintReport()),
      trace: notRun("not requested"),
      verification: runSlot({
        schemaVersion: 1,
        gate: "mismatch",
        beforeHash: "before-hash",
        afterHash: "after-hash",
        fixturesHash: "fixtures-hash",
        fixtures: 1,
        results: [{ name: "fixture-001", status: "different", differences: [{ path: "", kind: "removed" }] }],
      }),
      optimize: notRun("not requested"),
      lift: notRun("not requested"),
    },
    coverage: {
      trace: { status: "notRun" },
      verification: { status: "run", gate: "mismatch", fixtures: 1 },
    },
  });
  const html = renderBundleHtml(bundle, JSON.stringify(bundle), ASSETS);

  assert.match(html, /<span class="muted">path omitted<\/span> <span class="badge badge-bad">removed<\/span>/);
  assert.equal(html.includes("<code></code>"), false);
});

test("renderBundleHtml marks omitted candidates when payloads are excluded", () => {
  const bundle = baseBundle({
    reports: {
      lint: notRun("not requested"),
      trace: notRun("not requested"),
      verification: notRun("not requested"),
      optimize: runSlot(optimizeRedactedReport()),
      lift: runSlot(liftRedactedReport()),
    },
  });
  const html = renderBundleHtml(bundle, JSON.stringify(bundle), ASSETS);

  assert.match(html, /badge-warn">candidate omitted \(payloads excluded\)/);
  assert.equal(html.includes('badge-ok">candidate proposed'), false);
  assert.match(html, /badge-ok">liftable/);
  assert.match(html, /badge-warn">candidate table omitted \(payloads excluded\)/);
  assert.equal(html.includes("candidate table proposed"), false);
  assert.equal(html.includes("adoptionBlock"), false);
  assert.match(html, /<span class="muted">location omitted<\/span>/);
  assert.equal(html.includes("<code></code>"), false);
});

test("renderBundleHtml marks omitted diagnostic paths and locations when payloads are excluded", () => {
  const bundle = baseBundle({
    reports: {
      lint: runSlot(lintRedactedReport()),
      trace: notRun("not requested"),
      verification: notRun("not requested"),
      optimize: runSlot(optimizeRedactedReport()),
      lift: runSlot(liftRedactedRejectedReport()),
    },
  });
  const html = renderBundleHtml(bundle, JSON.stringify(bundle), ASSETS);

  assert.equal(html.includes("<code></code>"), false);
  assert.match(html, /duplicate-rule-set<\/code> <span class="muted">path omitted<\/span>/);
  assert.match(html, /Related: path omitted/);
  assert.match(html, /<p class="muted">path omitted, path omitted<\/p>/);
  assert.match(html, /<li><span class="muted">path omitted<\/span> — 308 bytes<\/li>/);
  assert.match(html, /<span class="muted">location omitted<\/span>/);
  assert.match(html, /badge-bad">unsupported-path<\/span> <span class="muted">path omitted<\/span>/);
  assert.equal(html.includes("payloads excluded"), true);
});

test("renderBundleHtml renders a payload-included lift candidate and adoption block", () => {
  const bundle = baseBundle({
    privacy: { sourceNamesIncluded: false, fixtureNamesIncluded: false, payloadIncluded: true },
    reports: {
      lint: notRun("not requested"),
      trace: notRun("not requested"),
      verification: notRun("not requested"),
      optimize: notRun("not requested"),
      lift: runSlot(liftPayloadReport()),
    },
  });
  const html = renderBundleHtml(bundle, JSON.stringify(bundle), ASSETS);

  assert.match(html, /badge-ok">liftable/);
  assert.match(html, /badge-ok">candidate table proposed/);
  assert.match(html, /badge-bad">adoptionBlock/);
  assert.match(html, /placeholder-container-seeding/);
  assert.match(html, /array containers need placeholder seeding/);
  assert.equal(html.includes("payloads excluded"), false);
});

test("renderBundleHtml decides fixture input inclusion by field presence", () => {
  const included = baseBundle({
    privacy: { sourceNamesIncluded: false, fixtureNamesIncluded: false, payloadIncluded: true },
    fixtures: {
      count: 1,
      hash: "fixtures-hash",
      items: [{ id: "fixture-001", input: null }],
    },
  });
  const includedHtml = renderBundleHtml(included, JSON.stringify(included), ASSETS);
  assert.match(includedHtml, /badge-warn">input included/);
  assert.equal(includedHtml.includes("input excluded"), false);

  const excluded = baseBundle();
  const excludedHtml = renderBundleHtml(excluded, JSON.stringify(excluded), ASSETS);
  assert.match(excludedHtml, /badge-neutral">input excluded/);
  assert.equal(excludedHtml.includes("input included"), false);
});

test("renderBundleHtml renders verified gates, included privacy fields and escapes every value", () => {
  const hostileName = '"><script>alert(1)</script>';
  const hostileFixtureName = "&<b>fixture</b>";
  const bundle = baseBundle({
    privacy: { sourceNamesIncluded: true, fixtureNamesIncluded: true, payloadIncluded: true },
    source: { kind: "spec", hash: "source-hash", name: hostileName, payload: [{ operation: "shift", spec: { x: "<tag>" } }] },
    comparison: {
      before: { kind: "spec", hash: "before-hash", name: "before.json", payload: [] },
      after: { kind: "spec", hash: "after-hash", name: "after.json", payload: [] },
    },
    fixtures: {
      count: 1,
      hash: "fixtures-hash",
      items: [{ id: "fixture-001", name: hostileFixtureName, input: { x: "<script>raw</script>" } }],
    },
    reports: {
      lint: runSlot(lintReport()),
      trace: runSlot(traceReport()),
      verification: runSlot(verificationReport({ gate: "verified", fixtures: 2 })),
      optimize: notRun("not requested"),
      lift: notRun("not requested"),
    },
    coverage: {
      trace: {
        status: "run",
        scope: "one-run",
        unmatchedInput: "unmeasured",
      },
      verification: { status: "run", gate: "verified", fixtures: 2 },
    },
  });
  const raw = JSON.stringify(bundle);
  const html = renderBundleHtml(bundle, raw, ASSETS);

  assert.match(html, /badge-ok">verified/);
  assert.match(html, /2 fixture\(s\)/);
  assert.match(html, /source names.*included/);
  assert.match(html, /fixture names.*included/);
  assert.match(html, /payloads.*included/);
  assert.match(html, /payload included/);
  assert.match(html, /input included/);
  assert.match(html, /before\.json/);
  assert.match(html, /after\.json/);
  assert.match(html, /fixture-001/);
  assert.match(html, /unmatched input unmeasured/);

  assert.equal(html.includes("<script>alert(1)</script>"), false);
  assert.equal(html.includes("<b>fixture</b>"), false);
  assert.equal(html.includes("<script>raw</script>"), false);
  assert.match(html, /&lt;script&gt;alert\(1\)&lt;\/script&gt;/);
  assert.match(html, /&amp;&lt;b&gt;fixture&lt;\/b&gt;/);
  assert.match(html, /&lt;script&gt;raw&lt;\/script&gt;/);
});
