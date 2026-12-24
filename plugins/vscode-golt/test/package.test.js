"use strict";

const assert = require("node:assert/strict");
const { execFileSync } = require("node:child_process");
const fs = require("node:fs");
const path = require("node:path");
const test = require("node:test");

const pluginRoot = path.resolve(__dirname, "..");
const manifestPath = path.join(pluginRoot, "package.json");
const manifest = JSON.parse(fs.readFileSync(manifestPath, "utf8"));

function source(relativePath) {
  return fs.readFileSync(path.join(pluginRoot, relativePath), "utf8");
}

test("extension manifest matches the commands and settings the extension registers", () => {
  assert.equal(manifest.name, "vscode-golt");
  assert.equal(manifest.displayName, "golt JSON Transformation");
  assert.match(manifest.description, /JOLT JSON transformations/);
  assert.match(manifest.description, /goltlint/);
  assert.match(manifest.description, /goltreview/);
  assert.equal(manifest.main, "./src/extension.js");
  assert.equal(manifest.dependencies, undefined);
  assert.equal(manifest.devDependencies, undefined);
  assert.equal(manifest.optionalDependencies, undefined);

  const commands = manifest.contributes.commands.map((command) => command.command).sort();
  assert.deepEqual(commands, [
    "golt.liftSpec",
    "golt.liftSpecWithOptions",
    "golt.openReviewBundle",
    "golt.optimizeSpec",
    "golt.optimizeSpecWithOptions",
    "golt.reviewTransformation",
    "golt.reviewTransformationWithOptions",
    "golt.saveWitnessFixtures",
  ]);
  for (const command of manifest.contributes.commands) {
    assert.match(command.title, /^[A-Z]/, "command titles rely on their category instead of repeating golt:");
    assert.equal(command.category, "golt");
  }

  for (const menu of ["explorer/context", "editor/context"]) {
    const entries = manifest.contributes.menus[menu];
    assert.ok(entries, `${menu} should expose the one-click commands`);
    assert.deepEqual(
      entries.map((entry) => entry.command),
      ["golt.reviewTransformation", "golt.optimizeSpec", "golt.liftSpec", "golt.saveWitnessFixtures"],
      `${menu} should expose auto-discovery commands only`
    );
    for (const entry of entries) {
      assert.match(entry.when, /resourceExtname == \.json/);
    }
  }

  const extension = source("src/extension.js");
  for (const command of commands) {
    assert.equal(
      extension.includes(`registerCommand("${command}"`),
      true,
      `${command} should be registered by extension.js`
    );
  }
  const configuration = manifest.contributes.configuration.properties["golt.cliDirectory"];
  assert.ok(configuration);
  assert.equal(configuration.type, "string");
  assert.equal(configuration.default, "");
  assert.match(configuration.markdownDescription, /v0\.8\.0/);
  assert.match(configuration.markdownDescription, /goltreview/);
  assert.match(configuration.markdownDescription, /PATH/);
  assert.match(configuration.markdownDescription, /never downloads or bundles/);
});

test("every shipped file exists and passes a JavaScript syntax check", () => {
  const files = [
    "src/cli.js",
    "src/adoption.js",
    "src/bundle.js",
    "src/diagnostics.js",
    "src/diff.js",
    "src/discovery.js",
    "src/workflow.js",
    "src/wrapper.js",
    "src/witness.js",
    "src/webview.js",
    "src/extension.js",
    "media/report.js",
    "media/report.css",
    "README.md",
    ".vscodeignore",
  ];
  for (const file of files) {
    assert.equal(fs.existsSync(path.join(pluginRoot, file)), true, `${file} should exist`);
  }
  for (const file of files.filter((name) => name.endsWith(".js") && !name.startsWith("test/"))) {
    execFileSync(process.execPath, ["--check", path.join(pluginRoot, file)], { stdio: "pipe" });
  }
  const ignore = source(".vscodeignore");
  assert.match(ignore, /^test\/\*\*$/m);
  assert.equal(fs.existsSync(path.join(pluginRoot, "node_modules")), false, "the extension must stay dependency-free");
});

