"use strict";

const { evaluateLiftGate, evaluateOptimizeGate } = require("./adoption");
const { traceCoverage } = require("./workflow");

const CAVEAT =
  "A verified gate means the two programs produced the same output on the supplied fixtures. " +
  "That is sample evidence on those inputs, not a proof that they are equivalent on every input.";

function escapeHtml(value) {
  return String(value === undefined || value === null ? "" : value)
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#39;");
}

// Attribute values are double-quoted, so single quotes (used by the CSP
// keywords such as 'none' and 'nonce-...') can stay literal.
function escapeAttribute(value) {
  return String(value === undefined || value === null ? "" : value)
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
}

function badge(text, tone = "neutral") {
  return `<span class="badge badge-${escapeHtml(tone)}">${escapeHtml(text)}</span>`;
}

function gateTone(gate) {
  if (gate === "verified") {
    return "ok";
  }
  if (gate === "mismatch" || gate === "rejected") {
    return "bad";
  }
  return "warn";
}

function statusTone(status) {
  if (status === "equal" || status === "verified" || status === "lifted" || status === "applied") {
    return "ok";
  }
  if (status === "different" || status === "mismatch" || status === "rejected" || status === "error") {
    return "bad";
  }
  return "warn";
}

function renderItems(items, renderItem, emptyText) {
  if (!Array.isArray(items) || items.length === 0) {
    return `<p class="muted">${escapeHtml(emptyText)}</p>`;
  }
  return `<ul class="plain-list">${items.map((item, index) => `<li>${renderItem(item, index)}</li>`).join("")}</ul>`;
}

function renderErrorBox(error) {
  const detail = error && error.detail ? `<details><summary>Error details</summary><pre>${escapeHtml(JSON.stringify(error.detail, null, 2))}</pre></details>` : "";
  return `<div class="error-box"><p>${badge((error && error.code) || "error", "bad")} ${escapeHtml((error && error.message) || "Unknown error")}</p>${detail}</div>`;
}

function renderLint(section) {
  if (!section) {
    return `<p class="muted">Not run.</p>`;
  }
  if (!section.ok) {
    return renderErrorBox(section.error);
  }
  const report = section.report || {};
  const findings = Array.isArray(report.findings) ? report.findings : [];
  const duplicates = Array.isArray(report.duplicates) ? report.duplicates : [];
  const largest = Array.isArray(report.largest) ? report.largest : [];
  const errors = findings.filter((finding) => finding.severity === "error").length;
  const warnings = findings.filter((finding) => finding.severity !== "error").length;
  const unintentional = duplicates.filter((duplicate) => !duplicate.intentional).length;
  const clean = errors === 0 && unintentional === 0;

  const findingsHtml = renderItems(
    findings,
    (finding) => {
      const suggestions = Array.isArray(finding.suggestions) && finding.suggestions.length > 0
        ? `<ul class="plain-list suggestions">${finding.suggestions
            .map((suggestion) => `<li>${badge(suggestion.kind || "suggestion", "neutral")} ${escapeHtml(suggestion.message || "")}</li>`)
            .join("")}</ul>`
        : "";
      const related = Array.isArray(finding.related) && finding.related.length > 0
        ? `<p class="muted">Related: ${escapeHtml(finding.related.map((item) => (item.source ? `${item.source}:${item.path}` : item.path)).join(", "))}</p>`
        : "";
      const location = finding.path ? ` <code>${escapeHtml(finding.path)}</code>` : "";
      return `<div class="finding">${badge(finding.severity || "info", finding.severity === "error" ? "bad" : "warn")} <code>${escapeHtml(finding.code || "")}</code>${location}<p>${escapeHtml(finding.message || "")}</p>${suggestions}${related}</div>`;
    },
    "No lint findings."
  );

  const duplicatesHtml = renderItems(
    duplicates,
    (duplicate) => {
      const intentional = duplicate.intentional ? ` ${badge("intentional", "neutral")}` : "";
      const paths = Array.isArray(duplicate.paths)
        ? duplicate.paths.map((item) => (item.source ? `${item.source}:${item.path}` : item.path)).join(", ")
        : "";
      return `<div>${badge(duplicate.kind || "duplicate", duplicate.intentional ? "neutral" : "warn")} ${escapeHtml(duplicate.size)} bytes${intentional}<p class="muted">${escapeHtml(paths)}</p></div>`;
    },
    "No duplicate subtree groups."
  );

  const largestHtml = largest.length > 0
    ? `<details><summary>Largest subtrees (${largest.length})</summary><ul class="plain-list">${largest
        .map((entry) => `<li><code>${escapeHtml(entry.source ? `${entry.source}:${entry.path}` : entry.path)}</code> — ${escapeHtml(entry.bytes)} bytes</li>`)
        .join("")}</ul></details>`
    : "";

  return `<p>${badge(clean ? "clean" : "findings", clean ? "ok" : "bad")} ${errors} error(s), ${warnings} warning(s), ${duplicates.length} duplicate group(s), ${unintentional} non-intentional.</p>
    <h3>Findings</h3>${findingsHtml}
    <h3>Duplicates</h3>${duplicatesHtml}
    ${largestHtml}`;
}

