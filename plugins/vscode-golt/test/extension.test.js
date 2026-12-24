"use strict";

const assert = require("node:assert/strict");
const fs = require("node:fs");
const Module = require("node:module");
const os = require("node:os");
const path = require("node:path");
const test = require("node:test");

const workspaceRoot = path.join(path.parse(process.cwd()).root, "golt-extension-test");
const extensionPath = require.resolve("../src/extension");
const DEFAULT_WITNESS_REPORT_HASH = "7c1e9a52b3d8f406".repeat(4);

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

function FakePosition(line, character) {
  this.line = line;
  this.character = character;
}

function FakeRange(start, end, endLine, endCharacter) {
  if (typeof start === "number") {
    this.start = new FakePosition(start, end);
    this.end = new FakePosition(endLine, endCharacter);
  } else {
    this.start = start;
    this.end = end;
  }
}

function FakeLocation(uri, range) {
  this.uri = uri;
  this.range = range;
}

function FakeDiagnostic(range, message, severity) {
  this.range = range;
  this.message = message;
  this.severity = severity;
  this.source = undefined;
  this.code = undefined;
  this.relatedInformation = undefined;
}

function FakeDiagnosticRelatedInformation(location, message) {
  this.location = location;
  this.message = message;
}

function commandVscode({ activeTextEditor, saveDialogResult, warningAnswer, textDocuments = [], cliDirectory = "", workspaceFolders } = {}) {
  const calls = {
    workflows: [],
    openDialogs: [],
    quickPicks: [],
    saveDialogs: [],
    warnings: [],
    errors: [],
    info: [],
    executed: [],
    opened: [],
    diagnosticSets: [],
    diagnosticDeletes: [],
    diagnosticClears: 0,
    diagnosticDisposed: 0,
    diagnosticCollections: [],
  };
  const handlers = new Map();
  const listeners = new Map();
  const diagnosticEntries = new Map();
  const diagnosticCollection = {
    name: "golt",
    entries: diagnosticEntries,
    set(uri, diagnostics) {
      diagnosticEntries.set(uri.fsPath, diagnostics);
      calls.diagnosticSets.push({ uri, diagnostics });
    },
    delete(uri) {
      diagnosticEntries.delete(uri.fsPath);
      calls.diagnosticDeletes.push(uri);
    },
    clear() {
      diagnosticEntries.clear();
      calls.diagnosticClears += 1;
    },
    dispose() {
      calls.diagnosticDisposed += 1;
    },
    has(uri) {
      return diagnosticEntries.has(uri.fsPath);
    },
    forEach(callback) {
      for (const [fsPath, diagnostics] of diagnosticEntries) {
        callback(vscode.Uri.file(fsPath), diagnostics);
      }
    },
  };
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
      workspaceFolders,
      getConfiguration() {
        return { get(key, fallback) { return key === "cliDirectory" ? cliDirectory : fallback; } };
      },
      async openTextDocument(uri) {
        return { uri };
      },
      onDidChangeTextDocument(listener) {
        listeners.set("changeTextDocument", listener);
        return { dispose() {} };
      },
      onDidCloseTextDocument(listener) {
        listeners.set("closeTextDocument", listener);
        return { dispose() {} };
      },
      onDidChangeWorkspaceFolders(listener) {
        listeners.set("changeWorkspaceFolders", listener);
        return { dispose() {} };
      },
    },
    languages: {
      createDiagnosticCollection(name) {
        calls.diagnosticCollections.push(name);
        diagnosticCollection.name = name;
        return diagnosticCollection;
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
    Position: FakePosition,
    Range: FakeRange,
    Location: FakeLocation,
    Diagnostic: FakeDiagnostic,
    DiagnosticRelatedInformation: FakeDiagnosticRelatedInformation,
    DiagnosticSeverity: { Error: 0, Warning: 1, Information: 2, Hint: 3 },
  };
  return { vscode, calls, handlers, panel, listeners, diagnosticCollection };
}

function activateForCommands({
  activeTextEditor,
  saveDialogResult,
  warningAnswer,
  textDocuments,
  cliDirectory,
  workspaceFolders,
  workflowReport,
  previewResult,
  adoptResult,
  witnessReport,
  writeWitnessResult,
  bundleResult,
  realWebview = false,
  adoptionOverrides = {},
} = {}) {
  const fake = commandVscode({ activeTextEditor, saveDialogResult, warningAnswer, textDocuments, cliDirectory, workspaceFolders });
  const adoptionCalls = { preview: [], adopt: [] };
  const witnessCalls = { generate: [], write: [] };
  const bundleCalls = { load: [] };
  const renderCalls = { bundle: [], report: [] };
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
        tool: { command: "goltverify", version: "0.8.0" },
      };
    },
    ...adoptionOverrides,
  };
  const overrides = { workflow, adoption };
  if (!realWebview) {
    overrides.webview = {
      renderReportHtml: (...args) => {
        renderCalls.report.push(args);
        return "<html>report</html>";
      },
      renderBundleHtml: (...args) => {
        renderCalls.bundle.push(args);
        return "<html>bundle</html>";
      },
    };
  }
  overrides.bundle = {
    async loadBundle(bundlePath, options) {
      bundleCalls.load.push({ bundlePath, options });
      if (typeof bundleResult === "function") {
        return bundleResult(bundlePath, options);
      }
      if (bundleResult instanceof Error) {
        throw bundleResult;
      }
      return (
        bundleResult || {
          bundle: {
            schemaVersion: 1,
            bundleHash: "b".repeat(64),
            generator: { command: "goltreview", version: "0.8.0" },
            tools: { goltlint: "0.8.0", golttrace: "0.8.0", goltverify: "0.8.0" },
            privacy: { sourceNamesIncluded: false, fixtureNamesIncluded: false, payloadIncluded: false },
            source: { kind: "spec", hash: "source-hash" },
            reports: {},
            coverage: { trace: { status: "notRun" }, verification: { status: "notRun" } },
          },
          raw: "{\"schemaVersion\":1}",
          tool: { command: "goltreview", version: "0.8.0" },
          bundlePath: path.resolve(bundlePath),
        }
      );
    },
  };
  const realWitness = require("../src/witness");
  const witness = {
    ...realWitness,
    async generateWitnessReport(options) {
      witnessCalls.generate.push(options);
      if (typeof witnessReport === "function") {
        return witnessReport(options);
      }
      return (
        witnessReport || {
          report: {
            schemaVersion: 1,
            reportHash: DEFAULT_WITNESS_REPORT_HASH,
            witnesses: [{ step: 0, operation: "shift", rule: "b", input: { b: "x" } }],
            gaps: [],
            unmeasured: [],
          },
          witnesses: [{ step: 0, operation: "shift", rule: "b", input: { b: "x" } }],
          gaps: [],
          unmeasured: [],
          tool: { command: "golttrace", version: "0.8.0" },
          wrapped: false,
        }
      );
    },
    async writeWitnessFixtures(options) {
      witnessCalls.write.push(options);
      if (typeof writeWitnessResult === "function") {
        return writeWitnessResult(options);
      }
      return (
        writeWitnessResult || {
          targetPath: path.resolve(options.targetPath),
          witnesses: 1,
          gaps: 0,
          unmeasured: 0,
          report: {
            schemaVersion: 1,
            reportHash: DEFAULT_WITNESS_REPORT_HASH,
            witnesses: [{ step: 0, operation: "shift", rule: "b", input: { b: "x" } }],
            gaps: [],
            unmeasured: [],
          },
          tool: { command: "golttrace", version: "0.8.0" },
          wrapped: false,
        }
      );
    },
  };
  overrides.witness = witness;
  const extension = loadExtension(fake.vscode, overrides);
  extension.activate({
    subscriptions: [],
    extensionUri: fake.vscode.Uri.file(path.join(workspaceRoot, "extension")),
  });
  fake.adoptionCalls = adoptionCalls;
  fake.witnessCalls = witnessCalls;
  fake.bundleCalls = bundleCalls;
  fake.renderCalls = renderCalls;
  fake.extension = extension;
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
    tools: { goltverify: { command: "goltverify", version: "0.8.0", binary: "goltverify" } },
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
    tool: { command: "goltverify", version: "0.8.0" },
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

function verifiedLiftReport({ sourcePath, fixturesPath = null, gate = "verified", fixtures = 2 } = {}) {
  return {
    schemaVersion: 1,
    mode: "lift",
    source: { path: sourcePath, kind: "spec" },
    inputs: { inputPath: null, fixturesPath, baselinePath: null },
    tools: { goltverify: { command: "goltverify", version: "0.8.0", binary: "goltverify" } },
    lint: { ok: true, report: { schemaVersion: 1, findings: [], duplicates: [], largest: [] } },
    trace: null,
    comparison: {
      ok: true,
      report: {
        schemaVersion: 1,
        proposal: {
          schemaVersion: 1,
          liftable: true,
          steps: [{ step: 0, operation: "shift", status: "lifted", rules: 1, mappedRules: 1 }],
          metadata: { recoverable: ["copy rules"], unrecoverable: [] },
          candidate: { rules: [{ from: "a", to: "b" }] },
        },
        verification: verifiedGateReport({ gate, fixtures }),
      },
    },
    adoption: null,
  };
}

function codedError(code, message) {
  const error = new Error(message);
  error.code = code;
  return error;
}

