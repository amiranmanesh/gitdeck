import { expect, test } from "@playwright/test";
import { writeFileSync, readFileSync, existsSync } from "node:fs";
import { join } from "node:path";
import { dropFreshWorkspaces, expectNoHorizontalOverflow, freshRepo, git, isNarrow, open, shot } from "./support";

// Mutating flows. Each test gets its own throwaway repo under /tmp/gitdeck-e2e/mut.
test.afterEach(async () => {
  await dropFreshWorkspaces();
});

test("stage, write a message and commit from the Changes tab", async ({ page }, info) => {
  const r = await freshRepo("commit");
  writeFileSync(join(r.path, "a.txt"), "hello\n");
  writeFileSync(join(r.path, "b.txt"), "world\n");
  await open(page, r.id, "changes");
  await expect(page.getByText("Untracked").first()).toBeVisible();
  const commit = page.getByRole("button", { name: /^Commit/ });
  await expect(commit).toBeDisabled();
  await page.getByRole("button", { name: "Stage a.txt", exact: true }).click();
  await expect(page.getByText("Staged").first()).toBeVisible();
  await page.getByRole("textbox", { name: "Commit message" }).fill("Add a.txt");
  await expect(commit).toBeEnabled();
  await expect(commit).toHaveText(/Commit 1 file/);
  await shot(page, info, "commit-ready");
  await commit.click();
  await expect(page.getByText("Committed").first()).toBeVisible();
  expect(git(r.path, "log", "-1", "--format=%s").trim()).toBe("Add a.txt");
  expect(git(r.path, "status", "--porcelain").trim()).toBe("?? b.txt");
  await expectNoHorizontalOverflow(page);
});

test("amend replaces the last commit message", async ({ page }) => {
  const r = await freshRepo("amend");
  await open(page, r.id, "changes");
  await page.getByLabel("Amend last commit").check();
  const box = page.getByRole("textbox", { name: "Commit message" });
  await expect(box).toHaveValue("Add main");
  await box.fill("Add main entrypoint");
  await page.getByRole("button", { name: "Amend commit" }).click();
  await expect(page.getByText("Commit amended").first()).toBeVisible();
  expect(git(r.path, "log", "-1", "--format=%s").trim()).toBe("Add main entrypoint");
  expect(git(r.path, "rev-list", "--count", "HEAD").trim()).toBe("2");
});

test("stage a single block of a file", async ({ page }, info) => {
  const r = await freshRepo("hunk");
  // two far-apart edits = two blocks
  const lines = Array.from({ length: 30 }, (_, i) => `line ${i + 1}`);
  writeFileSync(join(r.path, "numbers.txt"), lines.join("\n") + "\n");
  git(r.path, "add", "-A");
  git(r.path, "commit", "-q", "-m", "Thirty lines");
  lines[2] = "CHANGED 3";
  lines[27] = "CHANGED 28";
  writeFileSync(join(r.path, "numbers.txt"), lines.join("\n") + "\n");
  await open(page, r.id, "changes");
  await page.getByText("numbers.txt").first().click();
  await expect(page.locator(".hunk")).toHaveCount(2);
  await shot(page, info, "hunks");
  await page.getByRole("button", { name: "Stage block" }).first().click();
  await expect(page.getByText("Block staged").first()).toBeVisible();
  const staged = git(r.path, "diff", "--cached", "--numstat").trim();
  expect(staged).toMatch(/^1\s+1\s+numbers.txt/);
  const unstaged = git(r.path, "diff", "--numstat").trim();
  expect(unstaged).toMatch(/^1\s+1\s+numbers.txt/);
});

test("discard asks first; cancel keeps the file, confirm removes the change", async ({ page }, info) => {
  const r = await freshRepo("discard");
  writeFileSync(join(r.path, "README.md"), "# changed\n");
  await open(page, r.id, "changes");
  await page.getByRole("button", { name: "Discard README.md", exact: true }).click();
  const dlg = page.getByRole("dialog");
  await expect(dlg).toBeVisible();
  await shot(page, info, "discard-confirm");
  const box = await dlg.boundingBox();
  const vp = page.viewportSize()!;
  expect(box!.x).toBeGreaterThanOrEqual(0);
  expect(box!.x + box!.width).toBeLessThanOrEqual(vp.width);
  expect(box!.y + box!.height).toBeLessThanOrEqual(vp.height);
  await dlg.getByRole("button", { name: "Cancel" }).click();
  await expect(dlg).toBeHidden();
  expect(readFileSync(join(r.path, "README.md"), "utf8")).toBe("# changed\n");
  await page.getByRole("button", { name: "Discard README.md", exact: true }).click();
  await page.getByRole("dialog").getByRole("button", { name: /^Discard/ }).click();
  await expect(page.getByText("Changes discarded").first()).toBeVisible();
  expect(readFileSync(join(r.path, "README.md"), "utf8")).toBe("# work\n");
});

