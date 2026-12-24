"use strict";

const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const test = require("node:test");

const pluginRoot = path.resolve(__dirname, "..");
const repoRoot = path.resolve(pluginRoot, "..", "..");
function readText(relativePath) {
  return fs.readFileSync(path.join(repoRoot, relativePath), "utf8").replace(/\r\n/g, "\n");
}

const vsixWorkflow = readText(".github/workflows/vsix.yml");
const releaseWorkflow = readText(".github/workflows/release.yml");
const gitignore = readText(".gitignore");

test("extension changes on main run the full extension tests and package a downloadable VSIX", () => {
  assert.match(vsixWorkflow, /^on:\s*$/m);
  assert.match(vsixWorkflow, /^  workflow_call:\s*$/m);
  assert.match(vsixWorkflow, /^  workflow_dispatch:\s*$/m);
  assert.match(vsixWorkflow, /^  push:\s*$/m);
  assert.match(vsixWorkflow, /^    branches:\s*$/m);
  assert.match(vsixWorkflow, /^      - main\s*$/m);
  assert.match(vsixWorkflow, /"plugins\/vscode-golt\/\*\*"/);
  assert.match(vsixWorkflow, /"\.github\/workflows\/vsix\.yml"/);
  assert.match(vsixWorkflow, /pull_request:\n    paths:\n      - "plugins\/vscode-golt\/\*\*"/);
  assert.match(vsixWorkflow, /actions\/setup-go@[0-9a-f]+/);
  assert.match(vsixWorkflow, /go-version-file:\s*go\.mod/);
  assert.match(vsixWorkflow, /actions\/setup-node@[0-9a-f]+/);
  assert.match(vsixWorkflow, /node-version:\s*"22"/);
  assert.match(vsixWorkflow, /working-directory:\s*plugins\/vscode-golt\n\s+run:\s*node --test/);
  assert.match(vsixWorkflow, /set -euo pipefail/);
  const packageStep = vsixWorkflow
    .split(/\n      - name: /)
    .find((step) => step.startsWith("Package the extension"));
  assert.ok(packageStep, "the workflow should package the extension");
  assert.match(packageStep, /working-directory:\s*plugins\/vscode-golt/);
  assert.equal(packageStep.includes("require('./package.json').version"), true);
  assert.match(
    packageStep,
    /npx --yes @vscode\/vsce@[\d.]+\s+package --out "\.\.\/\.\.\/dist\/vscode-golt-\$\{version\}\.vsix"/
  );
  assert.match(packageStep, /mkdir -p \.\.\/\.\.\/dist/);
  assert.match(vsixWorkflow, /if-no-files-found:\s*error/);
  assert.match(vsixWorkflow, /name:\s*build-vsix/);
  assert.equal(/continue-on-error/.test(vsixWorkflow), false, "packaging and smoke steps must not be ignored on failure");
});

test("the packaged VSIX is checked for required runtime files and no test or dependency payload", () => {
  for (const required of [
    "extension/package.json",
    "extension/src/extension.js",
    "extension/src/adoption.js",
    "extension/src/bundle.js",
    "extension/src/diff.js",
    "extension/media/report.js",
    "extension/media/report.css",
    "extension/readme.md",
  ]) {
    assert.equal(vsixWorkflow.includes(`"${required}"`), true, `${required} must be verified in the VSIX`);
  }
  assert.match(vsixWorkflow, /unzip -t "\$vsix"/);
  assert.match(vsixWorkflow, /grep -Eq '\^extension\/\(test\/\|\\\.vscode\/\|node_modules\/\)'/);
  assert.match(vsixWorkflow, /grep -Eq '\\\.vsix\$'/);
});

test("the workflow installs the VSIX into VS Code as a smoke test", () => {
  assert.match(vsixWorkflow, /update\.code\.visualstudio\.com\/latest\/linux-x64\/stable/);
  assert.match(vsixWorkflow, /--install-extension "\$vsix" --force/);
  assert.match(vsixWorkflow, /--list-extensions --show-versions/);
  assert.match(vsixWorkflow, /emmansun\.vscode-golt@\$\{version\}/);
  assert.match(vsixWorkflow, /test -f "\$code_root\/extensions\/emmansun\.vscode-golt-\$\{version\}\/src\/extension\.js"/);
});

test("release builds reuse the same VSIX workflow and publish it with checksums", () => {
  assert.match(releaseWorkflow, /name: Package VS Code extension/);
  assert.equal(releaseWorkflow.includes("uses: ./.github/workflows/vsix.yml"), true);
  assert.match(releaseWorkflow, /needs: \[build, extension\]/);
  assert.match(releaseWorkflow, /sha256sum golt_\*\.tar\.gz golt_\*\.zip vscode-golt-\*\.vsix > SHA256SUMS/);
  assert.match(releaseWorkflow, /gh release (?:upload|create)[^\n]*dist\/\*/);
});

test("workflows never commit the VSIX and the repository ignores packaged extensions", () => {
  assert.equal(/\bgit (?:add|commit|push)\b/.test(vsixWorkflow), false);
  assert.equal(/\bgit (?:add|commit|push)\b/.test(releaseWorkflow), false);
  assert.match(gitignore, /^\*\.vsix$/m);
  assert.match(gitignore, /^node_modules\/$/m);
});
