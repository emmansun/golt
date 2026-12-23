"use strict";

const fs = require("node:fs");
const path = require("node:path");

const { CliError, REPORT_SCHEMA_VERSION, checkCommand, runCommand, runJsonReport } = require("./cli");
const { evaluateLiftGate, evaluateOptimizeGate } = require("./adoption");
const { fixtureSourcePaths, fixturesSourceFromOptions } = require("./discovery");
const { stageFixtureSource, stageSpecFile, wrappedRulesFromText } = require("./wrapper");

const WORKFLOW_SCHEMA_VERSION = 1;
const MODES = Object.freeze(["review", "optimize", "lift"]);
const TRACE_ORIGIN_KINDS = Object.freeze(["table-entry", "table-fallback", "generated"]);

// Failures that mean the shared CLI contract itself did not hold. There is no
// useful report to render from them, so they abort the whole workflow instead
// of being recorded in one section.
const FATAL_CLI_CODES = new Set([
  "cli-not-found",
  "cli-version-failed",
  "cli-version-unknown",
  "cli-version-too-old",
  "cli-spawn-failed",
  "cli-timeout",
  "cli-output-too-large",
  "invalid-report",
  "unsupported-report-schema",
  "unknown-command",
  "invalid-version",
]);

// detectTransformationKind reads only enough of the file to tell a chainr spec
// (a JSON array) from a mapping table (a JSON object). Comments and whitespace
// may precede the first token, matching what golt.Decode accepts. This is a
// shape check only; the CLI remains the validator and the transformer.
function detectTransformationKind(text) {
  const source = String(text).replace(/^\uFEFF/, "");
  let index = 0;
  while (index < source.length) {
    const char = source[index];
    if (/\s/.test(char)) {
      index += 1;
      continue;
    }
    if (char === "/" && source[index + 1] === "/") {
      index += 2;
      while (index < source.length && source[index] !== "\n") {
        index += 1;
      }
      continue;
    }
    if (char === "/" && source[index + 1] === "*") {
      const end = source.indexOf("*/", index + 2);
      if (end === -1) {
        break;
      }
      index = end + 2;
      continue;
    }
    if (char === "[") {
      return "spec";
    }
    if (char === "{") {
      return "table";
    }
    break;
  }
  throw new CliError(
    "unrecognized-transformation",
    "The transformation must start with a JSON array (chainr spec) or object (mapping table)."
  );
}

function inspectSource(sourcePath, options = {}) {
  const fsImpl = options.fs || fs;
  if (!sourcePath) {
    throw new CliError("missing-source", "A transformation file is required.");
  }
  const resolved = path.resolve(sourcePath);
  let text;
  try {
    text = fsImpl.readFileSync(resolved, "utf8");
  } catch (err) {
    if (err && err.code === "ENOENT") {
      throw new CliError("source-not-found", `The transformation file does not exist: ${resolved}`);
    }
    throw new CliError("source-unreadable", `Could not read the transformation file ${resolved}: ${err.message}`);
  }
  const wrappedRules = wrappedRulesFromText(text);
  if (wrappedRules) {
    return { path: resolved, kind: "spec", wrapped: true };
  }
  return { path: resolved, kind: detectTransformationKind(text) };
}

function kindFlag(kind) {
  if (kind === "table") {
    return "-table";
  }
  if (kind === "spec") {
    return "-spec";
  }
  throw new CliError("unrecognized-transformation", `Unknown transformation kind: ${kind}.`);
}

function buildLintArgs(kind, sourcePath) {
  return [kindFlag(kind), path.resolve(sourcePath)];
}

function buildTraceArgs(kind, sourcePath, inputPath) {
  return [kindFlag(kind), path.resolve(sourcePath), "-input", path.resolve(inputPath), "-error-format", "json"];
}

