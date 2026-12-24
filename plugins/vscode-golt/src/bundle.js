"use strict";

const path = require("node:path");

const { CliError, assertSchemaVersion, checkCommand, cliErrorFromResult, runCommand } = require("./cli");

const BUNDLE_SCHEMA_VERSION = 1;

// loadBundle validates a review evidence bundle by invoking
// `goltreview -validate-bundle` before the extension displays it. JavaScript
// never re-implements bundle validation; it only parses the validated JSON and
// checks the schema version it knows how to render.
async function loadBundle(bundlePath, options = {}) {
  if (typeof bundlePath !== "string" || bundlePath.length === 0) {
    throw new CliError("missing-bundle", "A review evidence bundle file is required.");
  }
  const resolvedPath = path.resolve(bundlePath);
  const run = options.runCommand || runCommand;
  const check = options.checkCommand || checkCommand;
  const tool = options.tool || (await check("goltreview", { ...options, run }));
  const result = await run(
    "goltreview",
    ["-validate-bundle", resolvedPath, "-error-format", "json"],
    { ...options, binary: tool.binary }
  );
  if (result.exitCode !== 0) {
    throw cliErrorFromResult(result, "goltreview -validate-bundle");
  }
  let bundle;
  try {
    bundle = JSON.parse(result.stdout);
  } catch (err) {
    throw new CliError("invalid-report", `goltreview -validate-bundle wrote invalid JSON: ${err.message}`, {
      command: "goltreview",
      exitCode: result.exitCode,
      stdout: result.stdout,
      stderr: result.stderr,
    });
  }
  if (!bundle || typeof bundle !== "object" || Array.isArray(bundle)) {
    throw new CliError("invalid-report", "goltreview -validate-bundle did not write a JSON object bundle.");
  }
  assertSchemaVersion(bundle, "goltreview", BUNDLE_SCHEMA_VERSION);
  return {
    bundle,
    raw: String(result.stdout || "").trim(),
    tool,
    bundlePath: resolvedPath,
  };
}

module.exports = { BUNDLE_SCHEMA_VERSION, loadBundle };
