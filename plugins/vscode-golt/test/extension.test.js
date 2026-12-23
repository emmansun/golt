"use strict";

const assert = require("node:assert/strict");
const fs = require("node:fs");
const Module = require("node:module");
const os = require("node:os");
const path = require("node:path");
const test = require("node:test");

const workspaceRoot = path.join(path.parse(process.cwd()).root, "golt-extension-test");
const extensionPath = require.resolve("../src/extension");

function loadExtension(vscode, overrides = {}) {
  const originalLoad = Module._load;
  Module._load = function (request, parent, isMain) {
    if (request === "vscode") {
      return vscode;
    }
    if (parent && path.resolve(parent.filename) === extensionPath && request.startsWith("./")) {
      const key = request.slice(2);
      if (Object.prototype.hasOwnProperty.call(overrides, key)) {
        return overrides[key];
      }
    }
    return originalLoad.apply(this, arguments);
  };
  const modulePath = require.resolve("../src/extension");
  delete require.cache[modulePath];
  try {
    return require("../src/extension");
  } finally {
    Module._load = originalLoad;
  }
}

function makeDocument(fsPath, { dirty = true, saveResult = true } = {}) {
  const document = {
    uri: { scheme: "file", fsPath },
    isDirty: dirty,
    saveCalls: 0,
    async save() {
      document.saveCalls += 1;
      if (saveResult) {
        document.isDirty = false;
      }
      return saveResult;
    },
  };
  return document;
}

function fakeVscode({ textDocuments = [], answer = undefined } = {}) {
  const calls = { warnings: [], errors: [] };
  const vscode = {
    workspace: { textDocuments },
    window: {
      async showWarningMessage(...args) {
        calls.warnings.push(args);
        return answer;
      },
      async showErrorMessage(...args) {
        calls.errors.push(args);
      },
    },
  };
  return { vscode, calls };
}

test("selected files without unsaved edits run without prompting", async () => {
  const cleanSource = makeDocument(path.join(workspaceRoot, "spec.json"), { dirty: false });
  const unrelated = makeDocument(path.join(workspaceRoot, "other.json"));
  const untitled = makeDocument("Untitled-1");
  untitled.uri.scheme = "untitled";
  const { vscode, calls } = fakeVscode({ textDocuments: [cleanSource, unrelated, untitled] });
  const { ensureSelectedFilesSaved } = loadExtension(vscode);

  const result = await ensureSelectedFilesSaved("review", {
    sourcePath: path.join(workspaceRoot, "spec.json"),
  });
  assert.equal(result, true);
  assert.equal(calls.warnings.length, 0);
  assert.equal(calls.errors.length, 0);
});

test("unsaved selected edits prompt for modal confirmation and cancel aborts", async () => {
  const source = makeDocument(path.join(workspaceRoot, "spec.json"));
  const { vscode, calls } = fakeVscode({ textDocuments: [source], answer: undefined });
  const { ensureSelectedFilesSaved } = loadExtension(vscode);

  const result = await ensureSelectedFilesSaved("optimize", {
    sourcePath: path.join(workspaceRoot, "spec.json"),
  });
  assert.equal(result, false);
  assert.equal(calls.warnings.length, 1);
  assert.equal(calls.warnings[0][1].modal, true);
  assert.match(calls.warnings[0][0], /spec\.json/);
  assert.match(calls.warnings[0][0], /optimize/);
  assert.equal(source.saveCalls, 0, "a cancelled prompt must not save or run");
});

test("save and continue saves every dirty selected document before returning", async () => {
  const source = makeDocument(path.join(workspaceRoot, "spec.json"));
  const input = makeDocument(path.join(workspaceRoot, "input.json"));
  const clean = makeDocument(path.join(workspaceRoot, "clean.json"), { dirty: false });
  const { vscode, calls } = fakeVscode({
    textDocuments: [source, input, clean],
    answer: "Save and Continue",
  });
  const { ensureSelectedFilesSaved } = loadExtension(vscode);

  const result = await ensureSelectedFilesSaved("review", {
    sourcePath: path.join(workspaceRoot, "spec.json"),
    inputPath: path.join(workspaceRoot, "input.json"),
    baselinePath: path.join(workspaceRoot, "clean.json"),
  });
  assert.equal(result, true);
  assert.equal(calls.warnings.length, 1);
  assert.equal(source.saveCalls, 1);
  assert.equal(input.saveCalls, 1);
  assert.equal(clean.saveCalls, 0);
  assert.equal(source.isDirty, false);
  assert.equal(input.isDirty, false);
  assert.equal(calls.errors.length, 0);
});

