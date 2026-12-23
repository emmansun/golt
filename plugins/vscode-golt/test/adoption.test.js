"use strict";

const assert = require("node:assert/strict");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const test = require("node:test");

const {
  AdoptionError,
  adoptCandidate,
  candidateArguments,
  ensureFixturesSource,
  ensureSafeTargetPath,
  evaluateLiftGate,
  evaluateOptimizeGate,
  previewCandidate,
  suggestCandidatePath,
} = require("../src/adoption");

function tempDirectory(t) {
  const directory = fs.mkdtempSync(path.join(os.tmpdir(), "golt-adoption-test-"));
  t.after(() => fs.rmSync(directory, { recursive: true, force: true }));
  return directory;
}

function hardLink(t, existingPath, linkPath) {
  try {
    fs.linkSync(existingPath, linkPath);
    return true;
  } catch (err) {
    if (["EPERM", "ENOTSUP", "EXDEV", "EINVAL"].includes(err && err.code)) {
      t.skip(`hard links are unavailable: ${err.code}`);
      return false;
    }
    throw err;
  }
}

// findExecutable only checks that the binary exists; the injected runner below
// answers -version and candidate calls, so empty placeholder files are enough.
function fakeCliDirectory(t) {
  const directory = fs.mkdtempSync(path.join(os.tmpdir(), "golt-adoption-cli-"));
  t.after(() => fs.rmSync(directory, { recursive: true, force: true }));
  for (const name of ["goltverify", "goltverify.exe"]) {
    fs.writeFileSync(path.join(directory, name), "");
  }
  return directory;
}

function verificationResults(gate, fixtures) {
  return Array.from({ length: fixtures }, (_, index) => ({
    name: `fixture-${index + 1}`,
    status: gate === "verified" ? "equal" : "different",
  }));
}

function verificationReport({ gate = "verified", fixtures = 2, beforeHash = "before-hash", afterHash = "after-hash", fixturesHash = "fixtures-hash" } = {}) {
  return {
    schemaVersion: 1,
    gate,
    beforeHash,
    afterHash,
    fixturesHash,
    fixtures,
    results: verificationResults(gate, fixtures),
  };
}

function optimizeReport({ candidate = [{ operation: "shift", spec: { a: "b" } }], gate = "verified", fixtures = 2, hashes = {} } = {}) {
  const report = {
    schemaVersion: 1,
    proposal: {
      schemaVersion: 1,
      before: { steps: 2, compactBytes: 60 },
      after: { steps: 1, compactBytes: 30 },
      passes: [],
    },
    verification: verificationReport({ gate, fixtures, ...hashes }),
  };
  if (candidate !== null) {
    report.proposal.candidate = candidate;
  }
  return report;
}

function liftReport({
  liftable = true,
  candidate = { rules: [{ from: "a", to: "b" }] },
  gate = "verified",
  fixtures = 2,
  adoptionBlock = null,
  hashes = {},
} = {}) {
  const report = {
    schemaVersion: 1,
    proposal: {
      schemaVersion: 1,
      liftable,
      steps: [],
      metadata: { recoverable: [], unrecoverable: [] },
    },
    verification: verificationReport({ gate, fixtures, ...hashes }),
  };
  if (candidate !== null) {
    report.proposal.candidate = candidate;
  }
  if (adoptionBlock) {
    report.proposal.adoptionBlock = adoptionBlock;
  }
  return report;
}

function fakeRunner({ write = true, result = null, candidateText = "candidate\n" } = {}) {
  const calls = [];
  const run = async (command, args, options) => {
    calls.push({ command, args: [...args], options });
    if (args.length === 1 && args[0] === "-version") {
      return { command, args: [...args], exitCode: 0, stdout: `${command} 0.8.0\n`, stderr: "" };
    }
    if (result) {
      return { command, args: [...args], ...result };
    }
    const targetIndex = args.indexOf("-out");
    if (write && targetIndex !== -1) {
      fs.writeFileSync(args[targetIndex + 1], candidateText, "utf8");
    }
    return { command, args: [...args], exitCode: 0, stdout: "{}", stderr: "" };
  };
  return { run, calls };
}

test("optimize gate requires a candidate, fixtures and a verified gate", () => {
  const allowed = evaluateOptimizeGate(optimizeReport());
  assert.equal(allowed.allowed, true);
  assert.equal(allowed.gate, "verified");
  assert.equal(allowed.fixtures, 2);
  assert.equal(allowed.hasCandidate, true);

  const noFixtures = evaluateOptimizeGate(optimizeReport({ fixtures: 0, gate: "unverified" }));
  assert.equal(noFixtures.allowed, false);
  assert.deepEqual(noFixtures.reasons.map((item) => item.code), ["no-fixtures"]);

  const mismatch = evaluateOptimizeGate(optimizeReport({ gate: "mismatch" }));
  assert.equal(mismatch.allowed, false);
  assert.deepEqual(mismatch.reasons.map((item) => item.code), ["gate-not-verified"]);

  const noCandidate = evaluateOptimizeGate(optimizeReport({ candidate: null }));
  assert.equal(noCandidate.allowed, false);
  assert.deepEqual(noCandidate.reasons.map((item) => item.code), ["no-candidate"]);

  const missing = evaluateOptimizeGate({ schemaVersion: 1, proposal: null, verification: null });
  assert.deepEqual(missing.reasons.map((item) => item.code), ["missing-proposal", "missing-verification"]);
});

test("lift gate rejects non-liftable specs, adoption blocks and missing fixtures", () => {
  const allowed = evaluateLiftGate(liftReport());
  assert.equal(allowed.allowed, true);
  assert.equal(allowed.adoptionBlock, null);

  const blocked = evaluateLiftGate(
    liftReport({ adoptionBlock: { code: "placeholder-container-seeding", reason: "known difference" } })
  );
  assert.equal(blocked.allowed, false);
  assert.deepEqual(blocked.reasons.map((item) => item.code), ["adoption-block"]);
  assert.equal(blocked.adoptionBlock.code, "placeholder-container-seeding");

  const notLiftable = evaluateLiftGate(liftReport({ liftable: false, candidate: null, gate: "unverified", fixtures: 0 }));
  assert.equal(notLiftable.allowed, false);
  assert.deepEqual(notLiftable.reasons.map((item) => item.code), ["not-liftable", "no-candidate", "no-fixtures"]);

  const noFixtures = evaluateLiftGate(liftReport({ gate: "unverified", fixtures: 0 }));
  assert.deepEqual(noFixtures.reasons.map((item) => item.code), ["no-fixtures"]);
});

