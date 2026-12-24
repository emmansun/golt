"use strict";

const fs = require("node:fs");
const path = require("node:path");

const WRAPPER_RULES_KEY = "conversionRules";
// Matches lint's own limit for escaped JSON strings nested inside strings.
const MAX_ESCAPE_DEPTH = 16;
const INVALID_JSON = new Error("invalid JSON");

function isDigit(char) {
  return char >= "0" && char <= "9";
}

function isHex(char) {
  return isDigit(char) || (char >= "a" && char <= "f") || (char >= "A" && char <= "F");
}

function hexValue(char) {
  if (char >= "0" && char <= "9") {
    return char.charCodeAt(0) - 48;
  }
  if (char >= "a" && char <= "f") {
    return char.charCodeAt(0) - 87;
  }
  return char.charCodeAt(0) - 55;
}

// Lint spells plain path keys with this character set and quotes every other
// key with Go's strconv.Quote syntax.
function isPlainKey(key) {
  if (typeof key !== "string" || key.length === 0) {
    return false;
  }
  for (let index = 0; index < key.length; index++) {
    const code = key.charCodeAt(index);
    const allowed =
      code === 0x5f ||
      code === 0x24 ||
      (code >= 0x30 && code <= 0x39) ||
      (code >= 0x41 && code <= 0x5a) ||
      (code >= 0x61 && code <= 0x7a);
    if (!allowed) {
      return false;
    }
  }
  return true;
}

// Go's unicode.IsSpace, used by lint when trimming escaped JSON strings.
function isGoSpace(code) {
  return (
    code === 0x20 ||
    code === 0x09 ||
    code === 0x0a ||
    code === 0x0b ||
    code === 0x0c ||
    code === 0x0d ||
    code === 0x85 ||
    code === 0xa0 ||
    code === 0x1680 ||
    (code >= 0x2000 && code <= 0x200a) ||
    code === 0x2028 ||
    code === 0x2029 ||
    code === 0x202f ||
    code === 0x205f ||
    code === 0x3000
  );
}

function trimSpaceRange(text) {
  let start = 0;
  let end = text.length;
  while (start < end && isGoSpace(text.charCodeAt(start))) {
    start += 1;
  }
  while (end > start && isGoSpace(text.charCodeAt(end - 1))) {
    end -= 1;
  }
  return { start, end };
}

// readQuotedKey reads one Go double-quoted string literal used inside lint's
// ["..."] path step. strconv.Quote can emit Go-specific escapes such as \x01.
function readQuotedKey(text, start) {
  let index = start + 1;
  let value = "";
  while (index < text.length) {
    const char = text[index];
    if (char === "\"") {
      return { value, next: index + 1 };
    }
    if (char === "\\") {
      index += 1;
      if (index >= text.length) {
        return null;
      }
      const escape = text[index];
      switch (escape) {
        case "a":
          value += "\x07";
          index += 1;
          break;
        case "b":
          value += "\b";
          index += 1;
          break;
        case "f":
          value += "\f";
          index += 1;
          break;
        case "n":
          value += "\n";
          index += 1;
          break;
        case "r":
          value += "\r";
          index += 1;
          break;
        case "t":
          value += "\t";
          index += 1;
          break;
        case "v":
          value += "\v";
          index += 1;
          break;
        case "\\":
          value += "\\";
          index += 1;
          break;
        case "\"":
          value += "\"";
          index += 1;
          break;
        case "x": {
          const hex = text.slice(index + 1, index + 3);
          if (!/^[0-9a-fA-F]{2}$/.test(hex)) {
            return null;
          }
          value += String.fromCharCode(parseInt(hex, 16));
          index += 3;
          break;
        }
        case "u": {
          const hex = text.slice(index + 1, index + 5);
          if (!/^[0-9a-fA-F]{4}$/.test(hex)) {
            return null;
          }
          const code = parseInt(hex, 16);
          if (code >= 0xd800 && code <= 0xdfff) {
            return null;
          }
          value += String.fromCodePoint(code);
          index += 5;
          break;
        }
        case "U": {
          const hex = text.slice(index + 1, index + 9);
          if (!/^[0-9a-fA-F]{8}$/.test(hex)) {
            return null;
          }
          const code = parseInt(hex, 16);
          if (code > 0x10ffff || (code >= 0xd800 && code <= 0xdfff)) {
            return null;
          }
          value += String.fromCodePoint(code);
          index += 9;
          break;
        }
        default: {
          if (escape >= "0" && escape <= "7") {
            const digits = text.slice(index, index + 3);
            if (!/^[0-7]{3}$/.test(digits)) {
              return null;
            }
            const code = parseInt(digits, 8);
            if (code > 255) {
              return null;
            }
            value += String.fromCharCode(code);
            index += 3;
            break;
          }
          return null;
        }
      }
      continue;
    }
    if (char === "\n" || char === "\r" || char === "\u0000") {
      return null;
    }
    value += char;
    index += 1;
  }
  return null;
}

