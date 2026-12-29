import { computed, signal } from "@preact/signals";
import { api, ApiError, setAuthLostHandler, setNetHandler } from "./api";
import type { LabelColor, Layout, Op, RepoView, Summary, Workspace } from "./types";

export type Tab = "graph" | "changes" | "branches";
export type FileKind = "staged" | "unstaged" | "untracked" | "conflict";

export const session = signal<{ authRequired: boolean; authed: boolean; version: string } | null>(null);
export const workspaces = signal<Workspace[]>([]);
export const repos = signal<RepoView[]>([]);
export const scanning = signal(false);
export const layout = signal<Layout>({});
export const labelColors = signal<LabelColor[]>(["red", "orange", "yellow", "green", "teal", "blue", "purple", "pink", "gray"]);
export const loaded = signal(false);
export const connection = signal<"ok" | "down">("ok");

export const currentId = signal("");
export const tab = signal<Tab>("graph");
export const selectedCommit = signal("");
export const selectedFile = signal<{ kind: FileKind; path: string } | null>(null);
export const commitFile = signal<{ path: string; old?: string } | null>(null);
export const detailOpen = signal(false); // small screens: detail pane is an overlay

export const tick = signal(0);
export const sidebarOpen = signal(false);
export const switcherOpen = signal(false);
export const busy = signal(0);

export const current = computed(() => repos.value.find((r) => r.id === currentId.value));

export interface Toast {
  id: number;
  kind: "ok" | "err" | "info";
  text: string;
  detail?: string;
}
export const toasts = signal<Toast[]>([]);
let toastSeq = 0;

export function toast(kind: Toast["kind"], text: string, detail?: string) {
  const id = ++toastSeq;
  toasts.value = [...toasts.value.slice(-3), { id, kind, text, detail }];
  const ms = kind === "err" ? 9000 : 3500;
  setTimeout(() => dismissToast(id), ms);
}
export function dismissToast(id: number) {
  toasts.value = toasts.value.filter((t) => t.id !== id);
}

let tickTimer: number | undefined;
export function bumpTick() {
  if (tickTimer) return;
  tickTimer = window.setTimeout(() => {
    tickTimer = undefined;
    tick.value++;
  }, 60);
}

// ---- routing: #/<repoId>/<tab> ---------------------------------------------

const TABS: Tab[] = ["graph", "changes", "branches"];

function writeHash() {
  const h = currentId.value ? `#/${currentId.value}/${tab.value}` : "";
  if (location.hash !== h) history.replaceState(null, "", h || location.pathname);
}

export function selectRepo(id: string, t?: Tab) {
  if (id !== currentId.value) {
    currentId.value = id;
    selectedCommit.value = "";
    selectedFile.value = null;
    commitFile.value = null;
    detailOpen.value = false;
    try {
      localStorage.setItem("gitdeck.last", id);
    } catch {
      /* private mode */
    }
  }
  if (t) tab.value = t;
  sidebarOpen.value = false;
  writeHash();
  sendSub();
}

export function selectTab(t: Tab) {
  tab.value = t;
  detailOpen.value = false;
  writeHash();
}

function parseHash(): { id: string; tab?: Tab } {
  const m = /^#\/([0-9a-f]+)(?:\/(\w+))?/.exec(location.hash);
  if (!m) return { id: "" };
  const t = TABS.find((x) => x === m[2]);
  return { id: m[1], tab: t };
}

// ---- data ------------------------------------------------------------------

export async function loadState() {
  try {
    const s = await api.state();
    workspaces.value = s.workspaces;
    repos.value = s.repos;
    scanning.value = s.scanning;
    layout.value = s.layout ?? {};
    if (s.labelColors?.length) labelColors.value = s.labelColors;
    loaded.value = true;
    connection.value = "ok";
    const known = (id: string) => s.repos.some((r) => r.id === id);
    if (!known(currentId.value)) {
      const hash = parseHash();
      let last = "";
      try {
        last = localStorage.getItem("gitdeck.last") ?? "";
      } catch {
        /* ignore */
      }
      const shown = s.repos.find((r) => !s.layout?.repos?.[r.id]?.hidden);
      const pick = [hash.id, last].find((id) => id && known(id)) ?? shown?.id ?? s.repos[0]?.id ?? "";
      if (pick) selectRepo(pick, hash.id === pick ? hash.tab : undefined);
      else {
        currentId.value = "";
        writeHash();
      }
    }
  } catch (e) {
    if (e instanceof ApiError && e.code === "offline") markDown();
    else if (!(e instanceof ApiError && e.status === 401)) toast("err", (e as Error).message);
  }
}

function patchSummary(id: string, s: Summary) {
  repos.value = repos.value.map((r) => (r.id === id ? { ...r, summary: s } : r));
}

// ---- connection health -----------------------------------------------------
// The banner shows while the daemon is unreachable. While it is down we probe
// it with a growing delay (1s, 2s, 4s, up to 8s) and reload once it answers.

