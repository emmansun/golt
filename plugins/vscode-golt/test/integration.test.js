"use strict";

const assert = require("node:assert/strict");
const { execFileSync, spawnSync } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { after, before, test } = require("node:test");

const { CliError, checkCommand } = require("../src/cli");
const { AdoptionError, adoptCandidate } = require("../src/adoption");
const { discoverCompanions } = require("../src/discovery");
const { runWorkflow } = require("../src/workflow");

const pluginRoot = path.resolve(__dirname, "..");
const repoRoot = path.resolve(pluginRoot, "..", "..");
const goReady = spawnSync("go", ["version"], { stdio: "ignore" }).status === 0;
const executableSuffix = process.platform === "win32" ? ".exe" : "";

const OPTIMIZE_SPEC =
  '[{"operation":"shift","spec":{"a":"b"}},{"operation":"modify-overwrite-beta","spec":{}}]\n';
const SHIFT_SPEC = '[{"operation":"shift","spec":{"a":"b"}}]\n';
const REMOVE_SPEC =
  '[{"operation":"shift","spec":{"a":"b"}},{"operation":"remove","spec":{"a":""}}]\n';
const LEGACY_DISPATCH_SPEC =
  '[{"operation":"shift","spec":{"status":{"Issued":{"#NEW":"action"}}}}]\n';
const TABLE_AB = '{"rules":[{"from":"a","to":"b"}]}\n';
const TABLE_AC = '{"rules":[{"from":"a","to":"c"}]}\n';
const FIXTURE_ONE = JSON.stringify([{ name: "one", input: { a: 1 } }]);
const FIXTURE_STATUS = JSON.stringify([{ name: "issued", input: { status: "Issued" } }]);

let rootDir;
let binDir;
let devDir;

function integration(name, fn) {
  if (!goReady) {
    test(name, { skip: "go toolchain is not on PATH" }, () => {});
    return;
  }
  test(name, fn);
}

before(() => {
  if (!goReady) {
    return;
  }
  rootDir = fs.mkdtempSync(path.join(os.tmpdir(), "golt-plugin-integration-"));
  binDir = path.join(rootDir, "bin");
  devDir = path.join(rootDir, "dev");
  fs.mkdirSync(binDir);
  fs.mkdirSync(devDir);

  const ldflags = "-X github.com/emmansun/golt/internal/buildinfo.Version=v0.7.0";
  execFileSync(
    "go",
    [
      "build",
      "-ldflags",
      ldflags,
      "-o",
      binDir + path.sep,
      "./cmd/goltlint",
      "./cmd/golttrace",
      "./cmd/goltverify",
    ],
    { cwd: repoRoot, stdio: "pipe" }
  );

  // -buildvcs=false keeps the binary unstamped, so it answers -version with
  // dev even in a tagged checkout; the workflow must refuse it.
  execFileSync(
    "go",
    ["build", "-buildvcs=false", "-o", path.join(devDir, `goltverify${executableSuffix}`), "./cmd/goltverify"],
    { cwd: repoRoot, stdio: "pipe" }
  );
  for (const command of ["goltlint", "golttrace"]) {
    const destination = path.join(devDir, `${command}${executableSuffix}`);
    fs.copyFileSync(path.join(binDir, `${command}${executableSuffix}`), destination);
    fs.chmodSync(destination, 0o755);
  }
});

after(() => {
  if (rootDir) {
    fs.rmSync(rootDir, { recursive: true, force: true });
  }
});

function workspace(files) {
  const dir = fs.mkdtempSync(path.join(rootDir, "case-"));
  for (const [name, content] of Object.entries(files)) {
    const full = path.join(dir, name);
    fs.mkdirSync(path.dirname(full), { recursive: true });
    fs.writeFileSync(full, content);
  }
  return dir;
}

function reasonCodes(reasons) {
  return reasons.map((item) => item.code);
}

