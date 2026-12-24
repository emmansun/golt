"use strict";

const crypto = require("node:crypto");
const path = require("node:path");
const vscode = require("vscode");

const {
  adoptCandidate,
  evaluateLiftGate,
  evaluateOptimizeGate,
  previewCandidate,
  suggestCandidatePath,
} = require("./adoption");
const { loadBundle } = require("./bundle");
const { lintDiagnostics, readSourceText } = require("./diagnostics");
const { discoverCompanions, fixtureSourcePaths } = require("./discovery");
const { runWorkflow } = require("./workflow");
const { renderBundleHtml, renderReportHtml } = require("./webview");
const {
  generateWitnessReport,
  summarizeWitnessReport,
  suggestWitnessFixturesPath,
  validateWitnessTarget,
  witnessReportsMatch,
  writeWitnessFixtures,
} = require("./witness");

const REPORT_VIEW_TYPE = "golt.report";
const DIAGNOSTIC_COLLECTION_NAME = "golt";
const DIAGNOSTIC_SOURCE = "golt";
const JSON_FILTERS = { "JSON files": ["json", "jsonc"], "All files": ["*"] };
const WORKFLOW_PATH_KEYS = ["sourcePath", "inputPath", "fixturesPath", "baselinePath"];

let extensionContext = null;
let reportPanel = null;
let diagnosticCollection = null;
const sourceDiagnostics = new Map();
const activeRuns = new Map();

function configuredCliDirectory() {
  const value = vscode.workspace.getConfiguration("golt").get("cliDirectory", "");
  if (typeof value !== "string") {
    return undefined;
  }
  const trimmed = value.trim();
  return trimmed || undefined;
}

function ensurePanel() {
  if (reportPanel) {
    return reportPanel;
  }
  const mediaRoot = vscode.Uri.joinPath(extensionContext.extensionUri, "media");
  const panel = vscode.window.createWebviewPanel(
    REPORT_VIEW_TYPE,
    "golt review",
    { viewColumn: vscode.ViewColumn.Beside, preserveFocus: true },
    {
      enableScripts: true,
      localResourceRoots: [mediaRoot],
    }
  );
  const state = { panel, mediaRoot, report: null, preview: null, previewError: null, bundle: null };
  reportPanel = state;
  panel.onDidDispose(() => {
    if (reportPanel === state) {
      reportPanel = null;
    }
  });
  panel.webview.onDidReceiveMessage((message) => handleWebviewMessage(state, message));
  return state;
}

function toVscodeRange(range) {
  return new vscode.Range(
    new vscode.Position(range.start.line, range.start.character),
    new vscode.Position(range.end.line, range.end.character)
  );
}

function clearSourceDiagnostics(sourcePath) {
  if (typeof sourcePath !== "string" || sourcePath.length === 0) {
    return;
  }
  const key = pathKey(sourcePath);
  const entry = sourceDiagnostics.get(key);
  if (!entry) {
    return;
  }
  sourceDiagnostics.delete(key);
  if (diagnosticCollection) {
    diagnosticCollection.delete(entry.uri);
  }
}

function clearAllDiagnostics() {
  sourceDiagnostics.clear();
  if (diagnosticCollection) {
    diagnosticCollection.clear();
  }
}

function buildVscodeDiagnostics(uri, descriptors) {
  return descriptors.map((descriptor) => {
    const severity =
      descriptor.severity === "error" ? vscode.DiagnosticSeverity.Error : vscode.DiagnosticSeverity.Warning;
    const message = descriptor.message || descriptor.code || "golt lint finding";
    const diagnostic = new vscode.Diagnostic(toVscodeRange(descriptor.range), message, severity);
    diagnostic.source = DIAGNOSTIC_SOURCE;
    if (descriptor.code) {
      diagnostic.code = descriptor.code;
    }
    if (descriptor.related.length > 0) {
      diagnostic.relatedInformation = descriptor.related.map((related) => {
        const location = new vscode.Location(uri, toVscodeRange(related.range));
        return new vscode.DiagnosticRelatedInformation(location, `Related location: ${related.path}`);
      });
    }
    return diagnostic;
  });
}

