"use strict";

const assert = require("node:assert/strict");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const test = require("node:test");

const { CliError } = require("../src/cli");
const {
  buildComparisonArgs,
  buildLintArgs,
  buildTraceArgs,
  detectTransformationKind,
  inspectSource,
  runWorkflow,
  traceCoverage,
} = require("../src/workflow");

const LINT_REPORT = { schemaVersion: 1, findings: [], duplicates: [], largest: [] };
const TRACE_REPORT = {
  schemaVersion: 1,
  input: {},
  output: {},
  steps: [],
  coverage: { unmatchedInput: [], rules: [] },
};
const COMPARISON_REPORT = {
  schemaVersion: 1,
  gate: "verified",
  beforeHash: "before",
  afterHash: "after",
  fixturesHash: "fixtures",
  fixtures: 2,
  results: [],
};

function verificationResults(gate, fixtures) {
  return Array.from({ length: fixtures }, (_, index) => ({
    name: `fixture-${index + 1}`,
    status: gate === "verified" ? "equal" : "different",
  }));
}

function verificationReport({ gate = "verified", fixtures = 2 } = {}) {
  return {
    schemaVersion: 1,
    gate,
    beforeHash: "before",
    afterHash: "after",
    fixturesHash: "fixtures",
    fixtures,
    results: verificationResults(gate, fixtures),
  };
}

function optimizeReport({ gate = "verified", fixtures = 2, candidate = [{ operation: "shift", spec: { a: "b" } }] } = {}) {
  const report = {
    schemaVersion: 1,
    proposal: {
      schemaVersion: 1,
      before: { steps: 2, compactBytes: 80 },
      after: { steps: 1, compactBytes: 40 },
      passes: [],
    },
    verification: verificationReport({ gate, fixtures }),
  };
  if (candidate !== null) {
    report.proposal.candidate = candidate;
  }
  return report;
}

function liftReport({ gate = "verified", fixtures = 2, liftable = true, candidate = { rules: [] }, adoptionBlock = null } = {}) {
  const report = {
    schemaVersion: 1,
    proposal: {
      schemaVersion: 1,
      liftable,
      steps: [],
      metadata: { recoverable: [], unrecoverable: [] },
    },
    verification: verificationReport({ gate, fixtures }),
  };
  if (candidate !== null) {
    report.proposal.candidate = candidate;
  }
  if (adoptionBlock) {
    report.proposal.adoptionBlock = adoptionBlock;
  }
  return report;
}

function setupWorkspace(t) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "golt-workflow-test-"));
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  const cliDirectory = path.join(root, "cli");
  fs.mkdirSync(cliDirectory);
  for (const command of ["goltlint", "golttrace", "goltverify"]) {
    fs.writeFileSync(path.join(cliDirectory, command), "");
    fs.writeFileSync(path.join(cliDirectory, `${command}.exe`), "");
  }
  const write = (name, content) => {
    const file = path.join(root, name);
    fs.writeFileSync(file, content, "utf8");
    return file;
  };
  return {
    root,
    cliDirectory,
    mappingPath: write("mapping.json", JSON.stringify({ rules: [{ from: "a", to: "b" }] })),
    specPath: write("spec.json", JSON.stringify([{ operation: "shift", spec: { a: "b" } }])),
    inputPath: write("input.json", JSON.stringify({ a: 1 })),
    fixturesPath: write("fixtures.json", JSON.stringify([{ name: "one", input: { a: 1 } }])),
    baselinePath: write("baseline.json", JSON.stringify({ rules: [{ from: "a", to: "c" }] })),
    write,
  };
}

function createFakeRunner(handlers = {}) {
  const calls = [];
  const versions = { goltlint: "0.8.0", golttrace: "0.8.0", goltverify: "0.8.0", ...(handlers.versions || {}) };
  const run = async (command, args) => {
    calls.push({ command, args: [...args] });
    if (args.length === 1 && args[0] === "-version") {
      const version = versions[command];
      if (!version) {
        return { command, args: [...args], exitCode: 2, stdout: "", stderr: "not available" };
      }
      return { command, args: [...args], exitCode: 0, stdout: `${command} ${version}\n`, stderr: "" };
    }
    const handler = handlers[command];
    const value = typeof handler === "function" ? handler(args) : handler;
    if (!value) {
      return {
        command,
        args: [...args],
        exitCode: 1,
        stdout: "",
        stderr: JSON.stringify({ error: { code: "unexpected-command", message: `no handler for ${command}` } }),
      };
    }
    return {
      command,
      args: [...args],
      exitCode: value.exitCode === undefined ? 0 : value.exitCode,
      stdout: value.stdout !== undefined ? value.stdout : JSON.stringify(value.report),
      stderr: value.stderr || "",
    };
  };
  return { run, calls };
}

