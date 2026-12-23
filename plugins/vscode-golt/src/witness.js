"use strict";

const fs = require("node:fs");
const path = require("node:path");

const {
  CliError,
  REPORT_SCHEMA_VERSION,
  checkCommand,
  runCommand,
  runJsonReport,
} = require("./cli");
const { fixtureSourcePaths, fixturesSourceFromOptions } = require("./discovery");
const { stageFixtureSource, stageSpecFile } = require("./wrapper");
const { inspectSource } = require("./workflow");

// Witness fixtures are suggested beside the source with a distinct suffix; the
// suffix is deliberately not part of automatic companion discovery.
function suggestWitnessFixturesPath(sourcePath) {
  const extension = path.extname(sourcePath);
  const base = extension ? sourcePath.slice(0, -extension.length) : sourcePath;
  return `${base}.witnesses.json`;
}

function pathKey(value) {
  const resolved = path.resolve(value);
  return process.platform === "win32" ? resolved.toLowerCase() : resolved;
}

// resolvePathKey follows symlinks in existing ancestors so containment checks
// still catch aliases when the target file does not exist yet.
function resolvePathKey(value) {
  const absolute = path.resolve(value);
  let current = absolute;
  const missing = [];
  while (true) {
    try {
      const real = fs.realpathSync(current);
      return pathKey(missing.length ? path.join(real, ...missing.reverse()) : real);
    } catch {
      const parent = path.dirname(current);
      if (parent === current) {
        return pathKey(absolute);
      }
      missing.push(path.basename(current));
      current = parent;
    }
  }
}

// Directory fixtures read every *.json file as one input document rather than a
// fixture array, so saving a witness list inside that directory would pollute
// later verification. Refuse such targets up front with the same policy as the
// CLI's -witness-fixtures-out check.
function validateWitnessTarget({ targetPath, fixturesSource } = {}) {
  if (!targetPath || !fixturesSource || fixturesSource.kind !== "path" || typeof fixturesSource.path !== "string") {
    return;
  }
  const fixturesPath = path.resolve(fixturesSource.path);
  let stats;
  try {
    stats = fs.statSync(fixturesPath);
  } catch {
    return;
  }
  if (!stats.isDirectory()) {
    return;
  }
  const relative = path.relative(resolvePathKey(fixturesPath), resolvePathKey(targetPath));
  if (relative === "" || (!path.isAbsolute(relative) && relative !== ".." && !relative.startsWith(`..${path.sep}`))) {
    throw new CliError(
      "invalid-path",
      `A witness fixtures file must not be saved inside the fixtures directory (${fixturesPath}). ` +
        "Choose a path outside it; directory fixtures treat every .json file as one input document."
    );
  }
}

function witnessReportPayload(report) {
  const source = report && report.report && typeof report.report === "object" ? report.report : report || {};
  return {
    witnesses: Array.isArray(source.witnesses) ? source.witnesses : [],
    gaps: Array.isArray(source.gaps) ? source.gaps : [],
    unmeasured: Array.isArray(source.unmeasured) ? source.unmeasured : [],
  };
}

// witnessReportsMatch compares the witnesses, gaps and unmeasured targets of two
// reports so a confirmation can reject a regenerated report that changed.
function witnessReportsMatch(left, right) {
  return JSON.stringify(witnessReportPayload(left)) === JSON.stringify(witnessReportPayload(right));
}

function reasonBreakdown(items, key) {
  const counts = new Map();
  for (const item of items) {
    const value = item && typeof item[key] === "string" && item[key] ? item[key] : "unknown";
    counts.set(value, (counts.get(value) || 0) + 1);
  }
  return [...counts.entries()]
    .sort(([left], [right]) => left.localeCompare(right))
    .map(([value, count]) => `${value}: ${count}`)
    .join(", ");
}

// summarizeWitnessReport renders counts and reasons so the extension can show
// why no fixture was written instead of hiding gaps and unmeasured targets.
function summarizeWitnessReport(report) {
  const payload = witnessReportPayload(report);
  const gaps = payload.gaps.length > 0 ? ` (${reasonBreakdown(payload.gaps, "code")})` : "";
  const unmeasured = payload.unmeasured.length > 0 ? ` (${reasonBreakdown(payload.unmeasured, "reason")})` : "";
  return `witnesses: ${payload.witnesses.length}, gaps: ${payload.gaps.length}${gaps}, unmeasured: ${payload.unmeasured.length}${unmeasured}`;
}

function buildWitnessArgs({ sourcePath, fixturesPath, fixturesOut, expectedReportHash }) {
  const args = ["-spec", path.resolve(sourcePath), "-witness"];
  if (fixturesPath) {
    args.push("-fixtures", path.resolve(fixturesPath));
  }
  if (fixturesOut) {
    args.push("-witness-fixtures-out", path.resolve(fixturesOut));
  }
  if (expectedReportHash) {
    args.push("-expect-report-hash", expectedReportHash);
  }
  args.push("-error-format", "json");
  return args;
}