function parseJsonPath(value) {
  if (typeof value !== "string" || value.length === 0 || value[0] !== "$") {
    return null;
  }
  const steps = [];
  let index = 1;
  while (index < value.length) {
    const char = value[index];
    if (char === ".") {
      index += 1;
      const start = index;
      while (index < value.length && value[index] !== "." && value[index] !== "[") {
        index += 1;
      }
      const key = value.slice(start, index);
      if (!isPlainKey(key)) {
        return null;
      }
      steps.push({ type: "key", key });
      continue;
    }
    if (char === "[") {
      index += 1;
      if (index >= value.length) {
        return null;
      }
      if (value[index] === "\"") {
        const quoted = readQuotedKey(value, index);
        if (!quoted) {
          return null;
        }
        steps.push({ type: "key", key: quoted.value });
        index = quoted.next;
        if (value[index] !== "]") {
          return null;
        }
        index += 1;
        continue;
      }
      const start = index;
      while (index < value.length && isDigit(value[index])) {
        index += 1;
      }
      if (index === start || value[index] !== "]") {
        return null;
      }
      const parsed = Number(value.slice(start, index));
      if (!Number.isSafeInteger(parsed)) {
        return null;
      }
      steps.push({ type: "index", index: parsed });
      index += 1;
      continue;
    }
    return null;
  }
  return steps;
}

