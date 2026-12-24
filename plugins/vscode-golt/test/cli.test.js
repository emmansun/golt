"use strict";

const assert = require("node:assert/strict");
const { EventEmitter } = require("node:events");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const test = require("node:test");

const {
  CliError,
  COMMANDS,
  MIN_CLI_VERSION,
  assertSchemaVersion,
  checkCommand,
  cliErrorFromResult,
  compareVersions,
  findExecutable,
  parseErrorDetail,
  parseVersion,
  runCommand,
  runJsonReport,
} = require("../src/cli");

function tempDirectory(t) {
  const directory = fs.mkdtempSync(path.join(os.tmpdir(), "golt-cli-test-"));
  t.after(() => fs.rmSync(directory, { recursive: true, force: true }));
  return directory;
}

function fakeResult(overrides = {}) {
  return {
    command: "goltverify",
    binary: "/fake/goltverify",
    args: [],
    exitCode: 0,
    signal: null,
    stdout: "",
    stderr: "",
    ...overrides,
  };
}

function fakeChild({ stdout = "", stderr = "", exitCode = 0, signal = null, hang = false, error = null } = {}) {
  const child = new EventEmitter();
  child.stdout = new EventEmitter();
  child.stderr = new EventEmitter();
  child.kill = () => {
    child.killed = true;
  };
  setImmediate(() => {
    if (error) {
      child.emit("error", error);
      return;
    }
    if (hang) {
      return;
    }
    if (stdout) {
      child.stdout.emit("data", Buffer.from(stdout));
    }
    if (stderr) {
      child.stderr.emit("data", Buffer.from(stderr));
    }
    child.emit("close", exitCode, signal);
  });
  return child;
}

test("parseVersion and compareVersions order semantic versions", () => {
  assert.deepEqual(parseVersion("goltverify 0.8.0\n"), {
    major: 0,
    minor: 8,
    patch: 0,
    text: "0.8.0",
  });
  assert.equal(parseVersion("goltverify dev\n"), null);
  assert.equal(parseVersion(""), null);
  assert.equal(compareVersions("0.8.0", "0.8.0"), 0);
  assert.equal(compareVersions("0.7.9", "0.8.0"), -1);
  assert.equal(compareVersions("0.10.0", "0.8.0"), 1);
  assert.throws(
    () => compareVersions("dev", "0.8.0"),
    (err) => err instanceof CliError && err.code === "invalid-version"
  );
});

test("findExecutable resolves cliDirectory and PATH and fails closed when missing", (t) => {
  const directory = tempDirectory(t);
  const emptyDirectory = tempDirectory(t);
  fs.writeFileSync(path.join(directory, "goltlint"), "");
  fs.writeFileSync(path.join(directory, "goltreview"), "");
  fs.writeFileSync(path.join(directory, "goltmap.exe"), "");

  assert.equal(MIN_CLI_VERSION, "0.8.0");
  assert.equal(COMMANDS.includes("goltreview"), true);
  assert.equal(
    findExecutable("goltlint", { cliDirectory: directory, platform: "linux" }),
    path.join(directory, "goltlint")
  );
  assert.equal(
    findExecutable("goltreview", { cliDirectory: directory, platform: "linux" }),
    path.join(directory, "goltreview")
  );
  assert.equal(
    findExecutable("goltmap", { platform: "win32", pathEnv: directory }),
    path.join(directory, "goltmap.exe")
  );
  assert.equal(
    findExecutable("goltreview", { platform: "linux", pathEnv: directory }),
    path.join(directory, "goltreview")
  );
  assert.throws(
    () => findExecutable("goltverify", { cliDirectory: directory, platform: "linux" }),
    (err) => err instanceof CliError && err.code === "cli-not-found" && /v0\.8\.0/.test(err.message)
  );
  assert.throws(
    () => findExecutable("goltlint", { platform: "linux", pathEnv: emptyDirectory }),
    (err) => err instanceof CliError && err.code === "cli-not-found" && /PATH/.test(err.message)
  );
  assert.throws(
    () => findExecutable("nope", { platform: "linux" }),
    (err) => err instanceof CliError && err.code === "unknown-command"
  );
});

test("parseErrorDetail reads structured CLI errors and falls back to text", () => {
  const structured = parseErrorDetail({
    command: "goltverify",
    exitCode: 1,
    stderr: JSON.stringify({ error: { code: "invalid-spec", message: "bad rule", rule: 2 } }),
  });
  assert.equal(structured.code, "invalid-spec");
  assert.equal(structured.message, "bad rule");
  assert.equal(structured.detail.rule, 2);

  const usage = parseErrorDetail({ command: "goltlint", exitCode: 2, stderr: "flag provided but not defined" });
  assert.equal(usage.code, "usage");
  assert.match(usage.message, /flag provided/);

  const failed = cliErrorFromResult(fakeResult({ command: "goltlint", exitCode: 1, stderr: "" }), "goltlint");
  assert.equal(failed.code, "cli-failed");
  assert.match(failed.message, /goltlint exited with status 1/);
});