test("detectTransformationKind reads the first JSON token and ignores comments", () => {
  assert.equal(detectTransformationKind("[]"), "spec");
  assert.equal(detectTransformationKind("  \n{ \"rules\": [] }"), "table");
  assert.equal(detectTransformationKind("\uFEFF/* generated */\n{\"rules\": []}"), "table");
  assert.equal(detectTransformationKind("// a comment\n[\n{\"operation\":\"shift\"}\n]"), "spec");
  assert.throws(
    () => detectTransformationKind("123"),
    (err) => err instanceof CliError && err.code === "unrecognized-transformation"
  );
  assert.throws(
    () => detectTransformationKind("/* unterminated"),
    (err) => err instanceof CliError && err.code === "unrecognized-transformation"
  );
});

test("inspectSource reports the kind and refuses missing or unreadable sources", (t) => {
  const workspace = setupWorkspace(t);
  assert.deepEqual(inspectSource(workspace.mappingPath), { path: workspace.mappingPath, kind: "table" });
  assert.deepEqual(inspectSource(workspace.specPath), { path: workspace.specPath, kind: "spec" });
  assert.throws(
    () => inspectSource(path.join(workspace.root, "missing.json")),
    (err) => err instanceof CliError && err.code === "source-not-found"
  );
  assert.throws(
    () => inspectSource(""),
    (err) => err instanceof CliError && err.code === "missing-source"
  );
});

test("inspectSource treats a top-level conversionRules array as a wrapped chainr spec", (t) => {
  const workspace = setupWorkspace(t);
  const wrapperPath = workspace.write(
    "wrapped-rule.json",
    JSON.stringify({ ruleSetId: "demo", conversionRules: [{ operation: "shift", spec: { a: "b" } }] })
  );
  assert.deepEqual(inspectSource(wrapperPath), { path: wrapperPath, kind: "spec", wrapped: true });

  const commentedPath = workspace.write(
    "commented-rule.json",
    `// generated wrapper\n${JSON.stringify({ conversionRules: [{ operation: "shift", spec: { a: "b" } }] })}`
  );
  assert.deepEqual(inspectSource(commentedPath), { path: commentedPath, kind: "spec", wrapped: true });

  const nonArrayPath = workspace.write("non-array-wrapper.json", JSON.stringify({ conversionRules: {} }));
  assert.deepEqual(inspectSource(nonArrayPath), { path: nonArrayPath, kind: "table" });
});

test("argument builders produce CLI flags without -out or shell fragments", (t) => {
  const workspace = setupWorkspace(t);
  assert.deepEqual(buildLintArgs("table", workspace.mappingPath), ["-table", workspace.mappingPath]);
  assert.deepEqual(buildLintArgs("spec", workspace.specPath), ["-spec", workspace.specPath]);
  assert.deepEqual(buildTraceArgs("spec", workspace.specPath, workspace.inputPath), [
    "-spec",
    workspace.specPath,
    "-input",
    workspace.inputPath,
    "-error-format",
    "json",
  ]);
  assert.deepEqual(
    buildComparisonArgs("review", { sourcePath: workspace.mappingPath, baselinePath: workspace.baselinePath, fixturesPath: workspace.fixturesPath }),
    ["-before", workspace.baselinePath, "-after", workspace.mappingPath, "-fixtures", workspace.fixturesPath, "-error-format", "json"]
  );
  assert.deepEqual(buildComparisonArgs("optimize", { sourcePath: workspace.specPath, fixturesPath: null }), [
    "-optimize",
    "-spec",
    workspace.specPath,
    "-error-format",
    "json",
  ]);
  assert.deepEqual(buildComparisonArgs("lift", { sourcePath: workspace.specPath, fixturesPath: workspace.fixturesPath }), [
    "-lift",
    "-spec",
    workspace.specPath,
    "-fixtures",
    workspace.fixturesPath,
    "-error-format",
    "json",
  ]);
  assert.throws(
    () => buildComparisonArgs("bogus", { sourcePath: workspace.mappingPath }),
    (err) => err instanceof CliError && err.code === "invalid-mode"
  );
});