test("create a branch from the toolbar and switch to it", async ({ page }) => {
  const r = await freshRepo("branch");
  await open(page, r.id, "graph");
  await page.getByRole("button", { name: /Current branch/ }).click();
  await page.getByRole("menuitem", { name: "New branch…" }).click();
  const dlg = page.getByRole("dialog", { name: "Create branch" });
  await dlg.getByLabel("Branch name").fill("feature/demo");
  await dlg.getByRole("button", { name: "Create branch" }).click();
  await expect(page.getByRole("button", { name: /Current branch feature\/demo/ })).toBeVisible();
  expect(git(r.path, "branch", "--show-current").trim()).toBe("feature/demo");
});

test("merge a branch with a merge commit and see it in the graph", async ({ page }) => {
  const r = await freshRepo("merge");
  git(r.path, "switch", "-q", "-c", "topic");
  writeFileSync(join(r.path, "t.txt"), "t\n");
  git(r.path, "add", "-A");
  git(r.path, "commit", "-q", "-m", "Topic work");
  git(r.path, "switch", "-q", "main");
  writeFileSync(join(r.path, "m.txt"), "m\n");
  git(r.path, "add", "-A");
  git(r.path, "commit", "-q", "-m", "Main work");
  await open(page, r.id, "graph");
  await page.locator(".grow", { hasText: "Topic work" }).click({ button: "right" });
  await page.getByRole("menuitem", { name: /^Merge topic into main/ }).click();
  const dlg = page.getByRole("dialog");
  await dlg.getByLabel(/mode|how/i).selectOption("noff").catch(() => {});
  await dlg.getByRole("button", { name: /^Merge/ }).click();
  await expect(page.locator(".grow", { hasText: /Merge branch 'topic'/ })).toBeVisible();
  expect(git(r.path, "log", "-1", "--format=%P").trim().split(" ")).toHaveLength(2);
});

test("hard reset and branch delete require an explicit confirm", async ({ page }) => {
  const r = await freshRepo("danger");
  git(r.path, "branch", "old");
  await open(page, r.id, "graph");
  await page.locator(".grow", { hasText: "Initial commit" }).click({ button: "right" });
  await page.getByRole("menuitem", { name: /\(hard\)/ }).click();
  const dlg = page.getByRole("dialog");
  await expect(dlg).toContainText(/cannot be undone|lost|discard/i);
  await dlg.getByRole("button", { name: "Cancel" }).click();
  expect(git(r.path, "rev-list", "--count", "HEAD").trim()).toBe("2");
  await page.getByRole("tab", { name: "Branches" }).click();
  await page.locator(".brow", { hasText: "old" }).getByRole("button", { name: "More actions" }).click();
  await page.getByRole("menuitem", { name: /^Delete/ }).first().click();
  await page.getByRole("dialog").getByRole("button", { name: "Cancel" }).click();
  expect(git(r.path, "branch", "--list", "old").trim()).toBe("old");
});

test("live refresh: edits made outside gitdeck appear without reloading", async ({ page }) => {
  const r = await freshRepo("live");
  await open(page, r.id, "changes");
  await expect(page.getByText("Working tree clean")).toBeVisible();
  writeFileSync(join(r.path, "outside.txt"), "made elsewhere\n");
  await expect(page.getByText("outside.txt").first()).toBeVisible({ timeout: 6000 });
  git(r.path, "add", "outside.txt");
  git(r.path, "commit", "-q", "-m", "Committed in a terminal");
  await expect(page.getByText("Working tree clean")).toBeVisible({ timeout: 6000 });
  await page.getByRole("tab", { name: "Graph" }).click();
  await expect(page.locator(".grow", { hasText: "Committed in a terminal" })).toBeVisible();
});

test("adding and removing a folder", async ({ page }, info) => {
  const r = await freshRepo("ws");
  const real = r.path.replace(/\/work$/, "");
  await open(page, r.id, "graph");
  if (isNarrow(info)) await page.getByRole("button", { name: "Open repository list" }).click();
  const sb = page.getByRole("complementary", { name: "Repositories" });
  await expect(sb.getByRole("button", { name: new RegExp(`Remove folder .*${real.split("/").pop()}`) })).toBeVisible();
  await sb.getByRole("button", { name: new RegExp(`Remove folder .*${real.split("/").pop()}`) }).click();
  const dlg = page.getByRole("dialog");
  if (await dlg.isVisible().catch(() => false)) await dlg.getByRole("button", { name: /Remove/ }).click();
  await expect(sb.getByRole("button", { name: new RegExp(`Remove folder .*${real.split("/").pop()}`) })).toHaveCount(0);
  // nothing on disk is touched by removing a folder from gitdeck
  expect(existsSync(r.path)).toBe(true);
});
