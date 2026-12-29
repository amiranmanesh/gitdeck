import { expect, test, type Page, type TestInfo } from "@playwright/test";
import { dropFreshWorkspaces, expectNoHorizontalOverflow, freshRepo, open, repoByName, settle, shot } from "./support";

// Fixes for the QA findings D2 to D6 (D1 lives in the Go tests):
//  D2 details overlay never hides the tabs/toolbar, and hash navigation does not reopen it
//  D3 offline banner + automatic reconnect
//  D4 every control has an accessible name, the commit graph shows a focus ring
//  D5 exactly one "Close details" button
//  D6 commit hash and copy button stay on one line

test.afterEach(async () => {
  await dropFreshWorkspaces();
});

const vw = (info: TestInfo) => info.project.use.viewport?.width ?? 1280;

async function openCommit(page: Page, subject: string | RegExp = "Merge branch 'feature/billing'") {
  const r = await repoByName("alpha");
  await open(page, r.id, "graph");
  await page.locator(".grow", { hasText: subject }).first().click();
  await expect(page.locator("aside.detail .cdetail")).toBeVisible();
  await settle(page);
  return r;
}

/** Controls (inputs, selects, buttons, tabs) that have no accessible name. */
async function unnamed(page: Page, scope: string) {
  return page.evaluate((scope) => {
    const out: string[] = [];
    const sel = "input, select, textarea, button, [role=tab], [role=checkbox], [role=button]";
    for (const root of Array.from(document.querySelectorAll(scope))) {
      for (const el of Array.from(root.querySelectorAll<HTMLElement>(sel))) {
        const r = el.getBoundingClientRect();
        if (r.width === 0 || r.height === 0 || getComputedStyle(el).visibility === "hidden") continue;
        const labels = (el as HTMLInputElement).labels ? Array.from((el as HTMLInputElement).labels!).map((l) => l.textContent?.trim() ?? "").join(" ") : "";
        const byId = (el.getAttribute("aria-labelledby") ?? "").split(/\s+/).map((i) => document.getElementById(i)?.textContent?.trim() ?? "").join(" ").trim();
        const name = (el.getAttribute("aria-label") || byId || labels || (el.tagName === "BUTTON" || el.getAttribute("role") ? el.textContent?.trim() : "") || el.getAttribute("title") || "").trim();
        if (!name) out.push(`${el.tagName.toLowerCase()}.${el.className}`);
      }
    }
    return out;
  }, scope);
}

// ---- D2 ------------------------------------------------------------------------------------

test("D2: the Details overlay leaves the top bar (tabs, Fetch/Pull/Push) visible and clickable", async ({ page }, info) => {
  await openCommit(page);
  const w = vw(info);
  const box = await page.locator("aside.detail").boundingBox();
  expect(box).toBeTruthy();
  if (w >= 1280) {
    // third column, never over the main area
    const main = await page.locator("main.main").boundingBox();
    expect(box!.x).toBeGreaterThanOrEqual(main!.x + main!.width - 1);
  } else if (w >= 700) {
    // tablet and small laptop: clearly narrower than the old 640px, starts under the top bar
    expect(box!.width, "overlay width").toBeLessThanOrEqual(Math.min(520, w * 0.5) + 1);
    const bar = await page.locator("header.topbar").boundingBox();
    expect(box!.y, "overlay starts under the top bar").toBeGreaterThanOrEqual(bar!.y + bar!.height - 1);
    for (const name of ["Graph", "Changes", "Branches"]) {
      const tab = page.getByRole("tab", { name: new RegExp(name) });
      const t = await tab.boundingBox();
      const hit = await page.evaluate(([x, y]) => document.elementFromPoint(x, y)?.closest("[role=tab]")?.textContent ?? "", [t!.x + t!.width / 2, t!.y + t!.height / 2]);
      expect(hit, `${name} tab is not covered`).toContain(name);
    }
    for (const label of ["Fetch from all remotes", /^Push/, /^Pull/]) {
      const b = page.getByRole("button", { name: label }).first();
      await expect(b).toBeVisible();
      const r = await b.boundingBox();
      const hit = await page.evaluate(([x, y]) => !!document.elementFromPoint(x, y)?.closest("header.topbar"), [r!.x + r!.width / 2, r!.y + r!.height / 2]);
      expect(hit, `${label} is not covered by the overlay`).toBe(true);
    }
    // the tabs keep working while the overlay is open
    await page.getByRole("tab", { name: /Changes/ }).click();
    await expect(page).toHaveURL(/\/changes$/);
    await expect(page.locator("aside.detail.open")).toHaveCount(0);
    await page.getByRole("tab", { name: /Graph/ }).click();
  } else {
    // phones: full-screen sheet with its own close button
    expect(box!.width).toBeGreaterThanOrEqual(w - 1);
  }
  if (w >= 700 && w < 1280) await openCommit(page);
  await expectNoHorizontalOverflow(page);
  await shot(page, info, "d2-details");
});