test("runWorkflow review runs lint, trace and baseline verification read-only", async (t) => {
  const workspace = setupWorkspace(t);
  const runner = createFakeRunner({
    goltlint: { report: LINT_REPORT },
    golttrace: { report: TRACE_REPORT },
    goltverify: { report: COMPARISON_REPORT },
  });
  const report = await runWorkflow({
    mode: "review",
    sourcePath: workspace.mappingPath,
    inputPath: workspace.inputPath,
    fixturesPath: workspace.fixturesPath,
    baselinePath: workspace.baselinePath,
    cliDirectory: workspace.cliDirectory,
    runCommand: runner.run,
  });

  assert.equal(report.schemaVersion, 1);
  assert.equal(report.mode, "review");
  assert.deepEqual(report.source, { path: workspace.mappingPath, kind: "table" });
  assert.equal(report.lint.ok, true);
  assert.equal(report.trace.ok, true);
  assert.equal(report.comparison.ok, true);
  assert.equal(report.adoption, null);
  assert.equal(report.tools.goltlint.version, "0.8.0");
  assert.equal(report.tools.golttrace.version, "0.8.0");
  assert.equal(report.tools.goltverify.version, "0.8.0");

  const argSets = runner.calls.filter((call) => !(call.args.length === 1 && call.args[0] === "-version")).map((call) => call.args);
  assert.deepEqual(argSets, [
    ["-table", workspace.mappingPath],
    ["-table", workspace.mappingPath, "-input", workspace.inputPath, "-error-format", "json"],
    ["-before", workspace.baselinePath, "-after", workspace.mappingPath, "-fixtures", workspace.fixturesPath, "-error-format", "json"],
  ]);
  for (const args of argSets) {
    assert.equal(args.includes("-out"), false);
  }
});

test("runWorkflow stages wrapped sources and baselines for the CLI and cleans up", async (t) => {
  const workspace = setupWorkspace(t);
  const sourceRules = [{ operation: "shift", spec: { a: "b" } }];
  const baselineRules = [{ operation: "shift", spec: { a: "c" } }];
  const wrapperSource = workspace.write(
    "wrapped-rule.json",
    JSON.stringify({ ruleSetId: "demo", conversionRules: sourceRules })
  );
  const wrapperBaseline = workspace.write(
    "wrapped-baseline.json",
    JSON.stringify({ ruleSetId: "demo-baseline", conversionRules: baselineRules })
  );
  const observed = [];
  const inspect = (file) => {
    observed.push({ file, text: fs.readFileSync(file, "utf8") });
  };
  const runner = createFakeRunner({
    goltlint: (args) => {
      inspect(args[1]);
      return { report: LINT_REPORT };
    },
    golttrace: (args) => {
      inspect(args[1]);
      return { report: TRACE_REPORT };
    },
    goltverify: (args) => {
      inspect(args[1]);
      inspect(args[3]);
      return { report: COMPARISON_REPORT };
    },
  });

  const report = await runWorkflow({
    mode: "review",
    sourcePath: wrapperSource,
    inputPath: workspace.inputPath,
    fixturesPath: workspace.fixturesPath,
    baselinePath: wrapperBaseline,
    cliDirectory: workspace.cliDirectory,
    runCommand: runner.run,
  });

  assert.deepEqual(report.source, { path: wrapperSource, kind: "spec", wrapped: true });
  assert.equal(report.inputs.baselinePath, wrapperBaseline);
  assert.equal(report.lint.ok, true);
  assert.equal(report.trace.ok, true);
  assert.equal(report.comparison.ok, true);
  assert.ok(observed.length >= 4);
  for (const item of observed) {
    assert.notEqual(path.resolve(item.file), path.resolve(wrapperSource));
    assert.notEqual(path.resolve(item.file), path.resolve(wrapperBaseline));
    assert.equal(fs.existsSync(item.file), false, "the staged spec should be removed after the workflow");
    const parsed = JSON.parse(item.text);
    assert.deepEqual(parsed, parsed.length === 1 && parsed[0].spec.a === "c" ? baselineRules : sourceRules);
  }
  assert.equal(fs.existsSync(wrapperSource), true, "the wrapper source stays in place");
  assert.equal(fs.existsSync(wrapperBaseline), true, "the wrapper baseline stays in place");
});