test("a duplicate-key preview error replaces the preview with a blocked view and no adoption action", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "rules.json");
  const fixtures = path.join(root, "fixtures.json");
  fs.writeFileSync(source, "[]", "utf8");
  fs.writeFileSync(fixtures, "[]", "utf8");
  let previewCalls = 0;
  const duplicateMessage =
    'Duplicate object member name "spec" at $[0].spec (offset 41; first defined at offset 20). ' +
    "Rename or remove the duplicate member so the JSON structure has no ambiguous keys.";
  const { vscode, calls, handlers, panel, adoptionCalls } = activateForCommands({
    workflowReport: () => verifiedOptimizeReport({ sourcePath: source, fixturesPath: fixtures }),
    saveDialogResult: () => vscodeUri(path.join(root, "candidate.json")),
    warningAnswer: "Write Candidate",
    realWebview: true,
    previewResult: () => {
      previewCalls += 1;
      if (previewCalls === 1) {
        return candidatePreview("optimize");
      }
      throw codedError("duplicate-key", duplicateMessage);
    },
  });

  await handlers.get("golt.optimizeSpec")(vscode.Uri.file(source));
  await panel.webview.messageHandler({ type: "adopt" });
  assert.match(panel.webview.html, /<h2>Candidate preview<\/h2>/);
  assert.match(panel.webview.html, /confirm-adopt-button/);

  await panel.webview.messageHandler({ type: "adopt" });
  assert.equal(previewCalls, 2);
  const blockedHtml = panel.webview.html;
  assert.match(blockedHtml, /<h2>Preview blocked<\/h2>/);
  assert.match(blockedHtml, /duplicate-key/);
  assert.equal(blockedHtml.includes("Duplicate object member name"), true);
  assert.equal(blockedHtml.includes("Rename or remove the duplicate member"), true);
  assert.equal(
    blockedHtml.includes("No candidate preview is available and no adoption action is offered."),
    true
  );
  assert.equal(blockedHtml.includes('id="confirm-adopt-button"'), false);
  assert.equal(blockedHtml.includes('id="adopt-button"'), false);
  assert.equal(blockedHtml.includes('id="cancel-preview-button"'), false);
  assert.equal(blockedHtml.includes("Candidate preview"), false, "the previous preview is discarded");
  assert.equal(calls.errors.length, 1);
  assert.equal(calls.errors[0][0], `golt: ${duplicateMessage}`);
  assert.equal(adoptionCalls.adopt.length, 0);

  await panel.webview.messageHandler({ type: "confirm-adopt" });
  assert.equal(adoptionCalls.adopt.length, 0, "a blocked preview has no confirmable preview");
  assert.equal(calls.saveDialogs.length, 0);
  assert.equal(fs.readdirSync(root).sort().join(","), "fixtures.json,rules.json");
});

test("a stale preview during preview refreshes the comparison and requires a fresh confirmation", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "rules.json");
  const fixtures = path.join(root, "fixtures.json");
  const target = path.join(root, "candidate.json");
  fs.writeFileSync(source, "[]", "utf8");
  fs.writeFileSync(fixtures, "[]", "utf8");
  let workflowCount = 0;
  let previewCalls = 0;
  const { vscode, calls, handlers, panel, adoptionCalls } = activateForCommands({
    workflowReport: () => {
      workflowCount += 1;
      const report = verifiedOptimizeReport({ sourcePath: source, fixturesPath: fixtures });
      report.comparison.report.verification.beforeHash = `before-${workflowCount}`;
      return report;
    },
    saveDialogResult: () => vscodeUri(target),
    warningAnswer: "Write Candidate",
    realWebview: true,
    previewResult: () => {
      previewCalls += 1;
      if (previewCalls === 1) {
        throw codedError(
          "stale-preview",
          "goltverify optimize: stale preview: -expect-before-hash does not match the compared program or fixtures; rerun the comparison and preview the candidate again"
        );
      }
      return { ...candidatePreview("optimize"), candidateText: '{"a":"refreshed"}\n' };
    },
  });

  await handlers.get("golt.optimizeSpec")(vscode.Uri.file(source));
  assert.equal(calls.workflows.length, 1);

  await panel.webview.messageHandler({ type: "adopt" });
  assert.equal(calls.workflows.length, 2, "a stale preview reruns the complete comparison");
  assert.equal(calls.workflows[1].mode, "optimize");
  assert.equal(calls.workflows[1].sourcePath, source);
  assert.equal(calls.workflows[1].fixturesPath, fixtures);
  assert.equal(adoptionCalls.preview.length, 2);
  assert.equal(adoptionCalls.preview[0].report.verification.beforeHash, "before-1");
  assert.equal(adoptionCalls.preview[1].report.verification.beforeHash, "before-2");
  assert.equal(adoptionCalls.adopt.length, 0);
  assert.equal(calls.saveDialogs.length, 0);
  assert.equal(calls.errors.length, 0);
  const refreshedInfo = calls.info[calls.info.length - 1][0];
  assert.match(refreshedInfo, /stale preview: -expect-before-hash does not match/);
  assert.match(refreshedInfo, /The optimize comparison and candidate preview were refreshed/);
  assert.match(refreshedInfo, /confirm again to write a candidate/);
  assert.match(panel.webview.html, /<h2>Candidate preview<\/h2>/);
  assert.match(panel.webview.html, /confirm-adopt-button/);
  assert.equal(panel.webview.html.includes('id="adopt-button"'), false);
  assert.equal(fs.existsSync(target), false);

  await panel.webview.messageHandler({ type: "confirm-adopt" });
  assert.equal(adoptionCalls.adopt.length, 1);
  assert.equal(adoptionCalls.adopt[0].report.verification.beforeHash, "before-2");
  assert.equal(adoptionCalls.adopt[0].expectedCandidateText, '{"a":"refreshed"}\n');
  assert.equal(calls.errors.length, 0);
  assert.equal(fs.existsSync(target), false, "the comparison stub does not write files");
});

test("a stale preview during confirm reruns the comparison without writing and writes only after a new confirm", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "rules.json");
  const fixtures = path.join(root, "fixtures.json");
  const target = path.join(root, "candidate.json");
  fs.writeFileSync(source, "[]", "utf8");
  fs.writeFileSync(fixtures, "[]", "utf8");
  let workflowCount = 0;
  let previewCalls = 0;
  let adoptCalls = 0;
  const { vscode, calls, handlers, panel, adoptionCalls } = activateForCommands({
    workflowReport: () => {
      workflowCount += 1;
      const report = verifiedOptimizeReport({ sourcePath: source, fixturesPath: fixtures });
      report.comparison.report.verification.beforeHash = `before-${workflowCount}`;
      return report;
    },
    saveDialogResult: () => vscodeUri(target),
    warningAnswer: "Write Candidate",
    realWebview: true,
    previewResult: () => {
      previewCalls += 1;
      return {
        ...candidatePreview("optimize"),
        candidateText: `{"a":"preview-${previewCalls}"}\n`,
      };
    },
    adoptResult: (options) => {
      adoptCalls += 1;
      if (adoptCalls === 1) {
        throw codedError(
          "stale-preview",
          "goltverify optimize: stale preview: -expect-after-hash does not match the compared program or fixtures; rerun the comparison and preview the candidate again"
        );
      }
      return {
        targetPath: options.targetPath,
        mode: options.mode,
        gate: { allowed: true, fixtures: 2, gate: "verified" },
        tool: { command: "goltverify", version: "0.8.0" },
      };
    },
  });

  await handlers.get("golt.optimizeSpec")(vscode.Uri.file(source));
  await panel.webview.messageHandler({ type: "adopt" });
  assert.equal(previewCalls, 1);
  assert.match(panel.webview.html, /confirm-adopt-button/);

  await panel.webview.messageHandler({ type: "confirm-adopt" });
  assert.equal(adoptionCalls.adopt.length, 1);
  assert.equal(adoptionCalls.adopt[0].expectedCandidateText, '{"a":"preview-1"}\n');
  assert.equal(calls.workflows.length, 2, "the stale confirm reruns the complete comparison");
  assert.equal(adoptionCalls.preview.length, 2);
  assert.equal(adoptionCalls.preview[1].report.verification.beforeHash, "before-2");
  assert.equal(calls.errors.length, 0);
  assert.equal(fs.existsSync(target), false, "a stale preview is never written");
  assert.equal(calls.saveDialogs.length, 1, "only the first confirmation asked for a path");
  const refreshedInfo = calls.info[calls.info.length - 1][0];
  assert.match(refreshedInfo, /stale preview: -expect-after-hash does not match/);
  assert.match(refreshedInfo, /refreshed; review the new preview and confirm again/);
  assert.match(panel.webview.html, /<h2>Candidate preview<\/h2>/);
  assert.match(panel.webview.html, /confirm-adopt-button/);
  assert.equal(panel.webview.html.includes('id="adopt-button"'), false);

  await panel.webview.messageHandler({ type: "confirm-adopt" });
  assert.equal(adoptionCalls.adopt.length, 2, "a refreshed preview confirms with the rerun report and candidate");
  assert.equal(adoptionCalls.adopt[1].report.verification.beforeHash, "before-2");
  assert.equal(adoptionCalls.adopt[1].expectedCandidateText, '{"a":"preview-2"}\n');
  assert.equal(calls.saveDialogs.length, 2);
  assert.match(calls.info[calls.info.length - 1][0], /candidate written to/);
  assert.equal(calls.errors.length, 0);
});

