"use strict";

const childProcess = require("node:child_process");
const fs = require("node:fs");
const path = require("node:path");

const MIN_CLI_VERSION = "0.8.0";
const REPORT_SCHEMA_VERSION = 1;
const COMMANDS = Object.freeze(["goltmap", "goltlint", "golttrace", "goltverify", "goltreview"]);
const DEFAULT_TIMEOUT_MS = 60000;
const DEFAULT_MAX_BUFFER_BYTES = 32 * 1024 * 1024;

class CliError extends Error {
  constructor(code, message, details = {}) {
    super(message);
    this.name = "CliError";
    this.code = code;
    Object.assign(this, details);
  }
}

function parseVersion(text) {
  const match = String(text || "").match(/(\d+)\.(\d+)\.(\d+)/);
  if (!match) {
    return null;
  }
  return {
    major: Number(match[1]),
    minor: Number(match[2]),
    patch: Number(match[3]),
    text: match[0],
  };
}

function compareVersions(left, right) {
  const a = typeof left === "string" ? parseVersion(left) : left;
  const b = typeof right === "string" ? parseVersion(right) : right;
  if (!a || !b) {
    throw new CliError("invalid-version", `Cannot compare versions ${JSON.stringify(left)} and ${JSON.stringify(right)}.`);
  }
  for (const field of ["major", "minor", "patch"]) {
    if (a[field] !== b[field]) {
      return a[field] < b[field] ? -1 : 1;
    }
  }
  return 0;
}

function isFile(fsImpl, candidate) {
  try {
    return fsImpl.statSync(candidate).isFile();
  } catch {
    return false;
  }
}

function findExecutable(command, options = {}) {
  if (!COMMANDS.includes(command)) {
    throw new CliError("unknown-command", `Unsupported golt command: ${command}.`, { command });
  }
  const fsImpl = options.fs || fs;
  const platform = options.platform || process.platform;
  const cwd = options.cwd || process.cwd();
  const names = platform === "win32" ? [`${command}.exe`, command] : [command];
  const cliDirectory = options.cliDirectory;
  if (cliDirectory) {
    const directory = path.resolve(cwd, cliDirectory);
    for (const name of names) {
      const candidate = path.join(directory, name);
      if (isFile(fsImpl, candidate)) {
        return candidate;
      }
    }
    throw new CliError(
      "cli-not-found",
      `Could not find ${command} in golt.cliDirectory (${directory}). Install golt v${MIN_CLI_VERSION} or later and point the setting at the directory that contains the CLI binaries.`,
      { command, cliDirectory: directory }
    );
  }
  const env = options.env || process.env;
  const pathValue = options.pathEnv !== undefined ? options.pathEnv : (env.PATH || env.Path || "");
  for (const directory of String(pathValue).split(path.delimiter)) {
    if (!directory) {
      continue;
    }
    for (const name of names) {
      const candidate = path.resolve(directory, name);
      if (isFile(fsImpl, candidate)) {
        return candidate;
      }
    }
  }
  throw new CliError(
    "cli-not-found",
    `Could not find ${command} on PATH. Install golt v${MIN_CLI_VERSION} or later, or set golt.cliDirectory to the directory that contains the CLI binaries.`,
    { command }
  );
}

function runCommand(command, args, options = {}) {
  let binary;
  try {
    binary = options.binary || findExecutable(command, options);
  } catch (err) {
    return Promise.reject(err);
  }
  const spawnImpl = options.spawnImpl || childProcess.spawn;
  const timeoutMs = options.timeoutMs === undefined ? DEFAULT_TIMEOUT_MS : options.timeoutMs;
  const maxBufferBytes = options.maxBufferBytes === undefined ? DEFAULT_MAX_BUFFER_BYTES : options.maxBufferBytes;
  const cwd = options.cwd || process.cwd();
  const env = options.env || process.env;

  return new Promise((resolve, reject) => {
    let settled = false;
    let timer = null;
    let child;
    try {
      child = spawnImpl(binary, args, {
        cwd,
        env,
        shell: false,
        windowsHide: true,
        stdio: ["ignore", "pipe", "pipe"],
      });
    } catch (err) {
      reject(new CliError("cli-spawn-failed", `Could not start ${command}: ${err.message}`, { command, binary, cause: err }));
      return;
    }

    const stdout = [];
    const stderr = [];
    let bytes = 0;

    const finish = (callback, value) => {
      if (settled) {
        return;
      }
      settled = true;
      if (timer !== null) {
        clearTimeout(timer);
      }
      callback(value);
    };

    const fail = (err) => {
      try {
        child.kill();
      } catch {
        // The process may already be gone.
      }
      finish(reject, err);
    };

    const collect = (target) => (chunk) => {
      const buffer = Buffer.isBuffer(chunk) ? chunk : Buffer.from(String(chunk));
      bytes += buffer.length;
      if (bytes > maxBufferBytes) {
        fail(new CliError("cli-output-too-large", `${command} wrote more than ${maxBufferBytes} bytes.`, { command, binary }));
        return;
      }
      target.push(buffer);
    };

    if (child.stdout) {
      child.stdout.on("data", collect(stdout));
    }
    if (child.stderr) {
      child.stderr.on("data", collect(stderr));
    }
    child.on("error", (err) => {
      finish(reject, new CliError("cli-spawn-failed", `Could not start ${command}: ${err.message}`, { command, binary, cause: err }));
    });
    child.on("close", (exitCode, signal) => {
      finish(resolve, {
        command,
        binary,
        args: [...args],
        exitCode,
        signal,
        stdout: Buffer.concat(stdout).toString("utf8"),
        stderr: Buffer.concat(stderr).toString("utf8"),
      });
    });

    if (timeoutMs > 0) {
      timer = setTimeout(() => {
        fail(new CliError("cli-timeout", `${command} did not finish within ${timeoutMs} ms.`, { command, binary, args: [...args], timeoutMs }));
      }, timeoutMs);
    }
  });
}

