"use strict";

const { stripJsonComments } = require("./wrapper");

// A line diff over very large documents falls back to a whole-file replace
// instead of allocating a quadratic table.
const MAX_LINE_DIFF_CELLS = 4000000;

class JsonDiffError extends Error {
  constructor(code, message) {
    super(message);
    this.name = "JsonDiffError";
    this.code = code;
  }
}

function decodeJsonString(raw) {
  let result = "";
  for (let index = 1; index < raw.length - 1; index += 1) {
    const char = raw[index];
    if (char !== "\\") {
      result += char;
      continue;
    }
    index += 1;
    const escape = raw[index];
    if (escape === "b") {
      result += "\b";
    } else if (escape === "f") {
      result += "\f";
    } else if (escape === "n") {
      result += "\n";
    } else if (escape === "r") {
      result += "\r";
    } else if (escape === "t") {
      result += "\t";
    } else if (escape === "u") {
      const code = Number.parseInt(raw.slice(index + 1, index + 5), 16);
      index += 4;
      if (code >= 0xd800 && code <= 0xdbff && raw[index + 1] === "\\" && raw[index + 2] === "u") {
        const low = Number.parseInt(raw.slice(index + 3, index + 7), 16);
        if (low >= 0xdc00 && low <= 0xdfff) {
          index += 6;
          result += String.fromCharCode(code, low);
          continue;
        }
      }
      result += String.fromCharCode(code);
    } else {
      result += escape;
    }
  }
  return result;
}

// parseJsonTokens reads JSON (with JSONC comments) into a tree that keeps every
// scalar's raw source token. Numbers are never converted to JavaScript numbers,
// so large integers and literal forms such as 1.0 stay byte-for-byte intact,
// and object members keep their source order.
function parseJsonTokens(text) {
  const source = stripJsonComments(String(text === undefined || text === null ? "" : text).replace(/^\uFEFF/, ""));
  let index = 0;

  function fail(message) {
    throw new JsonDiffError("invalid-json", `${message} at offset ${index}.`);
  }

  function skipWhitespace() {
    while (index < source.length && /\s/.test(source[index])) {
      index += 1;
    }
  }

  function scanStringEnd(start) {
    if (source[start] !== '"') {
      fail("Expected a string");
    }
    let cursor = start + 1;
    while (cursor < source.length) {
      const char = source[cursor];
      if (char === "\\") {
        cursor += 2;
        continue;
      }
      if (char === '"') {
        return cursor + 1;
      }
      if (char < " ") {
        fail("Control character in string");
      }
      cursor += 1;
    }
    return fail("Unterminated string");
  }

  function parseString() {
    const start = index;
    const end = scanStringEnd(start);
    const raw = source.slice(start, end);
    index = end;
    return { type: "string", raw, value: decodeJsonString(raw), start, end };
  }

  function parseNumber() {
    const start = index;
    const match = /^-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][+-]?\d+)?/.exec(source.slice(start));
    if (!match) {
      fail("Invalid number");
    }
    index += match[0].length;
    return { type: "number", raw: match[0], start, end: index };
  }

  function parseLiteral(word, type, value) {
    if (!source.startsWith(word, index)) {
      fail(`Expected ${word}`);
    }
    const start = index;
    index += word.length;
    return { type, raw: word, value, start, end: index };
  }

  function parseObject(path) {
    const start = index;
    index += 1;
    skipWhitespace();
    const members = [];
    const seen = new Map();
    if (source[index] === "}") {
      index += 1;
      return { type: "object", members, raw: "{}", start, end: index };
    }
    while (index < source.length) {
      skipWhitespace();
      if (source[index] !== '"') {
        fail("Expected a member name");
      }
      const keyStart = index;
      const keyEnd = scanStringEnd(keyStart);
      const keyRaw = source.slice(keyStart, keyEnd);
      const key = decodeJsonString(keyRaw);
      if (seen.has(key)) {
        const firstOffset = seen.get(key);
        throw new JsonDiffError(
          "duplicate-key",
          `Duplicate object member name ${keyRaw} at ${formatKeyPath(path, key)} (offset ${keyStart}; first defined at offset ${firstOffset}). ` +
            "Rename or remove the duplicate member so the JSON structure has no ambiguous keys."
        );
      }
      seen.set(key, keyStart);
      index = skipWhitespaceAt(keyEnd);
      if (source[index] !== ":") {
        fail("Expected ':'");
      }
      index = skipWhitespaceAt(index + 1);
      const value = parseValue(formatKeyPath(path, key));
      members.push({ key, keyRaw, value });
      skipWhitespace();
      if (source[index] === ",") {
        index += 1;
        continue;
      }
      if (source[index] === "}") {
        index += 1;
        return { type: "object", members, raw: source.slice(start, index), start, end: index };
      }
      fail("Expected ',' or '}'");
    }
    return fail("Unterminated object");
  }

  function parseArray(path) {
    const start = index;
    index += 1;
    skipWhitespace();
    const items = [];
    if (source[index] === "]") {
      index += 1;
      return { type: "array", items, raw: "[]", start, end: index };
    }
    while (index < source.length) {
      skipWhitespace();
      items.push(parseValue(`${path}[${items.length}]`));
      skipWhitespace();
      if (source[index] === ",") {
        index += 1;
        continue;
      }
      if (source[index] === "]") {
        index += 1;
        return { type: "array", items, raw: source.slice(start, index), start, end: index };
      }
      fail("Expected ',' or ']'");
    }
    return fail("Unterminated array");
  }

  function skipWhitespaceAt(offset) {
    let cursor = offset;
    while (cursor < source.length && /\s/.test(source[cursor])) {
      cursor += 1;
    }
    return cursor;
  }

  function parseValue(path) {
    skipWhitespace();
    const char = source[index];
    if (char === "{") {
      return parseObject(path);
    }
    if (char === "[") {
      return parseArray(path);
    }
    if (char === '"') {
      return parseString();
    }
    if (char === "-" || (char >= "0" && char <= "9")) {
      return parseNumber();
    }
    if (char === "t") {
      return parseLiteral("true", "boolean", true);
    }
    if (char === "f") {
      return parseLiteral("false", "boolean", false);
    }
    if (char === "n") {
      return parseLiteral("null", "null", null);
    }
    return fail("Expected a JSON value");
  }

  const root = parseValue("$");
  skipWhitespace();
  if (index !== source.length) {
    fail("Unexpected trailing characters");
  }
  return root;
}

