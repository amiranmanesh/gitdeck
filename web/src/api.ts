import type { AiInfo, AiRequest, AiResult, AiSettings, CloneJob, CommitInfo, Connection, ConnectionKind, ConnectOptions, ContextDraft, ContextView, ContextWarning, FileContent, FileDiff, FileList, FsResp, GraphPage, Layout, Op, Refs, RemoteRepo, StateResp, Status, TreeResp } from "./types";

export class ApiError extends Error {
  code: string;
  status: number;
  output?: string;
  hint?: string;
  constructor(status: number, code: string, message: string, output?: string, hint?: string) {
    super(message);
    this.hint = hint;
    this.status = status;
    this.code = code;
    this.output = output;
  }
}

let onAuthLost: () => void = () => {};
export function setAuthLostHandler(fn: () => void) {
  onAuthLost = fn;
}

/** Told after every request: false when the daemon cannot be reached at all. */
let onNet: (reachable: boolean) => void = () => {};
export function setNetHandler(fn: (reachable: boolean) => void) {
  onNet = fn;
}

async function req<T>(method: string, path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
  const headers: Record<string, string> = {};
  if (method !== "GET") headers["X-GitDeck"] = "1";
  if (body !== undefined) headers["Content-Type"] = "application/json";
  let res: Response;
  try {
    res = await fetch(path, { method, headers, body: body === undefined ? undefined : JSON.stringify(body), credentials: "same-origin", signal });
  } catch (e) {
    if (signal?.aborted) throw new ApiError(0, "aborted", "Cancelled");
    onNet(false);
    throw new ApiError(0, "offline", "Cannot reach the GitDeck daemon. Check that it is running (make up).");
  }
  onNet(true);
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
    throw new ApiError(res.status, code, data?.error ?? `Request failed (${res.status})`, data?.output, data?.hint);
  }
  return data as T;
}

const q = (o: Record<string, string | number | undefined>) =>
  Object.entries(o)
    .filter(([, v]) => v !== undefined && v !== "")
    .map(([k, v]) => `${k}=${encodeURIComponent(String(v))}`)
    .join("&");

type AgentCheck = { id: string; ready: boolean; hint: string };

export const api = {
  context: (id: string) => req<ContextView>("GET", `/api/repos/${id}/context`),
  saveContext: (id: string, content: string, baseHash: string) => req<ContextView>("PUT", `/api/repos/${id}/context`, { content, baseHash }),
  checkContext: (id: string, content: string, signal?: AbortSignal) =>
    req<{ warnings: ContextWarning[] }>("POST", `/api/repos/${id}/context/validate`, { content }, signal),
  sendDocs: (id: string, send: boolean) => req<{ sendDocs: boolean }>("PUT", `/api/repos/${id}/context/docs`, { send }),
  generateContext: (id: string, provider: string, model: string, signal: AbortSignal) =>
    req<ContextDraft>("POST", `/api/repos/${id}/context/generate`, { provider, model }, signal),
  session: () => req<{ authRequired: boolean; authed: boolean; version: string }>("GET", "/api/session"),
  login: (token: string) => req<{ ok: boolean }>("POST", "/api/login", { token }),
  logout: () => req<{ ok: boolean }>("POST", "/api/logout"),
  state: () => req<StateResp>("GET", "/api/state"),
  addWorkspace: (path: string, confirm = false) => req<{ added: boolean }>("POST", "/api/workspaces", { path, confirm: confirm || undefined }),
  removeWorkspace: (id: string) => req<{ ok: boolean }>("DELETE", `/api/workspaces/${id}`),
  rescan: () => req<{ ok: boolean }>("POST", "/api/rescan"),
  repoPref: (id: string, p: { hidden?: boolean; label?: string; color?: string }) => req<{ layout: Layout }>("PUT", `/api/layout/repos/${id}`, p),
  wsLayout: (id: string, p: { collapsed?: boolean; order?: string[] }) => req<{ layout: Layout }>("PUT", `/api/layout/workspaces/${id}`, p),
  fs: (path?: string, hidden = false) => req<FsResp>("GET", `/api/fs?${q({ path, hidden: hidden ? 1 : undefined })}`),
  status: (id: string) => req<Status>("GET", `/api/repos/${id}/status`),
  graph: (id: string, offset: number, limit: number, wip?: boolean, order?: string) =>
    req<GraphPage>("GET", `/api/repos/${id}/graph?${q({ offset, limit, wip: wip === undefined ? undefined : wip ? 1 : 0, order })}`),
  commit: (id: string, hash: string) => req<CommitInfo>("GET", `/api/repos/${id}/commit/${encodeURIComponent(hash)}`),
  workDiff: (id: string, kind: string, path: string) => req<FileDiff>("GET", `/api/repos/${id}/diff?${q({ kind, path })}`),
  commitDiff: (id: string, commit: string, path: string, old?: string) =>
    req<FileDiff>("GET", `/api/repos/${id}/diff?${q({ commit, path, old })}`),
  tree: (id: string, rev: string, path: string) => req<TreeResp>("GET", `/api/repos/${id}/tree?${q({ rev, path })}`),
  fileList: (id: string, rev: string) => req<FileList>("GET", `/api/repos/${id}/files?${q({ rev })}`),
  file: (id: string, rev: string, path: string) => req<FileContent>("GET", `/api/repos/${id}/file?${q({ rev, path })}`),
  refs: (id: string) => req<Refs>("GET", `/api/repos/${id}/refs`),
  aiProviders: (refresh = false) => req<AiInfo>("GET", `/api/ai/providers${refresh ? "?refresh=1" : ""}`),
  aiSettings: (s: AiSettings) => req<AiSettings>("PUT", "/api/ai/settings", s),
  ai: (id: string, body: AiRequest, signal?: AbortSignal) => req<AiResult>("POST", `/api/repos/${id}/ai`, body, signal),
  agentAdd: (a: { preset: string } | { name: string; command: string }) => req<AgentCheck>("POST", "/api/ai/agents", a),
  agentCheck: (id: string) => req<AgentCheck>("POST", `/api/ai/agents/${id}/check`),
  agentLogin: (id: string) => req<AgentCheck>("POST", `/api/ai/agents/${id}/login`),
  agentRemove: (id: string) => req<{ ok: boolean }>("DELETE", `/api/ai/agents/${id}`),
  connections: () => req<{ connections: Connection[] }>("GET", "/api/connections"),
  connectOptions: (kind: ConnectionKind, url: string) => req<ConnectOptions>("GET", `/api/connections/options?${q({ kind, url })}`),
  connect: (b: { kind: ConnectionKind; url: string; method: "token" | "cli"; token?: string }) => req<Connection>("POST", "/api/connections", b),
  updateConnection: (id: string, useGit: boolean) => req<Connection>("PUT", `/api/connections/${id}`, { useGit }),
  removeConnection: (id: string) => req<{ ok: boolean }>("DELETE", `/api/connections/${id}`),
  connectionRepos: (id: string, search: string, page: number) => req<{ repos: RemoteRepo[]; more: boolean }>("GET", `/api/connections/${id}/repos?${q({ q: search, page })}`),
  clone: (id: string, b: { repo: string; workspace: string; folder: string }) => req<{ id: string }>("POST", `/api/connections/${id}/clone`, b),
  cloneStatus: (id: string) => req<CloneJob>("GET", `/api/clones/${id}`),
  op: (id: string, op: Op) => req<{ ok: boolean; output: string }>("POST", `/api/repos/${id}/op`, op),
};
