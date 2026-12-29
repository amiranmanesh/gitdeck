// Renders the icon sources to PNG with Chromium (from the tests/ Playwright install).
// usage: node render.mjs <out-dir>
import { createRequire } from "node:module";
import { readFileSync, mkdirSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const require = createRequire(join(here, "../../tests/package.json"));
const { chromium } = require("@playwright/test");
const out = process.argv[2];
mkdirSync(out, { recursive: true });

const browser = await chromium.launch();
async function render(svgFile, size, outFile) {
  const svg = readFileSync(join(here, svgFile), "utf8");
  const page = await browser.newPage({ viewport: { width: size, height: size }, deviceScaleFactor: 1 });
  await page.setContent(`<html><body style="margin:0;background:transparent">${svg.replace(/width="\d+" height="\d+"/, `width="${size}" height="${size}"`)}</body></html>`);
  await page.screenshot({ path: join(out, outFile), omitBackground: true, clip: { x: 0, y: 0, width: size, height: size } });
  await page.close();
}
await render("gitdeck.svg", 1024, "icon-1024.png");
await render("menubar.svg", 36, "menubar.png");
await render("menubar.svg", 72, "menubar@2x.png");
await browser.close();