// Lint findings are published only for paths the source-token scanner maps to
// an exact range. Unmapped or ambiguous findings stay in the Webview report.
function publishLintDiagnostics(report) {
  if (!diagnosticCollection) {
    return;
  }
  const source = report && report.source;
  const sourcePath = source && typeof source.path === "string" ? source.path : "";
  if (!sourcePath) {
    clearAllDiagnostics();
    return;
  }
  const lint = report.lint;
  if (!lint || !lint.ok || !lint.report) {
    clearSourceDiagnostics(sourcePath);
    return;
  }
  const text = readSourceText(sourcePath);
  if (text === null) {
    clearSourceDiagnostics(sourcePath);
    return;
  }
  const descriptors = lintDiagnostics(lint.report, text, {
    wrapped: source.wrapped === true,
    sourcePath,
  });
  if (descriptors.length === 0) {
    clearSourceDiagnostics(sourcePath);
    return;
  }
  const resolved = path.resolve(sourcePath);
  const uri = vscode.Uri.file(resolved);
  diagnosticCollection.set(uri, buildVscodeDiagnostics(uri, descriptors));
  sourceDiagnostics.set(pathKey(resolved), { uri, sourcePath: resolved });
}

function openDocumentForPath(sourcePath) {
  const documents = Array.isArray(vscode.workspace.textDocuments) ? vscode.workspace.textDocuments : [];
  const key = pathKey(sourcePath);
  for (const document of documents) {
    const uri = document && document.uri;
    if (!uri || uri.scheme !== "file" || typeof uri.fsPath !== "string") {
      continue;
    }
    if (pathKey(uri.fsPath) === key) {
      return document;
    }
  }
  return null;
}

function captureSourceSnapshot(sourcePath) {
  if (typeof sourcePath !== "string" || sourcePath.length === 0) {
    return null;
  }
  return readSourceText(sourcePath);
}

// A report describes the file as the workflow read it. If the file or an open
// editor buffer changed while the workflow ran, its diagnostics must not be
// published against the newer text.
function sourceMatchesSnapshot(sourcePath, snapshot) {
  if (typeof snapshot !== "string" || typeof sourcePath !== "string" || sourcePath.length === 0) {
    return false;
  }
  const document = openDocumentForPath(sourcePath);
  if (document && document.isDirty) {
    return false;
  }
  return readSourceText(sourcePath) === snapshot;
}

// Each run for a source holds a token. A newer run supersedes an older one
// (current = false) so the late report can neither overwrite the Webview nor
// touch diagnostics. Editing or closing the document or removing its workspace
// folder only interrupts the run (interrupted = true): its diagnostics are
// dropped, but the completed report is still shown in the Webview.
function beginRun(sourcePath) {
  if (typeof sourcePath !== "string" || sourcePath.length === 0) {
    return null;
  }
  const key = pathKey(sourcePath);
  const previous = activeRuns.get(key);
  if (previous) {
    previous.current = false;
  }
  const run = { key, sourcePath, current: true, interrupted: false };
  activeRuns.set(key, run);
  return run;
}

function endRun(run) {
  if (run && activeRuns.get(run.key) === run) {
    activeRuns.delete(run.key);
  }
}

function isCurrentRun(run) {
  return Boolean(run && run.current && activeRuns.get(run.key) === run);
}

// Only a current, uninterrupted run may publish or clear diagnostics.
function isLiveRun(run) {
  return isCurrentRun(run) && !run.interrupted;
}

function invalidateRunForPath(sourcePath) {
  if (typeof sourcePath !== "string" || sourcePath.length === 0) {
    return;
  }
  const run = activeRuns.get(pathKey(sourcePath));
  if (run) {
    run.interrupted = true;
  }
}

function publishRefreshedDiagnostics(report, snapshotPath, snapshot, run) {
  if (run && !isLiveRun(run)) {
    return;
  }
  const reportPath = report && report.source && typeof report.source.path === "string" ? report.source.path : "";
  const targetPath = reportPath || snapshotPath;
  if (
    snapshotPath &&
    reportPath &&
    pathKey(reportPath) === pathKey(snapshotPath) &&
    sourceMatchesSnapshot(snapshotPath, snapshot)
  ) {
    publishLintDiagnostics(report);
  } else {
    clearSourceDiagnostics(targetPath);
  }
}

function clearDiagnosticsForDocument(document) {
  const uri = document && document.uri;
  if (!uri || uri.scheme !== "file" || typeof uri.fsPath !== "string") {
    return;
  }
  invalidateRunForPath(uri.fsPath);
  clearSourceDiagnostics(uri.fsPath);
}

function pathInsideFolder(sourcePath, folder) {
  const folderPath = folder && folder.uri && typeof folder.uri.fsPath === "string" ? folder.uri.fsPath : "";
  if (!folderPath) {
    return false;
  }
  const sourceKey = pathKey(sourcePath);
  const folderKey = pathKey(folderPath);
  if (sourceKey === folderKey) {
    return true;
  }
  const prefix = folderKey.endsWith(path.sep) ? folderKey : `${folderKey}${path.sep}`;
  return sourceKey.startsWith(prefix);
}

