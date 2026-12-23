// check-examples.js runs every example the playground ships through the real
// wasm module, so a broken example fails the deploy instead of greeting a
// visitor. Mapping-table examples go through goltCompileTable first, then the
// compiled spec is run and traced like any other, and the review exports
// (lint, witnesses, affected fixtures, explain, graph, diff) are exercised on
// the same text. A table of the check's own covers the review and fixture
// paths the examples never reach: a lint finding, witness coverage, all three
// affected-fixture statuses, batch fixture runs, fixture name checks, the
// explanation of rules, lookups and templates, the relation graph with its
// Mermaid and DOT text, rule-level table diffs and their text reports, the
// verification, optimization and lift exports with their gates, rejections and
// raw text of values beyond JavaScript's safe number range. Spec examples also
// go through goltOptimize and goltLift; examples in the optimize and lift groups
// must propose a verified candidate. It is a build step, not a test of the
// library: the corpus in testdata/ is what holds the transform behaviour.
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

	const explainedReply = JSON.parse(globalThis.goltExplain(beforeTable));
	const explanation = explainedReply.ok ? JSON.parse(explainedReply.out) : null;
	const lookupRule = explanation && explanation.rules[1];
	const lookupGenerated = lookupRule && lookupRule.generated.some((item) => item.operation === "modify-overwrite-beta" && (item.tables || []).includes("country"));
	if (!explanation || explanation.rules.length !== 2 || !lookupRule || lookupRule.lookup !== "country" || !lookupGenerated) {
		reviewFail("explain the business rules and their generated spec rules", explainedReply.ok ? `got ${JSON.stringify(explanation ? explanation.rules : null)}` : explainedReply.error);
	}
	const explainedLookup = explanation && explanation.lookups[0];
	if (!explainedLookup || explainedLookup.name !== "country" || explainedLookup.entries.length !== 2 || explainedLookup.rules.join(",") !== "1") {
		reviewFail("explain a lookup table and the rules that read it", explainedReply.ok ? `got ${JSON.stringify(explanation ? explanation.lookups : null)}` : explainedReply.error);
	}
	const explainedBroken = JSON.parse(globalThis.goltExplain("{"));
	if (explainedBroken.ok || !explainedBroken.error) {
		reviewFail("refuse to explain a malformed table", "goltExplain returned a report for a malformed table");
	}
	const templateTable = JSON.stringify({
		templates: { copyRule: { params: ["from", "to"], rules: [{ from: "{from}", to: "{to}" }] } },
		rules: [
			{ expand: "copyRule", with: { from: "a", to: "b" } },
			{ to: "a", default: "x" }
		]
	});
	const explainedTemplateReply = JSON.parse(globalThis.goltExplain(templateTable));
	const explainedTemplate = explainedTemplateReply.ok ? JSON.parse(explainedTemplateReply.out) : null;
	const templateCall = explainedTemplate && explainedTemplate.rules[0];
	const templateDefinition = explainedTemplate && explainedTemplate.templates[0];
	const defaultRule = explainedTemplate && explainedTemplate.rules[1];
	if (!explainedTemplate || !templateCall || templateCall.template !== "copyRule" || templateCall.generated.length !== 1 || templateCall.generated[0].rule !== "$.a" || !defaultRule || defaultRule.generated.length !== 0 || !templateDefinition || templateDefinition.usedBy.join(",") !== "0") {
		reviewFail("explain a template expansion and a rule with no generated spec rule", explainedTemplateReply.ok ? `got ${JSON.stringify(explainedTemplate)}` : explainedTemplateReply.error);
	}

	const graphTable = JSON.stringify({
		templates: { row: { params: ["src", "dst"], rules: [{ from: "{src}", to: "{dst}" }] } },
		lookups: {
			country: { entries: { US: "United States", FR: "France" } },
			back: { reverseOf: "country" }
		},
		rules: [
			{ from: "order.id", to: "orderId" },
			{ from: "country", to: "region", lookup: "country", unknown: "drop" },
			{ from: "region", to: "code", lookup: "back", unknown: "keep" },
			{ to: "orderId", default: "unknown" },
			{ expand: "row", with: { src: "a", dst: "b" } }
		]
	});
	const graphReply = JSON.parse(globalThis.goltGraph(graphTable));
	const graphReport = graphReply.ok ? JSON.parse(graphReply.out) : null;
	const graphNodeKinds = graphReport ? [...new Set(graphReport.nodes.map((node) => node.kind))].sort().join(",") : "";
	const graphEdgeKinds = graphReport ? [...new Set(graphReport.edges.map((edge) => edge.kind))].sort().join(",") : "";
	const graphMatch = graphReport
		&& graphReport.nodes.length === 16
		&& graphReport.edges.length === 14
		&& graphNodeKinds === "input,lookup,output,rule,template"
		&& graphEdgeKinds === "expands,fills,lookup,reads,reverseOf,writes"
		&& graphReport.mermaid.startsWith("flowchart LR\n")
		&& graphReport.mermaid.includes('n0(["')
		&& graphReport.dot.startsWith("digraph mapping {\n")
		&& graphReport.dot.includes("shape=diamond");
	if (!graphMatch) {
		reviewFail(
			"export the relation graph with Mermaid and DOT text",
			graphReply.ok
				? `got ${graphReport ? graphReport.nodes.length : 0} nodes, ${graphReport ? graphReport.edges.length : 0} edges, kinds ${graphNodeKinds} / ${graphEdgeKinds}`
				: graphReply.error
		);
	}
	const graphBroken = JSON.parse(globalThis.goltGraph("{"));
	if (graphBroken.ok || !graphBroken.error) {
		reviewFail("refuse a graph for a malformed table", "goltGraph returned a graph for a malformed table");
	}

	const diffBefore = JSON.stringify({
		mode: "stock",
		templates: {
			row: { params: ["src", "dst"], rules: [{ from: "{src}", to: "{dst}" }] },
			shape: { params: ["a", "b"], rules: [{ from: "{a}", to: "{b}" }] },
			oldTpl: { rules: [{ from: "oldIn", to: "oldOut" }] }
		},
		lookups: {
			country: { entries: { US: "United States", FR: "France", DE: "Germany" } }
		},
		rules: [
			{ from: "order.id", to: "orderId" },
			{ from: "legacy", to: "removedOut" },
			{ to: "currency", default: "USD" },
			{ from: "country", to: "region", lookup: "country", unknown: "drop" },
			{ from: "old", drop: true },
			{ expand: "row", with: { src: "a", dst: "b" } },
			{ expand: "shape", with: { a: "s", b: "t" } },
			{ expand: "oldTpl" }
		]
	});
	const diffAfter = JSON.stringify({
		mode: "stock",
		dedupe: true,
		templates: {
			row: { params: ["src", "dst"], rules: [{ from: "{src}", to: "{dst}" }] },
			shape: { params: ["b", "a"], rules: [{ from: "{a}", to: "{b}" }] },
			newTpl: { rules: [{ from: "newIn", to: "newOut" }] }
		},
		lookups: {
			country: { entries: { US: "USA", FRA: "France", JP: "Japan" } }
		},
		rules: [
			{ from: "order.id", to: "orderId" },
			{ to: "currency", default: "EUR" },
			{ from: "newField", to: "addedOut" },
			{ from: "country", to: "region", lookup: "country", unknown: "drop" },
			{ from: "old", drop: true },
			{ expand: "row", with: { src: "a", dst: "b" } },
			{ expand: "shape", with: { a: "s", b: "t" } },
			{ expand: "newTpl" }
		]
	});
	const diffReply = JSON.parse(globalThis.goltDiff(diffBefore, diffAfter));
	const tableDiff = diffReply.ok ? JSON.parse(diffReply.out) : null;
	const diffRules = tableDiff ? tableDiff.rules || [] : [];
	const removedRule = diffRules.find((rule) => rule.status === "removed" && rule.beforeSummary === "copy legacy -> removedOut");
	const changedRule = diffRules.find((rule) => rule.status === "changed" && rule.beforeSummary === 'default currency = "USD"');
	const addedRule = diffRules.find((rule) => rule.status === "added" && rule.afterSummary === "copy newField -> addedOut");
	const changedExpanded = diffRules.find((rule) => rule.status === "changed" && (rule.beforeSummary || "").startsWith("copy oldIn -> oldOut") && (rule.afterSummary || "").startsWith("copy newIn -> newOut"));
	const changedDefault = changedRule && (changedRule.changes || []).find((change) => change.field === "default");
	const diffLookup = tableDiff && (tableDiff.lookups || [])[0];
	const lookupEntries = diffLookup ? diffLookup.entries || [] : [];
	const lookupEntry = (status, key) => lookupEntries.find((entry) => entry.status === status && entry.key === key);
	const removedEntry = lookupEntry("removed", "DE");
	const addedEntry = lookupEntry("added", "JP");
	const renamedEntry = lookupEntry("renamed", "FR");
	const changedEntry = lookupEntry("changed", "US");
	const diffTemplates = tableDiff ? tableDiff.templates || [] : [];
	const templateByStatus = (status, name) => diffTemplates.find((template) => template.status === status && template.name === name);
	const changedTemplate = templateByStatus("changed", "shape");
	const removedTemplate = templateByStatus("removed", "oldTpl");
	const addedTemplate = templateByStatus("added", "newTpl");
	const diffChain = tableDiff ? tableDiff.chain || {} : {};
	const diffText = tableDiff ? tableDiff.text || "" : "";
	const diffMatch = tableDiff
		&& !tableDiff.equal
		&& tableDiff.optionsChanged
		&& tableDiff.beforeOptions.mode === "stock" && tableDiff.afterOptions.mode === "stock"
		&& !tableDiff.beforeOptions.dedupe && tableDiff.afterOptions.dedupe
		&& diffRules.length === 4
		&& removedRule && removedRule.beforeIndex === 1 && !removedRule.afterSummary
		&& changedRule && changedRule.beforeIndex === 2 && changedRule.afterIndex === 1 && changedRule.beforeSummary === 'default currency = "USD"' && changedRule.afterSummary === 'default currency = "EUR"' && changedDefault && changedDefault.before === '"USD"' && changedDefault.after === '"EUR"'
		&& addedRule && addedRule.afterIndex === 2 && !addedRule.beforeSummary
		&& changedExpanded && changedExpanded.beforeIndex === 7 && changedExpanded.afterIndex === 7
		&& diffLookup && diffLookup.name === "country" && diffLookup.status === "changed"
		&& changedEntry && changedEntry.before === '"United States"' && changedEntry.after === '"USA"'
		&& removedEntry && removedEntry.before === '"Germany"'
		&& addedEntry && addedEntry.after === '"Japan"'
		&& renamedEntry && renamedEntry.newKey === "FRA" && renamedEntry.after === '"France"'
		&& changedTemplate && (changedTemplate.changes || []).some((change) => change.field === "params" && change.before === '[\"a\",\"b\"]' && change.after === '[\"b\",\"a\"]') && changedTemplate.beforeText && changedTemplate.afterText
		&& removedTemplate && removedTemplate.beforeText.includes('"rules"') && !removedTemplate.afterText
		&& addedTemplate && addedTemplate.afterText.includes('"rules"') && !addedTemplate.beforeText
		&& diffChain.specChanged && !diffChain.generatedOnly && diffChain.beforeHash && diffChain.afterHash && diffChain.beforeHash !== diffChain.afterHash
		&& Array.isArray(diffChain.beforeSteps) && Array.isArray(diffChain.afterSteps) && diffChain.beforeSteps.length > 0 && diffChain.afterSteps.length > 0
		&& diffText.includes("rules: 4 change(s)")
		&& diffText.includes('~ rule 2 -> 1: default "USD" -> "EUR"')
		&& diffText.includes('~ rule 7 -> 7: from "oldIn" -> "newIn", to "oldOut" -> "newOut"')
		&& diffText.includes('+ entry "JP" = "Japan"')
		&& diffText.includes('~ entry "FR" -> "FRA" = "France"')
		&& diffText.includes('~ template "shape"')
		&& diffText.includes('options: mode "stock" -> "stock", dedupe false -> true')
		&& diffText.includes("chain: spec changed (business changes)");
	if (!diffMatch) {
		reviewFail(
			"compare two tables at the rule, lookup, template, option and chain level",
			diffReply.ok ? `got rules ${diffRules.map((rule) => rule.status).join(",")}, entries ${lookupEntries.map((entry) => entry.status + ":" + entry.key).join(",")}` : diffReply.error
		);
	}

	const normalizeBefore = JSON.stringify({ mode: "runtime", lookups: { t: { entries: { a: "A" } } }, rules: [{ from: "a", to: "b", lookup: "t", unknown: "drop" }] });
	const normalizeAfter = JSON.stringify({ mode: "runtime", lookups: { t: { entries: { a: "A" }, normalize: ["trim"] } }, rules: [{ from: "a", to: "b", lookup: "t", unknown: "drop" }] });
	const normalizeReply = JSON.parse(globalThis.goltDiff(normalizeBefore, normalizeAfter));
	const normalizeDiff = normalizeReply.ok ? JSON.parse(normalizeReply.out) : null;
	const normalizeChange = normalizeDiff && normalizeDiff.lookups && normalizeDiff.lookups[0] && (normalizeDiff.lookups[0].changes || []).find((change) => change.field === "normalize");
	if (!normalizeDiff || !normalizeDiff.lookups || normalizeDiff.lookups.length !== 1 || (normalizeDiff.lookups[0].entries || []).length !== 0 || !normalizeChange || normalizeChange.before !== "null" || normalizeChange.after !== '[\"trim\"]') {
		reviewFail("report a lookup definition change as a text diff", normalizeReply.ok ? `got ${JSON.stringify(normalizeDiff && normalizeDiff.lookups)}` : normalizeReply.error);
	}

	const modeBefore = JSON.stringify({ rules: [{ from: "a", to: "b" }] });
	const modeAfter = JSON.stringify({ mode: "stock", rules: [{ from: "a", to: "b" }] });
	const modeReply = JSON.parse(globalThis.goltDiff(modeBefore, modeAfter));
	const modeDiff = modeReply.ok ? JSON.parse(modeReply.out) : null;
	if (!modeDiff || modeDiff.equal || !modeDiff.optionsChanged || modeDiff.beforeOptions.mode !== "runtime" || modeDiff.afterOptions.mode !== "stock" || modeDiff.rules.length !== 0 || !modeDiff.text.includes('options: mode "runtime" -> "stock", dedupe false -> false')) {
		reviewFail("report an option-only change without inventing rule changes", modeReply.ok ? `got ${JSON.stringify(modeDiff)}` : modeReply.error);
	}

	const movedBefore = JSON.stringify({ rules: [{ from: "a", to: "x" }, { from: "b", to: "y" }] });
	const movedAfter = JSON.stringify({ rules: [{ from: "b", to: "y" }, { from: "a", to: "x" }] });
	const movedReply = JSON.parse(globalThis.goltDiff(movedBefore, movedAfter));
	const movedDiff = movedReply.ok ? JSON.parse(movedReply.out) : null;
	const movedRules = movedDiff ? movedDiff.rules || [] : [];
	if (!movedDiff || movedRules.length !== 1 || movedRules[0].status !== "moved" || movedRules[0].beforeIndex !== 1 || movedRules[0].afterIndex !== 0 || movedRules[0].afterSummary !== "copy b -> y" || !movedDiff.text.includes("> rule 1 -> 0: copy b -> y")) {
		reviewFail("report rules that only moved as moved", movedReply.ok ? `got ${JSON.stringify(movedRules)}` : movedReply.error);
	}

	const equalDiffReply = JSON.parse(globalThis.goltDiff(beforeTable, beforeTable));
	const equalDiff = equalDiffReply.ok ? JSON.parse(equalDiffReply.out) : null;
	if (!equalDiff || !equalDiff.equal || equalDiff.optionsChanged || equalDiff.chain.specChanged || equalDiff.rules.length !== 0 || equalDiff.lookups.length !== 0 || equalDiff.templates.length !== 0 || equalDiff.text !== "no differences\n") {
		reviewFail("call identical tables equal in a table diff", equalDiffReply.ok ? `got ${JSON.stringify(equalDiff)}` : equalDiffReply.error);
	}

	const bigBefore = '{"rules":[{"from":"a","to":"b"},{"to":"v","default":9007199254740993}]}';
	const bigAfter = '{"rules":[{"from":"a","to":"b"},{"to":"v","default":9007199254740995}]}';
	const bigDiffReply = JSON.parse(globalThis.goltDiff(bigBefore, bigAfter));
	const bigDiff = bigDiffReply.ok ? JSON.parse(bigDiffReply.out) : null;
	const bigRule = bigDiff && bigDiff.rules && bigDiff.rules[0];
	const bigChange = bigRule && bigRule.changes && bigRule.changes[0];
	const bigText = bigDiff ? bigDiff.text || "" : "";
	if (!bigDiff || !bigRule || bigRule.status !== "changed" || bigRule.beforeSummary !== "default v = 9007199254740993" || bigRule.afterSummary !== "default v = 9007199254740995" || !bigChange || bigChange.field !== "default" || bigChange.before !== "9007199254740993" || bigChange.after !== "9007199254740995" || !bigText.includes("9007199254740993") || !bigText.includes("9007199254740995")) {
		reviewFail("keep number literals beyond JavaScript's safe range in a table diff", bigDiffReply.ok ? `got ${JSON.stringify(bigDiff && bigDiff.rules)}` : bigDiffReply.error);
	}

	const brokenDiffs = [
		["{", "{}"],
		["{}", beforeTable],
		[beforeTable, "{"]
	];
	for (const [before, after] of brokenDiffs) {
		const brokenDiff = JSON.parse(globalThis.goltDiff(before, after));
		if (brokenDiff.ok || !brokenDiff.error) {
			reviewFail("refuse a table diff for a malformed table", "goltDiff returned a report for a malformed table");
		}
	}

	const fixtureList = JSON.stringify([
		{ name: "a", input: '{"country":"US"}' },
		{ name: "b", input: '{"country":"FR"}' },
		{ name: "c", input: '{"order":{"id":"A"}}' }
	]);
	const batchReply = JSON.parse(globalThis.goltFixtureAffected(beforeTable, afterTable, fixtureList));
	const batchReport = batchReply.ok ? JSON.parse(batchReply.out) : null;
	const batchStatuses = batchReport ? batchReport.fixtures.map((fixture) => fixture.name + ":" + fixture.status).join(",") : "";
	if (!batchReport || batchReport.equal || batchStatuses !== "a:changed,b:candidate,c:unaffected") {
		reviewFail("classify several affected fixtures in name order", batchReply.ok ? `got ${batchStatuses || JSON.stringify(batchReport)}` : batchReply.error);
	}
	const batchEmpty = JSON.parse(globalThis.goltFixtureAffected(beforeTable, afterTable, "[]"));
	const batchEmptyReport = batchEmpty.ok ? JSON.parse(batchEmpty.out) : null;
	if (!batchEmptyReport || batchEmptyReport.fixtures.length !== 0) {
		reviewFail("replay no fixture for an empty fixture list", batchEmpty.ok ? `got ${JSON.stringify(batchEmptyReport)}` : batchEmpty.error);
	}
	const oneWitness = JSON.parse(globalThis.goltFixtureWitnesses(witnessTable, JSON.stringify([{ name: "a", input: '{"a":1}' }])));
	const oneWitnessReport = oneWitness.ok ? JSON.parse(oneWitness.out) : null;
	if (!oneWitnessReport || oneWitnessReport.witnesses.length !== 1 || oneWitnessReport.witnesses[0].rule !== 1) {
		reviewFail("offer only the witness a fixture list still misses", oneWitness.ok ? `got ${JSON.stringify(oneWitnessReport)}` : oneWitness.error);
	}
	const badWitnessInput = JSON.parse(globalThis.goltFixtureWitnesses(witnessTable, JSON.stringify([{ name: "a", input: "{" }])));
	if (badWitnessInput.ok || !badWitnessInput.error || !badWitnessInput.error.includes('fixture "a"')) {
		reviewFail("name the fixture whose input is not JSON", badWitnessInput.ok ? "goltFixtureWitnesses accepted a malformed fixture input" : badWitnessInput.error);
	}
	const witnessCompiled = JSON.parse(globalThis.goltCompileTable(witnessTable));
	const runsReply = JSON.parse(globalThis.goltFixtureRun(witnessCompiled.out, JSON.stringify([
		{ name: "a", input: '{"a":1,"b":2}' },
		{ name: "b", input: '{"a":3}' }
	])));
	const runsReport = runsReply.ok ? JSON.parse(runsReply.out) : null;
	const runsMatch = runsReport && runsReport.results.length === 2 && runsReport.results[0].ok && runsReport.results[0].out === '{"x":1,"y":2}' && runsReport.results[1].ok && runsReport.results[1].out === '{"x":3}';
	if (!runsMatch) {
		reviewFail("run a fixture list and answer per fixture", runsReply.ok ? `got ${JSON.stringify(runsReport)}` : runsReply.error);
	}
	const badRunFixtures = JSON.parse(globalThis.goltFixtureRun(witnessCompiled.out, "not json"));
	if (badRunFixtures.ok || !badRunFixtures.error) {
		reviewFail("refuse a fixture list that is not a JSON array", "goltFixtureRun returned results for text that is not a fixture list");
	}
	const mixedReply = JSON.parse(globalThis.goltFixtureRun(witnessCompiled.out, JSON.stringify([
		{ name: "a", input: "{" },
		{ name: "b", input: '{"a":3}' }
	])));
	const mixed = mixedReply.ok ? JSON.parse(mixedReply.out) : null;
	const mixedMatch = mixed && mixed.results.length === 2 && !mixed.results[0].ok && mixed.results[0].error.includes('fixture "a"') && mixed.results[1].ok && mixed.results[1].out === '{"x":3}';
	if (!mixedMatch) {
		reviewFail("report a malformed fixture input without hiding the other results", mixedReply.ok ? `got ${JSON.stringify(mixed)}` : mixedReply.error);
	}
	const badNameLists = [
		['[{"name":"","input":"{}"}]', "an empty fixture name"],
		['[{"name":"a","input":"{}"},{"name":"a","input":"{}"}]', "a duplicate fixture name"]
	];
	for (const [list, label] of badNameLists) {
		const namedRun = JSON.parse(globalThis.goltFixtureRun(witnessCompiled.out, list));
		const namedWitness = JSON.parse(globalThis.goltFixtureWitnesses(witnessTable, list));
		if (namedRun.ok || !namedRun.error || namedWitness.ok || !namedWitness.error) {
			reviewFail(`refuse ${label}`, namedRun.ok || namedWitness.ok ? "a fixture call accepted a bad fixture name" : `${namedRun.error} / ${namedWitness.error}`);
		}
	}
	const inputNamedReply = JSON.parse(globalThis.goltFixtureWitnesses(witnessTable, JSON.stringify([{ name: "input", input: '{"a":1}' }])));
	const inputNamedReport = inputNamedReply.ok ? JSON.parse(inputNamedReply.out) : null;
	if (!inputNamedReport || inputNamedReport.witnesses.length !== 1 || inputNamedReport.witnesses[0].rule !== 1) {
		reviewFail("accept the input pane fixture name in a batch witness call", inputNamedReply.ok ? `got ${JSON.stringify(inputNamedReport)}` : inputNamedReply.error);
	}
	const exactTable = '{"templates":{"keepNumber":{"rules":[{"to":"v","default":9007199254740993}]}},"lookups":{"codes":{"entries":{"1":9007199254740993}}},"rules":[{"lookup":"codes","from":"code","to":"label","unknown":"default","default":9007199254740993},{"to":"n","default":9007199254740993},{"to":"m","fn":"concat","args":[{"value":9007199254740993}]},{"expand":"keepNumber"}]}';
	const exactReply = JSON.parse(globalThis.goltExplain(exactTable));
	const exact = exactReply.ok ? JSON.parse(exactReply.out) : null;
	const exactRule = exact && exact.rules[0];
	const exactArg = exact && exact.rules[2];
	const exactLookup = exact && exact.lookups[0];
	const exactTemplate = exact && exact.templates[0];
	const exactDigits = "9007199254740993";
	if (!exact || !exactRule || exactRule.defaultText !== exactDigits || !exactArg || !exactArg.argsText || exactArg.argsText[0] !== exactDigits || !exactLookup || exactLookup.entries[0].valueText !== exactDigits || !exactTemplate || !exactTemplate.rulesText.includes(exactDigits)) {
		reviewFail("keep number literals beyond JavaScript's safe range as raw text", exactReply.ok ? `got ${JSON.stringify(exact)}` : exactReply.error);
	}
	const verifyBefore = '[{"operation":"shift","spec":{"a":"b"}}]';
	const verifyAfter = '[{"operation":"shift","spec":{"a":"c"}}]';
	const verifyFixtures = JSON.stringify([{ name: "one", input: '{"a":9007199254740993}' }]);
	const verifyMismatchReply = JSON.parse(globalThis.goltVerify(verifyBefore, verifyAfter, verifyFixtures));
	const verifyMismatchReport = verifyMismatchReply.ok ? JSON.parse(verifyMismatchReply.out) : null;
	const verifyMismatchResult = verifyMismatchReport && verifyMismatchReport.results && verifyMismatchReport.results[0];
	if (!verifyMismatchReport || verifyMismatchReport.gate !== "mismatch" || verifyMismatchReport.fixtures !== 1 || !verifyMismatchResult || verifyMismatchResult.status !== "different" || !(verifyMismatchResult.differences || []).length) {
		reviewFail("verify a mismatch between two specs", verifyMismatchReply.ok ? `got ${JSON.stringify(verifyMismatchReport)}` : verifyMismatchReply.error);
	}
	const verifyCompiled = JSON.parse(globalThis.goltCompileTable('{"rules":[{"from":"a","to":"b"},{"to":"v","default":9007199254740993}]}'));
	const verifyTable = '{"rules":[{"from":"a","to":"b"},{"to":"v","default":9007199254740993}]}';
	const verifyEqualReply = JSON.parse(globalThis.goltVerify(verifyCompiled.out, verifyTable, verifyFixtures));
	const verifyEqualReport = verifyEqualReply.ok ? JSON.parse(verifyEqualReply.out) : null;
	const verifyEqualResult = verifyEqualReport && verifyEqualReport.results && verifyEqualReport.results[0];
	if (!verifyEqualReport || verifyEqualReport.gate !== "verified" || verifyEqualReport.fixtures !== 1 || !verifyEqualResult || verifyEqualResult.status !== "equal" || verifyEqualResult.outputText !== '{"b":9007199254740993,"v":9007199254740993}') {
		reviewFail("verify a spec against a mapping table and keep the output literal", verifyEqualReply.ok ? `got ${JSON.stringify(verifyEqualReport && verifyEqualReport.results)}` : verifyEqualReply.error);
	}
	const verifyEmptyReply = JSON.parse(globalThis.goltVerify(verifyBefore, verifyBefore, ""));
	const verifyEmptyReport = verifyEmptyReply.ok ? JSON.parse(verifyEmptyReply.out) : null;
	if (!verifyEmptyReport || verifyEmptyReport.gate !== "unverified" || verifyEmptyReport.fixtures !== 0 || verifyEmptyReport.results.length !== 0) {
		reviewFail("keep the verification gate unverified without fixtures", verifyEmptyReply.ok ? `got ${JSON.stringify(verifyEmptyReport)}` : verifyEmptyReply.error);
	}
	const verifyBroken = JSON.parse(globalThis.goltVerify("{", "{}", verifyFixtures));
	if (verifyBroken.ok || !verifyBroken.error) {
		reviewFail("refuse verification of a malformed program", "goltVerify returned a comparison for a malformed program");
	}

	const optimizeSpec = '[{"operation":"default","spec":{"a":9007199254740993}},{"operation":"default","spec":{"b":2.0}}]';
	const optimizeFixtures = JSON.stringify([{ name: "input", input: "{}" }]);
	const optimizeReply = JSON.parse(globalThis.goltOptimize(optimizeSpec, optimizeFixtures));
	const optimizeReport = optimizeReply.ok ? JSON.parse(optimizeReply.out) : null;
	const optimizeProposal = optimizeReport && optimizeReport.proposal;
	const optimizeResult = optimizeReport && optimizeReport.verification && optimizeReport.verification.results && optimizeReport.verification.results[0];
	if (!optimizeReport || !optimizeProposal || optimizeProposal.before.steps !== 2 || optimizeProposal.after.steps !== 1 || !Array.isArray(optimizeProposal.passes) || optimizeProposal.candidateText !== '[{"operation":"default","spec":{"a":9007199254740993,"b":2.0}}]' || optimizeReport.verification.gate !== "verified" || !optimizeResult || optimizeResult.outputText !== '{"a":9007199254740993,"b":2.0}') {
		reviewFail("optimize a spec and keep candidate literals as text", optimizeReply.ok ? `got ${JSON.stringify(optimizeReport && optimizeReport.proposal)}` : optimizeReply.error);
	}
	const optimizeUnverifiedReply = JSON.parse(globalThis.goltOptimize(optimizeSpec, ""));
	const optimizeUnverifiedReport = optimizeUnverifiedReply.ok ? JSON.parse(optimizeUnverifiedReply.out) : null;
	if (!optimizeUnverifiedReport || !optimizeUnverifiedReport.proposal.candidateText || optimizeUnverifiedReport.verification.gate !== "unverified" || optimizeUnverifiedReport.verification.fixtures !== 0) {
		reviewFail("leave an optimize candidate unverified without fixtures", optimizeUnverifiedReply.ok ? `got ${JSON.stringify(optimizeUnverifiedReport && optimizeUnverifiedReport.verification)}` : optimizeUnverifiedReply.error);
	}
	const optimizeNoneReply = JSON.parse(globalThis.goltOptimize(verifyBefore, JSON.stringify([{ name: "input", input: '{"a":1}' }])));
	const optimizeNoneReport = optimizeNoneReply.ok ? JSON.parse(optimizeNoneReply.out) : null;
	if (!optimizeNoneReport || optimizeNoneReport.proposal.candidateText || optimizeNoneReport.verification.gate !== "verified") {
		reviewFail("report an optimize proposal without a candidate", optimizeNoneReply.ok ? `got ${JSON.stringify(optimizeNoneReport && optimizeNoneReport.proposal)}` : optimizeNoneReply.error);
	}
	const optimizeBroken = JSON.parse(globalThis.goltOptimize("{", optimizeFixtures));
	if (optimizeBroken.ok || !optimizeBroken.error) {
		reviewFail("refuse optimization of a malformed spec", "goltOptimize returned a proposal for a malformed spec");
	}

	const liftReply = JSON.parse(globalThis.goltLift(verifyCompiled.out, verifyFixtures));
	const liftReport = liftReply.ok ? JSON.parse(liftReply.out) : null;
	const liftProposal = liftReport && liftReport.proposal;
	if (!liftReport || !liftProposal || !liftProposal.liftable || liftProposal.candidateText !== verifyTable || liftReport.verification.gate !== "verified" || liftReport.verification.results[0].outputText !== '{"b":9007199254740993,"v":9007199254740993}') {
		reviewFail("lift a compiled spec to a table and keep literals as text", liftReply.ok ? `got ${JSON.stringify(liftReport && liftReport.proposal)}` : liftReply.error);
	}
	const liftUnverifiedReply = JSON.parse(globalThis.goltLift(verifyCompiled.out, ""));
	const liftUnverifiedReport = liftUnverifiedReply.ok ? JSON.parse(liftUnverifiedReply.out) : null;
	if (!liftUnverifiedReport || !liftUnverifiedReport.proposal.liftable || liftUnverifiedReport.verification.gate !== "unverified" || liftUnverifiedReport.verification.fixtures !== 0) {
		reviewFail("leave a lifted table unverified without fixtures", liftUnverifiedReply.ok ? `got ${JSON.stringify(liftUnverifiedReport && liftUnverifiedReport.verification)}` : liftUnverifiedReply.error);
	}
	const liftRejectReply = JSON.parse(globalThis.goltLift('[{"operation":"shift","spec":{"a":"b"}},{"operation":"remove","spec":{"b":""}}]', verifyFixtures));
	const liftRejectReport = liftRejectReply.ok ? JSON.parse(liftRejectReply.out) : null;
	const liftRejectProposal = liftRejectReport && liftRejectReport.proposal;
	if (!liftRejectReport || !liftRejectProposal || liftRejectProposal.liftable || liftRejectProposal.candidateText || !(liftRejectProposal.rejections || []).some((rejection) => rejection.code === "remove-step") || liftRejectReport.verification.gate !== "unverified" || liftRejectReport.verification.fixtures !== 0) {
		reviewFail("reject a spec that cannot be lifted and keep the unverified gate", liftRejectReply.ok ? `got ${JSON.stringify(liftRejectReport && liftRejectReport.proposal)}` : liftRejectReply.error);
	}
	const liftLegacyReply = JSON.parse(globalThis.goltLift('[{"operation":"shift","spec":{"status":{"Issued":{"#NEW":"action"}}}}]', JSON.stringify([{ name: "matched", input: '{"status":"Issued"}' }])));
	const liftLegacyReport = liftLegacyReply.ok ? JSON.parse(liftLegacyReply.out) : null;
	const liftLegacyProposal = liftLegacyReport && liftLegacyReport.proposal;
	if (!liftLegacyReport || !liftLegacyProposal || !liftLegacyProposal.liftable || !liftLegacyProposal.adoptionBlock || liftLegacyProposal.adoptionBlock.code !== "placeholder-container-seeding" || !liftLegacyProposal.adoptionBlock.reason || liftLegacyReport.verification.gate !== "verified") {
		reviewFail("report a lift adoption block even when matched fixtures verify", liftLegacyReply.ok ? `got ${JSON.stringify(liftLegacyReport && liftLegacyReport.proposal)}` : liftLegacyReply.error);
	}
	const liftBroken = JSON.parse(globalThis.goltLift("{", verifyFixtures));
	if (liftBroken.ok || !liftBroken.error) {
		reviewFail("refuse lifting a malformed spec", "goltLift returned a proposal for a malformed spec");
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
			const explained = JSON.parse(globalThis.goltExplain(example.spec));
			const witnesses = JSON.parse(globalThis.goltWitnesses(example.spec, example.input));
			const affected = JSON.parse(globalThis.goltAffectedFixtures(example.spec, example.spec, example.input));
			const graphing = JSON.parse(globalThis.goltGraph(example.spec));
			const diffing = JSON.parse(globalThis.goltDiff(example.spec, example.spec));
			if (!explained.ok || !witnesses.ok || !affected.ok || !graphing.ok || !diffing.ok) {
				failedExamples++;
				console.log(`FAIL  ${label}`);
				console.log(`      review: ${explained.error || witnesses.error || affected.error || graphing.error || diffing.error}`);
				continue;
			}
			const explanationReport = JSON.parse(explained.out);
			const witnessReport = JSON.parse(witnesses.out);
			const fixtureReport = JSON.parse(affected.out);
			const graphingReport = JSON.parse(graphing.out);
			const diffingReport = JSON.parse(diffing.out);
			const unaffected = Array.isArray(fixtureReport.fixtures) && fixtureReport.fixtures.length === 1 && fixtureReport.fixtures[0].status === "unaffected";
			const graphValid = Array.isArray(graphingReport.nodes) && Array.isArray(graphingReport.edges) && graphingReport.nodes.length > 0 && graphingReport.mermaid.startsWith("flowchart LR\n") && graphingReport.dot.startsWith("digraph mapping {\n");
			const diffValid = Array.isArray(diffingReport.rules) && Array.isArray(diffingReport.lookups) && Array.isArray(diffingReport.templates) && diffingReport.equal && diffingReport.text === "no differences\n";
			if (!Array.isArray(explanationReport.rules) || !Array.isArray(witnessReport.witnesses) || !fixtureReport.equal || !unaffected || !graphValid || !diffValid) {
				failedExamples++;
				console.log(`FAIL  ${label}`);
				console.log("      the review exports disagree with the example");
				continue;
			}
			witnessLine = `, ${witnessReport.witnesses.length} witness(es), ${graphingReport.nodes.length} graph nodes`;
		}
		let proposalLine = "";
		if (example.mode !== "mapping") {
			const fixtures = JSON.stringify([{ name: "input", input: example.input }]);
			const optimized = JSON.parse(globalThis.goltOptimize(example.spec, fixtures));
			const lifted = JSON.parse(globalThis.goltLift(example.spec, fixtures));
			if (!optimized.ok || !lifted.ok) {
				failedExamples++;
				console.log(`FAIL  ${label}`);
				console.log(`      proposal: ${optimized.error || lifted.error}`);
				continue;
			}
			const optimizeReport = JSON.parse(optimized.out);
			const liftReport = JSON.parse(lifted.out);
			const optimizeValid = optimizeReport.proposal && Array.isArray(optimizeReport.proposal.passes) && optimizeReport.verification && (!optimizeReport.proposal.candidateText || optimizeReport.verification.gate === "verified") && (example.group !== "optimize" || optimizeReport.proposal.candidateText);
			const liftValid = liftReport.proposal && Array.isArray(liftReport.proposal.steps) && liftReport.verification && (!liftReport.proposal.liftable || (liftReport.proposal.candidateText && liftReport.verification.gate === "verified")) && (example.group !== "lift" || (liftReport.proposal.liftable && liftReport.proposal.candidateText && liftReport.verification.gate === "verified" && !liftReport.proposal.adoptionBlock));
			if (!optimizeValid || !liftValid) {
				failedExamples++;
				console.log(`FAIL  ${label}`);
				console.log("      the optimize or lift report disagrees with the example");
				continue;
			}
			proposalLine = `, optimize ${optimizeReport.proposal.candidateText ? "candidate verified" : "no candidate"}, lift ${liftReport.proposal.liftable ? "liftable" : "not liftable"}`;
		}
		console.log(`ok    ${label}`);
		console.log(`      ${reply.out}`);
		console.log(`      trace: ${report.steps.length} ${report.steps.length === 1 ? "step" : "steps"}, ${report.coverage.rules.length} ${report.coverage.rules.length === 1 ? "rule" : "rules"}${witnessLine}${proposalLine}`);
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