function formatKeyPath(parent, key) {
  if (/^[A-Za-z_$][A-Za-z0-9_$]*$/.test(key)) {
    return `${parent}.${key}`;
  }
  const escaped = key.replace(/\\/g, "\\\\").replace(/"/g, '\\"').replace(/\n/g, "\\n").replace(/\r/g, "\\r").replace(/\t/g, "\\t");
  return `${parent}["${escaped}"]`;
}

function arraysEqual(left, right) {
  return left.length === right.length && left.every((value, index) => value === right[index]);
}

function diffObjects(before, after, path, changes) {
  const beforeByKey = new Map();
  for (const member of before.members) {
    beforeByKey.set(member.key, member);
  }
  const afterByKey = new Map();
  for (const member of after.members) {
    afterByKey.set(member.key, member);
  }

  let addedOrRemoved = false;
  for (const member of before.members) {
    const memberPath = formatKeyPath(path, member.key);
    const other = afterByKey.get(member.key);
    if (!other) {
      addedOrRemoved = true;
      changes.push({ path: memberPath, kind: "removed", before: member.value.raw, after: null });
      continue;
    }
    diffNodes(member.value, other.value, memberPath, changes);
  }
  for (const member of after.members) {
    if (!beforeByKey.has(member.key)) {
      addedOrRemoved = true;
      changes.push({ path: formatKeyPath(path, member.key), kind: "added", before: null, after: member.value.raw });
    }
  }
  if (!addedOrRemoved) {
    const beforeOrder = before.members.map((member) => member.key);
    const afterOrder = after.members.map((member) => member.key);
    if (!arraysEqual(beforeOrder, afterOrder)) {
      changes.push({
        path,
        kind: "order",
        before: beforeOrder.join(", "),
        after: afterOrder.join(", "),
      });
    }
  }
}

function diffArrays(before, after, path, changes) {
  const shared = Math.min(before.items.length, after.items.length);
  for (let index = 0; index < shared; index += 1) {
    diffNodes(before.items[index], after.items[index], `${path}[${index}]`, changes);
  }
  for (let index = shared; index < before.items.length; index += 1) {
    changes.push({ path: `${path}[${index}]`, kind: "removed", before: before.items[index].raw, after: null });
  }
  for (let index = shared; index < after.items.length; index += 1) {
    changes.push({ path: `${path}[${index}]`, kind: "added", before: null, after: after.items[index].raw });
  }
}

function diffNodes(before, after, path, changes) {
  if (before.type !== after.type) {
    changes.push({ path, kind: "type-changed", before: before.raw, after: after.raw });
    return;
  }
  if (before.type === "object") {
    diffObjects(before, after, path, changes);
    return;
  }
  if (before.type === "array") {
    diffArrays(before, after, path, changes);
    return;
  }
  if (before.type === "string") {
    if (before.value !== after.value) {
      changes.push({ path, kind: "changed", before: before.raw, after: after.raw });
    }
    return;
  }
  if (before.raw !== after.raw) {
    changes.push({ path, kind: "changed", before: before.raw, after: after.raw });
  }
}

function formatNode(node, indent) {
  const current = "  ".repeat(indent);
  const child = "  ".repeat(indent + 1);
  if (node.type === "object") {
    if (node.members.length === 0) {
      return "{}";
    }
    const body = node.members
      .map((member) => `${child}${member.keyRaw}: ${formatNode(member.value, indent + 1)}`)
      .join(",\n");
    return `{\n${body}\n${current}}`;
  }
  if (node.type === "array") {
    if (node.items.length === 0) {
      return "[]";
    }
    const body = node.items.map((item) => `${child}${formatNode(item, indent + 1)}`).join(",\n");
    return `[\n${body}\n${current}]`;
  }
  return node.raw;
}

// formatJson pretty-prints from the raw token tree without converting numbers
// or rebuilding objects, so member order and number literals stay exact.
function formatJson(text) {
  const root = parseJsonTokens(text);
  return `${formatNode(root, 0)}\n`;
}

function splitLines(text) {
  const lines = String(text).replace(/\r\n?/g, "\n").split("\n");
  if (lines.length > 0 && lines[lines.length - 1] === "") {
    lines.pop();
  }
  return lines;
}

function diffLines(beforeText, afterText) {
  const before = splitLines(beforeText);
  const after = splitLines(afterText);
  if (before.length * after.length > MAX_LINE_DIFF_CELLS) {
    return {
      fallback: true,
      lines: [
        ...before.map((text, index) => ({ kind: "remove", text, beforeLine: index + 1, afterLine: null })),
        ...after.map((text, index) => ({ kind: "add", text, beforeLine: null, afterLine: index + 1 })),
      ],
    };
  }
  const rows = before.length + 1;
  const columns = after.length + 1;
  const lengths = new Array(rows);
  for (let row = 0; row < rows; row += 1) {
    lengths[row] = new Int32Array(columns);
  }
  for (let row = before.length - 1; row >= 0; row -= 1) {
    for (let column = after.length - 1; column >= 0; column -= 1) {
      lengths[row][column] = before[row] === after[column]
        ? lengths[row + 1][column + 1] + 1
        : Math.max(lengths[row + 1][column], lengths[row][column + 1]);
    }
  }
  const result = [];
  let row = 0;
  let column = 0;
  let beforeLine = 1;
  let afterLine = 1;
  while (row < before.length && column < after.length) {
    if (before[row] === after[column]) {
      result.push({ kind: "same", text: before[row], beforeLine: beforeLine, afterLine: afterLine });
      row += 1;
      column += 1;
      beforeLine += 1;
      afterLine += 1;
    } else if (lengths[row + 1][column] >= lengths[row][column + 1]) {
      result.push({ kind: "remove", text: before[row], beforeLine: beforeLine, afterLine: null });
      row += 1;
      beforeLine += 1;
    } else {
      result.push({ kind: "add", text: after[column], beforeLine: null, afterLine: afterLine });
      column += 1;
      afterLine += 1;
    }
  }
  while (row < before.length) {
    result.push({ kind: "remove", text: before[row], beforeLine: beforeLine, afterLine: null });
    row += 1;
    beforeLine += 1;
  }
  while (column < after.length) {
    result.push({ kind: "add", text: after[column], beforeLine: null, afterLine: afterLine });
    column += 1;
    afterLine += 1;
  }
  return { fallback: false, lines: result };
}

function diffJson(beforeText, afterText) {
  const beforeTree = parseJsonTokens(beforeText);
  const afterTree = parseJsonTokens(afterText);
  const changes = [];
  diffNodes(beforeTree, afterTree, "$", changes);
  const beforePretty = `${formatNode(beforeTree, 0)}\n`;
  const afterPretty = `${formatNode(afterTree, 0)}\n`;
  const lineResult = diffLines(beforePretty, afterPretty);
  return {
    changes,
    lineDiff: lineResult.lines,
    lineDiffFallback: lineResult.fallback,
    lineDiffCellLimit: MAX_LINE_DIFF_CELLS,
    beforePretty,
    afterPretty,
    beforeLineCount: splitLines(beforePretty).length,
    afterLineCount: splitLines(afterPretty).length,
  };
}

module.exports = {
  JsonDiffError,
  MAX_LINE_DIFF_CELLS,
  diffJson,
  formatJson,
  parseJsonTokens,
};
