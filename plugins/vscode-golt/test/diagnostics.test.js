"use strict";

const assert = require("node:assert/strict");
const test = require("node:test");

const {
  computeLineStarts,
  findPathRange,
  lintDiagnostics,
  offsetToPosition,
  parseJsonPath,
} = require("../src/diagnostics");

function sliceFor(text, lintPath, options) {
  const range = findPathRange(text, lintPath, options);
  assert.ok(range, `expected ${lintPath} to map to a source range`);
  return text.slice(range.startOffset, range.endOffset);
}

function rangeFor(text, lintPath, options) {
  const range = findPathRange(text, lintPath, options);
  assert.ok(range, `expected ${lintPath} to map to a source range`);
  return range;
}

test("parseJsonPath reads plain, quoted and indexed steps", () => {
  assert.deepEqual(parseJsonPath("$"), []);
  assert.deepEqual(parseJsonPath("$.rules[0].from"), [
    { type: "key", key: "rules" },
    { type: "index", index: 0 },
    { type: "key", key: "from" },
  ]);
  assert.deepEqual(parseJsonPath('$["a.b"][2]["quote\\"key"]'), [
    { type: "key", key: "a.b" },
    { type: "index", index: 2 },
    { type: "key", key: 'quote"key' },
  ]);
  // Lint writes non-plain keys with Go strconv.Quote syntax.
  assert.deepEqual(parseJsonPath('$["\\x01"]'), [{ type: "key", key: "\x01" }]);
  assert.deepEqual(parseJsonPath('$["line\\nbreak"]'), [{ type: "key", key: "line\nbreak" }]);
  assert.deepEqual(parseJsonPath('$["\\U0001F600"]'), [{ type: "key", key: "😀" }]);

  for (const invalid of ["", "a.b", "$.", "$..a", "$[]", "$[x]", "$[-1]", "$[0", '$["a"', "$\"a\""]) {
    assert.equal(parseJsonPath(invalid), null, `${invalid} should not parse`);
  }
});

test("maps nested objects, arrays and scalar token ranges", () => {
  const text =
    '{\n' +
    '  "rules": [\n' +
    '    { "from": "a", "to": "b" },\n' +
    '    { "from": "c", "to": "d" }\n' +
    '  ],\n' +
    '  "count": -12.5e+2,\n' +
    '  "flag": true,\n' +
    '  "empty": null\n' +
    '}\n';

  const root = rangeFor(text, "$");
  assert.equal(root.startOffset, 0);
  assert.equal(text.slice(root.startOffset, root.endOffset), text.trimEnd());
  assert.equal(sliceFor(text, "$.rules"), '[\n    { "from": "a", "to": "b" },\n    { "from": "c", "to": "d" }\n  ]');
  assert.equal(sliceFor(text, "$.rules[0].from"), '"a"');
  assert.equal(sliceFor(text, "$.rules[1].to"), '"d"');
  assert.equal(sliceFor(text, "$.count"), "-12.5e+2");
  assert.equal(sliceFor(text, "$.flag"), "true");
  assert.equal(sliceFor(text, "$.empty"), "null");

  const target = rangeFor(text, "$.rules[1].to");
  const line = text.split("\n")[3];
  assert.equal(target.start.line, 3);
  assert.equal(target.start.character, line.indexOf('"d"'));
  assert.equal(target.end.line, 3);
  assert.equal(target.end.character, line.indexOf('"d"') + 3);

  assert.equal(findPathRange(text, "$.rules[2]"), null);
  assert.equal(findPathRange(text, "$.rules[0].missing"), null);
  assert.equal(findPathRange(text, "$.rules.from"), null);
  assert.equal(findPathRange(text, "$.count[0]"), null);
  const noPath = text.slice(0, text.indexOf("flag"));
  assert.equal(findPathRange(noPath, "$.flag"), null, "malformed documents yield no range");
});

test("matches escaped keys and Go-quoted non-plain keys", () => {
  const text =
    '{\n' +
    '  "a\\u0062": 1,\n' +
    '  "a.b": 2,\n' +
    '  "quote\\"key": 3,\n' +
    '  "line\\nbreak": 4,\n' +
    '  "\\u00e9": 5,\n' +
    '  "\\u0001x": 6,\n' +
    '  "\\ud83d\\ude00": 7\n' +
    '}\n';

  assert.equal(sliceFor(text, "$.ab"), "1");
  assert.equal(sliceFor(text, '$["a.b"]'), "2");
  assert.equal(sliceFor(text, '$["quote\\"key"]'), "3");
  assert.equal(sliceFor(text, '$["line\\nbreak"]'), "4");
  assert.equal(sliceFor(text, '$["é"]'), "5");
  assert.equal(sliceFor(text, '$["\\u00e9"]'), "5");
  assert.equal(sliceFor(text, '$["\\x01x"]'), "6");
  assert.equal(sliceFor(text, '$["😀"]'), "7");
  assert.equal(sliceFor(text, '$["\\U0001F600"]'), "7");
});

