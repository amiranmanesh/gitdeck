import { signal } from "@preact/signals";
import { api, ApiError } from "./api";
import { loadState, repos, selectRepo, toast } from "./store";
import type { Connection, ConnectionKind, RemoteRepo } from "./types";

export const connections = signal<Connection[] | null>(null);

export const KIND_NAME: Record<ConnectionKind, string> = { github: "GitHub", gitlab: "GitLab" };
export const hostOf = (url: string) => url.replace(/^https?:\/\//, "");

/** Message and hint of a failed request, ready to show. */
export function problem(e: unknown): { message: string; hint?: string } {
  return e instanceof ApiError ? { message: e.message, hint: e.hint || undefined } : { message: String(e) };
}

export async function loadConnections() {
  connections.value = (await api.connections()).connections;
}

/** Which overlay is open: the settings window on one of its tabs, or the clone window. */
export const settingsTab = signal<"" | "accounts" | "ai">("");
export const cloneFrom = signal<string | null>(null); // connection id, "" = the first one

export function openSettings() {
  cloneFrom.value = null;
  if (!settingsTab.value) settingsTab.value = "accounts";
}

export async function openClone(id = "") {
  try {
    await loadConnections();
  } catch (e) {
    toast("err", "Could not read the accounts", problem(e).message);
    return;
  }
  if (!connections.value?.length) {
    settingsTab.value = "accounts";
    toast("info", "Connect GitHub or GitLab first");
    return;
  }
  settingsTab.value = "";
  cloneFrom.value = id;
}

// ---- clone: runs in the daemon, so closing the window does not stop it --------------------

export const cloning = signal<{ repo: string; progress: string } | null>(null);

/** Starts a clone and follows it. Resolves to an error text, or "" when the repository is open. */
export async function clone(conn: string, repo: RemoteRepo, workspace: string, folder: string): Promise<string> {
  cloning.value = { repo: repo.fullName, progress: "" };
  try {
    const { id } = await api.clone(conn, { repo: repo.fullName, workspace, folder });
    for (;;) {
      await new Promise((r) => setTimeout(r, 700));
      const j = await api.cloneStatus(id);
      if (j.status === "error") return j.error || "The clone failed.";
      if (j.status === "done") {
        await loadState();
        if (j.repoId && repos.value.some((r) => r.id === j.repoId)) selectRepo(j.repoId);
        toast("ok", `${repo.name} cloned`);
        return "";
      }
      cloning.value = { repo: repo.fullName, progress: j.progress ?? "" };
    }
  } catch (e) {
    const p = problem(e);
    return [p.message, p.hint].filter(Boolean).join(" ");
  } finally {
    cloning.value = null;
  }
}