test("D2: back/forward and deep links do not reopen the Details overlay", async ({ page }, info) => {
  const r = await openCommit(page);
  if (vw(info) >= 1280) test.skip(true, "details is a fixed column here, there is no overlay to reopen");
  await expect(page.locator("aside.detail.open")).toHaveCount(1);
  // navigate by hash (what back/forward and a pasted deep link do)
  await page.evaluate((id) => (location.hash = `#/${id}/changes`), r.id);
  await expect(page.getByRole("tab", { name: /Changes/ })).toHaveAttribute("aria-selected", "true");
  await expect(page.locator("aside.detail.open")).toHaveCount(0);
  await page.goBack();
  await expect(page.getByRole("tab", { name: /Graph/ })).toHaveAttribute("aria-selected", "true");
  await expect(page.locator("aside.detail.open")).toHaveCount(0);
  await page.goForward();
  await expect(page.locator("aside.detail.open")).toHaveCount(0);
  // a deep link into a repo starts with the overlay closed
  await page.goto(`/#/${r.id}/graph`);
  await page.reload();
  await expect(page.locator("header.topbar")).toBeVisible();
  await expect(page.locator("aside.detail.open")).toHaveCount(0);
});

// ---- D3 ------------------------------------------------------------------------------------

type Sock = { close: () => void };

async function withBlockableDaemon(page: Page) {
  const state = { blocked: false, socks: [] as Sock[] };
  await page.routeWebSocket(/\/api\/ws/, (ws) => {
    if (state.blocked) return void ws.close();
    ws.connectToServer();
    state.socks.push(ws);
  });
  await page.route("**/api/**", (route) => (state.blocked ? route.abort("connectionrefused") : route.continue()));
  return {
    down() {
      state.blocked = true;
      state.socks.splice(0).forEach((s) => s.close());
    },
    up() {
      state.blocked = false;
    },
  };
}

test("D3: offline banner appears when the daemon is unreachable and clears by itself", async ({ page }, info) => {
  test.setTimeout(60_000);
  const net = await withBlockableDaemon(page);
  const r = await repoByName("alpha");
  await open(page, r.id, "graph");
  const banner = page.getByTestId("offline-banner").first();
  await expect(banner).toHaveCount(0);

  net.down();
  await expect(banner).toBeVisible({ timeout: 15_000 });
  await expect(banner).toContainText(/Offline/);
  await expect(banner).toContainText(/Reconnecting automatically/);
  await expect(banner.getByRole("button", { name: "Retry now" })).toBeVisible();
  await expectNoHorizontalOverflow(page);
  await shot(page, info, "d3-offline");

  // stays down while the daemon is unreachable, even after a failed "Retry now"
  await banner.getByRole("button", { name: "Retry now" }).click();
  await expect(banner).toBeVisible();

  net.up();
  await expect(page.getByTestId("offline-banner")).toHaveCount(0, { timeout: 20_000 });
  await expect(page.getByText("Back online")).toBeVisible();
  // data works again
  await expect(page.locator(".grow").first()).toBeVisible();
});

test("D3: a failed API call alone (socket still up) shows the banner, and Retry now recovers", async ({ page }) => {
  test.setTimeout(60_000);
  const r = await repoByName("alpha");
  await open(page, r.id, "graph");
  let blocked = true;
  await page.route("**/api/**", (route) => (blocked ? route.abort("connectionrefused") : route.continue()));
  await page.getByRole("button", { name: "Fetch from all remotes" }).click();
  await expect(page.getByTestId("offline-banner").first()).toBeVisible({ timeout: 10_000 });
  blocked = false;
  await page.getByTestId("offline-banner").first().getByRole("button", { name: "Retry now" }).click();
  await expect(page.getByTestId("offline-banner")).toHaveCount(0, { timeout: 10_000 });
});