test("candidate adoption stays behind explicit confirmation and the CLI -out contract", () => {
  const extension = source("src/extension.js");
  const adoption = source("src/adoption.js");
  const bundle = source("src/bundle.js");
  const diagnostics = source("src/diagnostics.js");
  const workflow = source("src/workflow.js");
  const webview = source("src/webview.js");
  const reportScript = source("media/report.js");
  const diff = source("src/diff.js");
  const witness = source("src/witness.js");

  // No module writes candidate files itself; goltverify -out is the only writer.
  // Only wrapper.js writes temporary read-only spec and fixture views.
  assert.equal(/writeFile/.test(extension), false);
  assert.equal(/writeFile/.test(adoption), false);
  assert.equal(/writeFile/.test(bundle), false);
  assert.equal(/writeFile/.test(diagnostics), false);
  assert.equal(/writeFile/.test(diff), false);
  assert.equal(/writeFile/.test(workflow), false);
  assert.equal(/writeFile/.test(source("src/discovery.js")), false);
  assert.equal(/writeFile/.test(witness), false, "witness files are written only by golttrace -witness-fixtures-out");
  const wrapper = source("src/wrapper.js");
  assert.match(wrapper, /mkdtempSync/);
  assert.match(wrapper, /writeFileSync/);
  assert.match(wrapper, /rmSync/);
  assert.equal(/fs\./.test(extension), false);
  assert.equal(/fs\./.test(bundle), false);
  // Bundle validation is delegated to the CLI; JavaScript only renders the validated JSON.
  assert.match(bundle, /"-validate-bundle"/);
  assert.match(bundle, /assertSchemaVersion\(bundle, "goltreview"/);
  assert.match(extension, /golt\.openReviewBundle/);
  assert.match(extension, /renderBundleHtml/);
  assert.match(adoption, /run\("goltverify", args/);
  assert.match(adoption, /"-out", targetPath/);
  assert.equal(/JSON\.stringify/.test(extension), false);
  assert.equal(/JSON\.stringify/.test(adoption), false);
  // The preview diff is built from raw JSON tokens, never from a JS round-trip,
  // so number literals and object member order stay exactly as the CLI wrote them.
  assert.equal(/JSON\.stringify/.test(diff), false);
  assert.equal(/JSON\.parse/.test(diff), false);

  // Adoption requires a chosen new target, a modal confirmation and the gate.
  assert.match(extension, /showSaveDialog/);
  assert.match(extension, /showWarningMessage\(/);
  assert.match(extension, /modal:\s*true/);
  assert.match(extension, /evaluateOptimizeGate/);
  assert.match(extension, /evaluateLiftGate/);
  assert.match(extension, /previewCandidate\(/);
  assert.match(extension, /adoptCandidate\(/);
  assert.match(extension, /expectedCandidateText/);
  assert.match(extension, /"confirm-adopt"/);
  assert.match(extension, /"cancel-preview"/);
  assert.match(adoption, /candidate-changed/);
  assert.match(adoption, /overwrite-fixtures/);
  assert.match(webview, /Candidate preview/);
  assert.match(webview, /Exact candidate JSON from goltverify/);
  assert.match(webview, /cancel-preview-button/);
  assert.match(witness, /"-witness-fixtures-out"/);
  assert.match(witness, /golttrace -witness/);
  assert.match(extension, /saveWitnessFixtures\(/);
  assert.match(extension, /suggestWitnessFixturesPath\(/);
  assert.match(extension, /writeWitnessFixtures\(/);

  // Review runs are read-only and every report-shaped command asks for JSON errors.
  assert.equal(/["']-out["']/.test(workflow), false);
  assert.match(workflow, /"-error-format", "json"/);
  assert.match(workflow, /allowExitCodes: \[0, 1\]/);

  // The Webview is local-only and the script only posts messages.
  assert.equal(/https?:\/\//.test(webview), false);
  assert.equal(/https?:\/\//.test(reportScript), false);
  assert.equal(/https?:\/\//.test(diff), false);
  assert.match(reportScript, /acquireVsCodeApi/);
  assert.match(reportScript, /postMessage\(\{ type: "adopt" \}\)/);
  assert.match(reportScript, /postMessage\(\{ type: "confirm-adopt" \}\)/);
  assert.match(reportScript, /postMessage\(\{ type: "cancel-preview" \}\)/);
  assert.match(reportScript, /postMessage\(\{ type: "open-source" \}\)/);
  assert.equal(/innerHTML|eval\(|new Function/.test(reportScript), false);
});

test("plugin sources contain no host-specific absolute paths", () => {
  const files = [
    "src/cli.js",
    "src/adoption.js",
    "src/bundle.js",
    "src/diagnostics.js",
    "src/diff.js",
    "src/discovery.js",
    "src/workflow.js",
    "src/wrapper.js",
    "src/witness.js",
    "src/webview.js",
    "src/extension.js",
    "media/report.js",
    "media/report.css",
    "package.json",
    "README.md",
  ];
  for (const file of files) {
    const content = source(file);
    assert.equal(/[A-Za-z]:\\[^\s"`]+/.test(content), false, `${file} must not mention a local drive path`);
    assert.equal(/(?:^|\s)\/(?:Users|home)\//.test(content), false, `${file} must not mention a local home path`);
  }
});
