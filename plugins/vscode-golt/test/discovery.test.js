"use strict";

const assert = require("node:assert/strict");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const test = require("node:test");

const { discoverCompanions, fixtureSourcePaths } = require("../src/discovery");
const { stageFixtureSource, stageSpecFile } = require("../src/wrapper");

function workspace(t, files) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "golt-discovery-test-"));
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  for (const [name, content] of Object.entries(files)) {
    const full = path.join(root, name);
    fs.mkdirSync(path.dirname(full), { recursive: true });
    fs.writeFileSync(full, content, "utf8");
  }
  return root;
}

test("discoverCompanions finds input, native fixtures and baseline beside a source", (t) => {
  const root = workspace(t, {
    "rule.json": "[]",
    "input.json": '{"a":1}',
    "fixtures.json": '[{"name":"one","input":{"a":1}}]',
    "baseline.json": "{}",
  });
  const companions = discoverCompanions(path.join(root, "rule.json"));
  assert.equal(companions.inputPath, path.join(root, "input.json"));
  assert.deepEqual(companions.fixturesSource, { kind: "path", path: path.join(root, "fixtures.json") });
  assert.equal(companions.baselinePath, path.join(root, "baseline.json"));
});

test("discoverCompanions prefers fixture files and directories over paired inputs", (t) => {
  const root = workspace(t, {
    "rule.json": "[]",
    "input.json": '{"a":1}',
    "rule.fixtures.json": "[]",
    "fixtures/one.json": '{"a":1}',
    "case - Input.json": '{"a":2}',
  });
  assert.deepEqual(discoverCompanions(path.join(root, "rule.json")).fixturesSource, {
    kind: "path",
    path: path.join(root, "rule.fixtures.json"),
  });

  fs.rmSync(path.join(root, "rule.fixtures.json"));
  assert.deepEqual(discoverCompanions(path.join(root, "rule.json")).fixturesSource, {
    kind: "path",
    path: path.join(root, "fixtures"),
  });
});

test("discoverCompanions turns paired inputs and a lone input into fixture sources", (t) => {
  const root = workspace(t, {
    "rule.json": "[]",
    "first - Input.json": '{"a":1}',
    "second - Input.json": '{"a":2}',
  });
  const paired = discoverCompanions(path.join(root, "rule.json"));
  assert.deepEqual(paired.fixturesSource, {
    kind: "paired-inputs",
    inputPaths: [path.join(root, "first - Input.json"), path.join(root, "second - Input.json")],
  });
  assert.equal(paired.inputPath, null);
  assert.equal(paired.baselinePath, null);
  assert.equal(fixtureSourcePaths(paired.fixturesSource).length, 2);

  fs.rmSync(path.join(root, "second - Input.json"));
  const singlePaired = discoverCompanions(path.join(root, "rule.json"));
  assert.equal(singlePaired.inputPath, path.join(root, "first - Input.json"));
  assert.equal(singlePaired.fixturesSource.kind, "paired-inputs");

  const inputOnly = workspace(t, { "rule.json": "[]", "input.json": '{"a":1}' });
  const discovered = discoverCompanions(path.join(inputOnly, "rule.json"));
  assert.equal(discovered.inputPath, path.join(inputOnly, "input.json"));
  assert.deepEqual(discovered.fixturesSource, {
    kind: "input-file",
    inputPath: path.join(inputOnly, "input.json"),
  });
  assert.deepEqual(fixtureSourcePaths(discovered.fixturesSource), [path.join(inputOnly, "input.json")]);
});

test("discoverCompanions returns empty companions for an empty or missing directory", (t) => {
  const root = workspace(t, { "rule.json": "[]" });
  assert.deepEqual(discoverCompanions(path.join(root, "rule.json")), {
    inputPath: null,
    fixturesSource: null,
    baselinePath: null,
  });
  assert.deepEqual(discoverCompanions(path.join(root, "missing", "rule.json")), {
    inputPath: null,
    fixturesSource: null,
    baselinePath: null,
  });
});

test("discoverCompanions ignores the source file itself", (t) => {
  const root = workspace(t, { "input.json": "[]" });
  const discovered = discoverCompanions(path.join(root, "input.json"));
  assert.equal(discovered.inputPath, null);
  assert.equal(discovered.fixturesSource, null);
});

