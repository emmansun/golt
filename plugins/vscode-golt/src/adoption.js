"use strict";

const fs = require("node:fs");
const path = require("node:path");

const { CliError, checkCommand, cliErrorFromResult, runCommand } = require("./cli");
const { fixturesSourceFromOptions } = require("./discovery");
const { stageFixtureSource, stageSpecFile } = require("./wrapper");

class AdoptionError extends Error {
  constructor(code, message, details = {}) {
    super(message);
    this.name = "AdoptionError";
    this.code = code;
    Object.assign(this, details);
  }
}

function reason(code, message) {
  return { code, message };
}

function verificationGate(report) {
  const verification = report && report.verification;
  return {
    hasVerification: Boolean(verification && typeof verification === "object"),
    gate: verification && typeof verification.gate === "string" ? verification.gate : "unreported",
    fixtures: verification && Number.isInteger(verification.fixtures) ? verification.fixtures : 0,
  };
}

function commonVerificationReasons(verification) {
  if (!verification.hasVerification) {
    return [reason("missing-verification", "The report did not include fixture verification.")];
  }
  if (verification.fixtures <= 0) {
    return [reason("no-fixtures", "No fixtures were supplied; the comparison is unverified and adoption is blocked.")];
  }
  if (verification.gate !== "verified") {
    return [reason("gate-not-verified", `Fixture verification gate is "${verification.gate}", not "verified".`)];
  }
  return [];
}

function hasCandidate(proposal) {
  return Boolean(proposal && proposal.candidate !== undefined && proposal.candidate !== null);
}

function evaluateOptimizeGate(report) {
  const proposal = report && report.proposal;
  const verification = verificationGate(report);
  const reasons = [];
  if (!proposal || typeof proposal !== "object") {
    reasons.push(reason("missing-proposal", "The report did not include an optimize proposal."));
  } else if (!hasCandidate(proposal)) {
    reasons.push(reason("no-candidate", "No optimizer pass applied a rewrite; there is no candidate to adopt."));
  }
  reasons.push(...commonVerificationReasons(verification));
  return {
    allowed: reasons.length === 0,
    reasons,
    gate: verification.gate,
    fixtures: verification.fixtures,
    hasCandidate: hasCandidate(proposal),
  };
}

function evaluateLiftGate(report) {
  const proposal = report && report.proposal;
  const verification = verificationGate(report);
  const reasons = [];
  if (!proposal || typeof proposal !== "object") {
    reasons.push(reason("missing-proposal", "The report did not include a lift proposal."));
  } else {
    if (proposal.liftable !== true) {
      reasons.push(reason("not-liftable", "The spec is not liftable; every step must lift with no rejection."));
    }
    if (!hasCandidate(proposal)) {
      reasons.push(reason("no-candidate", "The lift did not produce a candidate mapping table."));
    }
    if (proposal.adoptionBlock) {
      reasons.push(
        reason(
          "adoption-block",
          `Adoption is blocked [${proposal.adoptionBlock.code}]: ${proposal.adoptionBlock.reason}`
        )
      );
    }
  }
  reasons.push(...commonVerificationReasons(verification));
  return {
    allowed: reasons.length === 0,
    reasons,
    gate: verification.gate,
    fixtures: verification.fixtures,
    hasCandidate: hasCandidate(proposal),
    adoptionBlock: proposal && proposal.adoptionBlock ? proposal.adoptionBlock : null,
  };
}

function realpathOrNull(fsImpl, value) {
  try {
    return fsImpl.realpathSync(value);
  } catch {
    return null;
  }
}

function pathKey(value, platform) {
  return platform === "win32" ? value.toLowerCase() : value;
}

function sameFileIdentity(first, second) {
  if (!first || !second) {
    return false;
  }
  if (first.dev === undefined || first.ino === undefined || second.dev === undefined || second.ino === undefined) {
    return false;
  }
  // Some filesystems do not report a usable inode and return zero for every
  // file; treating two such zeroes as equal would reject unrelated targets.
  if (first.ino === 0 || first.ino === 0n) {
    return false;
  }
  return first.dev === second.dev && first.ino === second.ino;
}

