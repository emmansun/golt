// Shared helpers for generating the animated shift walkthrough SVGs.
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

// The SVGs are written into the repository's docs/images directory.
export const OUT_DIR = path.join(path.dirname(fileURLToPath(import.meta.url)), "..", "..", "docs", "images");

export const FONT_MONO = `ui-monospace, SFMono-Regular, Menlo, Consolas, "DejaVu Sans Mono", "Liberation Mono", monospace`;
export const FONT_SANS = `system-ui, -apple-system, "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif`;

export const C = {
  ink: "#1f2328",
  muted: "#656d76",
  line: "#d0d7de",
  soft: "#f6f8fa",
  input: "#0969da",
  inputBg: "#ddf4ff",
  spec: "#9a6700",
  specBg: "#fff8c5",
  output: "#1a7f37",
  outputBg: "#dafbe1",
  ref: "#8250df",
  refBg: "#fbefff",
  bad: "#cf222e",
  badBg: "#ffebe9",
};

export const W = 960;
export const M = 24;
export const CONTENT = W - 2 * M;
export const CODE = 13.5;
export const CW = 8.15;
export const LH = 24;

export function esc(s) {
  return String(s)
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;");
}

function escAttr(s) {
  return esc(s).replace(/"/g, "&quot;");
}

export function attrs(obj) {
  return Object.entries(obj)
    .filter(([, v]) => v !== undefined && v !== null && v !== false)
    .map(([k, v]) => `${k}="${escAttr(v)}"`)
    .join(" ");
}

// Split a plain code string into segments, marking substrings for colour or animation.
export function mark(str, marks = []) {
  let segs = [{ t: str }];
  for (const m of marks) {
    const next = [];
    for (const s of segs) {
      if (s.id || s.fill) {
        next.push(s);
        continue;
      }
      let from = 0;
      let idx;
      while ((idx = s.t.indexOf(m.sub, from)) !== -1) {
        if (idx > from) next.push({ t: s.t.slice(from, idx) });
        next.push({ t: m.sub, fill: m.fill, id: m.id, fillAnim: m.fillAnim });
        from = idx + m.sub.length;
      }
      if (from < s.t.length) next.push({ t: s.t.slice(from) });
    }
    segs = next;
  }
  return segs;
}

// Parse [[t, props], ...] into a deduplicated, time-sorted keyframe list.
function normalizeFrames(T, frames) {
  const out = [];
  for (const [t, props] of frames) {
    const clamped = Math.max(0, Math.min(T, t));
    out.push([clamped, props]);
  }
  out.sort((a, b) => a[0] - b[0]);
  const dedup = [];
  for (const f of out) {
    const last = dedup[dedup.length - 1];
    if (last && Math.abs(last[0] - f[0]) < 1e-6) {
      dedup[dedup.length - 1] = [f[0], { ...last[1], ...f[1] }];
    } else {
      dedup.push(f);
    }
  }
  return dedup;
}

function cssText(props) {
  return Object.entries(props)
    .filter(([, v]) => v !== undefined && v !== null)
    .map(([k, v]) => {
      if (k === "opacity" || typeof v === "number") return `${k}:${+Number(v).toFixed(3)}`;
      return `${k}:${v}`;
    })
    .join(";");
}

export class Scene {
  constructor({ name, width = W, title, desc, dur, code = CODE, cw = CW }) {
    this.name = name;
    this.width = width;
    this.title = title;
    this.desc = desc;
    this.dur = dur;
    this.code = code;
    this.cw = cw;
    this.body = [];
    this.css = [];
    this.seq = 0;
    this.height = 0;
  }

  uid(prefix = "a") {
    this.seq += 1;
    return `${prefix}${this.seq}`;
  }

  add(s) {
    this.body.push(s);
    return this;
  }

  anim(id, tag, baseAttrs, frames, content = null) {
    this.track(id, frames);
    const a = attrs({ id, class: "a", ...baseAttrs });
    if (content === null) return `<${tag} ${a}/>`;
    return `<${tag} ${a}>${content}</${tag}>`;
  }

  // Register the infinite CSS animation for an already emitted element.
  track(id, frames) {
    const list = normalizeFrames(this.dur, frames);
    const parts = [];
    for (const [t, props] of list) {
      const pct = +((t / this.dur) * 100).toFixed(3);
      parts.push(`${pct}%{${cssText(props)}}`);
    }
    const kf = `${id}k`;
    this.css.push(`#${id}{animation:${kf} ${this.dur}s linear infinite}`);
    this.css.push(`@keyframes ${kf}{${parts.join("")}}`);
  }

  // A rect used as a highlight behind a code line.
  highlight({ x, y, w, h = 23, fill, stroke, frames, rx = 5 }) {
    const id = this.uid("hl");
    this.body.push(this.anim(id, "rect", { x, y, width: w, height: h, rx, fill, stroke, "stroke-width": stroke ? 1.2 : undefined, opacity: 0 }, frames));
    return id;
  }

  render(height) {
    this.height = height;
    const style = `
text{font-family:${FONT_SANS}}
.mono{font-family:${FONT_MONO};font-size:${this.code}px;white-space:pre}
.sans{font-family:${FONT_SANS}}
.a{transform-box:view-box}
@media (prefers-reduced-motion: reduce){.a{animation:none !important}}
${this.css.join("\n")}`.trim();
    return `<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${this.width} ${height}" width="${this.width}" height="${height}" role="img" aria-labelledby="t d">
<title id="t">${esc(this.title)}</title>
<desc id="d">${esc(this.desc)}</desc>
<style>${style}</style>
<rect x="1" y="1" width="${this.width - 2}" height="${height - 2}" rx="14" fill="#ffffff" stroke="${C.line}"/>
${this.body.join("\n")}
</svg>
`;
  }
}

// ---------- frame builders ----------

export function framesShow(T, t0, t1, { peak = 1, base = 0, ramp = 0.28 } = {}) {
  const a = Math.min(t1 - 0.01, t0 + ramp);
  const b = Math.max(a, t1 - ramp);
  return [
    [0, { opacity: base }],
    [t0, { opacity: base }],
    [a, { opacity: peak }],
    [b, { opacity: peak }],
    [t1, { opacity: base }],
    [T, { opacity: base }],
  ];
}

export function framesReveal(T, t, { before = 0, after = 1, ramp = 0.35 } = {}) {
  return [
    [0, { opacity: before }],
    [t, { opacity: before }],
    [t + ramp, { opacity: after }],
    [T, { opacity: after }],
  ];
}

export function framesPulse(T, t, { peak = 1, hold = 0.5, ramp = 0.25 } = {}) {
  return framesShow(T, t, t + hold + 2 * ramp, { peak, base: 0, ramp });
}

export function framesDip(T, t0, t1, { low = 0.32, ramp = 0.3 } = {}) {
  return [
    [0, { opacity: 1 }],
    [t0, { opacity: 1 }],
    [t0 + ramp, { opacity: low }],
    [t1 - ramp, { opacity: low }],
    [t1, { opacity: 1 }],
    [T, { opacity: 1 }],
  ];
}

// Several show windows for one element in a single loop.
export function framesWindows(T, windows, { peak = 1, base = 0, ramp = 0.25 } = {}) {
  const frames = [[0, { opacity: base }]];
  for (const [t0, t1] of windows) {
    const a = Math.min(t1 - 0.01, t0 + ramp);
    const b = Math.max(a, t1 - ramp);
    frames.push([t0, { opacity: base }], [a, { opacity: peak }], [b, { opacity: peak }], [t1, { opacity: base }]);
  }
  frames.push([T, { opacity: base }]);
  return frames;
}

// Quadratic Bezier sampled with ease-in-out timing, for token flight.
export function arcPoints(from, to, midY, n = 7) {
  const p0 = { x: from[0], y: from[1] };
  const p2 = { x: to[0], y: to[1] };
  const xm = (p0.x + p2.x) / 2;
  // control point so that the midpoint of the curve sits at (xm, midY)
  const p1 = { x: 2 * xm - (p0.x + p2.x) / 2, y: 2 * midY - (p0.y + p2.y) / 2 };
  const pts = [];
  for (let i = 0; i <= n; i += 1) {
    const u = i / n;
    const s = 0.5 - 0.5 * Math.cos(Math.PI * u);
    const x = (1 - s) * (1 - s) * p0.x + 2 * (1 - s) * s * p1.x + s * s * p2.x;
    const y = (1 - s) * (1 - s) * p0.y + 2 * (1 - s) * s * p1.y + s * s * p2.y;
    pts.push([x, y]);
  }
  return pts;
}

export function framesFly(T, t0, t1, points, { fade = 0.16 } = {}) {
  const [x0, y0] = points[0];
  const out = [
    [0, { opacity: 0, transform: "translate(0px,0px)" }],
    [t0, { opacity: 0, transform: "translate(0px,0px)" }],
    [t0 + fade, { opacity: 1, transform: "translate(0px,0px)" }],
  ];
  const n = points.length - 1;
  for (let i = 1; i <= n; i += 1) {
    const t = t0 + fade + ((t1 - fade - t0 - fade) * i) / n;
    const [x, y] = points[i];
    out.push([t, { opacity: 1, transform: `translate(${(x - x0).toFixed(1)}px,${(y - y0).toFixed(1)}px)` }]);
  }
  out.push([t1, { opacity: 0, transform: `translate(${(points[n][0] - x0).toFixed(1)}px,${(points[n][1] - y0).toFixed(1)}px)` }]);
  out.push([T, { opacity: 0, transform: `translate(${(points[n][0] - x0).toFixed(1)}px,${(points[n][1] - y0).toFixed(1)}px)` }]);
  return out;
}

// ---------- drawing helpers ----------

export function header(scene, legend) {
  const parts = [];
  parts.push(
    `<text x="${M}" y="32" class="sans" font-size="15" font-weight="700" fill="${C.ink}">${esc(scene.title)}</text>`,
  );
  if (legend && legend.length) {
    let x = W - M;
    const items = [];
    for (let i = legend.length - 1; i >= 0; i -= 1) {
      const item = legend[i];
      const tw = item.label.length * 6.6;
      x -= tw;
      items.unshift(
        `<circle cx="${(x - 10).toFixed(1)}" cy="27" r="4.5" fill="${item.color}"/><text x="${x.toFixed(1)}" y="31.5" class="sans" font-size="12" fill="${C.muted}">${esc(item.label)}</text>`,
      );
      x -= 26;
    }
    parts.push(...items);
  }
  return parts.join("\n");
}

export function card(scene, { x, y, w, h, label, color }) {
  scene.add(
    `<text x="${x + 2}" y="${y - 8}" class="sans" font-size="11" font-weight="700" letter-spacing="1" fill="${color}">${esc(label.toUpperCase())}</text>`,
  );
  scene.add(
    `<rect x="${x}" y="${y}" width="${w}" height="${h}" rx="10" fill="${C.soft}" stroke="${C.line}"/>`,
  );
}

export function codeLine(scene, x, baseline, segs, { id } = {}) {
  const inner = segs
    .map((s) => {
      if (typeof s === "string") return `<tspan>${esc(s)}</tspan>`;
      const a = attrs({ fill: s.fill, id: s.id });
      return `<tspan${a ? " " + a : ""}>${esc(s.t)}</tspan>`;
    })
    .join("");
  const textId = id ? ` id="${id}"` : "";
  scene.add(`<text${textId} x="${x}" y="${baseline}" class="mono" fill="${C.ink}" xml:space="preserve">${inner}</text>`);
}

// One code line whose whole element fades in and out; the opacity attribute is
// the finished state shown when animation is disabled.
export function animCodeLine(scene, { id, x, baseline, segs, opacity = 1, frames }) {
  const inner = segs
    .map((s) => {
      if (typeof s === "string") return `<tspan>${esc(s)}</tspan>`;
      const a = attrs({ fill: s.fill });
      return `<tspan${a ? " " + a : ""}>${esc(s.t)}</tspan>`;
    })
    .join("");
  scene.add(scene.anim(id, "text", { x, y: baseline, class: "mono a", fill: C.ink, "xml:space": "preserve", opacity }, frames, inner));
}

// 0-based character span of a substring inside one code line.
export function spanOf(line, sub) {
  const i = line.indexOf(sub);
  if (i < 0) throw new Error(`"${sub}" is not in: ${line}`);
  return [i, i + sub.length - 1];
}

// Draw a block of code lines; returns layout info per line.
export function codeBlock(scene, { x, y, lines, lh = LH, groupIds = [] }) {
  const textX = x + 14;
  const out = [];
  lines.forEach((line, i) => {
    const baseline = y + 26 + i * lh;
    const segs = Array.isArray(line) ? line : typeof line === "string" ? [line] : line.segs;
    const lid = groupIds[i] || (line && line.id) || undefined;
    let text;
    const inner = segs
      .map((s) => {
        if (typeof s === "string") return `<tspan>${esc(s)}</tspan>`;
        const a = attrs({ fill: s.fill, id: s.id });
        return `<tspan${a ? " " + a : ""}>${esc(s.t)}</tspan>`;
      })
      .join("");
    text = `<text x="${textX}" y="${baseline}" class="mono" fill="${C.ink}" xml:space="preserve">${inner}</text>`;
    if (lid) text = `<g id="${lid}" class="a">${text}</g>`;
    scene.add(text);
    out.push({ baseline, top: baseline - 17, mid: baseline - 4.5, textX });
  });
  return out;
}

export function cardHeight(lines, lh = LH) {
  return 40 + (lines - 1) * lh;
}

export function lineBox(cardX, cardW, baseline) {
  return { x: cardX + 8, y: baseline - 17, w: cardW - 16, h: 23 };
}

// x centre of the 0-based character column `col` in a code line.
export function colX(textX, col, cw = CW) {
  return textX + (col + 0.5) * cw;
}

// x centre of the character span [a, b] (inclusive).
export function spanX(textX, a, b, cw = CW) {
  return textX + ((a + b + 1) / 2) * cw;
}

// A caption line above a row, mixing plain sans text with mono tokens.
export function caption(scene, x, y, parts) {
  const inner = parts
    .map((p) => {
      if (typeof p === "string") return `<tspan>${esc(p)}</tspan>`;
      if (p.mono) {
        return `<tspan font-family="${escAttr(FONT_MONO)}" font-size="${p.size || 13.5}" fill="${p.fill || C.ink}">${esc(p.t)}</tspan>`;
      }
      return `<tspan fill="${p.fill || C.ink}">${esc(p.t)}</tspan>`;
    })
    .join("");
  scene.add(`<text x="${x}" y="${y}" font-size="13" fill="${C.ink}" xml:space="preserve">${inner}</text>`);
}

export function chipCircle(scene, { id, text, x, y, color, frames }) {
  const fs = text.length > 1 ? 11 : 12.5;
  scene.add(
    `<g ${attrs({ id, class: "a", opacity: 0 })}>` +
      `<circle cx="${x.toFixed(1)}" cy="${y.toFixed(1)}" r="12.5" fill="${color}"/>` +
      `<text x="${x.toFixed(1)}" y="${(y + 4.2).toFixed(1)}" text-anchor="middle" font-size="${fs}" font-weight="700" fill="#ffffff" font-family="${escAttr(FONT_SANS)}">${esc(text)}</text>` +
      `</g>`,
  );
  scene.track(id, frames);
}

export function chipBox(scene, { id, text, x, y, fill, color = "#ffffff", frames, padX = 9, size = 12 }) {
  const w = Math.round(text.length * size * 0.62 + padX * 2);
  const h = 24;
  scene.add(
    `<g ${attrs({ id, class: "a", opacity: 0 })}>` +
      `<rect x="${(x - w / 2).toFixed(1)}" y="${(y - h / 2).toFixed(1)}" width="${w}" height="${h}" rx="7" fill="${fill}"/>` +
      `<text x="${x}" y="${(y + 4.2).toFixed(1)}" text-anchor="middle" font-size="${size}" font-weight="700" fill="${color}" font-family="${escAttr(FONT_SANS)}">${esc(text)}</text>` +
      `</g>`,
  );
  scene.track(id, frames);
}

// A small rounded label (static text inside an animated group).
export function pill(scene, { id, cx, cy, text, fill, stroke, color, frames, size = 11, padX = 8, h = 20 }) {
  const w = Math.round(text.length * size * 0.6 + padX * 2);
  scene.add(
    `<g ${attrs({ id, class: "a", opacity: 0 })}>` +
      `<rect x="${(cx - w / 2).toFixed(1)}" y="${(cy - h / 2).toFixed(1)}" width="${w}" height="${h}" rx="${h / 2}" fill="${fill}"${stroke ? ` stroke="${stroke}"` : ""}/>` +
      `<text x="${cx}" y="${(cy + 4).toFixed(1)}" text-anchor="middle" font-size="${size}" font-weight="700" fill="${color}" font-family="${escAttr(FONT_SANS)}">${esc(text)}</text>` +
      `</g>`,
  );
  scene.track(id, frames);
}

// A soft highlight over one output slot, pulsing when a value lands there.
export function slotFlash(scene, { x, y, w, h = 22, frames, fill = C.outputBg, stroke = C.output }) {
  scene.add(
    scene.anim(
      scene.uid("fl"),
      "rect",
      { x, y, width: w, height: h, rx: 5, fill, stroke, "stroke-width": 1, opacity: 0 },
      frames,
    ),
  );
}

// Register animation for an element that was emitted with a custom group markup.

export function narration(scene, { x, y, w, h, strips }) {
  scene.add(`<rect x="${x}" y="${y}" width="${w}" height="${h}" rx="10" fill="${C.soft}" stroke="${C.line}"/>`);
  scene.add(`<rect x="${x + 14}" y="${y + 16}" width="4" height="${h - 32}" rx="2" fill="${C.line}"/>`);
  strips.forEach((s, i) => {
    const isLast = i === strips.length - 1;
    const id = scene.uid("nar");
    const frames = isLast
      ? [
          [0, { opacity: 0 }],
          [s.t0, { opacity: 0 }],
          [s.t0 + 0.22, { opacity: 1 }],
          [scene.dur, { opacity: 1 }],
        ]
      : framesShow(scene.dur, s.t0, s.t1, { peak: 1, base: 0, ramp: 0.22 });
    scene.add(
      scene.anim(
        id,
        "text",
        {
          x: x + 30,
          y: y + (s.dy || 38),
          "font-size": "14.5",
          fill: s.color || C.ink,
          opacity: isLast ? undefined : 0,
        },
        frames,
        esc(s.text),
      ),
    );
  });
}

export function writeScene(scene, height, outDir) {
  const svg = scene.render(height);
  fs.mkdirSync(outDir, { recursive: true });
  const file = path.join(outDir, scene.name);
  fs.writeFileSync(file, svg, "utf8");
  return { file, bytes: Buffer.byteLength(svg) };
}
