# Security policy

## Supported versions

golt is on `0.x`. Security fixes are prepared against the latest release tag and ship in a
patch or minor release; older tags do not receive backports. The latest tag is listed on the
[releases page](https://github.com/emmansun/golt/releases).

## Reporting a vulnerability

Report privately through GitHub: open the repository's **Security** tab and choose
**Report a vulnerability** (https://github.com/emmansun/golt/security/advisories/new). Do not
open a public issue, pull request or discussion for an unfixed vulnerability.

A useful report includes:

- the affected version (`goltmap -version` or the module version), command or Go API, and
  platform;
- a minimal spec, mapping table, document or review bundle that triggers the problem;
- the observed effect and the impact you believe it has.

## What is in scope

golt treats specs, mapping tables, documents, fixtures and review bundles as untrusted
input. Reports are in scope when untrusted input, or an untrusted spec used through the
documented limits, can:

- crash the library or a command with a panic, or exhaust time or memory without bound
  (the fuzz target `FuzzSpecAndDocument` covers part of this class);
- corrupt a document against the compatibility contract, for example losing member order or
  number literals where the contract preserves them;
- break the concurrency promise of a compiled chain shared between goroutines that each bring
  their own document;
- make a CLI command read, overwrite or create a file outside what was asked, including
  bypassing the guards on `-out`, `-bundle-out`, `-apply -out`, `-witness-fixtures-out` and
  `-expect-report-hash`;
- make the browser playground send spec or document content off the page, or escape the page
  from the WebAssembly module or an example;
- escape the VS Code extension's Webview, or adopt or overwrite a candidate target that was
  not confirmed (aliases, symlinks and hard links included).

Out of scope: JOLT parity differences and lint, trace or verify results that behave as
documented (use a bug report), missing features, and resource use that only a spec author
themselves can trigger against their own service.

## What happens next

Reports are read as soon as the maintainer sees them. A confirmed issue is fixed on `main`,
covered by a regression test and released in the next suitable tag; you are credited in the
advisory and release notes unless you prefer otherwise. Please allow time for a release
before disclosing the issue publicly.
