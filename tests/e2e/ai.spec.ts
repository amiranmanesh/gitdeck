import { expect, test, type Page } from "@playwright/test";
import { writeFileSync } from "node:fs";
import { join } from "node:path";
import { BASE, dropFreshWorkspaces, expectControlsOnScreen, expectNoHorizontalOverflow, freshRepo, isNarrow, open, shot } from "./support";

// AI features run against stand-in CLIs (tests/fixtures/fake-*.sh): no network, no login, canned answers.
const H = { "Content-Type": "application/json", "X-GitDeck": "1" };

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

async function dirtyRepo(tag: string) {
  const r = await freshRepo(tag);
  writeFileSync(join(r.path, "a.txt"), "hello\n");
  writeFileSync(join(r.path, "numbers.txt"), "changed\n");
  return r;
}

const chip = (page: Page) => page.locator(".aibar .aichip");

test("write a commit message with the AI", async ({ page }, info) => {
  const r = await dirtyRepo("aimsg");
  await open(page, r.id, "changes");
  await expect(chip(page)).toContainText(/Auto/);
  const box = page.getByRole("textbox", { name: "Commit message" });
  await page.getByRole("button", { name: "Write message" }).click();
  await expect(box).toHaveValue(/feat: add files for the fake model default/);
  await expect(page.getByText("Message written by Claude Code").first()).toBeVisible();
  await shot(page, info, "ai-message");
  await expectNoHorizontalOverflow(page);
  await expectControlsOnScreen(page);
  // a second press asks before it replaces text that is already there
  await page.getByRole("button", { name: "Write message" }).click();
  await expect(page.getByRole("dialog", { name: "Replace the message you wrote?" })).toBeVisible();
  await page.getByRole("button", { name: "Replace" }).click();
  await expect(page.getByText("Message written by Claude Code").first()).toBeVisible();
});

test("review uncommitted changes: quick summary then full report", async ({ page }, info) => {
  const r = await dirtyRepo("aireview");
  await open(page, r.id, "changes");
  await page.getByRole("button", { name: /Review changes/ }).click();
  await page.getByRole("menuitem", { name: /Quick summary/ }).click();
  const modal = page.getByRole("dialog", { name: "Review of uncommitted changes" });
  await expect(modal).toContainText("Fake quick summary");
  await expect(modal.locator(".airisk")).toHaveText("Medium risk");
  await expect(modal.locator("code", { hasText: "internal/auth/login.go" })).toBeVisible();
  await shot(page, info, "ai-quick");

  await modal.getByRole("button", { name: "Full report" }).click();
  await expect(modal).toContainText("Fake full report");
  await expect(modal.locator(".airisk")).toHaveText("High risk");
  await expect(modal.locator("table.md-table")).toBeVisible();
  await expect(modal.locator("pre.md-code")).toContainText('if user == "admin"');
  await expectNoHorizontalOverflow(page);
  const box = await modal.boundingBox();
  const vp = page.viewportSize()!;
  expect(box!.x).toBeGreaterThanOrEqual(0);
  expect(box!.x + box!.width).toBeLessThanOrEqual(vp.width);
  expect(box!.y + box!.height).toBeLessThanOrEqual(vp.height);
  await shot(page, info, "ai-full");

  await modal.getByRole("button", { name: "Close" }).click();
  await expect(modal).toHaveCount(0);
});

test("review a commit from its detail pane, both sizes", async ({ page }, info) => {
  const r = await freshRepo("aicommit");
  await open(page, r.id, "graph");
  await page.locator(".grow", { hasText: "Add main" }).click();
  const detail = page.locator("aside.detail");
  await expect(detail).toContainText("AI review");
  await detail.getByRole("button", { name: "Quick summary" }).click();
  await expect(detail).toContainText("Fake quick summary");
  await expect(detail.locator(".airisk")).toHaveText("Medium risk");
  await detail.getByRole("button", { name: "Full report" }).click();
  await expect(detail).toContainText("Fake full report");
  await expect(detail.locator(".airisk")).toHaveText("High risk");
  await detail.getByRole("button", { name: "Quick summary" }).click();
  await expect(detail).toContainText("Fake quick summary"); // earlier result is kept, not re-run
  await expectNoHorizontalOverflow(page);
  await expectControlsOnScreen(page);
  await detail.getByRole("button", { name: "Full report" }).click();
  await detail.locator(".aipanel").scrollIntoViewIfNeeded();
  await shot(page, info, "ai-commit-detail");
});

test("choose another provider and model, and the report language", async ({ page }, info) => {
  const r = await dirtyRepo("aimodel");
  await open(page, r.id, "changes");
  await chip(page).click();
  const menu = page.getByRole("menu");
  await expect(menu).toContainText("GPT Fake 1");
  await expect(menu).not.toContainText("Hidden");
  await shot(page, info, "ai-model-menu");
  await menu.getByRole("menuitem", { name: /GPT Fake 1/ }).click();
  await expect(chip(page)).toContainText("Codex (GPT) · GPT Fake 1");
  await page.getByRole("button", { name: "Write message" }).click();
  await expect(page.getByRole("textbox", { name: "Commit message" })).toHaveValue(/chore: codex says hi \(gpt-fake-1\)/);

  // the choice is saved by the daemon, not only in this tab
  await page.reload();
  await expect(chip(page)).toContainText("Codex (GPT) · GPT Fake 1");

  await chip(page).click();
  await page.getByRole("menuitem", { name: "Haiku (fastest)" }).click();
  await expect(chip(page)).toContainText("Claude Code · Haiku");
  await chip(page).click();
  await page.getByRole("menuitem", { name: "AI settings…" }).click();
  const dlg = page.getByRole("dialog", { name: "AI settings" });
  await expect(dlg).toContainText("No API key is needed");
  await dlg.getByLabel("Report language").selectOption("fa");
  await shot(page, info, "ai-settings");
  await dlg.getByRole("button", { name: "Save" }).click();
  await expect(page.getByText("AI settings saved").first()).toBeVisible();
  await page.getByRole("button", { name: /Review changes/ }).click();
  await page.getByRole("menuitem", { name: /Quick summary/ }).click();
  await expect(page.getByRole("dialog", { name: "Review of uncommitted changes" })).toContainText("model=haiku, language=Persian");
});