// parseView walks one JSON/JSONC view with a source-token scanner that matches
// golt's reader: comments are legal wherever whitespace is, strings use strict
// JSON escapes, and control characters are refused. boundaryAt maps a boundary
// offset in this view back to the original document offset, so nested views
// from escaped JSON strings compose into exact source ranges.
function parseView(text, boundaryAt, skipBom) {
  let pos = 0;

  function fail() {
    throw INVALID_JSON;
  }

  function skipSpace() {
    while (pos < text.length) {
      const char = text[pos];
      if (char === " " || char === "\t" || char === "\n" || char === "\r") {
        pos += 1;
        continue;
      }
      if (char !== "/") {
        return true;
      }
      if (pos + 1 >= text.length) {
        return false;
      }
      const next = text[pos + 1];
      if (next === "/") {
        pos += 2;
        while (pos < text.length && text[pos] !== "\n" && text[pos] !== "\r") {
          pos += 1;
        }
        continue;
      }
      if (next === "*") {
        const end = text.indexOf("*/", pos + 2);
        if (end === -1) {
          return false;
        }
        pos = end + 2;
        continue;
      }
      return false;
    }
    return true;
  }

  function parseStringNode() {
    const start = pos;
    pos += 1;
    let value = "";
    const localBounds = [pos];
    while (pos < text.length) {
      const char = text[pos];
      if (char === "\"") {
        pos += 1;
        const decodedBounds = new Array(localBounds.length);
        for (let index = 0; index < localBounds.length; index++) {
          decodedBounds[index] = boundaryAt(localBounds[index]);
        }
        return {
          kind: "string",
          start: boundaryAt(start),
          end: boundaryAt(pos),
          value,
          decodedBounds,
        };
      }
      if (char === "\\") {
        const escapeStart = pos;
        if (pos + 1 >= text.length) {
          fail();
        }
        const escape = text[pos + 1];
        if (escape === "u") {
          if (pos + 5 >= text.length) {
            fail();
          }
          for (let offset = 2; offset <= 5; offset++) {
            if (!isHex(text[pos + offset])) {
              fail();
            }
          }
          const code =
            (hexValue(text[pos + 2]) << 12) |
            (hexValue(text[pos + 3]) << 8) |
            (hexValue(text[pos + 4]) << 4) |
            hexValue(text[pos + 5]);
          const firstEnd = escapeStart + 6;
          pos = firstEnd;
          if (code >= 0xd800 && code <= 0xdfff) {
            let paired = false;
            if (pos + 5 < text.length && text[pos] === "\\" && text[pos + 1] === "u") {
              let validHex = true;
              for (let offset = 2; offset <= 5; offset++) {
                if (!isHex(text[pos + offset])) {
                  validHex = false;
                  break;
                }
              }
              if (validHex) {
                const low =
                  (hexValue(text[pos + 2]) << 12) |
                  (hexValue(text[pos + 3]) << 8) |
                  (hexValue(text[pos + 4]) << 4) |
                  hexValue(text[pos + 5]);
                if (code <= 0xdbff && low >= 0xdc00 && low <= 0xdfff) {
                  const point = ((code - 0xd800) << 10) + (low - 0xdc00) + 0x10000;
                  value += String.fromCodePoint(point);
                  localBounds.push(firstEnd);
                  pos += 6;
                  localBounds.push(pos);
                  paired = true;
                }
              }
            }
            if (!paired) {
              value += "\uFFFD";
              localBounds.push(pos);
            }
          } else {
            value += String.fromCharCode(code);
            localBounds.push(pos);
          }
          continue;
        }
        let decoded;
        switch (escape) {
          case "\"":
            decoded = "\"";
            break;
          case "\\":
            decoded = "\\";
            break;
          case "/":
            decoded = "/";
            break;
          case "b":
            decoded = "\b";
            break;
          case "f":
            decoded = "\f";
            break;
          case "n":
            decoded = "\n";
            break;
          case "r":
            decoded = "\r";
            break;
          case "t":
            decoded = "\t";
            break;
          default:
            fail();
        }
        value += decoded;
        pos = escapeStart + 2;
        localBounds.push(pos);
        continue;
      }
      if (char.charCodeAt(0) < 0x20) {
        fail();
      }
      value += char;
      pos += 1;
      localBounds.push(pos);
    }
    fail();
  }

  function parseNumberNode() {
    const start = pos;
    if (text[pos] === "-") {
      pos += 1;
      if (pos >= text.length) {
        fail();
      }
    }
    if (text[pos] === "0") {
      pos += 1;
    } else if (text[pos] >= "1" && text[pos] <= "9") {
      pos += 1;
      while (pos < text.length && isDigit(text[pos])) {
        pos += 1;
      }
    } else {
      fail();
    }
    if (text[pos] === ".") {
      pos += 1;
      if (pos >= text.length || !isDigit(text[pos])) {
        fail();
      }
      while (pos < text.length && isDigit(text[pos])) {
        pos += 1;
      }
    }
    if (text[pos] === "e" || text[pos] === "E") {
      pos += 1;
      if (text[pos] === "+" || text[pos] === "-") {
        pos += 1;
      }
      if (pos >= text.length || !isDigit(text[pos])) {
        fail();
      }
      while (pos < text.length && isDigit(text[pos])) {
        pos += 1;
      }
    }
    return {
      kind: "number",
      start: boundaryAt(start),
      end: boundaryAt(pos),
      value: text.slice(start, pos),
    };
  }

  function parseLiteralNode(word, value) {
    const start = pos;
    for (let index = 0; index < word.length; index++) {
      if (pos + index >= text.length || text[pos + index] !== word[index]) {
        fail();
      }
    }
    pos += word.length;
    return { kind: "literal", start: boundaryAt(start), end: boundaryAt(pos), value };
  }

  function parseObject(depth) {
    const start = pos;
    pos += 1;
    if (!skipSpace()) {
      fail();
    }
    const byKey = new Map();
    if (pos < text.length && text[pos] === "}") {
      pos += 1;
      return { kind: "object", start: boundaryAt(start), end: boundaryAt(pos), byKey };
    }
    for (;;) {
      if (pos >= text.length || text[pos] !== "\"") {
        fail();
      }
      const keyNode = parseStringNode();
      const key = keyNode.value;
      if (!skipSpace() || pos >= text.length || text[pos] !== ":") {
        fail();
      }
      pos += 1;
      const valueNode = parseValue(depth + 1);
      const existing = byKey.get(key);
      if (existing) {
        existing.count += 1;
      } else {
        byKey.set(key, { value: valueNode, count: 1 });
      }
      if (!skipSpace() || pos >= text.length) {
        fail();
      }
      const char = text[pos];
      if (char === ",") {
        pos += 1;
        if (!skipSpace()) {
          fail();
        }
        continue;
      }
      if (char === "}") {
        pos += 1;
        return { kind: "object", start: boundaryAt(start), end: boundaryAt(pos), byKey };
      }
      fail();
    }
  }

  function parseArray(depth) {
    const start = pos;
    pos += 1;
    if (!skipSpace()) {
      fail();
    }
    const items = [];
    if (pos < text.length && text[pos] === "]") {
      pos += 1;
      return { kind: "array", start: boundaryAt(start), end: boundaryAt(pos), items };
    }
    for (;;) {
      items.push(parseValue(depth + 1));
      if (!skipSpace() || pos >= text.length) {
        fail();
      }
      const char = text[pos];
      if (char === ",") {
        pos += 1;
        if (!skipSpace()) {
          fail();
        }
        continue;
      }
      if (char === "]") {
        pos += 1;
        return { kind: "array", start: boundaryAt(start), end: boundaryAt(pos), items };
      }
      fail();
    }
  }

  function parseValue(depth) {
    if (depth > 10000) {
      fail();
    }
    if (!skipSpace() || pos >= text.length) {
      fail();
    }
    const char = text[pos];
    if (char === "{") {
      return parseObject(depth);
    }
    if (char === "[") {
      return parseArray(depth);
    }
    if (char === "\"") {
      return parseStringNode();
    }
    if (char === "t") {
      return parseLiteralNode("true", true);
    }
    if (char === "f") {
      return parseLiteralNode("false", false);
    }
    if (char === "n") {
      return parseLiteralNode("null", null);
    }
    if (char === "-" || isDigit(char)) {
      return parseNumberNode();
    }
    return fail();
  }

  try {
    if (skipBom && text.charCodeAt(0) === 0xfeff) {
      pos = 1;
    }
    if (!skipSpace() || pos >= text.length) {
      return null;
    }
    const root = parseValue(0);
    if (!skipSpace() || pos !== text.length) {
      return null;
    }
    return root;
  } catch {
    return null;
  }
}

