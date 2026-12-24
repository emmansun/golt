// Render one frame of an SVG animation with headless Chrome.
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { execFileSync } from "node:child_process";

const [, , svgPath, secondsArg, outPng] = process.argv;
if (!svgPath || !secondsArg || !outPng) {
  console.error("usage: node preview.mjs <svg> <seconds> <out.png>");
  process.exit(2);
}
const CHROME = process.env.CHROME || "C:/Program Files/Google/Chrome/Application/chrome.exe";
const svg = fs.readFileSync(svgPath, "utf8");
const m = svg.match(/<svg[^>]*width="(\d+)"[^>]*height="(\d+)"/);
const w = Number(m[1]);
const h = Number(m[2]);
const ms = Math.round(Number(secondsArg) * 1000);
const html = `<!doctype html><html><head><meta charset="utf-8"><style>html,body{margin:0;background:#fff}svg{display:block}</style></head><body>${svg}<script>
for (const a of document.getAnimations()) { a.pause(); a.currentTime = ${ms}; }
</script></body></html>`;
const tmpDir = path.join(os.tmpdir(), "golt-anim-preview");
fs.mkdirSync(tmpDir, { recursive: true });
const htmlPath = path.join(tmpDir, "preview.html");
fs.writeFileSync(htmlPath, html, "utf8");
const absOut = path.resolve(outPng);
fs.mkdirSync(path.dirname(absOut), { recursive: true });
const url = "file:///" + htmlPath.replace(/\\/g, "/");
const args = [
  "--headless=new",
  "--disable-gpu",
  "--hide-scrollbars",
  "--force-device-scale-factor=1",
  `--window-size=${w},${h}`,
  "--virtual-time-budget=1500",
  `--screenshot=${absOut}`,
  url,
];
execFileSync(CHROME, args, { stdio: "pipe" });
console.log(outPng);