function buildComparisonArgs(mode, options) {
  if (!MODES.includes(mode)) {
    throw new CliError("invalid-mode", `Unknown workflow mode: ${mode}.`);
  }
  const source = path.resolve(options.sourcePath);
  const fixtures = options.fixturesPath ? ["-fixtures", path.resolve(options.fixturesPath)] : [];
  if (mode === "optimize") {
    return ["-optimize", "-spec", source, ...fixtures, "-error-format", "json"];
  }
  if (mode === "lift") {
    return ["-lift", "-spec", source, ...fixtures, "-error-format", "json"];
  }
  const baseline = path.resolve(options.baselinePath);
  return ["-before", baseline, "-after", source, ...fixtures, "-error-format", "json"];
}

function serializeError(err) {
  const error = {
    code: typeof err.code === "string" && err.code ? err.code : "workflow-error",
    message: err.message || String(err),
  };
  if (err.exitCode !== undefined) {
    error.exitCode = err.exitCode;
  }
  if (err.detail !== undefined && err.detail !== null) {
    error.detail = err.detail;
  }
  if (Array.isArray(err.reasons)) {
    error.reasons = err.reasons;
  }
  return error;
}

function shouldFailWorkflow(err) {
  return err instanceof CliError && FATAL_CLI_CODES.has(err.code);
}

// traceCoverage derives the coverage facts the report presents from a
// golttrace report. It mirrors the CLI's own reading of coverage: generated
// table rules are reported through tables, not as unused business rules.
function traceCoverage(traceReport) {
  const coverage = (traceReport && traceReport.coverage) || {};
  const rules = Array.isArray(coverage.rules) ? coverage.rules : [];
  const tables = Array.isArray(coverage.tables) ? coverage.tables : [];
  const unusedRules = rules.filter((rule) => {
    if (!rule || rule.matches !== 0) {
      return false;
    }
    const kind = rule.origin && rule.origin.kind;
    return !TRACE_ORIGIN_KINDS.includes(kind);
  });
  const unresolvedRules = rules.filter((rule) => rule && rule.unresolved > 0);
  const unmatchedInput = coverage.unmatchedInput === undefined ? null : coverage.unmatchedInput;
  return {
    steps: Array.isArray(traceReport && traceReport.steps) ? traceReport.steps.length : 0,
    unmatchedInput,
    unusedRules,
    unresolvedRules,
    tables,
  };
}

