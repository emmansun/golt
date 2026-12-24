// Scene 2: &1 aligns each array element with its output slot.
import {
  Scene, C, M, CONTENT, LH,
  mark, card, cardHeight, codeBlock, lineBox, spanX, spanOf, header, narration,
  framesShow, framesReveal, framesFly, arcPoints,
  chipCircle, pill, slotFlash, writeScene, OUT_DIR,
} from "./lib.mjs";

export function sceneAlignment() {
  const T = 15.5;
  const s = new Scene({
    name: "shift-array-alignment.svg",
    title: "shift: &1 keeps array elements aligned",
    desc:
      'Animation. Input items[0] has sku "X" and qty 2; items[1] has sku "Y" and qty 5. The shift rule rewrites sku to lines[&1].code and qty to lines[&1].qty, where &1 is the index of the matched item. Output: lines[0] code X qty 2, lines[1] code Y qty 5.',
    dur: T,
  });
  const cw = s.cw;
  const inX = 24, inW = 262;
  const specX = 334, specW = 286;
  const outX = 668, outW = 268;
  const cardY = 64;
  const h = cardHeight(8);
  const base = (i) => cardY + 26 + i * LH;
  const inTextX = inX + 14, specTextX = specX + 14, outTextX = outX + 14;

  const inLines = ["{", '  "items": [', '    {"sku": "X", "qty": 2},', '    {"sku": "Y", "qty": 5}', "  ]", "}"];
  const specLines = [
    "{",
    '  "items": {',
    '    "*": {',
    '      "sku": "lines[&1].code",',
    '      "qty": "lines[&1].qty"',
    "    }",
    "  }",
    "}",
  ];
  const outLines = ["{", '  "lines": [', '    {"code": "X", "qty": 2},', '    {"code": "Y", "qty": 5}', "  ]", "}"];

  card(s, { x: inX, y: cardY, w: inW, h, label: "input", color: C.input });
  card(s, { x: specX, y: cardY, w: specW, h, label: "shift spec", color: C.spec });
  card(s, { x: outX, y: cardY, w: outW, h, label: "output", color: C.output });

  // Item rows, matched rule node, active write line, finished output row.
  s.highlight({ ...lineBox(inX, inW, base(2)), fill: C.refBg, frames: framesShow(T, 2.6, 7.9) });
  s.highlight({ ...lineBox(inX, inW, base(3)), fill: C.refBg, frames: framesShow(T, 8.0, 11.9) });
  s.highlight({ ...lineBox(specX, specW, base(2)), fill: C.refBg, frames: framesShow(T, 2.6, 7.9) });
  s.highlight({ ...lineBox(specX, specW, base(2)), fill: C.refBg, frames: framesShow(T, 8.0, 11.9) });
  s.highlight({ ...lineBox(specX, specW, base(3)), fill: C.specBg, frames: framesShow(T, 3.0, 5.0) });
  s.highlight({ ...lineBox(specX, specW, base(4)), fill: C.specBg, frames: framesShow(T, 5.1, 7.9) });
  s.highlight({ ...lineBox(specX, specW, base(3)), fill: C.specBg, frames: framesShow(T, 8.3, 9.8) });
  s.highlight({ ...lineBox(specX, specW, base(4)), fill: C.specBg, frames: framesShow(T, 9.9, 11.7) });
  s.highlight({ ...lineBox(outX, outW, base(2)), fill: C.outputBg, frames: framesShow(T, 6.7, 7.6, { ramp: 0.25 }) });
  s.highlight({ ...lineBox(outX, outW, base(3)), fill: C.outputBg, frames: framesShow(T, 11.2, 12.1, { ramp: 0.25 }) });

  const slot = (lineIdx, line, sub, frames) => {
    const [a, b] = spanOf(line, sub);
    slotFlash(s, { x: outTextX + a * cw - 1, w: (b - a + 1) * cw + 2, y: base(lineIdx) - 17, frames });
  };
  slot(2, outLines[2], '"X"', framesShow(T, 4.6, 5.3, { ramp: 0.2 }));
  slot(2, outLines[2], "2", framesShow(T, 6.7, 7.4, { ramp: 0.2 }));
  slot(3, outLines[3], '"Y"', framesShow(T, 9.7, 10.3, { ramp: 0.2 }));
  slot(3, outLines[3], "5", framesShow(T, 11.2, 11.8, { ramp: 0.2 }));

  codeBlock(s, { x: inX, y: cardY, lines: inLines });
  codeBlock(s, {
    x: specX,
    y: cardY,
    lines: [
      specLines[0],
      specLines[1],
      specLines[2],
      mark(specLines[3], [{ sub: "&1", fill: C.ref }]),
      mark(specLines[4], [{ sub: "&1", fill: C.ref }]),
      specLines[5],
      specLines[6],
      specLines[7],
    ],
  });
  codeBlock(s, {
    x: outX,
    y: cardY,
    lines: [
      outLines[0],
      outLines[1],
      { id: "outRow0", segs: [outLines[2]] },
      { id: "outRow1", segs: [outLines[3]] },
      outLines[4],
      outLines[5],
    ],
  });
  s.track("outRow0", framesReveal(T, 6.7, { before: 0.22, after: 1, ramp: 0.35 }));
  s.track("outRow1", framesReveal(T, 11.2, { before: 0.22, after: 1, ramp: 0.35 }));

  // The index kept by the walk, shown beside the rule node.
  pill(s, { id: "idx0", cx: specX + specW - 58, cy: base(2) - 4, text: "&1 = 0", fill: C.refBg, stroke: C.ref, color: C.ref, frames: framesShow(T, 2.9, 7.9, { ramp: 0.25 }) });
  pill(s, { id: "idx1", cx: specX + specW - 58, cy: base(2) - 4, text: "&1 = 1", fill: C.refBg, stroke: C.ref, color: C.ref, frames: framesShow(T, 8.2, 11.9, { ramp: 0.25 }) });

  const at = (textX, lineIdx, line, sub) => {
    const [a, b] = spanOf(line, sub);
    return [spanX(textX, a, b, cw), base(lineIdx) - 4.5];
  };
  const fly = (id, text, from, to, t0, t1) =>
    chipCircle(s, { id, text, x: from[0], y: from[1], color: C.input, frames: framesFly(T, t0, t1, arcPoints(from, to, 294, 8)) });

  fly("chipX", "X", at(inTextX, 2, inLines[2], '"X"'), at(outTextX, 2, outLines[2], '"X"'), 3.4, 4.6);
  fly("chip2", "2", at(inTextX, 2, inLines[2], "2"), at(outTextX, 2, outLines[2], "2"), 5.5, 6.7);
  fly("chipY", "Y", at(inTextX, 3, inLines[3], '"Y"'), at(outTextX, 3, outLines[3], '"Y"'), 8.6, 9.7);
  fly("chip5", "5", at(inTextX, 3, inLines[3], "5"), at(outTextX, 3, outLines[3], "5"), 10.1, 11.2);


  narration(s, {
    x: M,
    y: 318,
    w: CONTENT,
    h: 64,
    strips: [
      { t0: 0, t1: 2.6, text: "Each item is matched by the same * node. The index that matched is kept as &1." },
      { t0: 2.6, t1: 8.0, text: "* matched index 0, so &1 = 0: sku → lines[0].code and qty → lines[0].qty." },
      { t0: 8.0, t1: 12.2, text: "For item 1 the same walk gives &1 = 1, so both fields land in lines[1]." },
      { t0: 12.2, t1: T, text: "Reusing the matched index keeps each item's fields together; codes[] would append values alone." },
    ],
  });

  s.add(
    header(s, [
      { label: "input", color: C.input },
      { label: "spec", color: C.spec },
      { label: "output", color: C.output },
    ]),
  );

  return writeScene(s, 400, OUT_DIR);
}

if (process.argv[1] && process.argv[1].endsWith("scene2.mjs")) {
  console.log(sceneAlignment());
}
