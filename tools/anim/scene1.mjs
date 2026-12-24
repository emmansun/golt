// Scene 1: literal keys win over computed keys.
import {
  Scene, C, M, CONTENT, LH,
  card, cardHeight, codeBlock, lineBox, colX, header, narration,
  framesShow, framesDip, framesFly, arcPoints,
  chipCircle, pill, writeScene, OUT_DIR,
} from "./lib.mjs";

export function sceneWildcard() {
  const T = 15.5;
  const s = new Scene({
    name: "shift-wildcard-precedence.svg",
    title: "shift: a literal key wins over a wildcard",
    desc:
      "Animation. Input key rating-primary equals the literal spec key rating-primary, so that branch writes 1 to explicit and the pattern key rating-* is not tried. Input key rating-quality has no literal match, so rating-* claims it and appends 2 to captured. Output: explicit 1, captured [2].",
    dur: T,
  });

  const inX = 24, inW = 252;
  const specX = 308, specW = 316;
  const outX = 656, outW = 280;
  const cardY = 64;
  const h = cardHeight(4);
  const base = (i) => cardY + 26 + i * LH;

  card(s, { x: inX, y: cardY, w: inW, h, label: "input", color: C.input });
  card(s, { x: specX, y: cardY, w: specW, h, label: "shift spec", color: C.spec });
  card(s, { x: outX, y: cardY, w: outW, h, label: "output", color: C.output });

  // Highlights behind the code text.
  s.highlight({ ...lineBox(inX, inW, base(1)), fill: C.inputBg, frames: framesShow(T, 3.0, 8.2) });
  s.highlight({ ...lineBox(inX, inW, base(2)), fill: C.inputBg, frames: framesShow(T, 8.2, 12.6) });
  s.highlight({ ...lineBox(specX, specW, base(1)), fill: C.specBg, frames: framesShow(T, 8.2, 12.6) });
  s.highlight({ ...lineBox(specX, specW, base(2)), fill: C.specBg, frames: framesShow(T, 3.0, 8.2) });
  s.highlight({ ...lineBox(outX, outW, base(1)), fill: C.outputBg, frames: framesShow(T, 4.75, 5.85, { ramp: 0.25 }) });
  s.highlight({ ...lineBox(outX, outW, base(2)), fill: C.outputBg, frames: framesShow(T, 9.95, 11.05, { ramp: 0.25 }) });

  codeBlock(s, {
    x: inX,
    y: cardY,
    lines: ["{", '  "rating-primary": 1,', '  "rating-quality": 2', "}"],
  });

  codeBlock(s, {
    x: specX,
    y: cardY,
    lines: [
      "{",
      { id: "specPatRow", segs: ['  "rating-*": "captured[]",'] },
      { id: "specLitRow", segs: ['  "rating-primary": "explicit"'] },
      "}",
    ],
  });
  s.track("specPatRow", framesDip(T, 3.0, 8.2));
  s.track("specLitRow", framesDip(T, 8.2, 12.6));

  // Output: rows start as ghosts and become solid when written.
  codeBlock(s, {
    x: outX,
    y: cardY,
    lines: [
      "{",
      { id: "out1", segs: ['  "explicit": 1,'] },
      { id: "out2", segs: ['  "captured": [2]'] },
      "}",
    ],
  });
  s.track("out1", [
    [0, { opacity: 0.22 }],
    [4.75, { opacity: 0.22 }],
    [5.1, { opacity: 1 }],
    [T, { opacity: 1 }],
  ]);
  s.track("out2", [
    [0, { opacity: 0.22 }],
    [9.95, { opacity: 0.22 }],
    [10.3, { opacity: 1 }],
    [T, { opacity: 1 }],
  ]);

  // "not tried" label beside the pattern rule while the literal key wins.
  pill(s, {
    id: "notTried",
    cx: specX + specW - 62,
    cy: base(1) - 4,
    text: "not tried",
    fill: C.badBg,
    stroke: C.bad,
    color: C.bad,
    frames: framesShow(T, 3.3, 8.2, { ramp: 0.25 }),
  });

  // Value chips.
  const inTextX = inX + 14;
  const outTextX = outX + 14;
  const p1 = [colX(inTextX, 20), base(1) - 4.5];
  const p1out = [colX(outTextX, 14), base(1) - 4.5];
  chipCircle(s, {
    id: "chip1",
    text: "1",
    x: p1[0],
    y: p1[1],
    color: C.input,
    frames: framesFly(T, 3.5, 4.75, arcPoints(p1, p1out, 198, 8)),
  });
  const p2 = [colX(inTextX, 20), base(2) - 4.5];
  const p2out = [colX(outTextX, 15), base(2) - 4.5];
  chipCircle(s, {
    id: "chip2",
    text: "2",
    x: p2[0],
    y: p2[1],
    color: C.input,
    frames: framesFly(T, 8.7, 9.95, arcPoints(p2, p2out, 198, 8)),
  });

  narration(s, {
    x: M,
    y: 222,
    w: CONTENT,
    h: 64,
    strips: [
      { t0: 0, t1: 3.0, text: "Two input keys meet a literal spec key and a pattern key. The order of decision is fixed." },
      { t0: 3.0, t1: 8.2, text: '"rating-primary" equals the literal spec key, so that branch writes explicit; rating-* is not tried.' },
      { t0: 8.2, t1: 12.6, text: 'No literal key matches "rating-quality": rating-* claims it and appends 2 to captured[].' },
      { t0: 12.6, t1: T, text: "Literal keys win and short-circuit; rating-primary is never also written to captured." },
    ],
  });

  s.add(
    header(s, [
      { label: "input", color: C.input },
      { label: "spec", color: C.spec },
      { label: "output", color: C.output },
    ]),
  );

  return writeScene(s, 304, OUT_DIR);
}

if (process.argv[1] && process.argv[1].endsWith("scene1.mjs")) {
  console.log(sceneWildcard());
}