test("runWorkflow stages discovered fixture inputs for comparison and cleans up", async (t) => {
  const workspace = setupWorkspace(t);
  let observed = null;
  const runner = createFakeRunner({
    goltlint: { report: LINT_REPORT },
    goltverify: (args) => {
      const fixturesPath = args[args.indexOf("-fixtures") + 1];
      observed = { fixturesPath, text: fs.readFileSync(fixturesPath, "utf8") };
      return { report: optimizeReport({ gate: "verified", fixtures: 1 }) };
    },
  });
  const fixturesSource = { kind: "input-file", inputPath: workspace.inputPath };

  const report = await runWorkflow({
    mode: "optimize",
    sourcePath: workspace.specPath,
    fixturesSource,
    cliDirectory: workspace.cliDirectory,
    runCommand: runner.run,
  });

  assert.ok(observed);
  assert.notEqual(path.resolve(observed.fixturesPath), path.resolve(workspace.inputPath), "fixtures are staged from the input document");
  assert.equal(fs.existsSync(observed.fixturesPath), false, "the staged fixture view is removed");
  assert.deepEqual(JSON.parse(observed.text), [{ name: "input", input: { a: 1 } }]);
  assert.deepEqual(report.inputs.fixturesSource, fixturesSource);
  assert.equal(report.inputs.fixturesPath, null);
  assert.equal(report.adoption.allowed, true);
  assert.equal(fs.readFileSync(workspace.inputPath, "utf8"), JSON.stringify({ a: 1 }));
});

test("runWorkflow review without input or baseline only lints", async (t) => {
  const workspace = setupWorkspace(t);
  const runner = createFakeRunner({ goltlint: { report: LINT_REPORT } });
  const report = await runWorkflow({
    mode: "review",
    sourcePath: workspace.specPath,
    cliDirectory: workspace.cliDirectory,
    runCommand: runner.run,
  });
  assert.equal(report.lint.ok, true);
  assert.equal(report.trace, null);
  assert.equal(report.comparison, null);
  assert.deepEqual(Object.keys(report.tools), ["goltlint"]);
});

test("runWorkflow optimize blocks adoption without fixtures and allows it when verified", async (t) => {
  const workspace = setupWorkspace(t);
  const noFixturesRunner = createFakeRunner({
    goltlint: { report: LINT_REPORT },
    goltverify: { report: optimizeReport({ gate: "unverified", fixtures: 0 }) },
  });
  const blocked = await runWorkflow({
    mode: "optimize",
    sourcePath: workspace.specPath,
    cliDirectory: workspace.cliDirectory,
    runCommand: noFixturesRunner.run,
  });
  assert.equal(blocked.comparison.ok, true);
  assert.equal(blocked.adoption.mode, "optimize");
  assert.equal(blocked.adoption.allowed, false);
  assert.deepEqual(blocked.adoption.reasons.map((item) => item.code), ["no-fixtures"]);
  const compareCall = noFixturesRunner.calls.find((call) => call.command === "goltverify" && call.args[0] === "-optimize");
  assert.equal(compareCall.args.includes("-fixtures"), false);

  const verifiedRunner = createFakeRunner({
    goltlint: { report: LINT_REPORT },
    goltverify: { report: optimizeReport() },
  });
  const allowed = await runWorkflow({
    mode: "optimize",
    sourcePath: workspace.specPath,
    fixturesPath: workspace.fixturesPath,
    cliDirectory: workspace.cliDirectory,
    runCommand: verifiedRunner.run,
  });
  assert.equal(allowed.adoption.allowed, true);
  assert.equal(allowed.adoption.gate, "verified");
  assert.equal(allowed.adoption.fixtures, 2);
});

test("runWorkflow lift carries the adoptionBlock into the gate", async (t) => {
  const workspace = setupWorkspace(t);
  const runner = createFakeRunner({
    goltlint: { report: LINT_REPORT },
    goltverify: {
      report: liftReport({ adoptionBlock: { code: "placeholder-container-seeding", reason: "known difference" } }),
    },
  });
  const report = await runWorkflow({
    mode: "lift",
    sourcePath: workspace.specPath,
    fixturesPath: workspace.fixturesPath,
    cliDirectory: workspace.cliDirectory,
    runCommand: runner.run,
  });
  assert.equal(report.adoption.allowed, false);
  assert.deepEqual(report.adoption.reasons.map((item) => item.code), ["adoption-block"]);
  assert.equal(report.adoption.adoptionBlock.code, "placeholder-container-seeding");
});