function cleanupWorkspaceDiagnostics() {
  const folders = Array.isArray(vscode.workspace.workspaceFolders) ? vscode.workspace.workspaceFolders : [];
  for (const entry of Array.from(sourceDiagnostics.values())) {
    if (!folders.some((folder) => pathInsideFolder(entry.sourcePath, folder))) {
      clearSourceDiagnostics(entry.sourcePath);
    }
  }
  for (const run of activeRuns.values()) {
    if (!folders.some((folder) => pathInsideFolder(run.sourcePath, folder))) {
      run.interrupted = true;
    }
  }
}

function showReport(report, preview = null, previewError = null) {
  const state = ensurePanel();
  state.report = report;
  state.preview = preview || null;
  state.previewError = previewError || null;
  state.bundle = null;
  state.panel.title = `golt: ${report.mode} - ${path.basename(report.source.path)}`;
  const webview = state.panel.webview;
  const nonce = crypto.randomBytes(16).toString("base64");
  const scriptUri = webview.asWebviewUri(vscode.Uri.joinPath(state.mediaRoot, "report.js"));
  const styleUri = webview.asWebviewUri(vscode.Uri.joinPath(state.mediaRoot, "report.css"));
  webview.html = renderReportHtml(
    report,
    {
      nonce,
      cspSource: webview.cspSource,
      reportScriptUri: scriptUri.toString(),
      reportStyleUri: styleUri.toString(),
    },
    state.preview,
    state.previewError
  );
  state.panel.reveal(vscode.ViewColumn.Beside, true);
}

function showBundle(loaded) {
  const state = ensurePanel();
  state.report = null;
  state.preview = null;
  state.previewError = null;
  state.bundle = loaded;
  state.panel.title = `golt: review bundle - ${path.basename(loaded.bundlePath)}`;
  const webview = state.panel.webview;
  const nonce = crypto.randomBytes(16).toString("base64");
  const scriptUri = webview.asWebviewUri(vscode.Uri.joinPath(state.mediaRoot, "report.js"));
  const styleUri = webview.asWebviewUri(vscode.Uri.joinPath(state.mediaRoot, "report.css"));
  webview.html = renderBundleHtml(loaded.bundle, loaded.raw, {
    nonce,
    cspSource: webview.cspSource,
    reportScriptUri: scriptUri.toString(),
    reportStyleUri: styleUri.toString(),
  });
  state.panel.reveal(vscode.ViewColumn.Beside, true);
}

// A review bundle is validated by goltreview -validate-bundle before the
// extension renders it. The extension never imports or edits the bundle; the
// CLI owns validation and this view is read-only.
async function openReviewBundle(resource) {
  try {
    const active = activeJsonFileUri();
    const bundlePath =
      resourceFilePath(resource) ||
      (active ? active.fsPath : undefined) ||
      (await pickFile("Select a review evidence bundle"));
    if (!bundlePath) {
      return;
    }
    if (!(await ensureSelectedFilesSaved("bundle review", { sourcePath: bundlePath }))) {
      return;
    }
    const loaded = await vscode.window.withProgress(
      { location: vscode.ProgressLocation.Notification, title: "golt: validating review bundle" },
      () => loadBundle(bundlePath, { cliDirectory: configuredCliDirectory() })
    );
    showBundle(loaded);
  } catch (err) {
    vscode.window.showErrorMessage(`golt: ${(err && err.message) || String(err)}`);
  }
}

function editorColumnBeside(panel) {
  return panel.viewColumn === vscode.ViewColumn.One ? vscode.ViewColumn.Two : vscode.ViewColumn.One;
}

async function openFile(filePath, viewColumn) {
  const document = await vscode.workspace.openTextDocument(vscode.Uri.file(filePath));
  const options = { preview: false };
  if (viewColumn !== undefined) {
    options.viewColumn = viewColumn;
  }
  await vscode.window.showTextDocument(document, options);
}

async function handleWebviewMessage(state, message) {
  if (!reportPanel || reportPanel !== state || !state.report || !message || typeof message.type !== "string") {
    return;
  }
  if (message.type === "open-source") {
    try {
      await openFile(state.report.source.path, editorColumnBeside(state.panel));
    } catch (err) {
      vscode.window.showErrorMessage(`golt: could not open ${state.report.source.path}: ${err.message}`);
    }
    return;
  }
  if (message.type === "adopt") {
    await previewFromReport(state, state.report);
    return;
  }
  if (message.type === "confirm-adopt") {
    if (!state.preview) {
      return;
    }
    await adoptFromReport(state, state.report);
    return;
  }
  if (message.type === "cancel-preview") {
    if (state.preview) {
      showReport(state.report);
    }
  }
}

