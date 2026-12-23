"use strict";

const fs = require("node:fs");
const path = require("node:path");

const INPUT_FILENAME = "input.json";
const FIXTURES_FILENAME = "fixtures.json";
const FIXTURES_DIRECTORY = "fixtures";
const BASELINE_FILENAME = "baseline.json";
const PAIRED_INPUT_PATTERN = /^(.+?)\s*-\s*input\.json$/i;

function pathKey(value) {
  const resolved = path.resolve(value);
  return process.platform === "win32" ? resolved.toLowerCase() : resolved;
}

function findEntries(entries, predicate) {
  return entries
    .filter(predicate)
    .map((entry) => entry.name)
    .sort((left, right) => left.toLowerCase().localeCompare(right.toLowerCase()));
}

function directoryHasJson(fsImpl, directory) {
  try {
    return fsImpl.readdirSync(directory).some((name) => path.extname(name).toLowerCase() === ".json");
  } catch {
    return false;
  }
}

// discoverCompanions finds conventional read-only inputs beside a
// transformation without reading or modifying any transformation semantics.
// The explicit "Choose Inputs..." commands remain available for other layouts.
function discoverCompanions(sourcePath, options = {}) {
  const fsImpl = options.fs || fs;
  const resolved = path.resolve(sourcePath);
  const directory = path.dirname(resolved);
  const sourceKey = pathKey(resolved);
  let entries;
  try {
    entries = fsImpl.readdirSync(directory, { withFileTypes: true });
  } catch {
    return { inputPath: null, fixturesSource: null, baselinePath: null };
  }

  const isFile = (entry) => entry.isFile() && pathKey(path.join(directory, entry.name)) !== sourceKey;
  const isDirectory = (entry) => entry.isDirectory();
  const files = findEntries(entries, isFile);
  const directories = findEntries(entries, isDirectory);
  const joined = (name) => path.join(directory, name);

  const inputName = files.find((name) => name.toLowerCase() === INPUT_FILENAME);
  const inputPath = inputName ? joined(inputName) : null;

  const stem = path.basename(resolved, path.extname(resolved));
  const fixturesName =
    files.find((name) => name.toLowerCase() === FIXTURES_FILENAME) ||
    files.find((name) => name.toLowerCase() === `${stem}.fixtures.json`.toLowerCase());
  const fixturesDirectory = directories.find((name) => name.toLowerCase() === FIXTURES_DIRECTORY);
  const pairedInputs = files.filter((name) => PAIRED_INPUT_PATTERN.test(name)).map(joined);

  let fixturesSource = null;
  if (fixturesName) {
    fixturesSource = { kind: "path", path: joined(fixturesName) };
  } else if (fixturesDirectory && directoryHasJson(fsImpl, joined(fixturesDirectory))) {
    fixturesSource = { kind: "path", path: joined(fixturesDirectory) };
  } else if (pairedInputs.length > 0) {
    fixturesSource = { kind: "paired-inputs", inputPaths: pairedInputs };
  } else if (inputPath) {
    fixturesSource = { kind: "input-file", inputPath };
  }

  const baselineName =
    files.find((name) => name.toLowerCase() === BASELINE_FILENAME) ||
    files.find((name) => name.toLowerCase() === `${stem}.baseline.json`.toLowerCase());

  return {
    inputPath: inputPath || (pairedInputs.length === 1 ? pairedInputs[0] : null),
    fixturesSource,
    baselinePath: baselineName ? joined(baselineName) : null,
  };
}

function fixtureSourcePaths(source) {
  if (!source || typeof source !== "object") {
    return [];
  }
  if (source.kind === "path" && typeof source.path === "string") {
    return [path.resolve(source.path)];
  }
  if (source.kind === "input-file" && typeof source.inputPath === "string") {
    return [path.resolve(source.inputPath)];
  }
  if (source.kind === "paired-inputs" && Array.isArray(source.inputPaths)) {
    return source.inputPaths.filter((value) => typeof value === "string").map((value) => path.resolve(value));
  }
  return [];
}

function fixturesSourceFromOptions(options) {
  if (options.fixturesSource && typeof options.fixturesSource === "object") {
    return options.fixturesSource;
  }
  if (options.fixturesPath) {
    return { kind: "path", path: path.resolve(options.fixturesPath) };
  }
  return null;
}

module.exports = {
  BASELINE_FILENAME,
  FIXTURES_DIRECTORY,
  FIXTURES_FILENAME,
  INPUT_FILENAME,
  PAIRED_INPUT_PATTERN,
  discoverCompanions,
  fixtureSourcePaths,
  fixturesSourceFromOptions,
};