test("D3: the banner is also visible inside the full-screen Details sheet on phones", async ({ page }, info) => {
  test.setTimeout(60_000);
  const net = await withBlockableDaemon(page);
  await openCommit(page);
  net.down();
  const visible = page.locator('[data-testid="offline-banner"]:visible');
  await expect(visible.first()).toBeVisible({ timeout: 15_000 });
  if (vw(info) < 700) {
    await expect(page.locator("aside.detail [data-testid=offline-banner]")).toBeVisible();
    await shot(page, info, "d3-offline-sheet");
  }
  net.up();
  await expect(page.getByTestId("offline-banner")).toHaveCount(0, { timeout: 20_000 });
});

// ---- D4 ------------------------------------------------------------------------------------

test("D4: every control in commit details, the graph and the commit form has an accessible name", async ({ page }) => {
  await openCommit(page);
  expect(await unnamed(page, "aside.detail")).toEqual([]);
  expect(await unnamed(page, ".graph")).toEqual([]);
  const r = await freshRepo("a11y");
  await open(page, r.id, "changes");
  expect(await unnamed(page, "main")).toEqual([]);
  // the amend checkbox is reachable by its name
  await expect(page.getByRole("checkbox", { name: "Amend last commit" })).toBeVisible();
});

test("D4: the commit graph shows a visible focus ring when focused with the keyboard", async ({ page }, info) => {
  const r = await repoByName("alpha");
  await open(page, r.id, "graph");
  await expect(page.locator(".grow").first()).toBeVisible();
  const grid = page.getByRole("grid", { name: /Commit graph/ });
  await page.keyboard.press("Shift"); // keyboard modality: :focus-visible applies
  await grid.focus();
  const ring = await grid.evaluate((el) => {
    const cs = getComputedStyle(el);
    return { style: cs.outlineStyle, width: parseFloat(cs.outlineWidth), color: cs.outlineColor };
  });
  expect(ring.style).not.toBe("none");
  expect(ring.width).toBeGreaterThanOrEqual(2);
  expect(ring.color).not.toMatch(/rgba\(0, 0, 0, 0\)|transparent/);
  // the arrow keys still move the selection while the ring is shown
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("Enter");
  await shot(page, info, "d4-graph-focus");
});

// ---- D5 ------------------------------------------------------------------------------------

test("D5: Details has exactly one 'Close details' button (and it works)", async ({ page }, info) => {
  await openCommit(page);
  const w = vw(info);
  const close = page.getByRole("button", { name: "Close details" });
  await expect(close).toHaveCount(1);
  if (w >= 1280) {
    // wide screens: the column collapses and the graph takes its space
    await close.click();
    await expect(page.locator("aside.detail")).toHaveCount(0);
    await expect(close).toHaveCount(0);
    return;
  }
  // the buttons in the pane header have distinct names
  const names = await page.locator("aside.detail .dtop button:visible").evaluateAll((els) => els.map((e) => e.getAttribute("aria-label") || e.textContent?.trim()));
  expect(new Set(names).size).toBe(names.length);
  await close.click();
  await expect(page.locator("aside.detail.open")).toHaveCount(0);
});

// ---- D6 ------------------------------------------------------------------------------------

test("D6: the commit hash and its copy button stay on one line", async ({ page }, info) => {
  await openCommit(page);
  const hash = page.locator(".hashfull");
  const copy = page.getByRole("button", { name: "Copy hash" });
  await expect(hash).toBeVisible();
  await expect(copy).toBeVisible();
  const h = await hash.boundingBox();
  const c = await copy.boundingBox();
  const panel = await page.locator(".cmeta").boundingBox();
  const lineHeight = await hash.evaluate((el) => parseFloat(getComputedStyle(el).lineHeight) || 16);
  expect(h!.height, "hash is a single line").toBeLessThanOrEqual(lineHeight * 1.6);
  expect(Math.abs(h!.y + h!.height / 2 - (c!.y + c!.height / 2)), "copy button on the hash's line").toBeLessThanOrEqual(8);
  expect(c!.x, "copy button after the hash").toBeGreaterThanOrEqual(h!.x + h!.width - 1);
  expect(c!.x + c!.width, "copy button inside the panel").toBeLessThanOrEqual(panel!.x + panel!.width + 1);
  const sw = await page.locator(".cmeta").evaluate((el) => [el.scrollWidth, el.clientWidth]);
  expect(sw[0], "no sideways scroll inside the commit panel").toBeLessThanOrEqual(sw[1]);
  // the full 40-character hash is still shown in one piece
  expect((await hash.textContent())!.trim()).toMatch(/^[0-9a-f]{40}$/);
  await expectNoHorizontalOverflow(page);
  await shot(page, info, "d6-commit-panel");
});