test("duplicate object member names are ambiguous and stay unmapped", () => {
  const text =
    '{\n' +
    '  "a": 1,\n' +
    '  "a": 2,\n' +
    '  "\\u0062": 3,\n' +
    '  "b": 4,\n' +
    '  "unique": 5,\n' +
    '  "nested": { "x": 1, "x": 2, "y": 6 }\n' +
    '}\n';

  assert.equal(findPathRange(text, "$.a"), null);
  assert.equal(findPathRange(text, "$.b"), null, "escaped and plain spellings name the same member");
  assert.equal(findPathRange(text, "$.nested.x"), null);
  assert.equal(sliceFor(text, "$.unique"), "5");
  assert.equal(sliceFor(text, "$.nested.y"), "6");
});

test("maps paths inside escaped JSON strings back through escape offsets", () => {
  const inner = '[{"operation":"bogus"}]';
  const outer = JSON.stringify(inner);
  const tableInner = '  {"rules":[{"fn":"nope"}]}  ';
  const tableOuter = JSON.stringify(tableInner);
  const text = '{\n  "config": ' + outer + ',\n  "table": ' + tableOuter + '\n}\n';

  assert.equal(sliceFor(text, "$.config"), outer);
  assert.equal(sliceFor(text, "$.config[0]"), '{\\"operation\\":\\"bogus\\"}');
  assert.equal(sliceFor(text, "$.config[0].operation"), '\\"bogus\\"');
  assert.equal(sliceFor(text, "$.table.rules[0].fn"), '\\"nope\\"');
  assert.equal(sliceFor(text, "$.table.rules[0]"), '{\\"fn\\":\\"nope\\"}');

  const target = rangeFor(text, "$.config[0].operation");
  assert.equal(text.slice(target.startOffset, target.startOffset + 2), '\\"');
  assert.equal(text.slice(target.endOffset - 2, target.endOffset), '\\"');

  assert.equal(findPathRange(text, "$.config[0].missing"), null);
  assert.equal(findPathRange(text, "$.config[5]"), null);
  assert.equal(findPathRange(text, "$.table.missing"), null);

  const malformed = '{\n  "bad": "[{\\"operation\\":}]"\n}\n';
  assert.equal(findPathRange(malformed, "$.bad[0].operation"), null);
});

test("composes mapping through multiple nested escaped JSON strings", () => {
  const deepest = '{"v": 42}';
  const level = JSON.stringify({ inner: deepest });
  const text = '{"payload": ' + JSON.stringify(level) + '}';

  assert.equal(sliceFor(text, "$.payload.inner.v"), "42");
  assert.equal(findPathRange(text, "$.payload.inner.missing"), null);
  assert.equal(findPathRange(text, "$.payload.other.v"), null);
});

test("handles JSONC comments, including comment markers inside strings", () => {
  const text =
    "// leading note\n" +
    "{\n" +
    "  /* block\n" +
    "     comment */\n" +
    '  "a": 1, // trailing\n' +
    '  "b": /* inline */ [2, 3],\n' +
    '  "c": "// not a comment /* neither */"\n' +
    "}\n";

  assert.equal(sliceFor(text, "$.a"), "1");
  assert.equal(sliceFor(text, "$.b[1]"), "3");
  assert.equal(sliceFor(text, "$.c"), '"// not a comment /* neither */"');
  const root = rangeFor(text, "$");
  assert.equal(text.slice(root.startOffset, root.endOffset).startsWith("{"), true);
  assert.equal(root.startOffset, text.indexOf("{"));

  assert.equal(findPathRange('{"a":1 /* unclosed', "$.a"), null);
  assert.equal(findPathRange('{\n  "a": 1, // trailing comma\n}\n', "$.a"), null);
});

test("preserves BOM offsets and reports first-line columns without the BOM code unit", () => {
  const singleLine = '\uFEFF{"a":"b"}';
  const singleRange = rangeFor(singleLine, "$.a");
  assert.equal(singleRange.startOffset, 6);
  assert.equal(singleRange.endOffset, 9);
  // VS Code text documents exclude the BOM from the buffer, so columns on the
  // first line are measured from the first visible character.
  assert.deepEqual(singleRange.start, { line: 0, character: 5 });
  assert.deepEqual(singleRange.end, { line: 0, character: 8 });
  assert.equal(sliceFor(singleLine, "$.a"), '"b"');
  const root = rangeFor(singleLine, "$");
  assert.equal(root.startOffset, 1);
  assert.deepEqual(root.start, { line: 0, character: 0 });
  assert.deepEqual(root.end, { line: 0, character: singleLine.length - 1 });

  const multiLine = '\uFEFF{\n  "a": "b"\n}\n';
  const multiRange = rangeFor(multiLine, "$.a");
  assert.equal(multiRange.startOffset, 1 + multiLine.slice(1).indexOf('"b"'));
  assert.deepEqual(multiRange.start, { line: 1, character: 7 });
  assert.equal(sliceFor(multiLine, "$.a"), '"b"');
});

