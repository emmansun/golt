// Generate every animated shift walkthrough SVG into docs/images.
import { sceneWildcard } from "./scene1.mjs";
import { sceneAlignment } from "./scene2.mjs";
import { sceneTranspose } from "./scene3.mjs";
import { sceneImplicitArray } from "./scene4.mjs";
import { sceneDollar } from "./scene5a.mjs";
import { sceneConstant } from "./scene5b.mjs";
import { sceneSpecialRhs } from "./scene6.mjs";

const builders = [
  sceneWildcard,
  sceneAlignment,
  sceneTranspose,
  sceneImplicitArray,
  sceneDollar,
  sceneConstant,
  sceneSpecialRhs,
];

for (const build of builders) {
  const r = build();
  console.log(`${r.file}  ${r.bytes} bytes`);
}
