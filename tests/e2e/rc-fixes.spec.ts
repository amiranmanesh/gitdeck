import { expect, test, type Page } from "@playwright/test";
import { homedir } from "node:os";
import { BASE, expectNoHorizontalOverflow, open, repoByName, settle, shot } from "./support";

// Release-candidate fixes from the QA report:
//  P1  the folder picker must never add the whole home folder by accident
//  P2  a phone on its side (740x360) keeps a usable Changes list

const H = { "Content-Type": "application/json", "X-GitDeck": "1" };
const WS = "/tmp/gitdeck-e2e/ws";

const workspacePaths = async (): Promise<string[]> => ((await (await fetch(`${BASE}/api/state`)).json()).workspaces as { path: string }[]).map((w) => w.path);

/** Opens the picker the way the Add folder button does (web build, no native bridge). */
async function openPicker(page: Page) {
  // fire and forget: the promise only settles when the picker closes
  await page.evaluate(() => {
    void (window as any).__gitdeck.addFolder();
  });
  await expect(page.getByRole("dialog", { name: "Choose a folder" })).toBeVisible();
}

// ---- P1: API -------------------------------------------------------------------------------

test("P1 api: a bare home folder, ~ and / are refused until confirmed, nothing is saved", async () => {
  const before = await workspacePaths();
  for (const path of [homedir(), "~", "/"]) {
    const r = await fetch(`${BASE}/api/workspaces`, { method: "POST", headers: H, body: JSON.stringify({ path }) });
    expect(r.status, `path ${path}`).toBe(409);
    const body = await r.json();
    expect(body.code).toBe("broad_root");
    expect(body.error).toMatch(/home folder|root of the disk/);
  }
  expect(await workspacePaths()).toEqual(before);
});

test("P1 api: a normal folder still needs no confirmation", async () => {
  const r = await fetch(`${BASE}/api/workspaces`, { method: "POST", headers: H, body: JSON.stringify({ path: WS }) });
  expect(r.status).toBe(200);
});

// ---- P1: picker ----------------------------------------------------------------------------

test("P1 picker: a late answer for the starting folder cannot change the chosen folder", async ({ page }) => {
  const r = await repoByName("alpha");
  await open(page, r.id, "graph");

  // Hold back the first answer (the starting folder, home) until the test lets it go,
  // so the result does not depend on how fast the machine is.
  let held = 0;
  let release: () => void = () => {};
  const gate = new Promise<void>((res) => (release = res));
  await page.route(/\/api\/fs\?/, async (route) => {
    const u = new URL(route.request().url());
    if (!u.searchParams.get("path") && held++ === 0) await gate;
    await route.continue();
  });
  let posted = "";
  await page.route("**/api/workspaces", async (route) => {
    if (route.request().method() === "POST") {
      posted = JSON.parse(route.request().postData() ?? "{}").path;
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ added: false }) });
    } else await route.continue();
  });

  await openPicker(page);
  const dlg = page.getByRole("dialog", { name: "Choose a folder" });
  const use = dlg.getByRole("button", { name: "Use this folder" });
  // nothing is chosen while the first answer is still on its way
  await expect(use).toBeDisabled();

  // the picker has asked for the starting folder (that answer is held back)
  await expect.poll(() => held).toBe(1);

  // go somewhere else before the slow answer arrives
  await dlg.getByLabel("Folder path").fill(WS);
  await expect(dlg.getByLabel("Folder path")).toHaveValue(WS);
  await dlg.getByRole("button", { name: "Go", exact: true }).click();
  await expect(dlg.getByLabel("Folder path")).toHaveValue(/\/tmp\/gitdeck-e2e\/ws$/);
  await expect(use).toBeEnabled();

  // let the stale home answer arrive, then check it did not replace anything
  release();
  await expect.poll(() => held).toBe(1);
  await page.waitForTimeout(600);
  await expect(dlg.getByLabel("Folder path")).toHaveValue(/\/tmp\/gitdeck-e2e\/ws$/);
  await expect(use).toBeEnabled();
  await shot(page, test.info(), "p1-picker-after-late-answer");
  await use.click();
  await expect.poll(() => posted).toMatch(/\/tmp\/gitdeck-e2e\/ws$/);
  expect(posted).not.toBe(homedir());
});