test("computes CRLF and CR positions from raw offsets", () => {
  const text = '{\r\n  "first": 1,\r\n  "second": [\r\n    "target"\r\n  ]\r\n}\r\n';
  const range = rangeFor(text, "$.second[0]");
  assert.equal(sliceFor(text, "$.second[0]"), '"target"');
  assert.equal(range.startOffset, text.indexOf('"target"'));
  assert.equal(range.endOffset, text.indexOf('"target"') + '"target"'.length);
  assert.deepEqual(range.start, { line: 3, character: 4 });
  assert.deepEqual(range.end, { line: 3, character: 12 });

  const lineStarts = computeLineStarts("a\r\nb\rc\nd");
  assert.deepEqual(lineStarts, [0, 3, 5, 7]);
  assert.deepEqual(offsetToPosition(lineStarts, 5), { line: 2, character: 0 });
});

test("counts UTF-16 columns and matches surrogate pair keys", () => {
  const text = '{"emoji":"😀", "target": "x"}\n';
  const range = rangeFor(text, "$.target");
  assert.equal(sliceFor(text, "$.target"), '"x"');
  assert.equal(range.startOffset, text.indexOf('"x"'));
  assert.equal(range.start.character, text.indexOf('"x"'));
  assert.equal(range.end.character, text.indexOf('"x"') + 3);

  const escapedKey = '{"\\ud83d\\ude00": 1}';
  assert.equal(sliceFor(escapedKey, '$["😀"]'), "1");
  const rawKey = '{"😀": 2}';
  assert.equal(sliceFor(rawKey, '$["\\U0001F600"]'), "2");
});

test("malformed JSON and JSONC sources never produce a range", () => {
  const cases = [
    "",
    "   // only a comment\n",
    "[1,]",
    '{"a":1,}',
    '{"a":"\\x"}',
    '{"a":"line\nbreak"}',
    '{"a":1} extra',
    "{'a':1}",
    '{"a":01}',
    '{"a":1.}',
    '{"a":+1}',
    '{"a":truex}',
    '{"a":1 /* unclosed',
    '{"a":1 / not a comment}',
  ];
  for (const text of cases) {
    assert.equal(findPathRange(text, "$.a"), null, `expected no range for ${JSON.stringify(text)}`);
    assert.equal(findPathRange(text, "$"), null, `expected no root range for ${JSON.stringify(text)}`);
  }
  assert.equal(sliceFor("null", "$"), "null");
  assert.equal(sliceFor('{"a": null}', "$.a"), "null");
});

test("maps wrapped conversionRules paths into the wrapper source", () => {
  const wrapper =
    "{\n" +
    "  // rules extracted for the CLI\n" +
    '  "name": "wrapper",\n' +
    '  "conversionRules": [\n' +
    '    { "operation": "bogus", "spec": {} }\n' +
    "  ]\n" +
    "}\n";

  assert.equal(sliceFor(wrapper, "$[0].operation", { wrapped: true }), '"bogus"');
  assert.equal(
    sliceFor(wrapper, "$", { wrapped: true }),
    '[\n    { "operation": "bogus", "spec": {} }\n  ]'
  );
  assert.equal(findPathRange(wrapper, "$[1].operation", { wrapped: true }), null);

  const escapedKey = '{"conversion\\u0052ules":[{"a":1}]}';
  assert.equal(sliceFor(escapedKey, "$[0].a", { wrapped: true }), "1");

  const duplicateWrapper = '{"conversionRules":[{"a":1}],"conversionRules":[{"a":2}]}';
  assert.equal(findPathRange(duplicateWrapper, "$[0].a", { wrapped: true }), null);

  const plainSpec = '[{"operation":"shift"}]';
  assert.equal(findPathRange(plainSpec, "$[0]", { wrapped: true }), null);
});

