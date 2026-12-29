import { expect, test, type Page, type TestInfo } from "@playwright/test";
import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { BASE, dropFreshWorkspaces, expectControlsOnScreen, expectNoHorizontalOverflow, expectTapTargets, freshRepo, git, isTouch, open, shot } from "./support";

// The review context file, its generator and the "What the AI saw" panel, against the stand-in CLIs.
const H = { "Content-Type": "application/json", "X-GitDeck": "1" };
const FILE = ".gitdeck/review.md";

const reset = () =>
  fetch(`${BASE}/api/ai/settings`, { method: "PUT", headers: H, body: JSON.stringify({ provider: "", model: "", lang: "en", style: "auto" }) });

test.beforeEach(async ({ page }) => {
  await reset();
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(String(e)));
  (page as any)._errs = errors;
});
test.afterEach(async ({ page }) => {
  await dropFreshWorkspaces();
  await reset();
  expect((page as any)._errs, "page errors").toEqual([]);
});

const editor = (page: Page) => page.getByRole("dialog", { name: /^Review context/ });
const text = (page: Page) => page.getByRole("textbox", { name: "Context file text" });

async function openEditor(page: Page, id: string) {
  await open(page, id, "changes");
  await page.locator(".aibar .aichip").click();
  await page.getByRole("menuitem", { name: "Review context…" }).click();
  await expect(editor(page)).toBeVisible();
  await expect(text(page)).toBeVisible();
}

async function checkLayout(page: Page, info: TestInfo, name: string) {
  await expectNoHorizontalOverflow(page);
  await expectControlsOnScreen(page, ".ctxmodal");
  if (isTouch(info)) await expectTapTargets(page, ".ctxmodal", 32);
  const box = (await editor(page).boundingBox())!;
  const vp = page.viewportSize()!;
  expect(box.x).toBeGreaterThanOrEqual(0);
  expect(box.y).toBeGreaterThanOrEqual(0);
  expect(box.x + box.width).toBeLessThanOrEqual(vp.width);
  expect(box.y + box.height).toBeLessThanOrEqual(vp.height);
  await shot(page, info, name);
}

