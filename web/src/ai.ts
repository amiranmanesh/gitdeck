import { signal } from "@preact/signals";
import { settingsTab } from "./accounts";
import { api, ApiError } from "./api";
import { currentId, toast as runOpToast } from "./store";
import type { AiInfo, AiProvider, AiRequest, AiResult, AiSettings } from "./types";
import { openMenuFor, type MenuItem } from "./ui";

/** The repository whose review context editor is open, or "". */
export const contextFor = signal("");

export const openContext = (repoId: string) => (contextFor.value = repoId);

// ---- providers and settings ------------------------------------------------------

export const aiInfo = signal<AiInfo | null>(null);
export const aiInfoError = signal("");

let loading: Promise<void> | null = null;

/** Loads which AI tools are installed and signed in (cached by the daemon for ~45 s). */
export function loadAi(force = false): Promise<void> {
  // an answer that is already on its way can be older than the change that asks for a new one
  if (loading) return force ? loading.then(() => loading ?? loadAi(true)) : loading;
  if (aiInfo.value && !force) return Promise.resolve();
  loading = api
    .aiProviders(force)
    .then((i) => {
      aiInfo.value = i;
      aiInfoError.value = "";
    })
    .catch((e) => {
      aiInfoError.value = e instanceof ApiError ? e.message : String(e);
    })
    .finally(() => {
      loading = null;
    });
  return loading;
}

export function ready(p: AiProvider) {
  return p.installed && p.loggedIn;
}

/** "Auto", "Claude Code · Opus" ... for the model chip. */
export function modelLabel(info: AiInfo | null): string {
  if (!info) return "AI";
  const s = info.settings;
  if (!s.provider) {
    const first = info.providers.find(ready);
    return first ? `Auto · ${first.name}` : "No AI ready";
  }
  const p = info.providers.find((x) => x.id === s.provider);
  if (!p) return s.provider;
  const m = p.models.find((x) => x.id === s.model);
  return `${p.name} · ${s.model ? (m?.name ?? s.model) : "Default"}`;
}

export async function saveSettings(next: AiSettings): Promise<boolean> {
  try {
    const saved = await api.aiSettings(next);
    if (aiInfo.value) aiInfo.value = { ...aiInfo.value, settings: saved };
    await loadAi(true);
    return true;
  } catch (e) {
    runOpToast("err", "Could not save the AI settings", e instanceof Error ? e.message : String(e));
    return false;
  }
}

/** Menu under the model chip: quick switch of provider and model. */
export async function openModelMenu(el: Element) {
  await loadAi(false);
  const info = aiInfo.value;
  const items: MenuItem[] = [];
  if (info) {
    const s = info.settings;
    items.push({ label: (s.provider === "" ? "✓ " : "") + "Auto (first one that is ready)", onClick: () => saveSettings({ ...s, provider: "", model: "" }) });
    for (const p of info.providers) {
      items.push({ sep: true, label: "" });
      if (!ready(p)) {
        items.push({ label: p.name, disabled: true, hint: p.installed ? "not signed in" : "not installed" });
        continue;
      }
      items.push({ label: p.name, disabled: true, hint: p.version });
      // an ACP agent can offer hundreds of models; the rest is under AI settings
      const shown = p.models.filter((m, i) => !p.acp || i < 6 || (s.provider === p.id && s.model === m.id));
      for (const m of shown) {
        const on = s.provider === p.id && s.model === m.id;
        items.push({ label: (on ? "✓ " : "   ") + m.name, onClick: () => saveSettings({ ...s, provider: p.id, model: m.id }) });
      }
      if (shown.length < p.models.length) items.push({ label: "   More models…", onClick: openAiSettings });
    }
    items.push({ sep: true, label: "" });
  }
  const repo = currentId.value;
  if (repo) items.push({ label: "Review context…", onClick: () => openContext(repo) });
  items.push({ label: "AI settings…", onClick: () => openAiSettings() });
  openMenuFor(el, items);
}

export function openAiSettings() {
  settingsTab.value = "ai";
}

// ---- runs --------------------------------------------------------------------------

export interface AiRun {
  status: "running" | "done" | "error";
  startedAt: number;
  result?: AiResult;
  error?: { message: string; code: string; hint?: string };
  ctl?: AbortController;
}

/** Keyed by `${repoId}|${target}|${mode}` (target is "work" or a commit hash) or `${repoId}|msg`. */
export const aiRuns = signal<Record<string, AiRun>>({});

export const reviewKey = (repoId: string, target: string, mode: string) => `${repoId}|${target}|${mode}`;
export const msgKey = (repoId: string) => `${repoId}|msg`;

function setRun(key: string, run: AiRun | null) {
  const next = { ...aiRuns.value };
  if (run) next[key] = run;
  else delete next[key];
  aiRuns.value = next;
}

export function isRunning(key: string) {
  return aiRuns.value[key]?.status === "running";
}

export async function runAi(repoId: string, key: string, body: AiRequest): Promise<AiResult | null> {
  if (isRunning(key)) return null;
  const ctl = new AbortController();
  setRun(key, { status: "running", startedAt: Date.now(), ctl });
  try {
    const result = await api.ai(repoId, body, ctl.signal);
    setRun(key, { status: "done", startedAt: Date.now(), result });
    return result;
  } catch (e) {
    if (e instanceof ApiError && e.code === "aborted") {
      setRun(key, null);
      return null;
    }
    const err = e instanceof ApiError ? { message: e.message, code: e.code, hint: e.hint } : { message: String(e), code: "unknown" };
    setRun(key, { status: "error", startedAt: Date.now(), error: err });
    if (err.code === "ai_unavailable") void loadAi(true);
    return null;
  }
}

export function cancelAi(key: string) {
  aiRuns.value[key]?.ctl?.abort();
}

export function clearAi(key: string) {
  setRun(key, null);
}