test("a failed or duplicate-key refresh reports the stale preview error without keeping the old preview", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "rules.json");
  const fixtures = path.join(root, "fixtures.json");
  const target = path.join(root, "candidate.json");
  fs.writeFileSync(source, "[]", "utf8");
  fs.writeFileSync(fixtures, "[]", "utf8");
  const duplicateMessage =
    'Duplicate object member name "a" at $[0].spec.a (offset 18; first defined at offset 10). ' +
    "Rename or remove the duplicate member so the JSON structure has no ambiguous keys.";

  // The rerun comparison itself fails.
  let workflowCalls = 0;
  const failingRerun = activateForCommands({
    workflowReport: () => {
      workflowCalls += 1;
      if (workflowCalls === 1) {
        return verifiedOptimizeReport({ sourcePath: source, fixturesPath: fixtures });
      }
      throw new Error("rerun failed");
    },
    saveDialogResult: () => vscodeUri(target),
    warningAnswer: "Write Candidate",
    realWebview: true,
    adoptResult: () => {
      throw codedError("stale-preview", "goltverify optimize: stale preview: stale");
    },
  });
  await failingRerun.handlers.get("golt.optimizeSpec")(failingRerun.vscode.Uri.file(source));
  await failingRerun.panel.webview.messageHandler({ type: "adopt" });
  await failingRerun.panel.webview.messageHandler({ type: "confirm-adopt" });
  assert.equal(failingRerun.adoptionCalls.adopt.length, 1);
  assert.equal(failingRerun.adoptionCalls.preview.length, 1);
  assert.equal(failingRerun.calls.errors.length, 1);
  assert.equal(
    failingRerun.calls.errors[0][0],
    "golt: the previous preview is stale and the optimize comparison could not be rerun: rerun failed"
  );
  assert.match(failingRerun.panel.webview.html, /id="adopt-button"/);
  assert.equal(failingRerun.panel.webview.html.includes("Candidate preview"), false);
  assert.equal(failingRerun.panel.webview.html.includes("confirm-adopt-button"), false);
  assert.equal(fs.existsSync(target), false);

  // The rerun comparison succeeds but the refreshed preview is blocked by duplicate keys.
  let refreshPreviewCalls = 0;
  const blockedRefresh = activateForCommands({
    workflowReport: () => verifiedOptimizeReport({ sourcePath: source, fixturesPath: fixtures }),
    saveDialogResult: () => vscodeUri(target),
    warningAnswer: "Write Candidate",
    realWebview: true,
    previewResult: () => {
      refreshPreviewCalls += 1;
      if (refreshPreviewCalls === 1) {
        return candidatePreview("optimize");
      }
      throw codedError("duplicate-key", duplicateMessage);
    },
    adoptResult: () => {
      throw codedError("stale-preview", "goltverify optimize: stale preview: stale");
    },
  });
  await blockedRefresh.handlers.get("golt.optimizeSpec")(blockedRefresh.vscode.Uri.file(source));
  await blockedRefresh.panel.webview.messageHandler({ type: "adopt" });
  await blockedRefresh.panel.webview.messageHandler({ type: "confirm-adopt" });
  assert.equal(blockedRefresh.adoptionCalls.adopt.length, 1);
  assert.equal(blockedRefresh.adoptionCalls.preview.length, 2);
  assert.equal(blockedRefresh.calls.errors.length, 1);
  assert.equal(
    blockedRefresh.calls.errors[0][0],
    `golt: the previous preview is stale and the refreshed preview is not available: ${duplicateMessage}`
  );
  assert.match(blockedRefresh.panel.webview.html, /<h2>Preview blocked<\/h2>/);
  assert.match(blockedRefresh.panel.webview.html, /duplicate-key/);
  assert.equal(blockedRefresh.panel.webview.html.includes("Duplicate object member name"), true);
  assert.equal(blockedRefresh.panel.webview.html.includes("confirm-adopt-button"), false);
  assert.equal(blockedRefresh.panel.webview.html.includes("Candidate preview"), false);
  assert.equal(fs.existsSync(target), false);
});

test("a lift preview renders the lift summary with a lift-specific ready message", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "spec.json");
  const fixtures = path.join(root, "fixtures.json");
  fs.writeFileSync(source, "[]", "utf8");
  fs.writeFileSync(fixtures, "[]", "utf8");
  const { vscode, calls, handlers, panel, adoptionCalls } = activateForCommands({
    workflowReport: () => verifiedLiftReport({ sourcePath: source, fixturesPath: fixtures }),
    previewResult: () => candidatePreview("lift"),
    realWebview: true,
  });

  await handlers.get("golt.liftSpec")(vscode.Uri.file(source));
  assert.equal(calls.errors.length, 0);
  await panel.webview.messageHandler({ type: "adopt" });

  assert.equal(adoptionCalls.preview.length, 1);
  assert.equal(adoptionCalls.preview[0].mode, "lift");
  assert.equal(
    calls.info[0][0],
    "golt: candidate preview ready (cross-format rewrite; see the proposal summary and cross-format line diff). Nothing was written; confirm to choose a new file path."
  );
  assert.equal(calls.errors.length, 0);
  assert.equal(calls.saveDialogs.length, 0);
  assert.equal(adoptionCalls.adopt.length, 0);
  const html = panel.webview.html;
  assert.match(html, /<h2>Candidate preview<\/h2>/);
  assert.equal(html.includes("cross-format rewrite"), true);
  assert.match(html, /<h3>Lift proposal summary<\/h3>/);
  assert.equal(html.includes("1 step(s), 1 rule(s) total, 1 rule(s) mapped."), true);
  assert.match(html, /<h3>Cross-format line diff<\/h3>/);
  assert.equal(html.includes("<h3>Changed locations</h3>"), false);
  assert.equal(html.includes("type-changed"), false);
  assert.match(html, /confirm-adopt-button/);
  assert.match(html, /cancel-preview-button/);
  assert.equal(fs.readdirSync(root).sort().join(","), "fixtures.json,spec.json");
});

test("confirm-adopt writes nothing when the save dialog is cancelled or the final confirmation is declined", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "rules.json");
  const fixtures = path.join(root, "fixtures.json");
  const target = path.join(root, "candidate.json");
  fs.writeFileSync(source, "[]", "utf8");
  fs.writeFileSync(fixtures, "[]", "utf8");

  const cancelled = activateForCommands({
    workflowReport: () => verifiedOptimizeReport({ sourcePath: source, fixturesPath: fixtures }),
    saveDialogResult: undefined,
    warningAnswer: "Write Candidate",
    realWebview: true,
  });
  await cancelled.handlers.get("golt.optimizeSpec")(cancelled.vscode.Uri.file(source));
  await cancelled.panel.webview.messageHandler({ type: "adopt" });
  await cancelled.panel.webview.messageHandler({ type: "confirm-adopt" });
  assert.equal(cancelled.calls.saveDialogs.length, 1);
  assert.equal(cancelled.calls.warnings.length, 0, "no confirmation is shown without a target path");
  assert.equal(cancelled.adoptionCalls.adopt.length, 0);
  assert.equal(cancelled.calls.errors.length, 0);
  assert.match(cancelled.panel.webview.html, /confirm-adopt-button/, "the preview stays available");
  assert.equal(cancelled.calls.opened.length, 0);
  assert.equal(fs.existsSync(target), false);

  const declined = activateForCommands({
    workflowReport: () => verifiedOptimizeReport({ sourcePath: source, fixturesPath: fixtures }),
    saveDialogResult: () => vscodeUri(target),
    warningAnswer: (...args) => (/unsaved changes/.test(args[0]) ? "Save and Continue" : undefined),
    realWebview: true,
  });
  await declined.handlers.get("golt.optimizeSpec")(declined.vscode.Uri.file(source));
  await declined.panel.webview.messageHandler({ type: "adopt" });
  await declined.panel.webview.messageHandler({ type: "confirm-adopt" });
  assert.equal(declined.calls.saveDialogs.length, 1);
  assert.equal(declined.calls.warnings.length, 1);
  assert.equal(declined.calls.warnings[0][1].modal, true);
  assert.match(declined.calls.warnings[0][0], /Write the optimize candidate/);
  assert.equal(declined.adoptionCalls.adopt.length, 0);
  assert.equal(declined.calls.errors.length, 0);
  assert.match(declined.panel.webview.html, /confirm-adopt-button/);
  assert.equal(declined.calls.opened.length, 0);
  assert.equal(fs.existsSync(target), false);
});

test("the candidate preview discloses a whole-file line diff fallback", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "rules.json");
  const fixtures = path.join(root, "fixtures.json");
  fs.writeFileSync(source, "[]", "utf8");
  fs.writeFileSync(fixtures, "[]", "utf8");
  const { vscode, calls, handlers, panel } = activateForCommands({
    workflowReport: () => verifiedOptimizeReport({ sourcePath: source, fixturesPath: fixtures }),
    previewResult: () => ({
      ...candidatePreview("optimize"),
      lineDiffFallback: true,
      lineDiffCellLimit: 4000000,
      lineDiff: [
        { kind: "remove", text: "{", beforeLine: 1, afterLine: null },
        { kind: "add", text: "{", beforeLine: null, afterLine: 1 },
      ],
    }),
    realWebview: true,
  });

  await handlers.get("golt.optimizeSpec")(vscode.Uri.file(source));
  await panel.webview.messageHandler({ type: "adopt" });
  assert.equal(calls.errors.length, 0);
  const html = panel.webview.html;
  assert.equal(html.includes("whole-file replacement"), true);
  assert.equal(html.includes("4,000,000 line-pair cell limit"), true);
  assert.equal(html.includes("listing every source line as removed and every candidate line as added"), true);
});

test("save witness fixtures requires explicit confirmation and writes through the CLI", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "rules.json");
  const fixtures = path.join(root, "fixtures.json");
  const target = path.join(root, "rules.witnesses.json");
  fs.writeFileSync(source, '[{"operation":"shift","spec":{"a":"b"}}]\n', "utf8");
  fs.writeFileSync(fixtures, '[{"name":"one","input":{"a":1}}]\n', "utf8");
  const beforeListing = fs.readdirSync(root).sort();
  const { vscode, calls, handlers, witnessCalls } = activateForCommands({
    saveDialogResult: () => vscodeUri(target),
    warningAnswer: "Write Witness Fixtures",
  });

  await handlers.get("golt.saveWitnessFixtures")(vscode.Uri.file(source));

  assert.equal(calls.errors.length, 0);
  assert.equal(witnessCalls.generate.length, 1, "the confirmed report is generated once and bound to the write");
  for (const generateCall of witnessCalls.generate) {
    assert.equal(generateCall.sourcePath, source);
    assert.deepEqual(generateCall.fixturesSource, { kind: "path", path: fixtures });
  }
  assert.equal(witnessCalls.write.length, 1);
  assert.equal(witnessCalls.write[0].sourcePath, source);
  assert.equal(witnessCalls.write[0].targetPath, target);
  assert.equal(witnessCalls.write[0].expectedReportHash, DEFAULT_WITNESS_REPORT_HASH);
  assert.deepEqual(witnessCalls.write[0].fixturesSource, { kind: "path", path: fixtures });

  assert.equal(calls.saveDialogs.length, 1);
  assert.equal(calls.saveDialogs[0].defaultUri.fsPath, target);
  assert.equal(calls.saveDialogs[0].saveLabel, "Write Witness Fixtures");
  assert.equal(calls.warnings.length, 1);
  assert.equal(calls.warnings[0][1].modal, true);
  assert.match(calls.warnings[0][0], /Write 1 witness fixture/);
  assert.match(calls.warnings[0][0], /rules\.witnesses\.json/);
  assert.match(calls.warnings[0][1].detail, /witnesses: 1, gaps: 0, unmeasured: 0/);
  assert.match(calls.warnings[0][1].detail, /gaps and unmeasured targets are never written/);
  assert.match(calls.warnings[0][1].detail, /existing destination is refused/);
  assert.match(calls.warnings[0][1].detail, /sample evidence, not an equivalence proof/);
  assert.equal(calls.warnings[0][2], "Write Witness Fixtures");
  assert.equal(calls.info.length, 1);
  assert.match(calls.info[0][0], /witness fixtures written to .*rules\.witnesses\.json/);
  assert.equal(calls.info[0][0].includes(`goltverify -fixtures "${target}"`), true);
  assert.match(calls.info[0][0], /sample evidence, not an equivalence proof/);
  assert.deepEqual(fs.readdirSync(root).sort(), beforeListing, "the extension itself never writes the fixture file");
  assert.equal(fs.readFileSync(source, "utf8"), '[{"operation":"shift","spec":{"a":"b"}}]\n');
});