test("runWorkflow rejects mismatched inputs before starting a CLI", async (t) => {
  const workspace = setupWorkspace(t);
  const runner = createFakeRunner({});

  await assert.rejects(
    () =>
      runWorkflow({
        mode: "optimize",
        sourcePath: workspace.mappingPath,
        cliDirectory: workspace.cliDirectory,
        runCommand: runner.run,
      }),
    (err) => err instanceof CliError && err.code === "not-a-spec"
  );
  await assert.rejects(
    () =>
      runWorkflow({
        mode: "review",
        sourcePath: workspace.mappingPath,
        fixturesPath: workspace.fixturesPath,
        cliDirectory: workspace.cliDirectory,
        runCommand: runner.run,
      }),
    (err) => err instanceof CliError && err.code === "missing-baseline"
  );
  await assert.rejects(
    () =>
      runWorkflow({
        mode: "review",
        sourcePath: workspace.mappingPath,
        inputPath: path.join(workspace.root, "missing-input.json"),
        cliDirectory: workspace.cliDirectory,
        runCommand: runner.run,
      }),
    (err) => err instanceof CliError && err.code === "input-not-found"
  );
  assert.equal(runner.calls.length, 0);
});

test("runWorkflow fails closed on missing tools, unknown versions and version-check failures", async (t) => {
  const workspace = setupWorkspace(t);
  const emptyDirectory = path.join(workspace.root, "empty-cli");
  fs.mkdirSync(emptyDirectory);

  await assert.rejects(
    () =>
      runWorkflow({
        mode: "review",
        sourcePath: workspace.mappingPath,
        cliDirectory: emptyDirectory,
      }),
    (err) => err instanceof CliError && err.code === "cli-not-found" && /v0\.8\.0/.test(err.message)
  );

  const devRunner = createFakeRunner({ versions: { goltlint: "dev" } });
  await assert.rejects(
    () =>
      runWorkflow({
        mode: "review",
        sourcePath: workspace.mappingPath,
        cliDirectory: workspace.cliDirectory,
        runCommand: devRunner.run,
      }),
    (err) => err instanceof CliError && err.code === "cli-version-unknown"
  );

  const oldRunner = createFakeRunner({ versions: { goltlint: "0.7.1" } });
  await assert.rejects(
    () =>
      runWorkflow({
        mode: "review",
        sourcePath: workspace.mappingPath,
        cliDirectory: workspace.cliDirectory,
        runCommand: oldRunner.run,
      }),
    (err) =>
      err instanceof CliError &&
      err.code === "cli-version-too-old" &&
      err.version === "0.7.1" &&
      /required golt v0\.8\.0/.test(err.message)
  );
});

test("runWorkflow records section CLI failures in the report", async (t) => {
  const workspace = setupWorkspace(t);
  const runner = createFakeRunner({
    goltlint: {
      exitCode: 1,
      stdout: "",
      stderr: JSON.stringify({ error: { code: "decode-error", message: "invalid JSON" } }),
    },
    goltverify: {
      exitCode: 1,
      stdout: "",
      stderr: JSON.stringify({ error: { code: "invalid-fixture", message: "bad fixture", fixture: "one" } }),
    },
  });
  const report = await runWorkflow({
    mode: "optimize",
    sourcePath: workspace.specPath,
    fixturesPath: workspace.fixturesPath,
    cliDirectory: workspace.cliDirectory,
    runCommand: runner.run,
  });
  assert.equal(report.lint.ok, false);
  assert.equal(report.lint.error.code, "decode-error");
  assert.equal(report.comparison.ok, false);
  assert.equal(report.comparison.error.code, "invalid-fixture");
  assert.equal(report.adoption.allowed, false);
  assert.equal(report.adoption.reasons[0].code, "comparison-failed");
});

test("traceCoverage separates business rules from generated table rules", () => {
  const coverage = traceCoverage({
    steps: [{ index: 0 }],
    coverage: {
      unmatchedInput: ["$.extra"],
      rules: [
        { step: 0, operation: "shift", rule: "a", matches: 0, writes: 0, unresolved: 0 },
        { step: 0, operation: "shift", rule: "b", matches: 0, origin: { kind: "table-entry" } },
        { step: 0, operation: "shift", rule: "c", matches: 0, origin: { kind: "generated" } },
        { step: 0, operation: "shift", rule: "d", matches: 1, writes: 0, unresolved: 2 },
      ],
      tables: [{ name: "country", totalEntries: 2, usedEntries: 1, uncoveredEntries: ["FR"] }],
    },
  });
  assert.equal(coverage.steps, 1);
  assert.deepEqual(coverage.unmatchedInput, ["$.extra"]);
  assert.deepEqual(coverage.unusedRules.map((rule) => rule.rule), ["a"]);
  assert.deepEqual(coverage.unresolvedRules.map((rule) => rule.rule), ["d"]);
  assert.equal(coverage.tables.length, 1);

  const unmeasured = traceCoverage({ steps: [], coverage: { unmatchedInput: null, rules: [] } });
  assert.equal(unmeasured.unmatchedInput, null);
});