function notifyEnableAdopt(state) {
  if (reportPanel === state) {
    state.panel.webview.postMessage({ type: "enable-adopt" });
  }
}

function reportSelections(report) {
  const inputs = (report && report.inputs) || {};
  const source = (report && report.source) || {};
  return {
    sourcePath: source.path,
    inputPath: inputs.inputPath,
    fixturesPath: inputs.fixturesPath,
    fixturesSource: inputs.fixturesSource || undefined,
    baselinePath: inputs.baselinePath,
  };
}

function gateForAdoptableReport(report) {
  if (!report.comparison || !report.comparison.ok) {
    const message = report.comparison && report.comparison.error ? report.comparison.error.message : "No comparison report was produced.";
    throw new Error(message);
  }
  const gate = report.mode === "optimize"
    ? evaluateOptimizeGate(report.comparison.report)
    : evaluateLiftGate(report.comparison.report);
  if (!gate.allowed) {
    throw new Error(`Adoption is blocked: ${gate.reasons.map((item) => item.code).join(", ")}.`);
  }
  return gate;
}

async function previewFromReport(state, report) {
  try {
    if (report.mode !== "optimize" && report.mode !== "lift") {
      return;
    }
    if (!(await ensureSelectedFilesSaved(report.mode, reportSelections(report)))) {
      return;
    }
    gateForAdoptableReport(report);
    const preview = await buildCandidatePreview(report);
    showReport(report, preview);
    vscode.window.showInformationMessage(previewReadyMessage(preview));
  } catch (err) {
    if (err && err.code === "stale-preview") {
      await refreshStalePreview(state, report, err);
    } else if (err && err.code === "duplicate-key") {
      showReport(report, null, { code: err.code, message: err.message });
      vscode.window.showErrorMessage(`golt: ${err.message}`);
    } else {
      vscode.window.showErrorMessage(`golt: ${(err && err.message) || String(err)}`);
    }
  } finally {
    notifyEnableAdopt(state);
  }
}

function buildCandidatePreview(report) {
  return vscode.window.withProgress(
    { location: vscode.ProgressLocation.Notification, title: `golt: previewing ${report.mode} candidate` },
    () => previewCandidate({
      mode: report.mode,
      sourcePath: report.source.path,
      fixturesPath: report.inputs.fixturesPath || undefined,
      fixturesSource: report.inputs.fixturesSource || undefined,
      report: report.comparison.report,
      cliDirectory: configuredCliDirectory(),
    })
  );
}

function previewReadyMessage(preview) {
  if (preview.mode === "lift") {
    return "golt: candidate preview ready (cross-format rewrite; see the proposal summary and cross-format line diff). Nothing was written; confirm to choose a new file path.";
  }
  return `golt: candidate preview ready (${preview.changes.length} change(s)). Nothing was written; confirm to choose a new file path.`;
}

// The preview was built from one comparison. When the CLI reports that the
// program or fixtures no longer match the canonical hashes, the old preview is
// discarded and the complete Optimize or Lift comparison is rerun before a new
// preview is shown. The refreshed preview always requires a fresh confirmation.
async function refreshStalePreview(state, report, cause) {
  state.preview = null;
  state.previewError = null;
  showReport(report);
  const mode = report.mode;
  const selections = reportSelections(report);
  let refreshed;
  let snapshot = null;
  let run = null;
  try {
    if (!(await ensureSelectedFilesSaved(mode, selections))) {
      return;
    }
    // The refresh reads the saved files, so the snapshot is taken only after
    // any unsaved editor changes have been saved.
    snapshot = captureSourceSnapshot(selections.sourcePath);
    run = beginRun(selections.sourcePath);
    refreshed = await vscode.window.withProgress(
      { location: vscode.ProgressLocation.Notification, title: `golt: refreshing ${mode} comparison` },
      () => runWorkflow({ mode, ...selections, cliDirectory: configuredCliDirectory() })
    );
  } catch (err) {
    if (!run || isLiveRun(run)) {
      clearSourceDiagnostics(selections.sourcePath);
    }
    endRun(run);
    vscode.window.showErrorMessage(
      `golt: the previous preview is stale and the ${mode} comparison could not be rerun: ${(err && err.message) || String(err)}`
    );
    return;
  }
  if (run && !isCurrentRun(run)) {
    endRun(run);
    return;
  }
  try {
    showReport(refreshed);
    publishRefreshedDiagnostics(refreshed, selections.sourcePath, snapshot, run);
    gateForAdoptableReport(refreshed);
    const preview = await buildCandidatePreview(refreshed);
    if (run && !isCurrentRun(run)) {
      return;
    }
    showReport(refreshed, preview);
    const detail = cause && cause.message ? cause.message : "The source or fixtures changed since the preview.";
    vscode.window.showInformationMessage(
      `golt: ${detail} The ${mode} comparison and candidate preview were refreshed; review the new preview and confirm again to write a candidate.`
    );
  } catch (err) {
    if (err && err.code === "duplicate-key" && (!run || isCurrentRun(run))) {
      showReport(refreshed, null, { code: err.code, message: err.message });
    }
    vscode.window.showErrorMessage(
      `golt: the previous preview is stale and the refreshed preview is not available: ${(err && err.message) || String(err)}`
    );
  } finally {
    endRun(run);
  }
}