test("save witness fixtures reports no uncovered witnesses without prompting to save", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "rules.json");
  fs.writeFileSync(source, "[]", "utf8");
  const { vscode, calls, handlers, witnessCalls } = activateForCommands({
    witnessReport: {
      report: {
        schemaVersion: 1,
        witnesses: [],
        gaps: [{ step: 0, operation: "shift", rule: "arr[]", code: "not-covered", reason: "generated input did not cover the target when traced" }],
        unmeasured: [
          { step: 1, operation: "default", reason: "no-rule-attribution" },
          { step: 9, operation: "shift", rule: "$.a", reason: "budget-exhausted" },
        ],
      },
      witnesses: [],
      gaps: [{ step: 0, operation: "shift", rule: "arr[]", code: "not-covered", reason: "generated input did not cover the target when traced" }],
      unmeasured: [
        { step: 1, operation: "default", reason: "no-rule-attribution" },
        { step: 9, operation: "shift", rule: "$.a", reason: "budget-exhausted" },
      ],
      tool: { command: "golttrace", version: "0.8.0" },
      wrapped: false,
    },
  });

  await handlers.get("golt.saveWitnessFixtures")(vscode.Uri.file(source));

  assert.equal(calls.errors.length, 0);
  assert.equal(witnessCalls.generate.length, 1);
  assert.equal(witnessCalls.write.length, 0);
  assert.equal(calls.saveDialogs.length, 0);
  assert.equal(calls.warnings.length, 0);
  assert.match(calls.info[0][0], /no uncovered rule witnesses were found/);
  assert.match(calls.info[0][0], /no fixture file was written/);
  assert.match(calls.info[0][0], /gaps: 1 \(not-covered: 1\)/);
  assert.match(calls.info[0][0], /unmeasured: 2 \(budget-exhausted: 1, no-rule-attribution: 1\)/);
  assert.match(calls.info[0][0], /not evidence that they are unreachable/);
  assert.deepEqual(fs.readdirSync(root).sort(), ["rules.json"]);
});

test("save witness fixtures requires fresh confirmation when witnesses change before writing", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "rules.json");
  const target = path.join(root, "rules.witnesses.json");
  fs.writeFileSync(source, "[]", "utf8");
  const first = { step: 0, operation: "shift", rule: "a", input: { a: "x" } };
  const second = { step: 0, operation: "shift", rule: "b", input: { b: "x" } };
  const firstHash = "1".repeat(64);
  const secondHash = "2".repeat(64);
  const firstReport = { schemaVersion: 1, reportHash: firstHash, witnesses: [first], gaps: [], unmeasured: [] };
  const secondReport = { schemaVersion: 1, reportHash: secondHash, witnesses: [first, second], gaps: [], unmeasured: [] };
  const reports = [
    { report: firstReport, witnesses: firstReport.witnesses, gaps: [], unmeasured: [], tool: { command: "golttrace", version: "0.8.0" }, wrapped: false },
    { report: secondReport, witnesses: secondReport.witnesses, gaps: [], unmeasured: [], tool: { command: "golttrace", version: "0.8.0" }, wrapped: false },
  ];
  let generatedCount = 0;
  let writeCount = 0;
  const { vscode, calls, handlers, witnessCalls } = activateForCommands({
    saveDialogResult: () => vscodeUri(target),
    warningAnswer: "Write Witness Fixtures",
    witnessReport: () => reports[Math.min(generatedCount++, reports.length - 1)],
    writeWitnessResult: (options) => {
      writeCount += 1;
      if (writeCount === 1) {
        throw codedError("stale-preview", `stale preview: witness reportHash ${secondHash} does not match -expect-report-hash ${firstHash}`);
      }
      return {
        targetPath: path.resolve(options.targetPath),
        witnesses: secondReport.witnesses.length,
        gaps: 0,
        unmeasured: 0,
        report: secondReport,
        tool: { command: "golttrace", version: "0.8.0" },
        wrapped: false,
      };
    },
  });

  await handlers.get("golt.saveWitnessFixtures")(vscode.Uri.file(source));

  assert.equal(calls.errors.length, 0);
  assert.equal(witnessCalls.generate.length, 2);
  assert.equal(witnessCalls.write.length, 2);
  assert.equal(witnessCalls.write[0].expectedReportHash, firstHash);
  assert.equal(witnessCalls.write[1].expectedReportHash, secondHash);
  assert.equal(calls.warnings.length, 2);
  assert.match(calls.warnings[0][0], /Write 1 witness fixture/);
  assert.match(calls.warnings[1][0], /The uncovered rule witnesses changed/);
  assert.match(calls.warnings[1][0], /Write 2 witness fixture/);
  assert.equal(calls.warnings[1][1].modal, true);
  assert.match(calls.info[0][0], /changed since they were generated/);
  assert.match(calls.info[0][0], /confirm again/);
  assert.match(calls.info[calls.info.length - 1][0], /witness fixtures written/);
});

test("save witness fixtures does not write changed witnesses when the fresh confirmation is declined", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "rules.json");
  const target = path.join(root, "rules.witnesses.json");
  fs.writeFileSync(source, "[]", "utf8");
  const first = { step: 0, operation: "shift", rule: "a", input: { a: "x" } };
  const second = { step: 0, operation: "shift", rule: "b", input: { b: "x" } };
  const reports = [
    { schemaVersion: 1, reportHash: "1".repeat(64), witnesses: [first], gaps: [], unmeasured: [] },
    { schemaVersion: 1, reportHash: "2".repeat(64), witnesses: [first, second], gaps: [], unmeasured: [] },
  ];
  let generatedCount = 0;
  let prompts = 0;
  const { vscode, calls, handlers, witnessCalls } = activateForCommands({
    saveDialogResult: () => vscodeUri(target),
    warningAnswer: () => {
      prompts += 1;
      return prompts === 1 ? "Write Witness Fixtures" : undefined;
    },
    witnessReport: () => {
      const report = reports[Math.min(generatedCount++, reports.length - 1)];
      return { report, witnesses: report.witnesses, gaps: [], unmeasured: [], tool: { command: "golttrace", version: "0.8.0" }, wrapped: false };
    },
    writeWitnessResult: () => {
      throw codedError("stale-preview", "stale preview: witness reportHash changed");
    },
  });

  await handlers.get("golt.saveWitnessFixtures")(vscode.Uri.file(source));

  assert.equal(calls.errors.length, 0);
  assert.equal(witnessCalls.generate.length, 2);
  assert.equal(witnessCalls.write.length, 1, "the declined fresh confirmation starts no second write");
  assert.equal(witnessCalls.write[0].expectedReportHash, reports[0].reportHash);
  assert.equal(calls.warnings.length, 2);
  assert.match(calls.info[0][0], /changed since they were generated/);
  assert.equal(fs.existsSync(target), false);
});

test("save witness fixtures stops when a stale write refreshes to no uncovered witnesses", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "rules.json");
  const target = path.join(root, "rules.witnesses.json");
  fs.writeFileSync(source, "[]", "utf8");
  const reports = [
    {
      schemaVersion: 1,
      reportHash: "1".repeat(64),
      witnesses: [{ step: 0, operation: "shift", rule: "a", input: { a: "x" } }],
      gaps: [],
      unmeasured: [],
    },
    {
      schemaVersion: 1,
      reportHash: "2".repeat(64),
      witnesses: [],
      gaps: [],
      unmeasured: [{ step: 1, operation: "default", reason: "no-rule-attribution" }],
    },
  ];
  let generatedCount = 0;
  const { vscode, calls, handlers, witnessCalls } = activateForCommands({
    saveDialogResult: () => vscodeUri(target),
    warningAnswer: "Write Witness Fixtures",
    witnessReport: () => {
      const report = reports[Math.min(generatedCount++, reports.length - 1)];
      return { report, witnesses: report.witnesses, gaps: [], unmeasured: report.unmeasured, tool: { command: "golttrace", version: "0.8.0" }, wrapped: false };
    },
    writeWitnessResult: () => {
      throw codedError("stale-preview", "stale preview: witness reportHash changed");
    },
  });

  await handlers.get("golt.saveWitnessFixtures")(vscode.Uri.file(source));

  assert.equal(calls.errors.length, 0);
  assert.equal(witnessCalls.generate.length, 2);
  assert.equal(witnessCalls.write.length, 1);
  assert.equal(calls.warnings.length, 1);
  assert.match(calls.info[0][0], /no uncovered rule witnesses remain/);
  assert.match(calls.info[0][0], /no fixture file was written/);
  assert.match(calls.info[0][0], /unmeasured: 1/);
  assert.match(calls.info[0][0], /not evidence that they are unreachable/);
  assert.equal(fs.existsSync(target), false);
});

test("save witness fixtures refuses a target inside the discovered fixtures directory", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "rules.json");
  const fixturesDir = path.join(root, "fixtures");
  fs.mkdirSync(fixturesDir);
  fs.writeFileSync(path.join(fixturesDir, "input.json"), '{"a":1}\n', "utf8");
  fs.writeFileSync(source, '[{"operation":"shift","spec":{"a":"b"}}]\n', "utf8");
  const target = path.join(fixturesDir, "rules.witnesses.json");
  const { vscode, calls, handlers, witnessCalls } = activateForCommands({
    saveDialogResult: () => vscodeUri(target),
    warningAnswer: "Write Witness Fixtures",
  });

  await handlers.get("golt.saveWitnessFixtures")(vscode.Uri.file(source));

  assert.equal(calls.errors.length, 1);
  assert.match(calls.errors[0][0], /must not be saved inside the fixtures directory/);
  assert.equal(calls.warnings.length, 0);
  assert.equal(witnessCalls.generate.length, 1);
  assert.equal(witnessCalls.write.length, 0);
  assert.equal(fs.existsSync(target), false);
});

