"use strict";

const assert = require("node:assert/strict");
const { execFileSync, spawnSync } = require("node:child_process");
const fs = require("node:fs");
const Module = require("node:module");
const os = require("node:os");
const path = require("node:path");
const { after, before, test } = require("node:test");

const { CliError, checkCommand, runCommand } = require("../src/cli");
const { AdoptionError, adoptCandidate, previewCandidate } = require("../src/adoption");
const { loadBundle } = require("../src/bundle");
const { discoverCompanions } = require("../src/discovery");
const { runWorkflow } = require("../src/workflow");
const { generateWitnessReport, suggestWitnessFixturesPath, writeWitnessFixtures } = require("../src/witness");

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
// A default step carries values verbatim; the candidate written by goltverify
// must keep the large integer literal, the 1.0 literal and member order.
const PRECISION_SPEC =
  '[{"operation":"default","spec":{"big":9007199254740993,"ratio":1.0,"small":1}},{"operation":"shift","spec":{"a":"b"}},{"operation":"modify-overwrite-beta","spec":{}}]\n';
const TABLE_AB = '{"rules":[{"from":"a","to":"b"}]}\n';
const TABLE_AC = '{"rules":[{"from":"a","to":"c"}]}\n';
const FIXTURE_ONE = JSON.stringify([{ name: "one", input: { a: 1 } }]);
const FIXTURE_STATUS = JSON.stringify([{ name: "issued", input: { status: "Issued" } }]);
const WITNESS_SPEC = '[{"operation":"shift","spec":{"a":"x","b":"y","arr":{"[]":"out"},"*":"any"}}]\n';
const WITNESS_FIXTURE_A = JSON.stringify([{ name: "a", input: { a: "x" } }]);
const COVERED_WITNESS_SPEC = '[{"operation":"shift","spec":{"a":"x"}}]\n';

let rootDir;
let binDir;
let devDir;
let oldDir;
let releasedDir;
const releasedTag = "v0.7.1";
const hasReleasedTag =
  spawnSync("git", ["-C", repoRoot, "rev-parse", "--verify", "--quiet", `refs/tags/${releasedTag}`], { stdio: "ignore" })
    .status === 0;

function integration(name, fn, skip) {
  if (!goReady) {
    test(name, { skip: "go toolchain is not on PATH" }, () => {});
    return;
  }
  test(name, skip ? { skip } : {}, fn);
}

