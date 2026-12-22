// The page talks to the wasm build through its exported globals and never
// parses a document on its way in or out: the spec, a mapping table and the
// input are handed over as the text the user typed, and the result comes back
// as text. Anything else would discard the two properties this library is
// about — member order, and the literal a number was written with.
"use strict";

(function () {
	const els = {
		mode: document.getElementById("mode"),
		spec: document.getElementById("spec"),
		input: document.getElementById("input"),
		output: document.getElementById("output"),
		specTitle: document.getElementById("specTitle"),
		specHint: document.getElementById("specHint"),
		specNote: document.getElementById("specNote"),
		inputNote: document.getElementById("inputNote"),
		outputNote: document.getElementById("outputNote"),
		status: document.getElementById("status"),
		example: document.getElementById("example"),
		run: document.getElementById("run"),
		share: document.getElementById("share"),
		exportButton: document.getElementById("exportWorkspace"),
		importButton: document.getElementById("importWorkspace"),
		importFile: document.getElementById("importFile"),
		theme: document.getElementById("theme"),
		view: document.getElementById("view"),
		copy: document.getElementById("copy"),
		formatSpec: document.getElementById("formatSpec"),
		compactSpec: document.getElementById("compactSpec"),
		formatInput: document.getElementById("formatInput"),
		compactInput: document.getElementById("compactInput"),
		tabOutput: document.getElementById("tabOutput"),
		tabTrace: document.getElementById("tabTrace"),
		tabReview: document.getElementById("tabReview"),
		tabOptimize: document.getElementById("tabOptimize"),
		tabLift: document.getElementById("tabLift"),
		tabFixtures: document.getElementById("tabFixtures"),
		tabExplain: document.getElementById("tabExplain"),
		tabGraph: document.getElementById("tabGraph"),
		tabDiff: document.getElementById("tabDiff"),
		tabSpec: document.getElementById("tabSpec"),
		version: document.getElementById("version")
	};

	const keys = {
		spec: "golt.spec",
		input: "golt.input",
		mode: "golt.mode",
		theme: "golt.theme",
		baseline: "golt.baseline",
		fixtures: "golt.fixtures"
	};
	const themes = ["auto", "light", "dark"];
	const modes = ["spec", "mapping"];
	const graphKindOrder = ["input", "rule", "lookup", "template", "output"];
	const graphEdgeOrder = ["reads", "writes", "lookup", "reverseOf", "expands", "fills"];
	const graphFormats = ["diagram", "mermaid", "dot"];
	const state = {
		engine: null,
		raw: "",
		spec: "",
		specError: "",
		report: null,
		traceRaw: "",
		explainRaw: "",
		diffRaw: "",
		diffStale: false,
		optimizeRaw: "",
		liftRaw: "",
		proposalStale: false,
		graphReport: null,
		graphFormat: "diagram",
		graphKinds: { input: true, rule: true, lookup: true, template: true, output: true },
		graphSelected: "",
		view: "tree",
		tab: "output",
		gate: 0,
		baseline: "",
		fixtures: [],
		runs: null,
		review: emptyReview()
	};
	let pendingGraphFocus = "";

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
		state.engine = {
			compile: globalThis.goltCompile,
			run: globalThis.goltRun,
			compileTable: globalThis.goltCompileTable,
			trace: globalThis.goltTrace,
			lintSpec: globalThis.goltLintSpec,
			lintTable: globalThis.goltLintTable,
			witnesses: globalThis.goltWitnesses,
			affectedFixtures: globalThis.goltAffectedFixtures,
			explain: globalThis.goltExplain,
			graph: globalThis.goltGraph,
			diff: globalThis.goltDiff,
			fixtureRun: globalThis.goltFixtureRun,
			fixtureWitnesses: globalThis.goltFixtureWitnesses,
			fixtureAffected: globalThis.goltFixtureAffected,
			verify: globalThis.goltVerify,
			optimize: globalThis.goltOptimize,
			lift: globalThis.goltLift
		};
		els.version.textContent = globalThis.goltVersion || "dev";
		els.run.disabled = false;
		const seconds = ((performance.now() - started) / 1000).toFixed(1);
		setStatus("Engine ready in " + seconds + " s. The spec and the document never leave this tab.", "ok");
	}

	// — calling the engine —

	function mode() {
		return els.mode.value === "mapping" ? "mapping" : "spec";
	}

	function applyMode() {
		const mapping = mode() === "mapping";
		els.specTitle.textContent = mapping ? "Mapping table" : "Spec";
		els.specHint.textContent = mapping ? "rules: from / to, fn, args, default, drop" : "a chainr: an array of operations";
		els.spec.setAttribute("aria-label", mapping ? "mapping table" : "chainr spec");
		els.tabSpec.hidden = !mapping;
		els.tabExplain.hidden = !mapping;
		els.tabGraph.hidden = !mapping;
		els.tabDiff.hidden = !mapping;
		els.tabOptimize.hidden = mapping;
		els.tabLift.hidden = mapping;
		if (!mapping && (state.tab === "spec" || state.tab === "explain" || state.tab === "graph" || state.tab === "diff")) {
			state.tab = "output";
		}
		if (mapping && (state.tab === "optimize" || state.tab === "lift")) {
			state.tab = "output";
		}
		renderTabs();
	}

	function parse(text) {
		try {
			return JSON.parse(text);
		} catch (err) {
			return { ok: false, error: "the engine answered with something that is not JSON" };
		}
	}

	function elapsedSince(started) {
		return Math.max(1, Math.round(performance.now() - started));
	}

	function runNow() {
		if (!state.engine) return;
		clearTimeout(state.gate);
		state.diffStale = false;
		state.proposalStale = false;
		const started = performance.now();
		let specText = els.spec.value;
		const table = mode() === "mapping";
		state.raw = "";
		state.spec = "";
		state.specError = "";
		state.report = null;
		state.traceRaw = "";
		state.review = emptyReview();
		if (table) {
			const compiled = parse(state.engine.compileTable(specText));
			if (!compiled.ok) {
				state.specError = compiled.error;
				computeReview(true, compiled.error, true, "");
				render();
				setNote(els.inputNote, "");
				setNote(els.specNote, compiled.error, "error");
				setStatus("The table was refused in " + elapsedSince(started) + " ms.", "error");
				return;
			}
			state.spec = compiled.out;
			specText = compiled.out;
		}
		computeReview(table, "", true, specText);
		const reply = parse(state.engine.run(specText, els.input.value));
		if (!reply.ok) {
			state.view = "tree";
			render();
			setNote(els.inputNote, reply.error, "error");
			setNote(els.specNote, table ? "Table compiles." : "");
			setStatus("The transform was refused in " + elapsedSince(started) + " ms.", "error");
			return;
		}
		const traced = parse(state.engine.trace(specText, els.input.value));
		state.traceRaw = traced.ok ? traced.out : "";
		if (traced.ok) {
			try {
				state.report = JSON.parse(traced.out);
			} catch (err) {
				state.report = null;
			}
		}
		state.raw = reply.out;
		render();
		setNote(els.inputNote, "");
		setNote(els.specNote, table ? "Table compiles." : "Spec loads.", "ok");
		setStatus("Transformed and traced in " + elapsedSince(started) + " ms.", "ok");
	}

	// The Review tab is computed from the same replies the other views use, so
	// it never runs a rule the rest of the page would refuse. Witnesses and
	// affected fixtures need a mapping table that compiles; a chainr spec only
	// gets lint findings.
	function emptyReview() {
		return { lint: null, witnesses: null, affected: null, tableError: "" };
	}

	// The review calls answer like the rest of the engine: a string reply whose
	// out member is the encoded report. Parse both layers here so the renderers
	// only deal with a report or a refusal.
	function engineReport(text) {
		const reply = parse(text);
		if (!reply.ok) return reply;
		try {
			reply.report = JSON.parse(reply.out);
		} catch (err) {
			return { ok: false, error: "the engine answered with something that is not JSON" };
		}
		return reply;
	}

	// The input pane counts as a fixture named "input" while it holds JSON, so
	// the review tabs see it the same way the rest of the page sees it. Saved
	// fixtures are added beside it; the batch run replays the saved list only.
	const inputFixture = "input";

	function fixturePayload(includeInput) {
		const list = [];
		if (includeInput && els.input.value.trim() !== "") {
			list.push({ name: inputFixture, input: els.input.value });
		}
		for (const fixture of state.fixtures) {
			list.push({ name: fixture.name, input: fixture.input });
		}
		return JSON.stringify(list);
	}

	// The single-input exports stay as a fallback for a tab that still holds an
	// older wasm build; the fixture list needs the newer exports.
	function witnessReport() {
		if (typeof state.engine.fixtureWitnesses === "function") {
			return engineReport(state.engine.fixtureWitnesses(els.spec.value, fixturePayload(true)));
		}
		return engineReport(state.engine.witnesses(els.spec.value, els.input.value));
	}

	function affectedReport(before) {
		if (typeof state.engine.fixtureAffected === "function") {
			return engineReport(state.engine.fixtureAffected(before, els.spec.value, fixturePayload(true)));
		}
		return engineReport(state.engine.affectedFixtures(before, els.spec.value, els.input.value));
	}

	function computeReview(table, tableError, full, specText) {
		const review = emptyReview();
		state.review = review;
		state.runs = null;
		if (!state.engine || typeof state.engine.lintTable !== "function") return;
		review.lint = engineReport(table ? state.engine.lintTable(els.spec.value) : state.engine.lintSpec(els.spec.value));
		if (!full) return;
		review.tableError = tableError;
		if (tableError === "" && typeof state.engine.fixtureRun === "function") {
			state.runs = engineReport(state.engine.fixtureRun(specText, fixturePayload(false)));
		}
		if (!table || tableError !== "") return;
		review.witnesses = witnessReport();
		if (state.baseline !== "") {
			review.affected = affectedReport(state.baseline);
		}
	}

	function validateSoon() {
		clearTimeout(state.gate);
		// The debounce keeps heavy review work off every keystroke, but a stale
		// diff must not stay on screen or in the copy buffer while the spec or
		// input has already changed. Replace it with a pending note until validate runs.
		if (state.tab === "diff" && state.baseline !== "") {
			state.diffStale = true;
			state.diffRaw = "";
			render();
		}
		// The Optimize and Lift tabs show a report computed from the spec and
		// the fixtures, so an edit makes the shown report stale until validate
		// runs. Drop the report and show the pending state meanwhile.
		if (state.tab === "optimize" || state.tab === "lift") {
			state.proposalStale = true;
			state.optimizeRaw = "";
			state.liftRaw = "";
			render();
		}
		// The compiled spec is derived from the table, so it is stale as soon
		// as the table changes, whichever tab is open; drop the old text and
		// the old error so switching to Compiled spec shows the pending state
		// instead of either one while validate waits.
		if (mode() === "mapping") {
			state.spec = "";
			state.specError = "";
			if (state.tab === "spec") render();
		}
		state.gate = setTimeout(validate, 400);
	}

	function validate() {
		if (!state.engine) return;
		state.diffStale = false;
		state.proposalStale = false;
		const table = mode() === "mapping";
		const full = state.tab === "review" || state.tab === "fixtures" || state.tab === "diff";
		// The explain and graph views read the current table on every render, so a
		// table edit while either is open needs a render just like review and
		// fixtures.
		const visible = full || state.tab === "explain" || state.tab === "graph" || state.tab === "spec" || state.tab === "optimize" || state.tab === "lift";
		if (table) {
			const reply = parse(state.engine.compileTable(els.spec.value));
			if (!reply.ok) {
				state.spec = "";
				state.specError = reply.error;
				computeReview(true, reply.error, full, "");
				setNote(els.specNote, reply.error, "error");
				if (visible) render();
				return;
			}
			state.spec = reply.out;
			state.specError = "";
			let count = "";
			try {
				const steps = JSON.parse(reply.out);
				count = " (" + steps.length + (steps.length === 1 ? " step" : " steps") + ")";
			} catch (err) {
				// The compiler only ever answers with a JSON array; showing the
				// note without a count beats hiding a successful compile.
			}
			computeReview(true, "", full, reply.out);
			setNote(els.specNote, "Table compiles" + count + ".", "ok");
			if (visible) render();
			return;
		}
		const reply = parse(state.engine.compile(els.spec.value));
		state.specError = "";
		computeReview(false, "", full, els.spec.value);
		if (reply.ok) {
			setNote(els.specNote, "Spec loads.", "ok");
		} else {
			setNote(els.specNote, reply.error, "error");
		}
		if (visible) render();
	}

	// — rendering —

	function renderTabs() {
		els.tabOutput.setAttribute("aria-pressed", String(state.tab === "output"));
		els.tabTrace.setAttribute("aria-pressed", String(state.tab === "trace"));
		els.tabReview.setAttribute("aria-pressed", String(state.tab === "review"));
		els.tabOptimize.setAttribute("aria-pressed", String(state.tab === "optimize"));
		els.tabLift.setAttribute("aria-pressed", String(state.tab === "lift"));
		els.tabFixtures.setAttribute("aria-pressed", String(state.tab === "fixtures"));
		els.tabExplain.setAttribute("aria-pressed", String(state.tab === "explain"));
		els.tabGraph.setAttribute("aria-pressed", String(state.tab === "graph"));
		els.tabDiff.setAttribute("aria-pressed", String(state.tab === "diff"));
		els.tabSpec.setAttribute("aria-pressed", String(state.tab === "spec"));
		els.view.hidden = state.tab !== "output";
		els.view.textContent = state.view === "tree" ? "show raw" : "show tree";
		els.copy.hidden = state.tab === "review" || state.tab === "fixtures" || (state.tab === "graph" && state.graphFormat === "diagram");
	}

	function render() {
		renderTabs();
		els.output.textContent = "";
		if (state.tab === "trace") {
			renderTrace();
			return;
		}
		if (state.tab === "review") {
			renderReview();
			return;
		}
		if (state.tab === "optimize") {
			renderOptimize();
			return;
		}
		if (state.tab === "lift") {
			renderLift();
			return;
		}
		if (state.tab === "fixtures") {
			renderFixtures();
			return;
		}
		if (state.tab === "explain") {
			renderExplain();
			return;
		}
		if (state.tab === "graph") {
			renderGraph();
			return;
		}
		if (state.tab === "diff") {
			renderDiff();
			return;
		}
		if (state.tab === "spec") {
			if (state.spec === "") {
				if (state.specError !== "") {
					els.outputNote.textContent = "The table did not compile, so there is no spec to show.";
					els.output.append(gapLine("Table did not compile: " + state.specError, "error"));
					return;
				}
				els.outputNote.textContent = "The compiled spec appears once the table compiles.";
				els.output.append(gapLine("Waiting for the table to compile.", ""));
				return;
			}
			els.outputNote.textContent = "The chainr spec the table compiles to. Copy it into Spec mode to edit it by hand.";
			const pre = document.createElement("pre");
			pre.textContent = state.spec;
			els.output.append(pre);
			return;
		}
		if (!state.raw) {
			els.outputNote.textContent = "";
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

	function renderTrace() {
		const report = state.report;
		if (!report) {
			els.outputNote.textContent = "";
			const pre = document.createElement("pre");
			pre.textContent = "No trace yet.";
			els.output.append(pre);
			return;
		}
		els.outputNote.textContent = "Each step's changes, the writes of every rule, and the input leaves no rule claimed.";
		const wrap = document.createElement("div");
		wrap.className = "trace";

		let writes = 0;
		let unresolved = 0;
		for (const step of report.steps) {
			writes += (step.writes || []).length;
			unresolved += (step.unresolved || []).length;
		}
		const stats = document.createElement("div");
		stats.className = "stats";
		stats.append(
			chip("stat", report.steps.length + (report.steps.length === 1 ? " step" : " steps")),
			chip("stat", writes + (writes === 1 ? " write" : " writes")),
			chip(unresolved > 0 ? "stat warn" : "stat", unresolved + " unresolved")
		);
		wrap.append(stats);

		const gaps = document.createElement("div");
		gaps.className = "gaps";
		const unmatched = report.coverage.unmatchedInput;
		if (unmatched === null) {
			gaps.append(gapLine("unmatched input: not measured — the first step does not report rules.", ""));
		} else if (unmatched.length === 0) {
			gaps.append(gapLine("unmatched input: none — every leaf was claimed.", "ok"));
		} else {
			gaps.append(gapLine("unmatched input (" + unmatched.length + "):", "warn"));
			const list = document.createElement("ul");
			for (const path of unmatched) {
				const item = document.createElement("li");
				item.textContent = path;
				list.append(item);
			}
			gaps.append(list);
		}
		const unused = report.coverage.rules.filter((rule) => rule.matches === 0);
		if (unused.length === 0) {
			gaps.append(gapLine("unused rules: none.", "ok"));
		} else {
			gaps.append(gapLine("unused rules (" + unused.length + "):", "warn"));
			const list = document.createElement("ul");
			for (const rule of unused) {
				const item = document.createElement("li");
				item.textContent = "step " + rule.step + " " + rule.operation + " " + rule.rule;
				list.append(item);
			}
			gaps.append(list);
		}
		wrap.append(gaps);

		if (report.coverage.rules.length > 0) {
			wrap.append(heading("Rules"));
			const table = document.createElement("table");
			table.className = "rules";
			const head = document.createElement("tr");
			for (const name of ["step", "operation", "rule", "matches", "writes", "unresolved"]) {
				const cell = document.createElement("th");
				cell.textContent = name;
				head.append(cell);
			}
			table.append(head);
			for (const rule of report.coverage.rules) {
				const row = document.createElement("tr");
				if (rule.matches === 0) {
					row.className = "unused";
				} else if (rule.unresolved > 0) {
					row.className = "unresolved";
				}
				for (const value of [rule.step, rule.operation, rule.rule, rule.matches, rule.writes, rule.unresolved]) {
					const cell = document.createElement("td");
					cell.textContent = String(value);
					row.append(cell);
				}
				table.append(row);
			}
			wrap.append(table);
		}

		if (report.steps.length > 0) {
			wrap.append(heading("Steps"));
		}
		report.steps.forEach((step, index) => {
			const details = document.createElement("details");
			details.className = "step";
			details.open = index === 0;
			const summary = document.createElement("summary");
			summary.append(chip("count", "step " + step.index), chip("operation", step.operation));
			summary.append(chip("count", step.changes.length + (step.changes.length === 1 ? " change" : " changes")));
			const writeCount = (step.writes || []).length;
			if (writeCount > 0) {
				summary.append(chip("count", writeCount + (writeCount === 1 ? " write" : " writes")));
			}
			if ((step.unresolved || []).length > 0) {
				summary.append(chip("count warn", step.unresolved.length + " unresolved"));
			}
			details.append(summary);

			const body = document.createElement("div");
			body.className = "body";
			for (const change of step.changes) {
				const line = document.createElement("div");
				line.className = "line";
				line.append(chip("path", change.path), chip("kind " + change.kind, change.kind));
				const delta = document.createElement("span");
				delta.className = "delta";
				if (change.kind === "added") {
					delta.textContent = "+ " + compact(change.after);
				} else if (change.kind === "removed") {
					delta.textContent = "− " + compact(change.before);
				} else {
					delta.textContent = compact(change.before) + " → " + compact(change.after);
				}
				line.append(delta);
				body.append(line);
			}
			if (writeCount > 0) {
				body.append(subheading("writes"));
				for (const write of step.writes) {
					const line = document.createElement("div");
					line.className = "line";
					line.append(chip("path", write.rule));
					const delta = document.createElement("span");
					delta.className = "delta";
					delta.textContent = write.from ? write.from + " → " + write.to : "→ " + write.to;
					line.append(delta);
					body.append(line);
				}
			}
			if ((step.unresolved || []).length > 0) {
				body.append(subheading("unresolved"));
				for (const item of step.unresolved) {
					const line = document.createElement("div");
					line.className = "line";
					line.append(chip("path", item.rule), chip("kind changed", "unresolved"));
					const delta = document.createElement("span");
					delta.className = "delta";
					delta.textContent = item.from + " could not be placed";
					line.append(delta);
					body.append(line);
				}
			}
			details.append(body);
			wrap.append(details);
		});
		els.output.append(wrap);
	}

	// — review view —

	function renderReview() {
		const review = state.review;
		els.outputNote.textContent = "Lint, witness candidates and affected fixtures come from the same engine that runs the transform; nothing leaves this tab.";
		const wrap = document.createElement("div");
		wrap.className = "review";
		if (!review || !review.lint) {
			const pre = document.createElement("pre");
			pre.textContent = "No review yet.";
			wrap.append(pre);
			els.output.append(wrap);
			return;
		}
		appendLint(wrap, review);
		appendWitnesses(wrap, review);
		appendAffected(wrap, review);
		els.output.append(wrap);
	}

	function appendLint(wrap, review) {
		wrap.append(heading("Lint findings"));
		const reply = review.lint;
		if (!reply.ok) {
			wrap.append(gapLine(reply.error, "warn"));
			return;
		}
		const report = reply.report;
		const findings = report.findings || [];
		const duplicates = report.duplicates || [];
		const errors = findings.filter((finding) => finding.severity === "error").length;
		const warnings = findings.length - errors;
		wrap.append(statRow(
			chip(errors > 0 ? "stat error" : "stat", errors + (errors === 1 ? " error" : " errors")),
			chip(warnings > 0 ? "stat warn" : "stat", warnings + (warnings === 1 ? " warning" : " warnings")),
			chip(duplicates.length > 0 ? "stat warn" : "stat", duplicates.length + (duplicates.length === 1 ? " duplicate group" : " duplicate groups"))
		));
		if (findings.length === 0 && duplicates.length === 0) {
			wrap.append(gapLine("No lint findings.", "ok"));
			return;
		}
		for (const finding of findings) {
			const block = document.createElement("div");
			block.className = "finding";
			const line = document.createElement("div");
			line.className = "line";
			line.append(
				chip("stat " + (finding.severity === "error" ? "error" : "warn"), finding.severity),
				chip("kind", finding.code),
				chip("delta", finding.message)
			);
			block.append(line);
			const where = finding.source ? finding.source + ":" + finding.path : finding.path;
			if (where) {
				const location = document.createElement("div");
				location.className = "line";
				location.append(chip("path", where));
				block.append(location);
			}
			for (const suggestion of finding.suggestions || []) {
				const row = document.createElement("div");
				row.className = "line";
				row.append(chip("count", "suggestion"), chip("delta", suggestion.message + (suggestion.path ? " at " + suggestion.path : "")));
				block.append(row);
			}
			wrap.append(block);
		}
		if (duplicates.length > 0) {
			wrap.append(subheading("duplicate subtrees"));
			for (const duplicate of duplicates) {
				const line = document.createElement("div");
				line.className = "line";
				line.append(chip("kind", duplicate.kind), chip("count", duplicate.size + " bytes"));
				if (duplicate.intentional) {
					line.append(chip("count", "intentional"));
				}
				const paths = (duplicate.paths || []).map((location) => (location.source ? location.source + ":" + location.path : location.path));
				line.append(chip("delta", paths.join(" = ")));
				wrap.append(line);
			}
		}
	}

	function statRow(...chips) {
		const row = document.createElement("div");
		row.className = "stats";
		row.append(...chips);
		return row;
	}

	function appendWitnesses(wrap, review) {
		wrap.append(heading("Witness candidates"));
		if (mode() !== "mapping") {
			wrap.append(gapLine("Witness candidates need a mapping table; switch Rules to Mapping table to see them.", ""));
			return;
		}
		if (review.tableError !== "") {
			wrap.append(gapLine("The table does not compile yet, so there are no witnesses.", "warn"));
			return;
		}
		const reply = review.witnesses;
		if (!reply) {
			wrap.append(gapLine("No witness report yet.", ""));
			return;
		}
		if (!reply.ok) {
			wrap.append(gapLine(reply.error, "warn"));
			return;
		}
		const witnesses = reply.report.witnesses || [];
		const gaps = reply.report.gaps || [];
		const hasFixture = els.input.value.trim() !== "" || state.fixtures.length > 0;
		wrap.append(statRow(
			chip(witnesses.length > 0 ? "stat warn" : "stat", witnesses.length + (witnesses.length === 1 ? " witness" : " witnesses")),
			chip(gaps.length > 0 ? "stat warn" : "stat", gaps.length + " without witness")
		));
		if (!hasFixture) {
			wrap.append(gapLine("The Input pane and the fixture list are empty, so every reachable rule and lookup entry is a candidate.", ""));
		}
		if (witnesses.length === 0 && gaps.length === 0) {
			wrap.append(gapLine(hasFixture ? "No coverage gaps — the input and fixtures cover every reachable rule and lookup entry." : "No coverage gaps.", "ok"));
			return;
		}
		for (const witness of witnesses) {
			const line = document.createElement("div");
			line.className = "line";
			line.append(chip("kind", witnessTarget(witness)), chip("delta", compact(witness.input)));
			const use = document.createElement("button");
			use.type = "button";
			use.className = "link";
			use.textContent = "use as input";
			use.addEventListener("click", () => useWitness(witness.input));
			line.append(use, linkButton("save as fixture", () => saveWitnessAsFixture(witness.input)));
			wrap.append(line);
		}
		if (gaps.length > 0) {
			wrap.append(subheading("without a witness"));
			const list = document.createElement("ul");
			for (const gap of gaps) {
				const item = document.createElement("li");
				item.textContent = witnessTarget(gap) + " — " + gap.reason;
				list.append(item);
			}
			wrap.append(list);
		}
	}

	function witnessTarget(target) {
		if (target.kind === "table-entry") {
			return 'entry "' + target.table + '" "' + target.entry + '"';
		}
		return "rule " + target.rule;
	}

	function useWitness(input) {
		els.input.value = JSON.stringify(input, null, 2);
		save();
		runNow();
		setStatus("Witness input loaded into the Input pane and run again.", "ok");
	}

	function appendAffected(wrap, review) {
		wrap.append(heading("Affected fixtures"));
		if (mode() !== "mapping") {
			wrap.append(gapLine("Affected fixtures need a mapping table; pin a baseline to compare changes.", ""));
			return;
		}
		const actions = document.createElement("div");
		actions.className = "line actions";
		if (state.baseline === "") {
			wrap.append(gapLine("Pin the current table as the before snapshot, then edit the table to see which rules and entries changed and whether the input still gives the same output.", ""));
			if (review.tableError !== "") {
				wrap.append(gapLine("The table does not compile yet, so it cannot be pinned.", "warn"));
				return;
			}
			actions.append(actionButton("Pin current table as baseline", pinBaseline));
			wrap.append(actions);
			return;
		}
		const preview = document.createElement("details");
		preview.className = "baseline";
		const summary = document.createElement("summary");
		summary.append(chip("count", "baseline pinned"), chip("count", state.baseline.length + " characters"));
		preview.append(summary);
		const pre = document.createElement("pre");
		pre.textContent = state.baseline;
		preview.append(pre);
		wrap.append(preview);
		if (review.tableError !== "") {
			actions.append(actionButton("Clear baseline", clearBaseline));
			wrap.append(actions);
			wrap.append(gapLine("The table does not compile yet, so it cannot be compared with the baseline.", "warn"));
			return;
		}
		actions.append(
			actionButton("Re-pin to current table", pinBaseline),
			actionButton("Clear baseline", clearBaseline)
		);
		wrap.append(actions);
		appendAffectedList(wrap, review.affected);
	}

	function appendAffectedList(wrap, reply) {
		if (!reply) {
			wrap.append(gapLine("No comparison yet.", ""));
			return;
		}
		if (!reply.ok) {
			wrap.append(gapLine(reply.error, "warn"));
			return;
		}
		const report = reply.report;
		const fixtures = report.fixtures || [];
		const changed = fixtures.filter((fixture) => fixture.status === "changed").length;
		const candidates = fixtures.filter((fixture) => fixture.status === "candidate").length;
		wrap.append(statRow(
			chip(report.equal ? "stat" : "stat warn", report.equal ? "tables equal" : "tables differ"),
			chip(changed > 0 ? "stat error" : "stat", changed + " changed"),
			chip(candidates > 0 ? "stat warn" : "stat", candidates + " candidate" + (candidates === 1 ? "" : "s"))
		));
		if (fixtures.length === 0) {
			wrap.append(gapLine("Enter an Input document or save a fixture to replay it against both tables.", ""));
			return;
		}
		for (const fixture of fixtures) {
			const line = document.createElement("div");
			line.className = "line";
			line.append(chip("path", fixture.name), chip("kind status-" + fixture.status, fixture.status));
			const reasons = (fixture.matches || []).map(matchText);
			const untouched = fixture.status === "changed" ? "output differs; no traced rule or lookup entry reported" : "no changed rule or lookup entry touched";
			line.append(chip("delta", reasons.length > 0 ? reasons.join(", ") : untouched));
			wrap.append(line);
		}
	}

	// — diff view —

	function diffStatusChip(status) {
		return chip("kind " + status, status);
	}

	function diffChangeLine(change) {
		const line = document.createElement("div");
		line.className = "line";
		line.append(chip("count", change.field), chip("delta", change.before + " → " + change.after));
		return line;
	}

	function appendDiffOptions(wrap, report) {
		if (!report.optionsChanged) return;
		wrap.append(heading("Options"));
		const before = report.beforeOptions || {};
		const after = report.afterOptions || {};
		if (before.mode !== after.mode) {
			wrap.append(explainedLine("mode", '"' + before.mode + '" → "' + after.mode + '"'));
		}
		if (Boolean(before.dedupe) !== Boolean(after.dedupe)) {
			wrap.append(explainedLine("dedupe", String(Boolean(before.dedupe)) + " → " + String(Boolean(after.dedupe))));
		}
	}

	function appendDiffRules(wrap, rules) {
		if (rules.length === 0) return;
		wrap.append(heading("Rules"));
		for (const rule of rules) {
			const line = document.createElement("div");
			line.className = "line";
			line.append(diffStatusChip(rule.status));
			if (rule.status === "added") {
				line.append(chip("count", "rule " + rule.afterIndex));
			} else if (rule.status === "removed") {
				line.append(chip("count", "rule " + rule.beforeIndex));
			} else {
				line.append(chip("count", "rule " + rule.beforeIndex + " → " + rule.afterIndex));
			}
			const summary = rule.status === "removed" ? rule.beforeSummary : rule.afterSummary;
			if (summary) line.append(chip("delta", summary));
			wrap.append(line);
			for (const change of rule.changes || []) {
				wrap.append(diffChangeLine(change));
			}
		}
	}

	function appendDiffLookups(wrap, lookups) {
		if (lookups.length === 0) return;
		wrap.append(heading("Lookups"));
		for (const lookup of lookups) {
			const line = document.createElement("div");
			line.className = "line";
			line.append(diffStatusChip(lookup.status), chip("path", lookup.name));
			if (lookup.orderChanged) line.append(chip("count", "entry order changed"));
			wrap.append(line);
			for (const change of lookup.changes || []) {
				wrap.append(diffChangeLine(change));
			}
			for (const entry of lookup.entries || []) {
				const row = document.createElement("div");
				row.className = "line";
				row.append(diffStatusChip(entry.status));
				if (entry.status === "added") {
					row.append(chip("path", entry.key), chip("delta", "= " + entry.after));
				} else if (entry.status === "removed") {
					row.append(chip("path", entry.key), chip("delta", "= " + entry.before));
				} else if (entry.status === "renamed") {
					row.append(chip("path", entry.key + " → " + entry.newKey), chip("delta", "= " + entry.after));
				} else {
					row.append(chip("path", entry.key), chip("delta", entry.before + " → " + entry.after));
				}
				wrap.append(row);
			}
		}
	}

	function appendDiffTemplates(wrap, templates) {
		if (templates.length === 0) return;
		wrap.append(heading("Templates"));
		for (const template of templates) {
			const line = document.createElement("div");
			line.className = "line";
			line.append(diffStatusChip(template.status), chip("path", template.name));
			wrap.append(line);
			for (const change of template.changes || []) {
				if (change.field === "rules") continue;
				wrap.append(diffChangeLine(change));
			}
			const before = template.beforeText || "";
			const after = template.afterText || "";
			if (before === "" && after === "") continue;
			const details = document.createElement("details");
			details.className = "template";
			const summary = document.createElement("summary");
			summary.append(chip("count", before !== "" && after !== "" ? "before and after" : before !== "" ? "before" : "after"));
			details.append(summary);
			if (before !== "") details.append(textBlock("before", before));
			if (after !== "") details.append(textBlock("after", after));
			wrap.append(details);
		}
	}

	function appendDiffChain(wrap, chain) {
		wrap.append(heading("Compiled chain"));
		const beforeSteps = chain.beforeSteps || [];
		const afterSteps = chain.afterSteps || [];
		if (!chain.specChanged) {
			wrap.append(gapLine("The compiled spec is unchanged (" + afterSteps.length + (afterSteps.length === 1 ? " step" : " steps") + ", hash " + (chain.afterHash || "") + ").", ""));
			return;
		}
		wrap.append(statRow(
			chip("stat warn", "spec changed"),
			chip("stat warn", chain.generatedOnly ? "generated only" : "business changes"),
			chip("stat", beforeSteps.length + " → " + afterSteps.length + " steps")
		));
		wrap.append(explainedLine("before", beforeSteps.join(" → ")));
		wrap.append(explainedLine("after", afterSteps.join(" → ")));
		wrap.append(explainedLine("hash", (chain.beforeHash || "") + " → " + (chain.afterHash || "")));
	}

	function renderDiff() {
		const wrap = document.createElement("div");
		wrap.className = "diff";
		if (mode() !== "mapping") {
			state.diffRaw = "";
			els.outputNote.textContent = "The Diff view needs a mapping table.";
			wrap.append(gapLine("Switch Rules to Mapping table to compare it with a pinned baseline.", ""));
			els.output.append(wrap);
			return;
		}
		if (!state.engine || typeof state.engine.diff !== "function") {
			state.diffRaw = "";
			els.outputNote.textContent = "This engine build has no diff export.";
			wrap.append(gapLine("No table diff is available from this engine build.", "warn"));
			els.output.append(wrap);
			return;
		}
		els.outputNote.textContent = "Compare the pinned baseline with the current table by rule, lookup, template, option and compiled chain. Rule numbers match Explain and Review.";
		if (state.diffStale) {
			state.diffRaw = "";
			els.outputNote.textContent = "The spec or input changed. The diff refreshes once typing pauses.";
			wrap.append(gapLine("Waiting for the edits to settle before comparing the table with the pinned baseline.", ""));
			els.output.append(wrap);
			return;
		}
		if (state.baseline === "") {
			state.diffRaw = "";
			wrap.append(gapLine("Pin the current table as the baseline, then edit the table to see what changed and which fixtures are affected.", ""));
			if (state.review.tableError !== "") {
				wrap.append(gapLine("The table does not compile yet, so it cannot be pinned.", "warn"));
				els.output.append(wrap);
				return;
			}
			const actions = document.createElement("div");
			actions.className = "line actions";
			actions.append(actionButton("Pin current table as baseline", pinBaseline));
			wrap.append(actions);
			els.output.append(wrap);
			return;
		}
		const preview = document.createElement("details");
		preview.className = "baseline";
		const summary = document.createElement("summary");
		summary.append(chip("count", "baseline pinned"), chip("count", state.baseline.length + " characters"));
		preview.append(summary);
		const pre = document.createElement("pre");
		pre.textContent = state.baseline;
		preview.append(pre);
		wrap.append(preview);
		const actions = document.createElement("div");
		actions.className = "line actions";
		if (state.review.tableError !== "") {
			actions.append(actionButton("Clear baseline", clearBaseline));
			wrap.append(actions);
			state.diffRaw = "";
			wrap.append(gapLine("The table does not compile yet, so it cannot be compared with the baseline.", "warn"));
			els.output.append(wrap);
			return;
		}
		actions.append(actionButton("Re-pin to current table", pinBaseline), actionButton("Clear baseline", clearBaseline));
		wrap.append(actions);
		const reply = engineReport(state.engine.diff(state.baseline, els.spec.value));
		state.diffRaw = reply.ok ? reply.out : "";
		if (!reply.ok) {
			wrap.append(gapLine(reply.error, "warn"));
			els.output.append(wrap);
			return;
		}
		const report = reply.report;
		const rules = report.rules || [];
		const lookups = report.lookups || [];
		const templates = report.templates || [];
		const chain = report.chain || {};
		const stats = [chip(report.equal ? "stat ok" : "stat warn", report.equal ? "tables equal" : "tables differ")];
		stats.push(chip(rules.length > 0 ? "stat warn" : "stat", rules.length + (rules.length === 1 ? " rule change" : " rule changes")));
		stats.push(chip(lookups.length > 0 ? "stat warn" : "stat", lookups.length + (lookups.length === 1 ? " lookup change" : " lookup changes")));
		stats.push(chip(templates.length > 0 ? "stat warn" : "stat", templates.length + (templates.length === 1 ? " template change" : " template changes")));
		if (report.optionsChanged) stats.push(chip("stat warn", "options changed"));
		if (chain.specChanged) stats.push(chip("stat warn", chain.generatedOnly ? "chain changed (generated only)" : "chain changed"));
		wrap.append(statRow(...stats));
		if (report.equal) {
			wrap.append(gapLine("No differences — the current table matches the pinned baseline.", "ok"));
		}
		appendDiffOptions(wrap, report);
		appendDiffRules(wrap, rules);
		appendDiffLookups(wrap, lookups);
		appendDiffTemplates(wrap, templates);
		appendDiffChain(wrap, chain);
		wrap.append(heading("Affected fixtures"));
		appendAffectedList(wrap, state.review.affected);
		const details = document.createElement("details");
		details.className = "baseline";
		const detailsSummary = document.createElement("summary");
		detailsSummary.append(chip("count", "text report"));
		details.append(detailsSummary);
		const text = document.createElement("pre");
		text.textContent = report.text || "";
		details.append(text);
		wrap.append(details);
		els.output.append(wrap);
	}

	// — optimize and lift views —

	function gateChip(gate) {
		const className = gate === "verified" ? "stat ok" : gate === "mismatch" ? "stat error" : "stat warn";
		return chip(className, "gate " + gate);
	}

	// Passing the gate means the two programs agreed on the fixtures supplied,
	// which is evidence about those inputs and not an equivalence proof.
	function gateNote(gate) {
		if (gate === "verified") {
			return "The gate is verified on the fixtures supplied: both programs produced equal outputs on those inputs, which is not an equivalence proof.";
		}
		if (gate === "mismatch") {
			return "The gate is mismatch: at least one fixture produced different outputs, so the candidate must not be adopted.";
		}
		return "The gate is unverified: no fixture produced equal outputs on both sides, so the candidate must not be adopted.";
	}

	function copyCandidate(candidateText, kindLabel) {
		if (candidateText === "") {
			setStatus("There is no candidate " + kindLabel + " to copy yet.", "error");
			return;
		}
		navigator.clipboard.writeText(candidateText).then(
			() => setStatus("Copied the candidate " + kindLabel + " to the clipboard.", "ok"),
			() => setStatus("The clipboard refused the copy; select the text in the pane instead.", "error")
		);
	}

	function appendProposalCandidate(wrap, candidateText, kindLabel, gate, adoptionBlock, useText, useHandler) {
		wrap.append(heading("Candidate " + kindLabel));
		if (candidateText === "") {
			wrap.append(gapLine("No candidate was proposed.", ""));
			return;
		}
		const actions = document.createElement("div");
		actions.className = "line actions";
		const use = actionButton(useText, useHandler);
		use.disabled = gate !== "verified" || Boolean(adoptionBlock);
		use.title = gate !== "verified"
			? "The candidate can be adopted only when the verification gate is verified on the fixtures supplied."
			: adoptionBlock
				? "The candidate cannot be adopted [" + adoptionBlock.code + "]: " + adoptionBlock.reason
				: "";
		actions.append(actionButton("Copy candidate", () => copyCandidate(candidateText, kindLabel)), use);
		wrap.append(actions);
		if (adoptionBlock) {
			wrap.append(gapLine("Adoption is blocked [" + adoptionBlock.code + "]: " + adoptionBlock.reason, "warn"));
		}
		const details = document.createElement("details");
		details.className = "baseline";
		const summary = document.createElement("summary");
		summary.append(chip("count", candidateText.length + " characters"));
		details.append(summary);
		const pre = document.createElement("pre");
		pre.textContent = candidateText;
		details.append(pre);
		wrap.append(details);
	}

	function appendVerification(wrap, verification) {
		wrap.append(heading("Verification"));
		const results = verification.results || [];
		wrap.append(statRow(
			gateChip(verification.gate),
			chip("stat", verification.fixtures + (verification.fixtures === 1 ? " fixture" : " fixtures")),
			chip("count", "before " + (verification.beforeHash || "")),
			chip("count", "after " + (verification.afterHash || ""))
		));
		wrap.append(gapLine(gateNote(verification.gate), verification.gate === "verified" ? "ok" : verification.gate === "mismatch" ? "error" : "warn"));
		if (verification.fixtures === 0) {
			wrap.append(gapLine("No fixtures were supplied. Enter an Input document or save a fixture to verify the candidate.", "warn"));
			return;
		}
		for (const result of results) {
			const line = document.createElement("div");
			line.className = "line";
			const className = result.status === "equal" ? "stat ok" : result.status === "different" ? "stat error" : "stat warn";
			line.append(chip("path", result.name), chip(className, result.status));
			wrap.append(line);
			for (const difference of result.differences || []) {
				const detail = document.createElement("div");
				detail.className = "line";
				let text = difference.path + ": " + difference.kind;
				if (difference.before) text += " before " + difference.before;
				if (difference.after) text += " after " + difference.after;
				detail.append(chip("delta", text));
				wrap.append(detail);
			}
			const failures = (result.errors || []).length > 0 ? result.errors : result.error ? [result.error] : [];
			for (const failure of failures) {
				const detail = document.createElement("div");
				detail.className = "line";
				detail.append(chip("kind error", failure.side + " " + failure.phase), chip("delta", failure.message));
				wrap.append(detail);
			}
			if (result.outputText) {
				const details = document.createElement("details");
				details.className = "fixture";
				const summary = document.createElement("summary");
				summary.append(chip("count", "output"));
				details.append(summary);
				details.append(textBlock("output", result.outputText));
				wrap.append(details);
			}
		}
	}

	function appendTextReport(wrap, text) {
		const details = document.createElement("details");
		details.className = "baseline";
		const summary = document.createElement("summary");
		summary.append(chip("count", "text report"));
		details.append(summary);
		const pre = document.createElement("pre");
		pre.textContent = text || "";
		details.append(pre);
		wrap.append(details);
	}

	function useOptimizeCandidate(text) {
		if (!text) return;
		els.spec.value = reformatJSON(text, true);
		els.example.value = "";
		save();
		runNow();
		setStatus("Loaded the verified candidate spec into the Spec pane.", "ok");
	}

	function useLiftCandidate(text) {
		if (!text) return;
		els.mode.value = "mapping";
		applyMode();
		fillExamples();
		els.example.value = "";
		els.spec.value = reformatJSON(text, true);
		save();
		runNow();
		setStatus("Opened the verified lifted table in Mapping table mode.", "ok");
	}

	function renderOptimize() {
		const wrap = document.createElement("div");
		wrap.className = "optimize";
		if (mode() !== "spec") {
			state.optimizeRaw = "";
			els.outputNote.textContent = "Optimize works on a chainr spec.";
			wrap.append(gapLine("Switch Rules to Chainr spec to propose rewrites.", ""));
			els.output.append(wrap);
			return;
		}
		if (!state.engine || typeof state.engine.optimize !== "function") {
			state.optimizeRaw = "";
			els.outputNote.textContent = "This engine build has no optimize export.";
			wrap.append(gapLine("No optimize proposal is available from this engine build.", "warn"));
			els.output.append(wrap);
			return;
		}
		els.outputNote.textContent = "Conservative rewrites of the chainr spec, each verified against the original on the Input pane and saved fixtures. A verified gate means equal outputs on those fixtures, not an equivalence proof.";
		if (state.proposalStale) {
			state.optimizeRaw = "";
			els.outputNote.textContent = "The spec or a fixture changed. The proposal refreshes once typing pauses.";
			wrap.append(gapLine("Waiting for the edits to settle before proposing rewrites.", ""));
			els.output.append(wrap);
			return;
		}
		const reply = engineReport(state.engine.optimize(els.spec.value, fixturePayload(true)));
		state.optimizeRaw = reply.ok ? reply.out : "";
		if (!reply.ok) {
			wrap.append(gapLine(reply.error, "warn"));
			els.output.append(wrap);
			return;
		}
		const report = reply.report;
		const proposal = report.proposal || {};
		const before = proposal.before || {};
		const after = proposal.after || {};
		const gate = report.verification ? report.verification.gate : "unverified";
		wrap.append(statRow(
			chip("stat", (before.steps || 0) + " → " + (after.steps || 0) + " steps"),
			chip("stat", (before.compactBytes || 0) + " → " + (after.compactBytes || 0) + " bytes"),
			chip(proposal.candidateText ? "stat ok" : "stat", proposal.candidateText ? "candidate proposed" : "no candidate"),
			gateChip(gate)
		));
		if (before.sourceBytes) {
			wrap.append(explainedLine("source bytes", String(before.sourceBytes)));
		}
		appendProposalCandidate(wrap, proposal.candidateText || "", "spec", gate, null, "Use candidate as spec", () => {
			useOptimizeCandidate(proposal.candidateText);
		});
		wrap.append(heading("Passes"));
		const passes = proposal.passes || [];
		if (passes.length === 0) {
			wrap.append(gapLine("The proposal reported no pass results.", ""));
		}
		for (const pass of passes) {
			const block = document.createElement("div");
			block.className = "finding";
			const line = document.createElement("div");
			line.className = "line";
			const statusClass = pass.status === "applied" ? "stat ok" : pass.status === "candidate" ? "stat warn" : "stat";
			line.append(chip(statusClass, pass.status), chip("count", pass.name + " v" + pass.version), chip("path", pass.location));
			if (pass.rewrite) line.append(chip("delta", pass.rewrite));
			if (pass.reason) line.append(chip("delta", pass.reason));
			block.append(line);
			for (const condition of pass.conditions || []) {
				const row = document.createElement("div");
				row.className = "line";
				row.append(chip("count", "condition"), chip("delta", condition));
				block.append(row);
			}
			wrap.append(block);
		}
		appendVerification(wrap, report.verification || { gate: "unverified", fixtures: 0, results: [] });
		appendTextReport(wrap, proposal.text);
		els.output.append(wrap);
	}

	function renderLift() {
		const wrap = document.createElement("div");
		wrap.className = "lift";
		if (mode() !== "spec") {
			state.liftRaw = "";
			els.outputNote.textContent = "Lift works on a chainr spec.";
			wrap.append(gapLine("Switch Rules to Chainr spec to propose a mapping table.", ""));
			els.output.append(wrap);
			return;
		}
		if (!state.engine || typeof state.engine.lift !== "function") {
			state.liftRaw = "";
			els.outputNote.textContent = "This engine build has no lift export.";
			wrap.append(gapLine("No lift proposal is available from this engine build.", "warn"));
			els.output.append(wrap);
			return;
		}
		els.outputNote.textContent = "A mapping table proposed for a chainr spec made of table-generated shapes, verified against the original on the Input pane and saved fixtures. A rejection means the spec stays a chainr spec; a verified gate is agreement on those fixtures, not an equivalence proof.";
		if (state.proposalStale) {
			state.liftRaw = "";
			els.outputNote.textContent = "The spec or a fixture changed. The proposal refreshes once typing pauses.";
			wrap.append(gapLine("Waiting for the edits to settle before proposing a table.", ""));
			els.output.append(wrap);
			return;
		}
		const reply = engineReport(state.engine.lift(els.spec.value, fixturePayload(true)));
		state.liftRaw = reply.ok ? reply.out : "";
		if (!reply.ok) {
			wrap.append(gapLine(reply.error, "warn"));
			els.output.append(wrap);
			return;
		}
		const report = reply.report;
		const proposal = report.proposal || {};
		const steps = proposal.steps || [];
		const rejections = proposal.rejections || [];
		const gate = report.verification ? report.verification.gate : "unverified";
		wrap.append(statRow(
			chip(proposal.liftable ? "stat ok" : "stat warn", proposal.liftable ? "liftable" : "not liftable"),
			chip("stat", steps.length + (steps.length === 1 ? " step" : " steps")),
			chip(rejections.length > 0 ? "stat warn" : "stat", rejections.length + (rejections.length === 1 ? " rejection" : " rejections")),
			gateChip(gate)
		));
		appendProposalCandidate(wrap, proposal.candidateText || "", "table", gate, proposal.adoptionBlock || null, "Open as mapping table", () => {
			useLiftCandidate(proposal.candidateText);
		});
		wrap.append(heading("Steps"));
		if (steps.length === 0) {
			wrap.append(gapLine("The spec has no steps.", ""));
		}
		for (const step of steps) {
			const block = document.createElement("div");
			block.className = "finding";
			const line = document.createElement("div");
			line.className = "line";
			line.append(
				chip("count", "step " + step.step),
				chip("operation", step.operation),
				chip(step.status === "lifted" ? "stat ok" : "stat warn", step.status),
				chip("count", step.rules + (step.rules === 1 ? " rule" : " rules") + ", " + step.mappedRules + " mapped")
			);
			block.append(line);
			for (const rejection of step.rejections || []) {
				const row = document.createElement("div");
				row.className = "line";
				row.append(chip("kind", rejection.code), chip("path", rejection.path), chip("delta", rejection.reason));
				block.append(row);
			}
			wrap.append(block);
		}
		const metadata = proposal.metadata || {};
		const recoverable = metadata.recoverable || [];
		const unrecoverable = metadata.unrecoverable || [];
		if (recoverable.length > 0 || unrecoverable.length > 0) {
			wrap.append(heading("Metadata"));
			for (const item of recoverable) {
				const row = document.createElement("div");
				row.className = "line";
				row.append(chip("count", "recoverable"), chip("delta", item));
				wrap.append(row);
			}
			for (const item of unrecoverable) {
				const row = document.createElement("div");
				row.className = "line";
				row.append(chip("count", "unrecoverable"), chip("delta", item));
				wrap.append(row);
			}
		}
		appendVerification(wrap, report.verification || { gate: "unverified", fixtures: 0, results: [] });
		appendTextReport(wrap, proposal.text);
		els.output.append(wrap);
	}

	// — fixture workbench —

	function validFixtures(items) {
		const fixtures = [];
		const names = new Set();
		for (const item of items) {
			if (!item || typeof item.name !== "string" || typeof item.input !== "string") continue;
			if (item.name.trim() === "" || item.name === inputFixture || names.has(item.name)) continue;
			try {
				JSON.parse(item.input);
			} catch (err) {
				continue;
			}
			names.add(item.name);
			fixtures.push({ name: item.name, input: item.input });
		}
		return fixtures;
	}

	function restoreFixtures(text) {
		if (text === null) return;
		let parsed;
		try {
			parsed = JSON.parse(text);
		} catch (err) {
			return;
		}
		if (!Array.isArray(parsed)) return;
		state.fixtures = validFixtures(parsed);
	}

	function writeFixtures() {
		try {
			localStorage.setItem(keys.fixtures, JSON.stringify(state.fixtures));
		} catch (err) {
			// Private mode refuses the write; the list still holds for this tab.
		}
	}

	function nextFixtureName() {
		const names = new Set(state.fixtures.map((fixture) => fixture.name));
		for (let index = state.fixtures.length + 1; ; index++) {
			const name = "fixture " + index;
			if (!names.has(name)) return name;
		}
	}

	// Saving validates the text as JSON but stores it exactly as typed, so a
	// fixture keeps its number literals and member order.
	function addFixture(inputText, source) {
		if (inputText.trim() === "") {
			setStatus("There is nothing to save as a fixture.", "error");
			return;
		}
		try {
			JSON.parse(inputText);
		} catch (err) {
			setStatus("That input is not valid JSON, so it was not saved as a fixture.", "error");
			return;
		}
		const name = nextFixtureName();
		state.fixtures.push({ name: name, input: inputText });
		writeFixtures();
		if (state.engine) runNow();
		setStatus("Saved " + source + " as fixture \"" + name + "\".", "ok");
	}

	function saveInputAsFixture() {
		addFixture(els.input.value, "the Input pane");
	}

	function saveWitnessAsFixture(input) {
		addFixture(JSON.stringify(input, null, 2), "the witness input");
	}

	function loadFixture(fixture) {
		els.input.value = fixture.input;
		save();
		runNow();
		setStatus("Loaded fixture \"" + fixture.name + "\" into the Input pane and run again.", "ok");
	}

	function deleteFixture(fixture) {
		state.fixtures = state.fixtures.filter((item) => item.name !== fixture.name);
		writeFixtures();
		if (state.engine) {
			runNow();
		} else {
			render();
		}
		setStatus("Deleted fixture \"" + fixture.name + "\".", "ok");
	}

	function runFixturesNow() {
		if (!state.engine) return;
		runNow();
		const runs = state.runs;
		if (!runs || !runs.ok) return;
		const results = runs.report.results || [];
		const failed = results.filter((result) => !result.ok).length;
		setStatus(
			"Ran " + results.length + " fixture" + (results.length === 1 ? "" : "s") + ": " + (results.length - failed) + " ok, " + failed + " failed.",
			failed > 0 ? "error" : "ok"
		);
	}

	function affectedByName() {
		const map = new Map();
		const reply = state.review.affected;
		if (!reply || !reply.ok) return map;
		for (const fixture of reply.report.fixtures || []) {
			map.set(fixture.name, fixture);
		}
		return map;
	}

	function textBlock(label, text, tone) {
		const box = document.createElement("div");
		box.append(subheading(label));
		const pre = document.createElement("pre");
		pre.textContent = text;
		if (tone) pre.dataset.tone = tone;
		box.append(pre);
		return box;
	}

	function linkButton(text, handler) {
		const button = document.createElement("button");
		button.type = "button";
		button.className = "link";
		button.textContent = text;
		button.addEventListener("click", handler);
		return button;
	}

	function renderFixtures() {
		els.outputNote.textContent = "Fixtures are saved in this tab's local storage and replayed by the same engine; nothing leaves the page.";
		const wrap = document.createElement("div");
		wrap.className = "fixtures";
		const actions = document.createElement("div");
		actions.className = "line actions";
		const save = actionButton("Save input as fixture", saveInputAsFixture);
		save.disabled = els.input.value.trim() === "";
		const rerun = actionButton("Run fixtures", runFixturesNow);
		rerun.disabled = state.fixtures.length === 0;
		actions.append(save, rerun);
		wrap.append(actions);

		wrap.append(heading("Fixtures"));
		if (state.fixtures.length === 0) {
			wrap.append(gapLine("No saved fixtures yet. Save the Input document or a witness candidate to keep it in the list.", ""));
			els.output.append(wrap);
			return;
		}
		if (state.review.tableError !== "") {
			wrap.append(gapLine("The table does not compile yet, so the fixtures cannot be run against it.", "warn"));
		}
		const runs = state.runs;
		const results = runs && runs.ok ? runs.report.results || [] : [];
		const byName = new Map(results.map((result) => [result.name, result]));
		const affected = affectedByName();
		const stats = [chip("stat", state.fixtures.length + (state.fixtures.length === 1 ? " fixture" : " fixtures"))];
		if (!runs) {
			stats.push(chip("stat", "not run"));
		} else if (!runs.ok) {
			stats.push(chip("stat error", "run refused"));
		} else {
			const passed = results.filter((result) => result.ok).length;
			const failed = results.length - passed;
			stats.push(chip(passed > 0 ? "stat ok" : "stat", passed + " ok"));
			if (failed > 0) {
				stats.push(chip("stat error", failed + " failed"));
			}
		}
		wrap.append(statRow(...stats));
		if (runs && !runs.ok) {
			wrap.append(gapLine(runs.error, "warn"));
		}
		for (const fixture of state.fixtures) {
			const result = byName.get(fixture.name);
			const impact = affected.get(fixture.name);
			const block = document.createElement("div");
			block.className = "finding";
			const line = document.createElement("div");
			line.className = "line";
			line.append(chip("path", fixture.name));
			if (result) {
				line.append(chip(result.ok ? "stat ok" : "stat error", result.ok ? "ok" : "error"));
			} else if (runs && !runs.ok) {
				line.append(chip("stat error", "not run"));
			}
			if (impact) {
				line.append(chip("kind status-" + impact.status, impact.status));
			}
			line.append(
				chip("count", fixture.input.length + " characters"),
				linkButton("load", () => loadFixture(fixture)),
				linkButton("delete", () => deleteFixture(fixture))
			);
			block.append(line);
			if (impact && (impact.matches || []).length > 0) {
				const detail = document.createElement("div");
				detail.className = "line";
				detail.append(chip("delta", impact.matches.map(matchText).join(", ")));
				block.append(detail);
			}
			const details = document.createElement("details");
			details.className = "fixture";
			const summary = document.createElement("summary");
			summary.append(chip("count", "input and output"));
			details.append(summary);
			details.append(textBlock("input", fixture.input));
			if (result && result.ok) {
				details.append(textBlock("output", result.out));
			} else if (result) {
				details.append(textBlock("error", result.error || "the fixture was refused", "warn"));
			}
			block.append(details);
			wrap.append(block);
		}
		els.output.append(wrap);
	}

	// — explain view —

	function renderExplain() {
		els.outputNote.textContent = "The table explained: every business rule with the spec rules it generates, the lookups it reads and the templates it expands. Rule numbers match trace origins and review.";
		const wrap = document.createElement("div");
		wrap.className = "explain";
		if (!state.engine || typeof state.engine.explain !== "function") {
			state.explainRaw = "";
			const pre = document.createElement("pre");
			pre.textContent = "No explanation yet.";
			wrap.append(pre);
			els.output.append(wrap);
			return;
		}
		const reply = engineReport(state.engine.explain(els.spec.value));
		state.explainRaw = reply.ok ? reply.out : "";
		if (!reply.ok) {
			wrap.append(gapLine(reply.error, "warn"));
			els.output.append(wrap);
			return;
		}
		const explanation = reply.report;
		const metadata = explanation.metadata;
		if (metadata) {
			if (metadata.title) wrap.append(explainedLine("title", metadata.title));
			if (metadata.description) wrap.append(explainedLine("description", metadata.description));
			if (metadata.intent) wrap.append(explainedLine("intent", metadata.intent));
		}
		const options = explanation.options || {};
		const chain = explanation.chain || {};
		const steps = chain.steps || [];
		wrap.append(statRow(
			chip("stat", "mode " + options.mode),
			chip("stat", options.dedupe ? "dedupe on" : "dedupe off"),
			chip("stat", steps.length + (steps.length === 1 ? " step" : " steps")),
			chip("count", "spec hash " + (chain.hash || ""))
		));
		if (steps.length > 0) {
			wrap.append(explainedLine("chain", steps.join(" → ")));
		}
		appendExplainedRules(wrap, explanation.rules || []);
		appendExplainedLookups(wrap, explanation.lookups || []);
		appendExplainedTemplates(wrap, explanation.templates || []);
		els.output.append(wrap);
	}

	function explainedLine(label, text) {
		const line = document.createElement("div");
		line.className = "line";
		line.append(chip("count", label), chip("delta", text));
		return line;
	}

	// The explain report carries the raw JSON text of every value beside its
	// typed form, so a number literal beyond JavaScript's safe range is shown
	// as written instead of rounded by JSON.parse.
	function explainText(value, text) {
		return typeof text === "string" && text !== "" ? text : compact(value);
	}

	function explainArgument(argument, text) {
		if (typeof text === "string") return text;
		if (argument.from !== undefined) return argument.from;
		if (argument.null) return "null";
		return compact(argument.value);
	}

	function explainRuleText(rule) {
		if (rule.kind === "copy") return rule.from + " → " + rule.to;
		if (rule.kind === "lookup") {
			let text = rule.from + " → " + rule.to + ' via "' + rule.lookup + '"';
			if (rule.unknown) {
				text += " (unknown " + rule.unknown;
				if (rule.unknown === "default" && rule.default !== undefined) {
					text += " " + explainText(rule.default, rule.defaultText);
				}
				text += ")";
			}
			return text;
		}
		if (rule.kind === "function") {
			const args = (rule.args || []).map((argument, index) => explainArgument(argument, (rule.argsText || [])[index]));
			const call = args.length > 0 ? rule.fn + "(" + args.join(", ") + ")" : rule.fn + "(" + rule.from + ")";
			return call + " → " + rule.to;
		}
		if (rule.kind === "default") return rule.to + " default " + explainText(rule.default, rule.defaultText);
		if (rule.kind === "drop") return "drop " + rule.from;
		return compact(rule);
	}

	function appendExplainedRules(wrap, rules) {
		wrap.append(heading("Business rules (" + rules.length + ")"));
		if (rules.length === 0) {
			wrap.append(gapLine("The table has no rules.", ""));
			return;
		}
		for (const rule of rules) {
			const block = document.createElement("div");
			block.className = "finding";
			const line = document.createElement("div");
			line.className = "line";
			line.append(chip("path", "rule " + rule.index), chip("kind", rule.kind), chip("delta", explainRuleText(rule)));
			if (rule.template) {
				const args = Object.keys(rule.with || {})
					.sort()
					.map((key) => key + "=" + rule.with[key])
					.join(", ");
				line.append(chip("count", 'template "' + rule.template + '"' + (args ? " (" + args + ")" : "")));
			}
			if (rule.fillsRule !== undefined && rule.fillsRule !== null) {
				line.append(chip("count", "fills rule " + rule.fillsRule));
			}
			if ((rule.defaults || []).length > 0) {
				line.append(chip("count", "filled by default rule " + rule.defaults.join(", ")));
			}
			block.append(line);
			const generated = rule.generated || [];
			if (generated.length === 0) {
				const empty = document.createElement("div");
				empty.className = "line";
				empty.append(chip("count", "no generated spec rule"));
				block.append(empty);
			}
			for (const item of generated) {
				const row = document.createElement("div");
				row.className = "line";
				row.append(
					chip("count", "step " + item.step),
					chip("operation", item.operation),
					chip("path", item.rule),
					chip("kind", item.kind)
				);
				if ((item.tables || []).length > 0) {
					row.append(chip("count", "tables " + item.tables.join(", ")));
				}
				if ((item.entries || []).length > 0) {
					const entries = item.entries;
					const shown = entries.length > 6 ? entries.slice(0, 6).join(", ") + ", +" + (entries.length - 6) + " more" : entries.join(", ");
					row.append(chip("count", "entries " + shown));
				}
				if (item.count > 1) {
					row.append(chip("count", "×" + item.count));
				}
				block.append(row);
			}
			wrap.append(block);
		}
	}

	function appendExplainedLookups(wrap, lookups) {
		if (lookups.length === 0) return;
		wrap.append(heading("Lookup tables (" + lookups.length + ")"));
		for (const lookup of lookups) {
			const block = document.createElement("div");
			block.className = "finding";
			const rules = lookup.rules || [];
			const used = rules.length > 0 ? "used by rule" + (rules.length === 1 ? " " : "s ") + rules.join(", ") : "used by no rule";
			block.append(explainedLine('lookup "' + lookup.name + '"', used));
			if (lookup.reverseOf) block.append(explainedLine("reverse of", lookup.reverseOf));
			if ((lookup.normalize || []).length > 0) block.append(explainedLine("normalize", lookup.normalize.join(", ")));
			const entries = lookup.entries || [];
			const details = document.createElement("details");
			details.className = "lookup";
			details.open = entries.length <= 8;
			const summary = document.createElement("summary");
			summary.append(chip("count", entries.length + (entries.length === 1 ? " entry" : " entries")));
			details.append(summary);
			for (const entry of entries) {
				const row = document.createElement("div");
				row.className = "line";
				row.append(chip("count", entry.key), chip("delta", explainText(entry.value, entry.valueText)));
				details.append(row);
			}
			block.append(details);
			wrap.append(block);
		}
	}

	function appendExplainedTemplates(wrap, templates) {
		if (templates.length === 0) return;
		wrap.append(heading("Templates (" + templates.length + ")"));
		for (const template of templates) {
			const block = document.createElement("div");
			block.className = "finding";
			const params = template.params || [];
			const usedBy = template.usedBy || [];
			const parts = [
				params.length > 0 ? "params [" + params.join(", ") + "]" : "no params",
				usedBy.length > 0 ? "expanded into rule" + (usedBy.length === 1 ? " " : "s ") + usedBy.join(", ") : "unused"
			];
			block.append(explainedLine('template "' + template.name + '"', parts.join("; ")));
			const details = document.createElement("details");
			details.className = "template";
			const summary = document.createElement("summary");
			summary.append(chip("count", "definition"));
			details.append(summary);
			details.append(textBlock("rules", typeof template.rulesText === "string" ? template.rulesText : JSON.stringify(template.rules || [], null, 2)));
			block.append(details);
			wrap.append(block);
		}
	}

	// — graph view —

	// The graph view draws the same nodes and edges the engine exports. Layout is
	// deterministic: input paths and templates sit left, rules in the middle, and
	// outputs and lookups right, so the same table always produces the same
	// picture. The Mermaid and DOT formats come from the engine, not from a second
	// renderer in the page.

	const graphKindLabels = {
		input: "Input paths",
		rule: "Rules",
		lookup: "Lookups",
		template: "Templates",
		output: "Output paths"
	};
	const graphKindWidths = { input: 180, rule: 260, lookup: 220, template: 190, output: 190 };

	function renderGraph() {
		const refocus = pendingGraphFocus;
		pendingGraphFocus = "";
		const wrap = document.createElement("div");
		wrap.className = "graph";
		if (mode() !== "mapping") {
			state.graphReport = null;
			els.outputNote.textContent = "The relation graph needs a mapping table.";
			wrap.append(gapLine("Switch Rules to Mapping table to see its relation graph.", ""));
			els.output.append(wrap);
			return;
		}
		if (!state.engine || typeof state.engine.graph !== "function") {
			state.graphReport = null;
			els.outputNote.textContent = "This engine build has no graph export.";
			wrap.append(gapLine("No relation graph is available from this engine build.", "warn"));
			els.output.append(wrap);
			return;
		}
		const reply = engineReport(state.engine.graph(els.spec.value));
		state.graphReport = reply.ok ? reply.report : null;
		if (!reply.ok) {
			state.graphSelected = "";
			els.outputNote.textContent = "The table does not compile yet, so there is no relation graph.";
			wrap.append(gapLine(reply.error, "warn"));
			els.output.append(wrap);
			return;
		}
		const report = reply.report;
		const nodes = report.nodes || [];
		const edges = report.edges || [];
		if (state.graphSelected !== "" && !nodes.some((node) => node.id === state.graphSelected)) {
			state.graphSelected = "";
		}

		const visibleKinds = new Set(graphKindOrder.filter((kind) => state.graphKinds[kind] !== false));
		const visibleNodes = nodes.filter((node) => visibleKinds.has(node.kind));
		const visibleIds = new Set(visibleNodes.map((node) => node.id));
		const visibleEdges = edges.filter((edge) => visibleIds.has(edge.from) && visibleIds.has(edge.to));
		const shownNodes = state.graphFormat === "diagram" ? visibleNodes : nodes;
		const shownEdges = state.graphFormat === "diagram" ? visibleEdges : edges;

		const bar = document.createElement("div");
		bar.className = "graphBar";
		const formats = document.createElement("div");
		formats.className = "graphGroup";
		formats.setAttribute("role", "group");
		formats.setAttribute("aria-label", "Graph format");
		for (const format of graphFormats) {
			const button = document.createElement("button");
			button.type = "button";
			button.className = "tab";
			button.textContent = format === "diagram" ? "Diagram" : format === "mermaid" ? "Mermaid" : "DOT";
			button.setAttribute("aria-pressed", String(state.graphFormat === format));
			button.addEventListener("click", () => {
				state.graphFormat = format;
				render();
			});
			formats.append(button);
		}
		bar.append(formats);
		bar.append(statRow(
			chip("stat", shownNodes.length + (shownNodes.length === 1 ? " node" : " nodes")),
			chip("stat", shownEdges.length + (shownEdges.length === 1 ? " edge" : " edges"))
		));
		wrap.append(bar);

		if (state.graphFormat === "mermaid" || state.graphFormat === "dot") {
			const isMermaid = state.graphFormat === "mermaid";
			els.outputNote.textContent = isMermaid
				? "The relation graph as a Mermaid flowchart, copied verbatim from the engine."
				: "The relation graph as a Graphviz DOT digraph, copied verbatim from the engine.";
			wrap.append(textBlock(isMermaid ? "mermaid" : "dot", isMermaid ? report.mermaid : report.dot));
			els.output.append(wrap);
			return;
		}
		els.outputNote.textContent = "Click a node to highlight its neighbours. Filters apply to the diagram; Mermaid and DOT always describe the whole graph.";
		appendGraphControls(wrap, nodes);

		if (state.graphSelected !== "" && !visibleIds.has(state.graphSelected)) {
			state.graphSelected = "";
		}
		if (visibleNodes.length === 0) {
			wrap.append(gapLine("No nodes match the current kind filter.", ""));
			els.output.append(wrap);
			return;
		}
		appendGraphLegend(wrap, visibleEdges);
		const diagram = buildGraphDiagram(visibleNodes, visibleEdges);
		wrap.append(diagram);
		appendGraphSelection(wrap, nodes, visibleEdges);
		els.output.append(wrap);
		if (refocus !== "") {
			for (const nodeEl of diagram.querySelectorAll(".graphNode")) {
				if (nodeEl.getAttribute("data-node") === refocus) {
					nodeEl.focus();
					break;
				}
			}
		}
	}

	function appendGraphControls(wrap, nodes) {
		const counts = {};
		for (const node of nodes) counts[node.kind] = (counts[node.kind] || 0) + 1;
		const group = document.createElement("div");
		group.className = "graphGroup";
		group.setAttribute("role", "group");
		group.setAttribute("aria-label", "Filter diagram nodes by kind");
		for (const kind of graphKindOrder) {
			const count = counts[kind] || 0;
			const button = document.createElement("button");
			button.type = "button";
			button.className = "toggle graphToggle kind-" + kind;
			button.textContent = kind + " " + count;
			button.disabled = count === 0;
			button.title = "Show or hide " + kind + " nodes in the diagram";
			button.setAttribute("aria-pressed", String(state.graphKinds[kind] !== false));
			button.addEventListener("click", () => {
				state.graphKinds[kind] = !(state.graphKinds[kind] !== false);
				render();
			});
			group.append(button);
		}
		if (graphKindOrder.some((kind) => state.graphKinds[kind] === false)) {
			group.append(linkButton("show all", () => {
				for (const kind of graphKindOrder) state.graphKinds[kind] = true;
				render();
			}));
		}
		wrap.append(group);
	}

	function appendGraphLegend(wrap, edges) {
		const legend = document.createElement("div");
		legend.className = "graphLegend";
		for (const kind of graphEdgeOrder) {
			if (!edges.some((edge) => edge.kind === kind)) continue;
			const item = document.createElement("span");
			item.className = "legendItem";
			const swatch = document.createElement("span");
			swatch.className = "legendSwatch edge-" + kind;
			item.append(swatch, document.createTextNode(kind));
			legend.append(item);
		}
		if (legend.childNodes.length > 0) wrap.append(legend);
	}

	function svgElement(name, attrs) {
		const element = document.createElementNS("http://www.w3.org/2000/svg", name);
		for (const [key, value] of Object.entries(attrs || {})) {
			element.setAttribute(key, String(value));
		}
		return element;
	}

	function wrapGraphLabel(text, maxChars) {
		const words = String(text).split(/\s+/).filter((word) => word !== "");
		const lines = [];
		let line = "";
		for (const word of words) {
			if (word.length > maxChars) {
				if (line !== "") {
					lines.push(line);
					line = "";
				}
				for (let start = 0; start < word.length; start += maxChars) {
					lines.push(word.slice(start, start + maxChars));
				}
				continue;
			}
			const candidate = line === "" ? word : line + " " + word;
			if (candidate.length <= maxChars) {
				line = candidate;
			} else {
				if (line !== "") lines.push(line);
				line = word;
			}
		}
		if (line !== "") lines.push(line);
		return lines.length > 0 ? lines : [String(text)];
	}

	function graphEdgeGeometry(from, to) {
		if (Math.abs(from.x - to.x) > 1) {
			let x1, y1, x2, y2, c1, c2;
			if (to.x > from.x) {
				x1 = from.x + from.w;
				y1 = from.y + from.h / 2;
				x2 = to.x;
				y2 = to.y + to.h / 2;
				const reach = Math.max(34, (x2 - x1) * 0.55);
				c1 = [x1 + reach, y1];
				c2 = [x2 - reach, y2];
			} else {
				x1 = from.x;
				y1 = from.y + from.h / 2;
				x2 = to.x + to.w;
				y2 = to.y + to.h / 2;
				const reach = Math.max(34, (x1 - x2) * 0.55);
				c1 = [x1 - reach, y1];
				c2 = [x2 + reach, y2];
			}
			return {
				d: `M ${x1} ${y1} C ${c1[0]} ${c1[1]}, ${c2[0]} ${c2[1]}, ${x2} ${y2}`,
				arrow: graphArrowPoints(c2[0], c2[1], x2, y2)
			};
		}
		// Same-column edges (fills, reverseOf) leave from the side facing the
		// nearest gap, so they curve around the nodes instead of crossing them.
		const left = from.columnIndex === 2;
		const x1 = left ? from.x : from.x + from.w;
		const x2 = left ? to.x : to.x + to.w;
		const y1 = from.y + from.h / 2;
		const y2 = to.y + to.h / 2;
		const cx = left ? Math.min(x1, x2) - 34 : Math.max(x1, x2) + 34;
		return {
			d: `M ${x1} ${y1} C ${cx} ${y1}, ${cx} ${y2}, ${x2} ${y2}`,
			arrow: graphArrowPoints(cx, y2, x2, y2)
		};
	}

	function graphArrowPoints(cx, cy, x, y) {
		const dx = x - cx;
		const dy = y - cy;
		const length = Math.hypot(dx, dy) || 1;
		const ux = dx / length;
		const uy = dy / length;
		const bx = x - ux * 8;
		const by = y - uy * 8;
		const px = -uy * 3.5;
		const py = ux * 3.5;
		return `${x},${y} ${bx + px},${by + py} ${bx - px},${by - py}`;
	}

	function buildGraphDiagram(nodes, edges) {
		const pad = 16;
		const columnGap = 92;
		const groupGap = 18;
		const nodeGap = 12;
		const labelHeight = 18;
		const byKind = new Map();
		for (const node of nodes) {
			const width = graphKindWidths[node.kind] || 200;
			const lines = wrapGraphLabel(node.label, Math.floor((width - 20) / 6.2));
			const height = Math.max(30, lines.length * 14 + 16);
			const copy = Object.assign({}, node, { w: width, h: height, lines: lines });
			if (!byKind.has(node.kind)) byKind.set(node.kind, []);
			byKind.get(node.kind).push(copy);
		}
		const columns = [
			{ kinds: ["input", "template"] },
			{ kinds: ["rule"] },
			{ kinds: ["output", "lookup"] }
		];
		const positioned = [];
		const layout = new Map();
		const kindLabels = [];
		let cursorX = pad;
		let maxHeight = pad;
		columns.forEach((column, columnIndex) => {
			const groups = column.kinds
				.map((kind) => ({ kind: kind, nodes: byKind.get(kind) || [] }))
				.filter((group) => group.nodes.length > 0);
			if (groups.length === 0) return;
			let columnWidth = 0;
			for (const group of groups) {
				for (const node of group.nodes) columnWidth = Math.max(columnWidth, node.w);
			}
			let y = pad;
			for (const group of groups) {
				if (y > pad) y += groupGap;
				kindLabels.push({ text: graphKindLabels[group.kind] + " (" + group.nodes.length + ")", x: cursorX, y: y + 10 });
				y += labelHeight;
				for (const node of group.nodes) {
					node.x = cursorX + (columnWidth - node.w) / 2;
					node.y = y;
					node.columnIndex = columnIndex;
					y += node.h + nodeGap;
					positioned.push(node);
					layout.set(node.id, node);
				}
				y -= nodeGap;
			}
			maxHeight = Math.max(maxHeight, y);
			cursorX += columnWidth + columnGap;
		});
		const totalWidth = Math.max(cursorX - columnGap + pad, 240);
		const totalHeight = maxHeight + pad;
		const selected = state.graphSelected;
		const neighbours = new Set();
		if (selected !== "") {
			for (const edge of edges) {
				if (edge.from === selected) neighbours.add(edge.to);
				if (edge.to === selected) neighbours.add(edge.from);
			}
		}

		const svg = svgElement("svg", {
			class: "graphSvg",
			viewBox: `0 0 ${totalWidth} ${totalHeight}`,
			width: totalWidth,
			height: totalHeight,
			role: "group",
			"aria-label": "Rule relation graph"
		});
		svg.addEventListener("click", () => {
			if (state.graphSelected === "") return;
			state.graphSelected = "";
			render();
		});

		for (const label of kindLabels) {
			const text = svgElement("text", { class: "graphKindLabel", x: label.x, y: label.y });
			text.textContent = label.text;
			svg.append(text);
		}

		const edgeLayer = svgElement("g", { class: "graphEdges" });
		for (const edge of edges) {
			const from = layout.get(edge.from);
			const to = layout.get(edge.to);
			if (!from || !to) continue;
			const geometry = graphEdgeGeometry(from, to);
			const classes = ["graphEdge", "edge-" + edge.kind];
			if (selected !== "") {
				classes.push(edge.from === selected || edge.to === selected ? "active" : "dimmed");
			}
			const group = svgElement("g", { class: classes.join(" ") });
			group.append(svgElement("path", { d: geometry.d }), svgElement("polygon", { points: geometry.arrow }));
			const title = svgElement("title", {});
			title.textContent = edge.kind + ": " + from.label + " → " + to.label;
			group.append(title);
			edgeLayer.append(group);
		}
		svg.append(edgeLayer);

		const nodeLayer = svgElement("g", { class: "graphNodes" });
		for (const node of positioned) {
			const classes = ["graphNode", "kind-" + node.kind];
			if (selected !== "") {
				if (node.id === selected) classes.push("selected");
				else if (neighbours.has(node.id)) classes.push("neighbour");
				else classes.push("dimmed");
			}
			const group = svgElement("g", {
				class: classes.join(" "),
				"data-node": node.id,
				tabindex: 0,
				role: "button",
				"aria-pressed": String(node.id === selected),
				"aria-label": node.kind + ": " + node.label
			});
			group.append(svgElement("rect", {
				x: node.x,
				y: node.y,
				width: node.w,
				height: node.h,
				rx: node.kind === "rule" ? 5 : 11
			}));
			const text = svgElement("text", { x: node.x + node.w / 2, "text-anchor": "middle" });
			const firstBaseline = node.y + (node.h - node.lines.length * 14) / 2 + 11;
			node.lines.forEach((line, index) => {
				const tspan = svgElement("tspan", { x: node.x + node.w / 2, y: firstBaseline + index * 14 });
				tspan.textContent = line;
				text.append(tspan);
			});
			group.append(text);
			const title = svgElement("title", {});
			title.textContent = node.kind + ": " + node.label;
			group.append(title);
			const toggle = () => {
				state.graphSelected = state.graphSelected === node.id ? "" : node.id;
				render();
			};
			group.addEventListener("click", (event) => {
				event.stopPropagation();
				toggle();
			});
			group.addEventListener("keydown", (event) => {
				if (event.key === "Enter" || event.key === " ") {
					event.preventDefault();
					pendingGraphFocus = node.id;
					toggle();
				}
			});
			nodeLayer.append(group);
		}
		svg.append(nodeLayer);

		const canvas = document.createElement("div");
		canvas.className = "graphCanvas";
		canvas.append(svg);
		return canvas;
	}

	function appendGraphSelection(wrap, nodes, edges) {
		if (state.graphSelected === "") return;
		const node = nodes.find((item) => item.id === state.graphSelected);
		if (!node) return;
		const labels = new Map(nodes.map((item) => [item.id, item.label]));
		const incident = edges.filter((edge) => edge.from === node.id || edge.to === node.id);
		const box = document.createElement("div");
		box.className = "finding graphSelection";
		const line = document.createElement("div");
		line.className = "line";
		line.append(
			chip("count", "selected"),
			chip("kind", node.kind),
			chip("delta", node.label),
			linkButton("clear", () => {
				state.graphSelected = "";
				render();
			})
		);
		box.append(line);
		const adjacent = document.createElement("div");
		adjacent.className = "line";
		adjacent.append(chip("count", incident.length + (incident.length === 1 ? " edge" : " edges")));
		const parts = incident.map((edge) => {
			const outward = edge.from === node.id;
			const other = labels.get(outward ? edge.to : edge.from) || (outward ? edge.to : edge.from);
			return edge.kind + (outward ? " → " : " ← ") + other;
		});
		adjacent.append(chip("delta", parts.length > 0 ? parts.join("; ") : "no visible edges"));
		box.append(adjacent);
		wrap.append(box);
	}

	function actionButton(text, handler) {
		const button = document.createElement("button");
		button.type = "button";
		button.textContent = text;
		button.addEventListener("click", handler);
		return button;
	}

	function matchText(match) {
		if (match.kind === "rule") {
			return "changed rule " + match.rule + " (" + match.side + ")";
		}
		if (match.kind === "lookup") {
			return 'changed lookup "' + match.table + '" (' + match.side + ")";
		}
		return 'changed entry "' + match.table + '" "' + match.entry + '" (' + match.side + ")";
	}

	function heading(text) {
		const node = document.createElement("h3");
		node.textContent = text;
		return node;
	}

	function subheading(text) {
		const node = document.createElement("div");
		node.className = "subhead";
		node.textContent = text;
		return node;
	}

	function gapLine(text, tone) {
		const node = document.createElement("p");
		node.className = "gap";
		if (tone) {
			node.dataset.tone = tone;
		}
		node.textContent = text;
		return node;
	}

	function compact(value) {
		try {
			const text = JSON.stringify(value);
			return text === undefined ? "null" : text;
		} catch (err) {
			return String(value);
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

	function exampleMode(example) {
		return modes.includes(example.mode) ? example.mode : "spec";
	}

	// Before the mode switch learned to reload examples, switching rules left the
	// other mode's sample in storage; replace only that exact stale state.
	function isOtherModeExample(text) {
		const current = mode();
		return GOLT_EXAMPLES.some((example) => exampleMode(example) !== current && example.spec === text);
	}

	function fillExamples() {
		const current = mode();
		const previous = els.example.value;
		els.example.textContent = "";

		const placeholder = document.createElement("option");
		placeholder.value = "";
		placeholder.textContent = "— pick one —";
		els.example.append(placeholder);

		const available = [];
		const groups = new Map();
		GOLT_EXAMPLES.forEach((example, index) => {
			if (exampleMode(example) !== current) return;
			available.push(index);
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
		const previousIndex = Number(previous);
		els.example.value = previous !== "" && available.includes(previousIndex) ? previous : "";
		return available;
	}

	function loadExample(index) {
		const example = GOLT_EXAMPLES[index];
		if (!example) return;
		els.mode.value = exampleMode(example);
		applyMode();
		fillExamples();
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
		if (typeof CompressionStream !== "function" || typeof DecompressionStream !== "function") {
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
		const payload = JSON.stringify({
			s: els.spec.value,
			i: els.input.value,
			m: mode(),
			f: state.fixtures,
			b: state.baseline
		});
		history.replaceState(null, "", "#p=" + (await pack(payload)));
		try {
			await navigator.clipboard.writeText(location.href);
			setStatus("Link copied. It carries the rules, the input, the mode, the fixtures and the pinned baseline, and nothing else.", "ok");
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
			if (modes.includes(payload.m)) els.mode.value = payload.m;
			if (Array.isArray(payload.f)) {
				state.fixtures = validFixtures(payload.f);
				writeFixtures();
			}
			if (typeof payload.b === "string") {
				state.baseline = payload.b;
				writeBaseline(state.baseline);
			}
			save();
			return true;
		} catch (err) {
			setStatus("That share link could not be read, so the last local state was loaded instead.", "error");
			return false;
		}
	}

	// The exported workspace carries the text fields as strings, so number
	// literals and member order survive the round trip untouched.
	function workspacePayload() {
		return {
			format: "golt-playground",
			version: 1,
			mode: mode(),
			spec: els.spec.value,
			input: els.input.value,
			fixtures: state.fixtures.map((fixture) => ({ name: fixture.name, input: fixture.input })),
			baseline: state.baseline
		};
	}

	function applyWorkspace(payload) {
		if (!payload || typeof payload !== "object" || Array.isArray(payload)) return false;
		if (payload.format !== "golt-playground" || payload.version !== 1) return false;
		if (typeof payload.spec !== "string" || typeof payload.input !== "string" || !modes.includes(payload.mode)) return false;
		els.spec.value = payload.spec;
		els.input.value = payload.input;
		els.mode.value = payload.mode;
		state.fixtures = Array.isArray(payload.fixtures) ? validFixtures(payload.fixtures) : [];
		writeFixtures();
		state.baseline = typeof payload.baseline === "string" ? payload.baseline : "";
		writeBaseline(state.baseline);
		return true;
	}

	function exportWorkspace() {
		const text = JSON.stringify(workspacePayload(), null, 2) + "\n";
		const url = URL.createObjectURL(new Blob([text], { type: "application/json" }));
		const link = document.createElement("a");
		link.href = url;
		link.download = "golt-workspace.json";
		document.body.append(link);
		link.click();
		link.remove();
		setTimeout(() => URL.revokeObjectURL(url), 0);
		setStatus("Exported the workspace as golt-workspace.json.", "ok");
	}

	async function importWorkspace(event) {
		const file = event.target.files && event.target.files[0];
		event.target.value = "";
		if (!file) return;
		let payload;
		try {
			payload = JSON.parse(await file.text());
		} catch (err) {
			setStatus("That file is not JSON, so no workspace was imported.", "error");
			return;
		}
		if (!applyWorkspace(payload)) {
			setStatus('That file is not a golt playground workspace (format "golt-playground", version 1).', "error");
			return;
		}
		applyMode();
		fillExamples();
		els.example.value = "";
		// The imported workspace replaces the old shared state, so drop its hash;
		// otherwise a reload would restore the stale share over the import.
		if (/^#p=/.test(location.hash)) {
			history.replaceState(null, "", location.pathname + location.search);
		}
		save();
		if (state.engine) {
			validate();
			runNow();
		} else {
			render();
		}
		setStatus("Imported the workspace from " + file.name + ".", "ok");
	}

	// — editing, formatting and copying —

	// Reformat JSON text without decoding it, so member order and the literal a
	// number was written with survive exactly. JSON.parse only validates the text.
	function reformatJSON(text, pretty) {
		const tokens = [];
		let index = 0;
		while (index < text.length) {
			const ch = text[index];
			if (ch === " " || ch === "\t" || ch === "\n" || ch === "\r") {
				index++;
				continue;
			}
			if ("{}[]:,".includes(ch)) {
				tokens.push(ch);
				index++;
				continue;
			}
			if (ch === "\"") {
				let end = index + 1;
				while (end < text.length) {
					if (text[end] === "\\") {
						end += 2;
						continue;
					}
					if (text[end] === "\"") {
						end++;
						break;
					}
					end++;
				}
				tokens.push(text.slice(index, end));
				index = end;
				continue;
			}
			let end = index;
			while (end < text.length && !" \t\n\r{}[]:,\"".includes(text[end])) end++;
			tokens.push(text.slice(index, end));
			index = end;
		}
		if (!pretty) return tokens.join("");
		let out = "";
		let depth = 0;
		for (let i = 0; i < tokens.length; i++) {
			const token = tokens[i];
			if (token === "{" || token === "[") {
				const close = token === "{" ? "}" : "]";
				out += token;
				if (tokens[i + 1] === close) {
					out += close;
					i++;
				} else {
					depth++;
					out += "\n" + "  ".repeat(depth);
				}
			} else if (token === "}" || token === "]") {
				depth = Math.max(0, depth - 1);
				out += "\n" + "  ".repeat(depth) + token;
			} else if (token === ":") {
				out += ": ";
			} else if (token === ",") {
				out += ",\n" + "  ".repeat(depth);
			} else {
				out += token;
			}
		}
		return out;
	}

	function reformatArea(area, pretty, label) {
		const action = pretty ? "format" : "compact";
		if (area.value.trim() === "") {
			setStatus("There is no JSON in the " + label + " pane to " + action + ".", "error");
			return;
		}
		try {
			JSON.parse(area.value);
		} catch (err) {
			setStatus("The " + label + " pane is not valid JSON: " + err.message, "error");
			return;
		}
		area.value = reformatJSON(area.value, pretty);
		save();
		validate();
		setStatus((pretty ? "Formatted" : "Compacted") + " the " + label + " pane. Member order and number literals are unchanged.", "ok");
	}

	function copyableOutput() {
		if (state.tab === "output") return state.raw;
		if (state.tab === "spec") return state.spec;
		if (state.tab === "trace") return state.traceRaw;
		if (state.tab === "explain") return state.explainRaw;
		if (state.tab === "diff") return state.diffRaw;
		if (state.tab === "optimize") return state.optimizeRaw;
		if (state.tab === "lift") return state.liftRaw;
		if (state.tab === "graph" && state.graphReport) {
			if (state.graphFormat === "mermaid") return state.graphReport.mermaid || "";
			if (state.graphFormat === "dot") return state.graphReport.dot || "";
		}
		return "";
	}

	function outputLabel() {
		if (state.tab === "spec") return "compiled spec";
		if (state.tab === "trace") return "trace report";
		if (state.tab === "explain") return "explain report";
		if (state.tab === "diff") return "table diff report";
		if (state.tab === "optimize") return "optimize report";
		if (state.tab === "lift") return "lift report";
		if (state.tab === "graph") return state.graphFormat === "dot" ? "DOT graph" : "Mermaid graph";
		return "output";
	}

	async function copyOutput() {
		const text = copyableOutput();
		if (text === "") {
			setStatus("There is nothing in the " + outputLabel() + " to copy yet.", "error");
			return;
		}
		try {
			await navigator.clipboard.writeText(text);
			setStatus("Copied the " + outputLabel() + " to the clipboard.", "ok");
		} catch (err) {
			setStatus("The clipboard refused the copy; select the text in the pane instead.", "error");
		}
	}

	// — persistence and chrome —

	function save() {
		try {
			localStorage.setItem(keys.spec, els.spec.value);
			localStorage.setItem(keys.input, els.input.value);
			localStorage.setItem(keys.mode, mode());
		} catch (err) {
			// Private mode refuses the write; the page still works.
		}
	}

	function writeBaseline(text) {
		try {
			if (text === "") {
				localStorage.removeItem(keys.baseline);
			} else {
				localStorage.setItem(keys.baseline, text);
			}
		} catch (err) {
			// Private mode refuses the write; the pin still holds for this tab.
		}
	}

	function pinBaseline() {
		state.baseline = els.spec.value;
		writeBaseline(state.baseline);
		if (state.engine) {
			runNow();
		}
		setStatus("Pinned the current table as the before snapshot. Edit the table to compare.", "ok");
	}

	function clearBaseline() {
		state.baseline = "";
		writeBaseline("");
		state.review.affected = null;
		if (state.tab === "review" || state.tab === "fixtures" || state.tab === "diff") render();
		setStatus("Baseline cleared.", "ok");
	}

	function restore() {
		try {
			if (localStorage.getItem(keys.spec) !== null) els.spec.value = localStorage.getItem(keys.spec);
			if (localStorage.getItem(keys.input) !== null) els.input.value = localStorage.getItem(keys.input);
			const savedMode = localStorage.getItem(keys.mode);
			if (modes.includes(savedMode)) els.mode.value = savedMode;
			const theme = localStorage.getItem(keys.theme);
			if (themes.includes(theme)) document.documentElement.dataset.theme = theme;
			const baseline = localStorage.getItem(keys.baseline);
			if (baseline !== null) state.baseline = baseline;
			restoreFixtures(localStorage.getItem(keys.fixtures));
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

	function selectTab(tab) {
		state.tab = tab;
		if ((tab === "review" || tab === "fixtures" || tab === "diff") && state.engine) {
			runNow();
			return;
		}
		if ((tab === "optimize" || tab === "lift") && state.engine) {
			state.proposalStale = false;
		}
		render();
	}

	function wire() {
		els.mode.addEventListener("change", () => {
			applyMode();
			fillExamples();
			save();
			validate();
			runNow();
		});
		els.tabOutput.addEventListener("click", () => selectTab("output"));
		els.tabTrace.addEventListener("click", () => selectTab("trace"));
		els.tabReview.addEventListener("click", () => selectTab("review"));
		els.tabOptimize.addEventListener("click", () => selectTab("optimize"));
		els.tabLift.addEventListener("click", () => selectTab("lift"));
		els.tabFixtures.addEventListener("click", () => selectTab("fixtures"));
		els.tabExplain.addEventListener("click", () => selectTab("explain"));
		els.tabGraph.addEventListener("click", () => selectTab("graph"));
		els.tabDiff.addEventListener("click", () => selectTab("diff"));
		els.tabSpec.addEventListener("click", () => selectTab("spec"));
		els.example.addEventListener("change", () => {
			if (els.example.value === "") return;
			loadExample(Number(els.example.value));
		});
		els.run.addEventListener("click", runNow);
		els.share.addEventListener("click", share);
		els.exportButton.addEventListener("click", exportWorkspace);
		els.importButton.addEventListener("click", () => els.importFile.click());
		els.importFile.addEventListener("change", importWorkspace);
		els.theme.addEventListener("click", cycleTheme);
		els.view.addEventListener("click", () => {
			state.view = state.view === "tree" ? "raw" : "tree";
			render();
		});
		els.copy.addEventListener("click", copyOutput);
		els.formatSpec.addEventListener("click", () => reformatArea(els.spec, true, "Spec"));
		els.compactSpec.addEventListener("click", () => reformatArea(els.spec, false, "Spec"));
		els.formatInput.addEventListener("click", () => reformatArea(els.input, true, "Input"));
		els.compactInput.addEventListener("click", () => reformatArea(els.input, false, "Input"));

		for (const area of [els.spec, els.input]) {
			area.addEventListener("keydown", indent);
		}
		// Ctrl/Cmd+Enter runs from anywhere, including a select or a button.
		document.addEventListener("keydown", (event) => {
			if ((event.ctrlKey || event.metaKey) && event.key === "Enter" && state.engine) {
				event.preventDefault();
				runNow();
			}
			if (event.key === "Escape" && state.tab === "graph" && state.graphSelected !== "") {
				state.graphSelected = "";
				render();
			}
		});

		els.spec.addEventListener("input", () => {
			validateSoon();
			save();
		});
		els.input.addEventListener("input", () => {
			save();
			// The Review, Fixtures, Diff, Optimize and Lift tabs replay the input
			// pane, so editing the input must refresh witnesses, affected fixtures,
			// run status and verification like editing the spec does.
			if (state.tab === "review" || state.tab === "fixtures" || state.tab === "diff" || state.tab === "optimize" || state.tab === "lift") validateSoon();
		});
	}

	async function start() {
		wire();
		restore();
		const shared = await restoreFromHash();
		const available = fillExamples();
		if (!shared && available.length > 0 && (els.spec.value === "" || isOtherModeExample(els.spec.value))) {
			loadExample(available[0]);
		}
		applyMode();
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