test("save witness fixtures writes nothing when the save dialog is cancelled or the confirmation is declined", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "rules.json");
  const target = path.join(root, "rules.witnesses.json");
  fs.writeFileSync(source, "[]", "utf8");

  const cancelled = activateForCommands({ saveDialogResult: undefined, warningAnswer: "Write Witness Fixtures" });
  await cancelled.handlers.get("golt.saveWitnessFixtures")(cancelled.vscode.Uri.file(source));
  assert.equal(cancelled.witnessCalls.generate.length, 1);
  assert.equal(cancelled.calls.saveDialogs.length, 1);
  assert.equal(cancelled.calls.warnings.length, 0, "no confirmation is shown without a target path");
  assert.equal(cancelled.witnessCalls.write.length, 0);
  assert.equal(cancelled.calls.errors.length, 0);
  assert.equal(cancelled.calls.info.length, 0);

  const declined = activateForCommands({ saveDialogResult: () => vscodeUri(target), warningAnswer: undefined });
  await declined.handlers.get("golt.saveWitnessFixtures")(declined.vscode.Uri.file(source));
  assert.equal(declined.witnessCalls.generate.length, 1);
  assert.equal(declined.calls.saveDialogs.length, 1);
  assert.equal(declined.calls.warnings.length, 1);
  assert.equal(declined.calls.warnings[0][1].modal, true);
  assert.equal(declined.witnessCalls.write.length, 0);
  assert.equal(declined.calls.errors.length, 0);
  assert.equal(fs.existsSync(target), false);

  const dirtySource = makeDocument(source);
  const dirty = activateForCommands({
    textDocuments: [dirtySource],
    saveDialogResult: () => vscodeUri(target),
    warningAnswer: (...args) => (/unsaved changes/.test(args[0]) ? undefined : "Write Witness Fixtures"),
  });
  await dirty.handlers.get("golt.saveWitnessFixtures")(dirty.vscode.Uri.file(source));
  assert.equal(dirty.calls.warnings.length, 1);
  assert.equal(dirty.calls.warnings[0][1].modal, true);
  assert.match(dirty.calls.warnings[0][0], /witness/);
  assert.equal(dirtySource.saveCalls, 0);
  assert.equal(dirty.witnessCalls.generate.length, 0, "a cancelled save prompt prevents any CLI run");
  assert.equal(dirty.calls.saveDialogs.length, 0);
  assert.equal(dirty.calls.errors.length, 0);
});

test("save witness fixtures surfaces CLI refusals and never auto-selects a .witnesses.json companion", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "rules.json");
  const witnessFixture = path.join(root, "rules.witnesses.json");
  const target = path.join(root, "copy.witnesses.json");
  fs.writeFileSync(source, "[]", "utf8");
  fs.writeFileSync(witnessFixture, "[]", "utf8");

  const existing = activateForCommands({
    saveDialogResult: () => vscodeUri(target),
    warningAnswer: "Write Witness Fixtures",
    writeWitnessResult: () => {
      throw codedError("output-exists", "-witness-fixtures-out target already exists");
    },
  });
  await existing.handlers.get("golt.saveWitnessFixtures")(existing.vscode.Uri.file(source));
  assert.deepEqual(
    existing.witnessCalls.generate[0].fixturesSource,
    null,
    "a .witnesses.json file is not an automatic fixtures companion"
  );
  assert.equal(existing.witnessCalls.write.length, 1);
  assert.equal(existing.calls.errors.length, 1);
  assert.match(existing.calls.errors[0][0], /^golt: .*target already exists/);
  assert.equal(existing.calls.info.length, 0);
  assert.equal(fs.readFileSync(witnessFixture, "utf8"), "[]");

  const wrongKind = activateForCommands({
    witnessReport: () => {
      throw codedError("not-a-spec", "golttrace -witness requires a chainr spec; rules.json is a mapping table.");
    },
  });
  await wrongKind.handlers.get("golt.saveWitnessFixtures")(wrongKind.vscode.Uri.file(source));
  assert.equal(wrongKind.witnessCalls.generate.length, 1);
  assert.equal(wrongKind.witnessCalls.write.length, 0);
  assert.equal(wrongKind.calls.saveDialogs.length, 0);
  assert.equal(wrongKind.calls.warnings.length, 0);
  assert.equal(wrongKind.calls.errors.length, 1);
  assert.match(wrongKind.calls.errors[0][0], /requires a chainr spec/);
});

function lintReportFor(sourcePath, findings, sourceExtra = {}) {
  return {
    schemaVersion: 1,
    mode: "review",
    source: { path: sourcePath, kind: "mapping", ...sourceExtra },
    inputs: { inputPath: null, fixturesPath: null, fixturesSource: null, baselinePath: null },
    tools: {},
    lint: { ok: true, report: { schemaVersion: 1, findings } },
    trace: null,
    comparison: null,
    adoption: null,
  };
}

test("review publishes Problems diagnostics for mapped lint findings and leaves unmapped findings in the report", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "rules.json");
  const text =
    "{\n" +
    "  // leading comment\n" +
    '  "rules": [\n' +
    '    { "ruleSetId": "a", "version": 1, "fn": "nope" },\n' +
    '    { "ruleSetId": "a", "version": 1, "fn": "still-nope" }\n' +
    "  ],\n" +
    '  "odd.key": "value"\n' +
    "}\n";
  fs.writeFileSync(source, text, "utf8");
  const report = lintReportFor(source, [
    {
      code: "duplicate-rule-set",
      severity: "error",
      message: "ruleSetId already appears",
      source,
      path: "$.rules[1]",
      related: [
        { source, path: "$.rules[0]" },
        { source, path: "$.rules[9]" },
        { source: "other.json", path: "$.rules[0]" },
        { path: "$.rules[0]" },
      ],
    },
    {
      code: "unknown-function",
      severity: "warning",
      message: "unknown modifier function",
      source,
      path: "$.rules[0].fn",
    },
    { code: "unknown-operation", severity: "error", message: "not spelled", source, path: "$.rules[0].nope" },
    { code: "quoted-key", severity: "warning", message: "quoted key", source, path: '$["odd.key"]' },
  ]);
  const { vscode, calls, handlers, diagnosticCollection } = activateForCommands({ workflowReport: report });
  const lines = text.split("\n");

  await handlers.get("golt.reviewTransformation")(vscode.Uri.file(source));

  assert.deepEqual(calls.diagnosticCollections, ["golt"]);
  assert.equal(calls.errors.length, 0);
  const uri = vscode.Uri.file(path.resolve(source));
  const diagnostics = diagnosticCollection.entries.get(path.resolve(source));
  assert.ok(diagnostics, "mapped findings are published under the resolved source path");
  assert.equal(diagnostics.length, 3, "the unresolvable finding stays in the Webview report only");
  assert.equal(diagnostics.some((item) => item.code === "unknown-operation"), false);

  const duplicate = diagnostics[0];
  assert.equal(duplicate.message, "ruleSetId already appears");
  assert.equal(duplicate.source, "golt");
  assert.equal(duplicate.code, "duplicate-rule-set");
  assert.equal(duplicate.severity, vscode.DiagnosticSeverity.Error);
  const ruleLine = lines[4];
  assert.equal(duplicate.range.start.line, 4);
  assert.equal(duplicate.range.start.character, ruleLine.indexOf("{"));
  assert.equal(duplicate.range.end.line, 4);
  assert.equal(duplicate.range.end.character, ruleLine.length);
  assert.equal(duplicate.relatedInformation.length, 1, "only same-source mapped related locations become related information");
  assert.equal(duplicate.relatedInformation[0].location.uri.fsPath, uri.fsPath);
  assert.equal(duplicate.relatedInformation[0].location.range.start.line, 3);
  assert.equal(duplicate.relatedInformation[0].location.range.start.character, lines[3].indexOf("{"));
  assert.equal(duplicate.relatedInformation[0].message, "Related location: $.rules[0]");

  const unknown = diagnostics[1];
  assert.equal(unknown.severity, vscode.DiagnosticSeverity.Warning);
  assert.equal(unknown.source, "golt");
  assert.equal(unknown.code, "unknown-function");
  assert.equal(unknown.range.start.line, 3);
  assert.equal(unknown.range.start.character, lines[3].indexOf('"nope"'));
  assert.equal(unknown.range.end.character, lines[3].indexOf('"nope"') + '"nope"'.length);
  assert.equal(unknown.relatedInformation, undefined);

  const quoted = diagnostics[2];
  assert.equal(quoted.code, "quoted-key");
  assert.equal(quoted.range.start.line, 6);
  assert.equal(quoted.range.start.character, lines[6].indexOf('"value"'));
  assert.equal(quoted.range.end.character, lines[6].indexOf('"value"') + '"value"'.length);
  assert.equal(fs.readFileSync(source, "utf8"), text, "publishing findings never rewrites the source text");
});