test("errors are explained and a running request can be cancelled", async ({ page }, info) => {
  const r = await freshRepo("aierr");
  writeFileSync(join(r.path, "FAILPLEASE.txt"), "x\n");
  await open(page, r.id, "changes");
  await page.getByRole("button", { name: "Write message" }).click();
  await expect(page.getByText("Could not write the message.")).toBeVisible();
  await expect(page.getByText(/fake model refused/)).toBeVisible();
  await shot(page, info, "ai-error");

  writeFileSync(join(r.path, "SLOWPLEASE.txt"), "x\n");
  await page.reload();
  await page.getByRole("button", { name: "Write message" }).click();
  const cancel = page.getByRole("button", { name: /Writing… Cancel/ });
  await expect(cancel).toBeVisible();
  await expectNoHorizontalOverflow(page);
  await cancel.click();
  await expect(page.getByRole("button", { name: "Write message" })).toBeVisible();
  await expect(page.getByRole("textbox", { name: "Commit message" })).toHaveValue("");
});

test("nothing to review on a clean repository", async ({ page }) => {
  const r = await freshRepo("aiclean");
  await open(page, r.id, "changes");
  await expect(page.getByRole("button", { name: "Write message" })).toBeDisabled();
  await expect(page.getByRole("button", { name: /Review changes/ })).toBeDisabled();
});

test("add an ACP provider, sign in, use it and remove it", async ({ page }, info) => {
  writeFileSync("/tmp/gitdeck-e2e/acp/signed-out", "");
  const r = await dirtyRepo("aiacp");
  await open(page, r.id, "changes");
  await chip(page).click();
  await page.getByRole("menuitem", { name: "AI settings…" }).click();
  const dlg = page.getByRole("dialog", { name: "AI settings" });
  await dlg.getByRole("button", { name: "Add Antigravity" }).click();
  const row = dlg.locator('[data-provider="antigravity"]');
  await expect(row).toContainText("Not signed in");
  await expect(row.locator("code")).toHaveText("agy login");
  await shot(page, info, "ai-provider-signed-out");
  await expectNoHorizontalOverflow(page);
  await expectControlsOnScreen(page, ".settings");

  await row.getByRole("button", { name: "Sign in" }).click();
  await expect(row).toContainText("Ready, version 7.7.7");
  await dlg.getByRole("combobox", { name: "Provider", exact: true }).selectOption({ label: "Antigravity" });
  await dlg.getByRole("combobox", { name: "Model", exact: true }).selectOption({ label: "Gemini Fake Pro" });
  await shot(page, info, "ai-provider-ready");
  await dlg.getByRole("button", { name: "Save" }).click();
  await expect(chip(page)).toContainText("Antigravity · Gemini Fake Pro");
  await page.getByRole("button", { name: "Write message" }).click();
  await expect(page.getByRole("textbox", { name: "Commit message" })).toHaveValue("docs: written over acp (gemini-fake-pro, low, default, no)");
  // the review context can be drafted with an added provider too
  const draft = await fetch(`${BASE}/api/repos/${r.id}/context/generate`, { method: "POST", headers: H, body: JSON.stringify({ provider: "antigravity", model: "" }) });
  expect(draft.status).toBe(200);
  expect((await draft.json()).providerId).toBe("antigravity");

  await chip(page).click();
  await page.getByRole("menuitem", { name: "AI settings…" }).click();
  await row.getByRole("button", { name: "Remove" }).click();
  await page.getByRole("dialog", { name: "Remove Antigravity?" }).getByRole("button", { name: "Remove" }).click();
  await expect(row).toHaveCount(0);
  await page.keyboard.press("Escape");
  await expect(dlg).toHaveCount(0);
  await expect(chip(page)).toContainText("Auto");
});

test("add a custom ACP command that does not work", async ({ page }) => {
  const r = await dirtyRepo("aicustom");
  await open(page, r.id, "changes");
  // the list asked for when the window opens arrives only after the provider was added
  let release = () => {};
  const gate = new Promise<void>((res) => (release = res));
  await page.route("**/api/ai/providers?refresh=1", async (route) => {
    const old = await route.fetch();
    await gate;
    await route.fulfill({ response: old });
  }, { times: 1 });
  await chip(page).click();
  await page.getByRole("menuitem", { name: "AI settings…" }).click();
  const dlg = page.getByRole("dialog", { name: "AI settings" });
  await dlg.getByRole("button", { name: "Another tool that speaks ACP" }).click();
  await dlg.getByLabel("Name", { exact: true }).fill("My tool");
  await dlg.getByLabel(/Command that starts it/).fill("no-such-tool acp");
  const added = page.waitForResponse((x) => x.url().endsWith("/api/ai/agents") && x.request().method() === "POST");
  await dlg.getByRole("button", { name: "Add provider" }).click();
  await added;
  release();
  const row = dlg.getByRole("listitem").filter({ hasText: "My tool" });
  await expect(row).toContainText("no-such-tool was not found on this Mac");
  await row.getByRole("button", { name: "Remove" }).click();
  await page.getByRole("dialog", { name: "Remove My tool?" }).getByRole("button", { name: "Remove" }).click();
  await expect(row).toHaveCount(0);
});