const BEAT_FIRST = 1000;
const BEAT_MAX = 8000;
let beatDelay = BEAT_FIRST;
let beatTimer: number | undefined;

export function markDown() {
  connection.value = "down";
  if (beatTimer === undefined) beatTimer = window.setTimeout(probe, beatDelay);
}

/** Probe now (also the banner's "Retry now"). */
export async function probe() {
  if (beatTimer !== undefined) clearTimeout(beatTimer);
  beatTimer = undefined;
  try {
    await api.session(); // success flips us back through the net handler
  } catch {
    /* still down: the net handler already scheduled the next probe */
  }
  if (connection.value === "down" && beatTimer === undefined) {
    beatDelay = Math.min(BEAT_MAX, beatDelay * 2);
    beatTimer = window.setTimeout(probe, beatDelay);
  }
}

function recovered() {
  const wasDown = connection.value === "down";
  connection.value = "ok";
  beatDelay = BEAT_FIRST;
  if (beatTimer !== undefined) clearTimeout(beatTimer);
  beatTimer = undefined;
  if (!wasDown) return;
  toast("ok", "Back online");
  loadState();
  bumpTick();
  sendSub();
}

setNetHandler((reachable) => {
  if (reachable) {
    if (connection.value === "down") recovered();
  } else if (connection.value !== "down") markDown();
});

// ---- websocket -------------------------------------------------------------

let ws: WebSocket | undefined;
let retry = 0;

function sendSub() {
  if (ws && ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify({ sub: currentId.value }));
}

export function connectWS() {
  const proto = location.protocol === "https:" ? "wss" : "ws";
  ws = new WebSocket(`${proto}://${location.host}/api/ws`);
  ws.onopen = () => {
    const wasDown = retry > 0;
    retry = 0;
    sendSub();
    if (wasDown || connection.value === "down") recovered();
  };
  ws.onmessage = (m) => {
    let ev: { t: string; id?: string; s?: Summary };
    try {
      ev = JSON.parse(m.data);
    } catch {
      return;
    }
    if (ev.t === "repos") loadState();
    else if (ev.t === "summary" && ev.id && ev.s) patchSummary(ev.id, ev.s);
    else if (ev.t === "changed" && ev.id === currentId.value) bumpTick();
  };
  ws.onclose = () => {
    ws = undefined;
    retry++;
    if (retry > 1) markDown();
    setTimeout(connectWS, Math.min(8000, 400 * 2 ** Math.min(retry, 5)));
  };
  ws.onerror = () => ws?.close();
}

// ---- operations ------------------------------------------------------------

export let lastOpError = "";

export async function runOp(op: Op, okText?: string, opts: { quietError?: boolean } = {}): Promise<boolean> {
  const id = currentId.value;
  if (!id) return false;
  busy.value++;
  lastOpError = "";
  try {
    const r = await api.op(id, op);
    if (okText) toast("ok", okText, r.output?.trim() ? r.output.trim().slice(0, 400) : undefined);
    return true;
  } catch (e) {
    const err = e as ApiError;
    lastOpError = err.message;
    if (opts.quietError) return false;
    toast("err", err.message.split("\n")[0].slice(0, 220), err.message.includes("\n") ? err.message.split("\n").slice(1).join("\n").slice(0, 600) : undefined);
    return false;
  } finally {
    busy.value--;
    bumpTick();
  }
}

// ---- boot ------------------------------------------------------------------

export async function boot() {
  setAuthLostHandler(() => {
    session.value = session.value ? { ...session.value, authed: false } : null;
  });
  try {
    session.value = await api.session();
  } catch {
    markDown();
    session.value = { authRequired: false, authed: true, version: "" };
  }
  window.addEventListener("offline", markDown);
  window.addEventListener("online", () => void probe());
  window.addEventListener("hashchange", () => {
    detailOpen.value = false; // back/forward and deep links never reopen the overlay
    const h = parseHash();
    if (h.id && h.id !== currentId.value && repos.value.some((r) => r.id === h.id)) selectRepo(h.id, h.tab);
    else if (h.tab && h.tab !== tab.value) tab.value = h.tab;
  });
  if (session.value?.authed) await start();
}

export async function start() {
  await loadState();
  connectWS();
}

// ---- native bridge (Mac app) -------------------------------------------------

type Bridge = { postMessage(m: unknown): void };
const bridge = (): Bridge | undefined => (window as any).webkit?.messageHandlers?.gitdeck;
export const hasNative = () => !!bridge();

let pendingPick: ((p: string | null) => void) | undefined;
(window as any).__gitdeck = {
  folderPicked(p: string | null) {
    pendingPick?.(p);
    pendingPick = undefined;
  },
};

export function pickFolderNative(): Promise<string | null> {
  return new Promise((resolve) => {
    pendingPick = resolve;
    bridge()?.postMessage({ type: "pickFolder" });
  });
}