function validateWitnessReport(report) {
  if (!report || !Array.isArray(report.witnesses)) {
    throw new CliError("invalid-report", "golttrace -witness did not report a witnesses array.");
  }
  if (typeof report.reportHash !== "string" || report.reportHash === "") {
    throw new CliError("invalid-report", "golttrace -witness did not report a reportHash for the witness report.");
  }
  return report;
}

// executeWitness runs golttrace -witness through the shared CLI wrapper. It
// stages wrapped specs and discovered input fixtures read-only and always
// removes the temporary copies. Writing witness fixtures is owned by the CLI.
async function executeWitness(target, options) {
  const fsImpl = options.fs || fs;
  const run = options.runCommand || runCommand;
  const check = options.checkCommand || checkCommand;
  if (!target.sourcePath) {
    throw new CliError("missing-source", "A chainr spec is required to generate witness fixtures.");
  }
  const source = inspectSource(target.sourcePath, { fs: fsImpl });
  if (source.kind !== "spec") {
    throw new CliError("not-a-spec", `golttrace -witness requires a chainr spec; ${source.path} is a mapping table.`);
  }
  for (const value of fixtureSourcePaths(target.fixturesSource)) {
    if (!fsImpl.existsSync(value)) {
      throw new CliError("input-not-found", `The fixtures does not exist: ${value}`);
    }
  }
  const tool = options.tool || (await check("golttrace", { ...options, run }));
  const stagedSpec = stageSpecFile(source.path, { fs: fsImpl });
  let stagedFixtures = null;
  try {
    stagedFixtures = stageFixtureSource(target.fixturesSource, { fs: fsImpl });
    const args = buildWitnessArgs({
      sourcePath: stagedSpec.path,
      fixturesPath: stagedFixtures.path,
      fixturesOut: target.fixturesOut,
      expectedReportHash: target.expectedReportHash,
    });
    const { report } = await runJsonReport("golttrace", args, {
      ...options,
      run,
      binary: tool.binary,
      allowExitCodes: [0],
      expectedSchemaVersion: REPORT_SCHEMA_VERSION,
      label: "golttrace -witness",
    });
    return { tool, report: validateWitnessReport(report), wrapped: stagedSpec.wrapped };
  } finally {
    if (stagedFixtures) {
      stagedFixtures.cleanup();
    }
    stagedSpec.cleanup();
  }
}

// generateWitnessReport returns the CLI's witness report without writing any
// fixture file. Gaps and unmeasured targets stay in the report only.
async function generateWitnessReport(options = {}) {
  const { report, tool, wrapped } = await executeWitness(
    {
      sourcePath: options.sourcePath,
      fixturesSource: fixturesSourceFromOptions(options),
      fixturesOut: undefined,
    },
    options
  );
  return {
    report,
    witnesses: report.witnesses,
    gaps: Array.isArray(report.gaps) ? report.gaps : [],
    unmeasured: Array.isArray(report.unmeasured) ? report.unmeasured : [],
    tool,
    wrapped,
  };
}

// writeWitnessFixtures asks golttrace -witness-fixtures-out to create the new
// fixture file exclusively. The CLI refuses an existing destination, writes
// only reported witnesses and never modifies the source or existing fixtures.
// The reportHash of the confirmed report is passed as -expect-report-hash, so
// the CLI refuses with stale-preview and creates no file when the report changed
// between the confirmation and the write.
async function writeWitnessFixtures(options = {}) {
  if (!options.targetPath) {
    throw new CliError("invalid-path", "A witness fixtures target path is required.");
  }
  const targetAbs = path.resolve(options.targetPath);
  const fixturesSource = fixturesSourceFromOptions(options);
  validateWitnessTarget({ targetPath: targetAbs, fixturesSource });
  const expectedReportHash = typeof options.expectedReportHash === "string" ? options.expectedReportHash.trim() : "";
  if (!expectedReportHash) {
    throw new CliError(
      "missing-report-hash",
      "A confirmed witness report hash is required to write witness fixtures; generate and confirm the report first."
    );
  }
  const { report, tool, wrapped } = await executeWitness(
    {
      sourcePath: options.sourcePath,
      fixturesSource,
      fixturesOut: targetAbs,
      expectedReportHash,
    },
    options
  );
  const fsImpl = options.fs || fs;
  if (!fsImpl.existsSync(targetAbs)) {
    throw new CliError(
      "witnesses-not-written",
      `golttrace -witness-fixtures-out exited successfully but did not write ${targetAbs}.`
    );
  }
  return {
    targetPath: targetAbs,
    witnesses: report.witnesses.length,
    gaps: Array.isArray(report.gaps) ? report.gaps.length : 0,
    unmeasured: Array.isArray(report.unmeasured) ? report.unmeasured.length : 0,
    report,
    tool,
    wrapped,
  };
}

module.exports = {
  buildWitnessArgs,
  generateWitnessReport,
  suggestWitnessFixturesPath,
  summarizeWitnessReport,
  validateWitnessTarget,
  witnessReportsMatch,
  writeWitnessFixtures,
};
