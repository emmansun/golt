// check-examples.js runs every example the playground ships through the real
// wasm module, so a broken example fails the deploy instead of greeting a
// visitor. Mapping-table examples go through goltCompileTable first, then the
// compiled spec is run and traced like any other, and the review exports
// (lint, witnesses, affected fixtures) are exercised on the same text. A table
// of the check's own covers the review paths the examples never reach: a lint
// finding, witness coverage and all three affected-fixture statuses. It is a
// build step, not a test of the library: the corpus in testdata/ is what holds
// the transform behaviour.
//
// Usage: node tools/checkplayground/check-examples.js web/golt.wasm
const fs = require("fs");
const path = require("path");
const vm = require("vm");
const { execFileSync } = require("child_process");

const goroot = process.env.GOROOT || execFileSync("go", ["env", "GOROOT"], { encoding: "utf8" }).trim();
require(path.join(goroot, "lib", "wasm", "wasm_exec.js"));

const root = path.resolve(__dirname, "..", "..");
const sandbox = { window: {} };
vm.createContext(sandbox);
vm.runInContext(fs.readFileSync(path.join(root, "web", "examples.js"), "utf8"), sandbox);
const examples = sandbox.window.GOLT_EXAMPLES;

if (!Array.isArray(examples) || examples.length === 0) {
	console.error("no examples were exported by web/examples.js");
	process.exit(1);
}

const go = new Go();
let markReady;
const ready = new Promise((resolve) => { markReady = resolve; });
globalThis.goltReady = () => markReady();

