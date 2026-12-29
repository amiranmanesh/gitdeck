import { signal } from "@preact/signals";
import { api, ApiError } from "./api";
import { currentId, toast as runOpToast } from "./store";
import type { AiInfo, AiProvider, AiRequest, AiResult, AiSettings } from "./types";
import { ask, openMenuFor, type MenuItem } from "./ui";

/** The repository whose review context editor is open, or "". */
export const contextFor = signal("");

export const openContext = (repoId: string) => (contextFor.value = repoId);

// ---- providers and settings ------------------------------------------------------

export const aiInfo = signal<AiInfo | null>(null);
export const aiInfoError = signal("");

let loading: Promise<void> | null = null;

/** Loads which CLIs are installed and signed in (cached by the daemon for ~45 s). */
export function loadAi(force = false): Promise<void> {
  if (loading) return loading;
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
      for (const m of p.models) {
        const on = s.provider === p.id && s.model === m.id;
        items.push({ label: (on ? "✓ " : "   ") + m.name, onClick: () => saveSettings({ ...s, provider: p.id, model: m.id }) });
      }
    }
    items.push({ sep: true, label: "" });
  }
  const repo = currentId.value;
  if (repo) items.push({ label: "Review context…", onClick: () => openContext(repo) });
  items.push({ label: "AI settings…", onClick: () => openAiSettings() });
  openMenuFor(el, items);
}

export async function openAiSettings() {
  await loadAi(true);
  const info = aiInfo.value;
  if (!info) {
    runOpToast("err", "Could not read the AI settings", aiInfoError.value);
    return;
  }
  const s = info.settings;
  const options = [{ value: "|", label: "Auto: first ready tool, its default model" }];
  let known = s.provider === "";
  for (const p of info.providers) {
    const tag = ready(p) ? "" : p.installed ? " (not signed in)" : " (not installed)";
    for (const m of p.models) {
      options.push({ value: `${p.id}|${m.id}`, label: `${p.name}${tag} · ${m.name}` });
      if (s.provider === p.id && s.model === m.id) known = true;
    }
  }
  const custom = !known && s.provider ? s.model : "";
  const v = await ask({
    title: "AI settings",
    message: "GitDeck talks to the Claude Code or Codex command line tool that is already signed in on this Mac. No API key is needed. The changes you ask about are sent to the provider you pick, never files like .env or keys. Reviews also send the project's docs (README, AGENTS.md and similar) unless you turn that off under Review context.",
    submit: "Save",
    fields: [
      { name: "pick", label: "Provider and model", type: "select", value: `${s.provider}|${known ? s.model : ""}`, options },
      { name: "custom", label: "Other model name (optional)", type: "text", value: custom, placeholder: "for example claude-opus-5-6", hint: "Overrides the model above for the chosen provider." },
      { name: "lang", label: "Report language", type: "select", value: s.lang, options: [{ value: "en", label: "English" }, { value: "fa", label: "Persian (فارسی), code terms stay in English" }] },
      { name: "style", label: "Commit message style", type: "select", value: s.style, options: [{ value: "auto", label: "Follow this repository's recent commits" }, { value: "conventional", label: "Conventional Commits (feat: fix: ...)" }, { value: "plain", label: "Plain sentence" }] },
    ],
  });
  if (!v) return;
  const [provider, model] = String(v.pick).split("|") as [AiSettings["provider"], string];
  const customModel = String(v.custom ?? "").trim();
  if (customModel && !/^[A-Za-z0-9][A-Za-z0-9._:/-]{0,63}$/.test(customModel)) {
    runOpToast("err", "That model name is not valid", "Use letters, digits and . _ : / - only.");
    return;
  }
  const ok = await saveSettings({ provider, model: customModel && provider ? customModel : model, lang: v.lang as AiSettings["lang"], style: v.style as AiSettings["style"] });
  if (ok) runOpToast("ok", "AI settings saved", modelLabel(aiInfo.value));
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