test("lintDiagnostics maps primary findings, severity and resolvable related locations", () => {
  const sourcePath = "workspace/rules.json";
  const text =
    '{\n' +
    '  "rules": [\n' +
    '    { "ruleSetId": "a", "version": 1, "fn": "nope" },\n' +
    '    { "ruleSetId": "a", "version": 1, "fn": "still-nope" }\n' +
    '  ]\n' +
    '}\n';
  const report = {
    schemaVersion: 1,
    findings: [
      {
        code: "unknown-function",
        severity: "error",
        message: "unknown modifier function",
        source: sourcePath,
        path: "$.rules[0].fn",
      },
      {
        code: "duplicate-rule-set",
        severity: "error",
        message: "ruleSetId already appears",
        source: sourcePath,
        path: "$.rules[1]",
        related: [
          { source: sourcePath, path: "$.rules[0]" },
          { source: sourcePath, path: "$.rules[9]" },
          { source: "workspace/other.json", path: "$.rules[0]" },
          { path: "$.rules[1]" },
        ],
      },
      {
        code: "unmapped",
        severity: "warning",
        message: "missing target",
        source: sourcePath,
        path: "$.missing",
      },
      { code: "no-path", severity: "warning", message: "no path" },
    ],
  };

  const descriptors = lintDiagnostics(report, text, { sourcePath });
  assert.equal(descriptors.length, 2);
  assert.equal(descriptors[0].code, "unknown-function");
  assert.equal(descriptors[0].severity, "error");
  assert.equal(descriptors[0].message, "unknown modifier function");
  assert.equal(descriptors[0].path, "$.rules[0].fn");
  assert.equal(text.slice(descriptors[0].range.startOffset, descriptors[0].range.endOffset), '"nope"');
  assert.deepEqual(descriptors[0].related, []);

  assert.equal(descriptors[1].code, "duplicate-rule-set");
  assert.equal(
    text.slice(descriptors[1].range.startOffset, descriptors[1].range.endOffset),
    '{ "ruleSetId": "a", "version": 1, "fn": "still-nope" }'
  );
  assert.equal(descriptors[1].related.length, 1, "unresolved, other-source and source-less related stay in the Webview");
  assert.equal(descriptors[1].related[0].path, "$.rules[0]");
  assert.equal(
    text.slice(descriptors[1].related[0].range.startOffset, descriptors[1].related[0].range.endOffset),
    '{ "ruleSetId": "a", "version": 1, "fn": "nope" }'
  );

  const warning = lintDiagnostics(
    {
      findings: [
        {
          code: "escaped-json",
          severity: "warning",
          message: "string holds escaped JSON",
          source: sourcePath,
          path: "$.payload",
        },
      ],
    },
    '{"payload": "[{\\"operation\\":\\"bogus\\"}]"}',
    { sourcePath }
  );
  assert.equal(warning.length, 1);
  assert.equal(warning[0].severity, "warning");

  assert.deepEqual(lintDiagnostics(null, text, { sourcePath }), []);
  assert.deepEqual(lintDiagnostics({ findings: [] }, text, { sourcePath }), []);
  assert.deepEqual(lintDiagnostics(report, "{ not json", { sourcePath }), []);
});

test("lintDiagnostics maps nested escaped JSON findings and wrapped related locations", () => {
  const inner = '[{"operation":"bogus"}]';
  const text = '{"config": ' + JSON.stringify(inner) + '}';
  const sourcePath = "workspace/spec.json";
  const escaped = lintDiagnostics(
    {
      findings: [
        { code: "escaped-json", severity: "warning", message: "escaped", source: sourcePath, path: "$.config" },
        {
          code: "unknown-operation",
          severity: "error",
          message: "unknown operation",
          source: sourcePath,
          path: "$.config[0].operation",
        },
      ],
    },
    text,
    { sourcePath }
  );
  assert.equal(escaped.length, 2);
  assert.equal(text.slice(escaped[0].range.startOffset, escaped[0].range.endOffset), JSON.stringify(inner));
  assert.equal(text.slice(escaped[1].range.startOffset, escaped[1].range.endOffset), '\\"bogus\\"');

  const wrapperPath = "workspace/wrapper.json";
  const stagedPath = "tmp/golt-wrapper/spec.json";
  const wrapper =
    '{\n' +
    '  "conversionRules": [\n' +
    '    { "ruleSetId": "r", "version": 1 },\n' +
    '    { "ruleSetId": "r", "version": 1 }\n' +
    '  ]\n' +
    '}\n';
  const wrapped = lintDiagnostics(
    {
      findings: [
        {
          code: "duplicate-rule-set",
          severity: "error",
          message: "already appears",
          source: stagedPath,
          path: "$[1]",
          related: [{ source: stagedPath, path: "$[0]" }],
        },
      ],
    },
    wrapper,
    { wrapped: true, sourcePath: wrapperPath }
  );
  assert.equal(wrapped.length, 1);
  assert.equal(
    wrapper.slice(wrapped[0].range.startOffset, wrapped[0].range.endOffset),
    '{ "ruleSetId": "r", "version": 1 }'
  );
  assert.equal(wrapped[0].related.length, 1);
  assert.equal(
    wrapper.slice(wrapped[0].related[0].range.startOffset, wrapped[0].related[0].range.endOffset),
    '{ "ruleSetId": "r", "version": 1 }'
  );
});