integration("real CLI satisfies the version contract and refuses unstamped builds", async () => {
  const checked = await checkCommand("goltverify", { cliDirectory: binDir });
  assert.equal(checked.version, "0.7.0");

  await assert.rejects(
    () => checkCommand("goltverify", { cliDirectory: devDir }),
    (err) => err instanceof CliError && err.code === "cli-version-unknown"
  );

  const dir = workspace({
    "spec.json": OPTIMIZE_SPEC,
    "fixtures.json": FIXTURE_ONE,
  });
  await assert.rejects(
    () =>
      runWorkflow({
        mode: "optimize",
        sourcePath: path.join(dir, "spec.json"),
        fixturesPath: path.join(dir, "fixtures.json"),
        cliDirectory: devDir,
      }),
    (err) => err instanceof CliError && err.code === "cli-version-unknown"
  );
});

integration("missing binaries fail closed before any report renders", async () => {
  const dir = workspace({ "table.json": TABLE_AB });
  const empty = path.join(dir, "empty-cli");
  fs.mkdirSync(empty);
  await assert.rejects(
    () => runWorkflow({ mode: "review", sourcePath: path.join(dir, "table.json"), cliDirectory: empty }),
    (err) => err instanceof CliError && err.code === "cli-not-found" && /v0\.7\.0/.test(err.message)
  );
});

integration("review keeps a lint exit 1 report and records a trace error without aborting", async () => {
  const dir = workspace({
    "bad-spec.json": '[{"operation":"bogus","spec":{}}]\n',
    "table.json": TABLE_AB,
    "bad-input.json": "{ not json\n",
  });
  const lintReport = await runWorkflow({
    mode: "review",
    sourcePath: path.join(dir, "bad-spec.json"),
    cliDirectory: binDir,
  });

  assert.equal(lintReport.schemaVersion, 1);
  assert.equal(lintReport.mode, "review");
  assert.equal(lintReport.source.kind, "spec");
  assert.equal(lintReport.tools.goltlint.version, "0.7.0");
  assert.equal(lintReport.lint.ok, true, "goltlint exit 1 still carries a JSON report");
  assert.ok(lintReport.lint.report.findings.some((finding) => finding.severity === "error"));
  assert.equal(lintReport.trace, null);
  assert.equal(lintReport.comparison, null);
  assert.equal(lintReport.adoption, null);

  const traceReport = await runWorkflow({
    mode: "review",
    sourcePath: path.join(dir, "table.json"),
    inputPath: path.join(dir, "bad-input.json"),
    cliDirectory: binDir,
  });
  assert.equal(traceReport.lint.ok, true);
  assert.equal(traceReport.trace.ok, false);
  assert.equal(traceReport.trace.error.code, "decode-error");
  assert.equal(traceReport.comparison, null);
});

integration("review traces a table input and documents the one-run coverage limit", async () => {
  const dir = workspace({
    "table.json": TABLE_AB,
    "input.json": JSON.stringify({ a: 1 }),
  });
  const report = await runWorkflow({
    mode: "review",
    sourcePath: path.join(dir, "table.json"),
    inputPath: path.join(dir, "input.json"),
    cliDirectory: binDir,
  });

  assert.equal(report.source.kind, "table");
  assert.equal(report.lint.ok, true);
  assert.equal(report.trace.ok, true);
  assert.equal(report.trace.report.schemaVersion, 1);
  assert.ok(report.trace.report.steps.length >= 1);
  assert.ok(
    report.trace.coverage.unmatchedInput === null || Array.isArray(report.trace.coverage.unmatchedInput),
    "unmatched input is either not measured or a list of paths"
  );
  assert.ok(Array.isArray(report.trace.coverage.unusedRules));
  assert.ok(Array.isArray(report.trace.coverage.tables));
});