async function adoptFromReport(state, report) {
  try {
    if (report.mode !== "optimize" && report.mode !== "lift") {
      return;
    }
    const preview = state.preview;
    if (!preview || typeof preview.candidateText !== "string") {
      return;
    }
    const gate = gateForAdoptableReport(report);
    if (!(await ensureSelectedFilesSaved(report.mode, reportSelections(report)))) {
      return;
    }

    const target = await vscode.window.showSaveDialog({
      title: `Save the verified ${report.mode} candidate as a new file`,
      defaultUri: vscode.Uri.file(suggestCandidatePath(report.source.path, report.mode)),
      saveLabel: "Write Candidate",
      filters: { JSON: ["json"] },
    });
    if (!target) {
      return;
    }

    const confirmation = await vscode.window.showWarningMessage(
      `Write the ${report.mode} candidate to ${target.fsPath}?`,
      {
        modal: true,
        detail:
          `goltverify writes a new file only when the fixture gate is verified on ${gate.fixtures} fixture(s). ` +
          "The source transformation is never modified. Verified on fixtures is sample evidence, not an equivalence proof.",
      },
      "Write Candidate"
    );
    if (confirmation !== "Write Candidate") {
      return;
    }

    const written = await vscode.window.withProgress(
      { location: vscode.ProgressLocation.Notification, title: "golt: writing verified candidate" },
      () => adoptCandidate({
        mode: report.mode,
        sourcePath: report.source.path,
        fixturesPath: report.inputs.fixturesPath || undefined,
        fixturesSource: report.inputs.fixturesSource || undefined,
        targetPath: target.fsPath,
        expectedCandidateText: preview.candidateText,
        report: report.comparison.report,
        cliDirectory: configuredCliDirectory(),
      })
    );
    state.preview = null;
    showReport(report);
    await openFile(written.targetPath, editorColumnBeside(state.panel));
    vscode.window.showInformationMessage(
      `golt: candidate written to ${written.targetPath}. Verified on ${written.gate.fixtures} fixture(s), not an equivalence proof.`
    );
  } catch (err) {
    if (err && err.code === "stale-preview") {
      await refreshStalePreview(state, report, err);
      return;
    }
    if (err && err.code === "candidate-changed" && state.preview) {
      state.preview = null;
      showReport(report);
    }
    vscode.window.showErrorMessage(`golt: ${(err && err.message) || String(err)}`);
  } finally {
    notifyEnableAdopt(state);
  }
}

function activeJsonFileUri() {
  const editor = vscode.window.activeTextEditor;
  if (!editor || editor.document.uri.scheme !== "file") {
    return undefined;
  }
  const extension = path.extname(editor.document.uri.fsPath).toLowerCase();
  if (extension !== ".json" && extension !== ".jsonc") {
    return undefined;
  }
  return editor.document.uri;
}

function resourceFilePath(resource) {
  if (!resource || typeof resource !== "object") {
    return undefined;
  }
  if (resource.scheme && resource.scheme !== "file") {
    return undefined;
  }
  return typeof resource.fsPath === "string" && resource.fsPath ? resource.fsPath : undefined;
}

async function resolveSourcePath(resource, title) {
  const active = activeJsonFileUri();
  const direct = resourceFilePath(resource) || (active ? active.fsPath : undefined);
  if (direct) {
    return direct;
  }
  return pickFile(title);
}

async function pickFile(title, options = {}) {
  const dialog = {
    title,
    canSelectFiles: true,
    canSelectFolders: Boolean(options.canSelectFolders),
    canSelectMany: false,
    openLabel: "Select",
  };
  if (options.defaultUri) {
    dialog.defaultUri = options.defaultUri;
  }
  if (!options.canSelectFolders) {
    dialog.filters = JSON_FILTERS;
  }
  const picked = await vscode.window.showOpenDialog(dialog);
  if (!picked || picked.length === 0) {
    return undefined;
  }
  return picked[0].fsPath;
}

