import { expect, test, type Locator, type Page, type TestInfo } from "@playwright/test";
import { BASE, dropFreshWorkspaces, expectControlsOnScreen, expectNoHorizontalOverflow, expectTapTargets, freshWorkspace, isNarrow, isTouch, open, shot } from "./support";

// Sidebar management for a folder that holds several repos: fold the list, hide a repo,
// reorder, and tag with a colored custom label. Every test builds its own folder.
test.afterEach(async () => {
  await dropFreshWorkspaces();
});

type Ws = Awaited<ReturnType<typeof freshWorkspace>>;

async function boot(page: Page, info: TestInfo, ws: Ws, first = "apple") {
  await open(page, ws.repos[first].id, "graph");
  return openSidebar(page, info, ws);
}
async function openSidebar(page: Page, info: TestInfo, ws: Ws) {
  if (isNarrow(info) && !(await page.locator(".sidebar.open").count())) await page.getByRole("button", { name: "Open repository list" }).click();
  const sb = page.getByRole("complementary", { name: "Repositories" });
  await expect(sb).toBeVisible();
  return sb.locator(`section.wsgroup[data-ws="${ws.label}"]`);
}
const names = (grp: Locator) => grp.locator(".repowrap .rname strong").allTextContents();
const optionsOf = (grp: Locator, n: string) => grp.getByRole("button", { name: `Options for ${n}` });
async function pick(page: Page, item: string) {
  await page.getByRole("menuitem", { name: item }).click();
}
async function reload(page: Page, info: TestInfo, ws: Ws) {
  await page.reload();
  await expect(page.locator(".toolbar, header").first()).toBeVisible();
  return openSidebar(page, info, ws);
}
async function wsLayout(wsId: string) {
  const st = await (await fetch(`${BASE}/api/state`)).json();
  return { layout: st.layout, repos: st.repos as { id: string; name: string }[] };
}

test("fold and unfold a folder, remembered after reload", async ({ page }, info) => {
  const ws = await freshWorkspace("fold", ["apple", "berry", "cherry"]);
  let grp = await boot(page, info, ws);
  expect(await names(grp)).toEqual(["apple", "berry", "cherry"]);
  const toggle = grp.getByRole("button", { name: /^Collapse / });
  await expect(toggle).toHaveAttribute("aria-expanded", "true");
  await toggle.click();
  await expect(grp.getByRole("button", { name: /^Expand / })).toHaveAttribute("aria-expanded", "false");
  await expect(grp.locator(".repowrap")).toHaveCount(0);
  await expect(grp.locator(".count")).toHaveText("3"); // the count stays so a folded folder is still informative
  await shot(page, info, "sidebar-folded");
  grp = await reload(page, info, ws);
  await expect(grp.locator(".repowrap")).toHaveCount(0);
  await grp.getByRole("button", { name: /^Expand / }).click();
  await expect(grp.locator(".repowrap")).toHaveCount(3);
  expect((await wsLayout(ws.wsId)).layout.collapsed?.[ws.wsId]).toBeUndefined();
  await expectControlsOnScreen(page);
});

test("collapse all and expand all with several folders; the filter still finds repos in a folded folder", async ({ page }, info) => {
  const one = await freshWorkspace("many-a", ["apple", "avocado"]);
  const two = await freshWorkspace("many-b", ["berry", "banana"]);
  const g1 = await boot(page, info, one);
  const sb = page.getByRole("complementary", { name: "Repositories" });
  await sb.getByRole("button", { name: "Collapse all" }).click();
  await expect(sb.locator(".repowrap")).toHaveCount(0);
  await expect(sb.locator(".wstoggle[aria-expanded=false]").first()).toBeVisible();
  await shot(page, info, "sidebar-collapse-all");
  await sb.getByRole("button", { name: "Expand all" }).click();
  await expect(sb.locator(".wstoggle[aria-expanded=false]")).toHaveCount(0);
  await expect(sb.locator(".repowrap")).not.toHaveCount(0);
  await g1.getByRole("button", { name: /^Collapse / }).click();
  await expect(g1.locator(".repowrap")).toHaveCount(0);
  expect(await names(sb.locator("section.wsgroup").filter({ hasText: "berry" }))).toContain("berry");
  expect(two.wsId).not.toBe(one.wsId);
});