function renderTrace(section) {
  if (!section) {
    return `<p class="muted">Not run: no input document was selected for golttrace.</p>`;
  }
  if (!section.ok) {
    return renderErrorBox(section.error);
  }
  const report = section.report || {};
  const coverage = section.coverage || traceCoverage(report);
  const steps = Array.isArray(report.steps) ? report.steps : [];

  let unmatchedHtml;
  if (coverage.unmatchedInput === null || coverage.unmatchedInput === undefined) {
    unmatchedHtml = `<p class="muted">Unmatched input was not measured for this trace: the first step does not report rules.</p>`;
  } else if (coverage.unmatchedInput.length === 0) {
    unmatchedHtml = `<p>${badge("covered", "ok")} Every input leaf was claimed by the first step.</p>`;
  } else {
    unmatchedHtml = `<p>${badge("gap", "warn")} ${coverage.unmatchedInput.length} input leaf path(s) were not claimed by the first step:</p>
      <ul class="plain-list">${coverage.unmatchedInput.map((item) => `<li><code>${escapeHtml(item)}</code></li>`).join("")}</ul>`;
  }

  const unusedHtml = coverage.unusedRules.length === 0
    ? `<p>${badge("covered", "ok")} No unused business rules were reported for this run.</p>`
    : `<p>${badge("gap", "warn")} ${coverage.unusedRules.length} rule(s) matched nothing in this run:</p>
      <ul class="plain-list">${coverage.unusedRules
        .map((rule) => `<li>${badge("unused", "warn")} step ${escapeHtml(rule.step)} ${escapeHtml(rule.operation)} <code>${escapeHtml(rule.rule)}</code></li>`)
        .join("")}</ul>`;

  const unresolvedHtml = coverage.unresolvedRules.length === 0
    ? `<p>${badge("covered", "ok")} No unresolved writes were reported for this run.</p>`
    : `<p>${badge("defect", "bad")} ${coverage.unresolvedRules.length} rule(s) attempted a write that could not be placed:</p>
      <ul class="plain-list">${coverage.unresolvedRules
        .map((rule) => `<li>${badge("unresolved", "bad")} step ${escapeHtml(rule.step)} ${escapeHtml(rule.operation)} <code>${escapeHtml(rule.rule)}</code> — ${escapeHtml(rule.unresolved)}</li>`)
        .join("")}</ul>`;

  const tablesHtml = coverage.tables.length === 0
    ? `<p class="muted">No lookup table coverage was reported.</p>`
    : coverage.tables
        .map((table) => {
          const uncovered = Array.isArray(table.uncoveredEntries) ? table.uncoveredEntries : [];
          const entries = uncovered.length === 0
            ? `<p>${badge("covered", "ok")} Every lookup entry was exercised.</p>`
            : `<p>${badge("gap", "warn")} Uncovered entries: ${uncovered.map((entry) => `<code>${escapeHtml(entry)}</code>`).join(", ")}</p>`;
          return `<div class="table-coverage"><div>${badge("lookup", "neutral")} <strong>${escapeHtml(table.name)}</strong>${table.mode ? ` ${badge(table.mode, "neutral")}` : ""} — ${escapeHtml(table.usedEntries)}/${escapeHtml(table.totalEntries)} entries used</div>${entries}</div>`;
        })
        .join("");

  const stepsHtml = steps.length === 0
    ? ""
    : `<details><summary>Steps (${steps.length})</summary><ol class="step-list">${steps
        .map((step) => `<li>step ${escapeHtml(step.index)} ${escapeHtml(step.operation)} — ${escapeHtml(Array.isArray(step.changes) ? step.changes.length : 0)} change(s)</li>`)
        .join("")}</ol></details>`;

  return `<p>${badge("traced", "ok")} ${steps.length} step(s) traced on one input document.</p>
    <p class="caveat">Coverage describes this one traced run only. Unlisted paths and rules are not proven reachable or unreachable.</p>
    <h3>Coverage</h3>
    ${unmatchedHtml}
    ${unusedHtml}
    ${unresolvedHtml}
    <h3>Lookup tables</h3>
    ${tablesHtml}
    ${stepsHtml}`;
}