test("suggestCandidatePath and candidateArguments build verified candidate arguments", (t) => {
  const directory = tempDirectory(t);
  assert.equal(suggestCandidatePath(path.join(directory, "table.json"), "optimize"), path.join(directory, "table.optimized.json"));
  assert.equal(suggestCandidatePath(path.join(directory, "spec.json"), "lift"), path.join(directory, "spec.lifted.json"));
  assert.equal(suggestCandidatePath(path.join(directory, "spec"), "lift"), path.join(directory, "spec.lifted.json"));

  const source = path.join(directory, "spec.json");
  const target = path.join(directory, "spec.optimized.json");
  const hashes = { beforeHash: "before-hash", afterHash: "after-hash", fixturesHash: "fixtures-hash" };
  assert.deepEqual(candidateArguments("optimize", source, null, target, hashes), [
    "-optimize",
    "-spec",
    source,
    "-expect-before-hash",
    "before-hash",
    "-expect-after-hash",
    "after-hash",
    "-expect-fixtures-hash",
    "fixtures-hash",
    "-out",
    target,
    "-error-format",
    "json",
  ]);
  assert.deepEqual(candidateArguments("lift", source, directory, target, hashes), [
    "-lift",
    "-spec",
    source,
    "-fixtures",
    directory,
    "-expect-before-hash",
    "before-hash",
    "-expect-after-hash",
    "after-hash",
    "-expect-fixtures-hash",
    "fixtures-hash",
    "-out",
    target,
    "-error-format",
    "json",
  ]);
  assert.throws(
    () => candidateArguments("review", source, null, target, hashes),
    (err) => err instanceof AdoptionError && err.code === "invalid-mode"
  );
  assert.throws(
    () => candidateArguments("optimize", source, null, target, { beforeHash: "before-hash", afterHash: "", fixturesHash: "fixtures-hash" }),
    (err) => err instanceof AdoptionError && err.code === "missing-hashes"
  );
});

test("ensureSafeTargetPath refuses overwriting the source and unsafe targets", (t) => {
  const directory = tempDirectory(t);
  const source = path.join(directory, "spec.json");
  fs.writeFileSync(source, "[]", "utf8");

  const safe = path.join(directory, "spec.lifted.json");
  assert.equal(ensureSafeTargetPath(source, safe), path.resolve(safe));
  const existing = path.join(directory, "existing.json");
  fs.writeFileSync(existing, "{}", "utf8");
  assert.equal(ensureSafeTargetPath(source, existing), path.resolve(existing));
  const hardLinked = path.join(directory, "spec-hardlink.json");
  if (hardLink(t, source, hardLinked)) {
    assert.throws(
      () => ensureSafeTargetPath(source, hardLinked),
      (err) => err instanceof AdoptionError && err.code === "overwrite-source"
    );
  }

  assert.throws(
    () => ensureSafeTargetPath(source, source),
    (err) => err instanceof AdoptionError && err.code === "overwrite-source"
  );
  assert.throws(
    () => ensureSafeTargetPath(source, path.join(directory, ".", "spec.json")),
    (err) => err instanceof AdoptionError && err.code === "overwrite-source"
  );
  assert.throws(
    () => ensureSafeTargetPath(source, directory),
    (err) => err instanceof AdoptionError && err.code === "target-is-directory"
  );
  assert.throws(
    () => ensureSafeTargetPath(source, path.join(directory, "missing", "out.json")),
    (err) => err instanceof AdoptionError && err.code === "target-parent-missing"
  );
  assert.throws(
    () => ensureSafeTargetPath(path.join(directory, "missing.json"), safe),
    (err) => err instanceof AdoptionError && err.code === "source-missing"
  );
  assert.throws(
    () => ensureSafeTargetPath(source, path.join(directory, "SPEC.JSON"), { platform: "win32" }),
    (err) => err instanceof AdoptionError && err.code === "overwrite-source"
  );
});

test("ensureSafeTargetPath refuses naming, aliasing or entering a fixtures path", (t) => {
  const directory = tempDirectory(t);
  const source = path.join(directory, "spec.json");
  const fixtures = path.join(directory, "fixtures.json");
  const fixturesDirectory = path.join(directory, "fixtures");
  const fixturesText = '[{"name":"one","input":{}}]\n';
  fs.writeFileSync(source, "[]", "utf8");
  fs.writeFileSync(fixtures, fixturesText, "utf8");
  fs.mkdirSync(fixturesDirectory);
  fs.writeFileSync(path.join(fixturesDirectory, "one.json"), "{}\n", "utf8");
  const options = { protectedPaths: [fixtures, fixturesDirectory] };

  assert.equal(
    ensureSafeTargetPath(source, path.join(directory, "candidate.json"), options),
    path.resolve(directory, "candidate.json")
  );

  for (const [targetPath, platform] of [
    [fixtures, process.platform],
    [path.join(directory, ".", "fixtures.json"), process.platform],
    [path.join(directory, "FIXTURES.JSON"), "win32"],
    [path.join(fixturesDirectory, "candidate.json"), process.platform],
  ]) {
    assert.throws(
      () => ensureSafeTargetPath(source, targetPath, { ...options, platform }),
      (err) => err instanceof AdoptionError && err.code === "overwrite-fixtures",
      `expected ${targetPath} to be refused`
    );
  }

  const hardLinked = path.join(directory, "fixtures-hardlink.json");
  if (hardLink(t, fixtures, hardLinked)) {
    assert.throws(
      () => ensureSafeTargetPath(source, hardLinked, options),
      (err) => err instanceof AdoptionError && err.code === "overwrite-fixtures"
    );
  }

  const symlinkPath = path.join(directory, "fixtures-symlink.json");
  let linked = false;
  try {
    fs.symlinkSync(fixtures, symlinkPath, "file");
    linked = true;
  } catch (err) {
    if (!["EPERM", "EACCES", "ENOTSUP", "EINVAL"].includes(err && err.code)) {
      throw err;
    }
  }
  if (linked) {
    assert.throws(
      () => ensureSafeTargetPath(source, symlinkPath, options),
      (err) => err instanceof AdoptionError && err.code === "overwrite-fixtures"
    );
  }
  assert.equal(fs.readFileSync(fixtures, "utf8"), fixturesText);
});