// enterEscapedString parses a string value as the JSON/JSONC view lint checks
// after trimming it, mapping every nested offset through the outer string's
// escape-aware offset table.
function enterEscapedString(node) {
  if (Object.prototype.hasOwnProperty.call(node, "escapedRoot")) {
    return node.escapedRoot;
  }
  let parsed = null;
  if (typeof node.value === "string" && Array.isArray(node.decodedBounds)) {
    const range = trimSpaceRange(node.value);
    if (range.end > range.start) {
      const trimmed = node.value.slice(range.start, range.end);
      const outerBounds = node.decodedBounds;
      const base = range.start;
      parsed = parseView(trimmed, (index) => outerBounds[base + index], false);
    }
  }
  node.escapedRoot = parsed;
  return parsed;
}

function findNodeSpan(root, steps) {
  let node = root;
  let escapes = 0;
  for (let index = 0; index < steps.length; index++) {
    while (node && node.kind === "string") {
      if (escapes >= MAX_ESCAPE_DEPTH) {
        return null;
      }
      node = enterEscapedString(node);
      escapes += 1;
    }
    if (!node) {
      return null;
    }
    const step = steps[index];
    if (step.type === "key") {
      if (node.kind !== "object") {
        return null;
      }
      const member = node.byKey.get(step.key);
      if (!member || member.count !== 1) {
        return null;
      }
      node = member.value;
      continue;
    }
    if (node.kind !== "array") {
      return null;
    }
    if (step.index < 0 || step.index >= node.items.length) {
      return null;
    }
    node = node.items[step.index];
  }
  if (!node) {
    return null;
  }
  return { startOffset: node.start, endOffset: node.end };
}

function computeLineStarts(text) {
  const starts = [0];
  for (let index = 0; index < text.length; index++) {
    const code = text.charCodeAt(index);
    if (code === 13) {
      if (text.charCodeAt(index + 1) === 10) {
        index += 1;
      }
      starts.push(index + 1);
    } else if (code === 10) {
      starts.push(index + 1);
    }
  }
  return starts;
}

function offsetToPosition(lineStarts, offset) {
  let low = 0;
  let high = lineStarts.length - 1;
  while (low < high) {
    const mid = Math.ceil((low + high) / 2);
    if (lineStarts[mid] <= offset) {
      low = mid;
    } else {
      high = mid - 1;
    }
  }
  return { line: low, character: offset - lineStarts[low] };
}

function prefixWrappedPath(value) {
  if (typeof value !== "string") {
    return value;
  }
  if (value === "$") {
    return `$.${WRAPPER_RULES_KEY}`;
  }
  if (value.startsWith("$")) {
    return `$.${WRAPPER_RULES_KEY}${value.slice(1)}`;
  }
  return value;
}

