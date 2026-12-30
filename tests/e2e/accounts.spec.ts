import { expect, test, type Page } from "@playwright/test";
import { execFileSync } from "node:child_process";
import { existsSync, mkdtempSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { createServer, type Server } from "node:http";
import type { AddressInfo } from "node:net";
import { join, normalize } from "node:path";
import { BASE, dropFreshWorkspaces, expectControlsOnScreen, expectNoHorizontalOverflow, expectTapTargets, freshRepo, git, isNarrow, isTouch, open, shot } from "./support";

// A stand-in self-hosted GitLab: the API and a clonable repository, all on 127.0.0.1.
const TOKEN = "glpat-e2e-0123456789";
const H = { "Content-Type": "application/json", "X-GitDeck": "1" };
let forge: Server;
let url = "";

test.beforeAll(async () => {
  const root = mkdtempSync("/tmp/gitdeck-e2e/forge-");
  const src = join(root, "src");
  execFileSync("git", ["init", "-q", "-b", "main", src]);
  writeFileSync(join(src, "hello.txt"), "hi\n");
  git(src, "add", "-A");
  git(src, "commit", "-q", "-m", "Hello from the server");
  git(root, "clone", "-q", "--bare", src, join(root, "team/demo.git"));
  git(join(root, "team/demo.git"), "update-server-info"); // lets a plain file server answer git
  forge = createServer((req, res) => {
    const path = normalize(decodeURIComponent(new URL(req.url!, "http://x").pathname));
    const query = new URL(req.url!, "http://x").searchParams;
    const json = (code: number, v: unknown) => res.writeHead(code, { "Content-Type": "application/json" }).end(JSON.stringify(v));
    if (path.startsWith("/api/v4/")) {
      if (req.headers.authorization !== `Bearer ${TOKEN}`) return json(401, { message: "401 Unauthorized" });
      if (path.endsWith("/user")) return json(200, { username: "ada", name: "Ada" });
      const all = [
        { path: "demo", path_with_namespace: "team/demo", description: "A small demo", visibility: "private", last_activity_at: new Date().toISOString() },
        { path: "other", path_with_namespace: "team/tools/other", description: null, visibility: "public", archived: true },
      ];
      return json(200, all.filter((p) => p.path_with_namespace.includes(query.get("search") ?? "")));
    }
    const pw = Buffer.from((req.headers.authorization ?? "").replace("Basic ", ""), "base64").toString().split(":")[1];
    if (pw !== TOKEN) return res.writeHead(401, { "WWW-Authenticate": 'Basic realm="git"' }).end();
    const file = join(root, path);
    if (!existsSync(file) || !statSync(file).isFile()) return res.writeHead(404).end();
    res.writeHead(200).end(readFileSync(file));
  });
  await new Promise<void>((r) => forge.listen(0, "127.0.0.1", r));
  url = `http://127.0.0.1:${(forge.address() as AddressInfo).port}`;
});
test.afterAll(() => forge.close());

async function disconnectAll() {
  const { connections } = await (await fetch(`${BASE}/api/connections`)).json();
  for (const c of connections) await fetch(`${BASE}/api/connections/${c.id}`, { method: "DELETE", headers: H });
}
test.beforeEach(async ({ page }) => {
  await disconnectAll();
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(String(e)));
  (page as any)._errs = errors;
});
test.afterEach(async ({ page }) => {
  await disconnectAll();
  await dropFreshWorkspaces();
  expect((page as any)._errs, "page errors").toEqual([]);
});

async function openSettings(page: Page) {
  await page.keyboard.press("ControlOrMeta+,");
  return page.getByRole("dialog", { name: "Account settings" });
}

test("connect a self-hosted GitLab with a token, then clone from it", async ({ page }, info) => {
  const r = await freshRepo("acct");
  await open(page, r.id);
  const dlg = await openSettings(page);
  await dlg.getByRole("button", { name: "GitLab or self-hosted" }).click();
  await dlg.getByLabel("Server address").fill(url);
  await expect(dlg.getByRole("link", { name: /Create one on 127/ })).toHaveAttribute("href", `${url}/-/user_settings/personal_access_tokens?name=GitDeck&scopes=read_api%2Cread_repository%2Cwrite_repository`);
  await expect(dlg).toContainText("This address has no encryption");
  await dlg.getByRole("textbox", { name: "Access token" }).fill("wrong-token-1");
  await dlg.getByRole("button", { name: "Connect", exact: true }).click();
  await expect(dlg.getByRole("alert")).toContainText("did not accept the token");
  await shot(page, info, "account-token");
  await expectNoHorizontalOverflow(page);
  await expectControlsOnScreen(page, ".settings");
  await dlg.getByRole("textbox", { name: "Access token" }).fill(TOKEN);
  await dlg.getByRole("button", { name: "Connect", exact: true }).click();
  const row = dlg.locator('[data-account="ada"]');
  await expect(row).toContainText("GitLab, 127.0.0.1");
  await expect(row.getByRole("checkbox")).toBeChecked();
  await shot(page, info, "account-connected");
  if (isTouch(info)) await expectTapTargets(page, ".settings", 36);

  await row.getByRole("button", { name: "Clone a repository" }).click();
  const win = page.getByRole("dialog", { name: "Clone a repository" });
  await expect(win.getByRole("listitem")).toHaveCount(2);
  await shot(page, info, "clone-list");
  await expectNoHorizontalOverflow(page);
  await win.getByLabel("Find a repository").fill("demo");
  await expect(win.getByRole("listitem")).toHaveCount(1);
  await win.getByRole("button", { name: /team\/demo/ }).click();
  const target = win.getByLabel("Inside this folder");
  const ws = await target.locator("option", { hasText: "/mut/acct-" }).first().getAttribute("value");
  await target.selectOption(ws!);
  await win.getByLabel("Name of the new folder").fill("work"); // taken by the fixture repository
  await win.getByRole("button", { name: "Clone", exact: true }).click();
  await expect(win.getByRole("alert")).toContainText("work already exists");
  await win.getByLabel("Name of the new folder").fill("demo");
  await win.getByRole("button", { name: "Clone", exact: true }).click();
  await expect(win).toHaveCount(0);
  await expect(page.getByText("demo cloned").first()).toBeVisible();
  await expect(page.locator(".grow", { hasText: "Hello from the server" })).toBeVisible();

  const again = await openSettings(page);
  await row.getByRole("button", { name: "Disconnect" }).click();
  const sure = page.getByRole("dialog", { name: /Disconnect ada/ });
  await page.keyboard.press("Escape"); // closes the question, not the settings behind it
  await expect(sure).toHaveCount(0);
  await expect(again).toBeVisible();
  await row.getByRole("button", { name: "Disconnect" }).click();
  await sure.getByRole("button", { name: "Disconnect" }).click();
  await expect(row).toHaveCount(0);
});

test("the clone button asks for an account first", async ({ page }, info) => {
  const r = await freshRepo("noacct");
  await open(page, r.id);
  if (isNarrow(info)) await page.getByRole("button", { name: "Open repository list" }).click();
  await page.getByRole("button", { name: "Clone a repository" }).click();
  const dlg = page.getByRole("dialog", { name: "Account settings" });
  await expect(dlg).toBeVisible();
  await dlg.getByRole("button", { name: "GitHub", exact: true }).click();
  await expect(dlg.getByRole("link", { name: "Create one on github.com" })).toHaveAttribute("href", "https://github.com/settings/tokens/new?description=GitDeck&scopes=repo");
  await shot(page, info, "account-github");
});