test("adoptCandidate refuses blocked reports and source overwrite without running the CLI", async (t) => {
  const directory = tempDirectory(t);
  const source = path.join(directory, "spec.json");
  const fixtures = path.join(directory, "fixtures.json");
  fs.writeFileSync(source, "[]", "utf8");
  fs.writeFileSync(fixtures, "[]", "utf8");

  const unverified = optimizeReport({ gate: "unverified", fixtures: 0 });
  const runner = fakeRunner();
  await assert.rejects(
    () =>
      adoptCandidate({
        mode: "optimize",
        sourcePath: source,
        fixturesPath: fixtures,
        targetPath: path.join(directory, "out.json"),
        report: unverified,
        runCommand: runner.run,
      }),
    (err) => err instanceof AdoptionError && err.code === "adoption-blocked" && err.reasons[0].code === "no-fixtures"
  );
  assert.equal(runner.calls.length, 0);
  assert.equal(fs.existsSync(path.join(directory, "out.json")), false);

  const blockedLift = liftReport({ adoptionBlock: { code: "placeholder-container-seeding", reason: "known difference" } });
  await assert.rejects(
    () =>
      adoptCandidate({
        mode: "lift",
        sourcePath: source,
        fixturesPath: fixtures,
        targetPath: path.join(directory, "table.json"),
        report: blockedLift,
        runCommand: runner.run,
      }),
    (err) => err instanceof AdoptionError && err.code === "adoption-blocked"
  );

  await assert.rejects(
    () =>
      adoptCandidate({
        mode: "optimize",
        sourcePath: source,
        fixturesPath: fixtures,
        targetPath: source,
        report: optimizeReport(),
        runCommand: runner.run,
      }),
    (err) => err instanceof AdoptionError && err.code === "overwrite-source"
  );
  assert.equal(runner.calls.length, 0);
  assert.equal(fs.readFileSync(source, "utf8"), "[]");
});

test("adoptCandidate refuses a hard-link target for a wrapped spec before staging the CLI", async (t) => {
  const directory = tempDirectory(t);
  const cliDirectory = fakeCliDirectory(t);
  const source = path.join(directory, "rule.json");
  const fixtures = path.join(directory, "fixtures.json");
  const target = path.join(directory, "alias.json");
  const wrapper = '{"conversionRules":[{"operation":"shift","spec":{"a":"b"}}]}';
  fs.writeFileSync(source, wrapper, "utf8");
  fs.writeFileSync(fixtures, "[]", "utf8");
  if (!hardLink(t, source, target)) {
    return;
  }
  const runner = fakeRunner();
  await assert.rejects(
    () =>
      adoptCandidate({
        mode: "optimize",
        sourcePath: source,
        fixturesPath: fixtures,
        targetPath: target,
        report: optimizeReport(),
        cliDirectory,
        runCommand: runner.run,
      }),
    (err) =>
      err instanceof AdoptionError &&
      err.code === "overwrite-source" &&
      /hard link/.test(err.message)
  );
  assert.equal(runner.calls.length, 0, "goltverify must not run for a hard-link target");
  assert.equal(fs.readFileSync(source, "utf8"), wrapper);
  assert.equal(fs.readFileSync(target, "utf8"), wrapper);
});

test("adoptCandidate refuses a target that names or aliases fixtures before running the CLI", async (t) => {
  const directory = tempDirectory(t);
  const cliDirectory = fakeCliDirectory(t);
  const source = path.join(directory, "spec.json");
  const fixtures = path.join(directory, "fixtures.json");
  const fixturesDirectory = path.join(directory, "fixtures");
  const inputPath = path.join(directory, "input.json");
  fs.writeFileSync(source, "[]", "utf8");
  fs.writeFileSync(fixtures, "[]\n", "utf8");
  fs.mkdirSync(fixturesDirectory);
  fs.writeFileSync(path.join(fixturesDirectory, "one.json"), "{}\n", "utf8");
  fs.writeFileSync(inputPath, '{"a":1}\n', "utf8");
  const runner = fakeRunner();
  const report = optimizeReport();

  const hardLinked = path.join(directory, "fixtures-link.json");
  const fixturesAliases = [fixtures, path.join(directory, ".", "fixtures.json")];
  if (hardLink(t, fixtures, hardLinked)) {
    fixturesAliases.push(hardLinked);
  }
  for (const targetPath of fixturesAliases) {
    await assert.rejects(
      () =>
        adoptCandidate({
          mode: "optimize",
          sourcePath: source,
          fixturesSource: { kind: "path", path: fixtures },
          targetPath,
          report,
          cliDirectory,
          runCommand: runner.run,
        }),
      (err) => err instanceof AdoptionError && err.code === "overwrite-fixtures"
    );
  }

  await assert.rejects(
    () =>
      adoptCandidate({
        mode: "optimize",
        sourcePath: source,
        fixturesSource: { kind: "path", path: fixturesDirectory },
        targetPath: path.join(fixturesDirectory, "candidate.json"),
        report,
        cliDirectory,
        runCommand: runner.run,
      }),
    (err) => err instanceof AdoptionError && err.code === "overwrite-fixtures"
  );

  await assert.rejects(
    () =>
      adoptCandidate({
        mode: "optimize",
        sourcePath: source,
        fixturesSource: { kind: "input-file", inputPath },
        targetPath: inputPath,
        report,
        cliDirectory,
        runCommand: runner.run,
      }),
    (err) => err instanceof AdoptionError && err.code === "overwrite-fixtures"
  );

  assert.equal(runner.calls.length, 0, "fixtures protection happens before the CLI is started");
  assert.equal(fs.readFileSync(fixtures, "utf8"), "[]\n");
  assert.equal(fs.readFileSync(inputPath, "utf8"), '{"a":1}\n');
  assert.equal(fs.readFileSync(path.join(fixturesDirectory, "one.json"), "utf8"), "{}\n");
});