// VS Code text documents do not include a leading UTF-8 BOM in the buffer,
// so a first-line column must not count the BOM code unit as document text.
function offsetToDocumentPosition(lineStarts, bomLength, offset) {
  const position = offsetToPosition(lineStarts, offset);
  if (position.line === 0 && bomLength > 0) {
    position.character = Math.max(0, position.character - bomLength);
  }
  return position;
}

function buildSourceIndex(text) {
  const sourceText = String(text);
  const lineStarts = computeLineStarts(sourceText);
  const bomLength = sourceText.charCodeAt(0) === 0xfeff ? 1 : 0;
  const root = parseView(sourceText, (index) => index, true);
  return { text: sourceText, lineStarts, bomLength, root };
}

function rangeForIndex(index, lintPath, wrapped) {
  if (!index.root || typeof lintPath !== "string" || lintPath.length === 0) {
    return null;
  }
  const targetPath = wrapped ? prefixWrappedPath(lintPath) : lintPath;
  const steps = parseJsonPath(targetPath);
  if (!steps) {
    return null;
  }
  const span = findNodeSpan(index.root, steps);
  if (!span) {
    return null;
  }
  return {
    startOffset: span.startOffset,
    endOffset: span.endOffset,
    start: offsetToDocumentPosition(index.lineStarts, index.bomLength, span.startOffset),
    end: offsetToDocumentPosition(index.lineStarts, index.bomLength, span.endOffset),
  };
}

function findPathRange(text, lintPath, options = {}) {
  if (typeof text !== "string") {
    return null;
  }
  const index = buildSourceIndex(text);
  return rangeForIndex(index, lintPath, options.wrapped === true);
}

function normalizedPath(value) {
  if (typeof value !== "string" || value.length === 0) {
    return null;
  }
  try {
    const resolved = path.resolve(value);
    return process.platform === "win32" ? resolved.toLowerCase() : resolved;
  } catch {
    return value;
  }
}

// A related location is mapped only when it names the same source document as
// the linted file and its path resolves to an exact range. Locations naming no
// source or another source stay in the Webview.
function relatedBelongsToSource(related, finding, sourcePath) {
  const relatedSource = related && typeof related.source === "string" ? related.source : "";
  if (!relatedSource) {
    return false;
  }
  const relatedKey = normalizedPath(relatedSource);
  if (!relatedKey) {
    return false;
  }
  for (const candidate of [finding && finding.source, sourcePath]) {
    const candidateKey = normalizedPath(candidate);
    if (candidateKey && candidateKey === relatedKey) {
      return true;
    }
  }
  return false;
}

function lintDiagnostics(lintReport, text, options = {}) {
  if (!lintReport || !Array.isArray(lintReport.findings) || typeof text !== "string") {
    return [];
  }
  const index = buildSourceIndex(text);
  if (!index.root) {
    return [];
  }
  const wrapped = options.wrapped === true;
  const sourcePath = typeof options.sourcePath === "string" ? options.sourcePath : "";
  const descriptors = [];
  for (const finding of lintReport.findings) {
    if (!finding || typeof finding !== "object" || typeof finding.path !== "string" || !finding.path) {
      continue;
    }
    const range = rangeForIndex(index, finding.path, wrapped);
    if (!range) {
      continue;
    }
    const related = [];
    if (Array.isArray(finding.related)) {
      for (const item of finding.related) {
        if (!item || typeof item.path !== "string" || !item.path) {
          continue;
        }
        if (!relatedBelongsToSource(item, finding, sourcePath)) {
          continue;
        }
        const relatedRange = rangeForIndex(index, item.path, wrapped);
        if (!relatedRange) {
          continue;
        }
        related.push({
          source: typeof item.source === "string" ? item.source : "",
          path: item.path,
          range: relatedRange,
        });
      }
    }
    descriptors.push({
      code: typeof finding.code === "string" ? finding.code : "",
      severity: finding.severity === "error" ? "error" : "warning",
      message: typeof finding.message === "string" ? finding.message : "",
      source: typeof finding.source === "string" ? finding.source : "",
      path: finding.path,
      range,
      related,
    });
  }
  return descriptors;
}

function readSourceText(sourcePath) {
  if (typeof sourcePath !== "string" || sourcePath.length === 0) {
    return null;
  }
  try {
    return fs.readFileSync(path.resolve(sourcePath), "utf8");
  } catch {
    return null;
  }
}

module.exports = {
  WRAPPER_RULES_KEY,
  findPathRange,
  lintDiagnostics,
  parseJsonPath,
  readSourceText,
  offsetToPosition,
  computeLineStarts,
};
