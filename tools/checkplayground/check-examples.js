// check-examples.js runs every example the playground ships through the real
// wasm module, so a broken example fails the deploy instead of greeting a
// visitor. Mapping-table examples go through goltCompileTable first, then the
// compiled spec is run and traced like any other. It is a build step, not a
// test of the library: the corpus in testdata/ is what holds the transform
// behaviour.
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

	let failed = 0;
	for (const example of examples) {
		const label = `${example.group} / ${example.name}`;
		let spec = example.spec;
		if (example.mode === "mapping") {
			const table = JSON.parse(globalThis.goltCompileTable(example.spec));
			if (!table.ok) {
				failed++;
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
			failed++;
			console.log(`FAIL  ${label}`);
			console.log(`      ${compiled.error || reply.error || traced.error}`);
			continue;
		}
		const report = JSON.parse(traced.out);
		const steps = JSON.parse(spec).length;
		if (!Array.isArray(report.steps) || report.steps.length !== steps || JSON.stringify(report.output) !== JSON.stringify(JSON.parse(reply.out))) {
			failed++;
			console.log(`FAIL  ${label}`);
			console.log(`      the trace does not agree with the transform (${report.steps ? report.steps.length : "no"} steps in the trace, ${steps} in the spec)`);
			continue;
		}
		console.log(`ok    ${label}`);
		console.log(`      ${reply.out}`);
		console.log(`      trace: ${report.steps.length} ${report.steps.length === 1 ? "step" : "steps"}, ${report.coverage.rules.length} ${report.coverage.rules.length === 1 ? "rule" : "rules"}`);
	}
	console.log(`\n${examples.length - failed} of ${examples.length} examples run`);
	process.exit(failed === 0 ? 0 : 1);
})().catch((err) => {
	console.error("check failed:", err);
	process.exit(1);
});