test("adoptCandidate writes through goltverify -out and surfaces CLI failures", async (t) => {
  const directory = tempDirectory(t);
  const cliDirectory = fakeCliDirectory(t);
  const source = path.join(directory, "spec.json");
  const fixtures = path.join(directory, "fixtures.json");
  const target = path.join(directory, "spec.optimized.json");
  fs.writeFileSync(source, "[]", "utf8");
  fs.writeFileSync(fixtures, "[]", "utf8");

  const runner = fakeRunner();
  const written = await adoptCandidate({
    mode: "optimize",
    sourcePath: source,
    fixturesPath: fixtures,
    targetPath: target,
    report: optimizeReport(),
    cliDirectory,
    runCommand: runner.run,
  });
  assert.equal(written.targetPath, path.resolve(target));
  assert.equal(written.mode, "optimize");
  assert.equal(written.gate.allowed, true);
  assert.equal(written.gate.fixtures, 2);
  assert.equal(written.tool.version, "0.8.0");
  assert.equal(fs.readFileSync(target, "utf8"), "candidate\n");
  assert.equal(fs.readFileSync(source, "utf8"), "[]");

  const candidateCall = runner.calls.find((call) => call.args.includes("-optimize"));
  assert.ok(candidateCall, "goltverify -optimize should have been called");
  assert.deepEqual(candidateCall.args, [
    "-optimize",
    "-spec",
    path.resolve(source),
    "-fixtures",
    path.resolve(fixtures),
    "-expect-before-hash",
    "before-hash",
    "-expect-after-hash",
    "after-hash",
    "-expect-fixtures-hash",
    "fixtures-hash",
    "-out",
    path.resolve(target),
    "-error-format",
    "json",
  ]);

  const failing = fakeRunner({
    write: false,
    result: {
      exitCode: 1,
      stdout: "{}",
      stderr: JSON.stringify({ error: { code: "unverified-candidate", message: "gate changed" } }),
    },
  });
  const failedTarget = path.join(directory, "failed.json");
  await assert.rejects(
    () =>
      adoptCandidate({
        mode: "lift",
        sourcePath: source,
        fixturesPath: fixtures,
        targetPath: failedTarget,
        report: liftReport(),
        cliDirectory,
        runCommand: failing.run,
      }),
    (err) => err.code === "unverified-candidate" && /gate changed/.test(err.message)
  );
  assert.equal(fs.existsSync(failedTarget), false);

  const silent = fakeRunner({ write: false });
  await assert.rejects(
    () =>
      adoptCandidate({
        mode: "optimize",
        sourcePath: source,
        fixturesPath: fixtures,
        targetPath: failedTarget,
        report: optimizeReport(),
        cliDirectory,
        runCommand: silent.run,
      }),
    (err) => err instanceof AdoptionError && err.code === "candidate-not-written"
  );
});

test("adoptCandidate writes the target only after the fresh candidate matches the preview", async (t) => {
  const directory = tempDirectory(t);
  const cliDirectory = fakeCliDirectory(t);
  const source = path.join(directory, "spec.json");
  const fixtures = path.join(directory, "fixtures.json");
  const target = path.join(directory, "spec.optimized.json");
  fs.writeFileSync(source, "[]", "utf8");
  fs.writeFileSync(fixtures, "[]", "utf8");

  const runner = fakeRunner({ candidateText: "candidate\n" });
  const written = await adoptCandidate({
    mode: "optimize",
    sourcePath: source,
    fixturesPath: fixtures,
    targetPath: target,
    expectedCandidateText: "candidate\n",
    report: optimizeReport(),
    cliDirectory,
    runCommand: runner.run,
  });
  assert.equal(written.targetPath, path.resolve(target));
  assert.equal(written.tool.version, "0.8.0");
  assert.equal(fs.readFileSync(target, "utf8"), "candidate\n");

  const candidateCalls = runner.calls.filter((call) => call.args.includes("-optimize"));
  assert.equal(candidateCalls.length, 2, "confirmation checks the candidate before it writes the target");
  const verificationOut = candidateCalls[0].args[candidateCalls[0].args.indexOf("-out") + 1];
  assert.notEqual(path.resolve(verificationOut), path.resolve(target));
  assert.equal(fs.existsSync(path.dirname(verificationOut)), false, "temporary verification output is removed");
  const writeOut = candidateCalls[1].args[candidateCalls[1].args.indexOf("-out") + 1];
  assert.equal(path.resolve(writeOut), path.resolve(target));
  assert.equal(
    runner.calls.filter((call) => call.args.includes("-version")).length,
    1,
    "the CLI version is checked once per confirmation"
  );
});

test("adoptCandidate refuses a candidate that differs from the confirmed preview", async (t) => {
  const directory = tempDirectory(t);
  const cliDirectory = fakeCliDirectory(t);
  const source = path.join(directory, "spec.json");
  const fixtures = path.join(directory, "fixtures.json");
  const target = path.join(directory, "candidate.json");
  const existing = path.join(directory, "existing.json");
  fs.writeFileSync(source, "[]", "utf8");
  fs.writeFileSync(fixtures, "[]", "utf8");
  fs.writeFileSync(existing, "keep me\n", "utf8");

  const changed = fakeRunner({ candidateText: "changed\n" });
  for (const targetPath of [target, existing]) {
    await assert.rejects(
      () =>
        adoptCandidate({
          mode: "optimize",
          sourcePath: source,
          fixturesPath: fixtures,
          targetPath,
          expectedCandidateText: "previewed\n",
          report: optimizeReport(),
          cliDirectory,
          runCommand: changed.run,
        }),
      (err) =>
        err instanceof AdoptionError &&
        err.code === "candidate-changed" &&
        /preview the candidate again/i.test(err.message)
    );
  }
  assert.equal(fs.existsSync(target), false);
  assert.equal(fs.readFileSync(existing, "utf8"), "keep me\n", "an existing target is not overwritten");
  assert.equal(fs.readFileSync(source, "utf8"), "[]");
  assert.equal(fs.readFileSync(fixtures, "utf8"), "[]");

  const candidateCalls = changed.calls.filter((call) => call.args.includes("-optimize"));
  assert.equal(candidateCalls.length, 2);
  for (const call of candidateCalls) {
    const outPath = call.args[call.args.indexOf("-out") + 1];
    assert.notEqual(path.resolve(outPath), path.resolve(target));
    assert.equal(fs.existsSync(path.dirname(outPath)), false, "temporary candidate output is removed");
  }
});

