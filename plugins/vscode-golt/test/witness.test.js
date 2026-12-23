"use strict";

const assert = require("node:assert/strict");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const test = require("node:test");

const { CliError } = require("../src/cli");
const { discoverCompanions } = require("../src/discovery");
const {
  buildWitnessArgs,
  generateWitnessReport,
  suggestWitnessFixturesPath,
  summarizeWitnessReport,
  validateWitnessTarget,
  witnessReportsMatch,
  writeWitnessFixtures,
} = require("../src/witness");

const WITNESS_REPORT_HASH = "a3f5c9d1e7b24806".repeat(4);

const WITNESS_REPORT = {
  schemaVersion: 1,
  reportHash: WITNESS_REPORT_HASH,
  witnesses: [{ step: 0, operation: "shift", rule: "b", input: { b: "x" } }],
  gaps: [{ step: 0, operation: "shift", rule: "arr[]", code: "not-covered", reason: "the candidate did not match" }],
  unmeasured: [
    { step: 1, operation: "default", reason: "no-rule-attribution" },
    { step: 9, operation: "shift", rule: "$.a", reason: "budget-exhausted" },
  ],
};

function setupWorkspace(t) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "golt-witness-test-"));
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  const cliDirectory = path.join(root, "cli");
  fs.mkdirSync(cliDirectory);
  for (const command of ["goltlint", "golttrace", "goltverify"]) {
    fs.writeFileSync(path.join(cliDirectory, command), "");
    fs.writeFileSync(path.join(cliDirectory, `${command}.exe`), "");
  }
  const write = (name, content) => {
    const file = path.join(root, name);
    fs.mkdirSync(path.dirname(file), { recursive: true });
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

function witnessCalls(calls) {
  return calls.filter((call) => !(call.args.length === 1 && call.args[0] === "-version"));
}

test("suggestWitnessFixturesPath names a sibling .witnesses.json file", () => {
  const directory = path.join("workspace", "rules");
  assert.equal(suggestWitnessFixturesPath(path.join(directory, "rules.json")), path.join(directory, "rules.witnesses.json"));
  assert.equal(
    suggestWitnessFixturesPath(path.join(directory, "rules.jsonc")),
    path.join(directory, "rules.witnesses.json")
  );
  assert.equal(
    suggestWitnessFixturesPath(path.join(directory, "rules.spec.json")),
    path.join(directory, "rules.spec.witnesses.json")
  );
  assert.equal(suggestWitnessFixturesPath(path.join(directory, "rules")), path.join(directory, "rules.witnesses.json"));
});

test("summarizeWitnessReport shows counts and reasons for gaps and unmeasured targets", () => {
  const summary = summarizeWitnessReport(WITNESS_REPORT);
  assert.match(summary, /^witnesses: 1/);
  assert.match(summary, /gaps: 1 \(not-covered: 1\)/);
  assert.match(summary, /unmeasured: 2 \(budget-exhausted: 1, no-rule-attribution: 1\)/);
  assert.equal(summarizeWitnessReport({ report: { witnesses: [] } }), "witnesses: 0, gaps: 0, unmeasured: 0");
});

test("witnessReportsMatch compares witnesses, gaps and unmeasured targets", () => {
  assert.equal(witnessReportsMatch(WITNESS_REPORT, WITNESS_REPORT), true);
  assert.equal(
    witnessReportsMatch(WITNESS_REPORT, { ...WITNESS_REPORT, witnesses: [{ ...WITNESS_REPORT.witnesses[0] }, { step: 1, operation: "shift", rule: "c", input: { c: "x" } }] }),
    false
  );
  assert.equal(witnessReportsMatch({ witnesses: [], gaps: [], unmeasured: [] }, { witnesses: [] }), true);
});

test("validateWitnessTarget refuses targets inside a fixtures directory but allows siblings and file fixtures", (t) => {
  const workspace = setupWorkspace(t);
  const fixturesDir = path.join(workspace.root, "fixtures-dir");
  fs.mkdirSync(fixturesDir);
  fs.writeFileSync(path.join(fixturesDir, "one.json"), JSON.stringify({ a: 1 }), "utf8");
  const fixturesSource = { kind: "path", path: fixturesDir };

  assert.throws(
    () => validateWitnessTarget({ targetPath: path.join(fixturesDir, "rules.witnesses.json"), fixturesSource }),
    (err) =>
      err instanceof CliError &&
      err.code === "invalid-path" &&
      /must not be saved inside the fixtures directory/.test(err.message)
  );
  validateWitnessTarget({ targetPath: path.join(workspace.root, "fixtures-dir.witnesses.json"), fixturesSource });
  validateWitnessTarget({ targetPath: path.join(workspace.root, "rules.witnesses.json"), fixturesSource: { kind: "path", path: workspace.fixturesPath } });
  validateWitnessTarget({ targetPath: path.join(fixturesDir, "rules.witnesses.json"), fixturesSource: null });
});

test("buildWitnessArgs produces -witness flags without -out or shell fragments", (t) => {
  const workspace = setupWorkspace(t);
  assert.deepEqual(buildWitnessArgs({ sourcePath: workspace.specPath }), [
    "-spec",
    workspace.specPath,
    "-witness",
    "-error-format",
    "json",
  ]);
  assert.deepEqual(
    buildWitnessArgs({ sourcePath: workspace.specPath, fixturesPath: workspace.fixturesPath }),
    ["-spec", workspace.specPath, "-witness", "-fixtures", workspace.fixturesPath, "-error-format", "json"]
  );
  const target = path.join(workspace.root, "spec.witnesses.json");
  assert.deepEqual(
    buildWitnessArgs({ sourcePath: workspace.specPath, fixturesPath: workspace.fixturesPath, fixturesOut: target }),
    [
      "-spec",
      workspace.specPath,
      "-witness",
      "-fixtures",
      workspace.fixturesPath,
      "-witness-fixtures-out",
      target,
      "-error-format",
      "json",
    ]
  );
  assert.deepEqual(
    buildWitnessArgs({
      sourcePath: workspace.specPath,
      fixturesPath: workspace.fixturesPath,
      fixturesOut: target,
      expectedReportHash: WITNESS_REPORT_HASH,
    }),
    [
      "-spec",
      workspace.specPath,
      "-witness",
      "-fixtures",
      workspace.fixturesPath,
      "-witness-fixtures-out",
      target,
      "-expect-report-hash",
      WITNESS_REPORT_HASH,
      "-error-format",
      "json",
    ]
  );
  for (const args of [buildWitnessArgs({ sourcePath: workspace.specPath })]) {
    assert.equal(args.includes("-out"), false);
  }
});

test("generateWitnessReport runs golttrace -witness read-only and reports witnesses, gaps and unmeasured", async (t) => {
  const workspace = setupWorkspace(t);
  const beforeListing = fs.readdirSync(workspace.root).sort();
  const runner = createFakeRunner({ golttrace: { report: WITNESS_REPORT } });

  const generated = await generateWitnessReport({
    sourcePath: workspace.specPath,
    fixturesPath: workspace.fixturesPath,
    cliDirectory: workspace.cliDirectory,
    runCommand: runner.run,
  });

  assert.equal(generated.report.schemaVersion, 1);
  assert.deepEqual(generated.witnesses, WITNESS_REPORT.witnesses);
  assert.deepEqual(generated.gaps, WITNESS_REPORT.gaps);
  assert.deepEqual(generated.unmeasured, WITNESS_REPORT.unmeasured);
  assert.equal(generated.wrapped, false);
  assert.equal(generated.tool.command, "golttrace");
  assert.equal(generated.tool.version, "0.8.0");

  const runs = witnessCalls(runner.calls);
  assert.equal(runs.length, 1);
  assert.equal(runs[0].command, "golttrace");
  assert.deepEqual(runs[0].args, [
    "-spec",
    workspace.specPath,
    "-witness",
    "-fixtures",
    workspace.fixturesPath,
    "-error-format",
    "json",
  ]);
  assert.equal(runs[0].args.includes("-witness-fixtures-out"), false);
  assert.deepEqual(fs.readdirSync(workspace.root).sort(), beforeListing, "no fixture file is written");
});

test("generateWitnessReport stages wrapped specs and discovered input fixtures and cleans up", async (t) => {
  const workspace = setupWorkspace(t);
  const wrapperSource = workspace.write(
    "wrapped-rule.json",
    JSON.stringify({
      ruleSetId: "demo",
      conversionRules: [{ operation: "shift", spec: { a: "b" } }],
    })
  );
  const observed = [];
  const runner = createFakeRunner({
    golttrace: (args) => {
      const specPath = args[args.indexOf("-spec") + 1];
      const fixturesPath = args[args.indexOf("-fixtures") + 1];
      observed.push({
        specPath,
        fixturesPath,
        specText: fs.readFileSync(specPath, "utf8"),
        fixturesText: fs.readFileSync(fixturesPath, "utf8"),
      });
      return { report: WITNESS_REPORT };
    },
  });

  const generated = await generateWitnessReport({
    sourcePath: wrapperSource,
    fixturesSource: { kind: "input-file", inputPath: workspace.inputPath },
    cliDirectory: workspace.cliDirectory,
    runCommand: runner.run,
  });

  assert.equal(generated.wrapped, true);
  assert.equal(generated.witnesses.length, 1);
  assert.equal(observed.length, 1);
  assert.notEqual(path.resolve(observed[0].specPath), path.resolve(wrapperSource));
  assert.notEqual(path.resolve(observed[0].fixturesPath), path.resolve(workspace.inputPath));
  assert.deepEqual(JSON.parse(observed[0].specText), [{ operation: "shift", spec: { a: "b" } }]);
  assert.deepEqual(JSON.parse(observed[0].fixturesText), [{ name: "input", input: { a: 1 } }]);
  assert.equal(fs.existsSync(observed[0].specPath), false, "the staged spec is removed");
  assert.equal(fs.existsSync(observed[0].fixturesPath), false, "the staged fixtures are removed");
  assert.equal(fs.existsSync(wrapperSource), true);
  assert.equal(fs.readFileSync(wrapperSource, "utf8").includes("ruleSetId"), true);
  assert.equal(fs.readFileSync(workspace.inputPath, "utf8"), JSON.stringify({ a: 1 }));
});

test("generateWitnessReport refuses non-spec sources, missing fixtures and malformed reports before writing", async (t) => {
  const workspace = setupWorkspace(t);
  const runner = createFakeRunner({ golttrace: { report: WITNESS_REPORT } });

  await assert.rejects(
    () =>
      generateWitnessReport({
        sourcePath: workspace.mappingPath,
        cliDirectory: workspace.cliDirectory,
        runCommand: runner.run,
      }),
    (err) => err instanceof CliError && err.code === "not-a-spec"
  );
  await assert.rejects(
    () =>
      generateWitnessReport({
        sourcePath: path.join(workspace.root, "missing.json"),
        cliDirectory: workspace.cliDirectory,
        runCommand: runner.run,
      }),
    (err) => err instanceof CliError && err.code === "source-not-found"
  );
  await assert.rejects(
    () =>
      generateWitnessReport({
        sourcePath: workspace.specPath,
        fixturesPath: path.join(workspace.root, "missing-fixtures.json"),
        cliDirectory: workspace.cliDirectory,
        runCommand: runner.run,
      }),
    (err) => err instanceof CliError && err.code === "input-not-found"
  );
  await assert.rejects(() => generateWitnessReport({ cliDirectory: workspace.cliDirectory, runCommand: runner.run }), (err) => {
    return err instanceof CliError && err.code === "missing-source";
  });
  assert.equal(runner.calls.length, 0, "no CLI is started for an invalid request");

  const malformedRunner = createFakeRunner({
    golttrace: { report: { schemaVersion: 1, witnesses: "nope" } },
  });
  await assert.rejects(
    () =>
      generateWitnessReport({
        sourcePath: workspace.specPath,
        cliDirectory: workspace.cliDirectory,
        runCommand: malformedRunner.run,
      }),
    (err) => err instanceof CliError && err.code === "invalid-report"
  );
  const schemaRunner = createFakeRunner({
    golttrace: { report: { ...WITNESS_REPORT, schemaVersion: 2 } },
  });
  await assert.rejects(
    () =>
      generateWitnessReport({
        sourcePath: workspace.specPath,
        cliDirectory: workspace.cliDirectory,
        runCommand: schemaRunner.run,
      }),
    (err) => err instanceof CliError && err.code === "unsupported-report-schema"
  );
  const missingHashRunner = createFakeRunner({
    golttrace: { report: { ...WITNESS_REPORT, reportHash: undefined } },
  });
  await assert.rejects(
    () =>
      generateWitnessReport({
        sourcePath: workspace.specPath,
        cliDirectory: workspace.cliDirectory,
        runCommand: missingHashRunner.run,
      }),
    (err) => err instanceof CliError && err.code === "invalid-report" && /reportHash/.test(err.message)
  );
});

test("writeWitnessFixtures asks the CLI to create the fixture file exclusively", async (t) => {
  const workspace = setupWorkspace(t);
  const target = path.join(workspace.root, "spec.witnesses.json");
  let requested = null;
  const runner = createFakeRunner({
    golttrace: (args) => {
      requested = args[args.indexOf("-witness-fixtures-out") + 1];
      fs.writeFileSync(requested, JSON.stringify([{ name: "witness-001", input: { b: "x" } }]), "utf8");
      return { report: WITNESS_REPORT };
    },
  });

  const written = await writeWitnessFixtures({
    sourcePath: workspace.specPath,
    fixturesPath: workspace.fixturesPath,
    targetPath: target,
    expectedReportHash: WITNESS_REPORT_HASH,
    cliDirectory: workspace.cliDirectory,
    runCommand: runner.run,
  });

  assert.equal(written.targetPath, path.resolve(target));
  assert.equal(written.witnesses, 1);
  assert.equal(written.gaps, 1);
  assert.equal(written.unmeasured, WITNESS_REPORT.unmeasured.length);
  assert.equal(written.report.unmeasured[1].reason, "budget-exhausted");
  assert.equal(written.wrapped, false);
  assert.equal(requested, path.resolve(target));
  const runs = witnessCalls(runner.calls);
  assert.equal(runs.length, 1);
  assert.deepEqual(runs[0].args, [
    "-spec",
    workspace.specPath,
    "-witness",
    "-fixtures",
    workspace.fixturesPath,
    "-witness-fixtures-out",
    path.resolve(target),
    "-expect-report-hash",
    WITNESS_REPORT_HASH,
    "-error-format",
    "json",
  ]);
  assert.deepEqual(JSON.parse(fs.readFileSync(target, "utf8")), [{ name: "witness-001", input: { b: "x" } }]);
  assert.equal(fs.readFileSync(workspace.specPath, "utf8"), JSON.stringify([{ operation: "shift", spec: { a: "b" } }]));
  assert.equal(fs.readFileSync(workspace.fixturesPath, "utf8"), JSON.stringify([{ name: "one", input: { a: 1 } }]));
});

test("writeWitnessFixtures refuses a target inside the fixtures directory before starting the CLI", async (t) => {
  const workspace = setupWorkspace(t);
  const fixturesDir = path.join(workspace.root, "fixtures-dir");
  fs.mkdirSync(fixturesDir);
  fs.writeFileSync(path.join(fixturesDir, "one.json"), JSON.stringify({ a: 1 }), "utf8");
  const target = path.join(fixturesDir, "rules.witnesses.json");
  const runner = createFakeRunner({ golttrace: { report: WITNESS_REPORT } });

  await assert.rejects(
    () =>
      writeWitnessFixtures({
        sourcePath: workspace.specPath,
        fixturesSource: { kind: "path", path: fixturesDir },
        targetPath: target,
        cliDirectory: workspace.cliDirectory,
        runCommand: runner.run,
      }),
    (err) => err instanceof CliError && err.code === "invalid-path" && /inside the fixtures directory/.test(err.message)
  );
  assert.equal(runner.calls.length, 0);
  assert.equal(fs.existsSync(target), false);
});

test("writeWitnessFixtures preserves CLI refusal codes and requires the written file", async (t) => {
  const workspace = setupWorkspace(t);

  await assert.rejects(
    () => writeWitnessFixtures({ sourcePath: workspace.specPath, cliDirectory: workspace.cliDirectory }),
    (err) => err instanceof CliError && err.code === "invalid-path"
  );

  const noHashTarget = path.join(workspace.root, "no-hash.witnesses.json");
  const noHashRunner = createFakeRunner({ golttrace: { report: WITNESS_REPORT } });
  await assert.rejects(
    () =>
      writeWitnessFixtures({
        sourcePath: workspace.specPath,
        targetPath: noHashTarget,
        cliDirectory: workspace.cliDirectory,
        runCommand: noHashRunner.run,
      }),
    (err) => err instanceof CliError && err.code === "missing-report-hash"
  );
  assert.equal(noHashRunner.calls.length, 0, "no CLI is started without a confirmed report hash");
  assert.equal(fs.existsSync(noHashTarget), false);

  const noWitnessesTarget = path.join(workspace.root, "none.witnesses.json");
  const noWitnessesRunner = createFakeRunner({
    golttrace: {
      exitCode: 1,
      stdout: "",
      stderr: JSON.stringify({ error: { code: "no-witnesses", message: "no witnesses" } }),
    },
  });
  await assert.rejects(
    () =>
      writeWitnessFixtures({
        sourcePath: workspace.specPath,
        targetPath: noWitnessesTarget,
        expectedReportHash: WITNESS_REPORT_HASH,
        cliDirectory: workspace.cliDirectory,
        runCommand: noWitnessesRunner.run,
      }),
    (err) => err instanceof CliError && err.code === "no-witnesses" && err.exitCode === 1
  );
  assert.equal(fs.existsSync(noWitnessesTarget), false);

  const existingTarget = workspace.write("existing.witnesses.json", "keep me\n");
  const existsRunner = createFakeRunner({
    golttrace: {
      exitCode: 2,
      stdout: "",
      stderr: JSON.stringify({ error: { code: "output-exists", message: "target already exists" } }),
    },
  });
  await assert.rejects(
    () =>
      writeWitnessFixtures({
        sourcePath: workspace.specPath,
        targetPath: existingTarget,
        expectedReportHash: WITNESS_REPORT_HASH,
        cliDirectory: workspace.cliDirectory,
        runCommand: existsRunner.run,
      }),
    (err) => err instanceof CliError && err.code === "output-exists" && err.exitCode === 2
  );
  assert.equal(fs.readFileSync(existingTarget, "utf8"), "keep me\n");

  const staleTarget = path.join(workspace.root, "stale.witnesses.json");
  const staleRunner = createFakeRunner({
    golttrace: {
      exitCode: 1,
      report: { ...WITNESS_REPORT, witnesses: [...WITNESS_REPORT.witnesses, { step: 1, operation: "shift", rule: "c", input: { c: "x" } }] },
      stderr: JSON.stringify({ error: { code: "stale-preview", message: "the witness report changed" } }),
    },
  });
  await assert.rejects(
    () =>
      writeWitnessFixtures({
        sourcePath: workspace.specPath,
        targetPath: staleTarget,
        expectedReportHash: WITNESS_REPORT_HASH,
        cliDirectory: workspace.cliDirectory,
        runCommand: staleRunner.run,
      }),
    (err) => err instanceof CliError && err.code === "stale-preview" && err.exitCode === 1
  );
  assert.equal(fs.existsSync(staleTarget), false);

  const missingFileTarget = path.join(workspace.root, "missing.witnesses.json");
  const silentRunner = createFakeRunner({ golttrace: { report: WITNESS_REPORT } });
  await assert.rejects(
    () =>
      writeWitnessFixtures({
        sourcePath: workspace.specPath,
        targetPath: missingFileTarget,
        expectedReportHash: WITNESS_REPORT_HASH,
        cliDirectory: workspace.cliDirectory,
        runCommand: silentRunner.run,
      }),
    (err) => err instanceof CliError && err.code === "witnesses-not-written"
  );
});

test("discoverCompanions does not treat a .witnesses.json file as automatic fixtures", (t) => {
  const workspace = setupWorkspace(t);
  const write = (name, content) => workspace.write(name, content);

  write("only/rules.witnesses.json", JSON.stringify([{ name: "witness-001", input: { b: "x" } }]));
  write("only/rules.json", JSON.stringify([{ operation: "shift", spec: { a: "b" } }]));
  assert.deepEqual(discoverCompanions(path.join(workspace.root, "only", "rules.json")), {
    inputPath: null,
    fixturesSource: null,
    baselinePath: null,
  });

  write("paired/witnessed.json", JSON.stringify([{ operation: "shift", spec: { a: "b" } }]));
  write("paired/witnessed.witnesses.json", JSON.stringify([{ name: "witness-001", input: { b: "x" } }]));
  write("paired/input.json", JSON.stringify({ a: 1 }));
  const withInput = discoverCompanions(path.join(workspace.root, "paired", "witnessed.json"));
  assert.equal(withInput.inputPath, path.join(workspace.root, "paired", "input.json"));
  assert.deepEqual(withInput.fixturesSource, {
    kind: "input-file",
    inputPath: path.join(workspace.root, "paired", "input.json"),
  });
  assert.equal(withInput.baselinePath, null);

  write("explicit/explicit-witnesses.json", JSON.stringify([{ operation: "shift", spec: { a: "b" } }]));
  write("explicit/explicit-witnesses.witnesses.json", JSON.stringify([{ name: "witness-001", input: { b: "x" } }]));
  write("explicit/fixtures.json", JSON.stringify([{ name: "one", input: { a: 1 } }]));
  const withFixtures = discoverCompanions(path.join(workspace.root, "explicit", "explicit-witnesses.json"));
  assert.deepEqual(withFixtures.fixturesSource, {
    kind: "path",
    path: path.join(workspace.root, "explicit", "fixtures.json"),
  });
});
