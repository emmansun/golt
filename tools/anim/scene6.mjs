// Scene 6: the special right-hand sides "" (write at root) and null (discard).
import {
  Scene, C, M, CONTENT, LH,
  mark, caption, card, cardHeight, codeBlock, lineBox, spanX, spanOf, header, narration,
  framesShow, framesReveal, framesFly, arcPoints, chipBox, chipCircle, pill, slotFlash, writeScene, OUT_DIR,
} from "./lib.mjs";

export function sceneSpecialRhs() {
  const T = 12.5;
  const s = new Scene({
    name: "shift-special-rhs.svg",
    title: 'shift: what "" and null do on the right-hand side',
    desc:
      'Animation with two rows. Row A: wrap.contents with right-hand side "" writes its value {"a": 1} at the output root, so the wrapper keys disappear and the output is {"a": 1}. Row B: right-hand side null claims input key a but writes nothing; only b is written, so the output is {"b": 2}.',
    dur: T,
  });
  const cw = s.cw;
  const inX = 24, inW = 236;
  const specX = 340, specW = 240;
  const outX = 660, outW = 276;
  const inTextX = inX + 14, specTextX = specX + 14, outTextX = outX + 14;
  const yA = 84;
  const baseA = (i) => yA + 26 + i * LH;
  const hA = cardHeight(5);
  const yB = 292;
  const baseB = (i) => yB + 26 + i * LH;
  const hB = cardHeight(4);

  const inALines = ["{", '  "wrap": {', '    "contents": {"a": 1}', "  }", "}"];
  const specALines = ["{", '  "wrap": {', '    "contents": ""', "  }", "}"];
  const outA1 = '  "a": 1';
  const inBLines = ["{", '  "a": 1,', '  "b": 2', "}"];
  const specBLines = ["{", '  "a": null,', '  "b": "b"', "}"];
  const outB1 = '  "b": 2';

  caption(s, 24, 54, [{ t: '""', mono: true, fill: C.spec, size: 14 }, " writes at the output root — the wrapper keys disappear (unwrap)."]);
  caption(s, 24, 262, [{ t: "null", mono: true, fill: C.bad, size: 14 }, " matches an input key but writes nothing: the value is discarded."]);

  // Row A: "" writes at the root.
  card(s, { x: inX, y: yA, w: inW, h: hA, label: "input", color: C.input });
  card(s, { x: specX, y: yA, w: specW, h: hA, label: "shift spec", color: C.spec });
  card(s, { x: outX, y: yA, w: outW, h: hA, label: "output", color: C.output });
  s.highlight({ ...lineBox(inX, inW, baseA(2)), fill: C.inputBg, frames: framesShow(T, 0.6, 2.8) });
  s.highlight({ ...lineBox(specX, specW, baseA(2)), fill: C.specBg, frames: framesShow(T, 0.6, 2.8) });
  s.highlight({ ...lineBox(outX, outW, baseA(1)), fill: C.outputBg, frames: framesShow(T, 2.4, 3.4, { ramp: 0.25 }) });

  const slot = (baseFn, lineIdx, line, sub, frames) => {
    const [a, b] = spanOf(line, sub);
    slotFlash(s, { x: outTextX + a * cw - 1, w: (b - a + 1) * cw + 2, y: baseFn(lineIdx) - 17, frames });
  };
  slot(baseA, 1, outA1, "1", framesShow(T, 2.4, 3.0, { ramp: 0.2 }));

  codeBlock(s, { x: inX, y: yA, lines: inALines });
  codeBlock(s, {
    x: specX,
    y: yA,
    lines: [
      specALines[0],
      specALines[1],
      mark(specALines[2], [{ sub: '""', fill: C.spec }]),
      specALines[3],
      specALines[4],
    ],
  });
  codeBlock(s, { x: outX, y: yA, lines: ["{", { id: "outA1", segs: [outA1] }, "}"] });
  s.track("outA1", framesReveal(T, 2.4, { before: 0.22, after: 1, ramp: 0.35 }));

  // Row B: null matches and discards.
  card(s, { x: inX, y: yB, w: inW, h: hB, label: "input", color: C.input });
  card(s, { x: specX, y: yB, w: specW, h: hB, label: "shift spec", color: C.spec });
  card(s, { x: outX, y: yB, w: outW, h: hB, label: "output", color: C.output });
  s.highlight({ ...lineBox(inX, inW, baseB(1)), fill: C.inputBg, frames: framesShow(T, 4.4, 6.0) });
  s.highlight({ ...lineBox(specX, specW, baseB(1)), fill: C.specBg, frames: framesShow(T, 4.4, 6.0) });
  s.highlight({ ...lineBox(inX, inW, baseB(2)), fill: C.inputBg, frames: framesShow(T, 6.0, 7.8) });
  s.highlight({ ...lineBox(specX, specW, baseB(2)), fill: C.specBg, frames: framesShow(T, 6.0, 7.8) });
  s.highlight({ ...lineBox(outX, outW, baseB(1)), fill: C.outputBg, frames: framesShow(T, 7.4, 8.3, { ramp: 0.25 }) });
  slot(baseB, 1, outB1, "2", framesShow(T, 7.4, 8.0, { ramp: 0.2 }));
  codeBlock(s, { x: inX, y: yB, lines: inBLines });
  codeBlock(s, {
    x: specX,
    y: yB,
    lines: [
      specBLines[0],
      mark(specBLines[1], [{ sub: "null", fill: C.bad }]),
      specBLines[2],
      specBLines[3],
    ],
  });
  codeBlock(s, { x: outX, y: yB, lines: ["{", { id: "outB1", segs: [outB1] }, "}"] });
  s.track("outB1", framesReveal(T, 7.4, { before: 0.22, after: 1, ramp: 0.35 }));

  const at = (textX, baseFn, lineIdx, line, sub) => {
    const [a, b] = spanOf(line, sub);
    return [spanX(textX, a, b, cw), baseFn(lineIdx) - 4.5];
  };
  // Row A: the matched object travels to the output root.
  const aFrom = at(inTextX, baseA, 2, inALines[2], '{"a": 1}');
  const aTo = at(outTextX, baseA, 1, outA1, "1");
  chipBox(s, {
    id: "chipObj",
    text: '{"a": 1}',
    x: aFrom[0],
    y: aFrom[1],
    fill: C.input,
    frames: framesFly(T, 1.2, 2.4, arcPoints(aFrom, aTo, 234, 8)),
  });

  // Row B: value 1 is discarded, value 2 reaches the output.
  const b1From = at(inTextX, baseB, 1, inBLines[1], "1");
  chipCircle(s, {
    id: "chipOne",
    text: "1",
    x: b1From[0],
    y: b1From[1],
    color: C.input,
    frames: framesFly(T, 4.9, 5.8, arcPoints(b1From, [450, 421], 421, 8)),
  });
  pill(s, {
    id: "notWritten",
    cx: 560,
    cy: 421,
    text: "not written",
    fill: C.badBg,
    stroke: C.bad,
    color: C.bad,
    frames: framesShow(T, 5.9, 6.7, { ramp: 0.22 }),
  });
  const b2From = at(inTextX, baseB, 2, inBLines[2], "2");
  const b2To = at(outTextX, baseB, 1, outB1, "2");
  chipCircle(s, {
    id: "chipTwo",
    text: "2",
    x: b2From[0],
    y: b2From[1],
    color: C.input,
    frames: framesFly(T, 6.5, 7.4, arcPoints(b2From, b2To, 421, 8)),
  });

  narration(s, {
    x: M,
    y: 450,
    w: CONTENT,
    h: 64,
    strips: [
      { t0: 0, t1: 4.4, text: 'An empty string path "" writes the matched value at the output root: the wrapper keys disappear.' },
      { t0: 4.4, t1: 8.2, text: "null claims an input key but writes nothing; with a discarded, only b is written." },
      { t0: 8.2, t1: T, text: 'Two special right-hand sides: "" writes at the root, null matches and discards.' },
    ],
  });

  s.add(
    header(s, [
      { label: "input", color: C.input },
      { label: "spec", color: C.spec },
      { label: "output", color: C.output },
    ]),
  );

  return writeScene(s, 532, OUT_DIR);
}

if (process.argv[1] && process.argv[1].endsWith("scene6.mjs")) {
  console.log(sceneSpecialRhs());
}