integration("review compares a baseline with the current transformation on real fixtures", async () => {
  const dir = workspace({
    "baseline.json": TABLE_AB,
    "current.json": TABLE_AC,
    "same.json": TABLE_AB,
    "fixtures.json": FIXTURE_ONE,
  });
  const fixturesPath = path.join(dir, "fixtures.json");

  const mismatch = await runWorkflow({
    mode: "review",
    sourcePath: path.join(dir, "current.json"),
    baselinePath: path.join(dir, "baseline.json"),
    fixturesPath,
    cliDirectory: binDir,
  });
  assert.equal(mismatch.comparison.ok, true);
  assert.equal(mismatch.comparison.report.gate, "mismatch");
  assert.equal(mismatch.comparison.report.fixtures, 1);
  assert.equal(mismatch.comparison.report.results[0].status, "different");
  assert.ok(mismatch.comparison.report.results[0].differences.length > 0);
  assert.equal(mismatch.adoption, null, "review mode never offers adoption");

  const verified = await runWorkflow({
    mode: "review",
    sourcePath: path.join(dir, "same.json"),
    baselinePath: path.join(dir, "baseline.json"),
    fixturesPath,
    cliDirectory: binDir,
  });
  assert.equal(verified.comparison.report.gate, "verified");
  assert.equal(verified.comparison.report.results[0].status, "equal");
});

integration("optimize gates adoption on fixtures and writes only through goltverify -out", async () => {
  const dir = workspace({
    "spec.json": OPTIMIZE_SPEC,
    "fixtures.json": FIXTURE_ONE,
  });
  const sourcePath = path.join(dir, "spec.json");
  const fixturesPath = path.join(dir, "fixtures.json");

  const withoutFixtures = await runWorkflow({
    mode: "optimize",
    sourcePath,
    cliDirectory: binDir,
  });
  assert.equal(withoutFixtures.comparison.ok, true);
  assert.equal(withoutFixtures.comparison.report.verification.gate, "unverified");
  assert.equal(withoutFixtures.comparison.report.verification.fixtures, 0);
  assert.ok(withoutFixtures.comparison.report.proposal.candidate);
  assert.equal(withoutFixtures.adoption.allowed, false);
  assert.ok(reasonCodes(withoutFixtures.adoption.reasons).includes("no-fixtures"));

  const verified = await runWorkflow({
    mode: "optimize",
    sourcePath,
    fixturesPath,
    cliDirectory: binDir,
  });
  assert.equal(verified.comparison.report.verification.gate, "verified");
  assert.equal(verified.comparison.report.verification.fixtures, 1);
  assert.equal(verified.adoption.allowed, true);
  assert.deepEqual(verified.adoption.reasons, []);

  const blockedTarget = path.join(dir, "blocked.json");
  await assert.rejects(
    () =>
      adoptCandidate({
        mode: "optimize",
        sourcePath,
        fixturesPath,
        targetPath: blockedTarget,
        report: withoutFixtures.comparison.report,
        cliDirectory: binDir,
      }),
    (err) => err instanceof AdoptionError && err.code === "adoption-blocked"
  );
  assert.equal(fs.existsSync(blockedTarget), false, "a blocked gate must not invoke the CLI writer");

  const targetPath = path.join(dir, "candidate.json");
  const written = await adoptCandidate({
    mode: "optimize",
    sourcePath,
    fixturesPath,
    targetPath,
    report: verified.comparison.report,
    cliDirectory: binDir,
  });
  assert.equal(written.targetPath, targetPath);
  assert.equal(written.gate.fixtures, 1);
  assert.equal(fs.readFileSync(sourcePath, "utf8"), OPTIMIZE_SPEC, "the source spec is never modified");
  const candidateText = fs.readFileSync(targetPath, "utf8");
  assert.equal(candidateText.includes("modify-overwrite-beta"), false);
  assert.equal(candidateText.includes('"operation":"shift"'), true);
  assert.equal(candidateText.endsWith("\n"), true, "goltverify -out writes canonical JSON with a trailing newline");

  await assert.rejects(
    () =>
      adoptCandidate({
        mode: "optimize",
        sourcePath,
        fixturesPath,
        targetPath: sourcePath,
        report: verified.comparison.report,
        cliDirectory: binDir,
      }),
    (err) => err instanceof AdoptionError && err.code === "overwrite-source"
  );
  assert.equal(fs.readFileSync(sourcePath, "utf8"), OPTIMIZE_SPEC);
});

integration("optimize refuses a mapping table before any CLI runs", async () => {
  const dir = workspace({ "table.json": TABLE_AB });
  await assert.rejects(
    () => runWorkflow({ mode: "optimize", sourcePath: path.join(dir, "table.json"), cliDirectory: binDir }),
    (err) => err instanceof CliError && err.code === "not-a-spec"
  );
  await assert.rejects(
    () => runWorkflow({ mode: "lift", sourcePath: path.join(dir, "table.json"), cliDirectory: binDir }),
    (err) => err instanceof CliError && err.code === "not-a-spec"
  );
});