test("adoptCandidate rejects a target whose written bytes differ from the preview", async (t) => {
  const directory = tempDirectory(t);
  const cliDirectory = fakeCliDirectory(t);
  const source = path.join(directory, "spec.json");
  const fixtures = path.join(directory, "fixtures.json");
  const target = path.join(directory, "candidate.json");
  fs.writeFileSync(source, "[]", "utf8");
  fs.writeFileSync(fixtures, "[]", "utf8");

  const calls = [];
  let candidateRuns = 0;
  const racingRun = async (command, args) => {
    calls.push([...args]);
    if (args.length === 1 && args[0] === "-version") {
      return { command, args: [...args], exitCode: 0, stdout: `${command} 0.8.0\n`, stderr: "" };
    }
    if (args.includes("-optimize")) {
      candidateRuns += 1;
      const outputPath = args[args.indexOf("-out") + 1];
      fs.writeFileSync(outputPath, candidateRuns === 1 ? "previewed\n" : "written later\n", "utf8");
    }
    return { command, args: [...args], exitCode: 0, stdout: "{}", stderr: "" };
  };

  await assert.rejects(
    () =>
      adoptCandidate({
        mode: "optimize",
        sourcePath: source,
        fixturesPath: fixtures,
        targetPath: target,
        expectedCandidateText: "previewed\n",
        report: optimizeReport(),
        cliDirectory,
        runCommand: racingRun,
      }),
    (err) =>
      err instanceof AdoptionError &&
      err.code === "candidate-changed" &&
      /does not match the preview/i.test(err.message) &&
      /left at/i.test(err.message) &&
      /preview the candidate again/i.test(err.message) &&
      err.targetPath === path.resolve(target)
  );
  assert.equal(candidateRuns, 2);
  assert.equal(fs.readFileSync(target, "utf8"), "written later\n", "the mismatched file is retained only with an explicit error");
  assert.equal(fs.readFileSync(source, "utf8"), "[]");
  assert.equal(fs.readFileSync(fixtures, "utf8"), "[]");
  const candidateCalls = calls.filter((args) => args.includes("-optimize"));
  const writeOut = candidateCalls[1][candidateCalls[1].indexOf("-out") + 1];
  assert.equal(path.resolve(writeOut), path.resolve(target));
});

test("previewCandidate returns exact CLI bytes and a token-preserving diff without writing files", async (t) => {
  const directory = tempDirectory(t);
  const cliDirectory = fakeCliDirectory(t);
  const source = path.join(directory, "spec.json");
  const fixtures = path.join(directory, "fixtures.json");
  const beforeText = '{\n  "big": 9007199254740993,\n  "ratio": 1.0,\n  "b": "old"\n}\n';
  const candidateText = '{"big":9007199254740993,"ratio":1.0,"b":"new"}\n';
  fs.writeFileSync(source, beforeText, "utf8");
  fs.writeFileSync(fixtures, "[]", "utf8");
  const runner = fakeRunner({ candidateText });

  const preview = await previewCandidate({
    mode: "optimize",
    sourcePath: source,
    fixturesPath: fixtures,
    report: optimizeReport(),
    cliDirectory,
    runCommand: runner.run,
  });

  assert.equal(preview.mode, "optimize");
  assert.equal(preview.gate.allowed, true);
  assert.equal(preview.tool.version, "0.8.0");
  assert.equal(preview.beforeText, beforeText);
  assert.equal(preview.candidateText, candidateText);
  assert.equal(preview.beforePretty.includes('"big": 9007199254740993'), true);
  assert.equal(preview.afterPretty.includes('"big": 9007199254740993'), true);
  assert.equal(preview.afterPretty.includes('"ratio": 1.0'), true);
  assert.equal(preview.afterPretty.includes('"b": "new"'), true);
  assert.deepEqual(preview.changes, [
    { path: "$.b", kind: "changed", before: '"old"', after: '"new"' },
  ]);
  assert.equal(preview.lineDiff.some((line) => line.kind === "remove" && line.text.includes('"b": "old"')), true);
  assert.equal(preview.lineDiff.some((line) => line.kind === "add" && line.text.includes('"b": "new"')), true);
  const candidateCall = runner.calls.find((call) => call.args.includes("-optimize"));
  assert.ok(candidateCall, "goltverify -optimize should have been called");
  const outPath = candidateCall.args[candidateCall.args.indexOf("-out") + 1];
  assert.notEqual(path.resolve(outPath), path.resolve(source));
  assert.equal(fs.existsSync(path.dirname(outPath)), false, "the temporary preview directory is removed");
  assert.equal(fs.readFileSync(source, "utf8"), beforeText);
  assert.equal(fs.readFileSync(fixtures, "utf8"), "[]");
  assert.deepEqual(fs.readdirSync(directory).sort(), ["fixtures.json", "spec.json"]);
});