function ensureSafeTargetPath(sourcePath, targetPath, options = {}) {
  if (!sourcePath || !targetPath) {
    throw new AdoptionError("invalid-path", "Both the source and target paths are required.");
  }
  const fsImpl = options.fs || fs;
  const platform = options.platform || process.platform;
  const sourceAbs = path.resolve(sourcePath);
  const targetAbs = path.resolve(targetPath);
  const sourceReal = realpathOrNull(fsImpl, sourceAbs);
  if (!sourceReal) {
    throw new AdoptionError("source-missing", `The source transformation does not exist: ${sourceAbs}`);
  }

  let targetExists = false;
  let targetStat = null;
  try {
    if (fsImpl.existsSync(targetAbs)) {
      targetExists = true;
      targetStat = fsImpl.statSync(targetAbs, { bigint: true });
      if (targetStat.isDirectory()) {
        throw new AdoptionError("target-is-directory", `The candidate target is a directory: ${targetAbs}`);
      }
    }
  } catch (err) {
    if (err instanceof AdoptionError) {
      throw err;
    }
    throw new AdoptionError("target-unreadable", `Cannot inspect the candidate target ${targetAbs}: ${err.message}`);
  }

  if (targetExists) {
    const targetReal = realpathOrNull(fsImpl, targetAbs) || targetAbs;
    if (pathKey(targetReal, platform) === pathKey(sourceReal, platform)) {
      throw new AdoptionError("overwrite-source", "The candidate output must not name the source transformation file.");
    }
    // Path comparison does not catch a hard link: both names resolve to their
    // own path but stat to the same device and inode. A wrapped spec is staged
    // before goltverify runs, so the CLI cannot see that the caller's target
    // aliases the original wrapper; reject it here before any file is staged.
    let sourceStat;
    try {
      sourceStat = fsImpl.statSync(sourceAbs, { bigint: true });
    } catch (err) {
      throw new AdoptionError("source-missing", `Cannot inspect the source transformation ${sourceAbs}: ${err.message}`);
    }
    if (sameFileIdentity(sourceStat, targetStat)) {
      throw new AdoptionError(
        "overwrite-source",
        "The candidate output must not be a hard link to the source transformation file."
      );
    }
    return targetAbs;
  }

  const parent = path.dirname(targetAbs);
  const parentReal = realpathOrNull(fsImpl, parent);
  if (!parentReal) {
    throw new AdoptionError("target-parent-missing", `The candidate output directory does not exist: ${parent}`);
  }
  const resolvedTarget = path.join(parentReal, path.basename(targetAbs));
  if (pathKey(resolvedTarget, platform) === pathKey(sourceReal, platform)) {
    throw new AdoptionError("overwrite-source", "The candidate output must not name the source transformation file.");
  }
  return targetAbs;
}

function candidateArguments(mode, sourcePath, fixturesPath, targetPath) {
  const flag = mode === "optimize" ? "-optimize" : mode === "lift" ? "-lift" : null;
  if (!flag) {
    throw new AdoptionError("invalid-mode", `Unknown candidate mode: ${mode}`);
  }
  const args = [flag, "-spec", sourcePath];
  if (fixturesPath) {
    args.push("-fixtures", path.resolve(fixturesPath));
  }
  args.push("-out", targetPath, "-error-format", "json");
  return args;
}

async function adoptCandidate(options) {
  const { mode, sourcePath, targetPath, report } = options;
  const fixturesSource = fixturesSourceFromOptions(options);
  if (mode !== "optimize" && mode !== "lift") {
    throw new AdoptionError("invalid-mode", `Unknown candidate mode: ${mode}`);
  }
  const gate = mode === "optimize" ? evaluateOptimizeGate(report) : evaluateLiftGate(report);
  if (!gate.allowed) {
    throw new AdoptionError(
      "adoption-blocked",
      `Candidate adoption is blocked: ${gate.reasons.map((item) => item.code).join(", ")}.`,
      { reasons: gate.reasons, gate }
    );
  }

  const sourceAbs = path.resolve(sourcePath);
  const targetAbs = ensureSafeTargetPath(sourceAbs, targetPath, options);
  const run = options.runCommand || runCommand;
  const check = options.checkCommand || checkCommand;
  const tool = options.tool || (await check("goltverify", { ...options, run }));
  const stagedSpec = stageSpecFile(sourceAbs, options);
  let stagedFixtures = null;
  let result;
  try {
    stagedFixtures = stageFixtureSource(fixturesSource, options);
    const args = candidateArguments(mode, stagedSpec.path, stagedFixtures.path, targetAbs);
    result = await run("goltverify", args, { ...options, binary: tool.binary });
  } finally {
    if (stagedFixtures) {
      stagedFixtures.cleanup();
    }
    stagedSpec.cleanup();
  }
  if (result.exitCode !== 0) {
    throw cliErrorFromResult(result, `goltverify ${mode}`);
  }
  const fsImpl = options.fs || fs;
  if (!fsImpl.existsSync(targetAbs)) {
    throw new AdoptionError("candidate-not-written", `goltverify exited successfully but did not write ${targetAbs}.`);
  }
  return {
    targetPath: targetAbs,
    mode,
    gate,
    tool,
  };
}

function suggestCandidatePath(sourcePath, mode) {
  const extension = path.extname(sourcePath);
  const base = extension ? sourcePath.slice(0, -extension.length) : sourcePath;
  const suffix = mode === "optimize" ? ".optimized" : ".lifted";
  return `${base}${suffix}${extension || ".json"}`;
}

module.exports = {
  AdoptionError,
  adoptCandidate,
  candidateArguments,
  ensureSafeTargetPath,
  evaluateLiftGate,
  evaluateOptimizeGate,
  suggestCandidatePath,
};