test("a new report replaces diagnostics and clears them when nothing maps or lint fails", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "rules.json");
  fs.writeFileSync(source, '{ "rules": [ { "fn": "a" }, { "fn": "b" } ] }\n', "utf8");
  const reports = [
    lintReportFor(source, [{ code: "first", severity: "error", message: "first finding", source, path: "$.rules[0].fn" }]),
    lintReportFor(source, [
      { code: "second", severity: "warning", message: "second finding", source, path: "$.rules[1].fn" },
      { code: "missing", severity: "error", message: "not present", source, path: "$.rules[9]" },
    ]),
    lintReportFor(source, [{ code: "missing", severity: "error", message: "not present", source, path: "$.rules[9]" }]),
    lintReportFor(source, [{ code: "first", severity: "error", message: "first finding", source, path: "$.rules[0].fn" }]),
    { ...lintReportFor(source, []), lint: { ok: false, error: { code: "lint-failed", message: "goltlint failed" } } },
  ];
  let index = 0;
  const { vscode, calls, handlers, diagnosticCollection } = activateForCommands({
    workflowReport: () => reports[Math.min(index++, reports.length - 1)],
  });

  await handlers.get("golt.reviewTransformation")(vscode.Uri.file(source));
  let diagnostics = diagnosticCollection.entries.get(path.resolve(source));
  assert.equal(diagnostics.length, 1);
  assert.equal(diagnostics[0].code, "first");

  await handlers.get("golt.reviewTransformation")(vscode.Uri.file(source));
  diagnostics = diagnosticCollection.entries.get(path.resolve(source));
  assert.equal(diagnostics.length, 1, "a new report replaces previous diagnostics for the source");
  assert.equal(diagnostics[0].code, "second");
  assert.equal(diagnostics[0].severity, vscode.DiagnosticSeverity.Warning);

  await handlers.get("golt.reviewTransformation")(vscode.Uri.file(source));
  assert.equal(diagnosticCollection.entries.has(path.resolve(source)), false, "an unmapped-only report clears previous diagnostics");
  assert.equal(calls.diagnosticDeletes.length, 1);

  await handlers.get("golt.reviewTransformation")(vscode.Uri.file(source));
  assert.equal(diagnosticCollection.entries.has(path.resolve(source)), true);

  await handlers.get("golt.reviewTransformation")(vscode.Uri.file(source));
  assert.equal(diagnosticCollection.entries.has(path.resolve(source)), false, "a failed lint run clears diagnostics");
  assert.equal(calls.diagnosticDeletes.length, 2);
});

test("editing or closing a document clears its diagnostics without touching other sources", async (t) => {
  const root = commandWorkspace(t);
  const first = path.join(root, "first.json");
  const second = path.join(root, "second.json");
  fs.writeFileSync(first, '{"a": 1}\n', "utf8");
  fs.writeFileSync(second, '{"b": 2}\n', "utf8");
  const { vscode, calls, handlers, listeners, diagnosticCollection } = activateForCommands({
    workflowReport: (options) =>
      lintReportFor(options.sourcePath, [
        { code: "finding", severity: "error", message: "finding", source: options.sourcePath, path: "$" },
      ]),
  });

  await handlers.get("golt.reviewTransformation")(vscode.Uri.file(first));
  await handlers.get("golt.reviewTransformation")(vscode.Uri.file(second));
  assert.equal(diagnosticCollection.entries.size, 2);

  listeners.get("changeTextDocument")({
    document: { uri: { scheme: "file", fsPath: first } },
  });
  assert.equal(diagnosticCollection.entries.has(path.resolve(first)), false);
  assert.equal(diagnosticCollection.entries.has(path.resolve(second)), true);

  listeners.get("changeTextDocument")({
    document: { uri: { scheme: "untitled", fsPath: second } },
  });
  listeners.get("changeTextDocument")({
    document: { uri: { scheme: "file", fsPath: path.join(root, "unrelated.json") } },
  });
  assert.equal(diagnosticCollection.entries.has(path.resolve(second)), true, "unrelated or non-file documents leave diagnostics alone");

  await handlers.get("golt.reviewTransformation")(vscode.Uri.file(first));
  assert.equal(diagnosticCollection.entries.size, 2);
  listeners.get("closeTextDocument")({ uri: { scheme: "file", fsPath: second } });
  assert.equal(diagnosticCollection.entries.has(path.resolve(second)), false);
  assert.equal(diagnosticCollection.entries.has(path.resolve(first)), true);
  assert.equal(calls.errors.length, 0);
});

test("workspace folder changes clear diagnostics outside the remaining folders", async (t) => {
  const root = commandWorkspace(t);
  const alpha = path.join(root, "alpha");
  const alphaOther = path.join(root, "alpha-other");
  fs.mkdirSync(alpha);
  fs.mkdirSync(alphaOther);
  const first = path.join(alpha, "rules.json");
  const second = path.join(alphaOther, "rules.json");
  fs.writeFileSync(first, '{"a": 1}\n', "utf8");
  fs.writeFileSync(second, '{"b": 2}\n', "utf8");
  const { vscode, handlers, listeners, diagnosticCollection } = activateForCommands({
    workspaceFolders: [{ uri: vscodeUri(alpha) }, { uri: vscodeUri(alphaOther) }],
    workflowReport: (options) =>
      lintReportFor(options.sourcePath, [
        { code: "finding", severity: "error", message: "finding", source: options.sourcePath, path: "$" },
      ]),
  });

  await handlers.get("golt.reviewTransformation")(vscode.Uri.file(first));
  await handlers.get("golt.reviewTransformation")(vscode.Uri.file(second));
  assert.equal(diagnosticCollection.entries.size, 2);

  vscode.workspace.workspaceFolders = [{ uri: vscodeUri(alphaOther) }];
  listeners.get("changeWorkspaceFolders")({});
  assert.equal(diagnosticCollection.entries.has(path.resolve(first)), false);
  assert.equal(diagnosticCollection.entries.has(path.resolve(second)), true);

  await handlers.get("golt.reviewTransformation")(vscode.Uri.file(first));
  vscode.workspace.workspaceFolders = [{ uri: vscodeUri(alpha) }];
  listeners.get("changeWorkspaceFolders")({});
  assert.equal(
    diagnosticCollection.entries.has(path.resolve(second)),
    false,
    "a sibling folder that only shares a name prefix is not inside the workspace folder"
  );
  assert.equal(diagnosticCollection.entries.has(path.resolve(first)), true);
});

test("wrapped specs map conversionRules diagnostics into the wrapper source", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "wrapper.json");
  const text =
    "{\n" +
    "  // wrapper comments stay in place\n" +
    '  "name": "wrapper",\n' +
    '  "conversionRules": [\n' +
    '    { "operation": "shift", "spec": { "a": "b" } },\n' +
    '    { "operation": "bogus", "spec": {} }\n' +
    "  ]\n" +
    "}\n";
  fs.writeFileSync(source, text, "utf8");
  const staged = path.join(root, "staged", "spec.json");
  const report = lintReportFor(
    source,
    [
      {
        code: "duplicate-rule-set",
        severity: "error",
        message: "ruleSetId already appears",
        source: staged,
        path: "$[1]",
        related: [{ source: staged, path: "$[0]" }],
      },
      { code: "unknown-operation", severity: "error", message: "unknown operation", source: staged, path: "$[1].operation" },
    ],
    { kind: "spec", wrapped: true }
  );
  const { vscode, calls, handlers, diagnosticCollection } = activateForCommands({ workflowReport: report });

  await handlers.get("golt.reviewTransformation")(vscode.Uri.file(source));

  const lines = text.split("\n");
  const diagnostics = diagnosticCollection.entries.get(path.resolve(source));
  assert.equal(diagnostics.length, 2);
  assert.equal(diagnostics[0].range.start.line, 5);
  assert.equal(diagnostics[0].range.start.character, lines[5].indexOf("{"));
  assert.equal(diagnostics[0].range.end.line, 5);
  assert.equal(diagnostics[0].range.end.character, lines[5].length);
  assert.equal(diagnostics[1].range.start.line, 5);
  assert.equal(diagnostics[1].range.start.character, lines[5].indexOf('"bogus"'));
  assert.equal(diagnostics[1].range.end.character, lines[5].indexOf('"bogus"') + '"bogus"'.length);
  assert.equal(diagnostics[0].relatedInformation.length, 1);
  assert.equal(diagnostics[0].relatedInformation[0].location.range.start.line, 4);
  assert.equal(diagnostics[0].relatedInformation[0].location.range.start.character, lines[4].indexOf("{"));
  assert.equal(calls.errors.length, 0);
});

test("deactivate clears published diagnostics and disposes the collection", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "rules.json");
  fs.writeFileSync(source, '{"a": 1}\n', "utf8");
  const { vscode, calls, handlers, diagnosticCollection, extension } = activateForCommands({
    workflowReport: lintReportFor(source, [
      { code: "finding", severity: "error", message: "finding", source, path: "$.a" },
    ]),
  });

  await handlers.get("golt.reviewTransformation")(vscode.Uri.file(source));
  assert.equal(diagnosticCollection.entries.size, 1);

  extension.deactivate();

  assert.equal(diagnosticCollection.entries.size, 0);
  assert.equal(calls.diagnosticClears >= 1, true);
  assert.equal(calls.diagnosticDisposed, 1);
});

test("a report whose source changed while the workflow ran clears instead of publishing stale diagnostics", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "rules.json");
  const other = path.join(root, "other.json");
  fs.writeFileSync(source, '{ "rules": [ { "fn": "a" } ] }\n', "utf8");
  fs.writeFileSync(other, '{ "b": 2 }\n', "utf8");
  const reportFor = (sourcePath) =>
    lintReportFor(sourcePath, [
      { code: "finding", severity: "error", message: "finding", source: sourcePath, path: "$" },
    ]);
  let sourceRuns = 0;
  let releaseStaleReport;
  const { vscode, calls, handlers, panel, diagnosticCollection } = activateForCommands({
    workflowReport: (options) => {
      if (options.sourcePath === source) {
        sourceRuns += 1;
        if (sourceRuns === 2) {
          return new Promise((resolve) => {
            releaseStaleReport = () => resolve(reportFor(source));
          });
        }
      }
      return reportFor(options.sourcePath);
    },
  });

  await handlers.get("golt.reviewTransformation")(vscode.Uri.file(source));
  await handlers.get("golt.reviewTransformation")(vscode.Uri.file(other));
  assert.equal(diagnosticCollection.entries.size, 2);

  const running = handlers.get("golt.reviewTransformation")(vscode.Uri.file(source));
  while (!releaseStaleReport) {
    await new Promise((resolve) => setImmediate(resolve));
  }
  // The source changes on disk while the workflow still describes the old text.
  fs.writeFileSync(source, '{ "rules": [ { "fn": "b" } ] }\n', "utf8");
  releaseStaleReport();
  await running;

  assert.equal(
    diagnosticCollection.entries.has(path.resolve(source)),
    false,
    "diagnostics describing the earlier text must not be published after the edit"
  );
  assert.equal(diagnosticCollection.entries.has(path.resolve(other)), true, "other sources keep their diagnostics");
  assert.equal(panel.title, "golt: review - rules.json", "the Webview report is still shown");
  assert.equal(calls.errors.length, 0);
});

