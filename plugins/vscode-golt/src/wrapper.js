"use strict";

const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");

const WRAPPER_RULES_KEY = "conversionRules";

// JSONC-style comments are accepted while scanning for a wrapper object, so
// keep them out of the string while retaining string contents and escaped
// characters.
function stripJsonComments(text) {
  const source = String(text);
  let result = "";
  let index = 0;
  let inString = false;
  while (index < source.length) {
    const char = source[index];
    const next = source[index + 1];
    if (inString) {
      result += char;
      if (char === "\\") {
        if (next !== undefined) {
          result += next;
          index += 2;
          continue;
        }
        index += 1;
        continue;
      }
      if (char === '"') {
        inString = false;
      }
      index += 1;
      continue;
    }
    if (char === '"') {
      inString = true;
      result += char;
      index += 1;
      continue;
    }
    if (char === "/" && next === "/") {
      index += 2;
      while (index < source.length && source[index] !== "\n" && source[index] !== "\r") {
        result += " ";
        index += 1;
      }
      continue;
    }
    if (char === "/" && next === "*") {
      result += "  ";
      index += 2;
      while (index < source.length && !(source[index] === "*" && source[index + 1] === "/")) {
        result += source[index] === "\n" || source[index] === "\r" ? source[index] : " ";
        index += 1;
      }
      if (index < source.length) {
        result += "  ";
        index += 2;
      }
      continue;
    }
    result += char;
    index += 1;
  }
  return result;
}

// wrappedRulesFromText returns the chainr spec array from a JSON object whose
// conversionRules member is an array. Every other input returns null so the
// normal first-token kind detection stays in charge.
function skipWhitespace(source, index) {
  while (index < source.length && /\s/.test(source[index])) {
    index += 1;
  }
  return index;
}

function scanStringEnd(source, index) {
  if (source[index] !== '"') {
    return -1;
  }
  index += 1;
  while (index < source.length) {
    const char = source[index];
    if (char === "\\") {
      index += 2;
      continue;
    }
    if (char === '"') {
      return index + 1;
    }
    index += 1;
  }
  return -1;
}

function scanValueEnd(source, index) {
  index = skipWhitespace(source, index);
  const char = source[index];
  if (char === '"') {
    return scanStringEnd(source, index);
  }
  if (char === "{" || char === "[") {
    let depth = 0;
    while (index < source.length) {
      const current = source[index];
      if (current === '"') {
        index = scanStringEnd(source, index);
        if (index === -1) {
          return -1;
        }
        continue;
      }
      if (current === "{" || current === "[") {
        depth += 1;
      } else if (current === "}" || current === "]") {
        depth -= 1;
        if (depth === 0) {
          return index + 1;
        }
      }
      index += 1;
    }
    return -1;
  }
  const start = index;
  while (index < source.length && !/[\s,\]}]/.test(source[index])) {
    index += 1;
  }
  return index === start ? -1 : index;
}

// topLevelMemberRaw returns the raw source slice of a top-level object member.
// It scans the comment-free source instead of reserializing parsed values, so
// numeric tokens such as large integers and 1.0 stay byte-for-byte intact.
function topLevelMemberRaw(source, keyName) {
  let index = skipWhitespace(source, 0);
  if (source[index] !== "{") {
    return null;
  }
  index = skipWhitespace(source, index + 1);
  let found = null;
  while (index < source.length) {
    if (source[index] === "}") {
      return found;
    }
    if (source[index] !== '"') {
      return null;
    }
    const keyEnd = scanStringEnd(source, index);
    if (keyEnd === -1) {
      return null;
    }
    let key;
    try {
      key = JSON.parse(source.slice(index, keyEnd));
    } catch {
      return null;
    }
    index = skipWhitespace(source, keyEnd);
    if (source[index] !== ":") {
      return null;
    }
    index = skipWhitespace(source, index + 1);
    const valueStart = index;
    const valueEnd = scanValueEnd(source, valueStart);
    if (valueEnd === -1) {
      return null;
    }
    if (key === keyName) {
      found = source[valueStart] === "[" ? source.slice(valueStart, valueEnd) : null;
    }
    index = skipWhitespace(source, valueEnd);
    if (source[index] === ",") {
      index = skipWhitespace(source, index + 1);
      continue;
    }
    if (source[index] === "}") {
      return found;
    }
    return null;
  }
  return null;
}

function inspectWrappedRules(text) {
  const source = stripJsonComments(String(text).replace(/^\uFEFF/, ""));
  if (source.trimStart()[0] !== "{") {
    return null;
  }
  let parsed;
  try {
    parsed = JSON.parse(source);
  } catch {
    return null;
  }
  if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
    return null;
  }
  const rules = parsed[WRAPPER_RULES_KEY];
  if (!Array.isArray(rules)) {
    return null;
  }
  return { rules, raw: topLevelMemberRaw(source, WRAPPER_RULES_KEY) };
}

