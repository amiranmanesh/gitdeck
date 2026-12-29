import { expect, type Page, type TestInfo } from "@playwright/test";
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, realpathSync, writeFileSync } from "node:fs";
import { join } from "node:path";

export const BASE = `http://127.0.0.1:${process.env.GITDECK_E2E_PORT ?? 47901}`;
const H = { "Content-Type": "application/json", "X-GitDeck": "1" };

export type RepoInfo = { id: string; name: string; rel: string; path: string; summary: Record<string, any> };

export async function repos(): Promise<RepoInfo[]> {
  const r = await fetch(`${BASE}/api/state`);
  return (await r.json()).repos;
}
export async function repoByName(name: string): Promise<RepoInfo> {
  const r = (await repos()).find((x) => x.name === name);
  if (!r) throw new Error(`fixture repo ${name} not found`);
  return r;
}

export function git(dir: string, ...args: string[]) {
  return execFileSync("git", ["-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null", "-C", dir, ...args], {
    encoding: "utf8",
    env: { ...process.env, GIT_CONFIG_GLOBAL: "/dev/null", GIT_AUTHOR_NAME: "Ada Tester", GIT_AUTHOR_EMAIL: "ada@example.test", GIT_COMMITTER_NAME: "Ada Tester", GIT_COMMITTER_EMAIL: "ada@example.test" },
  });
}

/** A private repo + workspace for one mutating test, so tests never share state. */
export async function freshRepo(tag: string): Promise<RepoInfo> {
  mkdirSync("/tmp/gitdeck-e2e/mut", { recursive: true });
  const ws = mkdtempSync(`/tmp/gitdeck-e2e/mut/${tag}-`);
  const dir = join(ws, "work");
  mkdirSync(dir);
  git(dir, "init", "-q", "-b", "main");
  writeFileSync(join(dir, "README.md"), "# work\n");
  writeFileSync(join(dir, "numbers.txt"), "one\ntwo\nthree\nfour\nfive\nsix\nseven\neight\nnine\nten\n");
  git(dir, "add", "-A");
  git(dir, "commit", "-q", "-m", "Initial commit");
  writeFileSync(join(dir, "main.go"), "package main\n");
  git(dir, "add", "-A");
  git(dir, "commit", "-q", "-m", "Add main");
  const r = await fetch(`${BASE}/api/workspaces`, { method: "POST", headers: H, body: JSON.stringify({ path: ws }) });
  if (!r.ok) throw new Error(await r.text());
  const real = realpathSync(dir);
  let found: RepoInfo | undefined;
  for (let i = 0; i < 40 && !found; i++) {
    found = (await repos()).find((x) => x.path === real);
    if (!found) await new Promise((r) => setTimeout(r, 100));
  }
  if (!found) throw new Error("fresh repo not discovered");
  return { ...found, path: dir };
}

/** A throwaway folder that holds several repos (for the sidebar: hide, order, labels, fold). */
export async function freshWorkspace(tag: string, names: string[]): Promise<{ wsId: string; label: string; repos: Record<string, RepoInfo> }> {
  mkdirSync("/tmp/gitdeck-e2e/mut", { recursive: true });
  const ws = mkdtempSync(`/tmp/gitdeck-e2e/mut/${tag}-`);
  for (const n of names) {
    const dir = join(ws, n);
    mkdirSync(dir);
    git(dir, "init", "-q", "-b", "main");
    writeFileSync(join(dir, "README.md"), `# ${n}\n`);
    git(dir, "add", "-A");
    git(dir, "commit", "-q", "-m", `Start ${n}`);
  }
  const r = await fetch(`${BASE}/api/workspaces`, { method: "POST", headers: H, body: JSON.stringify({ path: ws }) });
  if (!r.ok) throw new Error(await r.text());
  const real = realpathSync(ws);
  const out: Record<string, RepoInfo> = {};
  let wsId = "";
  for (let i = 0; i < 50 && Object.keys(out).length < names.length; i++) {
    const st = await (await fetch(`${BASE}/api/state`)).json();
    wsId = (st.workspaces as { id: string; path: string }[]).find((w) => w.path === real)?.id ?? "";
    for (const x of st.repos as RepoInfo[]) if (wsId && (x as any).ws === wsId) out[x.name] = x;
    if (Object.keys(out).length < names.length) await new Promise((r) => setTimeout(r, 100));
  }
  if (Object.keys(out).length < names.length) throw new Error("fresh workspace repos not discovered");
  return { wsId, label: real.split("/").slice(-2).join("/"), repos: out };
}

