import type { CommitInfo, FileDiff, FsResp, GraphPage, Op, Refs, StateResp, Status } from "./types";

export class ApiError extends Error {
  code: string;
  status: number;
  output?: string;
  constructor(status: number, code: string, message: string, output?: string) {
    super(message);
    this.status = status;
    this.code = code;
    this.output = output;
  }
}

let onAuthLost: () => void = () => {};
export function setAuthLostHandler(fn: () => void) {
  onAuthLost = fn;
}

async function req<T>(method: string, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = {};
  if (method !== "GET") headers["X-GitDeck"] = "1";
  if (body !== undefined) headers["Content-Type"] = "application/json";
  let res: Response;
  try {
    res = await fetch(path, { method, headers, body: body === undefined ? undefined : JSON.stringify(body), credentials: "same-origin" });
  } catch {
    throw new ApiError(0, "offline", "Cannot reach the gitdeck daemon. Check that it is running (make up).");
  }
  const text = await res.text();
  let data: any = null;
  try {
    data = text ? JSON.parse(text) : null;
  } catch {
    /* non JSON body */
  }
  if (!res.ok) {
    const code = data?.code ?? "http";
    if (res.status === 401 && code === "auth_required") onAuthLost();
    throw new ApiError(res.status, code, data?.error ?? `Request failed (${res.status})`, data?.output);
  }
  return data as T;
}

const q = (o: Record<string, string | number | undefined>) =>
  Object.entries(o)
    .filter(([, v]) => v !== undefined && v !== "")
    .map(([k, v]) => `${k}=${encodeURIComponent(String(v))}`)
    .join("&");

export const api = {
  session: () => req<{ authRequired: boolean; authed: boolean; version: string }>("GET", "/api/session"),
  login: (token: string) => req<{ ok: boolean }>("POST", "/api/login", { token }),
  logout: () => req<{ ok: boolean }>("POST", "/api/logout"),
  state: () => req<StateResp>("GET", "/api/state"),
  addWorkspace: (path: string) => req<{ added: boolean }>("POST", "/api/workspaces", { path }),
  removeWorkspace: (id: string) => req<{ ok: boolean }>("DELETE", `/api/workspaces/${id}`),
  rescan: () => req<{ ok: boolean }>("POST", "/api/rescan"),
  fs: (path?: string, hidden = false) => req<FsResp>("GET", `/api/fs?${q({ path, hidden: hidden ? 1 : undefined })}`),
  status: (id: string) => req<Status>("GET", `/api/repos/${id}/status`),
  graph: (id: string, offset: number, limit: number, wip?: boolean, order?: string) =>
    req<GraphPage>("GET", `/api/repos/${id}/graph?${q({ offset, limit, wip: wip === undefined ? undefined : wip ? 1 : 0, order })}`),
  commit: (id: string, hash: string) => req<CommitInfo>("GET", `/api/repos/${id}/commit/${encodeURIComponent(hash)}`),
  workDiff: (id: string, kind: string, path: string) => req<FileDiff>("GET", `/api/repos/${id}/diff?${q({ kind, path })}`),
  commitDiff: (id: string, commit: string, path: string, old?: string) =>
    req<FileDiff>("GET", `/api/repos/${id}/diff?${q({ commit, path, old })}`),
  refs: (id: string) => req<Refs>("GET", `/api/repos/${id}/refs`),
  op: (id: string, op: Op) => req<{ ok: boolean; output: string }>("POST", `/api/repos/${id}/op`, op),
};
