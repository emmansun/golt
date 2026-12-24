// Scene 4: two rules writing the same output path build an implicit array.
import {
  Scene, C, M, CONTENT, LH, esc,
  card, cardHeight, codeBlock, codeLine, animCodeLine, lineBox, spanX, spanOf, header, narration,
  framesShow, framesWindows, framesFly, arcPoints, chipCircle, writeScene, OUT_DIR,
} from "./lib.mjs";

export function sceneImplicitArray() {
  const T = 13;
  const s = new Scene({
    name: "shift-implicit-array.svg",
    title: "shift: two rules writing the same path",
    desc:
      'Animation. Input key "a" with value "x" and key "b" with value "y" both write to the output path both. First write: both is absent, so it is set to the scalar "x". Second write: both already holds a scalar, so it becomes [old, v]: ["x", "y"]. Output: both = ["x", "y"].',
    dur: T,
  });
  const cw = s.cw;
  const inX = 24, inW = 236;
  const specX = 326, specW = 236;
  const outX = 628, outW = 308;
  const cardY = 64;
  const h = cardHeight(4);
  const base = (i) => cardY + 26 + i * LH;
  const inTextX = inX + 14, specTextX = specX + 14, outTextX = outX + 14;

  const inLines = ["{", '  "a": "x",', '  "b": "y"', "}"];
  const specLines = ["{", '  "a": "both",', '  "b": "both"', "}"];
  const outState1 = '  "both": "x"';
  const outState2 = '  "both": ["x", "y"]';

  card(s, { x: inX, y: cardY, w: inW, h, label: "input", color: C.input });
  card(s, { x: specX, y: cardY, w: specW, h, label: "shift spec", color: C.spec });
  card(s, { x: outX, y: cardY, w: outW, h, label: "output", color: C.output });

  // The three possible states of the destination path.
  const ruleY = 248, ruleH = 48, ruleW = 292;
  const rules = [
    { x: 24, text: "not there yet → set it to v", window: [3.4, 6.2] },
    { x: 334, text: "already an array → append v", window: null },
    { x: 644, text: "already a scalar or object → [old, v]", window: [6.8, 9.6] },
  ];
  rules.forEach((r) => {
    s.add(`<rect x="${r.x}" y="${ruleY}" width="${ruleW}" height="${ruleH}" rx="10" fill="${C.soft}" stroke="${C.line}"/>`);
    if (r.window) {
      s.highlight({
        x: r.x + 1.5,
        y: ruleY + 1.5,
        w: ruleW - 3,
        h: ruleH - 3,
        rx: 9,
        fill: C.specBg,
        stroke: C.spec,
        frames: framesShow(T, r.window[0], r.window[1], { ramp: 0.25 }),
      });
    }
    s.add(`<text x="${r.x + 16}" y="${ruleY + 28.5}" font-size="13" fill="${C.ink}">${esc(r.text)}</text>`);
  });

  s.highlight({ ...lineBox(inX, inW, base(1)), fill: C.inputBg, frames: framesShow(T, 3.0, 5.4) });
  s.highlight({ ...lineBox(specX, specW, base(1)), fill: C.specBg, frames: framesShow(T, 3.0, 5.4) });
  s.highlight({ ...lineBox(inX, inW, base(2)), fill: C.inputBg, frames: framesShow(T, 6.5, 8.4) });
  s.highlight({ ...lineBox(specX, specW, base(2)), fill: C.specBg, frames: framesShow(T, 6.5, 8.4) });
  s.highlight({ ...lineBox(outX, outW, base(1)), fill: C.outputBg, frames: framesWindows(T, [[4.6, 5.4], [8.2, 9.2]]) });

  codeBlock(s, { x: inX, y: cardY, lines: inLines });
  codeBlock(s, { x: specX, y: cardY, lines: specLines });

  codeLine(s, outTextX, base(0), ["{"]);
  animCodeLine(s, {
    id: "outA",
    x: outTextX,
    baseline: base(1),
    segs: [outState1],
    opacity: 0,
    frames: [
      [0, { opacity: 0 }],
      [4.6, { opacity: 0 }],
      [4.85, { opacity: 1 }],
      [8.2, { opacity: 1 }],
      [8.35, { opacity: 0 }],
      [T, { opacity: 0 }],
    ],
  });
  animCodeLine(s, {
    id: "outB",
    x: outTextX,
    baseline: base(1),
    segs: [outState2],
    opacity: 1,
    frames: [
      [0, { opacity: 0 }],
      [8.35, { opacity: 0 }],
      [8.6, { opacity: 1 }],
      [T, { opacity: 1 }],
    ],
  });
  codeLine(s, outTextX, base(2), ["}"]);

  const at = (textX, lineIdx, line, sub) => {
    const [a, b] = spanOf(line, sub);
    return [spanX(textX, a, b, cw), base(lineIdx) - 4.5];
  };
  chipCircle(s, {
    id: "chipX",
    text: "x",
    x: at(inTextX, 1, inLines[1], '"x"')[0],
    y: at(inTextX, 1, inLines[1], '"x"')[1],
    color: C.input,
    frames: framesFly(T, 3.4, 4.6, arcPoints(at(inTextX, 1, inLines[1], '"x"'), at(outTextX, 1, outState1, '"x"'), 222, 8)),
  });
  chipCircle(s, {
    id: "chipY",
    text: "y",
    x: at(inTextX, 2, inLines[2], '"y"')[0],
    y: at(inTextX, 2, inLines[2], '"y"')[1],
    color: C.input,
    frames: framesFly(T, 6.9, 8.2, arcPoints(at(inTextX, 2, inLines[2], '"y"'), at(outTextX, 1, outState2, '"y"'), 222, 8)),
  });

  narration(s, {
    x: M,
    y: 312,
    w: CONTENT,
    h: 64,
    strips: [
      { t0: 0, t1: 3.0, text: "Two rules write to the same output path both. What ends up there depends on what is already there." },
      { t0: 3.0, t1: 6.5, text: 'First write: both is absent, so it is set to the scalar "x".' },
      { t0: 6.5, t1: 9.8, text: 'Second write: both already holds a scalar, so it becomes [old, v]: ["x", "y"].' },
      { t0: 9.8, t1: T, text: "Writing twice to a plain path builds an array in input order — it does not overwrite." },
    ],
  });

  s.add(
    header(s, [
      { label: "input", color: C.input },
      { label: "spec", color: C.spec },
      { label: "output", color: C.output },
    ]),
  );

  return writeScene(s, 394, OUT_DIR);
}

if (process.argv[1] && process.argv[1].endsWith("scene4.mjs")) {
  console.log(sceneImplicitArray());
}
