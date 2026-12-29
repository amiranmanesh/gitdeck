import { expect, test, type Page, type TestInfo } from "@playwright/test";
import { mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { BASE, dropFreshWorkspaces, expectNoHorizontalOverflow, freshRepo, git, open, repoByName, settle, shot } from "./support";

// Three features:
//  1. the divider between the graph and Details can be dragged (and moved with the keyboard)
//  2. Details can always be closed, also when nothing is selected, and brought back
//  3. a Files tab: browse the repository tree, open a file with syntax colors

test.afterEach(async () => {
  await dropFreshWorkspaces();
});

const vw = (info: TestInfo) => info.project.use.viewport?.width ?? 1280;
const wide = (info: TestInfo) => vw(info) >= 1280;
const phone = (info: TestInfo) => vw(info) < 700;

async function selectCommit(page: Page, subject: string | RegExp = "Merge branch 'feature/billing'") {
  await page.locator(".grow", { hasText: subject }).first().click();
  await expect(page.locator("aside.detail .cdetail")).toBeVisible();
  await settle(page);
}

const width = async (page: Page, sel: string) => Math.round((await page.locator(sel).boundingBox())!.width);

// ---- 1. splitter -----------------------------------------------------------------------------

test("the divider next to Details drags, moves with the keyboard, persists and resets", async ({ page }, info) => {
  test.skip(phone(info), "phones show Details as a full-screen sheet, there is no divider");
  const r = await repoByName("alpha");
  await open(page, r.id, "graph");
  await selectCommit(page);
  const sep = page.getByRole("separator", { name: "Resize details" });
  await expect(sep).toBeVisible();
  const start = await width(page, "aside.detail");
  const box = (await sep.boundingBox())!;
  const y = box.y + box.height / 2;
  const x = box.x + box.width / 2;

  // dragging left makes Details wider
  await page.mouse.move(x, y);
  await page.mouse.down();
  await page.mouse.move(x - 60, y, { steps: 6 });
  await page.mouse.up();
  const wider = await width(page, "aside.detail");
  expect(wider, "wider after drag left").toBeGreaterThan(start + 30);

  // the new size survives a reload
  await page.reload();
  await selectCommit(page);
  expect(Math.abs((await width(page, "aside.detail")) - wider)).toBeLessThanOrEqual(2);

  // dragging right makes it narrower, but never below the minimum
  const b2 = (await sep.boundingBox())!;
  await page.mouse.move(b2.x + b2.width / 2, y);
  await page.mouse.down();
  await page.mouse.move(b2.x + 900, y, { steps: 10 });
  await page.mouse.up();
  const narrow = await width(page, "aside.detail");
  expect(narrow, "min width").toBeGreaterThanOrEqual(299);
  expect(narrow, "narrower after drag right").toBeLessThan(wider);

  // keyboard: arrows resize, Home/End jump, Enter resets
  await sep.focus();
  await page.keyboard.press("ArrowLeft");
  await page.keyboard.press("Shift+ArrowLeft");
  expect(await width(page, "aside.detail")).toBeGreaterThan(narrow + 40);
  await page.keyboard.press("End");
  const maxW = await width(page, "aside.detail");
  // the graph keeps a usable width next to the widest Details
  const main = await page.locator("main.main").boundingBox();
  if (wide(info)) expect(main!.width, "graph keeps room").toBeGreaterThanOrEqual(550);
  expect(maxW).toBeLessThanOrEqual(vw(info) - 40);
  await expectNoHorizontalOverflow(page);
  await shot(page, info, "split-widest");

  await sep.focus();
  await page.keyboard.press("Enter");
  expect(Math.abs((await width(page, "aside.detail")) - start)).toBeLessThanOrEqual(2);

  // double click resets too
  await sep.focus();
  await page.keyboard.press("Home");
  expect(await width(page, "aside.detail")).toBeLessThan(start);
  await sep.dblclick();
  expect(Math.abs((await width(page, "aside.detail")) - start)).toBeLessThanOrEqual(2);
  await expectNoHorizontalOverflow(page);
});

// ---- 2. close and reopen Details -------------------------------------------------------------

test("Details can be closed when empty and when a commit is selected, and reopened", async ({ page }, info) => {
  const r = await repoByName("alpha");
  await open(page, r.id, "graph");
  const toggle = page.getByRole("button", { name: "Details", exact: true });
  const aside = page.locator("aside.detail");

  if (wide(info)) {
    // nothing selected: the column shows its hint and has a close button
    await expect(aside).toBeVisible();
    const mainBefore = await width(page, "main.main");
    await expect(toggle).toHaveAttribute("aria-pressed", "true");
    await page.getByRole("button", { name: "Close details" }).click();
    await expect(aside).toHaveCount(0);
    await expect(toggle).toHaveAttribute("aria-pressed", "false");
    expect(await width(page, "main.main"), "graph grows into the free space").toBeGreaterThan(mainBefore + 200);
    await expectNoHorizontalOverflow(page);
    await shot(page, info, "details-closed");

    // selecting a commit does not force the pane back open
    await page.locator(".grow", { hasText: "Merge branch 'feature/billing'" }).first().click();
    await expect(aside).toHaveCount(0);

    // the toggle brings it back, with the commit still selected
    await toggle.click();
    await expect(aside).toBeVisible();
    await expect(aside.locator(".cdetail")).toBeVisible();
    // the choice is remembered
    await page.getByRole("button", { name: "Close details" }).click();
    await page.reload();
    await expect(page.getByRole("tab", { name: "Graph" })).toBeVisible();
    await expect(aside).toHaveCount(0);
    await toggle.click();
    await expect(aside).toBeVisible();
  } else if (phone(info)) {
    // phones: a full-screen sheet opens when a commit is selected, its close button brings the graph back
    await expect(toggle).toHaveCount(0);
    await expect(page.locator("aside.detail.open")).toHaveCount(0);
    await selectCommit(page);
    await expectNoHorizontalOverflow(page);
    await shot(page, info, "details-phone-sheet");
    await page.getByRole("button", { name: "Close details" }).click();
    await expect(page.locator("aside.detail.open")).toHaveCount(0);
    await expect(page.locator(".grow").first()).toBeVisible();
  } else {
    // overlay sizes: closed until a commit is selected, the toggle opens it with the empty hint
    await expect(page.locator("aside.detail.open")).toHaveCount(0);
    await toggle.click();
    await expect(page.locator("aside.detail.open")).toBeVisible();
    await settle(page);
    await expectNoHorizontalOverflow(page);
    await shot(page, info, "details-empty-open");
    await page.getByRole("button", { name: "Close details" }).click();
    await expect(page.locator("aside.detail.open")).toHaveCount(0);

    await selectCommit(page);
    await page.getByRole("button", { name: "Close details" }).click();
    await expect(page.locator("aside.detail.open")).toHaveCount(0);
    await toggle.click();
    await expect(page.locator("aside.detail.open .cdetail")).toBeVisible();
  }
  await expectNoHorizontalOverflow(page);
});

test("the Details button only shows on the Graph and Changes tabs", async ({ page }, info) => {
  const r = await repoByName("alpha");
  await open(page, r.id, "graph");
  const toggle = page.getByRole("button", { name: "Details", exact: true });
  if (vw(info) >= 700) {
    await expect(toggle).toBeVisible();
    await page.getByRole("tab", { name: /Changes/ }).click();
    await expect(toggle).toBeVisible();
  }
  await page.getByRole("tab", { name: "Files" }).click();
  await expect(toggle).toHaveCount(0);
  await expect(page.locator("aside.detail")).toHaveCount(0);
  await page.getByRole("tab", { name: "Branches" }).click();
  await expect(toggle).toHaveCount(0);
});

// ---- 3. Files tab ----------------------------------------------------------------------------

// 1x1 transparent PNG
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==", "base64");

async function filesRepo(tag: string) {
  const r = await freshRepo(tag);
  const d = r.path;
  mkdirSync(join(d, "pkg", "calc"), { recursive: true });
  mkdirSync(join(d, "assets"), { recursive: true });
  writeFileSync(join(d, "pkg", "calc", "calc.go"), 'package calc\n\n// Add returns the sum.\nfunc Add(a, b int) int {\n\treturn a + b // total\n}\n\nconst Name = "calc"\n');
  writeFileSync(join(d, "pkg", "util.ts"), "export const answer: number = 42;\n// a comment\nexport function hi(name: string) { return `hi ${name}`; }\n");
  writeFileSync(join(d, "assets", "dot.png"), PNG);
  writeFileSync(join(d, "assets", "blob.bin"), Buffer.from([0, 1, 2, 3, 0, 255, 254, 0]));
  writeFileSync(join(d, "empty.txt"), "");
  git(d, "add", "-A");
  git(d, "commit", "-q", "-m", "Add package, assets");
  const old = git(d, "rev-parse", "HEAD").trim();
  // a later commit that removes the Go package, so an older revision shows something HEAD does not
  git(d, "rm", "-q", "-r", "pkg/calc");
  git(d, "commit", "-q", "-m", "Remove calc package");
  return { ...r, old };
}

const treeItem = (page: Page, name: string) => page.getByRole("treeitem", { name: new RegExp("^\\s*" + name.replace(".", "\\.")) }).first();

test("Files tab: browse folders, open a file, see line numbers and syntax colors", async ({ page }, info) => {
  const r = await filesRepo("files-browse");
  await open(page, r.id, "graph");
  await page.getByRole("tab", { name: "Files" }).click();
  await expect(page).toHaveURL(/\/files$/);
  const tree = page.getByRole("tree", { name: "Files" });
  await expect(tree).toBeVisible();
  // folders first, then files
  await expect(treeItem(page, "assets")).toBeVisible();
  await expect(treeItem(page, "README.md")).toBeVisible();
  const names = await tree.getByRole("treeitem").locator(".tname").allTextContents();
  expect(names.slice(0, 2)).toEqual(["assets", "pkg"]);
  await expect(page.locator(".fview")).toContainText("Use the arrow keys");
  await expectNoHorizontalOverflow(page);
  await shot(page, info, "files-empty");

  // open folders lazily
  await treeItem(page, "pkg").click();
  await expect(treeItem(page, "util.ts")).toBeVisible();
  await expect(treeItem(page, "calc")).toHaveCount(0); // removed in HEAD

  await treeItem(page, "util.ts").click();
  const body = page.locator(".fview .fvbody");
  await expect(body.locator(".fcode .dl").first()).toBeVisible();
  await expect(body.locator(".ln").first()).toHaveText("1");
  await expect(page.locator(".fview .langchip")).toHaveText(/TypeScript/i);
  await expect(body.locator("[class^='t-']").first()).toBeVisible();
  await expect(body.locator(".t-kw, .t-key, .t-keyword").first()).toBeVisible();
  await expect(body).toContainText("export const answer");
  await expectNoHorizontalOverflow(page);
  await shot(page, info, "files-ts");

  // syntax colors can be turned off and on again
  await page.locator(".fview .langchip").click();
  await expect(body.locator("[class^='t-']")).toHaveCount(0);
  await page.locator(".fview .langchip").click();
  await expect(body.locator("[class^='t-']").first()).toBeVisible();

  // other kinds of files
  await page.getByRole("tab", { name: "Files" }).focus();
  if (phone(info)) await page.getByRole("button", { name: "Back to the file list" }).click();
  await treeItem(page, "empty.txt").click();
  await expect(body).toContainText("This file is empty");
  if (phone(info)) await page.getByRole("button", { name: "Back to the file list" }).click();
  await treeItem(page, "assets").click();
  await treeItem(page, "blob.bin").click();
  await expect(body).toContainText("Binary file");
  if (phone(info)) await page.getByRole("button", { name: "Back to the file list" }).click();
  await treeItem(page, "dot.png").click();
  await expect(body.locator(".fvimg img")).toBeVisible();
  const ok = await body.locator(".fvimg img").evaluate((i: HTMLImageElement) => i.complete && i.naturalWidth > 0);
  expect(ok, "image decoded").toBe(true);
  await expectNoHorizontalOverflow(page);
  await shot(page, info, "files-image");
});

test("Files tab: the filter finds a file anywhere and reveals it in the tree", async ({ page }, info) => {
  const r = await filesRepo("files-filter");
  await open(page, r.id, "files" as any);
  const input = page.getByRole("searchbox", { name: "Find a file by name" });
  await input.fill("util");
  const hit = page.getByRole("group", { name: "Matching files" }).getByRole("button", { name: /util\.ts/ });
  await expect(hit).toBeVisible();
  await shot(page, info, "files-filter");
  await hit.click();
  await expect(page.locator(".fview .fvbody")).toContainText("export const answer");
  // the filter is cleared and the tree shows the file selected, inside its opened folder
  if (phone(info)) await page.getByRole("button", { name: "Back to the file list" }).click();
  // clearing the filter shows the tree with the file selected, inside its opened folder
  await input.fill("");
  await expect(page.getByRole("treeitem", { name: /util\.ts/ })).toBeVisible();
  if (!phone(info)) await expect(page.getByRole("treeitem", { name: /util\.ts/ })).toHaveAttribute("aria-selected", "true");
  await input.fill("zzz-nothing");
  await expect(page.getByText(/No file name contains/)).toBeVisible();
  await expectNoHorizontalOverflow(page);
});

test("Files tab: arrow keys walk the tree, Enter/Right open folders", async ({ page }, info) => {
  test.skip(phone(info), "keyboard navigation is checked on the larger layouts");
  const r = await filesRepo("files-keys");
  await open(page, r.id, "files" as any);
  const first = treeItem(page, "assets");
  await first.focus();
  await page.keyboard.press("ArrowRight"); // open folder
  await expect(treeItem(page, "blob.bin")).toBeVisible();
  await page.keyboard.press("ArrowDown");
  await expect(treeItem(page, "blob.bin")).toBeFocused();
  await page.keyboard.press("ArrowLeft"); // back to the parent
  await expect(treeItem(page, "assets")).toBeFocused();
  await page.keyboard.press("ArrowLeft"); // collapse
  await expect(treeItem(page, "blob.bin")).toHaveCount(0);
});

test("Files tab: an older commit shows the files it had (Browse files and the revision picker)", async ({ page }, info) => {
  const r = await filesRepo("files-rev");
  await open(page, r.id, "graph");
  await selectCommit(page, "Add package, assets");
  await page.getByRole("button", { name: "Browse files" }).click();
  await expect(page).toHaveURL(/\/files$/);
  await expect(page.getByRole("button", { name: /^Browsing/ })).toContainText(r.old.slice(0, 7));
  await treeItem(page, "pkg").click();
  await expect(treeItem(page, "calc")).toBeVisible();
  await treeItem(page, "calc").click();
  await treeItem(page, "calc.go").click();
  const body = page.locator(".fview .fvbody");
  await expect(page.locator(".fview .langchip")).toHaveText(/Go/);
  await expect(body.locator("[class^='t-']").first()).toBeVisible();
  await expect(body).toContainText("func Add(a, b int) int");
  await expectNoHorizontalOverflow(page);
  await shot(page, info, "files-old-rev");

  // back to HEAD: the package is gone again
  await page.getByRole("button", { name: /Back to HEAD/ }).click();
  await expect(page.getByRole("button", { name: /^Browsing HEAD/ })).toBeVisible();
  if (phone(info)) await page.getByRole("button", { name: "Back to the file list" }).click();
  // open folders stay open when the revision changes
  await expect(treeItem(page, "util.ts")).toBeVisible();
  await expect(treeItem(page, "calc")).toHaveCount(0);
});

test("Files tab: the list/viewer divider moves, and phones show one pane at a time", async ({ page }, info) => {
  const r = await filesRepo("files-split");
  await open(page, r.id, "files" as any);
  await treeItem(page, "README.md").click();
  await expect(page.locator(".fview .fvbody")).toContainText("# work");
  if (phone(info)) {
    await expect(page.locator(".ftree")).toBeHidden();
    await shot(page, info, "files-phone-viewer");
    await page.getByRole("button", { name: "Back to the file list" }).click();
    await expect(page.locator(".ftree")).toBeVisible();
    await expect(page.locator(".fview-in")).toBeHidden();
    await shot(page, info, "files-phone-list");
  } else {
    const sep = page.getByRole("separator", { name: /Resize/ }).last();
    await expect(sep).toBeVisible();
    const before = await width(page, ".ftree");
    const b = (await sep.boundingBox())!;
    await page.mouse.move(b.x + b.width / 2, b.y + b.height / 2);
    await page.mouse.down();
    await page.mouse.move(b.x + 80, b.y + b.height / 2, { steps: 6 });
    await page.mouse.up();
    expect(await width(page, ".ftree")).toBeGreaterThan(before + 40);
    await sep.dblclick();
    expect(Math.abs((await width(page, ".ftree")) - before)).toBeLessThanOrEqual(2);
    await shot(page, info, "files-split");
  }
  await expectNoHorizontalOverflow(page);
});

test("Files tab on the shared alpha repo, and the four tabs fit in the top bar", async ({ page }, info) => {
  const r = await repoByName("alpha");
  await open(page, r.id, "graph");
  for (const n of ["Graph", "Changes", "Branches", "Files"]) {
    const t = page.getByRole("tab", { name: new RegExp(n) });
    await expect(t).toBeVisible();
    const b = (await t.boundingBox())!;
    expect(b.x, `${n} left edge`).toBeGreaterThanOrEqual(0);
    expect(b.x + b.width, `${n} right edge`).toBeLessThanOrEqual(vw(info));
  }
  // with Details open and as wide as allowed, every tab is still fully inside the top bar
  if (vw(info) >= 1280) {
    await selectCommit(page);
    const sep = page.getByRole("separator", { name: "Resize details" });
    await sep.focus();
    await page.keyboard.press("End");
    await settle(page);
    const bar = (await page.locator("main.main").boundingBox())!;
    for (const n of ["Graph", "Changes", "Branches", "Files"]) {
      const b = (await page.getByRole("tab", { name: new RegExp(n) }).boundingBox())!;
      expect(b.x + b.width, `${n} inside the main column`).toBeLessThanOrEqual(bar.x + bar.width + 1);
      const hit = await page.evaluate(([x, y]) => document.elementFromPoint(x, y)?.closest("[role=tab]")?.textContent ?? "", [b.x + b.width - 6, b.y + b.height / 2]);
      expect(hit, `${n} is not covered`).toContain(n);
    }
    await page.getByRole("button", { name: "Close details" }).click();
  }
  await shot(page, info, "tabs-four");
  await page.getByRole("tab", { name: "Files" }).click();
  await expect(treeItem(page, "billing.go")).toBeVisible();
  await treeItem(page, "billing.go").click();
  await expect(page.locator(".fview .langchip")).toHaveText(/Go/);
  await expectNoHorizontalOverflow(page);
});

// ---- API ------------------------------------------------------------------------------------

test("tree, files and file endpoints return data and reject bad refs and paths", async () => {
  const r = await repoByName("alpha");
  const get = (p: string) => fetch(`${BASE}/api/repos/${r.id}/${p}`);

  const tree = await (await get("tree")).json();
  expect(tree.entries.map((e: any) => e.name)).toContain("billing.go");
  const entry = tree.entries.find((e: any) => e.name === "billing.go");
  expect(entry.type).toBe("file");
  expect(entry.size).toBeGreaterThan(0);

  const list = await (await get("files")).json();
  expect(list.files).toContain("parser.go");

  const file = await (await get("file?path=parser.go")).json();
  expect(file.binary).toBeFalsy();
  expect(file.content).toContain("package alpha");

  expect((await get("file?path=nope.go")).status).toBe(404);
  expect((await get("tree?path=nope")).status).toBe(404);
  expect((await get("tree?rev=--upload-pack=x")).status).toBe(400);
  expect((await get("file?path=../../etc/passwd")).status).toBe(400);
  expect((await get("file?path=/etc/passwd")).status).toBe(400);
  expect((await get("file?path=..%2Fsecret")).status).toBe(400);
  expect((await get("file")).status).toBe(400);
});