test("dirty fixtures inside a selected fixture directory and dirty baselines are checked", async () => {
  const fixture = makeDocument(path.join(workspaceRoot, "fixtures", "one.json"));
  const { vscode, calls } = fakeVscode({ textDocuments: [fixture], answer: undefined });
  const { ensureSelectedFilesSaved } = loadExtension(vscode);

  const fixturesResult = await ensureSelectedFilesSaved("review", {
    sourcePath: path.join(workspaceRoot, "spec.json"),
    fixturesPath: path.join(workspaceRoot, "fixtures"),
  });
  assert.equal(fixturesResult, false);
  assert.equal(calls.warnings.length, 1);

  const baseline = makeDocument(path.join(workspaceRoot, "baseline.json"));
  const baselineFake = fakeVscode({ textDocuments: [baseline], answer: undefined });
  const baselineExtension = loadExtension(baselineFake.vscode);
  const baselineResult = await baselineExtension.ensureSelectedFilesSaved("review", {
    sourcePath: path.join(workspaceRoot, "spec.json"),
    baselinePath: path.join(workspaceRoot, "baseline.json"),
  });
  assert.equal(baselineResult, false);
  assert.equal(baselineFake.calls.warnings.length, 1);
});

test("a failed save cancels the workflow and reports the document", async () => {
  const source = makeDocument(path.join(workspaceRoot, "spec.json"), { saveResult: false });
  const { vscode, calls } = fakeVscode({ textDocuments: [source], answer: "Save and Continue" });
  const { ensureSelectedFilesSaved } = loadExtension(vscode);

  const result = await ensureSelectedFilesSaved("lift", {
    sourcePath: path.join(workspaceRoot, "spec.json"),
  });
  assert.equal(result, false);
  assert.equal(source.saveCalls, 1);
  assert.equal(source.isDirty, true);
  assert.equal(calls.errors.length, 1);
  assert.match(calls.errors[0][0], /could not save/);
  assert.match(calls.errors[0][0], /spec\.json/);
});

test("dirty discovered fixture inputs are checked", async () => {
  const fixture = makeDocument(path.join(workspaceRoot, "first - Input.json"));
  const { vscode, calls } = fakeVscode({ textDocuments: [fixture], answer: undefined });
  const { ensureSelectedFilesSaved } = loadExtension(vscode);

  const result = await ensureSelectedFilesSaved("optimize", {
    sourcePath: path.join(workspaceRoot, "spec.json"),
    fixturesSource: { kind: "paired-inputs", inputPaths: [fixture.uri.fsPath] },
  });
  assert.equal(result, false);
  assert.equal(calls.warnings.length, 1);
  assert.match(calls.warnings[0][0], /first - Input\.json/);
});

test("executeWorkflow gates on saving before it reads selected files", () => {
  const source = fs.readFileSync(path.resolve(__dirname, "..", "src", "extension.js"), "utf8");
  assert.match(source, /ensureSelectedFilesSaved\(mode, selections\)/);
  assert.match(source, /isDirty/);
  assert.match(source, /document\.save\(\)/);
});

function commandVscode({ activeTextEditor } = {}) {
  const calls = { workflows: [], openDialogs: [], quickPicks: [], warnings: [], errors: [], info: [], executed: [] };
  const handlers = new Map();
  const webview = {
    cspSource: "vscode-webview://test",
    html: "",
    posted: [],
    onDidReceiveMessage(handler) {
      this.messageHandler = handler;
      return { dispose() {} };
    },
    asWebviewUri(uri) {
      return uri;
    },
    postMessage(message) {
      this.posted.push(message);
    },
  };
  const panel = {
    title: "",
    webview,
    viewColumn: 1,
    onDidDispose() {
      return { dispose() {} };
    },
    reveal() {},
  };
  const vscode = {
    workspace: {
      textDocuments: [],
      getConfiguration() {
        return { get(_key, fallback) { return fallback; } };
      },
      async openTextDocument(uri) {
        return { uri };
      },
    },
    window: {
      activeTextEditor,
      async showOpenDialog(options) {
        calls.openDialogs.push(options);
        return undefined;
      },
      async showQuickPick(items, options) {
        calls.quickPicks.push({ items, options });
        return undefined;
      },
      async showWarningMessage(...args) {
        calls.warnings.push(args);
        return undefined;
      },
      async showErrorMessage(...args) {
        calls.errors.push(args);
        return undefined;
      },
      async showInformationMessage(...args) {
        calls.info.push(args);
      },
      async withProgress(_options, task) {
        return task();
      },
      createWebviewPanel() {
        return panel;
      },
      async showTextDocument() {},
    },
    commands: {
      registerCommand(name, handler) {
        handlers.set(name, handler);
        return { dispose() {} };
      },
      async executeCommand(...args) {
        calls.executed.push(args);
      },
    },
    Uri: {
      file(fsPath) {
        return { scheme: "file", fsPath, toString: () => `file:///${fsPath.replace(/\\/g, "/")}` };
      },
      joinPath(base, ...segments) {
        return vscode.Uri.file(path.join(base.fsPath, ...segments));
      },
    },
    ViewColumn: { One: 1, Beside: -2 },
    ProgressLocation: { Notification: 15 },
  };
  return { vscode, calls, handlers, panel };
}

