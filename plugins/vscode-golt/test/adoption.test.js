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
  ensureSafeTargetPath,
  evaluateLiftGate,
  evaluateOptimizeGate,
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

function optimizeReport({ candidate = [{ operation: "shift", spec: { a: "b" } }], gate = "verified", fixtures = 2 } = {}) {
  const report = {
    schemaVersion: 1,
    proposal: {
      schemaVersion: 1,
      before: { steps: 2, compactBytes: 60 },
      after: { steps: 1, compactBytes: 30 },
      passes: [],
    },
    verification: { schemaVersion: 1, gate, fixtures, results: [] },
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
} = {}) {
  const report = {
    schemaVersion: 1,
    proposal: {
      schemaVersion: 1,
      liftable,
      steps: [],
      metadata: { recoverable: [], unrecoverable: [] },
    },
    verification: { schemaVersion: 1, gate, fixtures, results: [] },
  };
  if (candidate !== null) {
    report.proposal.candidate = candidate;
  }
  if (adoptionBlock) {
    report.proposal.adoptionBlock = adoptionBlock;
  }
  return report;
}

function fakeRunner({ write = true, result = null } = {}) {
  const calls = [];
  const run = async (command, args, options) => {
    calls.push({ command, args: [...args], options });
    if (args.length === 1 && args[0] === "-version") {
      return { command, args: [...args], exitCode: 0, stdout: `${command} 0.7.0\n`, stderr: "" };
    }
    if (result) {
      return { command, args: [...args], ...result };
    }
    const targetIndex = args.indexOf("-out");
    if (write && targetIndex !== -1) {
      fs.writeFileSync(args[targetIndex + 1], "candidate\n", "utf8");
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
  assert.deepEqual(candidateArguments("optimize", source, null, target), [
    "-optimize",
    "-spec",
    source,
    "-out",
    target,
    "-error-format",
    "json",
  ]);
  assert.deepEqual(candidateArguments("lift", source, directory, target), [
    "-lift",
    "-spec",
    source,
    "-fixtures",
    directory,
    "-out",
    target,
    "-error-format",
    "json",
  ]);
  assert.throws(
    () => candidateArguments("review", source, null, target),
    (err) => err instanceof AdoptionError && err.code === "invalid-mode"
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
  assert.equal(written.tool.version, "0.7.0");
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