integration("lift writes a verified candidate table through goltverify -out", async () => {
  const dir = workspace({
    "spec.json": SHIFT_SPEC,
    "fixtures.json": FIXTURE_ONE,
  });
  const sourcePath = path.join(dir, "spec.json");
  const fixturesPath = path.join(dir, "fixtures.json");

  const report = await runWorkflow({
    mode: "lift",
    sourcePath,
    fixturesPath,
    cliDirectory: binDir,
  });
  assert.equal(report.comparison.ok, true);
  assert.equal(report.comparison.report.proposal.liftable, true);
  assert.equal(report.comparison.report.proposal.adoptionBlock, undefined);
  assert.equal(report.comparison.report.verification.gate, "verified");
  assert.equal(report.adoption.allowed, true);

  const targetPath = path.join(dir, "table.json");
  await adoptCandidate({
    mode: "lift",
    sourcePath,
    fixturesPath,
    targetPath,
    report: report.comparison.report,
    cliDirectory: binDir,
  });
  assert.equal(fs.readFileSync(sourcePath, "utf8"), SHIFT_SPEC, "the source spec is never modified");
  const tableText = fs.readFileSync(targetPath, "utf8");
  assert.equal(tableText.includes('"rules"'), true);
  assert.equal(tableText.includes('"from":"a"'), true);
  assert.equal(tableText.includes('"to":"b"'), true);
});

integration("lift keeps an adoptionBlock blocked despite a verified fixture gate", async () => {
  const dir = workspace({
    "spec.json": LEGACY_DISPATCH_SPEC,
    "fixtures.json": FIXTURE_STATUS,
  });
  const sourcePath = path.join(dir, "spec.json");
  const fixturesPath = path.join(dir, "fixtures.json");

  const report = await runWorkflow({
    mode: "lift",
    sourcePath,
    fixturesPath,
    cliDirectory: binDir,
  });
  assert.equal(report.comparison.ok, true);
  assert.equal(report.comparison.report.proposal.liftable, true);
  assert.equal(report.comparison.report.proposal.adoptionBlock.code, "placeholder-container-seeding");
  assert.equal(report.comparison.report.verification.gate, "verified");
  assert.equal(report.adoption.allowed, false);
  assert.ok(reasonCodes(report.adoption.reasons).includes("adoption-block"));

  const targetPath = path.join(dir, "table.json");
  await assert.rejects(
    () =>
      adoptCandidate({
        mode: "lift",
        sourcePath,
        fixturesPath,
        targetPath,
        report: report.comparison.report,
        cliDirectory: binDir,
      }),
    (err) => err instanceof AdoptionError && err.code === "adoption-blocked"
  );
  assert.equal(fs.existsSync(targetPath), false, "a blocked candidate must not be written");
  assert.equal(fs.readFileSync(sourcePath, "utf8"), LEGACY_DISPATCH_SPEC);
});

integration("lift reports rejections as not liftable and blocks adoption", async () => {
  const dir = workspace({
    "spec.json": REMOVE_SPEC,
    "fixtures.json": FIXTURE_ONE,
  });
  const report = await runWorkflow({
    mode: "lift",
    sourcePath: path.join(dir, "spec.json"),
    fixturesPath: path.join(dir, "fixtures.json"),
    cliDirectory: binDir,
  });
  assert.equal(report.comparison.ok, true);
  assert.equal(report.comparison.report.proposal.liftable, false);
  assert.equal(report.comparison.report.proposal.candidate, undefined);
  assert.ok(report.comparison.report.proposal.rejections.length > 0);
  assert.equal(report.comparison.report.verification.gate, "unverified");
  assert.equal(report.comparison.report.verification.fixtures, 0);
  assert.equal(report.adoption.allowed, false);
  assert.ok(reasonCodes(report.adoption.reasons).includes("not-liftable"));
});