function activateForCommands({ activeTextEditor } = {}) {
  const fake = commandVscode({ activeTextEditor });
  const workflow = {
    async runWorkflow(options) {
      fake.calls.workflows.push(options);
      return {
        mode: options.mode,
        source: { path: options.sourcePath },
        inputs: {
          inputPath: options.inputPath,
          fixturesPath: options.fixturesPath,
          fixturesSource: options.fixturesSource,
          baselinePath: options.baselinePath,
        },
        comparison: null,
      };
    },
  };
  const webview = { renderReportHtml: () => "<html>report</html>" };
  const extension = loadExtension(fake.vscode, { workflow, webview });
  extension.activate({
    subscriptions: [],
    extensionUri: fake.vscode.Uri.file(path.join(workspaceRoot, "extension")),
  });
  return fake;
}

function commandWorkspace(t) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "golt-extension-command-"));
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  return root;
}

test("one-click review auto-discovers companions and opens a report without dialogs", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "rule.json");
  const input = path.join(root, "input.json");
  const baseline = path.join(root, "baseline.json");
  fs.writeFileSync(source, "[]", "utf8");
  fs.writeFileSync(input, '{"a":1}', "utf8");
  fs.writeFileSync(baseline, "[]", "utf8");
  const { vscode, calls, handlers, panel } = activateForCommands();

  await handlers.get("golt.reviewTransformation")(vscode.Uri.file(source));

  assert.equal(calls.openDialogs.length, 0);
  assert.equal(calls.quickPicks.length, 0);
  assert.equal(calls.workflows.length, 1);
  assert.equal(calls.workflows[0].mode, "review");
  assert.equal(calls.workflows[0].sourcePath, source);
  assert.equal(calls.workflows[0].inputPath, input);
  assert.equal(calls.workflows[0].baselinePath, baseline);
  assert.deepEqual(calls.workflows[0].fixturesSource, { kind: "input-file", inputPath: input });
  assert.equal(panel.title, "golt: review - rule.json");
  assert.equal(panel.webview.html, "<html>report</html>");
  assert.equal(calls.errors.length, 0);
});

test("one-click optimize uses the active editor and discovers paired input fixtures", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "rules.json");
  const first = path.join(root, "first - Input.json");
  const second = path.join(root, "second - Input.json");
  fs.writeFileSync(source, "[]", "utf8");
  fs.writeFileSync(first, "{}", "utf8");
  fs.writeFileSync(second, "{}", "utf8");
  const { vscode, calls, handlers } = activateForCommands({
    activeTextEditor: { document: { uri: vscodeUri(source) } },
  });

  await handlers.get("golt.optimizeSpec")();

  assert.equal(calls.openDialogs.length, 0);
  assert.equal(calls.quickPicks.length, 0);
  assert.equal(calls.workflows.length, 1);
  assert.equal(calls.workflows[0].mode, "optimize");
  assert.equal(calls.workflows[0].sourcePath, source);
  assert.equal(calls.workflows[0].inputPath, null);
  assert.equal(calls.workflows[0].baselinePath, null);
  assert.deepEqual(calls.workflows[0].fixturesSource, {
    kind: "paired-inputs",
    inputPaths: [first, second],
  });
  assert.equal(calls.errors.length, 0);

  await handlers.get("golt.liftSpec")(vscode.Uri.file(source));
  assert.equal(calls.workflows.length, 2);
  assert.equal(calls.workflows[1].mode, "lift");
  assert.deepEqual(calls.workflows[1].fixturesSource, calls.workflows[0].fixturesSource);
});

function vscodeUri(fsPath) {
  return { scheme: "file", fsPath, toString: () => `file:///${fsPath.replace(/\\/g, "/")}` };
}