function renderVerification(comparison) {
  if (!comparison || typeof comparison !== "object") {
    return `<p class="muted">No verification comparison was reported.</p>`;
  }
  const gate = comparison.gate || "unreported";
  const fixtures = Number.isInteger(comparison.fixtures) ? comparison.fixtures : 0;
  const results = Array.isArray(comparison.results) ? comparison.results : [];
  const resultsHtml = renderItems(
    results,
    (result) => {
      const differencesHtml = Array.isArray(result.differences) && result.differences.length > 0
        ? `<ul class="plain-list">${result.differences
            .map((difference) => {
              const before = difference.before !== undefined && difference.before !== "" ? ` before <code>${escapeHtml(difference.before)}</code>` : "";
              const after = difference.after !== undefined && difference.after !== "" ? ` after <code>${escapeHtml(difference.after)}</code>` : "";
              return `<li><code>${escapeHtml(difference.path)}</code> ${badge(difference.kind || "different", "bad")}${before}${after}</li>`;
            })
            .join("")}</ul>`
        : "";
      const failures = Array.isArray(result.errors) && result.errors.length > 0
        ? result.errors
        : result.error
          ? [result.error]
          : [];
      const failuresHtml = failures.length === 0
        ? ""
        : `<ul class="plain-list">${failures
            .map((failure) => `<li>${badge("error", "bad")} (${escapeHtml(failure.side)} ${escapeHtml(failure.phase)}) ${escapeHtml(failure.message)}</li>`)
            .join("")}</ul>`;
      return `<div class="fixture-result"><div>${badge(result.status || "unknown", statusTone(result.status))} <strong>${escapeHtml(result.name)}</strong></div>${differencesHtml}${failuresHtml}</div>`;
    },
    "No fixtures were compared."
  );
  const hashDetails = `<details><summary>Input hashes</summary><ul class="plain-list">
      <li>before: <code>${escapeHtml(comparison.beforeHash || "")}</code></li>
      <li>after: <code>${escapeHtml(comparison.afterHash || "")}</code></li>
      <li>fixtures: <code>${escapeHtml(comparison.fixturesHash || "")}</code></li>
    </ul></details>`;
  return `<div class="verification">
    <p>Fixture gate ${badge(gate, gateTone(gate))} ${badge(`${fixtures} fixture(s)`, "neutral")}</p>
    <p class="caveat">${escapeHtml(CAVEAT)}</p>
    <h3>Fixture results</h3>
    ${resultsHtml}
    ${hashDetails}
  </div>`;
}