test("editing the source buffer while the workflow runs clears diagnostics but still shows the report", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "rules.json");
  fs.writeFileSync(source, '{ "rules": [ { "fn": "a" } ] }\n', "utf8");
  const document = makeDocument(source, { dirty: false });
  const reportFor = (code) =>
    lintReportFor(source, [{ code, severity: "error", message: `message-${code}`, source, path: "$" }]);
  let runCount = 0;
  let releaseStaleReport;
  const { vscode, calls, handlers, listeners, panel, diagnosticCollection } = activateForCommands({
    textDocuments: [document],
    realWebview: true,
    workflowReport: () => {
      runCount += 1;
      if (runCount === 2) {
        return new Promise((resolve) => {
          releaseStaleReport = () => resolve(reportFor("stale"));
        });
      }
      return reportFor("first");
    },
  });

  await handlers.get("golt.reviewTransformation")(vscode.Uri.file(source));
  assert.equal(diagnosticCollection.entries.has(path.resolve(source)), true);
  assert.match(panel.webview.html, /message-first/);

  const running = handlers.get("golt.reviewTransformation")(vscode.Uri.file(source));
  while (!releaseStaleReport) {
    await new Promise((resolve) => setImmediate(resolve));
  }
  document.isDirty = true;
  listeners.get("changeTextDocument")({ document });
  releaseStaleReport();
  await running;

  assert.equal(
    diagnosticCollection.entries.has(path.resolve(source)),
    false,
    "the report describes the saved text, not the unsaved buffer that replaced it"
  );
  assert.match(panel.webview.html, /message-stale/, "the completed report is still shown in the Webview");
  assert.equal(calls.errors.length, 0);
});

test("preview, cancel and confirm re-renders never republish diagnostics cleared by an edit", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "rules.json");
  const fixtures = path.join(root, "fixtures.json");
  const target = path.join(root, "candidate.json");
  fs.writeFileSync(source, '{ "rules": [ { "fn": "a" } ] }\n', "utf8");
  fs.writeFileSync(fixtures, "[]", "utf8");
  const report = verifiedOptimizeReport({ sourcePath: source, fixturesPath: fixtures });
  report.lint = {
    ok: true,
    report: {
      schemaVersion: 1,
      findings: [{ code: "finding", severity: "error", message: "finding", source, path: "$.rules[0].fn" }],
    },
  };
  const { vscode, calls, handlers, listeners, panel, diagnosticCollection, adoptionCalls } = activateForCommands({
    workflowReport: () => report,
    saveDialogResult: () => vscodeUri(target),
    warningAnswer: "Write Candidate",
  });

  await handlers.get("golt.optimizeSpec")(vscode.Uri.file(source));
  assert.equal(diagnosticCollection.entries.has(path.resolve(source)), true);

  listeners.get("changeTextDocument")({ document: { uri: vscodeUri(source) } });
  assert.equal(diagnosticCollection.entries.has(path.resolve(source)), false);

  await panel.webview.messageHandler({ type: "adopt" });
  assert.equal(adoptionCalls.preview.length, 1);
  assert.equal(
    diagnosticCollection.entries.has(path.resolve(source)),
    false,
    "rendering the candidate preview must not republish cleared diagnostics"
  );

  await panel.webview.messageHandler({ type: "cancel-preview" });
  assert.equal(
    diagnosticCollection.entries.has(path.resolve(source)),
    false,
    "cancelling the preview must not republish cleared diagnostics"
  );

  await panel.webview.messageHandler({ type: "adopt" });
  await panel.webview.messageHandler({ type: "confirm-adopt" });
  assert.equal(adoptionCalls.adopt.length, 1);
  assert.equal(
    diagnosticCollection.entries.has(path.resolve(source)),
    false,
    "adopting the candidate must not republish cleared diagnostics"
  );
  assert.equal(calls.errors.length, 0);
});

test("a fatal workflow failure clears the source's previous diagnostics", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "rules.json");
  const other = path.join(root, "other.json");
  fs.writeFileSync(source, '{ "a": 1 }\n', "utf8");
  fs.writeFileSync(other, '{ "b": 2 }\n', "utf8");
  let cliMissing = false;
  const { vscode, calls, handlers, diagnosticCollection } = activateForCommands({
    workflowReport: (options) => {
      if (cliMissing && options.sourcePath === source) {
        throw codedError("cli-not-found", "goltverify was not found; set golt.cliDirectory");
      }
      return lintReportFor(options.sourcePath, [
        { code: "finding", severity: "error", message: "finding", source: options.sourcePath, path: "$" },
      ]);
    },
  });

  await handlers.get("golt.reviewTransformation")(vscode.Uri.file(source));
  await handlers.get("golt.reviewTransformation")(vscode.Uri.file(other));
  assert.equal(diagnosticCollection.entries.size, 2);

  cliMissing = true;
  await handlers.get("golt.reviewTransformation")(vscode.Uri.file(source));
  assert.equal(
    diagnosticCollection.entries.has(path.resolve(source)),
    false,
    "a failed run must not leave the previous run's diagnostics behind"
  );
  assert.equal(diagnosticCollection.entries.has(path.resolve(other)), true, "other sources keep their diagnostics");
  assert.equal(calls.errors.length, 1);
  assert.match(calls.errors[0][0], /goltverify was not found/);
});

test("BOM-prefixed sources report first-line diagnostic columns from the visible text", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "bom.json");
  const text = '\uFEFF{"a": "b", "rules": [{"fn": "x"}]}';
  fs.writeFileSync(source, text, "utf8");
  const report = lintReportFor(source, [
    {
      code: "unknown-function",
      severity: "warning",
      message: "unknown modifier function",
      source,
      path: "$.rules[0].fn",
    },
  ]);
  const { vscode, handlers, diagnosticCollection } = activateForCommands({ workflowReport: report });

  await handlers.get("golt.reviewTransformation")(vscode.Uri.file(source));

  const diagnostics = diagnosticCollection.entries.get(path.resolve(source));
  assert.equal(diagnostics.length, 1);
  const column = text.indexOf('"x"') - 1;
  assert.equal(diagnostics[0].range.start.line, 0);
  assert.equal(diagnostics[0].range.start.character, column);
  assert.equal(diagnostics[0].range.end.line, 0);
  assert.equal(diagnostics[0].range.end.character, column + '"x"'.length);
});

test("closing the document while a workflow runs keeps its diagnostics cleared", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "rules.json");
  fs.writeFileSync(source, '{ "rules": [ { "fn": "a" } ] }\n', "utf8");
  const report = lintReportFor(source, [
    { code: "finding", severity: "error", message: "finding", source, path: "$" },
  ]);
  let runCount = 0;
  let releaseRun;
  const { vscode, calls, handlers, listeners, diagnosticCollection } = activateForCommands({
    workflowReport: () => {
      runCount += 1;
      if (runCount === 2) {
        return new Promise((resolve) => {
          releaseRun = () => resolve(report);
        });
      }
      return report;
    },
  });

  await handlers.get("golt.reviewTransformation")(vscode.Uri.file(source));
  assert.equal(diagnosticCollection.entries.has(path.resolve(source)), true);

  const running = handlers.get("golt.reviewTransformation")(vscode.Uri.file(source));
  while (!releaseRun) {
    await new Promise((resolve) => setImmediate(resolve));
  }
  listeners.get("closeTextDocument")({ uri: { scheme: "file", fsPath: source } });
  assert.equal(diagnosticCollection.entries.has(path.resolve(source)), false);
  releaseRun();
  await running;

  assert.equal(
    diagnosticCollection.entries.has(path.resolve(source)),
    false,
    "a run started before the document closed must not republish diagnostics for it"
  );
  assert.equal(calls.errors.length, 0);
});

test("removing the workspace folder while a workflow runs keeps its diagnostics cleared", async (t) => {
  const root = commandWorkspace(t);
  const folder = path.join(root, "workspace");
  const otherFolder = path.join(root, "other");
  fs.mkdirSync(folder);
  fs.mkdirSync(otherFolder);
  const source = path.join(folder, "rules.json");
  fs.writeFileSync(source, '{ "rules": [ { "fn": "a" } ] }\n', "utf8");
  const report = lintReportFor(source, [
    { code: "finding", severity: "error", message: "finding", source, path: "$" },
  ]);
  let runCount = 0;
  let releaseRun;
  const { vscode, handlers, listeners, diagnosticCollection } = activateForCommands({
    workspaceFolders: [{ uri: vscodeUri(folder) }],
    workflowReport: () => {
      runCount += 1;
      if (runCount === 2) {
        return new Promise((resolve) => {
          releaseRun = () => resolve(report);
        });
      }
      return report;
    },
  });

  await handlers.get("golt.reviewTransformation")(vscode.Uri.file(source));
  assert.equal(diagnosticCollection.entries.has(path.resolve(source)), true);

  const running = handlers.get("golt.reviewTransformation")(vscode.Uri.file(source));
  while (!releaseRun) {
    await new Promise((resolve) => setImmediate(resolve));
  }
  vscode.workspace.workspaceFolders = [{ uri: vscodeUri(otherFolder) }];
  listeners.get("changeWorkspaceFolders")({});
  assert.equal(diagnosticCollection.entries.has(path.resolve(source)), false);
  releaseRun();
  await running;

  assert.equal(
    diagnosticCollection.entries.has(path.resolve(source)),
    false,
    "a run for a removed workspace folder must not republish diagnostics"
  );
});