async function runWorkflow(options) {
  const mode = options.mode || "review";
  if (!MODES.includes(mode)) {
    throw new CliError("invalid-mode", `Unknown workflow mode: ${mode}.`);
  }
  const fsImpl = options.fs || fs;
  const run = options.runCommand || runCommand;
  const check = options.checkCommand || checkCommand;
  const source = inspectSource(options.sourcePath, { fs: fsImpl });
  if ((mode === "optimize" || mode === "lift") && source.kind !== "spec") {
    throw new CliError(
      "not-a-spec",
      `goltverify -${mode} requires a chainr spec; ${source.path} is a mapping table.`
    );
  }

  const inputPath = options.inputPath ? path.resolve(options.inputPath) : null;
  const fixturesSource = fixturesSourceFromOptions(options);
  const fixturesPath =
    fixturesSource && fixturesSource.kind === "path" ? path.resolve(fixturesSource.path) : null;
  const baselinePath = options.baselinePath ? path.resolve(options.baselinePath) : null;
  for (const [label, value] of [
    ["input document", inputPath],
    ["baseline transformation", baselinePath],
  ]) {
    if (value && !fsImpl.existsSync(value)) {
      throw new CliError("input-not-found", `The ${label} does not exist: ${value}`);
    }
  }
  for (const value of fixtureSourcePaths(fixturesSource)) {
    if (!fsImpl.existsSync(value)) {
      throw new CliError("input-not-found", `The fixtures does not exist: ${value}`);
    }
  }
  if (mode === "review" && fixturesSource && !baselinePath) {
    throw new CliError(
      "missing-baseline",
      "Fixtures compare a baseline transformation with the reviewed one; select a baseline or omit the fixtures."
    );
  }

  const sourceSummary = { path: source.path, kind: source.kind };
  if (source.wrapped) {
    sourceSummary.wrapped = true;
  }
  const report = {
    schemaVersion: WORKFLOW_SCHEMA_VERSION,
    mode,
    source: sourceSummary,
    inputs: { inputPath, fixturesPath, fixturesSource, baselinePath },
    tools: {},
    lint: null,
    trace: null,
    comparison: null,
    adoption: null,
  };

  const wantsComparison = mode === "optimize" || mode === "lift" || Boolean(baselinePath);
  const staged = [];
  try {
    const sourceStage = stageSpecFile(source.path, { fs: fsImpl });
    staged.push(sourceStage);
    const cliSourcePath = sourceStage.path;
    let cliBaselinePath = baselinePath;
    if (baselinePath) {
      const baselineStage = stageSpecFile(baselinePath, { fs: fsImpl });
      staged.push(baselineStage);
      cliBaselinePath = baselineStage.path;
    }
    let cliFixturesPath = null;
    if (wantsComparison && fixturesSource) {
      const fixturesStage = stageFixtureSource(fixturesSource, { fs: fsImpl });
      staged.push(fixturesStage);
      cliFixturesPath = fixturesStage.path;
    }

    async function requireTool(command) {
      if (!report.tools[command]) {
        const checked = await check(command, { ...options, run });
        report.tools[command] = {
          command,
          version: checked.version,
          binary: checked.binary,
        };
      }
      return report.tools[command];
    }

    async function capture(step) {
      try {
        return { ok: true, ...(await step()) };
      } catch (err) {
        if (shouldFailWorkflow(err)) {
          throw err;
        }
        return { ok: false, error: serializeError(err) };
      }
    }

    report.lint = await (async () => {
      const tool = await requireTool("goltlint");
      return capture(async () => {
        const { report: lintReport } = await runJsonReport("goltlint", buildLintArgs(source.kind, cliSourcePath), {
          ...options,
          run,
          binary: tool.binary,
          allowExitCodes: [0, 1],
          expectedSchemaVersion: REPORT_SCHEMA_VERSION,
          label: "goltlint",
        });
        return { report: lintReport };
      });
    })();

    if (inputPath) {
      report.trace = await (async () => {
        const tool = await requireTool("golttrace");
        return capture(async () => {
          const { report: traceReport } = await runJsonReport(
            "golttrace",
            buildTraceArgs(source.kind, cliSourcePath, inputPath),
            {
              ...options,
              run,
              binary: tool.binary,
              expectedSchemaVersion: REPORT_SCHEMA_VERSION,
              label: "golttrace",
            }
          );
          return { report: traceReport, coverage: traceCoverage(traceReport) };
        });
      })();
    }

    if (wantsComparison) {
      report.comparison = await (async () => {
        const tool = await requireTool("goltverify");
        return capture(async () => {
          const { report: comparisonReport } = await runJsonReport(
            "goltverify",
            buildComparisonArgs(mode, { sourcePath: cliSourcePath, fixturesPath: cliFixturesPath, baselinePath: cliBaselinePath }),
            {
              ...options,
              run,
              binary: tool.binary,
              expectedSchemaVersion: REPORT_SCHEMA_VERSION,
              label: `goltverify ${mode}`,
            }
          );
          return { report: comparisonReport };
        });
      })();
    }

    if (mode === "optimize" || mode === "lift") {
      if (report.comparison && report.comparison.ok) {
        const gate =
          mode === "optimize"
            ? evaluateOptimizeGate(report.comparison.report)
            : evaluateLiftGate(report.comparison.report);
        report.adoption = { mode, ...gate };
      } else {
        const error = report.comparison ? report.comparison.error : { code: "missing-comparison", message: "No comparison report was produced." };
        report.adoption = {
          mode,
          allowed: false,
          reasons: [{ code: "comparison-failed", message: `goltverify ${mode} failed: ${error.message}` }],
          gate: "unreported",
          fixtures: 0,
          hasCandidate: false,
        };
      }
    }

    return report;
  } finally {
    for (const stagedSource of staged) {
      stagedSource.cleanup();
    }
  }
}

module.exports = {
  MODES,
  WORKFLOW_SCHEMA_VERSION,
  buildComparisonArgs,
  buildLintArgs,
  buildTraceArgs,
  detectTransformationKind,
  inspectSource,
  runWorkflow,
  serializeError,
  traceCoverage,
};