function renderOptimizeProposal(report) {
  const proposal = report.proposal || {};
  const before = proposal.before || {};
  const after = proposal.after || {};
  const passes = Array.isArray(proposal.passes) ? proposal.passes : [];
  const hasCandidate = proposal.candidate !== undefined && proposal.candidate !== null;
  const passesHtml = renderItems(
    passes,
    (pass) => {
      const details = [];
      if (pass.rewrite) {
        details.push(escapeHtml(pass.rewrite));
      }
      if (pass.reason) {
        details.push(`<span class="muted">${escapeHtml(pass.reason)}</span>`);
      }
      const conditions = Array.isArray(pass.conditions) && pass.conditions.length > 0
        ? `<ul class="plain-list">${pass.conditions.map((condition) => `<li class="muted">${escapeHtml(condition)}</li>`).join("")}</ul>`
        : "";
      return `<div>${badge(pass.status || "unknown", statusTone(pass.status))} <code>${escapeHtml(pass.name || "")}</code> v${escapeHtml(pass.version)} <code>${escapeHtml(pass.location || "")}</code>${details.length > 0 ? `<p>${details.join(" ")}</p>` : ""}${conditions}</div>`;
    },
    "No pass results were reported."
  );
  return `<div class="proposal">
    <p>${hasCandidate ? badge("candidate proposed", "ok") : badge("no candidate", "warn")}</p>
    <p>Steps: ${escapeHtml(before.steps)} → ${escapeHtml(after.steps)} &nbsp; Compact bytes: ${escapeHtml(before.compactBytes)} → ${escapeHtml(after.compactBytes)}${before.sourceBytes ? ` &nbsp; Source bytes: ${escapeHtml(before.sourceBytes)}` : ""}</p>
    <h3>Passes</h3>
    ${passesHtml}
    <h3>Verification</h3>
    ${renderVerification(report.verification)}
  </div>`;
}

function renderLiftProposal(report) {
  const proposal = report.proposal || {};
  const steps = Array.isArray(proposal.steps) ? proposal.steps : [];
  const rejections = Array.isArray(proposal.rejections) ? proposal.rejections : [];
  const metadata = proposal.metadata || {};
  const hasCandidate = proposal.candidate !== undefined && proposal.candidate !== null;
  const stepsHtml = renderItems(
    steps,
    (step) => {
      const rejected = Array.isArray(step.rejections) && step.rejections.length > 0
        ? `<ul class="plain-list">${step.rejections
            .map((rejection) => `<li>${badge(rejection.code || "rejected", "bad")} <code>${escapeHtml(rejection.path || "")}</code> ${escapeHtml(rejection.reason || "")}</li>`)
            .join("")}</ul>`
        : "";
      return `<div><span>step ${escapeHtml(step.step)}</span> ${badge(step.status || "unknown", statusTone(step.status))} <strong>${escapeHtml(step.operation || "")}</strong> — mapped ${escapeHtml(step.mappedRules)} of ${escapeHtml(step.rules)} rule(s)${rejected}</div>`;
    },
    "No steps were reported."
  );
  const rejectionsHtml = rejections.length === 0
    ? ""
    : `<h3>Rejections</h3><ul class="plain-list">${rejections
        .map((rejection) => `<li>${badge(rejection.code || "rejected", "bad")} step ${escapeHtml(rejection.step)} ${escapeHtml(rejection.operation)} <code>${escapeHtml(rejection.path || "")}</code> — ${escapeHtml(rejection.reason || "")}</li>`)
        .join("")}</ul>`;
  const blockHtml = proposal.adoptionBlock
    ? `<div class="error-box"><p>${badge("adoptionBlock", "bad")} <code>${escapeHtml(proposal.adoptionBlock.code || "")}</code> ${escapeHtml(proposal.adoptionBlock.reason || "")}</p></div>`
    : "";
  const recoverable = Array.isArray(metadata.recoverable) ? metadata.recoverable : [];
  const unrecoverable = Array.isArray(metadata.unrecoverable) ? metadata.unrecoverable : [];
  const metadataHtml = `<details><summary>Metadata</summary>
      <h4>Recoverable</h4>${renderItems(recoverable, (item) => escapeHtml(item), "None reported.")}
      <h4>Unrecoverable</h4>${renderItems(unrecoverable, (item) => escapeHtml(item), "None reported.")}
    </details>`;
  return `<div class="proposal">
    <p>${proposal.liftable === true ? badge("liftable", "ok") : badge("not liftable", "warn")} ${hasCandidate ? badge("candidate table proposed", "ok") : badge("no candidate", "warn")}</p>
    ${blockHtml}
    <h3>Steps</h3>
    ${stepsHtml}
    ${rejectionsHtml}
    ${metadataHtml}
    <h3>Verification</h3>
    ${renderVerification(report.verification)}
  </div>`;
}