test("stageFixtureSource creates a temporary fixture list and cleans it up", (t) => {
  const root = workspace(t, {
    "input.json": '// trace input\n{"a":1}',
    "first - Input.json": '{"a":1}',
    "second - Input.json": '{"a":2}',
  });
  const input = path.join(root, "input.json");
  const stagedInput = stageFixtureSource({ kind: "input-file", inputPath: input });
  assert.notEqual(path.resolve(stagedInput.path), path.resolve(input));
  assert.equal(stagedInput.staged, true);
  assert.equal(stagedInput.count, 1);
  assert.deepEqual(JSON.parse(fs.readFileSync(stagedInput.path, "utf8")), [{ name: "input", input: { a: 1 } }]);
  const stagedDir = path.dirname(stagedInput.path);
  stagedInput.cleanup();
  assert.equal(fs.existsSync(stagedDir), false);
  assert.equal(fs.readFileSync(input, "utf8"), '// trace input\n{"a":1}');

  const paired = stageFixtureSource({
    kind: "paired-inputs",
    inputPaths: [path.join(root, "second - Input.json"), path.join(root, "first - Input.json")],
  });
  assert.deepEqual(JSON.parse(fs.readFileSync(paired.path, "utf8")), [
    { name: "second", input: { a: 2 } },
    { name: "first", input: { a: 1 } },
  ]);
  const pairedDir = path.dirname(paired.path);
  paired.cleanup();
  assert.equal(fs.existsSync(pairedDir), false);

  const native = stageFixtureSource({ kind: "path", path: path.join(root, "input.json") });
  assert.equal(native.path, input);
  assert.equal(native.staged, false);
  native.cleanup();
  assert.equal(fs.existsSync(input), true);
});

test("stageFixtureSource preserves JSON number literals in staged inputs", (t) => {
  const root = workspace(t, {
    "input.json": '{"big":9007199254740993,"scale":1.0,"exponent":1e3,"negative":-0.0}',
    "case - Input.json": '{"big":9007199254740995,"scale":2.0}',
  });
  const input = path.join(root, "input.json");
  const stagedInput = stageFixtureSource({ kind: "input-file", inputPath: input });
  const stagedText = fs.readFileSync(stagedInput.path, "utf8");
  for (const token of ["9007199254740993", "1.0", "1e3", "-0.0"]) {
    assert.equal(stagedText.includes(token), true, `staged fixture should retain ${token}`);
  }
  assert.equal(stagedText.includes("9007199254740992"), false);
  assert.equal(JSON.parse(stagedText)[0].name, "input");
  const stagedDir = path.dirname(stagedInput.path);
  stagedInput.cleanup();
  assert.equal(fs.existsSync(stagedDir), false);

  const paired = stageFixtureSource({
    kind: "paired-inputs",
    inputPaths: [path.join(root, "case - Input.json")],
  });
  const pairedText = fs.readFileSync(paired.path, "utf8");
  assert.equal(pairedText.includes("9007199254740995"), true);
  assert.equal(pairedText.includes("2.0"), true);
  assert.equal(pairedText.includes("9007199254740996"), false);
  const pairedDir = path.dirname(paired.path);
  paired.cleanup();
  assert.equal(fs.existsSync(pairedDir), false);
});

test("stageSpecFile preserves raw number literals in wrapped conversionRules", (t) => {
  const root = workspace(t, {
    "rule.json": `{
      // generated note with a decoy key
      "note": "not a key: \\"conversionRules\\": [9.9]",
      "nested": {"conversionRules": [7.0]},
      "ruleSetId": "demo",
      "conversionRules": [
        {"operation": "modify-overwrite-beta", "spec": {"big": 9007199254740993, "scale": 1.0, "exponent": 1e3, "negative": -0.0}}
      ]
    }`,
  });
  const staged = stageSpecFile(path.join(root, "rule.json"));
  const stagedText = fs.readFileSync(staged.path, "utf8");
  for (const token of ["9007199254740993", "1.0", "1e3", "-0.0"]) {
    assert.equal(stagedText.includes(token), true, `staged spec should retain ${token}`);
  }
  assert.equal(stagedText.includes("9007199254740992"), false);
  assert.equal(stagedText.includes("7.0"), false, "nested decoy keys are not extracted");
  assert.equal(Array.isArray(JSON.parse(stagedText)), true);
  const stagedDir = path.dirname(staged.path);
  staged.cleanup();
  assert.equal(fs.existsSync(stagedDir), false);
});

test("stageFixtureSource reports unreadable or malformed input documents", (t) => {
  const root = workspace(t, { "broken.json": "{" });
  assert.throws(
    () => stageFixtureSource({ kind: "input-file", inputPath: path.join(root, "missing.json") }),
    /Could not read fixture input/
  );
  assert.throws(
    () => stageFixtureSource({ kind: "input-file", inputPath: path.join(root, "broken.json") }),
    /Could not parse fixture input/
  );
});