test("previewCandidate refuses blocked reports, lift adoption blocks and incomplete reports without running the CLI", async (t) => {
  const directory = tempDirectory(t);
  const cliDirectory = fakeCliDirectory(t);
  const source = path.join(directory, "spec.json");
  const fixtures = path.join(directory, "fixtures.json");
  fs.writeFileSync(source, "[]", "utf8");
  fs.writeFileSync(fixtures, "[]", "utf8");
  const runner = fakeRunner();
  const base = { sourcePath: source, fixturesPath: fixtures, cliDirectory, runCommand: runner.run };

  await assert.rejects(
    () => previewCandidate({ ...base, mode: "optimize", report: optimizeReport({ gate: "unverified", fixtures: 0 }) }),
    (err) =>
      err instanceof AdoptionError &&
      err.code === "adoption-blocked" &&
      err.reasons.map((item) => item.code).join(",") === "no-fixtures"
  );
  await assert.rejects(
    () =>
      previewCandidate({
        ...base,
        mode: "lift",
        report: liftReport({ adoptionBlock: { code: "placeholder-container-seeding", reason: "known difference" } }),
      }),
    (err) =>
      err instanceof AdoptionError &&
      err.code === "adoption-blocked" &&
      err.reasons.map((item) => item.code).join(",") === "adoption-block"
  );

  const incompleteVerification = optimizeReport();
  incompleteVerification.verification.results = incompleteVerification.verification.results.slice(0, 1);
  await assert.rejects(
    () => previewCandidate({ ...base, mode: "optimize", report: incompleteVerification }),
    (err) =>
      err instanceof AdoptionError &&
      err.code === "adoption-blocked" &&
      err.reasons.map((item) => item.code).join(",") === "incomplete-verification"
  );

  const missingSchema = optimizeReport();
  delete missingSchema.schemaVersion;
  await assert.rejects(
    () => previewCandidate({ ...base, mode: "optimize", report: missingSchema }),
    (err) =>
      err instanceof AdoptionError &&
      err.code === "adoption-blocked" &&
      err.reasons.map((item) => item.code).join(",") === "incomplete-report"
  );

  assert.equal(runner.calls.length, 0, "no CLI process runs for a blocked preview");
  assert.deepEqual(fs.readdirSync(directory).sort(), ["fixtures.json", "spec.json"]);
  assert.equal(fs.readFileSync(source, "utf8"), "[]");
  assert.equal(fs.readFileSync(fixtures, "utf8"), "[]");
});

test("previewCandidate and adoptCandidate require an existing fixture source before any CLI call", async (t) => {
  const directory = tempDirectory(t);
  const cliDirectory = fakeCliDirectory(t);
  const source = path.join(directory, "spec.json");
  const fixtures = path.join(directory, "fixtures.json");
  const target = path.join(directory, "candidate.json");
  fs.writeFileSync(source, "[]", "utf8");
  fs.writeFileSync(fixtures, "[]", "utf8");
  const runner = fakeRunner();
  const report = optimizeReport();

  assert.deepEqual(ensureFixturesSource({ kind: "path", path: fixtures }), { kind: "path", path: fixtures });

  await assert.rejects(
    () => previewCandidate({ mode: "optimize", sourcePath: source, report, cliDirectory, runCommand: runner.run }),
    (err) => err instanceof AdoptionError && err.code === "missing-fixtures"
  );
  await assert.rejects(
    () =>
      previewCandidate({
        mode: "optimize",
        sourcePath: source,
        fixturesPath: path.join(directory, "missing.json"),
        report,
        cliDirectory,
        runCommand: runner.run,
      }),
    (err) => err instanceof AdoptionError && err.code === "fixtures-not-found"
  );
  await assert.rejects(
    () =>
      adoptCandidate({
        mode: "optimize",
        sourcePath: source,
        targetPath: target,
        report,
        cliDirectory,
        runCommand: runner.run,
      }),
    (err) => err instanceof AdoptionError && err.code === "missing-fixtures"
  );
  await assert.rejects(
    () =>
      adoptCandidate({
        mode: "optimize",
        sourcePath: source,
        fixturesPath: path.join(directory, "missing.json"),
        targetPath: target,
        report,
        cliDirectory,
        runCommand: runner.run,
      }),
    (err) => err instanceof AdoptionError && err.code === "fixtures-not-found"
  );

  fs.rmSync(fixtures);
  await assert.rejects(
    () => previewCandidate({ mode: "optimize", sourcePath: source, fixturesPath: fixtures, report, cliDirectory, runCommand: runner.run }),
    (err) => err instanceof AdoptionError && err.code === "fixtures-not-found"
  );

  assert.equal(runner.calls.length, 0, "fixture checks happen before the CLI is started");
  assert.equal(fs.existsSync(target), false);
  assert.equal(fs.readFileSync(source, "utf8"), "[]");
});

test("adoptCandidate refuses incomplete reports before writing anything", async (t) => {
  const directory = tempDirectory(t);
  const cliDirectory = fakeCliDirectory(t);
  const source = path.join(directory, "spec.json");
  const fixtures = path.join(directory, "fixtures.json");
  const target = path.join(directory, "candidate.json");
  fs.writeFileSync(source, "[]", "utf8");
  fs.writeFileSync(fixtures, "[]", "utf8");
  const runner = fakeRunner();
  const report = optimizeReport();
  report.verification.results = [];

  await assert.rejects(
    () =>
      adoptCandidate({
        mode: "optimize",
        sourcePath: source,
        fixturesPath: fixtures,
        targetPath: target,
        report,
        cliDirectory,
        runCommand: runner.run,
      }),
    (err) =>
      err instanceof AdoptionError &&
      err.code === "adoption-blocked" &&
      err.reasons.map((item) => item.code).includes("incomplete-verification")
  );
  assert.equal(runner.calls.length, 0);
  assert.equal(fs.existsSync(target), false);
  assert.equal(fs.readFileSync(source, "utf8"), "[]");
  assert.equal(fs.readFileSync(fixtures, "utf8"), "[]");
});

test("previewCandidate cleans up its temporary output on CLI failure", async (t) => {
  const directory = tempDirectory(t);
  const cliDirectory = fakeCliDirectory(t);
  const source = path.join(directory, "spec.json");
  const fixtures = path.join(directory, "fixtures.json");
  fs.writeFileSync(source, "[]", "utf8");
  fs.writeFileSync(fixtures, "[]", "utf8");

  const failing = fakeRunner({
    write: false,
    result: {
      exitCode: 1,
      stdout: "{}",
      stderr: JSON.stringify({ error: { code: "unverified-candidate", message: "gate changed" } }),
    },
  });
  await assert.rejects(
    () =>
      previewCandidate({
        mode: "optimize",
        sourcePath: source,
        fixturesPath: fixtures,
        report: optimizeReport(),
        cliDirectory,
        runCommand: failing.run,
      }),
    (err) => err.code === "unverified-candidate" && /gate changed/.test(err.message)
  );
  const failedCall = failing.calls.find((call) => call.args.includes("-optimize"));
  assert.ok(failedCall);
  const failedOut = failedCall.args[failedCall.args.indexOf("-out") + 1];
  assert.equal(fs.existsSync(path.dirname(failedOut)), false, "temporary preview output is removed after failure");

  const silent = fakeRunner({ write: false });
  await assert.rejects(
    () =>
      previewCandidate({
        mode: "optimize",
        sourcePath: source,
        fixturesPath: fixtures,
        report: optimizeReport(),
        cliDirectory,
        runCommand: silent.run,
      }),
    (err) => err instanceof AdoptionError && err.code === "candidate-not-written"
  );
  const silentCall = silent.calls.find((call) => call.args.includes("-optimize"));
  const silentOut = silentCall.args[silentCall.args.indexOf("-out") + 1];
  assert.equal(fs.existsSync(path.dirname(silentOut)), false);
  assert.deepEqual(fs.readdirSync(directory).sort(), ["fixtures.json", "spec.json"]);
  assert.equal(fs.readFileSync(source, "utf8"), "[]");
});