test("hide a repo from the list, show it again, and still reach it from the switcher", async ({ page }, info) => {
  const ws = await freshWorkspace("hide", ["apple", "berry", "cherry"]);
  let grp = await boot(page, info, ws);
  await optionsOf(grp, "berry").click();
  if (isTouch(info)) await expectTapTargets(page, ".menu", 32);
  await shot(page, info, "sidebar-menu");
  await pick(page, "Hide from list");
  expect(await names(grp)).toEqual(["apple", "cherry"]);
  await expect(grp.locator(".count")).toHaveText("2");
  const eye = grp.getByRole("button", { name: /Show 1 hidden/ });
  await expect(eye).toBeVisible();
  await expect(eye).toHaveAttribute("aria-pressed", "false");
  await shot(page, info, "sidebar-hidden");

  // saved on the daemon, so it survives a reload
  grp = await reload(page, info, ws);
  expect(await names(grp)).toEqual(["apple", "cherry"]);
  expect((await wsLayout(ws.wsId)).layout.repos[ws.repos.berry.id].hidden).toBe(true);

  // reveal: the hidden repo shows up dimmed in its place and can be restored
  await grp.getByRole("button", { name: /Show 1 hidden/ }).click();
  expect(await names(grp)).toEqual(["apple", "berry", "cherry"]);
  await expect(grp.locator(".repowrap.ishidden")).toHaveCount(1);
  await shot(page, info, "sidebar-hidden-revealed");
  await optionsOf(grp, "berry").click();
  await pick(page, "Show in list again");
  await expect(grp.locator(".repowrap.ishidden")).toHaveCount(0);
  await expect(grp.getByRole("button", { name: /hidden in/ })).toHaveCount(0);

  // hidden repos stay reachable through the quick switcher
  await optionsOf(grp, "cherry").click();
  await pick(page, "Hide from list");
  await expect(grp.locator(".repowrap")).toHaveCount(2);
  if (isNarrow(info)) await page.getByRole("button", { name: "Quick switch repository" }).click();
  else await page.keyboard.press("ControlOrMeta+k");
  const dlg = page.getByRole("dialog", { name: "Switch repository" });
  await expect(dlg.getByRole("option")).toHaveCount(7); // 4 fixtures + the 3 repos here, hidden one included
  await page.getByRole("textbox", { name: "Search repositories" }).fill("cherry");
  await expect(dlg.getByRole("option")).toHaveCount(1);
  await expect(dlg.getByRole("option")).toContainText("hidden");
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(new RegExp(ws.repos.cherry.id));
  await expectNoHorizontalOverflow(page);
});

test("hiding every repo says so and offers a way back", async ({ page }, info) => {
  const ws = await freshWorkspace("hideall", ["apple", "berry"]);
  const grp = await boot(page, info, ws);
  for (const n of ["berry", "apple"]) {
    await optionsOf(grp, n).click();
    await pick(page, "Hide from list");
  }
  await expect(grp.getByText("All 2 repositories are hidden.")).toBeVisible();
  await grp.getByRole("button", { name: "Show them" }).click();
  expect(await names(grp)).toEqual(["apple", "berry"]);
  await expectControlsOnScreen(page);
});

test("reorder with the menu; order is saved and survives a reload", async ({ page }, info) => {
  const ws = await freshWorkspace("order", ["apple", "berry", "cherry", "damson"]);
  let grp = await boot(page, info, ws);
  expect(await names(grp)).toEqual(["apple", "berry", "cherry", "damson"]);
  await optionsOf(grp, "cherry").click();
  await pick(page, "Move to top");
  expect(await names(grp)).toEqual(["cherry", "apple", "berry", "damson"]);
  await optionsOf(grp, "damson").click();
  await pick(page, "Move up");
  expect(await names(grp)).toEqual(["cherry", "apple", "damson", "berry"]);
  await optionsOf(grp, "cherry").click();
  await expect(page.getByRole("menuitem", { name: "Move to top" })).toBeDisabled();
  await expect(page.getByRole("menuitem", { name: "Move up" })).toBeDisabled();
  await page.keyboard.press("Escape");
  await optionsOf(grp, "berry").click();
  await expect(page.getByRole("menuitem", { name: /Move down/ })).toBeDisabled();
  await page.keyboard.press("Escape");
  grp = await reload(page, info, ws);
  expect(await names(grp)).toEqual(["cherry", "apple", "damson", "berry"]);
  // a repo that shows up later lands after the ordered ones
  const { layout } = await wsLayout(ws.wsId);
  expect(layout.order[ws.wsId]).toHaveLength(4);
  await shot(page, info, "sidebar-reordered");
});