function renderComparison(section, mode) {
  if (!section) {
    return `<p class="muted">Not run: no baseline transformation was selected.</p>`;
  }
  if (!section.ok) {
    return renderErrorBox(section.error);
  }
  const report = section.report || {};
  if (mode === "optimize") {
    return renderOptimizeProposal(report);
  }
  if (mode === "lift") {
    return renderLiftProposal(report);
  }
  return renderVerification(report);
}

function gateForReport(report) {
  if (!report || (report.mode !== "optimize" && report.mode !== "lift")) {
    return null;
  }
  if (!report.comparison || !report.comparison.ok) {
    const message = report.comparison && report.comparison.error ? report.comparison.error.message : "No comparison report was produced.";
    return {
      allowed: false,
      reasons: [{ code: "comparison-failed", message }],
      gate: "unreported",
      fixtures: 0,
      hasCandidate: false,
    };
  }
  return report.mode === "optimize"
    ? evaluateOptimizeGate(report.comparison.report)
    : evaluateLiftGate(report.comparison.report);
}

function renderReviewBanner(report) {
  if (!report || report.mode !== "review" || !report.comparison || !report.comparison.ok) {
    return "";
  }
  const comparison = report.comparison.report || {};
  const gate = comparison.gate || "unreported";
  const fixtures = Number.isInteger(comparison.fixtures) ? comparison.fixtures : 0;
  const tone = gate === "verified" ? "ok" : gate === "mismatch" ? "blocked" : "warn";
  return `<section class="banner banner-${tone}">
    <div class="banner-head"><h2>Fixture comparison: ${escapeHtml(gate)}</h2>${badge(`${fixtures} fixture(s)`, gateTone(gate))}</div>
    <p class="caveat">${escapeHtml(CAVEAT)}</p>
  </section>`;
}

function renderPreviewChanges(changes) {
  if (!Array.isArray(changes) || changes.length === 0) {
    return `<p class="muted">The candidate JSON is unchanged from the source.</p>`;
  }
  const rows = changes
    .map((change) => {
      const before = change.before === null || change.before === undefined ? `<span class="muted">(none)</span>` : `<code>${escapeHtml(change.before)}</code>`;
      const after = change.after === null || change.after === undefined ? `<span class="muted">(none)</span>` : `<code>${escapeHtml(change.after)}</code>`;
      const tone = change.kind === "removed" || change.kind === "type-changed" ? "bad" : change.kind === "added" ? "ok" : "warn";
      return `<tr><td><code>${escapeHtml(change.path)}</code></td><td>${badge(change.kind || "changed", tone)}</td><td>${before}</td><td>${after}</td></tr>`;
    })
    .join("");
  return `<table class="diff-changes">
    <thead><tr><th>Location</th><th>Change</th><th>Before</th><th>After</th></tr></thead>
    <tbody>${rows}</tbody>
  </table>`;
}

function renderLineDiff(lineDiff) {
  if (!Array.isArray(lineDiff) || lineDiff.length === 0) {
    return `<p class="muted">No line differences.</p>`;
  }
  const rows = lineDiff
    .map((line) => {
      const kind = line.kind === "add" ? "add" : line.kind === "remove" ? "remove" : "same";
      const marker = kind === "add" ? "+" : kind === "remove" ? "-" : " ";
      const number = kind === "add" ? line.afterLine : kind === "remove" ? line.beforeLine : line.afterLine;
      return `<div class="diff-line diff-${kind}"><span class="diff-gutter">${escapeHtml(marker)} ${escapeHtml(number === null || number === undefined ? "" : number)}</span><code class="diff-text">${escapeHtml(line.text)}</code></div>`;
    })
    .join("\n");
  return `<div class="line-diff">${rows}</div>`;
}

function formatCellLimit(limit) {
  return String(limit).replace(/\B(?=(\d{3})+(?!\d))/g, ",");
}

function renderLineDiffFallback(preview) {
  const limit = Number.isInteger(preview.lineDiffCellLimit) ? preview.lineDiffCellLimit : 4000000;
  return `<p class="notice">${badge("whole-file replacement", "warn")} The line diff exceeded the ${escapeHtml(formatCellLimit(limit))} line-pair cell limit, so this view falls back to listing every source line as removed and every candidate line as added instead of computing a minimal diff.</p>`;
}