async function pickFixtures() {
  const choice = await vscode.window.showQuickPick(
    [
      { label: "$(file) Fixture file", description: "A JSON array of {\"name\", \"input\"} fixtures", value: "file" },
      { label: "$(folder) Fixture directory", description: "One input document per *.json file", value: "directory" },
    ],
    { title: "golt: select fixtures", ignoreFocusOut: true }
  );
  if (!choice) {
    return undefined;
  }
  return pickFile(choice.value === "file" ? "Select a fixture file" : "Select a fixture directory", {
    canSelectFolders: choice.value === "directory",
  });
}

async function pickOptional(title, pickLabel, skipLabel, pick) {
  const choice = await vscode.window.showQuickPick(
    [
      { label: `$(file) ${pickLabel}`, value: "pick" },
      { label: `$(circle-slash) ${skipLabel}`, value: "skip" },
    ],
    { title, ignoreFocusOut: true }
  );
  if (!choice) {
    return { cancelled: true };
  }
  if (choice.value === "skip") {
    return { cancelled: false, value: null };
  }
  const value = await pick();
  if (value === undefined) {
    return { cancelled: true };
  }
  return { cancelled: false, value };
}

function pathKey(value) {
  const resolved = path.resolve(value);
  return process.platform === "win32" ? resolved.toLowerCase() : resolved;
}

function matchesSelectedPath(documentPath, selectedPath) {
  const documentKey = pathKey(documentPath);
  const selectedKey = pathKey(selectedPath);
  const separator = path.sep.toLowerCase();
  return documentKey === selectedKey || documentKey.startsWith(`${selectedKey}${separator}`);
}

// The CLI reads selected files from disk, so unsaved editor buffers would make
// the report describe a different file than the one the user is looking at.
function dirtySelectedDocuments(selections) {
  const selected = [
    ...WORKFLOW_PATH_KEYS.map((key) => selections[key]),
    ...fixtureSourcePaths(selections.fixturesSource),
  ].filter((value) => typeof value === "string" && value.length > 0);
  if (selected.length === 0) {
    return [];
  }
  return vscode.workspace.textDocuments.filter((document) => {
    if (!document.isDirty || !document.uri || document.uri.scheme !== "file") {
      return false;
    }
    return selected.some((value) => matchesSelectedPath(document.uri.fsPath, value));
  });
}

async function ensureSelectedFilesSaved(mode, selections) {
  const dirty = dirtySelectedDocuments(selections);
  if (dirty.length === 0) {
    return true;
  }
  const names = dirty.map((document) => path.basename(document.uri.fsPath)).join(", ");
  const action = await vscode.window.showWarningMessage(
    `golt: unsaved changes in ${names}. Save before running the ${mode} workflow?`,
    {
      modal: true,
      detail:
        "golt reads the selected files from disk. Unsaved editor changes are not included unless the documents are saved first.",
    },
    "Save and Continue"
  );
  if (action !== "Save and Continue") {
    return false;
  }
  for (const document of dirty) {
    const saved = await document.save();
    if (!saved || document.isDirty) {
      vscode.window.showErrorMessage(`golt: could not save ${document.uri.fsPath}; the workflow was cancelled.`);
      return false;
    }
  }
  return true;
}

async function executeWorkflow(mode, selections) {
  const sourcePath = selections && typeof selections.sourcePath === "string" ? selections.sourcePath : "";
  let run = null;
  try {
    if (!(await ensureSelectedFilesSaved(mode, selections))) {
      return;
    }
    const snapshot = captureSourceSnapshot(sourcePath);
    run = beginRun(sourcePath);
    const report = await vscode.window.withProgress(
      { location: vscode.ProgressLocation.Notification, title: `golt: running ${mode}` },
      () => runWorkflow({ mode, ...selections, cliDirectory: configuredCliDirectory() })
    );
    // A run started earlier may finish after a newer run for the same source;
    // the late report must not overwrite the newer Webview report or its
    // diagnostics. A run interrupted by an edit, closing the document or
    // removing its workspace folder still shows its report, while its
    // diagnostics stay cleared.
    if (!run || isCurrentRun(run)) {
      showReport(report);
      publishRefreshedDiagnostics(report, sourcePath, snapshot, run);
    }
    endRun(run);
  } catch (err) {
    if (!run || isLiveRun(run)) {
      clearSourceDiagnostics(sourcePath);
    }
    endRun(run);
    const action = await vscode.window.showErrorMessage(`golt: ${(err && err.message) || String(err)}`, "Open Settings");
    if (action === "Open Settings") {
      void vscode.commands.executeCommand("workbench.action.openSettings", "golt.cliDirectory");
    }
  }
}

