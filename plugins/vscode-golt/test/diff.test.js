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

test("duplicate object member names are rejected with a path and both offsets", () => {
  const duplicateError = (fn) => {
    try {
      fn();
    } catch (err) {
      return err;
    }
    assert.fail("expected a JsonDiffError");
  };

  const topLevel = duplicateError(() => parseJsonTokens('{"a":1,"a":2}'));
  assert.equal(topLevel instanceof JsonDiffError, true);
  assert.equal(topLevel.code, "duplicate-key");
  assert.equal(
    topLevel.message,
    'Duplicate object member name "a" at $.a (offset 7; first defined at offset 1). ' +
      "Rename or remove the duplicate member so the JSON structure has no ambiguous keys."
  );

  const nested = duplicateError(() => parseJsonTokens('{"outer":{"inner":1,"inner":2}}'));
  assert.equal(nested.code, "duplicate-key");
  assert.match(nested.message, /at \$\.outer\.inner /);
  assert.match(nested.message, /Rename or remove/);

  const escaped = duplicateError(() => parseJsonTokens('{"a":1,"\\u0061":2}'));
  assert.equal(escaped.code, "duplicate-key");
  assert.equal(
    escaped.message.includes('Duplicate object member name "\\u0061" at $.a (offset 7; first defined at offset 1).'),
    true,
    "the later escaped spelling is reported so the duplicate can be found verbatim"
  );

  const inArray = duplicateError(() => parseJsonTokens('[{"x":1,"x":2}]'));
  assert.equal(inArray.code, "duplicate-key");
  assert.match(inArray.message, /at \$\[0\]\.x /);

  const unusualKey = duplicateError(() => parseJsonTokens('{"a.b":1,"a.b":2}'));
  assert.equal(unusualKey.code, "duplicate-key");
  assert.match(unusualKey.message, /at \$\["a\.b"\] /);

  assert.throws(
    () => diffJson('{"a":1}', '{"a":2,"a":3}'),
    (err) => err instanceof JsonDiffError && err.code === "duplicate-key" && /at \$\.a /.test(err.message)
  );
  assert.throws(
    () => formatJson('{"a":1,"a":2}'),
    (err) => err instanceof JsonDiffError && err.code === "duplicate-key"
  );
});

function itemsDocument(count, lastValue) {
  const items = Array.from({ length: count }, (_, index) => (index === count - 1 ? lastValue : index));
  return `{"items":[${items.join(",")}]}\n`;
}

test("line diff falls back to a whole-file replacement above the cell limit", () => {
  // `{"items":[...1996 items]}` formats to 2000 lines: braces, key, array
  // brackets and one line per item. 2000 x 2000 cells sits exactly on the
  // 4,000,000 cell limit and still computes a minimal diff.
  const atLimit = diffJson(itemsDocument(1996, 0), itemsDocument(1996, 999999));
  assert.equal(atLimit.beforeLineCount, 2000);
  assert.equal(atLimit.afterLineCount, 2000);
  assert.equal(atLimit.lineDiffCellLimit, 4000000);
  assert.equal(atLimit.lineDiffFallback, false);
  assert.equal(atLimit.lineDiff.some((line) => line.kind === "same"), true);
  assert.equal(atLimit.lineDiff.filter((line) => line.kind === "remove").length, 1);
  assert.equal(atLimit.lineDiff.filter((line) => line.kind === "add").length, 1);

  const overLimit = diffJson(itemsDocument(1996, 0), itemsDocument(1997, 0));
  assert.equal(overLimit.beforeLineCount, 2000);
  assert.equal(overLimit.afterLineCount, 2001);
  assert.equal(2000 * 2001 > overLimit.lineDiffCellLimit, true);
  assert.equal(overLimit.lineDiffFallback, true);
  assert.equal(overLimit.lineDiff.length, 2000 + 2001);
  assert.deepEqual(
    overLimit.lineDiff.slice(0, 3),
    [
      { kind: "remove", text: "{", beforeLine: 1, afterLine: null },
      { kind: "remove", text: '  "items": [', beforeLine: 2, afterLine: null },
      { kind: "remove", text: "    0,", beforeLine: 3, afterLine: null },
    ]
  );
  const removed = overLimit.lineDiff.filter((line) => line.kind === "remove");
  const added = overLimit.lineDiff.filter((line) => line.kind === "add");
  assert.equal(removed.length, 2000);
  assert.equal(added.length, 2001);
  assert.equal(overLimit.lineDiff.some((line) => line.kind === "same"), false);
  assert.deepEqual(added[0], { kind: "add", text: "{", beforeLine: null, afterLine: 1 });
  assert.deepEqual(added[added.length - 1], { kind: "add", text: "}", beforeLine: null, afterLine: 2001 });
  assert.equal(removed[removed.length - 1].text, "}");
  assert.equal(removed[removed.length - 1].beforeLine, 2000);
});

test("large documents fall back to a whole-file replacement without a quadratic line diff", () => {
  const before = itemsDocument(12000, 0);
  const after = itemsDocument(12000, 999999);
  const started = Date.now();
  const diff = diffJson(before, after);
  const elapsed = Date.now() - started;

  assert.equal(diff.lineDiffFallback, true);
  assert.equal(diff.beforeLineCount, 12004);
  assert.equal(diff.afterLineCount, 12004);
  assert.equal(diff.lineDiff.length, 24008);
  assert.equal(diff.changes.length, 1);
  assert.deepEqual(diff.changes[0], { path: "$.items[11999]", kind: "changed", before: "0", after: "999999" });
  assert.ok(elapsed < 5000, `fallback diff took ${elapsed}ms`);
});