test("an older run finishing late never clears a newer run's diagnostics", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "rules.json");
  fs.writeFileSync(source, '{ "rules": [ { "fn": "a" } ] }\n', "utf8");
  const reportFor = (code) =>
    lintReportFor(source, [{ code, severity: "error", message: code, source, path: "$" }]);
  let runCount = 0;
  let releaseOlderRun;
  const { vscode, calls, handlers, diagnosticCollection } = activateForCommands({
    workflowReport: () => {
      runCount += 1;
      if (runCount === 1) {
        return new Promise((resolve) => {
          releaseOlderRun = () => resolve(reportFor("older"));
        });
      }
      return reportFor("newer");
    },
  });

  const older = handlers.get("golt.reviewTransformation")(vscode.Uri.file(source));
  while (!releaseOlderRun) {
    await new Promise((resolve) => setImmediate(resolve));
  }
  // The source changes and a newer run publishes findings for the new text.
  fs.writeFileSync(source, '{ "rules": [ { "fn": "b" } ] }\n', "utf8");
  await handlers.get("golt.reviewTransformation")(vscode.Uri.file(source));
  let diagnostics = diagnosticCollection.entries.get(path.resolve(source));
  assert.equal(diagnostics.length, 1);
  assert.equal(diagnostics[0].code, "newer");

  releaseOlderRun();
  await older;

  diagnostics = diagnosticCollection.entries.get(path.resolve(source));
  assert.ok(diagnostics, "the older run's snapshot mismatch must not clear newer diagnostics");
  assert.equal(diagnostics.length, 1);
  assert.equal(diagnostics[0].code, "newer");
  assert.equal(calls.errors.length, 0);
});

test("a stale preview refresh captures its snapshot after saving unsaved editor changes", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "rules.json");
  const fixtures = path.join(root, "fixtures.json");
  const target = path.join(root, "candidate.json");
  const editedText = '{\n  "rules": [ { "fn": "b" } ]\n}\n';
  fs.writeFileSync(source, '{ "rules": [ { "fn": "a" } ] }\n', "utf8");
  fs.writeFileSync(fixtures, "[]", "utf8");
  const document = makeDocument(source, { dirty: false });
  const saveDocument = document.save.bind(document);
  document.save = async () => {
    const saved = await saveDocument();
    if (saved) {
      fs.writeFileSync(source, editedText, "utf8");
    }
    return saved;
  };
  let workflowCount = 0;
  let adoptCalls = 0;
  const { vscode, calls, handlers, listeners, panel, diagnosticCollection } = activateForCommands({
    textDocuments: [document],
    workflowReport: () => {
      workflowCount += 1;
      const report = verifiedOptimizeReport({ sourcePath: source, fixturesPath: fixtures });
      report.lint = {
        ok: true,
        report: {
          schemaVersion: 1,
          findings: [{ code: "finding", severity: "error", message: "finding", source, path: "$.rules[0].fn" }],
        },
      };
      report.comparison.report.verification.beforeHash = `before-${workflowCount}`;
      return report;
    },
    saveDialogResult: () => vscodeUri(target),
    warningAnswer: (...args) => (/unsaved changes/.test(args[0]) ? "Save and Continue" : "Write Candidate"),
    previewResult: () => ({ ...candidatePreview("optimize"), candidateText: `{"a":"preview-${workflowCount}"}\n` }),
    adoptResult: () => {
      adoptCalls += 1;
      throw codedError("stale-preview", "goltverify optimize: stale preview: -expect-after-hash does not match");
    },
  });

  await handlers.get("golt.optimizeSpec")(vscode.Uri.file(source));
  await panel.webview.messageHandler({ type: "adopt" });
  assert.equal(diagnosticCollection.entries.has(path.resolve(source)), true);

  document.isDirty = true;
  listeners.get("changeTextDocument")({ document });
  assert.equal(diagnosticCollection.entries.has(path.resolve(source)), false);

  await panel.webview.messageHandler({ type: "confirm-adopt" });

  assert.equal(adoptCalls, 1, "the first confirm is refused as stale");
  assert.equal(document.saveCalls, 1, "the refresh saves the dirty document before it reads the source");
  assert.equal(calls.workflows.length, 2, "the stale preview reruns the comparison on the saved text");
  const diagnostics = diagnosticCollection.entries.get(path.resolve(source));
  assert.ok(diagnostics, "the refreshed report publishes diagnostics for the saved text");
  assert.equal(diagnostics.length, 1);
  assert.equal(
    diagnostics[0].range.start.line,
    editedText.split("\n").findIndex((line) => line.includes('"b"')),
    "the refreshed diagnostic maps into the saved text"
  );
  assert.equal(calls.errors.length, 0);
});

test("an older run finishing late never overwrites the Webview report of a newer run", async (t) => {
  const root = commandWorkspace(t);
  const source = path.join(root, "rules.json");
  fs.writeFileSync(source, '{ "rules": [ { "fn": "a" } ] }\n', "utf8");
  const reportFor = (code) =>
    lintReportFor(source, [{ code, severity: "error", message: `message-${code}`, source, path: "$" }]);
  let runCount = 0;
  let releaseOlderRun;
  const { vscode, calls, handlers, panel, diagnosticCollection } = activateForCommands({
    realWebview: true,
    workflowReport: () => {
      runCount += 1;
      if (runCount === 1) {
        return new Promise((resolve) => {
          releaseOlderRun = () => resolve(reportFor("older"));
        });
      }
      return reportFor("newer");
    },
  });

  const older = handlers.get("golt.reviewTransformation")(vscode.Uri.file(source));
  while (!releaseOlderRun) {
    await new Promise((resolve) => setImmediate(resolve));
  }
  await handlers.get("golt.reviewTransformation")(vscode.Uri.file(source));
  assert.match(panel.webview.html, /message-newer/);
  assert.equal(panel.webview.html.includes("message-older"), false);

  releaseOlderRun();
  await older;

  assert.match(panel.webview.html, /message-newer/, "the late older report must not overwrite the Webview");
  assert.equal(panel.webview.html.includes("message-older"), false);
  const diagnostics = diagnosticCollection.entries.get(path.resolve(source));
  assert.equal(diagnostics.length, 1);
  assert.equal(diagnostics[0].code, "newer");
  assert.equal(calls.errors.length, 0);
});

test("openReviewBundle validates the selected bundle and shows the bundle webview", async () => {
  const bundlePath = path.join(workspaceRoot, "evidence.json");
  const bundle = {
    schemaVersion: 1,
    bundleHash: "c".repeat(64),
    generator: { command: "goltreview", version: "0.8.0" },
    tools: { goltlint: "0.8.0", golttrace: "0.8.0", goltverify: "0.8.0" },
    privacy: { sourceNamesIncluded: false, fixtureNamesIncluded: false, payloadIncluded: false },
    source: { kind: "spec", hash: "source-hash" },
    reports: {
      lint: { schemaVersion: 1, status: "notRun", reason: "not requested" },
      trace: { schemaVersion: 1, status: "notRun", reason: "-input was not supplied" },
      verification: { schemaVersion: 1, status: "notRun", reason: "no before/after comparison or proposal was requested" },
      optimize: { schemaVersion: 1, status: "notRun", reason: "not requested" },
      lift: { schemaVersion: 1, status: "notRun", reason: "not requested" },
    },
    coverage: { trace: { status: "notRun" }, verification: { status: "notRun" } },
  };
  const raw = JSON.stringify(bundle);
  const cliDirectory = path.join(workspaceRoot, "cli");
  const { vscode, calls, handlers, panel, bundleCalls } = activateForCommands({
    cliDirectory,
    realWebview: true,
    bundleResult: () => ({
      bundle,
      raw,
      tool: { command: "goltreview", version: "0.8.0" },
      bundlePath: path.resolve(bundlePath),
    }),
  });

  await handlers.get("golt.openReviewBundle")(vscode.Uri.file(bundlePath));
  assert.equal(calls.errors.length, 0);
  assert.equal(calls.workflows.length, 0, "opening a bundle must not run a report workflow");
  assert.equal(bundleCalls.load.length, 1);
  assert.equal(bundleCalls.load[0].bundlePath, bundlePath);
  assert.equal(bundleCalls.load[0].options.cliDirectory, cliDirectory);
  assert.equal(panel.title, "golt: review bundle - evidence.json");
  assert.match(panel.webview.html, /<h1>golt review bundle<\/h1>/);
  assert.match(panel.webview.html, new RegExp("c".repeat(64)));
  assert.match(panel.webview.html, /Not run: -input was not supplied/);
  assert.match(panel.webview.html, /Validated by <code>goltreview -validate-bundle<\/code>/);
  assert.match(panel.webview.html, /Opening a review bundle never writes files/);

  await handlers.get("golt.reviewTransformation")(vscode.Uri.file(path.join(workspaceRoot, "spec.json")));
  assert.equal(calls.errors.length, 0);
  assert.equal(panel.title, "golt: review - spec.json");
  assert.match(panel.webview.html, /<h1>golt review<\/h1>/);
});

test("openReviewBundle reports CLI validation failures without updating the webview", async () => {
  const bundlePath = path.join(workspaceRoot, "tampered.json");
  const failure = codedError(
    "invalid-bundle",
    "goltreview -validate-bundle: review: invalid bundle: bundleHash does not match content"
  );
  const { vscode, calls, handlers, panel, renderCalls } = activateForCommands({ bundleResult: failure });

  await handlers.get("golt.openReviewBundle")(vscode.Uri.file(bundlePath));
  assert.equal(calls.errors.length, 1);
  assert.match(calls.errors[0][0], /^golt: /);
  assert.match(calls.errors[0][0], /invalid bundle: bundleHash does not match content/);
  assert.equal(panel.title, "");
  assert.equal(panel.webview.html, "");
  assert.equal(renderCalls.bundle.length, 0);
});

test("openReviewBundle uses the active JSON editor and cancels cleanly when no bundle is chosen", async () => {
  const activePath = path.join(workspaceRoot, "active-bundle.json");
  const active = activateForCommands({
    activeTextEditor: { document: { uri: { scheme: "file", fsPath: activePath } } },
  });
  await active.handlers.get("golt.openReviewBundle")();
  assert.equal(active.calls.errors.length, 0);
  assert.equal(active.bundleCalls.load.length, 1);
  assert.equal(active.bundleCalls.load[0].bundlePath, activePath);
  assert.equal(active.panel.title, "golt: review bundle - active-bundle.json");

  const empty = activateForCommands();
  await empty.handlers.get("golt.openReviewBundle")();
  assert.equal(empty.calls.errors.length, 0);
  assert.equal(empty.bundleCalls.load.length, 0);
  assert.equal(empty.calls.openDialogs.length, 1);
});