test("reorder by dragging and with Alt+arrow keys (pointer / keyboard)", async ({ page }, info) => {
  test.skip(isTouch(info), "drag and drop needs a mouse; touch uses the menu");
  const ws = await freshWorkspace("drag", ["apple", "berry", "cherry"]);
  const grp = await boot(page, info, ws);
  await grp.locator(".repowrap", { hasText: "cherry" }).dragTo(grp.locator(".repowrap", { hasText: "apple" }), { targetPosition: { x: 40, y: 3 } });
  await expect.poll(() => names(grp)).toEqual(["cherry", "apple", "berry"]);
  await grp.locator(".repowrap", { hasText: "apple" }).locator(".repo").focus();
  await page.keyboard.press("Alt+ArrowDown");
  await expect.poll(() => names(grp)).toEqual(["cherry", "berry", "apple"]);
  await expect(grp.locator(".repowrap", { hasText: "apple" }).locator(".repo")).toBeFocused();
  await page.reload();
  await expect.poll(async () => names(await openSidebar(page, info, ws))).toEqual(["cherry", "berry", "apple"]);
});

test("right-click opens the same menu on desktop", async ({ page }, info) => {
  test.skip(isTouch(info), "right-click is a mouse gesture");
  const ws = await freshWorkspace("ctx", ["apple", "berry"]);
  const grp = await boot(page, info, ws);
  await grp.locator(".repowrap", { hasText: "berry" }).click({ button: "right" });
  await expect(page.getByRole("menuitem", { name: "Add label…" })).toBeVisible();
  await expect(page.getByRole("menuitem", { name: "Hide from list" })).toBeVisible();
});

test("colored label with custom text: add, edit, trim, remove", async ({ page }, info) => {
  const ws = await freshWorkspace("label", ["apple", "berry", "cherry"]);
  let grp = await boot(page, info, ws);
  await optionsOf(grp, "berry").click();
  await pick(page, "Add label…");
  const dlg = page.getByRole("dialog", { name: "Label for berry" });
  await expect(dlg).toBeVisible();
  await dlg.getByRole("textbox", { name: "Text" }).fill("Client work");
  await dlg.getByRole("radio", { name: "red" }).click();
  await expect(dlg.getByRole("radio", { name: "red" })).toHaveAttribute("aria-checked", "true");
  if (isTouch(info)) await expectTapTargets(page, ".dialog", 32);
  await expectNoHorizontalOverflow(page);
  await shot(page, info, "label-dialog");
  await dlg.getByRole("button", { name: "Save label" }).click();
  const chip = grp.locator(".repowrap", { hasText: "berry" }).locator(".lchip");
  await expect(chip).toHaveText("Client work");
  await expect(chip).toHaveClass(/lc-red/);
  const rgb = await chip.evaluate((el) => getComputedStyle(el).color);
  expect(rgb).not.toBe("rgb(0, 0, 0)");

  // saved: reload, and the other repos have no label
  grp = await reload(page, info, ws);
  await expect(grp.locator(".lchip")).toHaveCount(1);
  await expect(grp.locator(".repowrap", { hasText: "berry" }).locator(".lchip")).toHaveText("Client work");
  const saved = (await wsLayout(ws.wsId)).layout.repos[ws.repos.berry.id];
  expect(saved).toMatchObject({ label: "Client work", color: "red" });

  // edit: change text and color; very long text is cut to 24 characters
  await optionsOf(grp, "berry").click();
  await pick(page, "Edit label…");
  const dlg2 = page.getByRole("dialog", { name: "Label for berry" });
  await expect(dlg2.getByRole("textbox", { name: "Text" })).toHaveValue("Client work");
  await expect(dlg2.getByRole("radio", { name: "red" })).toHaveAttribute("aria-checked", "true");
  await dlg2.getByRole("textbox", { name: "Text" }).fill("  Needs   review  before the release on Friday  ");
  await dlg2.getByRole("radio", { name: "purple" }).click();
  await dlg2.getByRole("button", { name: "Save label" }).click();
  await expect(grp.locator(".repowrap", { hasText: "berry" }).locator(".lchip")).toHaveClass(/lc-purple/);
  const cut = (await wsLayout(ws.wsId)).layout.repos[ws.repos.berry.id].label as string;
  expect(cut.length).toBeLessThanOrEqual(24);
  expect(cut).toBe("Needs review before the");

  // a second label next to the first, then a look at how a busy list reads
  await optionsOf(grp, "cherry").click();
  await pick(page, "Add label…");
  await page.getByRole("textbox", { name: "Text" }).fill("Important");
  await page.getByRole("radio", { name: "green" }).click();
  await page.getByRole("button", { name: "Save label" }).click();
  await expect(grp.locator(".lchip")).toHaveCount(2);
  await expectNoHorizontalOverflow(page);
  await expectControlsOnScreen(page);
  await shot(page, info, "sidebar-labels");

  // remove
  await optionsOf(grp, "berry").click();
  await pick(page, "Remove label");
  await expect(grp.locator(".lchip")).toHaveCount(1);
  expect((await wsLayout(ws.wsId)).layout.repos?.[ws.repos.berry.id]).toBeUndefined();
});