async function reviewTransformation(resource) {
  const sourcePath = await resolveSourcePath(resource, "Select a transformation (mapping table or chainr spec)");
  if (!sourcePath) {
    return;
  }
  const companions = discoverCompanions(sourcePath);
  const hasComparison = Boolean(companions.baselinePath && companions.fixturesSource);
  await executeWorkflow("review", {
    sourcePath,
    inputPath: companions.inputPath,
    fixturesSource: hasComparison ? companions.fixturesSource : null,
    baselinePath: hasComparison ? companions.baselinePath : null,
  });
}

async function reviewTransformationWithOptions(resource) {
  const sourcePath = await resolveSourcePath(resource, "Select a transformation (mapping table or chainr spec)");
  if (!sourcePath) {
    return;
  }
  const input = await pickOptional(
    "golt review: trace an input document",
    "Select an input document for golttrace",
    "Skip trace",
    () => pickFile("Select an input document")
  );
  if (input.cancelled) {
    return;
  }
  const fixtures = await pickOptional(
    "golt review: compare on fixtures",
    "Select fixtures (file or directory)",
    "Skip fixture comparison",
    () => pickFixtures()
  );
  if (fixtures.cancelled) {
    return;
  }
  let fixturesPath = fixtures.value;
  let baselinePath = null;
  if (fixturesPath) {
    const baseline = await pickOptional(
      "golt review: choose a baseline transformation",
      "Select the baseline transformation",
      "Skip comparison",
      () => pickFile("Select the baseline transformation to compare against")
    );
    if (baseline.cancelled) {
      return;
    }
    baselinePath = baseline.value;
    if (!baselinePath) {
      fixturesPath = null;
    }
  }
  await executeWorkflow("review", {
    sourcePath,
    inputPath: input.value,
    fixturesPath,
    baselinePath,
  });
}

async function runCandidateCommand(mode, resource, explicit = false) {
  const verb = mode === "optimize" ? "optimize" : "lift";
  const sourcePath = await resolveSourcePath(resource, `Select a chainr spec to ${verb}`);
  if (!sourcePath) {
    return;
  }
  if (!explicit) {
    const companions = discoverCompanions(sourcePath);
    await executeWorkflow(mode, {
      sourcePath,
      inputPath: null,
      fixturesSource: companions.fixturesSource,
      baselinePath: null,
    });
    return;
  }
  const fixtures = await pickOptional(
    `golt ${verb}: verify on fixtures`,
    "Select fixtures (file or directory)",
    "Skip fixtures (gate stays unverified, adoption blocked)",
    () => pickFixtures()
  );
  if (fixtures.cancelled) {
    return;
  }
  await executeWorkflow(mode, {
    sourcePath,
    inputPath: null,
    fixturesPath: fixtures.value,
    baselinePath: null,
  });
}

