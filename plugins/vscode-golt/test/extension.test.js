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

function commandVscode({ activeTextEditor, saveDialogResult, warningAnswer, textDocuments = [], cliDirectory = "" } = {}) {
  const calls = { workflows: [], openDialogs: [], quickPicks: [], saveDialogs: [], warnings: [], errors: [], info: [], executed: [], opened: [] };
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
      textDocuments,
      getConfiguration() {
        return { get(key, fallback) { return key === "cliDirectory" ? cliDirectory : fallback; } };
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
      async showSaveDialog(options) {
        calls.saveDialogs.push(options);
        return typeof saveDialogResult === "function" ? saveDialogResult(options) : saveDialogResult;
      },
      async showWarningMessage(...args) {
        calls.warnings.push(args);
        return typeof warningAnswer === "function" ? warningAnswer(...args) : warningAnswer;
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
      async showTextDocument(document) {
        calls.opened.push(document.uri.fsPath);
      },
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

function activateForCommands({
  activeTextEditor,
  saveDialogResult,
  warningAnswer,
  textDocuments,
  cliDirectory,
  workflowReport,
  previewResult,
  adoptResult,
  realWebview = false,
  adoptionOverrides = {},
} = {}) {
  const fake = commandVscode({ activeTextEditor, saveDialogResult, warningAnswer, textDocuments, cliDirectory });
  const adoptionCalls = { preview: [], adopt: [] };
  const realAdoption = require("../src/adoption");
  const workflow = {
    async runWorkflow(options) {
      fake.calls.workflows.push(options);
      if (workflowReport) {
        return typeof workflowReport === "function" ? workflowReport(options) : workflowReport;
      }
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
  const adoption = {
    ...realAdoption,
    async previewCandidate(options) {
      adoptionCalls.preview.push(options);
      if (typeof previewResult === "function") {
        return previewResult(options);
      }
      return previewResult || candidatePreview(options.mode);
    },
    async adoptCandidate(options) {
      adoptionCalls.adopt.push(options);
      if (typeof adoptResult === "function") {
        return adoptResult(options);
      }
      return adoptResult || {
        targetPath: options.targetPath,
        mode: options.mode,
        gate: { allowed: true, fixtures: 2, gate: "verified" },
        tool: { command: "goltverify", version: "0.7.0" },
      };
    },
    ...adoptionOverrides,
  };
  const overrides = { workflow, adoption };
  if (!realWebview) {
    overrides.webview = { renderReportHtml: () => "<html>report</html>" };
  }
  const extension = loadExtension(fake.vscode, overrides);
  extension.activate({
    subscriptions: [],
    extensionUri: fake.vscode.Uri.file(path.join(workspaceRoot, "extension")),
  });
  fake.adoptionCalls = adoptionCalls;
  return fake;
}

function verifiedGateReport({ gate = "verified", fixtures = 2 } = {}) {
  const results = Array.from({ length: fixtures }, (_, index) => ({
    name: `fixture-${index + 1}`,
    status: gate === "verified" ? "equal" : "different",
  }));
  return {
    schemaVersion: 1,
    gate,
    beforeHash: "before",
    afterHash: "after",
    fixturesHash: "fixtures",
    fixtures,
    results,
  };
}

function optimizeComparisonReport({ gate = "verified", fixtures = 2 } = {}) {
  return {
    schemaVersion: 1,
    proposal: {
      schemaVersion: 1,
      before: { steps: 2, compactBytes: 80 },
      after: { steps: 1, compactBytes: 40 },
      passes: [],
      candidate: [{ operation: "shift", spec: { a: "b" } }],
    },
    verification: verifiedGateReport({ gate, fixtures }),
  };
}

function verifiedOptimizeReport({ sourcePath, fixturesPath = null, gate = "verified", fixtures = 2 } = {}) {
  return {
    schemaVersion: 1,
    mode: "optimize",
    source: { path: sourcePath, kind: "spec" },
    inputs: { inputPath: null, fixturesPath, baselinePath: null },
    tools: { goltverify: { command: "goltverify", version: "0.7.0", binary: "goltverify" } },
    lint: { ok: true, report: { schemaVersion: 1, findings: [], duplicates: [], largest: [] } },
    trace: null,
    comparison: { ok: true, report: optimizeComparisonReport({ gate, fixtures }) },
    adoption: null,
  };
}

function candidatePreview(mode = "optimize") {
  return {
    mode,
    gate: { allowed: true, reasons: [], gate: "verified", fixtures: 2 },
    tool: { command: "goltverify", version: "0.7.0" },
    beforeText: '{"a":"old"}\n',
    candidateText: '{"a":"new"}\n',
    beforePretty: '{\n  "a": "old"\n}\n',
    afterPretty: '{\n  "a": "new"\n}\n',
    changes: [{ path: "$.a", kind: "changed", before: '"old"', after: '"new"' }],
    lineDiff: [
      { kind: "same", text: "{", beforeLine: 1, afterLine: 1 },
      { kind: "remove", text: '  "a": "old"', beforeLine: 2, afterLine: null },
      { kind: "add", text: '  "a": "new"', beforeLine: null, afterLine: 2 },
      { kind: "same", text: "}", beforeLine: 3, afterLine: 3 },
    ],
  };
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

test("preview shows the candidate without writing and confirm-adopt writes it only after re-verification", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "rules.json");
  const fixtures = path.join(root, "fixtures.json");
  const target = path.join(root, "candidate.json");
  fs.writeFileSync(source, "[]", "utf8");
  fs.writeFileSync(fixtures, "[]", "utf8");
  const dirtySource = makeDocument(source);
  const { vscode, calls, handlers, panel, adoptionCalls } = activateForCommands({
    workflowReport: () => verifiedOptimizeReport({ sourcePath: source, fixturesPath: fixtures }),
    saveDialogResult: () => vscodeUri(target),
    warningAnswer: (...args) => (/unsaved changes/.test(args[0]) ? "Save and Continue" : "Write Candidate"),
    textDocuments: [dirtySource],
  });

  await handlers.get("golt.optimizeSpec")(vscode.Uri.file(source));
  assert.equal(calls.workflows.length, 1);

  await panel.webview.messageHandler({ type: "adopt" });

  assert.equal(dirtySource.saveCalls, 1, "preview reads the files from disk, so unsaved edits are saved first");
  assert.equal(adoptionCalls.preview.length, 1);
  assert.equal(adoptionCalls.adopt.length, 0, "preview must never call the candidate writer");
  assert.equal(adoptionCalls.preview[0].mode, "optimize");
  assert.equal(adoptionCalls.preview[0].sourcePath, source);
  assert.equal(adoptionCalls.preview[0].fixturesPath, fixtures);
  assert.equal(adoptionCalls.preview[0].report.verification.gate, "verified");
  assert.equal(fs.existsSync(target), false, "preview must not create any file");
  assert.equal(calls.saveDialogs.length, 0, "preview must not ask for a target path");
  assert.match(calls.info[0][0], /candidate preview ready \(1 change\(s\)\)/);
  assert.match(calls.info[0][0], /Nothing was written/);

  await panel.webview.messageHandler({ type: "confirm-adopt" });

  assert.equal(adoptionCalls.adopt.length, 1, "confirm must re-run the goltverify gate writer");
  assert.equal(adoptionCalls.adopt[0].mode, "optimize");
  assert.equal(adoptionCalls.adopt[0].sourcePath, source);
  assert.equal(adoptionCalls.adopt[0].fixturesPath, fixtures);
  assert.equal(adoptionCalls.adopt[0].targetPath, target);
  assert.equal(
    adoptionCalls.adopt[0].expectedCandidateText,
    candidatePreview().candidateText,
    "confirm must pass the exact previewed candidate bytes to the writer"
  );
  assert.equal(adoptionCalls.adopt[0].report.verification.gate, "verified");
  assert.equal(calls.saveDialogs.length, 1);
  assert.equal(calls.saveDialogs[0].saveLabel, "Write Candidate");
  assert.equal(calls.saveDialogs[0].defaultUri.fsPath, path.join(root, "rules.optimized.json"));
  const confirmation = calls.warnings.find((args) => /Write the optimize candidate/.test(args[0]));
  assert.ok(confirmation);
  assert.equal(confirmation[1].modal, true);
  assert.equal(calls.opened.includes(target), true);
  assert.match(calls.info[1][0], /candidate written to/);

  await panel.webview.messageHandler({ type: "confirm-adopt" });
  assert.equal(adoptionCalls.adopt.length, 1, "confirm without a preview is ignored");
});

test("confirm-adopt asks for a fresh preview when the candidate changed after preview", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "rules.json");
  const fixtures = path.join(root, "fixtures.json");
  const target = path.join(root, "candidate.json");
  fs.writeFileSync(source, "[]", "utf8");
  fs.writeFileSync(fixtures, "[]", "utf8");
  const { vscode, calls, handlers, panel, adoptionCalls } = activateForCommands({
    workflowReport: () => verifiedOptimizeReport({ sourcePath: source, fixturesPath: fixtures }),
    saveDialogResult: () => vscodeUri(target),
    warningAnswer: "Write Candidate",
    realWebview: true,
    adoptResult: () => {
      const error = new Error(
        "The verified candidate changed since the preview; preview the candidate again before writing."
      );
      error.code = "candidate-changed";
      throw error;
    },
  });

  await handlers.get("golt.optimizeSpec")(vscode.Uri.file(source));
  await panel.webview.messageHandler({ type: "adopt" });
  assert.match(panel.webview.html, /confirm-adopt-button/);

  await panel.webview.messageHandler({ type: "confirm-adopt" });
  assert.equal(adoptionCalls.adopt.length, 1);
  assert.equal(adoptionCalls.adopt[0].expectedCandidateText, candidatePreview().candidateText);
  assert.match(calls.errors[0][0], /preview the candidate again/);
  assert.equal(fs.existsSync(target), false);
  assert.match(panel.webview.html, /id="adopt-button"/);
  assert.equal(panel.webview.html.includes("Candidate preview"), false, "a stale preview is discarded");

  await panel.webview.messageHandler({ type: "confirm-adopt" });
  assert.equal(adoptionCalls.adopt.length, 1, "confirm without a fresh preview is ignored");
});

test("real webview preview replaces adopt with confirm and cancel, and cancel returns to the report", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "rules.json");
  const fixtures = path.join(root, "fixtures.json");
  fs.writeFileSync(source, "[]", "utf8");
  fs.writeFileSync(fixtures, "[]", "utf8");
  const { vscode, calls, handlers, panel, adoptionCalls } = activateForCommands({
    workflowReport: () => verifiedOptimizeReport({ sourcePath: source, fixturesPath: fixtures }),
    realWebview: true,
  });

  await handlers.get("golt.optimizeSpec")(vscode.Uri.file(source));
  const reportHtml = panel.webview.html;
  assert.match(reportHtml, /id="adopt-button"/);
  assert.equal(reportHtml.includes("Candidate preview"), false);

  await panel.webview.messageHandler({ type: "adopt" });
  assert.equal(adoptionCalls.preview.length, 1);
  const previewHtml = panel.webview.html;
  assert.match(previewHtml, /<h2>Candidate preview<\/h2>/);
  assert.match(previewHtml, /nothing has been written/);
  assert.match(previewHtml, /\$\.a/);
  assert.match(previewHtml, /confirm-adopt-button/);
  assert.match(previewHtml, /cancel-preview-button/);
  assert.equal(previewHtml.includes('id="adopt-button"'), false);
  assert.equal(fs.existsSync(path.join(root, "candidate.json")), false);

  await panel.webview.messageHandler({ type: "cancel-preview" });
  assert.equal(
    panel.webview.html.replace(/nonce-[A-Za-z0-9+/=]+/g, "nonce").replace(/nonce="[A-Za-z0-9+/=]+"/g, 'nonce=""'),
    reportHtml.replace(/nonce-[A-Za-z0-9+/=]+/g, "nonce").replace(/nonce="[A-Za-z0-9+/=]+"/g, 'nonce=""'),
    "cancel must restore the report without writing"
  );
  assert.equal(adoptionCalls.adopt.length, 0);
  assert.equal(calls.saveDialogs.length, 0);
  assert.equal(calls.errors.length, 0);
});

