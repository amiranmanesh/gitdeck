import type { FullConfig } from "@playwright/test";

// Registers the read-only fixture workspace once the daemon is up.
export default async function globalSetup(config: FullConfig) {
  const base = config.projects[0].use.baseURL!;
  const res = await fetch(`${base}/api/workspaces`, {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-GitDeck": "1" },
    body: JSON.stringify({ path: "/tmp/gitdeck-e2e/ws" }),
  });
  if (!res.ok) throw new Error(`cannot add fixture workspace: ${res.status} ${await res.text()}`);
}