test("previewCandidate compares the raw conversionRules of a wrapped spec without modifying the wrapper", async (t) => {
  const directory = tempDirectory(t);
  const cliDirectory = fakeCliDirectory(t);
  const source = path.join(directory, "rule.json");
  const fixtures = path.join(directory, "fixtures.json");
  const wrapperText = '{\n  "ruleSetId": "demo",\n  "conversionRules": [{"operation":"shift","spec":{"a":"b"}}]\n}\n';
  const candidateText = '[{"operation":"shift","spec":{"a":"c"}}]\n';
  fs.writeFileSync(source, wrapperText, "utf8");
  fs.writeFileSync(fixtures, "[]", "utf8");

  const preview = await previewCandidate({
    mode: "optimize",
    sourcePath: source,
    fixturesPath: fixtures,
    report: optimizeReport(),
    cliDirectory,
    runCommand: fakeRunner({ candidateText }).run,
  });

  assert.equal(preview.beforeText, '[{"operation":"shift","spec":{"a":"b"}}]\n');
  assert.equal(preview.candidateText, candidateText);
  assert.equal(
    preview.changes.some(
      (change) => change.path === "$[0].spec.a" && change.before === '"b"' && change.after === '"c"'
    ),
    true
  );
  assert.equal(fs.readFileSync(source, "utf8"), wrapperText);
  assert.deepEqual(fs.readdirSync(directory).sort(), ["fixtures.json", "rule.json"]);
});

test("optimize and lift gates require canonical hashes for preview identity", () => {
  const missingBefore = evaluateOptimizeGate(
    optimizeReport({ hashes: { beforeHash: "", afterHash: "after-hash", fixturesHash: "fixtures-hash" } })
  );
  assert.equal(missingBefore.allowed, false);
  assert.deepEqual(missingBefore.reasons.map((item) => item.code), ["missing-hashes"]);
  assert.match(missingBefore.reasons[0].message, /canonical beforeHash, afterHash and fixturesHash/);

  const missingLift = evaluateLiftGate(liftReport({ hashes: { beforeHash: "before-hash", afterHash: "", fixturesHash: "" } }));
  assert.equal(missingLift.allowed, false);
  assert.deepEqual(missingLift.reasons.map((item) => item.code), ["missing-hashes"]);

  const base = optimizeReport();
  delete base.verification.fixturesHash;
  assert.deepEqual(
    evaluateOptimizeGate(base).reasons.map((item) => item.code),
    ["missing-hashes"],
    "a report that predates canonical hashes cannot be previewed"
  );
});

test("previewCandidate and adoptCandidate refuse reports without canonical hashes before running the CLI", async (t) => {
  const directory = tempDirectory(t);
  const cliDirectory = fakeCliDirectory(t);
  const source = path.join(directory, "spec.json");
  const fixtures = path.join(directory, "fixtures.json");
  const target = path.join(directory, "candidate.json");
  fs.writeFileSync(source, "[]", "utf8");
  fs.writeFileSync(fixtures, "[]", "utf8");
  const runner = fakeRunner();
  const base = { sourcePath: source, fixturesPath: fixtures, cliDirectory, runCommand: runner.run };
  const noHashes = { beforeHash: "before-hash", afterHash: "after-hash", fixturesHash: "" };

  await assert.rejects(
    () => previewCandidate({ ...base, mode: "optimize", report: optimizeReport({ hashes: noHashes }) }),
    (err) =>
      err instanceof AdoptionError &&
      err.code === "adoption-blocked" &&
      err.reasons.map((item) => item.code).join(",") === "missing-hashes"
  );
  await assert.rejects(
    () => previewCandidate({ ...base, mode: "lift", report: liftReport({ hashes: { beforeHash: "" } }) }),
    (err) =>
      err instanceof AdoptionError &&
      err.code === "adoption-blocked" &&
      err.reasons.map((item) => item.code).join(",") === "missing-hashes"
  );
  await assert.rejects(
    () =>
      adoptCandidate({
        ...base,
        mode: "optimize",
        targetPath: target,
        report: optimizeReport({ hashes: noHashes }),
      }),
    (err) =>
      err instanceof AdoptionError &&
      err.code === "adoption-blocked" &&
      err.reasons.map((item) => item.code).join(",") === "missing-hashes"
  );

  assert.equal(runner.calls.length, 0, "a report without canonical hashes never reaches goltverify");
  assert.equal(fs.existsSync(target), false);
  assert.equal(fs.readFileSync(source, "utf8"), "[]");
  assert.equal(fs.readFileSync(fixtures, "utf8"), "[]");
});

