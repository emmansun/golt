// The page talks to the wasm build through three globals and never parses a
// document on its way in or out: the spec and the input are handed over as the
// text the user typed, and the result comes back as text. Anything else would
// discard the two properties this library is about — member order, and the
// literal a number was written with.
"use strict";

(function () {
	const els = {
		spec: document.getElementById("spec"),
		input: document.getElementById("input"),
		output: document.getElementById("output"),
		specNote: document.getElementById("specNote"),
		inputNote: document.getElementById("inputNote"),
		outputNote: document.getElementById("outputNote"),
		status: document.getElementById("status"),
		example: document.getElementById("example"),
		run: document.getElementById("run"),
		share: document.getElementById("share"),
		theme: document.getElementById("theme"),
		view: document.getElementById("view"),
		version: document.getElementById("version")
	};

	const keys = { spec: "golt.spec", input: "golt.input", theme: "golt.theme" };
	const themes = ["auto", "light", "dark"];
	const state = { engine: null, raw: "", view: "tree", gate: 0 };

	// — engine —

	async function fetchEngine() {
		// The build publishes the module twice: gzipped, and as it came out of the
		// compiler. Pages does not compress .wasm on its own, so the gzipped copy
		// is the difference between a 1.4 MB first visit and a 5 MB one; the raw
		// copy is there for browsers without DecompressionStream.
		try {
			const compressed = await fetch("./golt.wasm.gz");
			if (compressed.ok && typeof DecompressionStream === "function" && compressed.body) {
				const stream = compressed.body.pipeThrough(new DecompressionStream("gzip"));
				return await new Response(stream).arrayBuffer();
			}
		} catch (err) {
			console.warn("gzipped module unavailable, falling back to raw:", err);
		}
		const raw = await fetch("./golt.wasm");
		if (!raw.ok) {
			throw new Error("neither golt.wasm.gz nor golt.wasm could be fetched");
		}
		return raw.arrayBuffer();
	}

	async function loadEngine() {
		const started = performance.now();
		const bytes = await fetchEngine();
		const go = new Go();
		let markReady;
		const ready = new Promise((resolve) => { markReady = resolve; });
		globalThis.goltReady = () => markReady();
		const { instance } = await WebAssembly.instantiate(bytes, go.importObject);
		go.run(instance);
		await ready;
		state.engine = { compile: globalThis.goltCompile, run: globalThis.goltRun };
		els.version.textContent = globalThis.goltVersion || "dev";
		els.run.disabled = false;
		const seconds = ((performance.now() - started) / 1000).toFixed(1);
		setStatus("Engine ready in " + seconds + " s. The spec and the document never leave this tab.", "ok");
	}

	// — calling the engine —

	function parse(text) {
		try {
			return JSON.parse(text);
		} catch (err) {
			return { ok: false, error: "the engine answered with something that is not JSON" };
		}
	}

	function runNow() {
		if (!state.engine) return;
		const started = performance.now();
		const reply = parse(state.engine.run(els.spec.value, els.input.value));
		const elapsed = Math.max(1, Math.round(performance.now() - started));
		if (!reply.ok) {
			state.raw = "";
			state.view = "tree";
			render();
			setNote(els.inputNote, reply.error, "error");
			setNote(els.specNote, "");
			setStatus("The transform was refused in " + elapsed + " ms.", "error");
			return;
		}
		state.raw = reply.out;
		render();
		setNote(els.inputNote, "");
		setNote(els.specNote, "Spec loads.", "ok");
		setStatus("Transformed in " + elapsed + " ms.", "ok");
	}

	function validateSoon() {
		clearTimeout(state.gate);
		state.gate = setTimeout(validate, 400);
	}

	function validate() {
		if (!state.engine) return;
		const reply = parse(state.engine.compile(els.spec.value));
		if (reply.ok) {
			setNote(els.specNote, "Spec loads.", "ok");
		} else {
			setNote(els.specNote, reply.error, "error");
		}
	}

	// — rendering —

	function render() {
		els.view.textContent = state.view === "tree" ? "show raw" : "show tree";
		els.output.textContent = "";
		if (!state.raw) {
			return;
		}
		if (state.view === "raw") {
			const pre = document.createElement("pre");
			pre.textContent = state.raw;
			els.output.append(pre);
			els.outputNote.textContent = "Raw output, exactly as the engine encoded it.";
			return;
		}
		els.outputNote.textContent = "Member order is the engine's. Switch to raw for the exact bytes, number literals included.";
		try {
			els.output.append(branch(JSON.parse(state.raw), null, 0));
		} catch (err) {
			// The engine only ever produces valid JSON, so this is a bug in the
			// page rather than in the document; showing the text beats a blank pane.
			const pre = document.createElement("pre");
			pre.textContent = state.raw;
			els.output.append(pre);
		}
	}

	function branch(value, label, depth) {
		if (value === null || typeof value !== "object") {
			return leaf(value, label);
		}
		const list = Array.isArray(value);
		const entries = list ? value.map((item, index) => [String(index), item]) : Object.entries(value);
		const details = document.createElement("details");
		details.open = depth < 2;
		const summary = document.createElement("summary");
		if (label !== null) {
			summary.append(chip("key", label));
		} else {
			summary.append(chip("key", list ? "array" : "object"));
		}
		summary.append(chip("count", list ? entries.length + " items" : entries.length + " members"));
		details.append(summary);
		const body = document.createElement("div");
		body.className = "body";
		for (const [key, item] of entries) {
			body.append(branch(item, key, depth + 1));
		}
		details.append(body);
		return details;
	}

	function leaf(value, label) {
		const line = document.createElement("div");
		line.className = "line";
		if (label !== null) {
			line.append(chip("key", label));
		}
		const kind = value === null ? "null" : typeof value;
		line.append(chip("value " + kind, value === null ? "null" : String(value)));
		return line;
	}

	function chip(className, text) {
		const span = document.createElement("span");
		span.className = className;
		span.textContent = text;
		return span;
	}

	function setNote(element, text, tone) {
		element.textContent = text || "";
		if (tone) {
			element.dataset.tone = tone;
		} else {
			delete element.dataset.tone;
		}
	}

	function setStatus(text, tone) {
		els.status.textContent = text;
		if (tone) {
			els.status.dataset.tone = tone;
		} else {
			delete els.status.dataset.tone;
		}
	}

	// — examples —

	function fillExamples() {
		const placeholder = document.createElement("option");
		placeholder.value = "";
		placeholder.textContent = "— pick one —";
		els.example.append(placeholder);

		const groups = new Map();
		GOLT_EXAMPLES.forEach((example, index) => {
			if (!groups.has(example.group)) {
				const group = document.createElement("optgroup");
				group.label = example.group;
				groups.set(example.group, group);
				els.example.append(group);
			}
			const option = document.createElement("option");
			option.value = String(index);
			option.textContent = example.name;
			groups.get(example.group).append(option);
		});
	}

	function loadExample(index) {
		const example = GOLT_EXAMPLES[index];
		if (!example) return;
		els.example.value = String(index);
		els.spec.value = example.spec;
		els.input.value = example.input;
		setNote(els.specNote, example.note);
		setNote(els.inputNote, "");
		save();
		if (state.engine) {
			runNow();
		}
	}

	// — sharing —

	function base64url(bytes) {
		let binary = "";
		for (const byte of bytes) {
			binary += String.fromCharCode(byte);
		}
		return btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
	}

	function fromBase64url(text) {
		const padded = text.replace(/-/g, "+").replace(/_/g, "/");
		const binary = atob(padded + "=".repeat((4 - (padded.length % 4)) % 4));
		const bytes = new Uint8Array(binary.length);
		for (let index = 0; index < binary.length; index++) {
			bytes[index] = binary.charCodeAt(index);
		}
		return bytes;
	}

	async function pack(text) {
		const bytes = new TextEncoder().encode(text);
		if (typeof CompressionStream !== "function") {
			return "u" + base64url(bytes);
		}
		const stream = new Blob([bytes]).stream().pipeThrough(new CompressionStream("deflate-raw"));
		return "z" + base64url(new Uint8Array(await new Response(stream).arrayBuffer()));
	}

	async function unpack(token) {
		const bytes = fromBase64url(token.slice(1));
		if (token[0] === "u") {
			return new TextDecoder().decode(bytes);
		}
		const stream = new Blob([bytes]).stream().pipeThrough(new DecompressionStream("deflate-raw"));
		return new TextDecoder().decode(await new Response(stream).arrayBuffer());
	}

	async function share() {
		const payload = JSON.stringify({ s: els.spec.value, i: els.input.value });
		history.replaceState(null, "", "#p=" + (await pack(payload)));
		try {
			await navigator.clipboard.writeText(location.href);
			setStatus("Link copied. It carries the spec and the input, and nothing else.", "ok");
		} catch (err) {
			setStatus("The link is in the address bar; copy it from there.", "ok");
		}
	}

	async function restoreFromHash() {
		const match = /^#p=(.+)$/.exec(location.hash);
		if (!match) return false;
		try {
			const payload = JSON.parse(await unpack(match[1]));
			if (typeof payload.s === "string") els.spec.value = payload.s;
			if (typeof payload.i === "string") els.input.value = payload.i;
			return true;
		} catch (err) {
			setStatus("That share link could not be read, so the last local state was loaded instead.", "error");
			return false;
		}
	}

	// — persistence and chrome —

	function save() {
		try {
			localStorage.setItem(keys.spec, els.spec.value);
			localStorage.setItem(keys.input, els.input.value);
		} catch (err) {
			// Private mode refuses the write; the page still works.
		}
	}

	function restore() {
		try {
			if (localStorage.getItem(keys.spec) !== null) els.spec.value = localStorage.getItem(keys.spec);
			if (localStorage.getItem(keys.input) !== null) els.input.value = localStorage.getItem(keys.input);
			const theme = localStorage.getItem(keys.theme);
			if (themes.includes(theme)) document.documentElement.dataset.theme = theme;
		} catch (err) {
			// Nothing stored yet, or storage is unavailable.
		}
	}

	function cycleTheme() {
		const current = document.documentElement.dataset.theme || "auto";
		const next = themes[(themes.indexOf(current) + 1) % themes.length];
		document.documentElement.dataset.theme = next;
		try {
			localStorage.setItem(keys.theme, next);
		} catch (err) {
			// The choice simply does not outlive the tab.
		}
	}

	function indent(event) {
		if (event.key !== "Tab") return;
		event.preventDefault();
		const area = event.target;
		const start = area.selectionStart;
		const end = area.selectionEnd;
		area.value = area.value.slice(0, start) + "  " + area.value.slice(end);
		area.selectionStart = area.selectionEnd = start + 2;
	}

	function wire() {
		els.example.addEventListener("change", () => {
			if (els.example.value === "") return;
			loadExample(Number(els.example.value));
		});
		els.run.addEventListener("click", runNow);
		els.share.addEventListener("click", share);
		els.theme.addEventListener("click", cycleTheme);
		els.view.addEventListener("click", () => {
			state.view = state.view === "tree" ? "raw" : "tree";
			render();
		});

		for (const area of [els.spec, els.input]) {
			area.addEventListener("keydown", indent);
			area.addEventListener("keydown", (event) => {
				if ((event.ctrlKey || event.metaKey) && event.key === "Enter") {
					event.preventDefault();
					runNow();
				}
			});
		}

		els.spec.addEventListener("input", () => {
			validateSoon();
			save();
		});
		els.input.addEventListener("input", save);
	}

	async function start() {
		fillExamples();
		wire();
		restore();
		const shared = await restoreFromHash();
		if (!shared && els.spec.value === "" && GOLT_EXAMPLES.length > 0) {
			els.example.value = "0";
			loadExample(0);
		}
		try {
			await loadEngine();
		} catch (err) {
			setStatus("The engine did not load: " + err.message, "error");
			return;
		}
		validate();
		runNow();
	}

	start();
})();
