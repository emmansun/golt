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
		theme: document.getElementById("theme"),
		view: document.getElementById("view"),
		tabOutput: document.getElementById("tabOutput"),
		tabTrace: document.getElementById("tabTrace"),
		tabReview: document.getElementById("tabReview"),
		tabSpec: document.getElementById("tabSpec"),
		version: document.getElementById("version")
	};

	const keys = {
		spec: "golt.spec",
		input: "golt.input",
		mode: "golt.mode",
		theme: "golt.theme",
		baseline: "golt.baseline"
	};
	const themes = ["auto", "light", "dark"];
	const modes = ["spec", "mapping"];
	const state = {
		engine: null,
		raw: "",
		spec: "",
		report: null,
		view: "tree",
		tab: "output",
		gate: 0,
		baseline: "",
		review: emptyReview()
	};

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
			affectedFixtures: globalThis.goltAffectedFixtures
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
		if (!mapping && state.tab === "spec") {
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
		const started = performance.now();
		let specText = els.spec.value;
		const table = mode() === "mapping";
		state.raw = "";
		state.spec = "";
		state.report = null;
		state.review = emptyReview();
		if (table) {
			const compiled = parse(state.engine.compileTable(specText));
			if (!compiled.ok) {
				computeReview(true, compiled.error, true);
				render();
				setNote(els.inputNote, "");
				setNote(els.specNote, compiled.error, "error");
				setStatus("The table was refused in " + elapsedSince(started) + " ms.", "error");
				return;
			}
			state.spec = compiled.out;
			specText = compiled.out;
		}
		computeReview(table, "", true);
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

	function computeReview(table, tableError, full) {
		const review = emptyReview();
		state.review = review;
		if (!state.engine || typeof state.engine.lintTable !== "function") return;
		review.lint = engineReport(table ? state.engine.lintTable(els.spec.value) : state.engine.lintSpec(els.spec.value));
		if (!table || !full) return;
		review.tableError = tableError;
		if (tableError !== "") return;
		review.witnesses = engineReport(state.engine.witnesses(els.spec.value, els.input.value));
		if (state.baseline !== "") {
			review.affected = engineReport(state.engine.affectedFixtures(state.baseline, els.spec.value, els.input.value));
		}
	}

	function validateSoon() {
		clearTimeout(state.gate);
		state.gate = setTimeout(validate, 400);
	}

	function validate() {
		if (!state.engine) return;
		const table = mode() === "mapping";
		const full = state.tab === "review";
		if (table) {
			const reply = parse(state.engine.compileTable(els.spec.value));
			if (!reply.ok) {
				computeReview(true, reply.error, full);
				setNote(els.specNote, reply.error, "error");
				if (full) render();
				return;
			}
			let count = "";
			try {
				const steps = JSON.parse(reply.out);
				count = " (" + steps.length + (steps.length === 1 ? " step" : " steps") + ")";
			} catch (err) {
				// The compiler only ever answers with a JSON array; showing the
				// note without a count beats hiding a successful compile.
			}
			computeReview(true, "", full);
			setNote(els.specNote, "Table compiles" + count + ".", "ok");
			if (full) render();
			return;
		}
		const reply = parse(state.engine.compile(els.spec.value));
		computeReview(false, "", full);
		if (reply.ok) {
			setNote(els.specNote, "Spec loads.", "ok");
		} else {
			setNote(els.specNote, reply.error, "error");
		}
		if (full) render();
	}

	// — rendering —

	function renderTabs() {
		els.tabOutput.setAttribute("aria-pressed", String(state.tab === "output"));
		els.tabTrace.setAttribute("aria-pressed", String(state.tab === "trace"));
		els.tabReview.setAttribute("aria-pressed", String(state.tab === "review"));
		els.tabSpec.setAttribute("aria-pressed", String(state.tab === "spec"));
		els.view.hidden = state.tab !== "output";
		els.view.textContent = state.view === "tree" ? "show raw" : "show tree";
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
		if (state.tab === "spec") {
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
		const hasFixture = els.input.value.trim() !== "";
		wrap.append(statRow(
			chip(witnesses.length > 0 ? "stat warn" : "stat", witnesses.length + (witnesses.length === 1 ? " witness" : " witnesses")),
			chip(gaps.length > 0 ? "stat warn" : "stat", gaps.length + " without witness")
		));
		if (!hasFixture) {
			wrap.append(gapLine("The Input pane is empty, so every reachable rule and lookup entry is a candidate.", ""));
		}
		if (witnesses.length === 0 && gaps.length === 0) {
			wrap.append(gapLine(hasFixture ? "No coverage gaps — the input covers every reachable rule and lookup entry." : "No coverage gaps.", "ok"));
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
			line.append(use);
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
		const reply = review.affected;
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
			wrap.append(gapLine("Enter an Input document to replay it against both tables.", ""));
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
		const payload = JSON.stringify({ s: els.spec.value, i: els.input.value, m: mode() });
		history.replaceState(null, "", "#p=" + (await pack(payload)));
		try {
			await navigator.clipboard.writeText(location.href);
			setStatus("Link copied. It carries the rules, the input and the mode, and nothing else.", "ok");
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
		if (state.tab === "review") render();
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
		if (tab === "review" && state.engine) {
			runNow();
			return;
		}
		render();
	}

	function wire() {
		els.mode.addEventListener("change", () => {
			applyMode();
			const available = fillExamples();
			if (available.length > 0) {
				loadExample(available[0]);
				return;
			}
			save();
			validate();
			runNow();
		});
		els.tabOutput.addEventListener("click", () => selectTab("output"));
		els.tabTrace.addEventListener("click", () => selectTab("trace"));
		els.tabReview.addEventListener("click", () => selectTab("review"));
		els.tabSpec.addEventListener("click", () => selectTab("spec"));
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
		els.input.addEventListener("input", () => {
			save();
			// The Review tab replays the input pane, so editing the input must
			// refresh witnesses and affected fixtures like editing the spec does.
			if (state.tab === "review") validateSoon();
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
