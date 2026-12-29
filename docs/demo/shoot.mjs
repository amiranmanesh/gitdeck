// Takes the README screenshots from the neutral demo workspace (see make-demo.sh).
// Usage: node docs/demo/shoot.mjs   (needs `make web` once and `cd tests && npm ci` for Playwright)
// Everything runs under /tmp: a throwaway daemon, a throwaway config home, port 47911.
import { execFileSync, spawn } from "node:child_process";
import { mkdirSync, rmSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "../../tests/node_modules/playwright-core/index.mjs";

const HERE = dirname(fileURLToPath(import.meta.url));
const ROOT = join(HERE, "..", "..");
const OUT = join(ROOT, "docs", "screenshots");
const DEMO = "/tmp/gitdeck-demo";
const PORT = 47911;
const BASE = `http://127.0.0.1:${PORT}`;
const H = { "Content-Type": "application/json", "X-GitDeck": "1" };
process.env.PATH = `/opt/homebrew/bin:${process.env.PATH}`;

mkdirSync(OUT, { recursive: true });
rmSync(`${DEMO}/home`, { recursive: true, force: true });
mkdirSync(`${DEMO}/home`, { recursive: true });
execFileSync("go", ["build", "-ldflags", "-X main.version=0.1.0", "-o", `${DEMO}/gitdeckd`, "./cmd/gitdeckd"], { cwd: ROOT, stdio: "inherit" });
const daemon = spawn(`${DEMO}/gitdeckd`, ["serve", "--home", `${DEMO}/home`, "--port", String(PORT)], { stdio: "ignore" });
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const api = async (method, path, body) => {
  const r = await fetch(BASE + path, { method, headers: H, body: body && JSON.stringify(body) });
  if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${await r.text()}`);
  return r;
};
let browser;
try {
  for (let i = 0; i < 50; i++) {
    try { await fetch(`${BASE}/api/state`); break; } catch { await sleep(100); }
  }
  await api("POST", "/api/workspaces", { path: `${DEMO}/ws/Projects` });
  await api("POST", "/api/workspaces", { path: `${DEMO}/ws/Experiments` });
  let st;
  for (let i = 0; i < 50; i++) {
    st = await (await fetch(`${BASE}/api/state`)).json();
    if (st.repos.length >= 6) break;
    await sleep(100);
  }
  const by = (n) => st.repos.find((r) => r.name === n);
  await api("PUT", `/api/layout/repos/${by("orbit-api").id}`, { label: "production", color: "green" });
  await api("PUT", `/api/layout/repos/${by("orbit-web").id}`, { label: "wip", color: "orange" });
  const api_ = by("orbit-api").id;
  const web_ = by("orbit-web").id;

  browser = await chromium.launch();
  const ctx = (w, h, extra = {}) => browser.newContext({ viewport: { width: w, height: h }, deviceScaleFactor: 2, ...extra });
  const ready = async (p) => { await p.waitForSelector(".toolbar, header"); await p.evaluate(() => document.fonts.ready); await sleep(500); };
  const snap = (p, name) => p.screenshot({ path: join(OUT, name) });

  // 1. hero: graph + commit details, wide desktop
  {
    const c = await ctx(1440, 900), p = await c.newPage();
    await p.goto(`${BASE}/#/${api_}/graph`); await ready(p);
    await p.locator(".grow", { hasText: "rate limit" }).first().click().catch(() => p.locator(".grow").nth(2).click());
    await p.waitForSelector("aside.detail"); await sleep(600);
    await snap(p, "graph-1440.png");

    // 1b. Details made wider by dragging the divider (the graph keeps what is left)
    {
      const sep = p.getByRole("separator", { name: "Resize details" });
      const b = await sep.boundingBox();
      const y = b.y + b.height / 2, x = b.x + b.width / 2;
      await p.mouse.move(x, y); await p.mouse.down();
      await p.mouse.move(x - 220, y, { steps: 10 }); await p.mouse.up();
      await sleep(500);
      await snap(p, "details-resized-1440.png");
      await sep.dblclick(); // back to the default width, nothing is left changed for the next shot
      await sleep(300);
    }

    // 1c. Files tab: browse the tree, open a Go file with syntax colors
    await p.goto(`${BASE}/#/${api_}/files`); await ready(p);
    await p.getByRole("treeitem", { name: /^\s*internal/ }).first().click();
    await p.getByRole("treeitem", { name: /^\s*orders/ }).first().click();
    await p.getByRole("treeitem", { name: /^\s*handler\.go/ }).first().click();
    await p.waitForSelector(".fview .fcode .dl"); await sleep(600);
    await snap(p, "files-1440.png");

    // 2. working tree with a diff
    await p.goto(`${BASE}/#/${api_}/changes`); await ready(p);
    await p.getByText("handler.go", { exact: true }).first().click();
    await p.waitForSelector(".diff .hunk"); await sleep(500);
    await snap(p, "changes-1440.png");

    // 3. repo switcher
    await p.goto(`${BASE}/#/${api_}/graph`); await ready(p);
    await p.keyboard.press("ControlOrMeta+k");
    await p.getByRole("dialog", { name: "Switch repository" }).waitFor(); await sleep(400);
    await snap(p, "switcher-1440.png");
    await c.close();
  }
  // 4. the web panel in a normal browser tab (the panel is just a web page on localhost)
  {
    const c = await ctx(1280, 760), p = await c.newPage();
    await p.goto(`${BASE}/#/${api_}/branches`); await ready(p);
    const raw = (await p.screenshot()).toString("base64");
    await c.close();
    const fc = await ctx(1360, 860), fp = await fc.newPage();
    await fp.setContent(`<body style="margin:0;background:#dfe3ea;font:13px -apple-system,Helvetica,sans-serif">
      <div style="margin:20px;border-radius:12px;overflow:hidden;box-shadow:0 10px 40px #0004;background:#fff">
        <div style="background:#eceff4;padding:10px 14px;display:flex;align-items:center;gap:12px;border-bottom:1px solid #d4d9e1">
          <span style="display:flex;gap:7px"><i style="width:12px;height:12px;border-radius:50%;background:#ff5f57"></i><i style="width:12px;height:12px;border-radius:50%;background:#febc2e"></i><i style="width:12px;height:12px;border-radius:50%;background:#28c840"></i></span>
          <span style="flex:1;max-width:520px;margin:0 auto;background:#fff;border-radius:7px;padding:6px 12px;color:#444;text-align:center">127.0.0.1:47823</span>
          <span style="width:56px"></span>
        </div>
        <img style="display:block;width:100%" src="data:image/png;base64,${raw}">
      </div></body>`);
    await sleep(300);
    await snap(fp, "web-panel-browser.png");
    await fc.close();
  }
  // 4b. syntax colors in the diff, on a phone-width and desktop layout are covered by changes shots
  // 5. phone
  {
    const c = await ctx(390, 844, { isMobile: true, hasTouch: true }), p = await c.newPage();
    await p.goto(`${BASE}/#/${api_}/graph`); await ready(p);
    await snap(p, "graph-390.png");
    await p.goto(`${BASE}/#/${api_}/changes`); await ready(p);
    await snap(p, "changes-390.png");
    await p.goto(`${BASE}/#/${api_}/files`); await ready(p);
    await p.getByRole("treeitem", { name: /^\s*internal/ }).first().click();
    await p.getByRole("treeitem", { name: /^\s*orders/ }).first().click();
    await p.getByRole("treeitem", { name: /^\s*handler\.go/ }).first().click();
    await p.waitForSelector(".fview .fcode .dl"); await sleep(600);
    await snap(p, "files-390.png");
    await c.close();
  }
  console.log("screenshots written to", OUT);
} finally {
  await browser?.close();
  daemon.kill();
}
