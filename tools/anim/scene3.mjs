// Scene 3: @(2,id) climbs to an ancestor and synthetic keys run first.
import {
  Scene, C, M, CONTENT, LH,
  mark, card, cardHeight, codeBlock, lineBox, spanX, spanOf, header, narration,
  framesShow, framesReveal, framesWindows, framesFly, arcPoints,
  chipCircle, pill, slotFlash, writeScene, OUT_DIR,
} from "./lib.mjs";

export function sceneTranspose() {
  const T = 17;
  const s = new Scene({
    name: "shift-transpose-lookup.svg",
    title: "shift: @(2,id) reads from an ancestor",
    desc:
      'Animation. order.id is copied to the top-level orderId. Then the * rule walks each element of order.items. For each item, @(2,id) climbs from the item to the items array and then to the order object, reads id and writes it to lines[&1].orderId; sku is written to lines[&1].sku. Synthetic @ keys are processed before literal keys, so orderId is emitted before sku. Output: orderId "A1", lines [{orderId "A1", sku "X"}, {orderId "A1", sku "Y"}].',
    dur: T,
    code: 13,
    cw: 7.85,
  });
  const cw = s.cw;
  const inX = 24, inW = 248;
  const specX = 305, specW = 288;
  const outX = 626, outW = 310;
  const cardY = 64;
  const h = cardHeight(9);
  const base = (i) => cardY + 26 + i * LH;
  const inTextX = inX + 14, specTextX = specX + 14, outTextX = outX + 14;

  const inLines = [
    "{",
    '  "order": {',
    '    "id": "A1",',
    '    "items": [',
    '      {"sku": "X"},',
    '      {"sku": "Y"}',
    "    ]",
    "  }",
    "}",
  ];
  const specLines = [
    "{",
    '  "order": {',
    '    "id": "orderId",',
    '    "items": {"*": {',
    '      "sku": "lines[&1].sku",',
    '      "@(2,id)": "lines[&1].orderId"',
    "    }}",
    "  }",
    "}",
  ];
  const outLines = [
    "{",
    '  "orderId": "A1",',
    '  "lines": [',
    '    {"orderId": "A1", "sku": "X"},',
    '    {"orderId": "A1", "sku": "Y"}',
    "  ]",
    "}",
  ];

  card(s, { x: inX, y: cardY, w: inW, h, label: "input", color: C.input });
  card(s, { x: specX, y: cardY, w: specW, h, label: "shift spec", color: C.spec });
  card(s, { x: outX, y: cardY, w: outW, h, label: "output", color: C.output });

  s.highlight({
    ...lineBox(inX, inW, base(2)),
    fill: C.inputBg,
    frames: framesWindows(T, [[0.8, 2.8], [4.4, 5.2], [7.8, 8.6]]),
  });
  s.highlight({ ...lineBox(inX, inW, base(4)), fill: C.refBg, frames: framesShow(T, 2.8, 7.4) });
  s.highlight({ ...lineBox(inX, inW, base(5)), fill: C.refBg, frames: framesShow(T, 7.4, 10.6) });
  s.highlight({ ...lineBox(specX, specW, base(2)), fill: C.specBg, frames: framesShow(T, 0.8, 2.8) });
  s.highlight({ ...lineBox(specX, specW, base(3)), fill: C.refBg, frames: framesShow(T, 2.8, 11.0) });
  s.highlight({
    ...lineBox(specX, specW, base(4)),
    fill: C.specBg,
    frames: framesWindows(T, [[5.2, 6.8], [8.8, 9.7]]),
  });
  s.highlight({
    ...lineBox(specX, specW, base(5)),
    fill: C.specBg,
    frames: framesWindows(T, [[2.8, 5.2], [7.5, 8.6]]),
  });
  s.highlight({ ...lineBox(outX, outW, base(1)), fill: C.outputBg, frames: framesShow(T, 2.2, 3.0, { ramp: 0.2 }) });
  s.highlight({ ...lineBox(outX, outW, base(3)), fill: C.outputBg, frames: framesShow(T, 6.5, 7.4, { ramp: 0.25 }) });
  s.highlight({ ...lineBox(outX, outW, base(4)), fill: C.outputBg, frames: framesShow(T, 9.7, 10.6, { ramp: 0.25 }) });

  const slot = (lineIdx, line, sub, frames) => {
    const [a, b] = spanOf(line, sub);
    slotFlash(s, { x: outTextX + a * cw - 1, w: (b - a + 1) * cw + 2, y: base(lineIdx) - 17, frames });
  };
  slot(1, outLines[1], '"A1"', framesShow(T, 2.2, 2.9, { ramp: 0.2 }));
  slot(3, outLines[3], '"A1"', framesShow(T, 5.6, 6.2, { ramp: 0.2 }));
  slot(3, outLines[3], '"X"', framesShow(T, 6.5, 7.1, { ramp: 0.2 }));
  slot(4, outLines[4], '"A1"', framesShow(T, 8.6, 9.1, { ramp: 0.2 }));
  slot(4, outLines[4], '"Y"', framesShow(T, 9.7, 10.3, { ramp: 0.2 }));

  codeBlock(s, { x: inX, y: cardY, lines: inLines });
  codeBlock(s, {
    x: specX,
    y: cardY,
    lines: [
      specLines[0],
      specLines[1],
      specLines[2],
      specLines[3],
      mark(specLines[4], [{ sub: "&1", fill: C.ref }]),
      mark(specLines[5], [{ sub: "@(2,id)", fill: C.ref }, { sub: "&1", fill: C.ref }]),
      specLines[6],
      specLines[7],
      specLines[8],
    ],
  });
  codeBlock(s, {
    x: outX,
    y: cardY,
    lines: [
      outLines[0],
      { id: "outTop", segs: [outLines[1]] },
      outLines[2],
      { id: "outRow0", segs: [outLines[3]] },
      { id: "outRow1", segs: [outLines[4]] },
      outLines[5],
      outLines[6],
    ],
  });
  s.track("outTop", framesReveal(T, 2.2, { before: 0.22, after: 1, ramp: 0.3 }));
  s.track("outRow0", framesReveal(T, 6.5, { before: 0.22, after: 1, ramp: 0.3 }));
  s.track("outRow1", framesReveal(T, 9.7, { before: 0.22, after: 1, ramp: 0.3 }));

  // Index kept by the * walk, beside the rule node.
  pill(s, { id: "idx0", cx: specX + specW - 38, cy: base(3) - 4, text: "&1 = 0", fill: C.refBg, stroke: C.ref, color: C.ref, frames: framesShow(T, 2.9, 7.4, { ramp: 0.25 }) });
  pill(s, { id: "idx1", cx: specX + specW - 38, cy: base(3) - 4, text: "&1 = 1", fill: C.refBg, stroke: C.ref, color: C.ref, frames: framesShow(T, 7.5, 11.0, { ramp: 0.25 }) });

  // The climb from the matched item up to order.
  const lvlX = inX + inW - 42;
  pill(s, { id: "lvl0", cx: lvlX, cy: base(4) - 4, text: "level 0", fill: C.refBg, stroke: C.ref, color: C.ref, size: 10.5, frames: framesShow(T, 3.0, 3.7, { ramp: 0.2 }) });
  pill(s, { id: "lvl1", cx: lvlX, cy: base(3) - 4, text: "level 1", fill: C.refBg, stroke: C.ref, color: C.ref, size: 10.5, frames: framesShow(T, 3.7, 4.3, { ramp: 0.2 }) });
  pill(s, { id: "lvl2", cx: lvlX, cy: base(1) - 4, text: "level 2", fill: C.refBg, stroke: C.ref, color: C.ref, size: 10.5, frames: framesShow(T, 4.3, 5.2, { ramp: 0.2 }) });

  const at = (textX, lineIdx, line, sub) => {
    const [a, b] = spanOf(line, sub);
    return [spanX(textX, a, b, cw), base(lineIdx) - 4.5];
  };
  const fly = (id, text, from, to, t0, t1) =>
    chipCircle(s, { id, text, x: from[0], y: from[1], color: C.input, frames: framesFly(T, t0, t1, arcPoints(from, to, 318, 8)) });

  fly("chipTop", "A1", at(inTextX, 2, inLines[2], '"A1"'), at(outTextX, 1, outLines[1], '"A1"'), 1.3, 2.2);
  fly("chipA0", "A1", at(inTextX, 2, inLines[2], '"A1"'), at(outTextX, 3, outLines[3], '"A1"'), 4.6, 5.6);
  fly("chipX", "X", at(inTextX, 4, inLines[4], '"X"'), at(outTextX, 3, outLines[3], '"X"'), 5.6, 6.5);
  fly("chipA1", "A1", at(inTextX, 2, inLines[2], '"A1"'), at(outTextX, 4, outLines[4], '"A1"'), 7.7, 8.6);
  fly("chipY", "Y", at(inTextX, 5, inLines[5], '"Y"'), at(outTextX, 4, outLines[4], '"Y"'), 8.9, 9.7);


  narration(s, {
    x: M,
    y: 342,
    w: CONTENT,
    h: 64,
    strips: [
      { t0: 0, t1: 2.6, text: "First the id rule copies order.id to the top-level orderId. Then the items walk starts." },
      { t0: 2.6, t1: 6.6, text: "At an item node, @(2,id) climbs two matched levels: item → items → order, then reads id." },
      { t0: 6.6, t1: 11.2, text: "A1 is written to each line. @ keys are synthetic children, so they run before sku — orderId comes first." },
      { t0: 11.2, t1: T, text: "Result: each line holds orderId from two levels up plus its own sku, and @ ran before sku in every line." },
    ],
  });

  s.add(
    header(s, [
      { label: "input", color: C.input },
      { label: "spec", color: C.spec },
      { label: "output", color: C.output },
    ]),
  );

  return writeScene(s, 424, OUT_DIR);
}

if (process.argv[1] && process.argv[1].endsWith("scene3.mjs")) {
  console.log(sceneTranspose());
}