function parseErrorDetail(result) {
  const stderr = String((result && result.stderr) || "").trim();
  if (stderr.startsWith("{")) {
    try {
      const parsed = JSON.parse(stderr);
      const detail = parsed && parsed.error && typeof parsed.error === "object" ? parsed.error : parsed;
      if (detail && typeof detail.code === "string") {
        return {
          code: detail.code,
          message: typeof detail.message === "string" ? detail.message : detail.code,
          detail,
        };
      }
    } catch {
      // Fall through to the text form.
    }
  }
  const code = result && result.exitCode === 2 ? "usage" : "cli-failed";
  const message = stderr || (result ? `${result.command} exited with status ${result.exitCode}` : "golt command failed");
  return { code, message, detail: null };
}

function cliErrorFromResult(result, label) {
  const failure = parseErrorDetail(result);
  const prefix = label && label !== result.command ? `${label}: ` : "";
  return new CliError(failure.code, `${prefix}${failure.message}`, {
    command: result.command,
    args: result.args,
    exitCode: result.exitCode,
    stderr: result.stderr,
    detail: failure.detail,
  });
}

function assertSchemaVersion(report, label, expected = REPORT_SCHEMA_VERSION) {
  if (!report || typeof report !== "object" || Array.isArray(report)) {
    throw new CliError("invalid-report", `${label} did not write a JSON object report.`);
  }
  if (report.schemaVersion !== expected) {
    throw new CliError(
      "unsupported-report-schema",
      `${label} wrote schemaVersion ${JSON.stringify(report.schemaVersion)}; expected ${expected}. Upgrade the extension or the golt CLI.`,
      { label, expected, actual: report.schemaVersion }
    );
  }
  return report;
}

async function runJsonReport(command, args, options = {}) {
  const run = options.run || runCommand;
  const result = await run(command, args, options);
  const allowed = options.allowExitCodes || [0];
  if (!allowed.includes(result.exitCode)) {
    throw cliErrorFromResult(result, options.label);
  }
  let report;
  try {
    report = JSON.parse(result.stdout);
  } catch (err) {
    if (result.exitCode !== 0) {
      throw cliErrorFromResult(result, options.label);
    }
    throw new CliError("invalid-report", `${options.label || command} wrote invalid JSON: ${err.message}`, {
      command,
      exitCode: result.exitCode,
      stdout: result.stdout,
      stderr: result.stderr,
    });
  }
  if (options.expectedSchemaVersion !== undefined) {
    assertSchemaVersion(report, options.label || command, options.expectedSchemaVersion);
  }
  return { report, raw: result.stdout.trim(), result };
}

async function checkCommand(command, options = {}) {
  const binary = options.binary || findExecutable(command, options);
  const run = options.run || runCommand;
  const result = await run(command, ["-version"], {
    ...options,
    binary,
    timeoutMs: options.versionTimeoutMs === undefined ? 10000 : options.versionTimeoutMs,
  });
  if (result.exitCode !== 0) {
    const failure = parseErrorDetail(result);
    throw new CliError("cli-version-failed", `${command} -version exited with status ${result.exitCode}: ${failure.message}`, {
      command,
      binary,
      exitCode: result.exitCode,
      stderr: result.stderr,
    });
  }
  const raw = `${result.stdout || ""}\n${result.stderr || ""}`.trim();
  const parsed = parseVersion(raw);
  if (!parsed) {
    throw new CliError(
      "cli-version-unknown",
      `${command} did not report a semantic version (got "${raw || "nothing"}"). Install golt v${MIN_CLI_VERSION} or later.`,
      { command, binary, raw }
    );
  }
  if (compareVersions(parsed.text, MIN_CLI_VERSION) < 0) {
    throw new CliError(
      "cli-version-too-old",
      `${command} ${parsed.text} is older than the required golt v${MIN_CLI_VERSION}.`,
      { command, binary, version: parsed.text }
    );
  }
  return { command, binary, version: parsed.text, raw };
}

module.exports = {
  CliError,
  COMMANDS,
  DEFAULT_TIMEOUT_MS,
  MIN_CLI_VERSION,
  REPORT_SCHEMA_VERSION,
  assertSchemaVersion,
  checkCommand,
  cliErrorFromResult,
  compareVersions,
  findExecutable,
  parseErrorDetail,
  parseVersion,
  runCommand,
  runJsonReport,
};
