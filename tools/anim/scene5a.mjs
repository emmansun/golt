// Scene 5a: $ turns each matched key into a value.
import {
  Scene, C, M, CONTENT, LH,
  mark, card, cardHeight, codeBlock, codeLine, animCodeLine, lineBox, spanX, spanOf, header, narration,
  framesShow, framesWindows, framesFly, arcPoints, chipBox, slotFlash, writeScene, OUT_DIR,
} from "./lib.mjs";

export function sceneDollar() {
  const T = 10.5;
  const s = new Scene({
    name: "shift-synthetic-dollar.svg",
    title: "shift: $ turns each matched key into a value",
    desc:
      'Animation. A * rule with the synthetic key "$" writes the matched key name to keys[]. Input key "a" is matched and "a" is appended, then key "b" is matched and "b" is appended. The values 1 and 2 are never read. Output: keys = ["a", "b"].',
    dur: T,
  });
  const cw = s.cw;
  const inX = 24, inW = 236;
  const specX = 340, specW = 280;
  const outX = 700, outW = 236;
  const cardY = 64;
  const h = cardHeight(4);
  const base = (i) => cardY + 26 + i * LH;
  const inTextX = inX + 14, specTextX = specX + 14, outTextX = outX + 14;

  const inLines = ["{", '  "a": 1,', '  "b": 2', "}"];
  const specRaw = '  "*": {"$": "keys[]"}';
  const outA = '  "keys": ["a"]';
  const outB = '  "keys": ["a", "b"]';

  card(s, { x: inX, y: cardY, w: inW, h, label: "input", color: C.input });
  card(s, { x: specX, y: cardY, w: specW, h, label: "shift spec", color: C.spec });
  card(s, { x: outX, y: cardY, w: outW, h, label: "output", color: C.output });

  const keyBox = (lineIdx, line, sub, frames) => {
    const [a, b] = spanOf(line, sub);
    s.highlight({ x: inTextX + a * cw - 3, y: base(lineIdx) - 17, w: (b - a + 1) * cw + 6, h: 23, rx: 4, fill: C.refBg, frames });
  };
  keyBox(1, inLines[1], '"a"', framesShow(T, 0.6, 4.2, { ramp: 0.25 }));
  keyBox(2, inLines[2], '"b"', framesShow(T, 4.2, 7.6, { ramp: 0.25 }));
  s.highlight({ ...lineBox(specX, specW, base(1)), fill: C.specBg, frames: framesShow(T, 0.6, 7.6) });
  s.highlight({ ...lineBox(outX, outW, base(1)), fill: C.outputBg, frames: framesWindows(T, [[2.4, 3.2], [6.15, 7.0]]) });

  const slot = (line, sub, frames) => {
    const [a, b] = spanOf(line, sub);
    slotFlash(s, { x: outTextX + a * cw - 1, w: (b - a + 1) * cw + 2, y: base(1) - 17, frames });
  };
  slot(outA, '"a"', framesShow(T, 2.4, 3.2, { ramp: 0.2 }));
  slot(outB, '"b"', framesShow(T, 6.1, 7.0, { ramp: 0.2 }));

  codeBlock(s, { x: inX, y: cardY, lines: inLines });
  codeBlock(s, {
    x: specX,
    y: cardY,
    lines: ["{", mark(specRaw, [{ sub: '"$"', fill: C.ref }]), "}"],
  });

  codeLine(s, outTextX, base(0), ["{"]);
  animCodeLine(s, {
    id: "outA",
    x: outTextX,
    baseline: base(1),
    segs: [outA],
    opacity: 0,
    frames: [
      [0, { opacity: 0 }],
      [2.4, { opacity: 0 }],
      [2.65, { opacity: 1 }],
      [6.0, { opacity: 1 }],
      [6.15, { opacity: 0 }],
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
      [6.15, { opacity: 0 }],
      [6.4, { opacity: 1 }],
      [T, { opacity: 1 }],
    ],
  });
  codeLine(s, outTextX, base(2), ["}"]);

  const at = (textX, lineIdx, line, sub) => {
    const [a, b] = spanOf(line, sub);
    return [spanX(textX, a, b, cw), base(lineIdx) - 4.5];
  };
  const fly = (id, text, from, to, t0, t1) =>
    chipBox(s, { id, text, x: from[0], y: from[1], fill: C.ref, frames: framesFly(T, t0, t1, arcPoints(from, to, 200, 8)) });

  fly("chipA", '"a"', at(inTextX, 1, inLines[1], '"a"'), at(outTextX, 1, outA, '"a"'), 1.2, 2.4);
  fly("chipB", '"b"', at(inTextX, 2, inLines[2], '"b"'), at(outTextX, 1, outB, '"b"'), 4.8, 6.0);


  narration(s, {
    x: M,
    y: 222,
    w: CONTENT,
    h: 64,
    strips: [
      { t0: 0, t1: 4.2, text: "$ produces the key that matched, not the value; keys[] appends each key in input order." },
      { t0: 4.2, t1: 7.6, text: 'The same rule runs for the next key, appending it to the same array: keys = ["a", "b"].' },
      { t0: 7.6, t1: T, text: "The values 1 and 2 are never read: $ comes from the walk itself, not from the input value." },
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

if (process.argv[1] && process.argv[1].endsWith("scene5a.mjs")) {
  console.log(sceneDollar());
}
