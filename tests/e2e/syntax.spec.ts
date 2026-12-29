import { expect, test, type Page } from "@playwright/test";
import { writeFileSync } from "node:fs";
import { join } from "node:path";
import { dropFreshWorkspaces, expectNoHorizontalOverflow, freshRepo, git, open, shot } from "./support";

// Syntax coloring in the diff view ("File changes"): language is detected from the file name or
// its content, and every changed line is colored from the right side of the diff.
test.afterEach(async () => {
  await dropFreshWorkspaces();
});

const BEFORE: Record<string, string> = {
  "calc.go": 'package calc\n\n// Add sums two numbers.\nfunc Add(a, b int) int {\n\treturn a + b\n}\n',
  "app.ts": 'export const limit = 10;\nexport function greet(name: string): string {\n  return "hi " + name;\n}\n',
  "site.css": ".card {\n  color: #333;\n}\n",
  "data.json": '{\n  "name": "demo",\n  "version": 1\n}\n',
  "tool.py": 'def run(x):\n    return x\n',
  "page.html": '<div class="box">\n  <p>hello</p>\n</div>\n',
  "ci.yml": "name: ci\non: push\n",
  "notes.md": "# Notes\n\n- one\n",
  "plain.txt": "just some words\nand more words\n",
  deploy: '#!/bin/bash\necho "start"\n',
};
const AFTER: Record<string, string> = {
  "calc.go": 'package calc\n\n/* Add sums two numbers.\n   Multi-line comment. */\nfunc Add(a, b int) (int, error) {\n\tif a < 0 {\n\t\treturn 0, fmt.Errorf("negative: %d", a)\n\t}\n\treturn a + b, nil\n}\n',
  "app.ts": 'export const limit = 25;\nexport async function greet(name: string): Promise<string> {\n  // say hello\n  return `hi ${name}`;\n}\n',
  "site.css": ".card:hover {\n  color: #ff8800;\n  margin: 0 auto;\n}\n@media (max-width: 600px) {\n  .card { display: none; }\n}\n",
  "data.json": '{\n  "name": "demo",\n  "version": 2,\n  "private": true\n}\n',
  "tool.py": '@cache\ndef run(x):\n    """Run it."""\n    return x * 2  # double\n',
  "page.html": '<div class="box" id="main">\n  <!-- greeting -->\n  <p>hello &amp; bye</p>\n</div>\n',
  "ci.yml": "name: ci\non: [push, pull_request]\njobs:\n  test:\n    runs-on: ubuntu-latest\n",
  "notes.md": "# Notes\n\n## Later\n\n- one\n- two with `code`\n",
  "plain.txt": "just some words\nand even more words\n",
  deploy: '#!/bin/bash\nset -e\necho "start" # go\n',
};

async function seed(tag: string) {
  const r = await freshRepo(tag);
  for (const [f, c] of Object.entries(BEFORE)) writeFileSync(join(r.path, f), c);
  git(r.path, "add", "-A");
  git(r.path, "commit", "-q", "-m", "Add sources");
  for (const [f, c] of Object.entries(AFTER)) writeFileSync(join(r.path, f), c);
  return r;
}

async function openFile(page: Page, name: string) {
  await page.getByText(name, { exact: true }).first().click();
  await expect(page.locator(".diff .hunk").first()).toBeVisible();
}

const EXPECT: { file: string; chip: string; cls: string; text: string }[] = [
  { file: "calc.go", chip: "Go", cls: "t-kw", text: "func" },
  { file: "app.ts", chip: "TypeScript", cls: "t-kw", text: "async" },
  { file: "site.css", chip: "CSS", cls: "t-kw", text: "@media" },
  { file: "data.json", chip: "JSON", cls: "t-prop", text: '"private"' },
  { file: "tool.py", chip: "Python", cls: "t-meta", text: "@cache" },
  { file: "page.html", chip: "HTML", cls: "t-tag", text: "div" },
  { file: "ci.yml", chip: "YAML", cls: "t-prop", text: "runs-on" },
  { file: "notes.md", chip: "Markdown", cls: "t-kw", text: "## Later" },
  { file: "deploy", chip: "Shell", cls: "t-kw", text: "set" }, // language from the #! line, no extension
];