test("runCommand captures output and rejects timeouts, oversize output and spawn failures", async () => {
  const captured = [];
  const result = await runCommand("goltverify", ["-version"], {
    binary: "/fake/goltverify",
    spawnImpl: (binary, args, options) => {
      captured.push({ binary, args, options });
      return fakeChild({ stdout: "goltverify 0.8.0\n", exitCode: 0 });
    },
  });
  assert.equal(captured[0].binary, "/fake/goltverify");
  assert.deepEqual(captured[0].args, ["-version"]);
  assert.equal(captured[0].options.shell, false);
  assert.equal(result.exitCode, 0);
  assert.equal(result.stdout, "goltverify 0.8.0\n");

  await assert.rejects(
    () =>
      runCommand("goltverify", [], {
        binary: "/fake/goltverify",
        timeoutMs: 15,
        spawnImpl: () => fakeChild({ hang: true }),
      }),
    (err) => err instanceof CliError && err.code === "cli-timeout"
  );

  await assert.rejects(
    () =>
      runCommand("goltverify", [], {
        binary: "/fake/goltverify",
        maxBufferBytes: 4,
        spawnImpl: () => fakeChild({ stdout: "0123456789" }),
      }),
    (err) => err instanceof CliError && err.code === "cli-output-too-large"
  );

  await assert.rejects(
    () =>
      runCommand("goltverify", [], {
        binary: "/fake/goltverify",
        spawnImpl: () => fakeChild({ error: new Error("boom") }),
      }),
    (err) => err instanceof CliError && err.code === "cli-spawn-failed"
  );

  await assert.rejects(
    () =>
      runCommand("goltverify", [], {
        binary: "/fake/goltverify",
        spawnImpl: () => {
          throw new Error("cannot spawn");
        },
      }),
    (err) => err instanceof CliError && err.code === "cli-spawn-failed"
  );
});

test("runJsonReport enforces exit codes, JSON shape and schemaVersion", async () => {
  const report = { schemaVersion: 1, gate: "verified", fixtures: 2, results: [] };
  const run = async (command, args) => fakeResult({ command, args, stdout: JSON.stringify(report) });

  const success = await runJsonReport("goltverify", ["-before", "a", "-after", "b"], {
    run,
    expectedSchemaVersion: 1,
    label: "goltverify",
  });
  assert.deepEqual(success.report, report);

  await assert.rejects(
    () =>
      runJsonReport("goltverify", [], {
        run: async () => fakeResult({ stdout: JSON.stringify({ schemaVersion: 2 }) }),
        expectedSchemaVersion: 1,
      }),
    (err) => err instanceof CliError && err.code === "unsupported-report-schema"
  );

  await assert.rejects(
    () =>
      runJsonReport("goltlint", [], {
        run: async () => fakeResult({ command: "goltlint", exitCode: 1, stdout: "not json", stderr: "decode failed" }),
        allowExitCodes: [0, 1],
      }),
    (err) => err instanceof CliError && err.code === "cli-failed"
  );

  await assert.rejects(
    () => runJsonReport("goltverify", [], { run: async () => fakeResult({ stdout: "not json" }) }),
    (err) => err instanceof CliError && err.code === "invalid-report"
  );

  const lintReport = await runJsonReport("goltlint", ["-spec", "spec.json"], {
    run: async () => fakeResult({ command: "goltlint", exitCode: 1, stdout: JSON.stringify({ schemaVersion: 1, findings: [] }) }),
    allowExitCodes: [0, 1],
    expectedSchemaVersion: 1,
  });
  assert.equal(lintReport.report.schemaVersion, 1);

  await assert.rejects(
    () =>
      runJsonReport("golttrace", [], {
        run: async () =>
          fakeResult({
            command: "golttrace",
            exitCode: 1,
            stderr: JSON.stringify({ error: { code: "decode-error", message: "bad document" } }),
          }),
      }),
    (err) => err instanceof CliError && err.code === "decode-error"
  );
});

test("checkCommand requires a semantic version at least v0.8.0", async () => {
  const answering = (line) => async (command, args) => fakeResult({ command, args, stdout: line });

  const ok = await checkCommand("goltverify", {
    binary: "/fake/goltverify",
    run: answering("goltverify 0.8.0\n"),
  });
  assert.equal(ok.version, "0.8.0");
  assert.equal(ok.binary, "/fake/goltverify");

  const okReview = await checkCommand("goltreview", {
    binary: "/fake/goltreview",
    run: answering("goltreview 0.8.0\n"),
  });
  assert.equal(okReview.version, "0.8.0");

  await assert.rejects(
    () => checkCommand("goltverify", { binary: "/fake/goltverify", run: answering("goltverify dev\n") }),
    (err) => err instanceof CliError && err.code === "cli-version-unknown"
  );
  await assert.rejects(
    () => checkCommand("goltverify", { binary: "/fake/goltverify", run: answering("goltverify 0.7.1\n") }),
    (err) =>
      err instanceof CliError &&
      err.code === "cli-version-too-old" &&
      err.version === "0.7.1" &&
      /required golt v0\.8\.0/.test(err.message)
  );
  await assert.rejects(
    () => checkCommand("golttrace", { binary: "/fake/golttrace", run: answering("golttrace 0.7.1\n") }),
    (err) => err instanceof CliError && err.code === "cli-version-too-old"
  );
  await assert.rejects(
    () => checkCommand("goltverify", { binary: "/fake/goltverify", run: answering("goltverify 0.6.9\n") }),
    (err) => err instanceof CliError && err.code === "cli-version-too-old"
  );
  await assert.rejects(
    () =>
      checkCommand("goltverify", {
        binary: "/fake/goltverify",
        run: async (command, args) => fakeResult({ command, args, exitCode: 2, stderr: "bad flag" }),
      }),
    (err) => err instanceof CliError && err.code === "cli-version-failed"
  );
});

test("assertSchemaVersion rejects non-objects and wrong versions", () => {
  assert.deepEqual(assertSchemaVersion({ schemaVersion: 1 }, "goltverify"), { schemaVersion: 1 });
  assert.throws(
    () => assertSchemaVersion([], "goltverify"),
    (err) => err instanceof CliError && err.code === "invalid-report"
  );
  assert.throws(
    () => assertSchemaVersion({ schemaVersion: 3 }, "goltverify"),
    (err) => err instanceof CliError && err.code === "unsupported-report-schema" && err.actual === 3
  );
});
