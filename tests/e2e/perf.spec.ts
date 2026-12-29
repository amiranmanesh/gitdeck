import { expect, test } from "@playwright/test";
import { execFileSync } from "node:child_process";
import { mkdirSync, writeFileSync } from "node:fs";
import { BASE, repos } from "./support";

// Perf check on a ~58k commit repo (50k mainline + side branches). Results are written to test-results/perf.json.
const H = { "Content-Type": "application/json", "X-GitDeck": "1" };
const results: Record<string, number | string> = {};

function rssMb(): number {
  const pid = execFileSync("pgrep", ["-f", "/tmp/gitdeck-e2e/gitdeckd serve"], { encoding: "utf8" }).trim().split("\n")[0];
  return Math.round(Number(execFileSync("ps", ["-o", "rss=", "-p", pid], { encoding: "utf8" }).trim()) / 1024);
}

test("graph stays fast on a 58k commit repo", async ({ page }) => {
  test.setTimeout(120_000);
  execFileSync("bash", ["fixtures/big.sh", "/tmp/gitdeck-e2e/big/repo", "50000"], { encoding: "utf8" });
  const add = await fetch(`${BASE}/api/workspaces`, { method: "POST", headers: H, body: JSON.stringify({ path: "/tmp/gitdeck-e2e/big" }) });
  expect(add.ok).toBeTruthy();
  let big;
  for (let i = 0; i < 50 && !big; i++) {
    big = (await repos()).find((r) => r.path.endsWith("/big/repo"));
    if (!big) await new Promise((r) => setTimeout(r, 100));
  }
  expect(big).toBeTruthy();
  results.rssBeforeMb = rssMb();

  // cold first page straight from the API
  let t = Date.now();
  const first = await (await fetch(`${BASE}/api/repos/${big!.id}/graph?offset=0&limit=200&order=date&wip=1`)).json();
  results.apiFirstPageColdMs = Date.now() - t;
  results.total = first.total;
  expect(first.total).toBeGreaterThan(50_000);

  // UI: navigate and time to the first painted commit row
  t = Date.now();
  await page.goto(`/#/${big!.id}/graph`);
  await expect(page.locator(".grow[role=row]:not(.sk)").nth(3)).toBeVisible();
  results.uiFirstRowsMs = Date.now() - t;

  // jump to the very end (cold chunk far away) and wait for real rows (not skeletons)
  t = Date.now();
  await page.evaluate(() => {
    const s = document.querySelector(".gscroll") as HTMLElement;
    s.scrollTop = s.scrollHeight;
  });
  await expect(page.locator(".grow", { hasText: "Change 0: tweak" })).toBeVisible({ timeout: 30_000 });
  results.jumpToEndMs = Date.now() - t;

  // jump to the middle
  t = Date.now();
  await page.evaluate(() => {
    const s = document.querySelector(".gscroll") as HTMLElement;
    s.scrollTop = s.scrollHeight / 2;
  });
  await expect(page.locator(".grow:not(.sk) .subject").first()).toBeVisible();
  await expect(page.locator(".grow.sk")).toHaveCount(0, { timeout: 15_000 });
  results.jumpToMiddleMs = Date.now() - t;

  // smooth scrolling: measure frame times while scrolling through 200 rows
  const frames = await page.evaluate(async () => {
    const s = document.querySelector(".gscroll") as HTMLElement;
    const times: number[] = [];
    let last = performance.now();
    for (let i = 0; i < 90; i++) {
      s.scrollTop += 120;
      await new Promise((r) => requestAnimationFrame(r));
      const now = performance.now();
      times.push(now - last);
      last = now;
    }
    times.sort((a, b) => a - b);
    return { p50: times[Math.floor(times.length * 0.5)], p95: times[Math.floor(times.length * 0.95)], max: times[times.length - 1] };
  });
  results.scrollFrameP50Ms = Math.round(frames.p50 * 10) / 10;
  results.scrollFrameP95Ms = Math.round(frames.p95 * 10) / 10;
  const domRows = await page.locator(".grow").count();
  results.renderedRowsInDom = domRows;
  expect(domRows).toBeLessThan(120);

  // warm API page far in the log
  t = Date.now();
  await fetch(`${BASE}/api/repos/${big!.id}/graph?offset=30000&limit=200&order=date&wip=1`);
  results.apiMidPageMs = Date.now() - t;
  t = Date.now();
  await fetch(`${BASE}/api/repos/${big!.id}/graph?offset=30200&limit=200&order=date&wip=1`);
  results.apiNextPageMs = Date.now() - t;

  results.rssAfterMb = rssMb();
  mkdirSync("test-results", { recursive: true });
  writeFileSync("test-results/perf.json", JSON.stringify(results, null, 2));
  console.log("PERF", JSON.stringify(results));
});