test("each file is colored in its own language, chosen from name or content", async ({ page }, info) => {
  const r = await seed("syn-langs");
  await open(page, r.id, "changes");
  for (const e of EXPECT) {
    await openFile(page, e.file);
    const diff = page.locator(".diff");
    await expect(diff.locator(".langchip"), e.file).toHaveText(e.chip);
    await expect(diff.locator("." + e.cls).filter({ hasText: e.text }).first(), `${e.file}: ${e.cls} ${e.text}`).toBeVisible();
    if (e.file === "calc.go" || e.file === "site.css") await shot(page, info, `syntax-${e.file.split(".")[1]}`);
    await expectNoHorizontalOverflow(page);
    // on narrow screens the diff is an overlay: close it to reach the file list again
    if ((info.project.use.viewport?.width ?? 1280) < 1280) {
      const close = page.getByRole("button", { name: "Close details" });
      if (await close.isVisible().catch(() => false)) await close.click();
    }
  }
});

test("unknown file types stay plain, with no language chip", async ({ page }) => {
  const r = await seed("syn-plain");
  await open(page, r.id, "changes");
  await openFile(page, "plain.txt");
  await expect(page.locator(".diff .langchip")).toHaveCount(0);
  await expect(page.locator(".diff [class^='t-']")).toHaveCount(0);
  await expect(page.locator(".diff .hbody .add").first()).toContainText("and even more words");
});

test("a block comment that opens in context colors the added lines inside it", async ({ page }) => {
  const r = await seed("syn-comment");
  await open(page, r.id, "changes");
  await openFile(page, "calc.go");
  const cm = page.locator(".diff .t-cm");
  await expect(cm.filter({ hasText: "Multi-line comment." }).first()).toBeVisible();
  // the second comment line must not be read as code (no keyword span inside it)
  await expect(page.locator(".diff .dl", { hasText: "Multi-line comment." }).locator(".t-kw")).toHaveCount(0);
  // removed lines are colored from the old side, so "func" in the removed signature is a keyword too
  await expect(page.locator(".diff .dl.del .t-kw", { hasText: "func" }).first()).toBeVisible();
});

test("the language chip turns colors off and on, and the choice is remembered", async ({ page }) => {
  const r = await seed("syn-toggle");
  await open(page, r.id, "changes");
  await openFile(page, "calc.go");
  const chip = page.locator(".diff .langchip");
  await expect(chip).toHaveAttribute("aria-pressed", "true");
  await expect(page.locator(".diff .t-kw").first()).toBeVisible();
  await chip.click();
  await expect(chip).toHaveAttribute("aria-pressed", "false");
  await expect(page.locator(".diff [class^='t-']")).toHaveCount(0);
  // text is still all there
  await expect(page.locator(".diff .dl.add", { hasText: "fmt.Errorf" })).toBeVisible();
  await page.reload();
  await openFile(page, "calc.go");
  await expect(page.locator(".diff .langchip")).toHaveAttribute("aria-pressed", "false");
  await expect(page.locator(".diff [class^='t-']")).toHaveCount(0);
  await page.locator(".diff .langchip").click();
  await expect(page.locator(".diff .t-kw").first()).toBeVisible();
});

test("commit diffs are colored too", async ({ page }, info) => {
  const r = await seed("syn-commit");
  git(r.path, "add", "-A");
  git(r.path, "commit", "-q", "-m", "Rework sources");
  await open(page, r.id, "graph");
  await page.locator(".grow", { hasText: "Rework sources" }).click();
  const detail = page.locator("aside.detail");
  await expect(detail).toContainText("Rework sources");
  await detail.getByText("app.ts").first().click();
  await expect(page.locator(".diff .hunk").first()).toBeVisible();
  await expect(page.locator(".diff .langchip")).toHaveText("TypeScript");
  await expect(page.locator(".diff .t-kw", { hasText: "async" }).first()).toBeVisible();
  await expect(page.locator(".diff .t-str", { hasText: "hi ${name}" }).first()).toBeVisible();
  await expectNoHorizontalOverflow(page);
  await shot(page, info, "syntax-commit");
});

test("very long lines and light theme keep the layout intact", async ({ page }, info) => {
  const r = await freshRepo("syn-long");
  writeFileSync(join(r.path, "min.js"), "var a=1;\n");
  git(r.path, "add", "-A");
  git(r.path, "commit", "-q", "-m", "Add min");
  writeFileSync(join(r.path, "min.js"), "var a=" + Array.from({ length: 400 }, (_, i) => `f${i}("x${i}",${i})`).join("+") + ";\n");
  await page.emulateMedia({ colorScheme: "light" });
  await open(page, r.id, "changes");
  await openFile(page, "min.js");
  await expect(page.locator(".diff .langchip")).toHaveText("JavaScript");
  await expectNoHorizontalOverflow(page);
  await shot(page, info, "syntax-light-long");
});