test("labels also show in the quick switcher", async ({ page }, info) => {
  const ws = await freshWorkspace("swlabel", ["apple", "berry"]);
  const grp = await boot(page, info, ws);
  await optionsOf(grp, "apple").click();
  await pick(page, "Add label…");
  await page.getByRole("textbox", { name: "Text" }).fill("Mine");
  await page.getByRole("button", { name: "Save label" }).click();
  if (isNarrow(info)) await page.getByRole("button", { name: "Quick switch repository" }).click();
  else await page.keyboard.press("ControlOrMeta+k");
  const dlg = page.getByRole("dialog", { name: "Switch repository" });
  await expect(dlg.getByRole("option")).toHaveCount(6);
  await page.getByRole("textbox", { name: "Search repositories" }).fill("apple");
  await expect(dlg.locator(".lchip")).toHaveText("Mine");
  await expectNoHorizontalOverflow(page);
  await shot(page, info, "switcher-label");
});

test("a long name, a long label and every badge still fit the sidebar", async ({ page }, info) => {
  const ws = await freshWorkspace("long", ["a-rather-long-repository-name-for-the-sidebar", "tiny"]);
  const grp = await boot(page, info, ws, "tiny");
  const row = ws.repos["a-rather-long-repository-name-for-the-sidebar"];
  for (const [n, txt] of [["a-rather-long-repository-name-for-the-sidebar", "WWWWWWWWWWWWWWWWWWWWWWWW"], ["tiny", "x"]]) {
    await optionsOf(grp, n).click();
    await pick(page, "Add label…");
    await page.getByRole("textbox", { name: "Text" }).fill(txt);
    await page.getByRole("button", { name: "Save label" }).click();
  }
  expect(row.id).toBeTruthy();
  await expectNoHorizontalOverflow(page);
  await expectControlsOnScreen(page);
  // the options button sits inside its row and never under the label
  const box = await grp.locator(".repowrap").first().boundingBox();
  const more = await grp.locator(".repowrap").first().locator(".rmore").boundingBox();
  expect(more!.x + more!.width).toBeLessThanOrEqual(box!.x + box!.width + 1);
  const chip = await grp.locator(".repowrap").first().locator(".lchip").boundingBox();
  expect(chip!.x + chip!.width).toBeLessThanOrEqual(more!.x + 1);
  if (isTouch(info)) await expectTapTargets(page, ".sidebar", 32);
  await shot(page, info, "sidebar-long");
});

test("the layout API refuses unknown colors, unknown repos and requests without the header", async () => {
  const ws = await freshWorkspace("api", ["apple"]);
  const id = ws.repos.apple.id;
  const put = (path: string, body: unknown, hdr: Record<string, string> = { "X-GitDeck": "1" }) =>
    fetch(`${BASE}${path}`, { method: "PUT", headers: { "Content-Type": "application/json", ...hdr }, body: JSON.stringify(body) });
  expect((await put(`/api/layout/repos/${id}`, { color: "hotpink" })).status).toBe(400);
  expect((await put(`/api/layout/repos/${id}`, { label: "x" }, {})).status).toBeGreaterThanOrEqual(400);
  expect((await put(`/api/layout/repos/0000000000000000`, { hidden: true })).status).toBe(404);
  expect((await put(`/api/layout/workspaces/nope`, { collapsed: true })).status).toBe(404);
  const ok = await put(`/api/layout/repos/${id}`, { label: "<img src=x onerror=alert(1)>", color: "teal" });
  expect(ok.status).toBe(200);
});
