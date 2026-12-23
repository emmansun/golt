"use strict";

const assert = require("node:assert/strict");
const test = require("node:test");

const { JsonDiffError, diffJson, formatJson, parseJsonTokens } = require("../src/diff");

test("parseJsonTokens keeps number literals and object member order exactly", () => {
  const root = parseJsonTokens('{"z":9007199254740993,"a":1.0,"nested":{"b":2,"a":1}}');
  assert.equal(root.type, "object");
  assert.deepEqual(root.members.map((member) => member.key), ["z", "a", "nested"]);
  assert.equal(root.members[0].value.raw, "9007199254740993");
  assert.equal(root.members[1].value.raw, "1.0");
  assert.deepEqual(root.members[2].value.members.map((member) => member.key), ["b", "a"]);
  assert.equal(root.members[2].value.members[0].value.raw, "2");
});

test("parseJsonTokens accepts JSONC comments and keeps comment markers inside strings", () => {
  const tree = parseJsonTokens('\uFEFF{\n  // a comment\n  "url": "http://example.com/*keep*/",\n  "a": 1 /* trailing */\n}\n');
  assert.deepEqual(tree.members.map((member) => member.key), ["url", "a"]);
  assert.equal(tree.members[0].value.value, "http://example.com/*keep*/");
  assert.equal(tree.members[1].value.raw, "1");
});

test("formatJson pretty-prints from raw tokens without reserializing numbers or reordering members", () => {
  const text = formatJson('{"z":9007199254740993,"a":1.0,"list":[1,2]}');
  assert.equal(
    text,
    '{\n  "z": 9007199254740993,\n  "a": 1.0,\n  "list": [\n    1,\n    2\n  ]\n}\n'
  );
});

test("diffJson reports changed numeric literals and reordered members without converting them to JavaScript numbers", () => {
  const before = '{"a":1.0,"big":9007199254740993,"keep":"x"}\n';
  const after = '{"big":9007199254740993,"a":1,"keep":"x"}\n';
  const diff = diffJson(before, after);

  assert.deepEqual(diff.changes, [
    { path: "$.a", kind: "changed", before: "1.0", after: "1" },
    { path: "$", kind: "order", before: "a, big, keep", after: "big, a, keep" },
  ]);
  assert.equal(diff.beforePretty.includes('"a": 1.0'), true);
  assert.equal(diff.afterPretty.includes('"a": 1'), true);
  assert.equal(diff.afterPretty.includes('"big": 9007199254740993'), true);
  assert.equal(diff.beforePretty.includes("9007199254740992"), false, "the large integer must not be rounded");
});

test("diffJson reports added, removed, type-changed and array element changes with JSON paths", () => {
  const before = '{"a":1,"b":[1,2],"c":"old","d":true}';
  const after = '{"a":"1","b":[1],"c":"new","e":null}';
  const diff = diffJson(before, after);

  assert.deepEqual(diff.changes, [
    { path: "$.a", kind: "type-changed", before: "1", after: '"1"' },
    { path: "$.b[1]", kind: "removed", before: "2", after: null },
    { path: "$.c", kind: "changed", before: '"old"', after: '"new"' },
    { path: "$.d", kind: "removed", before: "true", after: null },
    { path: "$.e", kind: "added", before: null, after: "null" },
  ]);
});

test("diffJson escapes unusual member names in JSON paths", () => {
  const diff = diffJson('{"a.b":1}', '{"a.b":2}');
  assert.deepEqual(diff.changes, [{ path: '$["a.b"]', kind: "changed", before: "1", after: "2" }]);
});

test("diffJson reports identical documents as unchanged", () => {
  const diff = diffJson('{"a":1.0,"big":9007199254740993}', '{"a":1.0,"big":9007199254740993}');
  assert.deepEqual(diff.changes, []);
  assert.equal(diff.lineDiff.every((line) => line.kind === "same"), true);
});

test("diffJson line diff marks removed and added lines with source line numbers", () => {
  const diff = diffJson('{\n  "a": 1\n}\n', '{\n  "a": 2,\n  "b": 3\n}\n');
  assert.deepEqual(
    diff.lineDiff.map((line) => line.kind),
    ["same", "remove", "add", "add", "same"]
  );
  const removed = diff.lineDiff.filter((line) => line.kind === "remove");
  const added = diff.lineDiff.filter((line) => line.kind === "add");
  assert.deepEqual(removed, [{ kind: "remove", text: '  "a": 1', beforeLine: 2, afterLine: null }]);
  assert.deepEqual(added, [
    { kind: "add", text: '  "a": 2,', beforeLine: null, afterLine: 2 },
    { kind: "add", text: '  "b": 3', beforeLine: null, afterLine: 3 },
  ]);
  const beforeLines = diff.lineDiff
    .filter((line) => line.kind === "same" || line.kind === "remove")
    .map((line) => line.text);
  const afterLines = diff.lineDiff
    .filter((line) => line.kind === "same" || line.kind === "add")
    .map((line) => line.text);
  assert.equal(`${beforeLines.join("\n")}\n`, diff.beforePretty);
  assert.equal(`${afterLines.join("\n")}\n`, diff.afterPretty);
  assert.equal(diff.beforeLineCount, 3);
  assert.equal(diff.afterLineCount, 4);
});

test("invalid JSON throws JsonDiffError", () => {
  assert.throws(
    () => parseJsonTokens('{"a": }'),
    (err) => err instanceof JsonDiffError && err.code === "invalid-json"
  );
  assert.throws(
    () => diffJson("{", "{}"),
    (err) => err instanceof JsonDiffError && err.code === "invalid-json"
  );
});
