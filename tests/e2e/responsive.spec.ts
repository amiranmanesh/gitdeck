import { expect, test } from "@playwright/test";
import { expectControlsOnScreen, expectNoHorizontalOverflow, expectTapTargets, isNarrow, isTouch, open, repoByName, shot } from "./support";

// Runs at all six viewports. Each screen is checked for layout invariants and a screenshot is saved to tests/shots.

test.beforeEach(async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(String(e)));
  page.on("console", (m) => m.type() === "error" && errors.push(m.text()));
  (page as any)._errs = errors;
});
test.afterEach(async ({ page }) => {
  expect((page as any)._errs, "console / page errors").toEqual([]);
});

test("graph: lanes, labels, columns and uncommitted row", async ({ page }, info) => {
  const alpha = await repoByName("alpha");
  await open(page, alpha.id, "graph");
  const rows = page.locator(".grow[role=row]");
  await expect(rows.first()).toContainText("Uncommitted changes");
  await expect(page.locator(".grow", { hasText: "Merge branch 'feature/billing'" })).toBeVisible();
  await expect(page.locator(".grow svg").first()).toBeVisible();
  // labels
  await expect(page.locator(".grow", { hasText: "Hotfix crash on empty input" })).toContainText("hotfix/crash");
  // columns obey the container-query rules
  const w = info.project.use.viewport!.width;
  await expectNoHorizontalOverflow(page);
  await expectControlsOnScreen(page);
  await shot(page, info, "graph");
});

test("graph: selecting a commit opens its files, and a file shows a diff", async ({ page }, info) => {
  const alpha = await repoByName("alpha");
  await open(page, alpha.id, "graph");
  await page.locator(".grow", { hasText: "Hotfix crash on empty input" }).click();
  const detail = page.locator("aside.detail");
  await expect(detail).toBeVisible();
  await expect(detail).toContainText("Hotfix crash on empty input");
  await expect(detail).toContainText("parser.go");
  await expectNoHorizontalOverflow(page);
  await expectControlsOnScreen(page);
  await shot(page, info, "commit-detail");
  await detail.getByText("parser.go").first().click();
  await expect(page.locator(".hunk").first()).toBeVisible();
  await expect(page.locator(".hbody .add").first()).toContainText("hotfix");
  await expectNoHorizontalOverflow(page);
  await shot(page, info, "commit-diff");
});

test("changes: staged, unstaged and untracked sections", async ({ page }, info) => {
  const alpha = await repoByName("alpha");
  await open(page, alpha.id, "changes");
  await expect(page.getByText("Staged").first()).toBeVisible();
  await expect(page.getByText("parser.go").first()).toBeVisible();
  await expect(page.getByText("newfile.go").first()).toBeVisible();
  await expect(page.getByRole("textbox", { name: "Commit message" })).toBeVisible();
  await expectNoHorizontalOverflow(page);
  await expectControlsOnScreen(page);
  if (isTouch(info)) await expectTapTargets(page, ".changes", 32);
  await shot(page, info, "changes");
  await page.getByText("README.md").first().click();
  await expect(page.locator(".hunk").first()).toBeVisible();
  await expectNoHorizontalOverflow(page);
  await shot(page, info, "changes-diff");
});

test("branches tab", async ({ page }, info) => {
  const alpha = await repoByName("alpha");
  await open(page, alpha.id, "branches");
  await expect(page.getByText("feature/login").first()).toBeVisible();
  await expect(page.getByText("v0.2.0").first()).toBeVisible();
  await expectNoHorizontalOverflow(page);
  await expectControlsOnScreen(page);
  await shot(page, info, "branches");
});

test("conflict state shows continue / abort", async ({ page }, info) => {
  const gamma = await repoByName("gamma");
  await open(page, gamma.id, "changes");
  await expect(page.getByRole("status").filter({ hasText: /merge/i }).first()).toBeVisible();
  await expect(page.getByRole("button", { name: /abort/i })).toBeVisible();
  await expect(page.getByRole("button", { name: /continue/i })).toBeVisible();
  await page.getByText("shared.txt").first().click();
  await expect(page.getByRole("button", { name: /keep ours/i })).toBeVisible();
  await expectNoHorizontalOverflow(page);
  await expectControlsOnScreen(page);
  await shot(page, info, "conflict");
});

test("repo switcher (Cmd+K or the sidebar button) filters and jumps", async ({ page }, info) => {
  const alpha = await repoByName("alpha");
  await open(page, alpha.id, "graph");
  if (isNarrow(info)) {
    await page.getByRole("button", { name: "Open repository list" }).click();
    await shot(page, info, "drawer");
    await page.getByRole("button", { name: "Quick switch repository" }).click();
  } else {
    await page.keyboard.press("ControlOrMeta+k");
  }
  const dlg = page.getByRole("dialog", { name: "Switch repository" });
  await expect(dlg).toBeVisible();
  await expect(dlg.getByRole("option")).toHaveCount(4);
  await shot(page, info, "switcher");
  await expectNoHorizontalOverflow(page);
  const box = await dlg.boundingBox();
  const vp = page.viewportSize()!;
  expect(box!.x).toBeGreaterThanOrEqual(0);
  expect(box!.x + box!.width).toBeLessThanOrEqual(vp.width);
  await page.getByRole("textbox", { name: "Search repositories" }).fill("bet");
  await expect(dlg.getByRole("option")).toHaveCount(1);
  await page.keyboard.press("Enter");
  await expect(dlg).toBeHidden();
  await expect(page).toHaveURL(/#\/[0-9a-f]+\/graph/);
  await expect(page.locator(".grow", { hasText: "Add config" })).toBeVisible();
});

test("sidebar lists repos with branch, ahead and dirty badges", async ({ page }, info) => {
  const alpha = await repoByName("alpha");
  await open(page, alpha.id, "graph");
  if (isNarrow(info)) await page.getByRole("button", { name: "Open repository list" }).click();
  const sb = page.getByRole("complementary", { name: "Repositories" });
  await expect(sb).toBeVisible();
  await expect(sb.getByRole("button", { name: /^alpha main/ })).toContainText("↑2");
  await expect(sb.getByRole("button", { name: /nested\/deep\/gamma/ })).toContainText("merge");
  await expect(sb.getByText("skipme")).toHaveCount(0);
  await expectControlsOnScreen(page);
  if (isTouch(info)) await expectTapTargets(page, ".sidebar", 32);
});

test("toolbar fits and keeps every control reachable", async ({ page }, info) => {
  const alpha = await repoByName("alpha");
  await open(page, alpha.id, "graph");
  for (const n of [/Fetch from all remotes/, /Pull from/, /Push to/, /Current branch/]) await expect(page.getByRole("button", { name: n })).toBeVisible();
  await expect(page.getByRole("tab", { name: "Graph" })).toBeVisible();
  await expect(page.getByRole("tab", { name: /Changes/ })).toBeVisible();
  await expectControlsOnScreen(page, ".toolbar");
  if (isTouch(info)) await expectTapTargets(page, ".toolbar", 32);
});

test("dark and light themes both render", async ({ page }, info) => {
  const alpha = await repoByName("alpha");
  for (const scheme of ["dark", "light"] as const) {
    await page.emulateMedia({ colorScheme: scheme });
    await open(page, alpha.id, "graph");
    await expect(page.locator(".grow").first()).toBeVisible();
    if (info.project.name === "desktop-1280") await shot(page, info, `graph-${scheme}`);
  }
});