function wrappedRulesFromText(text) {
  const wrapped = inspectWrappedRules(text);
  return wrapped ? wrapped.rules : null;
}

// stageSpecFile makes a temporary chainr spec for wrapped rule-set objects.
// A plain chainr spec or mapping table is returned unchanged with a no-op
// cleanup. The temporary directory is always removed by cleanup().
function stageSpecFile(sourcePath, options = {}) {
  const fsImpl = options.fs || fs;
  const resolved = path.resolve(sourcePath);
  const text = fsImpl.readFileSync(resolved, "utf8");
  const wrapped = inspectWrappedRules(text);
  if (!wrapped) {
    return { path: resolved, wrapped: false, rules: null, cleanup() {} };
  }
  if (!wrapped.raw) {
    throw new Error(`Could not extract the raw conversionRules array from ${resolved}.`);
  }
  const tempDir = fsImpl.mkdtempSync(path.join(os.tmpdir(), "golt-wrapper-"));
  const stagedPath = path.join(tempDir, "spec.json");
  fsImpl.writeFileSync(stagedPath, `${wrapped.raw.trim()}\n`, "utf8");
  return {
    path: stagedPath,
    wrapped: true,
    rules: wrapped.rules.length,
    cleanup() {
      try {
        fsImpl.rmSync(tempDir, { recursive: true, force: true });
      } catch {
        // A leftover temporary directory must not hide the workflow result.
      }
    },
  };
}

function inputFixtureName(filePath) {
  const base = path.basename(filePath, path.extname(filePath));
  const paired = /^(.+?)\s*-\s*input$/i.exec(base);
  return paired ? paired[1].trim() : base.trim();
}

function readInputDocument(filePath, fsImpl) {
  const resolved = path.resolve(filePath);
  let text;
  try {
    text = fsImpl.readFileSync(resolved, "utf8");
  } catch (err) {
    throw new Error(`Could not read fixture input ${resolved}: ${err.message}`);
  }
  const source = stripJsonComments(String(text).replace(/^\uFEFF/, "")).trim();
  try {
    JSON.parse(source);
  } catch (err) {
    throw new Error(`Could not parse fixture input ${resolved} as JSON: ${err.message}`);
  }
  // Return the validated source text, not the parsed value: embedding the raw
  // JSON keeps large integers and literal forms such as 1.0 unchanged for the
  // CLI's strict comparison.
  return source;
}

function renderFixtureList(fixtures) {
  const items = fixtures.map(
    (fixture) => `  {\n    "name": ${JSON.stringify(fixture.name)},\n    "input": ${fixture.inputRaw}\n  }`
  );
  return `[\n${items.join(",\n")}\n]\n`;
}

// stageFixtureSource turns a discovered input document (or sibling pair-input
// files) into a temporary fixture list for goltverify. Native fixture files and
// directories are returned unchanged. cleanup() always removes staged data.
function stageFixtureSource(source, options = {}) {
  if (!source || source.kind === "path") {
    return {
      path: source && source.kind === "path" ? path.resolve(source.path) : null,
      staged: false,
      cleanup() {},
    };
  }
  const fsImpl = options.fs || fs;
  let fixtures;
  if (source.kind === "input-file" && typeof source.inputPath === "string") {
    fixtures = [{ name: inputFixtureName(source.inputPath), inputRaw: readInputDocument(source.inputPath, fsImpl) }];
  } else if (source.kind === "paired-inputs" && Array.isArray(source.inputPaths)) {
    fixtures = source.inputPaths.map((inputPath) => ({
      name: inputFixtureName(inputPath),
      inputRaw: readInputDocument(inputPath, fsImpl),
    }));
  } else {
    throw new Error("Unsupported discovered fixture source.");
  }
  const tempDir = fsImpl.mkdtempSync(path.join(os.tmpdir(), "golt-fixtures-"));
  const stagedPath = path.join(tempDir, "fixtures.json");
  fsImpl.writeFileSync(stagedPath, renderFixtureList(fixtures), "utf8");
  return {
    path: stagedPath,
    staged: true,
    count: fixtures.length,
    cleanup() {
      try {
        fsImpl.rmSync(tempDir, { recursive: true, force: true });
      } catch {
        // A leftover temporary directory must not hide the workflow result.
      }
    },
  };
}

module.exports = {
  WRAPPER_RULES_KEY,
  stageFixtureSource,
  stageSpecFile,
  stripJsonComments,
  wrappedRulesFromText,
};