// Lift previews compare a chainr spec to a mapping table. The structural
// diff of those roots is a single unhelpful type-changed entry, so the preview
// presents the proposal summary and the cross-format line diff instead.
function renderLiftPreviewSummary(report) {
  const comparison = report.comparison && report.comparison.ok ? report.comparison.report : null;
  const proposal = (comparison && comparison.proposal) || {};
  const steps = Array.isArray(proposal.steps) ? proposal.steps : [];
  const rejections = Array.isArray(proposal.rejections) ? proposal.rejections : [];
  const metadata = proposal.metadata || {};
  const totalRules = steps.reduce((sum, step) => sum + (Number.isInteger(step.rules) ? step.rules : 0), 0);
  const mappedRules = steps.reduce((sum, step) => sum + (Number.isInteger(step.mappedRules) ? step.mappedRules : 0), 0);
  const stepsHtml = renderItems(
    steps,
    (step) => `<span>step ${escapeHtml(step.step)}</span> ${badge(step.status || "unknown", statusTone(step.status))} <strong>${escapeHtml(step.operation || "")}</strong> — mapped ${escapeHtml(step.mappedRules)} of ${escapeHtml(step.rules)} rule(s)`,
    "No steps were reported."
  );
  const rejectionsHtml = rejections.length === 0
    ? `<p class="muted">No lift rejections were reported.</p>`
    : `<ul class="plain-list">${rejections
        .map((rejection) => `<li>${badge(rejection.code || "rejected", "bad")} step ${escapeHtml(rejection.step)} ${escapeHtml(rejection.operation)} <code>${escapeHtml(rejection.path || "")}</code> — ${escapeHtml(rejection.reason || "")}</li>`)
        .join("")}</ul>`;
  const blockHtml = proposal.adoptionBlock
    ? `<div class="error-box"><p>${badge("adoptionBlock", "bad")} <code>${escapeHtml(proposal.adoptionBlock.code || "")}</code> ${escapeHtml(proposal.adoptionBlock.reason || "")}</p></div>`
    : `<p class="muted">No adoption block was reported.</p>`;
  const recoverable = Array.isArray(metadata.recoverable) ? metadata.recoverable : [];
  const unrecoverable = Array.isArray(metadata.unrecoverable) ? metadata.unrecoverable : [];
  return `<div class="lift-summary">
    <p>${badge("cross-format rewrite", "neutral")} ${escapeHtml(steps.length)} step(s), ${escapeHtml(totalRules)} rule(s) total, ${escapeHtml(mappedRules)} rule(s) mapped.</p>
    <h4>Step statuses</h4>
    ${stepsHtml}
    <h4>Rule count</h4>
    <p>${escapeHtml(totalRules)} rule(s) across ${escapeHtml(steps.length)} step(s); ${escapeHtml(mappedRules)} rule(s) mapped into the candidate mapping table.</p>
    <h4>Rejections</h4>
    ${rejectionsHtml}
    <h4>Metadata</h4>
    <p>Recoverable: ${recoverable.length === 0 ? "none reported" : recoverable.map((item) => escapeHtml(item)).join(", ")}</p>
    <p>Unrecoverable: ${unrecoverable.length === 0 ? "none reported" : unrecoverable.map((item) => escapeHtml(item)).join(", ")}</p>
    <h4>Adoption block</h4>
    ${blockHtml}
  </div>`;
}