test("preview honours the verified gate and reports failures without calling the writer", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "rules.json");
  const fixtures = path.join(root, "fixtures.json");
  fs.writeFileSync(source, "[]", "utf8");
  fs.writeFileSync(fixtures, "[]", "utf8");
  const blocked = activateForCommands({
    workflowReport: () => verifiedOptimizeReport({ sourcePath: source, fixturesPath: fixtures, gate: "mismatch" }),
    realWebview: true,
  });

  await blocked.handlers.get("golt.optimizeSpec")(blocked.vscode.Uri.file(source));
  const blockedHtml = blocked.panel.webview.html;
  assert.match(blockedHtml, /Adoption blocked/);
  await blocked.panel.webview.messageHandler({ type: "adopt" });
  assert.equal(blocked.adoptionCalls.preview.length, 0, "a blocked gate must not invoke goltverify preview");
  assert.equal(blocked.adoptionCalls.adopt.length, 0);
  assert.equal(blocked.panel.webview.html, blockedHtml);
  assert.match(blocked.calls.errors[0][0], /Adoption is blocked/);

  const failing = activateForCommands({
    workflowReport: () => verifiedOptimizeReport({ sourcePath: source, fixturesPath: fixtures }),
    previewResult: () => {
      throw new Error("goltverify failed");
    },
    realWebview: true,
  });
  await failing.handlers.get("golt.optimizeSpec")(failing.vscode.Uri.file(source));
  const failingHtml = failing.panel.webview.html;
  await failing.panel.webview.messageHandler({ type: "adopt" });
  assert.equal(failing.adoptionCalls.preview.length, 1);
  assert.equal(failing.panel.webview.html, failingHtml, "a failed preview leaves the report unchanged");
  assert.match(failing.calls.errors[0][0], /goltverify failed/);
  await failing.panel.webview.messageHandler({ type: "confirm-adopt" });
  assert.equal(failing.adoptionCalls.adopt.length, 0, "a failed preview cannot be confirmed");
});