test("P1 picker: reopening starts clean and keeps Use disabled until the folder is read", async ({ page }) => {
  const r = await repoByName("alpha");
  await open(page, r.id, "graph");
  await openPicker(page);
  const dlg = page.getByRole("dialog", { name: "Choose a folder" });
  await expect(dlg.getByRole("button", { name: "Use this folder" })).toBeEnabled();
  await dlg.getByRole("button", { name: "Cancel" }).click();
  await expect(dlg).toBeHidden();

  await page.route(/\/api\/fs\?/, async (route) => {
    await new Promise((res) => setTimeout(res, 800));
    await route.continue();
  });
  await openPicker(page);
  await expect(dlg.getByRole("button", { name: "Use this folder" })).toBeDisabled();
  await expect(dlg.getByLabel("Folder path")).toHaveValue("");
  await expect(dlg.getByRole("button", { name: "Use this folder" })).toBeEnabled();
});

test("P1 picker: a path typed but not opened cannot be used by mistake", async ({ page }) => {
  const r = await repoByName("alpha");
  await open(page, r.id, "graph");
  await openPicker(page);
  const dlg = page.getByRole("dialog", { name: "Choose a folder" });
  await expect(dlg.getByRole("button", { name: "Use this folder" })).toBeEnabled();
  await dlg.getByLabel("Folder path").fill("/tmp");
  await expect(dlg.getByRole("button", { name: "Use this folder" })).toBeDisabled();
  await dlg.getByRole("button", { name: "Go", exact: true }).click();
  await expect(dlg.getByRole("button", { name: "Use this folder" })).toBeEnabled();
});

test("P1 picker: choosing the home folder asks first, and Cancel adds nothing", async ({ page }, info) => {
  const r = await repoByName("alpha");
  const before = await workspacePaths();
  await open(page, r.id, "graph");
  await openPicker(page);
  const dlg = page.getByRole("dialog", { name: "Choose a folder" });
  // the picker starts in the home folder
  await expect(dlg.getByLabel("Folder path")).toHaveValue(homedir());
  await dlg.getByRole("button", { name: "Use this folder" }).click();

  const ask = page.getByRole("dialog", { name: "Add this whole folder?" });
  await expect(ask).toBeVisible();
  await expect(ask).toContainText("whole home folder");
  await settle(page);
  await expectNoHorizontalOverflow(page);
  const box = (await ask.boundingBox())!;
  const vp = page.viewportSize()!;
  expect(box.x).toBeGreaterThanOrEqual(0);
  expect(box.x + box.width).toBeLessThanOrEqual(vp.width);
  expect(box.y + box.height).toBeLessThanOrEqual(vp.height);
  await shot(page, info, "p1-confirm-home");
  await ask.getByRole("button", { name: "Cancel" }).click();
  await expect(ask).toBeHidden();
  expect(await workspacePaths()).toEqual(before);
});

// ---- P2: short landscape screens -------------------------------------------------------------

test("P2 changes: at 740x360 landscape the file list keeps a usable height and the commit box is reachable", async ({ page }, info) => {
  await page.setViewportSize({ width: 740, height: 360 });
  const r = await repoByName("alpha");
  await open(page, r.id, "changes");
  await expect(page.locator(".clist")).toBeVisible();
  await settle(page);

  const list = (await page.locator(".clist").boundingBox())!;
  expect(list.height, "file list height").toBeGreaterThanOrEqual(180);
  await expect(page.locator(".frow").first()).toBeVisible();
  await expectNoHorizontalOverflow(page);
  await shot(page, info, "p2-changes-740x360");

  // the commit box is still reachable: scroll it into view and use it
  const msg = page.getByPlaceholder("Commit message");
  await msg.scrollIntoViewIfNeeded();
  await expect(msg).toBeVisible();
  const mb = (await msg.boundingBox())!;
  expect(mb.y).toBeGreaterThanOrEqual(0);
  expect(mb.y + mb.height).toBeLessThanOrEqual(360);
  await msg.fill("wip");
  await expect(msg).toHaveValue("wip");
  await expect(page.getByRole("button", { name: /^Commit/ })).toBeVisible();
  await shot(page, info, "p2-changes-740x360-commitbox");
});

test("P2 changes: 640x360 and tall screens are not worse", async ({ page }) => {
  const r = await repoByName("alpha");
  await page.setViewportSize({ width: 640, height: 360 });
  await open(page, r.id, "changes");
  await expect(page.locator(".clist")).toBeVisible();
  await settle(page);
  expect((await page.locator(".clist").boundingBox())!.height).toBeGreaterThanOrEqual(180);
  await expectNoHorizontalOverflow(page);

  // a tall screen keeps the old layout: the commit box sits under the list, no inner scroll
  await page.setViewportSize({ width: 1024, height: 768 });
  await settle(page);
  const changes = await page.locator(".changes").evaluate((el) => ({ sh: el.scrollHeight, ch: el.clientHeight, ov: getComputedStyle(el).overflowY }));
  expect(changes.ov).not.toBe("auto");
  expect(changes.sh).toBeLessThanOrEqual(changes.ch + 1);
});