test("previewCandidate guards goltverify with the report hashes and returns the diff limits", async (t) => {
  const directory = tempDirectory(t);
  const cliDirectory = fakeCliDirectory(t);
  const source = path.join(directory, "spec.json");
  const fixtures = path.join(directory, "fixtures.json");
  const candidateText = '[{"operation":"shift","spec":{"a":"c"}}]\n';
  fs.writeFileSync(source, '[{"operation":"shift","spec":{"a":"b"}}]\n', "utf8");
  fs.writeFileSync(fixtures, "[]", "utf8");
  const runner = fakeRunner({ candidateText });

  const preview = await previewCandidate({
    mode: "optimize",
    sourcePath: source,
    fixturesPath: fixtures,
    report: optimizeReport({ hashes: { beforeHash: "report-before", afterHash: "report-after", fixturesHash: "report-fixtures" } }),
    cliDirectory,
    runCommand: runner.run,
  });

  assert.deepEqual(preview.hashes, {
    beforeHash: "report-before",
    afterHash: "report-after",
    fixturesHash: "report-fixtures",
  });
  assert.equal(preview.wrapped, false);
  assert.equal(preview.lineDiffFallback, false);
  assert.equal(preview.lineDiffCellLimit, 4000000);

  const candidateCall = runner.calls.find((call) => call.args.includes("-optimize"));
  assert.ok(candidateCall);
  assert.equal(candidateCall.args[candidateCall.args.indexOf("-expect-before-hash") + 1], "report-before");
  assert.equal(candidateCall.args[candidateCall.args.indexOf("-expect-after-hash") + 1], "report-after");
  assert.equal(candidateCall.args[candidateCall.args.indexOf("-expect-fixtures-hash") + 1], "report-fixtures");
  assert.deepEqual(candidateCall.args.slice(-2), ["-error-format", "json"]);
  const outPath = candidateCall.args[candidateCall.args.indexOf("-out") + 1];
  assert.notEqual(path.resolve(outPath), path.resolve(source));
  assert.equal(fs.existsSync(path.dirname(outPath)), false, "the temporary preview directory is removed");
  assert.deepEqual(fs.readdirSync(directory).sort(), ["fixtures.json", "spec.json"]);
});

test("previewCandidate rejects duplicate object keys in the source or candidate without leaving files", async (t) => {
  const directory = tempDirectory(t);
  const cliDirectory = fakeCliDirectory(t);
  const source = path.join(directory, "spec.json");
  const fixtures = path.join(directory, "fixtures.json");
  const validSpec = '[{"operation":"shift","spec":{"a":"b"}}]\n';
  const duplicateSpec = '[{"operation":"shift","spec":{"a":"b"},"spec":{"a":"c"}}]\n';
  fs.writeFileSync(fixtures, "[]", "utf8");

  for (const [label, sourceText, runner] of [
    ["source", duplicateSpec, fakeRunner({ candidateText: validSpec })],
    ["candidate", validSpec, fakeRunner({ candidateText: duplicateSpec })],
  ]) {
    fs.writeFileSync(source, sourceText, "utf8");
    await assert.rejects(
      () =>
        previewCandidate({
          mode: "optimize",
          sourcePath: source,
          fixturesPath: fixtures,
          report: optimizeReport(),
          cliDirectory,
          runCommand: runner.run,
        }),
      (err) => {
        assert.equal(err instanceof AdoptionError, true, `${label} must reject with an AdoptionError`);
        assert.equal(err.code, "duplicate-key");
        assert.match(err.message, /Duplicate object member name "spec" at \$\[0\]\.spec \(offset \d+; first defined at offset \d+\)\./);
        assert.match(err.message, /Rename or remove the duplicate member/);
        return true;
      }
    );
    const candidateCall = runner.calls.find((call) => call.args.includes("-optimize"));
    assert.ok(candidateCall);
    const outPath = candidateCall.args[candidateCall.args.indexOf("-out") + 1];
    assert.equal(fs.existsSync(path.dirname(outPath)), false, `${label}: temporary preview output is removed`);
    assert.equal(fs.readFileSync(source, "utf8"), sourceText);
    assert.equal(fs.readFileSync(fixtures, "utf8"), "[]");
    assert.deepEqual(fs.readdirSync(directory).sort(), ["fixtures.json", "spec.json"]);
  }
});

test("previewCandidate and adoptCandidate surface a stale-preview CLI error without writing", async (t) => {
  const directory = tempDirectory(t);
  const cliDirectory = fakeCliDirectory(t);
  const source = path.join(directory, "spec.json");
  const fixtures = path.join(directory, "fixtures.json");
  const target = path.join(directory, "candidate.json");
  fs.writeFileSync(source, "[]", "utf8");
  fs.writeFileSync(fixtures, "[]", "utf8");
  const staleResult = {
    exitCode: 1,
    stdout: "{}",
    stderr: JSON.stringify({
      error: {
        code: "stale-preview",
        message: "stale preview: -expect-before-hash does not match the compared program or fixtures; rerun the comparison and preview the candidate again",
      },
    }),
  };

  const previewRunner = fakeRunner({ write: false, result: staleResult });
  await assert.rejects(
    () =>
      previewCandidate({
        mode: "optimize",
        sourcePath: source,
        fixturesPath: fixtures,
        report: optimizeReport(),
        cliDirectory,
        runCommand: previewRunner.run,
      }),
    (err) => err.code === "stale-preview" && /stale preview/.test(err.message)
  );
  const previewCall = previewRunner.calls.find((call) => call.args.includes("-optimize"));
  assert.ok(previewCall);
  const previewOut = previewCall.args[previewCall.args.indexOf("-out") + 1];
  assert.equal(fs.existsSync(path.dirname(previewOut)), false, "the temporary preview directory is removed after a stale error");

  const adoptRunner = fakeRunner({ write: false, result: staleResult });
  await assert.rejects(
    () =>
      adoptCandidate({
        mode: "optimize",
        sourcePath: source,
        fixturesPath: fixtures,
        targetPath: target,
        expectedCandidateText: "previewed\n",
        report: optimizeReport(),
        cliDirectory,
        runCommand: adoptRunner.run,
      }),
    (err) => err.code === "stale-preview" && /stale preview/.test(err.message)
  );
  const adoptCall = adoptRunner.calls.find((call) => call.args.includes("-optimize"));
  assert.ok(adoptCall);
  const adoptOut = adoptCall.args[adoptCall.args.indexOf("-out") + 1];
  assert.notEqual(path.resolve(adoptOut), path.resolve(target));
  assert.equal(fs.existsSync(path.dirname(adoptOut)), false, "the temporary confirmation directory is removed");
  assert.equal(fs.existsSync(target), false, "a stale candidate is never written to the target");
  assert.equal(fs.readFileSync(source, "utf8"), "[]");
  assert.equal(fs.readFileSync(fixtures, "utf8"), "[]");
});