before(() => {
  if (!goReady) {
    return;
  }
  rootDir = fs.mkdtempSync(path.join(os.tmpdir(), "golt-plugin-integration-"));
  binDir = path.join(rootDir, "bin");
  devDir = path.join(rootDir, "dev");
  oldDir = path.join(rootDir, "old");
  fs.mkdirSync(binDir);
  fs.mkdirSync(devDir);
  fs.mkdirSync(oldDir);

  const ldflags = "-X github.com/emmansun/golt/internal/buildinfo.Version=v0.8.0";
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
      "./cmd/goltreview",
    ],
    { cwd: repoRoot, stdio: "pipe" }
  );

  // An otherwise valid CLI stamped with an older version must be refused by
  // the extension commands before any candidate can be written.
  execFileSync(
    "go",
    [
      "build",
      "-ldflags",
      "-X github.com/emmansun/golt/internal/buildinfo.Version=v0.7.1",
      "-o",
      oldDir + path.sep,
      "./cmd/goltlint",
      "./cmd/golttrace",
      "./cmd/goltverify",
      "./cmd/goltreview",
    ],
    { cwd: repoRoot, stdio: "pipe" }
  );

  // -buildvcs=false keeps the binary unstamped, so it answers -version with
  // dev even in a tagged checkout; the workflow must refuse it.
  for (const command of ["goltverify", "goltreview"]) {
    execFileSync(
      "go",
      ["build", "-buildvcs=false", "-o", path.join(devDir, `${command}${executableSuffix}`), `./cmd/${command}`],
      { cwd: repoRoot, stdio: "pipe" }
    );
  }
  for (const command of ["goltlint", "golttrace"]) {
    const destination = path.join(devDir, `${command}${executableSuffix}`);
    fs.copyFileSync(path.join(binDir, `${command}${executableSuffix}`), destination);
    fs.chmodSync(destination, 0o755);
  }

  if (hasReleasedTag) {
    releasedDir = path.join(rootDir, `released-${releasedTag}`);
    fs.mkdirSync(releasedDir);
    const sourceDir = fs.mkdtempSync(path.join(rootDir, "released-source-"));
    const archivePath = path.join(sourceDir, "source.tar");
    const archived = spawnSync("git", ["-C", repoRoot, "archive", "--format=tar", "-o", archivePath, releasedTag], {
      encoding: "utf8",
    });
    if (archived.status !== 0) {
      throw new Error(`git archive ${releasedTag} failed: ${archived.stderr || archived.stdout}`);
    }
    const extracted = spawnSync("tar", ["-xf", archivePath, "-C", sourceDir], { encoding: "utf8" });
    if (extracted.status !== 0) {
      throw new Error(`extracting ${releasedTag} failed: ${extracted.stderr || extracted.stdout}`);
    }
    execFileSync(
      "go",
      [
        "build",
        "-ldflags",
        `-X github.com/emmansun/golt/internal/buildinfo.Version=${releasedTag}`,
        "-o",
        releasedDir + path.sep,
        "./cmd/goltlint",
        "./cmd/golttrace",
        "./cmd/goltverify",
      ],
      { cwd: sourceDir, stdio: "pipe" }
    );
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
  assert.equal(checked.version, "0.8.0");
  const reviewed = await checkCommand("goltreview", { cliDirectory: binDir });
  assert.equal(reviewed.version, "0.8.0");

  await assert.rejects(
    () => checkCommand("goltverify", { cliDirectory: devDir }),
    (err) => err instanceof CliError && err.code === "cli-version-unknown"
  );
  await assert.rejects(
    () => checkCommand("goltreview", { cliDirectory: devDir }),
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

integration(
  "released v0.7.1 CLI cannot preview candidates and is refused by the v0.8.0 contract",
  async () => {
    const dir = workspace({
      "spec.json": OPTIMIZE_SPEC,
      "fixtures.json": FIXTURE_ONE,
      "output.json": "keep me\n",
    });
    const sourcePath = path.join(dir, "spec.json");
    const fixturesPath = path.join(dir, "fixtures.json");
    const outputPath = path.join(dir, "output.json");
    const binary = path.join(releasedDir, `goltverify${executableSuffix}`);

    const version = execFileSync(binary, ["-version"], { encoding: "utf8" });
    assert.match(version, /0\.7\.1/);

    // The released CLI has no M1 preview flags; show the usage failure the
    // extension must prevent by refusing the version before any candidate run.
    const direct = spawnSync(
      binary,
      [
        "-optimize",
        "-spec",
        sourcePath,
        "-fixtures",
        fixturesPath,
        "-expect-before-hash",
        "before",
        "-expect-after-hash",
        "after",
        "-expect-fixtures-hash",
        "fixtures",
        "-out",
        outputPath,
        "-error-format",
        "json",
      ],
      { encoding: "utf8" }
    );
    assert.equal(direct.status, 2);
    assert.match(direct.stderr, /expect-before-hash/);
    assert.equal(fs.readFileSync(outputPath, "utf8"), "keep me\n");

    await assert.rejects(
      () => checkCommand("goltverify", { cliDirectory: releasedDir }),
      (err) =>
        err instanceof CliError &&
        err.code === "cli-version-too-old" &&
        err.version === "0.7.1" &&
        /required golt v0\.8\.0/.test(err.message)
    );

    const report = await runWorkflow({ mode: "optimize", sourcePath, fixturesPath, cliDirectory: binDir });
    await assert.rejects(
      () =>
        previewCandidate({
          mode: "optimize",
          sourcePath,
          fixturesPath,
          report: report.comparison.report,
          cliDirectory: releasedDir,
        }),
      (err) =>
        err instanceof CliError &&
        err.code === "cli-version-too-old" &&
        /required golt v0\.8\.0/.test(err.message)
    );

    const beforeListing = fs.readdirSync(dir).sort();
    const cli = activateCliExtension({ cliDirectory: releasedDir, saveTarget: path.join(dir, "should-not-exist.json") });
    await cli.handlers.get("golt.optimizeSpec")(fileUri(sourcePath));
    await cli.handlers.get("golt.liftSpec")(fileUri(sourcePath));
    assert.equal(cli.calls.errors.length, 2);
    for (const args of cli.calls.errors) {
      assert.match(args[0], /0\.7\.1 is older than the required golt v0\.8\.0/);
    }
    assert.equal(cli.calls.saveDialogs.length, 0);
    assert.deepEqual(fs.readdirSync(dir).sort(), beforeListing);
    assert.equal(fs.readFileSync(outputPath, "utf8"), "keep me\n");
  },
  hasReleasedTag ? undefined : "git tag v0.7.1 is not available"
);

integration("missing binaries fail closed before any report renders", async () => {
  const dir = workspace({ "table.json": TABLE_AB });
  const empty = path.join(dir, "empty-cli");
  fs.mkdirSync(empty);
  await assert.rejects(
    () => runWorkflow({ mode: "review", sourcePath: path.join(dir, "table.json"), cliDirectory: empty }),
    (err) => err instanceof CliError && err.code === "cli-not-found" && /v0\.8\.0/.test(err.message)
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
  assert.equal(lintReport.tools.goltlint.version, "0.8.0");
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

integration("preview and adopt preserve exact JSON number literals and object member order", async () => {
  const dir = workspace({
    "spec.json": PRECISION_SPEC,
    "fixtures.json": FIXTURE_ONE,
  });
  const sourcePath = path.join(dir, "spec.json");
  const fixturesPath = path.join(dir, "fixtures.json");
  const beforeListing = fs.readdirSync(dir).sort();

  const report = await runWorkflow({
    mode: "optimize",
    sourcePath,
    fixturesPath,
    cliDirectory: binDir,
  });
  assert.equal(report.comparison.ok, true);
  assert.equal(report.comparison.report.verification.gate, "verified");
  assert.equal(report.adoption.allowed, true);

  const preview = await previewCandidate({
    mode: "optimize",
    sourcePath,
    fixturesPath,
    report: report.comparison.report,
    cliDirectory: binDir,
  });
  assert.equal(preview.candidateText.includes('"big":9007199254740993'), true);
  assert.equal(preview.candidateText.includes('"ratio":1.0'), true);
  assert.equal(preview.candidateText.includes('"small":1'), true);
  const bigIndex = preview.candidateText.indexOf('"big"');
  const ratioIndex = preview.candidateText.indexOf('"ratio"');
  const smallIndex = preview.candidateText.indexOf('"small"');
  assert.ok(bigIndex >= 0 && bigIndex < ratioIndex && ratioIndex < smallIndex, "member order must be preserved");
  assert.equal(preview.candidateText.includes("9007199254740992"), false, "the large integer must not be rounded");
  assert.equal(preview.beforePretty.includes('"big": 9007199254740993'), true);
  assert.equal(preview.afterPretty.includes('"big": 9007199254740993'), true);
  assert.equal(preview.afterPretty.includes('"ratio": 1.0'), true);
  assert.equal(preview.changes.some((change) => change.kind === "removed" && change.path === "$[2]"), true);
  assert.deepEqual(fs.readdirSync(dir).sort(), beforeListing, "preview must not write into the workspace");
  assert.equal(fs.readFileSync(sourcePath, "utf8"), PRECISION_SPEC);
  assert.equal(fs.readFileSync(fixturesPath, "utf8"), FIXTURE_ONE);

  const targetPath = path.join(dir, "candidate.json");
  await adoptCandidate({
    mode: "optimize",
    sourcePath,
    fixturesPath,
    targetPath,
    report: report.comparison.report,
    cliDirectory: binDir,
  });
  assert.equal(
    fs.readFileSync(targetPath, "utf8"),
    preview.candidateText,
    "adoption writes exactly the bytes the preview showed"
  );
  assert.equal(fs.readFileSync(sourcePath, "utf8"), PRECISION_SPEC);
  assert.equal(fs.readFileSync(fixturesPath, "utf8"), FIXTURE_ONE);
});

integration("adoptCandidate re-verifies the current spec and fixtures before writing", async () => {
  // Changing the spec after the report makes the preview stale; goltverify must
  // reject it before writing any candidate.
  const changed = workspace({ "spec.json": OPTIMIZE_SPEC, "fixtures.json": FIXTURE_ONE });
  const changedSource = path.join(changed, "spec.json");
  const changedFixtures = path.join(changed, "fixtures.json");
  const changedReport = await runWorkflow({
    mode: "optimize",
    sourcePath: changedSource,
    fixturesPath: changedFixtures,
    cliDirectory: binDir,
  });
  assert.equal(changedReport.adoption.allowed, true);
  await previewCandidate({
    mode: "optimize",
    sourcePath: changedSource,
    fixturesPath: changedFixtures,
    report: changedReport.comparison.report,
    cliDirectory: binDir,
  });
  fs.writeFileSync(changedSource, SHIFT_SPEC);
  const changedTarget = path.join(changed, "candidate.json");
  await assert.rejects(
    () =>
      adoptCandidate({
        mode: "optimize",
        sourcePath: changedSource,
        fixturesPath: changedFixtures,
        targetPath: changedTarget,
        report: changedReport.comparison.report,
        cliDirectory: binDir,
      }),
    (err) => err instanceof CliError && err.code === "stale-preview" && /stale preview/i.test(err.message)
  );
  assert.equal(fs.existsSync(changedTarget), false, "a candidate refused by fresh verification is not written");
  assert.equal(fs.readFileSync(changedSource, "utf8"), SHIFT_SPEC);
  assert.equal(fs.readFileSync(changedFixtures, "utf8"), FIXTURE_ONE);

  // Removing the fixtures after the report must fail before goltverify runs.
  const missing = workspace({ "spec.json": OPTIMIZE_SPEC, "fixtures.json": FIXTURE_ONE });
  const missingSource = path.join(missing, "spec.json");
  const missingFixtures = path.join(missing, "fixtures.json");
  const missingReport = await runWorkflow({
    mode: "optimize",
    sourcePath: missingSource,
    fixturesPath: missingFixtures,
    cliDirectory: binDir,
  });
  fs.rmSync(missingFixtures);
  const missingTarget = path.join(missing, "candidate.json");
  await assert.rejects(
    () =>
      adoptCandidate({
        mode: "optimize",
        sourcePath: missingSource,
        fixturesPath: missingFixtures,
        targetPath: missingTarget,
        report: missingReport.comparison.report,
        cliDirectory: binDir,
      }),
    (err) => err instanceof AdoptionError && err.code === "fixtures-not-found"
  );
  assert.equal(fs.existsSync(missingTarget), false);
  assert.equal(fs.readFileSync(missingSource, "utf8"), OPTIMIZE_SPEC);

  // Breaking the fixtures makes the fresh goltverify gate fail.
  const broken = workspace({ "spec.json": OPTIMIZE_SPEC, "fixtures.json": FIXTURE_ONE });
  const brokenSource = path.join(broken, "spec.json");
  const brokenFixtures = path.join(broken, "fixtures.json");
  const brokenReport = await runWorkflow({
    mode: "optimize",
    sourcePath: brokenSource,
    fixturesPath: brokenFixtures,
    cliDirectory: binDir,
  });
  fs.writeFileSync(brokenFixtures, "{ not json\n");
  const brokenTarget = path.join(broken, "candidate.json");
  await assert.rejects(
    () =>
      adoptCandidate({
        mode: "optimize",
        sourcePath: brokenSource,
        fixturesPath: brokenFixtures,
        targetPath: brokenTarget,
        report: brokenReport.comparison.report,
        cliDirectory: binDir,
      }),
    (err) => err instanceof CliError
  );
  assert.equal(fs.existsSync(brokenTarget), false);
  assert.equal(fs.readFileSync(brokenSource, "utf8"), OPTIMIZE_SPEC);
  assert.equal(fs.readFileSync(brokenFixtures, "utf8"), "{ not json\n");

  // An incomplete report is rejected without invoking goltverify.
  const incomplete = workspace({ "spec.json": OPTIMIZE_SPEC, "fixtures.json": FIXTURE_ONE });
  const incompleteSource = path.join(incomplete, "spec.json");
  const incompleteFixtures = path.join(incomplete, "fixtures.json");
  const incompleteReport = await runWorkflow({
    mode: "optimize",
    sourcePath: incompleteSource,
    fixturesPath: incompleteFixtures,
    cliDirectory: binDir,
  });
  const truncated = {
    ...incompleteReport.comparison.report,
    verification: { ...incompleteReport.comparison.report.verification, results: [] },
  };
  const incompleteTarget = path.join(incomplete, "candidate.json");
  await assert.rejects(
    () =>
      adoptCandidate({
        mode: "optimize",
        sourcePath: incompleteSource,
        fixturesPath: incompleteFixtures,
        targetPath: incompleteTarget,
        report: truncated,
        cliDirectory: binDir,
      }),
    (err) =>
      err instanceof AdoptionError &&
      err.code === "adoption-blocked" &&
      err.reasons.some((item) => item.code === "incomplete-verification")
  );
  assert.equal(fs.existsSync(incompleteTarget), false);
  assert.equal(fs.readFileSync(incompleteSource, "utf8"), OPTIMIZE_SPEC);
  assert.equal(fs.readFileSync(incompleteFixtures, "utf8"), FIXTURE_ONE);
});

integration("adoptCandidate refuses a changed candidate and any fixtures overwrite", async () => {
  const dir = workspace({ "spec.json": OPTIMIZE_SPEC, "fixtures.json": FIXTURE_ONE });
  const sourcePath = path.join(dir, "spec.json");
  const fixturesPath = path.join(dir, "fixtures.json");
  const report = await runWorkflow({ mode: "optimize", sourcePath, fixturesPath, cliDirectory: binDir });
  assert.equal(report.adoption.allowed, true);

  const preview = await previewCandidate({
    mode: "optimize",
    sourcePath,
    fixturesPath,
    report: report.comparison.report,
    cliDirectory: binDir,
  });
  const changedSpec = '[{"operation":"shift","spec":{"a":"c"}},{"operation":"modify-overwrite-beta","spec":{}}]\n';
  fs.writeFileSync(sourcePath, changedSpec);
  const targetPath = path.join(dir, "candidate.json");
  await assert.rejects(
    () =>
      adoptCandidate({
        mode: "optimize",
        sourcePath,
        fixturesPath,
        targetPath,
        expectedCandidateText: preview.candidateText,
        report: report.comparison.report,
        cliDirectory: binDir,
      }),
    (err) => err instanceof CliError && err.code === "stale-preview" && /stale preview/i.test(err.message)
  );
  assert.equal(fs.existsSync(targetPath), false, "a candidate different from the preview is not written");
  assert.equal(fs.readFileSync(sourcePath, "utf8"), changedSpec);
  assert.equal(fs.readFileSync(fixturesPath, "utf8"), FIXTURE_ONE);

  const freshDir = workspace({ "spec.json": OPTIMIZE_SPEC, "fixtures.json": FIXTURE_ONE });
  const freshSource = path.join(freshDir, "spec.json");
  const freshFixtures = path.join(freshDir, "fixtures.json");
  const freshReport = await runWorkflow({
    mode: "optimize",
    sourcePath: freshSource,
    fixturesPath: freshFixtures,
    cliDirectory: binDir,
  });
  await assert.rejects(
    () =>
      adoptCandidate({
        mode: "optimize",
        sourcePath: freshSource,
        fixturesPath: freshFixtures,
        targetPath: freshFixtures,
        report: freshReport.comparison.report,
        cliDirectory: binDir,
      }),
    (err) => err instanceof AdoptionError && err.code === "overwrite-fixtures"
  );
  assert.equal(fs.readFileSync(freshFixtures, "utf8"), FIXTURE_ONE, "fixtures are never overwritten by a candidate");
  assert.equal(fs.readFileSync(freshSource, "utf8"), OPTIMIZE_SPEC);
});

integration("adoptCandidate rejects a stale preview before writing and a readback mismatch after writing", async () => {
  const dir = workspace({ "spec.json": OPTIMIZE_SPEC, "fixtures.json": FIXTURE_ONE });
  const sourcePath = path.join(dir, "spec.json");
  const fixturesPath = path.join(dir, "fixtures.json");
  const targetPath = path.join(dir, "candidate.json");
  const report = await runWorkflow({ mode: "optimize", sourcePath, fixturesPath, cliDirectory: binDir });
  const preview = await previewCandidate({
    mode: "optimize",
    sourcePath,
    fixturesPath,
    report: report.comparison.report,
    cliDirectory: binDir,
  });
  const changedSpec = '[{"operation":"shift","spec":{"a":"c"}},{"operation":"modify-overwrite-beta","spec":{}}]\n';
  let candidateRuns = 0;
  const racingRun = async (command, args, options) => {
    if (args.includes("-optimize")) {
      candidateRuns += 1;
      if (candidateRuns === 2) {
        // Simulate an external process changing the spec after the pre-write
        // verification was requested but before the CLI checks the hashes.
        fs.writeFileSync(sourcePath, changedSpec);
      }
    }
    return runCommand(command, args, options);
  };
  await assert.rejects(
    () =>
      adoptCandidate({
        mode: "optimize",
        sourcePath,
        fixturesPath,
        targetPath,
        expectedCandidateText: preview.candidateText,
        report: report.comparison.report,
        cliDirectory: binDir,
        runCommand: racingRun,
      }),
    (err) => err instanceof CliError && err.code === "stale-preview" && /stale preview/i.test(err.message)
  );
  assert.equal(candidateRuns, 2);
  assert.equal(fs.existsSync(targetPath), false, "a stale preview writes no candidate");
  assert.equal(fs.readFileSync(sourcePath, "utf8"), changedSpec);
  assert.equal(fs.readFileSync(fixturesPath, "utf8"), FIXTURE_ONE);

  // If the file at the target differs from the previewed bytes after goltverify
  // writes it, adoption reports the mismatch and leaves the file for inspection.
  const raceDir = workspace({ "spec.json": OPTIMIZE_SPEC, "fixtures.json": FIXTURE_ONE });
  const raceSource = path.join(raceDir, "spec.json");
  const raceFixtures = path.join(raceDir, "fixtures.json");
  const raceTarget = path.join(raceDir, "candidate.json");
  const raceReport = await runWorkflow({ mode: "optimize", sourcePath: raceSource, fixturesPath: raceFixtures, cliDirectory: binDir });
  const racePreview = await previewCandidate({
    mode: "optimize",
    sourcePath: raceSource,
    fixturesPath: raceFixtures,
    report: raceReport.comparison.report,
    cliDirectory: binDir,
  });
  let raceRuns = 0;
  const tamperingRun = async (command, args, options) => {
    const result = await runCommand(command, args, options);
    if (args.includes("-optimize")) {
      raceRuns += 1;
      if (raceRuns === 2) {
        fs.writeFileSync(args[args.indexOf("-out") + 1], "tampered after write\n");
      }
    }
    return result;
  };
  await assert.rejects(
    () =>
      adoptCandidate({
        mode: "optimize",
        sourcePath: raceSource,
        fixturesPath: raceFixtures,
        targetPath: raceTarget,
        expectedCandidateText: racePreview.candidateText,
        report: raceReport.comparison.report,
        cliDirectory: binDir,
        runCommand: tamperingRun,
      }),
    (err) =>
      err instanceof AdoptionError &&
      err.code === "candidate-changed" &&
      /does not match the preview/i.test(err.message) &&
      /left at/i.test(err.message) &&
      /preview the candidate again/i.test(err.message)
  );
  assert.equal(raceRuns, 2);
  assert.equal(fs.existsSync(raceTarget), true, "the mismatched written file is reported rather than silently accepted");
  assert.equal(fs.readFileSync(raceTarget, "utf8"), "tampered after write\n");
  assert.equal(fs.readFileSync(raceSource, "utf8"), OPTIMIZE_SPEC);
  assert.equal(fs.readFileSync(raceFixtures, "utf8"), FIXTURE_ONE);
});

integration("lift preview refuses an adoptionBlock despite a verified fixture gate", async () => {
  const dir = workspace({ "spec.json": LEGACY_DISPATCH_SPEC, "fixtures.json": FIXTURE_STATUS });
  const sourcePath = path.join(dir, "spec.json");
  const fixturesPath = path.join(dir, "fixtures.json");
  const beforeListing = fs.readdirSync(dir).sort();
  const report = await runWorkflow({ mode: "lift", sourcePath, fixturesPath, cliDirectory: binDir });
  assert.equal(report.comparison.report.verification.gate, "verified");
  assert.equal(report.adoption.allowed, false);

  await assert.rejects(
    () =>
      previewCandidate({
        mode: "lift",
        sourcePath,
        fixturesPath,
        report: report.comparison.report,
        cliDirectory: binDir,
      }),
    (err) =>
      err instanceof AdoptionError &&
      err.code === "adoption-blocked" &&
      err.reasons.some((item) => item.code === "adoption-block")
  );
  assert.deepEqual(fs.readdirSync(dir).sort(), beforeListing);
  assert.equal(fs.readFileSync(sourcePath, "utf8"), LEGACY_DISPATCH_SPEC);
  assert.equal(fs.readFileSync(fixturesPath, "utf8"), FIXTURE_STATUS);
});

function fileUri(fsPath) {
  return { scheme: "file", fsPath, toString: () => `file:///${fsPath.replace(/\\/g, "/")}` };
}

function CliPosition(line, character) {
  this.line = line;
  this.character = character;
}

function CliRange(start, end, endLine, endCharacter) {
  if (typeof start === "number") {
    this.start = new CliPosition(start, end);
    this.end = new CliPosition(endLine, endCharacter);
  } else {
    this.start = start;
    this.end = end;
  }
}

function CliLocation(uri, range) {
  this.uri = uri;
  this.range = range;
}

function CliDiagnostic(range, message, severity) {
  this.range = range;
  this.message = message;
  this.severity = severity;
  this.source = undefined;
  this.code = undefined;
  this.relatedInformation = undefined;
}

function CliDiagnosticRelatedInformation(location, message) {
  this.location = location;
  this.message = message;
}

function cliVscode({ cliDirectory, saveTarget, warningAnswer = "Write Candidate" } = {}) {
  const calls = { errors: [], info: [], saveDialogs: [], warnings: [], opened: [], diagnosticSets: [] };
  const handlers = new Map();
  const listeners = new Map();
  const diagnosticEntries = new Map();
  const diagnosticCollection = {
    entries: diagnosticEntries,
    set(uri, diagnostics) {
      diagnosticEntries.set(uri.fsPath, diagnostics);
      calls.diagnosticSets.push({ uri, diagnostics });
    },
    delete(uri) {
      diagnosticEntries.delete(uri.fsPath);
    },
    clear() {
      diagnosticEntries.clear();
    },
    dispose() {},
    has(uri) {
      return diagnosticEntries.has(uri.fsPath);
    },
    forEach() {},
  };
  const webview = {
    cspSource: "vscode-webview://test",
    html: "",
    onDidReceiveMessage(handler) {
      this.messageHandler = handler;
      return { dispose() {} };
    },
    asWebviewUri(uri) {
      return uri;
    },
    postMessage() {},
  };
  const panel = {
    title: "",
    webview,
    viewColumn: 1,
    onDidDispose() {
      return { dispose() {} };
    },
    reveal() {},
  };
  const vscode = {
    workspace: {
      textDocuments: [],
      getConfiguration() {
        return { get(key, fallback) { return key === "cliDirectory" ? (cliDirectory || "") : fallback; } };
      },
      async openTextDocument(uri) {
        return { uri };
      },
      onDidChangeTextDocument(listener) {
        listeners.set("changeTextDocument", listener);
        return { dispose() {} };
      },
      onDidCloseTextDocument(listener) {
        listeners.set("closeTextDocument", listener);
        return { dispose() {} };
      },
      onDidChangeWorkspaceFolders(listener) {
        listeners.set("changeWorkspaceFolders", listener);
        return { dispose() {} };
      },
    },
    languages: {
      createDiagnosticCollection() {
        return diagnosticCollection;
      },
    },
    window: {
      async showOpenDialog() {
        return undefined;
      },
      async showQuickPick() {
        return undefined;
      },
      async showSaveDialog(options) {
        calls.saveDialogs.push(options);
        return saveTarget ? fileUri(saveTarget) : undefined;
      },
      async showWarningMessage(...args) {
        calls.warnings.push(args);
        return typeof warningAnswer === "function" ? warningAnswer(...args) : warningAnswer;
      },
      async showErrorMessage(...args) {
        calls.errors.push(args);
        return undefined;
      },
      async showInformationMessage(...args) {
        calls.info.push(args);
      },
      async withProgress(_options, task) {
        return task();
      },
      createWebviewPanel() {
        return panel;
      },
      async showTextDocument(document) {
        calls.opened.push(document.uri.fsPath);
      },
    },
    commands: {
      registerCommand(name, handler) {
        handlers.set(name, handler);
        return { dispose() {} };
      },
      async executeCommand() {},
    },
    Uri: {
      file: fileUri,
      joinPath(base, ...segments) {
        return fileUri(path.join(base.fsPath, ...segments));
      },
    },
    ViewColumn: { One: 1, Two: 2, Beside: -2 },
    ProgressLocation: { Notification: 15 },
    Position: CliPosition,
    Range: CliRange,
    Location: CliLocation,
    Diagnostic: CliDiagnostic,
    DiagnosticRelatedInformation: CliDiagnosticRelatedInformation,
    DiagnosticSeverity: { Error: 0, Warning: 1, Information: 2, Hint: 3 },
  };
  return { vscode, calls, handlers, panel, listeners, diagnosticCollection };
}

function activateCliExtension(options = {}) {
  const fake = cliVscode(options);
  const extensionPath = require.resolve("../src/extension");
  const originalLoad = Module._load;
  Module._load = function (request, parent, isMain) {
    if (request === "vscode") {
      return fake.vscode;
    }
    return originalLoad.apply(this, arguments);
  };
  delete require.cache[extensionPath];
  let extension;
  try {
    extension = require("../src/extension");
  } finally {
    Module._load = originalLoad;
  }
  extension.activate({
    subscriptions: [],
    extensionUri: fake.vscode.Uri.file(path.join(pluginRoot, "extension")),
  });
  return fake;
}

integration("extension commands run Review, Optimize and Lift against the real CLI and preview before adopting", async () => {
  const dir = workspace({
    "table.json": TABLE_AB,
    "input.json": JSON.stringify({ a: 1 }),
    "rules.json": OPTIMIZE_SPEC,
    "lift.json": SHIFT_SPEC,
    "fixtures.json": FIXTURE_ONE,
  });
  const target = path.join(dir, "optimized.json");
  const cli = activateCliExtension({ cliDirectory: binDir, saveTarget: target });

  await cli.handlers.get("golt.reviewTransformation")(fileUri(path.join(dir, "table.json")));
  assert.equal(cli.calls.errors.length, 0);
  assert.equal(cli.panel.title, "golt: review - table.json");
  assert.match(cli.panel.webview.html, /<h1>golt review<\/h1>/);
  assert.match(cli.panel.webview.html, /id="lint"/);
  assert.match(cli.panel.webview.html, /id="trace"/);

  await cli.handlers.get("golt.optimizeSpec")(fileUri(path.join(dir, "rules.json")));
  assert.equal(cli.calls.errors.length, 0);
  assert.equal(cli.panel.title, "golt: optimize - rules.json");
  assert.match(cli.panel.webview.html, /<h1>golt optimize<\/h1>/);
  assert.match(cli.panel.webview.html, /Optimization proposal/);
  assert.match(cli.panel.webview.html, /Adoption allowed/);
  assert.match(cli.panel.webview.html, /id="adopt-button"/);

  const listingBeforePreview = fs.readdirSync(dir).sort();
  await cli.panel.webview.messageHandler({ type: "adopt" });
  assert.equal(cli.calls.errors.length, 0);
  assert.match(cli.panel.webview.html, /<h2>Candidate preview<\/h2>/);
  assert.match(cli.panel.webview.html, /confirm-adopt-button/);
  assert.equal(fs.existsSync(target), false, "preview writes no candidate file");
  assert.equal(cli.calls.saveDialogs.length, 0);
  assert.deepEqual(fs.readdirSync(dir).sort(), listingBeforePreview);

  await cli.panel.webview.messageHandler({ type: "cancel-preview" });
  assert.match(cli.panel.webview.html, /id="adopt-button"/);
  assert.equal(fs.existsSync(target), false);

  await cli.panel.webview.messageHandler({ type: "adopt" });
  await cli.panel.webview.messageHandler({ type: "confirm-adopt" });
  assert.equal(cli.calls.errors.length, 0);
  assert.equal(cli.calls.saveDialogs.length, 1);
  assert.equal(cli.calls.saveDialogs[0].title, "Save the verified optimize candidate as a new file");
  assert.match(cli.calls.info[cli.calls.info.length - 1][0], /candidate written to/);
  assert.equal(fs.existsSync(target), true);
  const optimizedText = fs.readFileSync(target, "utf8");
  assert.equal(optimizedText.includes("modify-overwrite-beta"), false);
  assert.equal(optimizedText.includes('"operation":"shift"'), true);
  assert.equal(fs.readFileSync(path.join(dir, "rules.json"), "utf8"), OPTIMIZE_SPEC);

  await cli.handlers.get("golt.liftSpec")(fileUri(path.join(dir, "lift.json")));
  assert.equal(cli.calls.errors.length, 0);
  assert.equal(cli.panel.title, "golt: lift - lift.json");
  assert.match(cli.panel.webview.html, /<h1>golt lift<\/h1>/);
  assert.match(cli.panel.webview.html, /Lift proposal/);
  assert.match(cli.panel.webview.html, /liftable/);
  assert.match(cli.panel.webview.html, /Adoption allowed/);

  await cli.panel.webview.messageHandler({ type: "adopt" });
  assert.equal(cli.calls.errors.length, 0);
  assert.match(cli.panel.webview.html, /<h2>Candidate preview<\/h2>/);
  assert.match(cli.panel.webview.html, /rules/);
  assert.equal(fs.existsSync(path.join(dir, "lift.lifted.json")), false);
  await cli.panel.webview.messageHandler({ type: "cancel-preview" });
  assert.match(cli.panel.webview.html, /id="adopt-button"/);
});

integration("extension publishes real goltlint findings as Problems diagnostics for JSONC and wrapped sources", async () => {
  const specText = "// leading comment\r\n[{\"operation\":\"bogus\",\"spec\":{}}]\r\n";
  const wrapperText =
    "{\n" +
    "  // wrapper comment\n" +
    '  "ruleSetId": "bad",\n' +
    '  "conversionRules": [\n' +
    '    { "operation": "bogus", "spec": {} }\n' +
    "  ]\n" +
    "}\n";
  const dir = workspace({
    "spec.json": specText,
    "wrapped.json": wrapperText,
  });
  const specPath = path.join(dir, "spec.json");
  const wrappedPath = path.join(dir, "wrapped.json");
  const cli = activateCliExtension({ cliDirectory: binDir });

  await cli.handlers.get("golt.reviewTransformation")(fileUri(specPath));
  assert.equal(cli.calls.errors.length, 0);
  const specDiagnostics = cli.diagnosticCollection.entries.get(path.resolve(specPath));
  assert.ok(specDiagnostics && specDiagnostics.length >= 1, "real goltlint findings become diagnostics");
  for (const diagnostic of specDiagnostics) {
    assert.equal(diagnostic.source, "golt");
    assert.ok(diagnostic.code, "each diagnostic carries its lint code");
    assert.equal(diagnostic.range.start.line, 1, "JSONC comments do not shift the mapped line");
    assert.equal(diagnostic.range.end.line, 1);
  }
  assert.ok(specDiagnostics.some((diagnostic) => diagnostic.severity === 0), "lint errors use Error severity");
  assert.equal(fs.readFileSync(specPath, "utf8"), specText, "publishing diagnostics never edits the source");

  await cli.handlers.get("golt.reviewTransformation")(fileUri(wrappedPath));
  assert.equal(cli.calls.errors.length, 0);
  const wrappedDiagnostics = cli.diagnosticCollection.entries.get(path.resolve(wrappedPath));
  assert.ok(wrappedDiagnostics && wrappedDiagnostics.length >= 1, "wrapped conversionRules findings map into the wrapper");
  for (const diagnostic of wrappedDiagnostics) {
    assert.equal(diagnostic.source, "golt");
    assert.equal(diagnostic.range.start.line, 4, "wrapped findings point at the rule inside conversionRules");
    assert.equal(diagnostic.range.end.line, 4);
  }
  assert.equal(fs.readFileSync(wrappedPath, "utf8"), wrapperText, "the wrapper is never edited");

  cli.listeners.get("changeTextDocument")({ document: { uri: fileUri(specPath) } });
  assert.equal(cli.diagnosticCollection.entries.has(path.resolve(specPath)), false, "editing clears that document's diagnostics");
  assert.equal(cli.diagnosticCollection.entries.has(path.resolve(wrappedPath)), true, "other open reports keep their diagnostics");
});

integration("extension confirm refreshes a stale preview and requires fresh confirmation", async () => {
  const dir = workspace({
    "rules.json": OPTIMIZE_SPEC,
    "fixtures.json": FIXTURE_ONE,
  });
  const sourcePath = path.join(dir, "rules.json");
  const target = path.join(dir, "optimized.json");
  const cli = activateCliExtension({ cliDirectory: binDir, saveTarget: target });

  await cli.handlers.get("golt.optimizeSpec")(fileUri(sourcePath));
  assert.equal(cli.calls.errors.length, 0);
  await cli.panel.webview.messageHandler({ type: "adopt" });
  assert.equal(cli.calls.errors.length, 0);
  assert.match(cli.panel.webview.html, /<h2>Candidate preview<\/h2>/);

  const changedSpec = '[{"operation":"shift","spec":{"a":"c"}},{"operation":"modify-overwrite-beta","spec":{}}]\n';
  fs.writeFileSync(sourcePath, changedSpec);
  await cli.panel.webview.messageHandler({ type: "confirm-adopt" });

  assert.equal(cli.calls.errors.length, 0);
  assert.match(cli.calls.info[cli.calls.info.length - 1][0], /refreshed/);
  assert.match(cli.calls.info[cli.calls.info.length - 1][0], /confirm again/);
  assert.equal(fs.existsSync(target), false, "a stale preview is never written");
  assert.equal(fs.readFileSync(sourcePath, "utf8"), changedSpec);
  assert.equal(fs.readFileSync(path.join(dir, "fixtures.json"), "utf8"), FIXTURE_ONE);
  assert.match(cli.panel.webview.html, /<h2>Candidate preview<\/h2>/, "the refreshed preview is shown");
  assert.match(cli.panel.webview.html, /confirm-adopt-button/);
});

integration("extension commands refuse a missing or outdated CLI without creating candidates", async () => {
  const dir = workspace({
    "table.json": TABLE_AB,
    "input.json": JSON.stringify({ a: 1 }),
    "spec.json": OPTIMIZE_SPEC,
    "lift.json": SHIFT_SPEC,
    "fixtures.json": FIXTURE_ONE,
  });
  const beforeListing = fs.readdirSync(dir).sort();
  const emptyDir = path.join(rootDir, "empty-cli");
  fs.mkdirSync(emptyDir, { recursive: true });

  for (const [label, cliDirectory, pattern] of [
    ["missing", emptyDir, /golt: Could not find goltlint.*golt v0\.8\.0/],
    ["old", oldDir, /golt: goltlint 0\.7\.1 is older than the required golt v0\.8\.0/],
  ]) {
    const cli = activateCliExtension({ cliDirectory, saveTarget: path.join(dir, "should-not-exist.json") });
    await cli.handlers.get("golt.reviewTransformation")(fileUri(path.join(dir, "table.json")));
    await cli.handlers.get("golt.optimizeSpec")(fileUri(path.join(dir, "spec.json")));
    await cli.handlers.get("golt.liftSpec")(fileUri(path.join(dir, "lift.json")));

    assert.equal(cli.calls.errors.length, 3, `${label} CLI must fail all three commands`);
    for (const args of cli.calls.errors) {
      assert.match(args[0], pattern, `${label} CLI error must be explicit`);
    }
    assert.equal(cli.calls.saveDialogs.length, 0, `${label} CLI must not ask for a candidate path`);
    assert.equal(cli.calls.warnings.length, 0, `${label} CLI must not ask to write a candidate`);
    assert.deepEqual(fs.readdirSync(dir).sort(), beforeListing, `${label} CLI must not create candidate files`);
  }
});

integration("preview and adoption accept formatting-only edits and refuse stale previews without changing an existing output", async () => {
  const dir = workspace({
    "spec.json": OPTIMIZE_SPEC,
    "fixtures.json": FIXTURE_ONE,
    "output.json": "previous candidate\n",
  });
  const sourcePath = path.join(dir, "spec.json");
  const fixturesPath = path.join(dir, "fixtures.json");
  const outputPath = path.join(dir, "output.json");
  const report = await runWorkflow({ mode: "optimize", sourcePath, fixturesPath, cliDirectory: binDir });
  assert.equal(report.adoption.allowed, true);

  const formattedSpec =
    "/* leading comment */\r\n[\r\n  {\r\n    \"operation\": \"shift\",\r\n    \"spec\": { \"a\": \"b\" }\r\n  },\r\n  {\r\n    \"operation\": \"modify-overwrite-beta\", // redundant step\r\n    \"spec\": {}\r\n  }\r\n]\r\n";
  fs.writeFileSync(sourcePath, formattedSpec);
  const preview = await previewCandidate({
    mode: "optimize",
    sourcePath,
    fixturesPath,
    report: report.comparison.report,
    cliDirectory: binDir,
  });
  assert.equal(preview.wrapped, false);
  assert.equal(preview.lineDiffFallback, false);
  assert.equal(preview.lineDiffCellLimit, 4000000);
  assert.ok(preview.lineDiff.length > 0);
  const beforeListing = fs.readdirSync(dir).sort();
  await adoptCandidate({
    mode: "optimize",
    sourcePath,
    fixturesPath,
    targetPath: outputPath,
    expectedCandidateText: preview.candidateText,
    report: report.comparison.report,
    cliDirectory: binDir,
  });
  assert.equal(
    fs.readFileSync(outputPath, "utf8"),
    preview.candidateText,
    "an existing independent output is replaced only after the hashes pass"
  );
  assert.equal(fs.readFileSync(sourcePath, "utf8"), formattedSpec);
  assert.equal(fs.readFileSync(fixturesPath, "utf8"), FIXTURE_ONE);
  assert.deepEqual(fs.readdirSync(dir).sort(), beforeListing);

  const staleOutput = "keep me\n";
  fs.writeFileSync(outputPath, staleOutput);
  const changedSpec = '[{"operation":"shift","spec":{"a":"c"}},{"operation":"modify-overwrite-beta","spec":{}}]\n';
  fs.writeFileSync(sourcePath, changedSpec);
  await assert.rejects(
    () =>
      previewCandidate({
        mode: "optimize",
        sourcePath,
        fixturesPath,
        report: report.comparison.report,
        cliDirectory: binDir,
      }),
    (err) => err instanceof CliError && err.code === "stale-preview"
  );
  await assert.rejects(
    () =>
      adoptCandidate({
        mode: "optimize",
        sourcePath,
        fixturesPath,
        targetPath: outputPath,
        expectedCandidateText: preview.candidateText,
        report: report.comparison.report,
        cliDirectory: binDir,
      }),
    (err) => err instanceof CliError && err.code === "stale-preview"
  );
  assert.equal(fs.readFileSync(outputPath, "utf8"), staleOutput, "a stale preview replaces no existing output");
  assert.equal(fs.readFileSync(sourcePath, "utf8"), changedSpec);

  const fixtureDir = workspace({
    "spec.json": OPTIMIZE_SPEC,
    "fixtures.json": FIXTURE_ONE,
    "output.json": "keep me\n",
  });
  const fixtureSource = path.join(fixtureDir, "spec.json");
  const fixturePath = path.join(fixtureDir, "fixtures.json");
  const fixtureOutput = path.join(fixtureDir, "output.json");
  const fixtureReport = await runWorkflow({
    mode: "optimize",
    sourcePath: fixtureSource,
    fixturesPath: fixturePath,
    cliDirectory: binDir,
  });
  const changedFixtures = JSON.stringify([{ name: "one", input: { a: 2 } }]);
  fs.writeFileSync(fixturePath, changedFixtures);
  await assert.rejects(
    () =>
      previewCandidate({
        mode: "optimize",
        sourcePath: fixtureSource,
        fixturesPath: fixturePath,
        report: fixtureReport.comparison.report,
        cliDirectory: binDir,
      }),
    (err) => err instanceof CliError && err.code === "stale-preview"
  );
  await assert.rejects(
    () =>
      adoptCandidate({
        mode: "optimize",
        sourcePath: fixtureSource,
        fixturesPath: fixturePath,
        targetPath: fixtureOutput,
        expectedCandidateText: preview.candidateText,
        report: fixtureReport.comparison.report,
        cliDirectory: binDir,
      }),
    (err) => err instanceof CliError && err.code === "stale-preview"
  );
  assert.equal(fs.readFileSync(fixtureOutput, "utf8"), "keep me\n", "changed fixtures stale the preview");
  assert.equal(fs.readFileSync(fixtureSource, "utf8"), OPTIMIZE_SPEC);
  assert.equal(fs.readFileSync(fixturePath, "utf8"), changedFixtures);
});

integration("real CLI lift preview renders a proposal summary and a cross-format line diff for plain and wrapped specs", async () => {
  const { renderReportHtml } = require("../src/webview");
  const assets = {
    cspSource: "vscode-webview://report",
    nonce: "nonce123",
    reportScriptUri: "vscode-webview://report/media/report.js",
    reportStyleUri: "vscode-webview://report/media/report.css",
  };
  const wrapperText = JSON.stringify({
    ruleSetId: "wrapped-demo",
    conversionRules: JSON.parse(SHIFT_SPEC),
  });
  const dir = workspace({
    "spec.json": SHIFT_SPEC,
    "wrapped.json": wrapperText,
    "fixtures.json": FIXTURE_ONE,
  });
  const fixturesPath = path.join(dir, "fixtures.json");

  const sourcePath = path.join(dir, "spec.json");
  const report = await runWorkflow({ mode: "lift", sourcePath, fixturesPath, cliDirectory: binDir });
  assert.equal(report.adoption.allowed, true);
  const preview = await previewCandidate({
    mode: "lift",
    sourcePath,
    fixturesPath,
    report: report.comparison.report,
    cliDirectory: binDir,
  });
  assert.equal(preview.mode, "lift");
  assert.equal(preview.wrapped, false);
  assert.equal(preview.lineDiffFallback, false);
  assert.ok(preview.lineDiff.length > 0);
  assert.ok(
    preview.changes.some((change) => change.path === "$" && change.kind === "type-changed"),
    "the structural diff crosses from a spec array to a table object"
  );
  const html = renderReportHtml(report, assets, preview);
  assert.equal(html.includes("Lift proposal summary"), true);
  assert.equal(html.includes("Step statuses"), true);
  assert.equal(html.includes("Cross-format line diff"), true);
  assert.equal(html.includes("Changed locations"), false);
  assert.equal(html.includes("type-changed"), false, "a root type-changed is not presented as a structural comparison");
  assert.equal(html.includes("Rules extracted from the wrapper"), false);

  const wrappedPath = path.join(dir, "wrapped.json");
  const wrappedReport = await runWorkflow({ mode: "lift", sourcePath: wrappedPath, fixturesPath, cliDirectory: binDir });
  assert.deepEqual(wrappedReport.source, { path: wrappedPath, kind: "spec", wrapped: true });
  assert.equal(wrappedReport.adoption.allowed, true);
  const wrappedPreview = await previewCandidate({
    mode: "lift",
    sourcePath: wrappedPath,
    fixturesPath,
    report: wrappedReport.comparison.report,
    cliDirectory: binDir,
  });
  assert.equal(wrappedPreview.wrapped, true);
  const wrappedHtml = renderReportHtml(wrappedReport, assets, wrappedPreview);
  assert.equal(wrappedHtml.includes("Rules extracted from the wrapper"), true);
  assert.equal(wrappedHtml.includes("Cross-format line diff"), true);
  assert.equal(wrappedHtml.includes("Lift proposal summary"), true);
  assert.equal(fs.readFileSync(wrappedPath, "utf8"), wrapperText, "the wrapper is never modified by preview");
});

integration("real CLI preview rejects duplicate object member names without writing or leaving temporary files", async () => {
  const duplicateSpec =
    '[{"operation":"shift","spec":{"a":"b"},"spec":{"a":"c"}},{"operation":"modify-overwrite-beta","spec":{}}]\n';
  const dir = workspace({
    "spec.json": duplicateSpec,
    "fixtures.json": FIXTURE_ONE,
  });
  const sourcePath = path.join(dir, "spec.json");
  const fixturesPath = path.join(dir, "fixtures.json");
  const report = await runWorkflow({ mode: "optimize", sourcePath, fixturesPath, cliDirectory: binDir });
  assert.equal(report.adoption.allowed, true, "the CLI gate passes while the structural preview still rejects the duplicate key");
  const beforeListing = fs.readdirSync(dir).sort();
  await assert.rejects(
    () =>
      previewCandidate({
        mode: "optimize",
        sourcePath,
        fixturesPath,
        report: report.comparison.report,
        cliDirectory: binDir,
      }),
    (err) =>
      err instanceof AdoptionError &&
      err.code === "duplicate-key" &&
      /Duplicate object member name "spec" at \$\[0\]\.spec \(offset \d+; first defined at offset \d+\)\./.test(err.message) &&
      /Rename or remove the duplicate member/.test(err.message)
  );
  assert.deepEqual(fs.readdirSync(dir).sort(), beforeListing, "a rejected preview writes no candidate or report file");
  assert.equal(fs.readFileSync(sourcePath, "utf8"), duplicateSpec);
  assert.equal(fs.readFileSync(fixturesPath, "utf8"), FIXTURE_ONE);
});

integration("real CLI witness fixtures cover only uncovered rules and verify as fixtures", async () => {
  const dir = workspace({
    "spec.json": WITNESS_SPEC,
    "fixtures.json": WITNESS_FIXTURE_A,
  });
  const sourcePath = path.join(dir, "spec.json");
  const fixturesPath = path.join(dir, "fixtures.json");
  const target = suggestWitnessFixturesPath(sourcePath);
  assert.equal(target, path.join(dir, "spec.witnesses.json"));

  const generated = await generateWitnessReport({ sourcePath, fixturesPath, cliDirectory: binDir });
  assert.equal(generated.wrapped, false);
  assert.match(generated.report.reportHash, /^[0-9a-f]{64}$/, "the report carries a canonical reportHash for the write precondition");
  assert.deepEqual(
    generated.witnesses.map((witness) => [witness.step, witness.operation, witness.rule, witness.input]),
    [[0, "shift", "$.b", { b: "x" }]]
  );
  assert.deepEqual(
    generated.gaps.map((gap) => [gap.rule, gap.code]),
    [["$.arr.[]", "not-covered"]]
  );
  assert.deepEqual(
    generated.unmeasured.map((item) => [item.rule, item.reason]),
    [["$.*", "unsupported-path"]]
  );
  assert.equal(fs.existsSync(target), false, "generating a report writes no fixture file");
  assert.deepEqual(fs.readdirSync(dir).sort(), ["fixtures.json", "spec.json"]);

  const written = await writeWitnessFixtures({
    sourcePath,
    fixturesPath,
    targetPath: target,
    expectedReportHash: generated.report.reportHash,
    cliDirectory: binDir,
  });
  assert.equal(written.targetPath, path.resolve(target));
  assert.equal(written.witnesses, 1);
  assert.equal(written.gaps, 1);
  assert.equal(written.unmeasured, 1);
  assert.deepEqual(JSON.parse(fs.readFileSync(target, "utf8")), [{ name: "witness-001", input: { b: "x" } }]);
  assert.equal(fs.readFileSync(sourcePath, "utf8"), WITNESS_SPEC);
  assert.equal(fs.readFileSync(fixturesPath, "utf8"), WITNESS_FIXTURE_A);
  assert.deepEqual(fs.readdirSync(dir).sort(), ["fixtures.json", "spec.json", "spec.witnesses.json"]);

  const verified = await runWorkflow({
    mode: "review",
    sourcePath,
    baselinePath: sourcePath,
    fixturesPath: target,
    cliDirectory: binDir,
  });
  assert.equal(verified.comparison.ok, true);
  assert.equal(verified.comparison.report.gate, "verified");
  assert.equal(verified.comparison.report.fixtures, 1);

  const beforeListing = fs.readdirSync(dir).sort();
  await assert.rejects(
    () =>
      writeWitnessFixtures({
        sourcePath,
        fixturesPath,
        targetPath: target,
        expectedReportHash: generated.report.reportHash,
        cliDirectory: binDir,
      }),
    (err) => err instanceof CliError && err.code === "output-exists" && err.exitCode === 2
  );
  assert.deepEqual(JSON.parse(fs.readFileSync(target, "utf8")), [{ name: "witness-001", input: { b: "x" } }]);
  assert.deepEqual(fs.readdirSync(dir).sort(), beforeListing);
});

integration("real CLI witness export refuses empty witness sets without writing a file", async () => {
  const dir = workspace({
    "covered.json": COVERED_WITNESS_SPEC,
    "covered.fixtures.json": JSON.stringify([{ name: "a", input: { a: "x" } }]),
  });
  const sourcePath = path.join(dir, "covered.json");
  const fixturesPath = path.join(dir, "covered.fixtures.json");
  const target = path.join(dir, "covered.witnesses.json");

  const generated = await generateWitnessReport({ sourcePath, fixturesPath, cliDirectory: binDir });
  assert.deepEqual(generated.witnesses, []);
  assert.deepEqual(generated.gaps, []);
  assert.deepEqual(generated.unmeasured, []);

  await assert.rejects(
    () =>
      writeWitnessFixtures({
        sourcePath,
        fixturesPath,
        targetPath: target,
        expectedReportHash: generated.report.reportHash,
        cliDirectory: binDir,
      }),
    (err) => err instanceof CliError && err.code === "no-witnesses" && err.exitCode === 1
  );
  assert.equal(fs.existsSync(target), false);
  assert.deepEqual(fs.readdirSync(dir).sort(), ["covered.fixtures.json", "covered.json"]);

  const gapDir = workspace({ "gap.json": '[{"operation":"shift","spec":{"arr":{"[]":"out"}}}]' });
  const gapSource = path.join(gapDir, "gap.json");
  const gapTarget = path.join(gapDir, "gap.witnesses.json");
  const gapGenerated = await generateWitnessReport({ sourcePath: gapSource, cliDirectory: binDir });
  assert.deepEqual(gapGenerated.witnesses, []);
  await assert.rejects(
    () =>
      writeWitnessFixtures({
        sourcePath: gapSource,
        targetPath: gapTarget,
        expectedReportHash: gapGenerated.report.reportHash,
        cliDirectory: binDir,
      }),
    (err) => err instanceof CliError && err.code === "no-witnesses" && err.exitCode === 1
  );
  assert.equal(fs.existsSync(gapTarget), false);
});

integration("extension command writes witness fixtures only after confirmation and surfaces refusals from the real CLI", async () => {
  const dir = workspace({
    "rules.json": WITNESS_SPEC,
    "fixtures.json": WITNESS_FIXTURE_A,
  });
  const sourcePath = path.join(dir, "rules.json");
  const fixturesPath = path.join(dir, "fixtures.json");
  const target = path.join(dir, "rules.witnesses.json");
  const cli = activateCliExtension({
    cliDirectory: binDir,
    saveTarget: target,
    warningAnswer: "Write Witness Fixtures",
  });

  await cli.handlers.get("golt.saveWitnessFixtures")(fileUri(sourcePath));
  assert.equal(cli.calls.errors.length, 0);
  assert.equal(cli.calls.saveDialogs.length, 1);
  assert.equal(cli.calls.saveDialogs[0].defaultUri.fsPath, target);
  assert.equal(cli.calls.saveDialogs[0].saveLabel, "Write Witness Fixtures");
  assert.equal(cli.calls.warnings.length, 1);
  assert.equal(cli.calls.warnings[0][1].modal, true);
  assert.match(cli.calls.warnings[0][0], /Write 1 witness fixture/);
  assert.equal(cli.calls.warnings[0][2], "Write Witness Fixtures");
  const success = cli.calls.info[cli.calls.info.length - 1][0];
  assert.match(success, /witness fixtures written to .*rules\.witnesses\.json/);
  assert.equal(success.includes(`goltverify -fixtures "${target}"`), true);
  assert.match(success, /sample evidence, not an equivalence proof/);
  assert.deepEqual(JSON.parse(fs.readFileSync(target, "utf8")), [{ name: "witness-001", input: { b: "x" } }]);
  assert.equal(fs.readFileSync(sourcePath, "utf8"), WITNESS_SPEC);
  assert.equal(fs.readFileSync(fixturesPath, "utf8"), WITNESS_FIXTURE_A);

  const listing = fs.readdirSync(dir).sort();
  await cli.handlers.get("golt.saveWitnessFixtures")(fileUri(sourcePath));
  assert.equal(cli.calls.errors.length, 1);
  assert.match(cli.calls.errors[0][0], /already exists/);
  assert.deepEqual(JSON.parse(fs.readFileSync(target, "utf8")), [{ name: "witness-001", input: { b: "x" } }]);
  assert.deepEqual(fs.readdirSync(dir).sort(), listing);

  const openDir = workspace({
    "rules.json": WITNESS_SPEC,
    "rules.witnesses.json": JSON.stringify([{ name: "existing", input: { b: "x" } }]),
  });
  const openTarget = path.join(openDir, "copy.witnesses.json");
  const openCli = activateCliExtension({
    cliDirectory: binDir,
    saveTarget: openTarget,
    warningAnswer: "Write Witness Fixtures",
  });
  await openCli.handlers.get("golt.saveWitnessFixtures")(fileUri(path.join(openDir, "rules.json")));
  assert.equal(openCli.calls.errors.length, 0);
  assert.match(
    openCli.calls.warnings[0][0],
    /Write 2 witness fixture/,
    "an existing .witnesses.json file is not auto-selected as fixtures"
  );
  assert.deepEqual(JSON.parse(fs.readFileSync(openTarget, "utf8")), [
    { name: "witness-001", input: { a: "x" } },
    { name: "witness-002", input: { b: "x" } },
  ]);
  assert.deepEqual(JSON.parse(fs.readFileSync(path.join(openDir, "rules.witnesses.json"), "utf8")), [
    { name: "existing", input: { b: "x" } },
  ]);
});

integration("real CLI witness export refuses targets inside the fixtures directory", async () => {
  const dir = workspace({
    "spec.json": WITNESS_SPEC,
    "fixtures/case.json": JSON.stringify({ a: "x" }),
  });
  const sourcePath = path.join(dir, "spec.json");
  const fixturesDir = path.join(dir, "fixtures");
  const target = path.join(fixturesDir, "spec.witnesses.json");

  const generated = await generateWitnessReport({ sourcePath, fixturesPath: fixturesDir, cliDirectory: binDir });
  assert.deepEqual(
    generated.witnesses.map((witness) => witness.rule),
    ["$.b"]
  );

  await assert.rejects(
    () =>
      writeWitnessFixtures({
        sourcePath,
        fixturesPath: fixturesDir,
        targetPath: target,
        expectedReportHash: generated.report.reportHash,
        cliDirectory: binDir,
      }),
    (err) => err instanceof CliError && err.code === "invalid-path" && /fixtures directory/.test(err.message)
  );
  assert.equal(fs.existsSync(target), false);
  assert.deepEqual(fs.readdirSync(fixturesDir), ["case.json"]);

  const cli = activateCliExtension({
    cliDirectory: binDir,
    saveTarget: target,
    warningAnswer: "Write Witness Fixtures",
  });
  await cli.handlers.get("golt.saveWitnessFixtures")(fileUri(sourcePath));
  assert.equal(cli.calls.errors.length, 1);
  assert.match(cli.calls.errors[0][0], /must not be saved inside the fixtures directory/);
  assert.equal(cli.calls.warnings.length, 0);
  assert.equal(cli.calls.saveDialogs.length, 1);
  assert.equal(fs.existsSync(target), false);
  assert.deepEqual(fs.readdirSync(fixturesDir), ["case.json"]);

  const outside = path.join(dir, "spec.witnesses.json");
  const written = await writeWitnessFixtures({
    sourcePath,
    fixturesPath: fixturesDir,
    targetPath: outside,
    expectedReportHash: generated.report.reportHash,
    cliDirectory: binDir,
  });
  assert.equal(written.witnesses, 1);
  assert.deepEqual(JSON.parse(fs.readFileSync(outside, "utf8")), [{ name: "witness-001", input: { b: "x" } }]);
  const refreshed = await generateWitnessReport({ sourcePath, fixturesPath: fixturesDir, cliDirectory: binDir });
  assert.deepEqual(
    refreshed.witnesses.map((witness) => witness.rule),
    ["$.b"],
    "exporting outside the directory leaves its fixture documents unchanged"
  );
  assert.deepEqual(fs.readdirSync(fixturesDir), ["case.json"]);
});

integration("real CLI witness export binds the confirmed reportHash to the write", async () => {
  const specWithExtraRule = WITNESS_SPEC.replace('"b":"y"', '"b":"y","c":"z"');
  const dir = workspace({
    "rules.json": WITNESS_SPEC,
    "fixtures.json": WITNESS_FIXTURE_A,
  });
  const sourcePath = path.join(dir, "rules.json");
  const fixturesPath = path.join(dir, "fixtures.json");
  const target = path.join(dir, "rules.witnesses.json");

  const confirmed = await generateWitnessReport({ sourcePath, fixturesPath, cliDirectory: binDir });
  assert.equal(confirmed.witnesses.length, 1);
  assert.match(confirmed.report.reportHash, /^[0-9a-f]{64}$/);

  fs.writeFileSync(sourcePath, specWithExtraRule);
  const beforeListing = fs.readdirSync(dir).sort();
  await assert.rejects(
    () =>
      writeWitnessFixtures({
        sourcePath,
        fixturesPath,
        targetPath: target,
        expectedReportHash: confirmed.report.reportHash,
        cliDirectory: binDir,
      }),
    (err) => err instanceof CliError && err.code === "stale-preview" && err.exitCode === 1
  );
  assert.equal(fs.existsSync(target), false, "a stale confirmation writes no fixture file");
  assert.deepEqual(fs.readdirSync(dir).sort(), beforeListing);
  assert.equal(fs.readFileSync(sourcePath, "utf8"), specWithExtraRule);
  assert.equal(fs.readFileSync(fixturesPath, "utf8"), WITNESS_FIXTURE_A);

  const refreshed = await generateWitnessReport({ sourcePath, fixturesPath, cliDirectory: binDir });
  assert.equal(refreshed.witnesses.length, 2);
  assert.notEqual(refreshed.report.reportHash, confirmed.report.reportHash);

  await assert.rejects(
    () =>
      writeWitnessFixtures({
        sourcePath,
        fixturesPath,
        targetPath: target,
        expectedReportHash: confirmed.report.reportHash,
        cliDirectory: binDir,
      }),
    (err) => err instanceof CliError && err.code === "stale-preview" && err.exitCode === 1
  );
  assert.equal(fs.existsSync(target), false);

  const written = await writeWitnessFixtures({
    sourcePath,
    fixturesPath,
    targetPath: target,
    expectedReportHash: refreshed.report.reportHash,
    cliDirectory: binDir,
  });
  assert.equal(written.witnesses, 2);
  assert.equal(written.report.reportHash, refreshed.report.reportHash);
  assert.deepEqual(JSON.parse(fs.readFileSync(target, "utf8")), [
    { name: "witness-001", input: { b: "x" } },
    { name: "witness-002", input: { c: "x" } },
  ]);
  assert.equal(fs.readFileSync(sourcePath, "utf8"), specWithExtraRule);
  assert.equal(fs.readFileSync(fixturesPath, "utf8"), WITNESS_FIXTURE_A);
});

integration("real CLI witness export requires fresh confirmation when witnesses change before writing", async () => {
  const specWithExtraRule = WITNESS_SPEC.replace('"b":"y"', '"b":"y","c":"z"');
  const dir = workspace({
    "rules.json": WITNESS_SPEC,
    "fixtures.json": WITNESS_FIXTURE_A,
  });
  const sourcePath = path.join(dir, "rules.json");
  const target = path.join(dir, "rules.witnesses.json");
  let changed = false;
  const cli = activateCliExtension({
    cliDirectory: binDir,
    saveTarget: target,
    warningAnswer: () => {
      if (!changed) {
        changed = true;
        fs.writeFileSync(sourcePath, specWithExtraRule);
      }
      return "Write Witness Fixtures";
    },
  });

  await cli.handlers.get("golt.saveWitnessFixtures")(fileUri(sourcePath));
  assert.equal(cli.calls.errors.length, 0);
  assert.equal(cli.calls.warnings.length, 2);
  assert.match(cli.calls.warnings[0][0], /Write 1 witness fixture/);
  assert.match(cli.calls.warnings[1][0], /changed\. Write 2 witness fixture/);
  assert.equal(
    cli.calls.info.some((entry) => /witnesses changed since they were generated/.test(entry[0])),
    true
  );
  assert.deepEqual(JSON.parse(fs.readFileSync(target, "utf8")), [
    { name: "witness-001", input: { b: "x" } },
    { name: "witness-002", input: { c: "x" } },
  ]);
  assert.match(cli.calls.info[cli.calls.info.length - 1][0], /witness fixtures written to/);

  const declinedDir = workspace({
    "rules.json": WITNESS_SPEC,
    "fixtures.json": WITNESS_FIXTURE_A,
  });
  const declinedSource = path.join(declinedDir, "rules.json");
  const declinedTarget = path.join(declinedDir, "rules.witnesses.json");
  let declinedChange = false;
  const declinedCli = activateCliExtension({
    cliDirectory: binDir,
    saveTarget: declinedTarget,
    warningAnswer: () => {
      if (!declinedChange) {
        declinedChange = true;
        fs.writeFileSync(declinedSource, specWithExtraRule);
        return "Write Witness Fixtures";
      }
      return undefined;
    },
  });
  await declinedCli.handlers.get("golt.saveWitnessFixtures")(fileUri(declinedSource));
  assert.equal(declinedCli.calls.errors.length, 0);
  assert.equal(declinedCli.calls.warnings.length, 2);
  assert.equal(
    declinedCli.calls.info.some((entry) => /witnesses changed since they were generated/.test(entry[0])),
    true
  );
  assert.equal(fs.existsSync(declinedTarget), false, "declining the fresh confirmation writes no file");
});

integration("real CLI goltreview generates and validates bundles and the extension displays validated evidence", async () => {
  const dir = workspace({
    "spec.json": SHIFT_SPEC,
    "input.json": JSON.stringify({ a: 1 }),
    "legacy.json": LEGACY_DISPATCH_SPEC,
    "legacy-fixtures.json": FIXTURE_STATUS,
  });
  const sourcePath = path.join(dir, "spec.json");
  const inputPath = path.join(dir, "input.json");
  const bundlePath = path.join(dir, "review-bundle.json");
  const generated = await runCommand(
    "goltreview",
    ["-source", sourcePath, "-input", inputPath, "-bundle-out", bundlePath],
    { cliDirectory: binDir }
  );
  assert.equal(generated.exitCode, 0, generated.stderr);
  const beforeBytes = fs.readFileSync(bundlePath, "utf8");

  const loaded = await loadBundle(bundlePath, { cliDirectory: binDir });
  assert.equal(loaded.bundle.schemaVersion, 1);
  assert.match(loaded.bundle.bundleHash, /^[0-9a-f]{64}$/);
  assert.equal(loaded.bundle.generator.command, "goltreview");
  assert.equal(loaded.bundle.generator.version, "v0.8.0");
  assert.equal(loaded.tool.version, "0.8.0");
  assert.equal(loaded.bundle.reports.lint.status, "run");
  assert.equal(loaded.bundle.reports.trace.status, "run");
  assert.equal(loaded.bundle.reports.verification.status, "notRun");
  assert.equal(
    loaded.bundle.reports.verification.reason,
    "no before/after comparison or proposal was requested"
  );
  assert.equal(loaded.bundle.reports.optimize.status, "notRun");
  assert.equal(loaded.bundle.reports.lift.status, "notRun");
  assert.equal(loaded.bundle.coverage.trace.status, "run");
  assert.equal(loaded.bundle.coverage.trace.scope, "one-run");
  assert.equal(loaded.bundle.coverage.verification.status, "notRun");

  const cli = activateCliExtension({ cliDirectory: binDir });
  await cli.handlers.get("golt.openReviewBundle")(fileUri(bundlePath));
  assert.equal(cli.calls.errors.length, 0);
  assert.equal(cli.panel.title, "golt: review bundle - review-bundle.json");
  const html = cli.panel.webview.html;
  assert.match(html, /<h1>golt review bundle<\/h1>/);
  assert.match(html, new RegExp(loaded.bundle.bundleHash));
  assert.match(html, /Validated by <code>goltreview -validate-bundle<\/code>/);
  assert.match(html, /Lint <span class="badge badge-ok">run<\/span>/);
  assert.match(html, /Trace and coverage <span class="badge badge-ok">run<\/span>/);
  assert.match(html, /Not run: no before\/after comparison or proposal was requested/);
  assert.match(html, /scope: one-run/);
  assert.match(html, /Fixture comparison <span class="badge badge-warn">notRun<\/span>/);
  assert.match(html, /source names<\/span> <span class="badge badge-neutral">excluded<\/span>/);
  assert.match(html, /Opening a review bundle never writes files and never modifies the bundle\./);
  assert.equal(fs.readFileSync(bundlePath, "utf8"), beforeBytes, "opening a bundle must not modify it");

  const tamperedPath = path.join(dir, "tampered.json");
  const tampered = JSON.parse(beforeBytes);
  tampered.reports.lint.findings = [{ code: "tampered", severity: "error", message: "changed after validation" }];
  fs.writeFileSync(tamperedPath, JSON.stringify(tampered, null, 2));
  const tamperedBytes = fs.readFileSync(tamperedPath, "utf8");
  await cli.handlers.get("golt.openReviewBundle")(fileUri(tamperedPath));
  assert.equal(cli.calls.errors.length, 1);
  assert.match(cli.calls.errors[0][0], /invalid bundle/i);
  assert.equal(cli.panel.title, "golt: review bundle - review-bundle.json", "a rejected bundle must not replace the displayed bundle");
  assert.equal(cli.panel.webview.html, html);
  assert.equal(fs.readFileSync(tamperedPath, "utf8"), tamperedBytes, "a rejected bundle stays untouched");

  const liftBundlePath = path.join(dir, "lift-bundle.json");
  const lifted = await runCommand(
    "goltreview",
    [
      "-source",
      path.join(dir, "legacy.json"),
      "-fixtures",
      path.join(dir, "legacy-fixtures.json"),
      "-lift",
      "-bundle-out",
      liftBundlePath,
    ],
    { cliDirectory: binDir }
  );
  assert.equal(lifted.exitCode, 0, lifted.stderr);
  await cli.handlers.get("golt.openReviewBundle")(fileUri(liftBundlePath));
  assert.equal(cli.calls.errors.length, 1, "the earlier tampered bundle remains the only error");
  assert.equal(cli.panel.title, "golt: review bundle - lift-bundle.json");
  assert.match(cli.panel.webview.html, /adoptionBlock/);
  assert.match(cli.panel.webview.html, /placeholder-container-seeding/);
  assert.match(cli.panel.webview.html, /badge-ok">verified/);
  assert.match(
    cli.panel.webview.html,
    /Not run: not requested; only one of -optimize and -lift may be selected per bundle/
  );
});

integration("older CLI builds are refused before bundle validation", async () => {
  const dir = workspace({ "spec.json": SHIFT_SPEC });
  const bundlePath = path.join(dir, "bundle.json");
  const generated = await runCommand(
    "goltreview",
    ["-source", path.join(dir, "spec.json"), "-bundle-out", bundlePath],
    { cliDirectory: binDir }
  );
  assert.equal(generated.exitCode, 0, generated.stderr);

  await assert.rejects(
    () => loadBundle(bundlePath, { cliDirectory: oldDir }),
    (err) =>
      err instanceof CliError &&
      err.code === "cli-version-too-old" &&
      err.version === "0.7.1" &&
      /required golt v0\.8\.0/.test(err.message)
  );

  const cli = activateCliExtension({ cliDirectory: oldDir });
  await cli.handlers.get("golt.openReviewBundle")(fileUri(bundlePath));
  assert.equal(cli.calls.errors.length, 1);
  assert.match(cli.calls.errors[0][0], /0\.7\.1 is older than the required golt v0\.8\.0/);
  assert.equal(cli.panel.title, "");
});

integration(
  "released v0.7.1 CLI has no goltreview binary and is refused for bundle validation",
  async () => {
    const dir = workspace({ "spec.json": SHIFT_SPEC });
    const bundlePath = path.join(dir, "bundle.json");
    const generated = await runCommand(
      "goltreview",
      ["-source", path.join(dir, "spec.json"), "-bundle-out", bundlePath],
      { cliDirectory: binDir }
    );
    assert.equal(generated.exitCode, 0, generated.stderr);

    await assert.rejects(
      () => loadBundle(bundlePath, { cliDirectory: releasedDir }),
      (err) =>
        err instanceof CliError &&
        err.code === "cli-not-found" &&
        err.command === "goltreview" &&
        /v0\.8\.0/.test(err.message)
    );

    const cli = activateCliExtension({ cliDirectory: releasedDir });
    await cli.handlers.get("golt.openReviewBundle")(fileUri(bundlePath));
    assert.equal(cli.calls.errors.length, 1);
    assert.match(cli.calls.errors[0][0], /Could not find goltreview/);
  },
  hasReleasedTag ? undefined : "git tag v0.7.1 is not available"
);