/** Unregister the throwaway workspaces so later specs see only the fixture repos. */
export async function dropFreshWorkspaces() {
  const st = await (await fetch(`${BASE}/api/state`)).json();
  for (const w of st.workspaces as { id: string; path: string }[]) {
    if (w.path.includes("/gitdeck-e2e/mut/")) await fetch(`${BASE}/api/workspaces/${w.id}`, { method: "DELETE", headers: H });
  }
}

export async function open(page: Page, id: string, tab: "graph" | "changes" | "branches" = "graph") {
  await page.goto(`/#/${id}/${tab}`);
  await expect(page.locator(".toolbar, header").first()).toBeVisible();
}

/** Wait for slide-in / fade transitions so geometry is measured at rest. */
export async function settle(page: Page) {
  await page.evaluate(() => Promise.all(document.getAnimations().filter((a) => a.effect?.getComputedTiming().iterations !== Infinity).map((a) => a.finished.catch(() => null))));
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
}

/** Layout invariants for every screen: nothing scrolls sideways, nothing is clipped off-screen. */
export async function expectNoHorizontalOverflow(page: Page) {
  await settle(page);
  const m = await page.evaluate(() => ({
    doc: document.documentElement.scrollWidth,
    body: document.body.scrollWidth,
    vw: document.documentElement.clientWidth,
  }));
  expect(m.doc, `document scrollWidth ${m.doc} > viewport ${m.vw}`).toBeLessThanOrEqual(m.vw);
  expect(m.body, `body scrollWidth ${m.body} > viewport ${m.vw}`).toBeLessThanOrEqual(m.vw);
}

/** Visible interactive controls inside `scope` must be at least `min` px in both directions. */
export async function expectTapTargets(page: Page, scope: string, min: number) {
  await settle(page);
  const bad = await page.evaluate(
    ({ scope, min }) => {
      const out: string[] = [];
      for (const root of Array.from(document.querySelectorAll(scope))) {
        for (const el of Array.from(root.querySelectorAll<HTMLElement>("button, [role=tab], [role=button], input:not([type=checkbox]), select, textarea, a[href]"))) {
          const r = el.getBoundingClientRect();
          const cs = getComputedStyle(el);
          if (r.width === 0 || r.height === 0 || cs.visibility === "hidden" || cs.display === "none") continue;
          if (r.width < min - 0.5 || r.height < min - 0.5) out.push(`${el.tagName.toLowerCase()}.${el.className} "${(el.getAttribute("aria-label") || el.textContent || "").trim().slice(0, 30)}" ${Math.round(r.width)}x${Math.round(r.height)}`);
        }
      }
      return out;
    },
    { scope, min },
  );
  expect(bad, `controls smaller than ${min}px`).toEqual([]);
}

/** Every visible control must lie inside the viewport horizontally (not clipped by an overflow:hidden parent). */
export async function expectControlsOnScreen(page: Page, scope = "body") {
  await settle(page);
  const bad = await page.evaluate((scope) => {
    const vw = document.documentElement.clientWidth;
    const out: string[] = [];
    for (const el of Array.from(document.querySelectorAll<HTMLElement>(`${scope} button, ${scope} [role=tab], ${scope} input, ${scope} select, ${scope} textarea`))) {
      const r = el.getBoundingClientRect();
      const cs = getComputedStyle(el);
      if (r.width === 0 || r.height === 0 || cs.visibility === "hidden" || cs.display === "none") continue;
      if (el.closest(".sidebar:not(.open)") && vw < 1024) continue; // off-canvas drawer, closed
      if (el.closest(".detail:not(.open)") && vw < 1280) continue; // off-canvas detail, closed
      if (r.left < -1 || r.right > vw + 1) out.push(`${el.tagName.toLowerCase()}.${el.className} "${(el.getAttribute("aria-label") || el.textContent || "").trim().slice(0, 30)}" x=${Math.round(r.left)}..${Math.round(r.right)} vw=${vw}`);
    }
    return out;
  }, scope);
  expect(bad, "controls outside the viewport").toEqual([]);
}

export async function shot(page: Page, info: TestInfo, name: string) {
  mkdirSync("shots", { recursive: true });
  await settle(page);
  await page.screenshot({ path: `shots/${info.project.name}__${name}.png` });
}

export const isNarrow = (info: TestInfo) => (info.project.use.viewport?.width ?? 1280) < 1024;
export const isTouch = (info: TestInfo) => !!info.project.use.hasTouch;
