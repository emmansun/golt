// Scene 5b: #(TEXT) writes a constant chosen by the matched branch.
import {
  Scene, C, M, CONTENT, LH,
  mark, card, cardHeight, codeBlock, codeLine, animCodeLine, lineBox, spanX, spanOf, header, narration,
  framesShow, framesWindows, framesDip, framesFly, arcPoints, chipBox, slotFlash, writeScene, OUT_DIR,
} from "./lib.mjs";

export function sceneConstant() {
  const T = 11;
  const s = new Scene({
    name: "shift-synthetic-constant.svg",
    title: "shift: # writes a constant chosen by the branch",
    desc:
      "Animation. With status active, the literal spec key active matches and its #(ACTIVE) branch writes the constant ACTIVE to statusLabel. Then the input changes to status paused; no literal key matches, so * runs and its #(OTHER) branch writes OTHER. The input value itself is never copied to the output.",
    dur: T,
  });
  const cw = s.cw;
  const inX = 24, inW = 228;
  const specX = 282, specW = 384;
  const outX = 696, outW = 240;
  const cardY = 64;
  const h = cardHeight(6);
  const base = (i) => cardY + 26 + i * LH;
  const inTextX = inX + 14, specTextX = specX + 14, outTextX = outX + 14;

  const inActive = '  "status": "active"';
  const inPaused = '  "status": "paused"';
  const specLines = [
    "{",
    '  "status": {',
    '    "active": {"#(ACTIVE)": "statusLabel"},',
    '    "*": {"#(OTHER)": "statusLabel"}',
    "  }",
    "}",
  ];
  const outA = '  "statusLabel": "ACTIVE"';
  const outB = '  "statusLabel": "OTHER"';

  card(s, { x: inX, y: cardY, w: inW, h, label: "input", color: C.input });
  card(s, { x: specX, y: cardY, w: specW, h, label: "shift spec", color: C.spec });
  card(s, { x: outX, y: cardY, w: outW, h, label: "output", color: C.output });

  s.highlight({ ...lineBox(inX, inW, base(1)), fill: C.inputBg, frames: framesShow(T, 0.6, 8.0) });
  s.highlight({ ...lineBox(specX, specW, base(2)), fill: C.specBg, frames: framesShow(T, 0.6, 4.4) });
  s.highlight({ ...lineBox(specX, specW, base(3)), fill: C.specBg, frames: framesShow(T, 4.4, 8.0) });
  s.highlight({ ...lineBox(outX, outW, base(1)), fill: C.outputBg, frames: framesWindows(T, [[2.6, 3.5], [6.4, 7.4]]) });

  const slot = (line, sub, frames) => {
    const [a, b] = spanOf(line, sub);
    slotFlash(s, { x: outTextX + a * cw - 1, w: (b - a + 1) * cw + 2, y: base(1) - 17, frames });
  };
  slot(outA, '"ACTIVE"', framesShow(T, 2.6, 3.4, { ramp: 0.2 }));
  slot(outB, '"OTHER"', framesShow(T, 6.4, 7.2, { ramp: 0.2 }));

  codeLine(s, inTextX, base(0), ["{"]);
  animCodeLine(s, {
    id: "inActive",
    x: inTextX,
    baseline: base(1),
    segs: [inActive],
    opacity: 0,
    frames: [
      [0, { opacity: 1 }],
      [4.4, { opacity: 1 }],
      [4.55, { opacity: 0 }],
      [T, { opacity: 0 }],
    ],
  });
  animCodeLine(s, {
    id: "inPaused",
    x: inTextX,
    baseline: base(1),
    segs: [inPaused],
    opacity: 1,
    frames: [
      [0, { opacity: 0 }],
      [4.55, { opacity: 0 }],
      [4.75, { opacity: 1 }],
      [T, { opacity: 1 }],
    ],
  });
  codeLine(s, inTextX, base(2), ["}"]);

  codeBlock(s, {
    x: specX,
    y: cardY,
    lines: [
      specLines[0],
      specLines[1],
      { id: "specActiveRow", segs: mark(specLines[2], [{ sub: "#(ACTIVE)", fill: C.spec }]) },
      { id: "specStarRow", segs: mark(specLines[3], [{ sub: "#(OTHER)", fill: C.spec }]) },
      specLines[4],
      specLines[5],
    ],
  });
  s.track("specStarRow", framesDip(T, 0.6, 4.4));
  s.track("specActiveRow", framesDip(T, 4.4, 8.0));

  codeLine(s, outTextX, base(0), ["{"]);
  animCodeLine(s, {
    id: "outA",
    x: outTextX,
    baseline: base(1),
    segs: [outA],
    opacity: 0,
    frames: [
      [0, { opacity: 0 }],
      [2.6, { opacity: 0 }],
      [2.85, { opacity: 1 }],
      [4.35, { opacity: 1 }],
      [4.55, { opacity: 0 }],
      [T, { opacity: 0 }],
    ],
  });
  animCodeLine(s, {
    id: "outB",
    x: outTextX,
    baseline: base(1),
    segs: [outB],
    opacity: 1,
    frames: [
      [0, { opacity: 0 }],
      [6.55, { opacity: 0 }],
      [6.8, { opacity: 1 }],
      [T, { opacity: 1 }],
    ],
  });
  codeLine(s, outTextX, base(2), ["}"]);

  const atSpec = (lineIdx, line, sub) => {
    const [a, b] = spanOf(line, sub);
    return [spanX(specTextX, a, b, cw), base(lineIdx) - 4.5];
  };
  const atOut = (line, sub) => {
    const [a, b] = spanOf(line, sub);
    return [spanX(outTextX, a, b, cw), base(1) - 4.5];
  };
  const fly = (id, text, from, to, t0, t1) =>
    chipBox(s, { id, text, x: from[0], y: from[1], fill: C.spec, frames: framesFly(T, t0, t1, arcPoints(from, to, 246, 8)) });

  fly("chipActive", "ACTIVE", atSpec(2, specLines[2], "#(ACTIVE)"), atOut(outA, '"ACTIVE"'), 1.4, 2.6);
  fly("chipOther", "OTHER", atSpec(3, specLines[3], "#(OTHER)"), atOut(outB, '"OTHER"'), 5.2, 6.4);


  narration(s, {
    x: M,
    y: 270,
    w: CONTENT,
    h: 64,
    strips: [
      { t0: 0, t1: 4.4, text: "#(TEXT) writes a constant from the spec; the input value only picks the branch. active hits the literal key." },
      { t0: 4.4, t1: 8.0, text: "With status = paused no literal key matches, so * runs; its branch writes the constant OTHER." },
      { t0: 8.0, t1: T, text: "Same spec, different input: the matched branch decides which constant is written." },
    ],
  });

  s.add(
    header(s, [
      { label: "input", color: C.input },
      { label: "spec", color: C.spec },
      { label: "output", color: C.output },
    ]),
  );

  return writeScene(s, 352, OUT_DIR);
}

if (process.argv[1] && process.argv[1].endsWith("scene5b.mjs")) {
  console.log(sceneConstant());
}