(async () => {
	const module = fs.readFileSync(process.argv[2] || path.join(root, "web", "golt.wasm"));
	const { instance } = await WebAssembly.instantiate(module, go.importObject);
	go.run(instance);
	await ready;

	let reviewFailures = 0;
	let failedExamples = 0;
	const reviewFail = (label, detail) => {
		reviewFailures++;
		console.log(`FAIL  review / ${label}`);
		console.log(`      ${detail}`);
	};
	const brokenTable = JSON.parse(globalThis.goltLintTable("{"));
	if (brokenTable.ok || !brokenTable.error) {
		reviewFail("refuse text that is not JSON", "goltLintTable returned a report for a malformed table");
	}

	const lintFinding = JSON.parse(globalThis.goltLintTable('{"rules":[{"from":"a","to":"b","fn":"noSuchFunction"}]}'));
	const lintReport = lintFinding.ok ? JSON.parse(lintFinding.out) : null;
	const unknownFunction = lintReport !== null && lintReport.findings.some((finding) => finding.code === "unknown-function" && finding.severity === "error");
	if (!unknownFunction) {
		reviewFail("report an unknown modifier function", lintFinding.ok ? "the report has no unknown-function error" : lintFinding.error);
	}

	const witnessTable = '{"rules":[{"from":"a","to":"x"},{"from":"b","to":"y"}]}';
	const covered = JSON.parse(globalThis.goltWitnesses(witnessTable, '{"a":1,"b":2}'));
	const uncovered = JSON.parse(globalThis.goltWitnesses(witnessTable, ""));
	const coveredReport = covered.ok ? JSON.parse(covered.out) : null;
	const uncoveredReport = uncovered.ok ? JSON.parse(uncovered.out) : null;
	if (!coveredReport || coveredReport.witnesses.length !== 0) {
		reviewFail("leave no witness once the input covers every rule", covered.ok ? "a covering input still left witnesses" : covered.error);
	}
	if (!uncoveredReport || uncoveredReport.witnesses.length !== 2 || !uncoveredReport.witnesses.every((witness) => witness.kind === "rule")) {
		reviewFail("offer a witness per rule without fixtures", uncovered.ok ? "empty input did not yield two rule witnesses" : uncovered.error);
	}

	const beforeTable = JSON.stringify({
		lookups: { country: { entries: { US: "United States", FR: "France" } } },
		rules: [
			{ from: "order.id", to: "orderId" },
			{ from: "country", to: "region", lookup: "country", unknown: "drop" }
		]
	});
	const afterTable = JSON.stringify({
		lookups: { country: { entries: { US: "USA", FR: "France" }, normalize: ["upper"] } },
		rules: [
			{ from: "order.id", to: "orderId" },
			{ from: "country", to: "region", lookup: "country", unknown: "drop" }
		]
	});
	const statuses = [
		["unaffected", '{"order":{"id":"A"}}'],
		["changed", '{"country":"US"}'],
		["candidate", '{"country":"FR"}']
	];
	for (const [status, input] of statuses) {
		const reply = JSON.parse(globalThis.goltAffectedFixtures(beforeTable, afterTable, input));
		const report = reply.ok ? JSON.parse(reply.out) : null;
		if (!report || report.equal || report.fixtures.length !== 1 || report.fixtures[0].status !== status) {
			reviewFail(`classify a ${status} fixture`, reply.ok ? `got ${JSON.stringify(report ? report.fixtures : null)}` : reply.error);
		}
	}
	const emptyFixtures = JSON.parse(globalThis.goltAffectedFixtures(beforeTable, afterTable, ""));
	const emptyReport = emptyFixtures.ok ? JSON.parse(emptyFixtures.out) : null;
	if (!emptyReport || emptyReport.fixtures.length !== 0) {
		reviewFail("replay no fixture for an empty input", emptyFixtures.ok ? `got ${emptyReport.fixtures.length} fixture(s)` : emptyFixtures.error);
	}
	const equalReply = JSON.parse(globalThis.goltAffectedFixtures(beforeTable, beforeTable, '{"country":"FR"}'));
	const equalReport = equalReply.ok ? JSON.parse(equalReply.out) : null;
	if (!equalReport || !equalReport.equal || equalReport.fixtures[0].status !== "unaffected") {
		reviewFail("call identical tables equal", equalReply.ok ? `got ${JSON.stringify(equalReport)}` : equalReply.error);
	}
	for (const example of examples) {
		const label = `${example.group} / ${example.name}`;
		let spec = example.spec;
		if (example.mode === "mapping") {
			const table = JSON.parse(globalThis.goltCompileTable(example.spec));
			if (!table.ok) {
				failedExamples++;
				console.log(`FAIL  ${label}`);
				console.log(`      ${table.error}`);
				continue;
			}
			spec = table.out;
		}
		const compiled = JSON.parse(globalThis.goltCompile(spec));
		const reply = JSON.parse(globalThis.goltRun(spec, example.input));
		const traced = JSON.parse(globalThis.goltTrace(spec, example.input));
		if (!compiled.ok || !reply.ok || !traced.ok) {
			failedExamples++;
			console.log(`FAIL  ${label}`);
			console.log(`      ${compiled.error || reply.error || traced.error}`);
			continue;
		}
		const report = JSON.parse(traced.out);
		const steps = JSON.parse(spec).length;
		if (!Array.isArray(report.steps) || report.steps.length !== steps || JSON.stringify(report.output) !== JSON.stringify(JSON.parse(reply.out))) {
			failedExamples++;
			console.log(`FAIL  ${label}`);
			console.log(`      the trace does not agree with the transform (${report.steps ? report.steps.length : "no"} steps in the trace, ${steps} in the spec)`);
			continue;
		}
		const lint = JSON.parse(example.mode === "mapping" ? globalThis.goltLintTable(example.spec) : globalThis.goltLintSpec(example.spec));
		if (!lint.ok || !Array.isArray(JSON.parse(lint.out).findings)) {
			failedExamples++;
			console.log(`FAIL  ${label}`);
			console.log(`      lint: ${lint.error || "the report has no findings array"}`);
			continue;
		}
		let witnessLine = "";
		if (example.mode === "mapping") {
			const witnesses = JSON.parse(globalThis.goltWitnesses(example.spec, example.input));
			const affected = JSON.parse(globalThis.goltAffectedFixtures(example.spec, example.spec, example.input));
			if (!witnesses.ok || !affected.ok) {
				failedExamples++;
				console.log(`FAIL  ${label}`);
				console.log(`      review: ${witnesses.error || affected.error}`);
				continue;
			}
			const witnessReport = JSON.parse(witnesses.out);
			const fixtureReport = JSON.parse(affected.out);
			const unaffected = Array.isArray(fixtureReport.fixtures) && fixtureReport.fixtures.length === 1 && fixtureReport.fixtures[0].status === "unaffected";
			if (!Array.isArray(witnessReport.witnesses) || !fixtureReport.equal || !unaffected) {
				failedExamples++;
				console.log(`FAIL  ${label}`);
				console.log("      the review exports disagree with the example");
				continue;
			}
			witnessLine = `, ${witnessReport.witnesses.length} witness(es)`;
		}
		console.log(`ok    ${label}`);
		console.log(`      ${reply.out}`);
		console.log(`      trace: ${report.steps.length} ${report.steps.length === 1 ? "step" : "steps"}, ${report.coverage.rules.length} ${report.coverage.rules.length === 1 ? "rule" : "rules"}${witnessLine}`);
	}
	console.log(`\n${examples.length - failedExamples} of ${examples.length} examples run`);
	if (reviewFailures > 0) {
		console.log(`${reviewFailures} review check(s) failed`);
	}
	process.exit(failedExamples === 0 && reviewFailures === 0 ? 0 : 1);
})().catch((err) => {
	console.error("check failed:", err);
	process.exit(1);
});