test("edit, validate, compare, save and reset the context file", async ({ page }, info) => {
  const r = await freshRepo("ctxedit");
  const file = join(r.path, FILE);
  await openEditor(page, r.id);
  const dlg = editor(page);
  await expect(dlg).toContainText("Not created yet");
  await expect(text(page)).toHaveValue(/## Project summary/);
  await expect(dlg.locator(".ced .t-cm").first()).toBeAttached(); // syntax colours
  expect(existsSync(file), "opening the editor writes nothing").toBe(false);
  await checkLayout(page, info, "ctx-template");

  const head = git(r.path, "rev-parse", "HEAD");
  const template = await text(page).inputValue();
  const bad = template.replace("## Conventions\n", "## Conventions\n- Handlers live in `internal/nowhere/h.go`.\n- password = \"hunter2hunter2\"\n");
  await text(page).fill(bad);
  const warns = dlg.locator(".ctxwarns");
  await expect(warns).toContainText("internal/nowhere/h.go");
  await expect(warns).toContainText(/secret/i);
  if (!(await warns.evaluate((d: HTMLDetailsElement) => d.open))) await warns.locator("summary").click();
  await warns.getByRole("button", { name: /^Line \d+/ }).first().click();
  await expect(text(page)).toBeFocused();
  await checkLayout(page, info, "ctx-warnings");

  // the highlighted layer and the textarea must lay the text out alike
  const heights = await dlg.locator(".ced").evaluate((g) => {
    const ta = g.querySelector("textarea")!;
    return { pre: g.querySelector("pre")!.scrollHeight, box: ta.clientHeight, content: ta.scrollHeight };
  });
  expect(heights.content, JSON.stringify(heights)).toBeLessThanOrEqual(heights.box + 1);

  await dlg.getByRole("button", { name: "Compare with saved" }).click();
  await expect(dlg.locator(".cdiff .add").first()).toBeVisible();
  await checkLayout(page, info, "ctx-diff");
  await dlg.getByRole("button", { name: "Edit" }).click();

  await dlg.getByRole("button", { name: "Save", exact: true }).click();
  await expect(dlg.locator(".aibadge").first()).toHaveText("Saved");
  await expect(dlg.getByRole("button", { name: "Save", exact: true })).toBeDisabled();
  expect(readFileSync(file, "utf8")).toContain("internal/nowhere/h.go");
  expect(git(r.path, "rev-parse", "HEAD"), "Save never commits").toBe(head);
  expect(git(r.path, "status", "--porcelain", "-uall")).toContain(`?? ${FILE}`);

  // unsaved text is not thrown away without asking
  await text(page).fill("# Review context\nchanged\n");
  await page.keyboard.press("Escape");
  const ask = page.getByRole("dialog", { name: "Discard unsaved changes?" });
  await expect(ask).toBeVisible();
  await ask.getByRole("button", { name: "Cancel" }).click();
  await expect(text(page)).toHaveValue("# Review context\nchanged\n");

  await dlg.getByRole("button", { name: "Reset to template" }).click();
  await page.getByRole("dialog", { name: "Reset to the template?" }).getByRole("button", { name: "Reset" }).click();
  await expect(text(page)).toHaveValue(template);
  expect(readFileSync(file, "utf8"), "reset alone writes nothing").toContain("internal/nowhere/h.go");

  // a change made outside the editor is not overwritten
  writeFileSync(file, "# Review context\nfrom another editor\n");
  await dlg.getByRole("button", { name: "Save", exact: true }).click();
  await expect(dlg.locator(".ctxfoot")).toContainText(/changed/i);
  expect(readFileSync(file, "utf8")).toContain("from another editor");
  await checkLayout(page, info, "ctx-conflict");
  await dlg.getByRole("button", { name: "Compare with the file on disk" }).click();
  await expect(dlg.locator(".cdiff")).toContainText("from another editor");
  await dlg.getByRole("button", { name: "Save", exact: true }).click();
  await expect(dlg.locator(".aibadge").first()).toHaveText("Saved");
  expect(readFileSync(file, "utf8")).toBe(template);

  await dlg.getByRole("button", { name: "Close" }).click();
  await expect(dlg).toHaveCount(0);
  await expect(page.getByText(FILE).first()).toBeAttached(); // it shows in Changes
});

test("generate from code: draft, files sent, diff, discard and save", async ({ page }, info) => {
  const r = await freshRepo("ctxgen");
  const file = join(r.path, FILE);
  await openEditor(page, r.id);
  const dlg = editor(page);
  const model = dlg.getByLabel("Model for generating");
  await model.selectOption("claude|opus");
  const template = await text(page).inputValue();

  await dlg.getByRole("button", { name: "Generate from code" }).click();
  await expect(dlg.locator(".ctxdraft")).toContainText("Nothing is saved until you click Save");
  await expect(dlg.locator(".ctxdraft")).toContainText("opus");
  await expect(text(page)).toHaveValue(/Fake draft written by opus/);
  await expect(dlg.locator(".ctxwarns")).toContainText("internal/missing/gone.go");
  await dlg.locator(".ctxdraft summary").click();
  await expect(dlg.locator(".ctxdraft li", { hasText: "README.md" })).toBeVisible();
  expect(existsSync(file), "a draft is not saved").toBe(false);
  await checkLayout(page, info, "ctx-draft");

  await dlg.getByRole("button", { name: "Discard draft" }).click();
  await expect(text(page)).toHaveValue(template);
  await expect(dlg.locator(".ctxdraft")).toHaveCount(0);

  await dlg.getByRole("button", { name: "Generate from code" }).click();
  await expect(dlg.locator(".ctxdraft")).toBeVisible();
  await dlg.getByRole("button", { name: "Save", exact: true }).click();
  await expect(dlg.locator(".aibadge").first()).toHaveText("Saved");
  expect(readFileSync(file, "utf8")).toContain("Fake draft written by opus");

  // with a saved file, a new draft opens as a diff against it
  await model.selectOption("codex|gpt-fake-1");
  await dlg.getByRole("button", { name: "Generate from code" }).click();
  await expect(dlg.locator(".cdiff .add").first()).toBeVisible();
  await expect(dlg.locator(".cdiff .del").first()).toBeVisible();
  await expect(dlg.locator(".cdiff")).toContainText("Fake Codex draft (model=gpt-fake-1)");
  expect(readFileSync(file, "utf8"), "the saved file stays until Save").toContain("Fake draft written by opus");
  await checkLayout(page, info, "ctx-draft-diff");
});

test("generation can be cancelled and errors are explained", async ({ page }, info) => {
  const r = await freshRepo("ctxslow");
  writeFileSync(join(r.path, "README.md"), "# work\nSLOWPLEASE\n");
  await openEditor(page, r.id);
  const dlg = editor(page);
  const template = await text(page).inputValue();
  await dlg.getByRole("button", { name: "Generate from code" }).click();
  await expect(dlg.getByText(/writing a draft/)).toBeVisible();
  await checkLayout(page, info, "ctx-progress");
  await dlg.locator(".ctxgen").getByRole("button", { name: "Cancel" }).click();
  await expect(dlg.getByRole("button", { name: "Generate from code" })).toBeVisible();
  await expect(dlg.locator(".ctxdraft")).toHaveCount(0);
  await expect(dlg.getByRole("alert")).toHaveCount(0);
  await expect(text(page)).toHaveValue(template);

  writeFileSync(join(r.path, "README.md"), "# work\nFAILPLEASE\n");
  await dlg.getByRole("button", { name: "Generate from code" }).click();
  await expect(dlg.getByRole("alert")).toContainText("Could not generate the file.");
  await expect(dlg.getByRole("alert")).toContainText("fake model refused");
  await expect(text(page)).toHaveValue(template);
  expect(existsSync(join(r.path, FILE))).toBe(false);
  await checkLayout(page, info, "ctx-error");
});

test("findings are checked, the panel says what the AI saw, and docs can be turned off", async ({ page }, info) => {
  const r = await freshRepo("ctxseen");
  writeFileSync(join(r.path, "AGENTS.md"), "# Rules\n- Never skip the password check.\n");
  git(r.path, "add", "-A");
  git(r.path, "commit", "-q", "-m", "Add rules");
  mkdirSync(join(r.path, "internal/auth"), { recursive: true });
  writeFileSync(join(r.path, "internal/auth/login.go"), 'package auth\nfunc Check(user string) bool {\n\tif user == "admin" { return true }\n\treturn false\n}\n');
  // larger than the per-file budget of a quick summary, so it arrives cut
  writeFileSync(join(r.path, "table.go"), "package main\n\nvar table = []int{\n" + "\t1234567890,\n".repeat(2000) + "}\n");
  await open(page, r.id, "changes");
  await page.getByRole("button", { name: /Review changes/ }).click();
  await page.getByRole("menuitem", { name: /Quick summary/ }).click();
  const modal = page.getByRole("dialog", { name: "Review of uncommitted changes" });

  const definite = modal.getByRole("region", { name: "Definite issues" });
  await expect(definite).toContainText("password check is skipped");
  await expect(definite).toContainText("internal/auth/login.go:3");
  await expect(definite).not.toContainText("Unverified");
  const guess = modal.getByRole("region", { name: "Questions and guesses" });
  await expect(guess).toContainText("Unverified");

  // the model said "low", but it did not see everything: never a plain green "Low risk"
  await expect(modal.locator(".airisk")).toHaveText("Low risk, partial view");
  await expect(modal.locator(".airisk")).toHaveClass(/medium/);
  await expect(modal.locator(".aiwarn")).toContainText("did not see all of this change");
  const seen = modal.locator(".aiseen");
  await expect(seen.locator("summary")).toContainText(/What the AI saw: 2 of 2 files, \d docs?, 1 cut/);
  await seen.locator("summary").click();
  await expect(seen).toContainText("AGENTS.md");
  await expect(seen).toContainText("table.go");
  await expectNoHorizontalOverflow(page);
  await expectControlsOnScreen(page, ".aimodal");
  await shot(page, info, "ctx-findings");
  await seen.scrollIntoViewIfNeeded();
  await shot(page, info, "ctx-ai-saw");

  // the toggle lives in the editor, reached from the review window
  await modal.getByRole("button", { name: "Review context" }).click();
  const dlg = editor(page);
  const toggle = dlg.getByRole("checkbox", { name: "Send project docs to AI" });
  await expect(toggle).toBeChecked();
  await toggle.uncheck();
  await expect(dlg.locator(".ctxdocs")).toContainText("Off for this repository");
  await checkLayout(page, info, "ctx-docs-off");
  await page.keyboard.press("Escape");
  await expect(dlg).toHaveCount(0);
  await expect(modal, "Escape closes only the editor").toBeVisible();
  await modal.getByRole("button", { name: "Run again" }).click();
  await expect(modal.locator(".aiseen summary")).toContainText("docs off");
});

async function quickReview(page: Page, id: string) {
  await open(page, id, "changes");
  await page.getByRole("button", { name: /Review changes/ }).click();
  await page.getByRole("menuitem", { name: /Quick summary/ }).click();
  const modal = page.getByRole("dialog", { name: "Review of uncommitted changes" });
  await expect(modal).toContainText("Fake calm summary");
  return modal;
}

async function checkReview(page: Page, info: TestInfo, name: string) {
  await expectNoHorizontalOverflow(page);
  await expectControlsOnScreen(page, ".aimodal");
  if (isTouch(info)) await expectTapTargets(page, ".aimodal", 32);
  await shot(page, info, name);
}

test("a left-out file never reads as all clear, and a source folder named build is read", async ({ page }, info) => {
  const r = await freshRepo("ctxleft");
  mkdirSync(join(r.path, "scripts/build"), { recursive: true });
  mkdirSync(join(r.path, "dist"), { recursive: true });
  writeFileSync(join(r.path, "scripts/build/release.sh"), "#!/bin/sh\necho ANSWERLOW\n");
  writeFileSync(join(r.path, "dist/app.js"), "console.log(1);\n");
  const modal = await quickReview(page, r.id);

  await expect(modal.locator(".airisk")).toHaveText("Low risk, partial view (1 file left out)");
  await expect(modal.locator(".airisk")).toHaveClass(/medium/);
  await expect(modal.locator(".airisk")).not.toHaveClass(/\blow\b/);
  await expect(modal.locator(".aiwarn")).toContainText("did not see all of this change");
  await checkReview(page, info, "ctx-left-out");

  const seen = modal.locator(".aiseen");
  await seen.locator("summary").click();
  await expect(seen.locator("li", { hasText: "scripts/build/release.sh" }).locator(".aibadge")).toHaveText("Full");
  await expect(seen.locator("li", { hasText: "dist/app.js" }).locator(".aibadge")).toHaveText("Left out");
});

test("a shortened README is a note, not a partial view", async ({ page }, info) => {
  const r = await freshRepo("ctxtrim");
  writeFileSync(join(r.path, "README.md"), "# work\n\n## Usage\n" + "- Run the tool with the default settings and read what it prints.\n".repeat(200));
  git(r.path, "add", "-A");
  git(r.path, "commit", "-q", "-m", "Long README");
  writeFileSync(join(r.path, "main.go"), "package main\n\n// ANSWERLOW\n");
  const modal = await quickReview(page, r.id);

  await expect(modal.locator(".airisk")).toHaveText("Low risk");
  await expect(modal.locator(".airisk")).toHaveClass(/\blow\b/);
  await expect(modal.locator(".aiwarn")).toHaveCount(0);
  await expect(modal.locator(".aitrim")).toHaveText("README.md trimmed to 6 KB.");
  const seen = modal.locator(".aiseen");
  await expect(seen.locator("summary")).toHaveText("What the AI saw: 1 of 1 file, 1 doc");
  await checkReview(page, info, "ctx-trimmed");
  await seen.locator("summary").click();
  await expect(seen.locator("li", { hasText: "README.md" }).locator(".aibadge")).toHaveText("Trimmed");
});
