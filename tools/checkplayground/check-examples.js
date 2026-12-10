// check-examples.js runs every example the playground ships through the real
// wasm module, so a broken example fails the deploy instead of greeting a
// visitor. It is a build step, not a test of the library: the corpus in
// testdata/ is what holds the transform behaviour.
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
		const compiled = JSON.parse(globalThis.goltCompile(example.spec));
		const reply = JSON.parse(globalThis.goltRun(example.spec, example.input));
		if (!compiled.ok || !reply.ok) {
			failed++;
			console.log(`FAIL  ${label}`);
			console.log(`      ${compiled.error || reply.error}`);
			continue;
		}
		console.log(`ok    ${label}`);
		console.log(`      ${reply.out}`);
	}
	console.log(`\n${examples.length - failed} of ${examples.length} examples run`);
	process.exit(failed === 0 ? 0 : 1);
})().catch((err) => {
	console.error("check failed:", err);
	process.exit(1);
});