function renderCandidatePreview(report, preview) {
  const mode = report.mode;
  const lift = mode === "lift";
  const changes = Array.isArray(preview.changes) ? preview.changes : [];
  const lineDiff = Array.isArray(preview.lineDiff) ? preview.lineDiff : [];
  const candidateText = typeof preview.candidateText === "string" ? preview.candidateText : "";
  const wrapped = preview.wrapped === true || Boolean(report.source && report.source.wrapped);
  const headerBadge = lift
    ? badge("cross-format rewrite", "neutral")
    : badge(`${changes.length} change(s)`, changes.length > 0 ? "warn" : "neutral");
  const wrappedHtml = wrapped
    ? `<p>${badge("wrapped source", "neutral")} Rules extracted from the wrapper: only the top-level <code>conversionRules</code> array is compared as the original-spec side, never the wrapper object.</p>`
    : "";
  const summaryHtml = lift
    ? `<h3>Lift proposal summary</h3>
    ${renderLiftPreviewSummary(report)}`
    : `<h3>Changed locations</h3>
    ${renderPreviewChanges(changes)}`;
  const diffHeading = lift ? "Cross-format line diff" : "Diff";
  const diffNote = lift
    ? `<p class="muted">This compares a chainr spec with a mapping table. The line view is a cross-format rewrite and does not imply one-to-one rule correspondence.</p>`
    : "";
  const fallbackHtml = preview.lineDiffFallback === true ? renderLineDiffFallback(preview) : "";
  return `<section class="banner banner-ok" id="preview">
    <div class="banner-head"><h2>Candidate preview</h2>${headerBadge}</div>
    <p>Preview only: nothing has been written. <code>goltverify -${escapeHtml(mode)} -out</code> produced this candidate in a temporary location, which was read and removed after the preview was built.</p>
    <p>Confirm to choose a new file path and write the candidate; cancel to discard this preview without touching any file.</p>
    ${wrappedHtml}
    <p class="caveat">${escapeHtml(CAVEAT)}</p>
    ${summaryHtml}
    <h3>${diffHeading}</h3>
    ${diffNote}
    ${fallbackHtml}
    ${renderLineDiff(lineDiff)}
    <details><summary>Exact candidate JSON from goltverify</summary><pre class="candidate-json">${escapeHtml(candidateText)}</pre></details>
    <div class="preview-actions">
      <button id="confirm-adopt-button" class="primary" type="button" data-adopt-allowed="true">Adopt candidate as new file...</button>
      <button id="cancel-preview-button" type="button">Cancel preview</button>
    </div>
  </section>`;
}

function renderAdoption(report, preview = null, previewError = null) {
  const gate = gateForReport(report);
  if (!gate) {
    return "";
  }
  const mode = report.mode;
  const fixtureWord = `${gate.fixtures} fixture(s)`;
  if (previewError && typeof previewError === "object" && previewError.message) {
    // A preview that cannot parse ambiguous JSON is rejected as a whole: the
    // report shows the blocking error and offers no adoption action until the
    // duplicate member is fixed and the comparison is rerun.
    return `<section class="banner banner-blocked" id="adoption">
      <div class="banner-head"><h2>Preview blocked</h2>${badge(previewError.code || "preview-error", "bad")}</div>
      ${renderErrorBox(previewError)}
      <p>No candidate preview is available and no adoption action is offered. Fix the reported JSON error, then rerun the comparison to preview a new candidate.</p>
      <p class="caveat">${escapeHtml(CAVEAT)}</p>
    </section>`;
  }
  const reasonList = Array.isArray(gate.reasons) && gate.reasons.length > 0
    ? `<ul class="plain-list">${gate.reasons
        .map((item) => `<li>${badge(item.code || "blocked", "bad")} ${escapeHtml(item.message || "")}</li>`)
        .join("")}</ul>`
    : "";
  const title = gate.allowed
    ? "Write a new candidate file with goltverify -out. The source transformation is never modified."
    : `Adoption is blocked: ${gate.reasons.map((item) => item.code).join(", ")}`;
  if (gate.allowed) {
    if (preview && typeof preview === "object" && preview.mode === mode) {
      return renderCandidatePreview(report, preview);
    }
    return `<section class="banner banner-ok" id="adoption">
      <div class="banner-head"><h2>Adoption allowed</h2>${badge(`verified on ${fixtureWord}`, "ok")}</div>
      <p>Each adopt action asks for a new file path, confirms it, and writes the candidate by running <code>goltverify -${escapeHtml(mode)} -out</code>. The source transformation is never modified.</p>
      <p class="caveat">${escapeHtml(CAVEAT)}</p>
      <button id="adopt-button" class="primary" type="button" data-adopt-allowed="true">Adopt candidate as new file...</button>
    </section>`;
  }
  return `<section class="banner banner-blocked" id="adoption">
    <div class="banner-head"><h2>Adoption blocked</h2>${badge(gate.gate, gateTone(gate.gate))}</div>
    ${reasonList}
    <p class="caveat">${escapeHtml(CAVEAT)}</p>
    <button id="adopt-button" class="primary" type="button" disabled title="${escapeHtml(title)}">Adopt candidate as new file...</button>
  </section>`;
}

