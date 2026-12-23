"use strict";

const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");

const { CliError, checkCommand, cliErrorFromResult, runCommand } = require("./cli");
const { diffJson } = require("./diff");
const { fixtureSourcePaths, fixturesSourceFromOptions } = require("./discovery");
const { stageFixtureSource, stageSpecFile } = require("./wrapper");

const REPORT_SCHEMA_VERSION = 1;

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

function reportSchemaReasons(report) {
  if (!report || typeof report !== "object" || Array.isArray(report)) {
    return [reason("incomplete-report", "The verification report is missing or malformed.")];
  }
  if (report.schemaVersion !== REPORT_SCHEMA_VERSION) {
    const actual = report.schemaVersion === undefined ? "missing" : "unsupported";
    return [
      reason(
        "incomplete-report",
        `The report schemaVersion is ${actual}; expected ${REPORT_SCHEMA_VERSION}.`
      ),
    ];
  }
  return [];
}

function verificationGate(report) {
  const verification = report && report.verification;
  const hasVerification = Boolean(
    verification && typeof verification === "object" && !Array.isArray(verification)
  );
  const fixtures = hasVerification && Number.isInteger(verification.fixtures) ? verification.fixtures : 0;
  const results = hasVerification && Array.isArray(verification.results) ? verification.results : null;
  const beforeHash = hasVerification && typeof verification.beforeHash === "string" ? verification.beforeHash : "";
  const afterHash = hasVerification && typeof verification.afterHash === "string" ? verification.afterHash : "";
  const fixturesHash = hasVerification && typeof verification.fixturesHash === "string" ? verification.fixturesHash : "";
  return {
    hasVerification,
    schemaVersion: hasVerification ? verification.schemaVersion : undefined,
    gate: hasVerification && typeof verification.gate === "string" ? verification.gate : "unreported",
    fixtures,
    results,
    resultsComplete: results !== null && results.length === fixtures,
    hashes: { beforeHash, afterHash, fixturesHash },
    hashesComplete: beforeHash !== "" && afterHash !== "" && fixturesHash !== "",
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
  if (verification.schemaVersion !== REPORT_SCHEMA_VERSION || !verification.resultsComplete) {
    return [
      reason(
        "incomplete-verification",
        "The report verification data is incomplete for the reported fixture count."
      ),
    ];
  }
  if (!verification.hashesComplete) {
    return [
      reason(
        "missing-hashes",
        "The report did not include canonical beforeHash, afterHash and fixturesHash values required for preview identity."
      ),
    ];
  }
  return [];
}

// reportHashes returns the canonical hashes of the comparison report that a
// preview and its adoption must match. Raw file-byte hashes are never used.
function reportHashes(report) {
  const verification = verificationGate(report);
  if (!verification.hashesComplete) {
    throw new AdoptionError(
      "missing-hashes",
      "The report did not include canonical beforeHash, afterHash and fixturesHash values required to guard the preview."
    );
  }
  return verification.hashes;
}

function hasCandidate(proposal) {
  return Boolean(proposal && proposal.candidate !== undefined && proposal.candidate !== null);
}

function evaluateOptimizeGate(report) {
  const proposal = report && report.proposal;
  const verification = verificationGate(report);
  const reasons = [...reportSchemaReasons(report)];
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
  const reasons = [...reportSchemaReasons(report)];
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

function isWithinDirectory(candidatePath, directoryPath, platform) {
  const candidateKey = pathKey(candidatePath, platform);
  const directoryKey = pathKey(directoryPath, platform);
  const separator = path.sep.toLowerCase();
  if (candidateKey === directoryKey) {
    return false;
  }
  const prefix = directoryKey.endsWith(separator) ? directoryKey : `${directoryKey}${separator}`;
  return candidateKey.startsWith(prefix);
}

// Fixtures stay read-only just like the source transformation. The CLI only
// checks that -out differs from -spec, so the extension refuses a target that
// names, resolves to, hard-links or lands inside any fixtures path before the
// CLI runs.
function assertNotProtectedTarget(targetPath, targetExists, targetStat, protectedPaths, fsImpl, platform) {
  for (const value of protectedPaths) {
    if (typeof value !== "string" || value.length === 0) {
      continue;
    }
    const protectedAbs = path.resolve(value);
    const protectedReal = realpathOrNull(fsImpl, protectedAbs) || protectedAbs;
    if (pathKey(targetPath, platform) === pathKey(protectedReal, platform)) {
      throw new AdoptionError(
        "overwrite-fixtures",
        `The candidate output must not name or alias a fixtures path: ${protectedAbs}`
      );
    }
    let protectedStat = null;
    try {
      protectedStat = fsImpl.statSync(protectedAbs, { bigint: true });
    } catch {
      protectedStat = null;
    }
    if (targetExists && protectedStat && targetStat && sameFileIdentity(targetStat, protectedStat)) {
      throw new AdoptionError(
        "overwrite-fixtures",
        `The candidate output must not be a hard link to a fixtures path: ${protectedAbs}`
      );
    }
    if (protectedStat && protectedStat.isDirectory() && isWithinDirectory(targetPath, protectedReal, platform)) {
      throw new AdoptionError(
        "overwrite-fixtures",
        `The candidate output must not be inside the fixtures directory: ${protectedAbs}`
      );
    }
  }
}

function ensureSafeTargetPath(sourcePath, targetPath, options = {}) {
  if (!sourcePath || !targetPath) {
    throw new AdoptionError("invalid-path", "Both the source and target paths are required.");
  }
  const fsImpl = options.fs || fs;
  const platform = options.platform || process.platform;
  const protectedPaths = Array.isArray(options.protectedPaths) ? options.protectedPaths : [];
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
    assertNotProtectedTarget(targetReal, true, targetStat, protectedPaths, fsImpl, platform);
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
  assertNotProtectedTarget(resolvedTarget, false, null, protectedPaths, fsImpl, platform);
  return targetAbs;
}

function ensureFixturesSource(fixturesSource, options = {}) {
  const fsImpl = options.fs || fs;
  if (!fixturesSource || typeof fixturesSource !== "object") {
    throw new AdoptionError(
      "missing-fixtures",
      "Candidate verification requires fixtures; the report did not include a fixture source."
    );
  }
  const paths = fixtureSourcePaths(fixturesSource);
  if (paths.length === 0) {
    throw new AdoptionError(
      "missing-fixtures",
      "Candidate verification requires fixtures; the fixture source has no paths."
    );
  }
  for (const value of paths) {
    if (!fsImpl.existsSync(value)) {
      throw new AdoptionError("fixtures-not-found", `The fixtures does not exist: ${value}`);
    }
  }
  return fixturesSource;
}

function prepareCandidate(mode, report) {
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
  return gate;
}

function candidateArguments(mode, sourcePath, fixturesPath, targetPath, hashes) {
  const flag = mode === "optimize" ? "-optimize" : mode === "lift" ? "-lift" : null;
  if (!flag) {
    throw new AdoptionError("invalid-mode", `Unknown candidate mode: ${mode}`);
  }
  if (
    !hashes ||
    typeof hashes !== "object" ||
    typeof hashes.beforeHash !== "string" ||
    hashes.beforeHash === "" ||
    typeof hashes.afterHash !== "string" ||
    hashes.afterHash === "" ||
    typeof hashes.fixturesHash !== "string" ||
    hashes.fixturesHash === ""
  ) {
    throw new AdoptionError(
      "missing-hashes",
      "Candidate commands require the report's canonical beforeHash, afterHash and fixturesHash values."
    );
  }
  const args = [flag, "-spec", sourcePath];
  if (fixturesPath) {
    args.push("-fixtures", path.resolve(fixturesPath));
  }
  args.push(
    "-expect-before-hash",
    hashes.beforeHash,
    "-expect-after-hash",
    hashes.afterHash,
    "-expect-fixtures-hash",
    hashes.fixturesHash
  );
  args.push("-out", targetPath, "-error-format", "json");
  return args;
}

async function executeCandidate({ mode, sourceAbs, fixturesSource, targetPath, hashes, options, readBefore = false }) {
  const run = options.runCommand || runCommand;
  const check = options.checkCommand || checkCommand;
  const fsImpl = options.fs || fs;
  const tool = options.tool || (await check("goltverify", { ...options, run }));
  const stagedSpec = stageSpecFile(sourceAbs, options);
  const wrapped = stagedSpec.wrapped;
  let stagedFixtures = null;
  let beforeText = null;
  let result;
  try {
    stagedFixtures = stageFixtureSource(fixturesSource, options);
    if (readBefore) {
      beforeText = fsImpl.readFileSync(stagedSpec.path, "utf8");
    }
    const args = candidateArguments(mode, stagedSpec.path, stagedFixtures.path, targetPath, hashes);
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
  return { tool, beforeText, wrapped };
}

// runCandidateToTemporary runs the same gated goltverify -out call into a
// disposable directory and reads the exact candidate bytes back. The source,
// fixtures and temporary output are only read and the temporary directory is
// always removed, so nothing reaches the user's workspace.
async function runCandidateToTemporary({ mode, sourceAbs, fixturesSource, hashes, options, readBefore = false }) {
  const fsImpl = options.fs || fs;
  const temporaryDir = fsImpl.mkdtempSync(path.join(os.tmpdir(), "golt-preview-"));
  const candidatePath = path.join(temporaryDir, "candidate.json");
  try {
    const executed = await executeCandidate({
      mode,
      sourceAbs,
      fixturesSource,
      targetPath: candidatePath,
      hashes,
      options,
      readBefore,
    });
    if (!fsImpl.existsSync(candidatePath)) {
      throw new AdoptionError(
        "candidate-not-written",
        `goltverify exited successfully but did not write the ${mode} candidate.`
      );
    }
    return {
      tool: executed.tool,
      beforeText: executed.beforeText,
      wrapped: executed.wrapped,
      candidateText: fsImpl.readFileSync(candidatePath, "utf8"),
    };
  } finally {
    try {
      fsImpl.rmSync(temporaryDir, { recursive: true, force: true });
    } catch {
      // A leftover preview directory must not hide the preview result.
    }
  }
}

// previewCandidate runs the same gated goltverify -out call as adoption into a
// disposable directory and reads the exact candidate bytes back. The source
// and fixtures are only read, and the temporary output is always removed.
async function previewCandidate(options) {
  const { mode, sourcePath, report } = options;
  const fixturesSource = fixturesSourceFromOptions(options);
  const gate = prepareCandidate(mode, report);
  const hashes = reportHashes(report);
  if (!sourcePath) {
    throw new AdoptionError("invalid-path", "The source path is required.");
  }
  const sourceAbs = path.resolve(sourcePath);
  const fsImpl = options.fs || fs;
  if (!fsImpl.existsSync(sourceAbs)) {
    throw new AdoptionError("source-missing", `The source transformation does not exist: ${sourceAbs}`);
  }
  ensureFixturesSource(fixturesSource, options);

  const executed = await runCandidateToTemporary({ mode, sourceAbs, fixturesSource, hashes, options, readBefore: true });
  let diff;
  try {
    diff = diffJson(executed.beforeText, executed.candidateText);
  } catch (err) {
    if (err && err.name === "JsonDiffError") {
      throw new AdoptionError(err.code || "invalid-json", err.message);
    }
    throw err;
  }
  return {
    mode,
    gate,
    tool: executed.tool,
    wrapped: executed.wrapped,
    hashes,
    beforeText: executed.beforeText,
    candidateText: executed.candidateText,
    beforePretty: diff.beforePretty,
    afterPretty: diff.afterPretty,
    changes: diff.changes,
    lineDiff: diff.lineDiff,
    lineDiffFallback: diff.lineDiffFallback,
    lineDiffCellLimit: diff.lineDiffCellLimit,
  };
}

async function adoptCandidate(options) {
  const { mode, sourcePath, targetPath, report } = options;
  const fixturesSource = fixturesSourceFromOptions(options);
  const gate = prepareCandidate(mode, report);
  const hashes = reportHashes(report);
  const sourceAbs = path.resolve(sourcePath);
  const fixturePaths = fixtureSourcePaths(fixturesSource);
  const inheritedProtected = Array.isArray(options.protectedPaths) ? options.protectedPaths : [];
  const targetAbs = ensureSafeTargetPath(sourceAbs, targetPath, {
    ...options,
    protectedPaths: [...inheritedProtected, ...fixturePaths],
  });
  ensureFixturesSource(fixturesSource, options);

  const expectedCandidateText = options.expectedCandidateText;
  if (expectedCandidateText !== undefined && expectedCandidateText !== null && typeof expectedCandidateText !== "string") {
    throw new AdoptionError(
      "invalid-expected-candidate",
      "expectedCandidateText must be the exact candidate text returned by a preview."
    );
  }

  // Confirming a preview must not silently write a different candidate when the
  // source spec or fixtures changed after the preview. Re-run the same gated
  // CLI into a temporary output first and compare the exact bytes; only an
  // identical candidate is passed to goltverify -out for the real target.
  let tool = null;
  if (typeof expectedCandidateText === "string") {
    const current = await runCandidateToTemporary({ mode, sourceAbs, fixturesSource, hashes, options });
    tool = current.tool;
    if (current.candidateText !== expectedCandidateText) {
      throw new AdoptionError(
        "candidate-changed",
        "The verified candidate changed since the preview; preview the candidate again before writing."
      );
    }
  }

  const fsImpl = options.fs || fs;
  const executed = await executeCandidate({
    mode,
    sourceAbs,
    fixturesSource,
    targetPath: targetAbs,
    hashes,
    options: tool ? { ...options, tool } : options,
  });
  if (!fsImpl.existsSync(targetAbs)) {
    throw new AdoptionError("candidate-not-written", `goltverify exited successfully but did not write ${targetAbs}.`);
  }
  if (typeof expectedCandidateText === "string") {
    // An external change between the temporary verification and the real -out
    // write can still produce a different candidate. Read the written file
    // back and never report success unless it matches the previewed bytes.
    let writtenText;
    try {
      writtenText = fsImpl.readFileSync(targetAbs, "utf8");
    } catch (err) {
      throw new AdoptionError("target-unreadable", `Cannot read back the written candidate ${targetAbs}: ${err.message}`, {
        targetPath: targetAbs,
      });
    }
    if (writtenText !== expectedCandidateText) {
      throw new AdoptionError(
        "candidate-changed",
        `The candidate written to ${targetAbs} does not match the preview; the source or fixtures changed during the write. ` +
          `The mismatched file was left at ${targetAbs} for inspection; preview the candidate again before writing.`,
        { targetPath: targetAbs }
      );
    }
  }
  return {
    targetPath: targetAbs,
    mode,
    gate,
    tool: executed.tool,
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
  ensureFixturesSource,
  ensureSafeTargetPath,
  evaluateLiftGate,
  evaluateOptimizeGate,
  previewCandidate,
  suggestCandidatePath,
};
