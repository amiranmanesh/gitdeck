import { expect, test } from "@playwright/test";
import { execFileSync, spawn } from "node:child_process";
import http from "node:http";
import { BASE } from "./support";

// API-level checks, run once (not per viewport).
test.beforeEach(({}, info) => {
  test.skip(info.project.name !== "desktop-1280", "API checks run once");
});

function raw(port: number, method: string, path: string, headers: Record<string, string>): Promise<{ status: number; body: string }> {
  return new Promise((resolve, reject) => {
    const req = http.request({ host: "127.0.0.1", port, method, path, headers }, (res) => {
      let body = "";
      res.on("data", (c) => (body += c));
      res.on("end", () => resolve({ status: res.statusCode ?? 0, body }));
    });
    req.on("error", reject);
    req.end();
  });
}
const port = Number(new URL(BASE).port);

test("loopback daemon: writes need the X-GitDeck header", async () => {
  const r = await raw(port, "POST", "/api/rescan", {});
  expect(r.status).toBe(403);
  const ok = await raw(port, "POST", "/api/rescan", { "X-GitDeck": "1" });
  expect(ok.status).toBeLessThan(300);
});

test("loopback daemon: a foreign Origin or Host is refused (CSRF / DNS rebinding)", async () => {
  expect((await raw(port, "GET", "/api/state", { Origin: "http://evil.example" })).status).toBe(403);
  expect((await raw(port, "POST", "/api/rescan", { Origin: "http://evil.example", "X-GitDeck": "1" })).status).toBe(403);
  expect((await raw(port, "GET", "/api/state", { Host: "evil.example" })).status).toBe(403);
  expect((await raw(port, "GET", "/api/state", {})).status).toBe(200);
});

test("repos are addressed by id, never by path", async () => {
  const res = await raw(port, "GET", "/api/repos/%2Fetc/status", {});
  expect(res.status).toBe(404);
  const res2 = await raw(port, "GET", "/api/repos/..%2F..%2Fetc/status", {});
  expect(res2.status).toBe(404);
});

test("LAN-bound daemon refuses everything without the token", async () => {
  const E = "/tmp/gitdeck-e2e";
  const home = `${E}/lan-home`;
  const lanPort = 47902;
  const bin = `${E}/gitdeckd`;
  const proc = spawn(bin, ["serve", "--home", home, "--bind", "0.0.0.0", "--port", String(lanPort)], { stdio: "ignore" });
  try {
    for (let i = 0; i < 50; i++) {
      try {
        const h = await raw(lanPort, "GET", "/api/health", {});
        if (h.status === 200) break;
      } catch {}
      await new Promise((r) => setTimeout(r, 100));
    }
    const token = execFileSync(bin, ["token", "--home", home], { encoding: "utf8" }).trim();
    expect(token.length).toBeGreaterThan(20);
    expect((await raw(lanPort, "GET", "/api/state", {})).status).toBe(401);
    expect((await raw(lanPort, "POST", "/api/rescan", { "X-GitDeck": "1" })).status).toBe(401);
    expect((await raw(lanPort, "GET", "/api/state", { Authorization: "Bearer nope" })).status).toBe(401);
    expect((await raw(lanPort, "GET", "/api/state", { Authorization: `Bearer ${token}` })).status).toBe(200);
    // login sets an HttpOnly cookie that then works
    const login = await new Promise<{ status: number; cookie: string }>((resolve, reject) => {
      const req = http.request({ host: "127.0.0.1", port: lanPort, method: "POST", path: "/api/login", headers: { "Content-Type": "application/json", "X-GitDeck": "1" } }, (res) => {
        res.resume();
        res.on("end", () => resolve({ status: res.statusCode ?? 0, cookie: String(res.headers["set-cookie"] ?? "") }));
      });
      req.on("error", reject);
      req.end(JSON.stringify({ token }));
    });
    expect(login.status).toBe(200);
    expect(login.cookie).toMatch(/HttpOnly/i);
    expect(login.cookie).toMatch(/SameSite=Strict/i);
    const cookie = login.cookie.split(";")[0];
    expect((await raw(lanPort, "GET", "/api/state", { Cookie: cookie })).status).toBe(200);
  } finally {
    proc.kill("SIGTERM");
  }
});