integration("wrapped chainr specs review, optimize and adopt without changing the wrapper", async () => {
  const wrapperText = JSON.stringify({
    ruleSetId: "wrapped-demo",
    conversionRules: JSON.parse(OPTIMIZE_SPEC),
  });
  const dir = workspace({
    "rule.json": wrapperText,
    "input.json": JSON.stringify({ a: 1 }),
    "fixtures.json": FIXTURE_ONE,
  });
  const sourcePath = path.join(dir, "rule.json");
  const fixturesPath = path.join(dir, "fixtures.json");

  const reviewed = await runWorkflow({
    mode: "review",
    sourcePath,
    inputPath: path.join(dir, "input.json"),
    cliDirectory: binDir,
  });
  assert.deepEqual(reviewed.source, { path: sourcePath, kind: "spec", wrapped: true });
  assert.equal(reviewed.lint.ok, true);
  assert.equal(reviewed.trace.ok, true);

  const optimized = await runWorkflow({
    mode: "optimize",
    sourcePath,
    fixturesPath,
    cliDirectory: binDir,
  });
  assert.deepEqual(optimized.source, { path: sourcePath, kind: "spec", wrapped: true });
  assert.equal(optimized.comparison.ok, true);
  assert.equal(optimized.comparison.report.verification.gate, "verified");
  assert.equal(optimized.adoption.allowed, true);

  const targetPath = path.join(dir, "candidate.json");
  const written = await adoptCandidate({
    mode: "optimize",
    sourcePath,
    fixturesPath,
    targetPath,
    report: optimized.comparison.report,
    cliDirectory: binDir,
  });
  assert.equal(written.targetPath, targetPath);
  assert.equal(fs.readFileSync(sourcePath, "utf8"), wrapperText, "the wrapped source is never modified");
  const candidate = JSON.parse(fs.readFileSync(targetPath, "utf8"));
  assert.equal(Array.isArray(candidate), true, "an optimize candidate remains a chainr spec");
  assert.equal(candidate.some((step) => step.operation === "shift"), true);

  await assert.rejects(
    () =>
      adoptCandidate({
        mode: "optimize",
        sourcePath,
        fixturesPath,
        targetPath: sourcePath,
        report: optimized.comparison.report,
        cliDirectory: binDir,
      }),
    (err) => err instanceof AdoptionError && err.code === "overwrite-source"
  );
  assert.equal(fs.readFileSync(sourcePath, "utf8"), wrapperText);
});

integration("discovered input documents verify optimize candidates and adoption without leftover temp views", async () => {
  const wrapperText = JSON.stringify({
    ruleSetId: "discovered-demo",
    conversionRules: JSON.parse(OPTIMIZE_SPEC),
  });
  const inputText = JSON.stringify({ a: 1 });
  const dir = workspace({
    "rule.json": wrapperText,
    "input.json": inputText,
  });
  const sourcePath = path.join(dir, "rule.json");
  const companions = discoverCompanions(sourcePath);
  assert.equal(companions.inputPath, path.join(dir, "input.json"));
  assert.deepEqual(companions.fixturesSource, {
    kind: "input-file",
    inputPath: path.join(dir, "input.json"),
  });

  const optimized = await runWorkflow({
    mode: "optimize",
    sourcePath,
    fixturesSource: companions.fixturesSource,
    cliDirectory: binDir,
  });
  assert.equal(optimized.comparison.ok, true);
  assert.equal(optimized.comparison.report.verification.gate, "verified");
  assert.equal(optimized.comparison.report.verification.fixtures, 1);
  assert.equal(optimized.adoption.allowed, true);

  const targetPath = path.join(dir, "candidate.json");
  await adoptCandidate({
    mode: "optimize",
    sourcePath,
    fixturesSource: optimized.inputs.fixturesSource,
    targetPath,
    report: optimized.comparison.report,
    cliDirectory: binDir,
  });
  assert.equal(fs.readFileSync(sourcePath, "utf8"), wrapperText, "the source wrapper is never modified");
  assert.equal(fs.readFileSync(path.join(dir, "input.json"), "utf8"), inputText, "the input document is never modified");
  assert.equal(Array.isArray(JSON.parse(fs.readFileSync(targetPath, "utf8"))), true);
});