async function saveWitnessFixtures(resource) {
  try {
    const sourcePath = await resolveSourcePath(resource, "Select a chainr spec to find uncovered rule witnesses");
    if (!sourcePath) {
      return;
    }
    const companions = discoverCompanions(sourcePath);
    const fixturesSource = companions.fixturesSource;
    if (!(await ensureSelectedFilesSaved("witness", { sourcePath, fixturesSource }))) {
      return;
    }
    let generated = await vscode.window.withProgress(
      { location: vscode.ProgressLocation.Notification, title: "golt: finding uncovered rule witnesses" },
      () => generateWitnessReport({ sourcePath, fixturesSource, cliDirectory: configuredCliDirectory() })
    );
    if (generated.witnesses.length === 0) {
      vscode.window.showInformationMessage(
        "golt: no uncovered rule witnesses were found; no fixture file was written. " +
          `${summarizeWitnessReport(generated)}. Unmeasured targets are not evidence that they are unreachable.`
      );
      return;
    }
    const target = await vscode.window.showSaveDialog({
      title: "Save generated witnesses as a new fixture file",
      defaultUri: vscode.Uri.file(suggestWitnessFixturesPath(sourcePath)),
      saveLabel: "Write Witness Fixtures",
      filters: { JSON: ["json"] },
    });
    if (!target) {
      return;
    }
    validateWitnessTarget({ targetPath: target.fsPath, fixturesSource });
    let changed = false;
    while (true) {
      const confirmation = await vscode.window.showWarningMessage(
        `${changed ? "The uncovered rule witnesses changed. " : ""}Write ${generated.witnesses.length} witness fixture(s) to ${target.fsPath}?`,
        {
          modal: true,
          detail:
            `${summarizeWitnessReport(generated)}. ` +
            "golttrace writes only the reported witnesses; gaps and unmeasured targets are never written. " +
            "An existing destination is refused and the source and existing fixtures are never modified. " +
            "Fixture verification is sample evidence, not an equivalence proof.",
        },
        "Write Witness Fixtures"
      );
      if (confirmation !== "Write Witness Fixtures") {
        return;
      }
      let written;
      try {
        written = await vscode.window.withProgress(
          { location: vscode.ProgressLocation.Notification, title: "golt: writing witness fixtures" },
          () =>
            writeWitnessFixtures({
              sourcePath,
              fixturesSource,
              targetPath: target.fsPath,
              expectedReportHash: generated.report.reportHash,
              cliDirectory: configuredCliDirectory(),
            })
        );
      } catch (err) {
        if (!err || err.code !== "stale-preview") {
          throw err;
        }
        // The CLI refused the write because the report changed since it was
        // confirmed, and created no file. Generate the new report and ask for
        // fresh confirmation of its count and reasons.
        const refreshed = await vscode.window.withProgress(
          { location: vscode.ProgressLocation.Notification, title: "golt: rechecking uncovered rule witnesses" },
          () => generateWitnessReport({ sourcePath, fixturesSource, cliDirectory: configuredCliDirectory() })
        );
        if (refreshed.witnesses.length === 0) {
          vscode.window.showInformationMessage(
            "golt: the witnesses changed and no uncovered rule witnesses remain; no fixture file was written. " +
              `${summarizeWitnessReport(refreshed)}. Unmeasured targets are not evidence that they are unreachable.`
          );
          return;
        }
        vscode.window.showInformationMessage(
          "golt: the witnesses changed since they were generated; review the updated count and confirm again before writing. " +
            summarizeWitnessReport(refreshed)
        );
        generated = refreshed;
        changed = true;
        continue;
      }
      // The CLI checked the confirmed reportHash before creating the file. These
      // checks are a defensive guard in case a CLI or wrapper reports otherwise.
      if (
        (written.report && !witnessReportsMatch(generated, written.report)) ||
        (written.report && written.report.reportHash !== generated.report.reportHash) ||
        (typeof written.witnesses === "number" && written.witnesses !== generated.witnesses.length)
      ) {
        throw new Error(
          `the witnesses changed while golttrace was writing ${written.targetPath}; ` +
            `review or remove the file and generate the witness fixtures again (confirmed ${generated.witnesses.length}).`
        );
      }
      vscode.window.showInformationMessage(
        `golt: witness fixtures written to ${written.targetPath}. ` +
          `Use them with goltverify -fixtures "${written.targetPath}" (or the extension's Choose Fixtures picker). ` +
          "Witness verification is sample evidence, not an equivalence proof."
      );
      return;
    }
  } catch (err) {
    vscode.window.showErrorMessage(`golt: ${(err && err.message) || String(err)}`);
  }
}

function activate(context) {
  extensionContext = context;
  diagnosticCollection = vscode.languages.createDiagnosticCollection(DIAGNOSTIC_COLLECTION_NAME);
  context.subscriptions.push(
    diagnosticCollection,
    vscode.commands.registerCommand("golt.reviewTransformation", (resource) => reviewTransformation(resource)),
    vscode.commands.registerCommand("golt.reviewTransformationWithOptions", (resource) => reviewTransformationWithOptions(resource)),
    vscode.commands.registerCommand("golt.optimizeSpec", (resource) => runCandidateCommand("optimize", resource)),
    vscode.commands.registerCommand("golt.optimizeSpecWithOptions", (resource) => runCandidateCommand("optimize", resource, true)),
    vscode.commands.registerCommand("golt.liftSpec", (resource) => runCandidateCommand("lift", resource)),
    vscode.commands.registerCommand("golt.liftSpecWithOptions", (resource) => runCandidateCommand("lift", resource, true)),
    vscode.commands.registerCommand("golt.saveWitnessFixtures", (resource) => saveWitnessFixtures(resource)),
    vscode.commands.registerCommand("golt.openReviewBundle", (resource) => openReviewBundle(resource)),
    vscode.workspace.onDidChangeTextDocument((event) => {
      if (event && event.document) {
        clearDiagnosticsForDocument(event.document);
      }
    }),
    vscode.workspace.onDidCloseTextDocument((document) => clearDiagnosticsForDocument(document)),
    vscode.workspace.onDidChangeWorkspaceFolders(() => cleanupWorkspaceDiagnostics())
  );
}

function deactivate() {
  clearAllDiagnostics();
  activeRuns.clear();
  if (diagnosticCollection) {
    diagnosticCollection.dispose();
  }
  diagnosticCollection = null;
  sourceDiagnostics.clear();
  extensionContext = null;
  reportPanel = null;
}

module.exports = { activate, deactivate, ensureSelectedFilesSaved };