function renderTools(tools) {
  const entries = Object.values(tools || {});
  if (entries.length === 0) {
    return "";
  }
  const items = entries
    .map((tool) => `<li><code>${escapeHtml(tool.command)}</code> ${escapeHtml(tool.version)}</li>`)
    .join("");
  return `<ul class="plain-list tool-list">${items}</ul>`;
}

function renderReportHtml(report, assets = {}, preview = null, previewError = null) {
  const mode = report && typeof report.mode === "string" ? report.mode : "review";
  const modeTitle = mode === "optimize" ? "golt optimize" : mode === "lift" ? "golt lift" : "golt review";
  const source = (report && report.source) || {};
  const inputs = (report && report.inputs) || {};
  const nonce = assets.nonce || "";
  const cspSource = assets.cspSource || "";
  const csp = `default-src 'none'; img-src ${cspSource}; style-src ${cspSource}; script-src 'nonce-${nonce}';`;
  const fixturesInput = inputs.fixturesPath
    ? `fixtures: <code>${escapeHtml(inputs.fixturesPath)}</code>`
    : inputs.fixturesSource && inputs.fixturesSource.kind === "input-file"
      ? `fixtures: <code>${escapeHtml(inputs.fixturesSource.inputPath)}</code> ${badge("single input", "neutral")}`
      : inputs.fixturesSource && inputs.fixturesSource.kind === "paired-inputs"
        ? `fixtures: <code>${escapeHtml(inputs.fixturesSource.inputPaths.map((value) => String(value).split(/[\\/]/).pop()).join(", "))}</code> ${badge("paired inputs", "neutral")}`
        : null;
  const selectedInputs = [
    inputs.inputPath ? `input: <code>${escapeHtml(inputs.inputPath)}</code>` : null,
    fixturesInput,
    inputs.baselinePath ? `baseline: <code>${escapeHtml(inputs.baselinePath)}</code>` : null,
  ].filter(Boolean);

  return `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<meta http-equiv="Content-Security-Policy" content="${escapeAttribute(csp)}">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<link rel="stylesheet" href="${escapeHtml(assets.reportStyleUri || "")}">
<title>${escapeHtml(modeTitle)}</title>
</head>
<body>
<main class="report">
  <header class="report-header">
    <div>
      <h1>${escapeHtml(modeTitle)}</h1>
      <p class="source">${badge(source.wrapped ? "wrapped spec" : source.kind || "transformation", "neutral")} <code>${escapeHtml(source.path || "")}</code></p>
      ${selectedInputs.length > 0 ? `<p class="muted">${selectedInputs.join(" &nbsp; ")}</p>` : ""}
      ${renderTools(report && report.tools)}
    </div>
    <div class="header-actions">
      <button id="open-source" type="button" class="secondary">Open source</button>
    </div>
  </header>
  <p class="notice">Read-only review report produced by the golt CLI. Nothing is written unless you explicitly confirm writing a candidate file.</p>
  ${renderReviewBanner(report)}
  ${renderAdoption(report, preview, previewError)}
  <section class="card" id="lint">
    <h2>Lint</h2>
    ${renderLint(report && report.lint)}
  </section>
  <section class="card" id="trace">
    <h2>Trace and coverage</h2>
    ${renderTrace(report && report.trace)}
  </section>
  <section class="card" id="comparison">
    <h2>${mode === "optimize" ? "Optimization proposal" : mode === "lift" ? "Lift proposal" : "Fixture comparison"}</h2>
    ${renderComparison(report && report.comparison, mode)}
  </section>
  <footer class="report-footer">
    <p class="muted">The report is read-only. A candidate is written only by <code>goltverify -out</code> after explicit confirmation, and never over the source transformation.</p>
  </footer>
</main>
<script nonce="${escapeHtml(nonce)}" src="${escapeHtml(assets.reportScriptUri || "")}"></script>
</body>
</html>`;
}

module.exports = {
  CAVEAT,
  escapeHtml,
  gateForReport,
  renderReportHtml,
};
