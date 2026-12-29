// Sidebar layout: hide, reorder, label and fold repositories per folder.
// The daemon keeps the truth (config.json) so every browser and the Mac app agree;
// the UI updates first and rolls back with a toast if saving fails.
import { signal } from "@preact/signals";
import { api } from "./api";
import { labelColors, layout, loadState, repos, toast, workspaces } from "./store";
import type { LabelColor, Layout, RepoPref, RepoView } from "./types";
import { ask } from "./ui";

export const MAX_LABEL = 24;

export const prefOf = (id: string): RepoPref => layout.value.repos?.[id] ?? {};
export const isCollapsed = (ws: string) => !!layout.value.collapsed?.[ws];

// ---- "show hidden" is a view choice of this browser, kept per folder ----------

const KEY = "gitdeck.showHidden";
function readShown(): Record<string, boolean> {
  try {
    return JSON.parse(localStorage.getItem(KEY) ?? "{}") || {};
  } catch {
    return {};
  }
}
export const shownHidden = signal<Record<string, boolean>>(readShown());
export function toggleShowHidden(ws: string) {
  const next = { ...shownHidden.value, [ws]: !shownHidden.value[ws] };
  if (!next[ws]) delete next[ws];
  shownHidden.value = next;
  try {
    localStorage.setItem(KEY, JSON.stringify(next));
  } catch {
    /* private mode */
  }
}

// ---- ordering --------------------------------------------------------------------

/** Repos of one folder in the owner's order; anything not ordered yet keeps the default order after them. */
export function orderedRepos(ws: string, all: RepoView[] = repos.value): RepoView[] {
  const mine = all.filter((r) => r.ws === ws);
  const order = layout.value.order?.[ws] ?? [];
  if (!order.length) return mine;
  const rank = new Map(order.map((id, i) => [id, i]));
  const idx = new Map(mine.map((r, i) => [r.id, i]));
  return [...mine].sort((a, b) => (rank.get(a.id) ?? 1e6 + idx.get(a.id)!) - (rank.get(b.id) ?? 1e6 + idx.get(b.id)!));
}

export const visibleIn = (ws: string, showHidden: boolean) => orderedRepos(ws).filter((r) => showHidden || !prefOf(r.id).hidden);

// ---- saving -----------------------------------------------------------------------

function patch(fn: (l: Layout) => Layout) {
  layout.value = fn(layout.value);
}

async function save(p: Promise<unknown>) {
  try {
    await p;
  } catch (e) {
    toast("err", (e as Error).message);
    await loadState(); // roll the optimistic change back
  }
}

function setPref(id: string, change: RepoPref, wire: { hidden?: boolean; label?: string; color?: string }) {
  patch((l) => {
    const cur = { ...(l.repos?.[id] ?? {}), ...change };
    const repos = { ...(l.repos ?? {}) };
    if (!cur.hidden && !cur.label && !cur.color) delete repos[id];
    else repos[id] = cur;
    return { ...l, repos };
  });
  return save(api.repoPref(id, wire));
}

export function setHidden(r: RepoView, hidden: boolean) {
  // nothing hidden left in this folder: forget "show hidden" so the next hidden repo really disappears
  if (!hidden && shownHidden.value[r.ws] && repos.value.filter((x) => x.ws === r.ws && prefOf(x.id).hidden).length <= 1) toggleShowHidden(r.ws);
  const p = setPref(r.id, { hidden: hidden || undefined }, { hidden });
  toast("ok", hidden ? `Hid ${r.name}` : `Showing ${r.name} again`, hidden ? "Use the eye button on the folder to bring hidden repositories back." : undefined);
  return p;
}

export function setLabel(r: RepoView, label: string, color: LabelColor | "") {
  const text = label.trim().replace(/\s+/g, " ").slice(0, MAX_LABEL);
  const c = text ? ((color || "blue") as LabelColor) : undefined;
  return setPref(r.id, { label: text || undefined, color: c }, { label: text, color: c ?? "" });
}

export async function editLabel(r: RepoView) {
  const cur = prefOf(r.id);
  const v = await ask({
    title: `Label for ${r.name}`,
    message: "A short colored tag that shows next to the repository in the list.",
    submit: "Save label",
    fields: [
      { name: "label", label: "Text", value: cur.label ?? "", placeholder: "for example: Client work", hint: `Up to ${MAX_LABEL} characters. Leave empty to remove the label.` },
      { name: "color", label: "Color", type: "swatch", value: cur.color ?? "blue", options: labelColors.value.map((c) => ({ value: c, label: c })) },
    ],
  });
  if (!v) return;
  await setLabel(r, String(v.label ?? ""), String(v.color ?? "") as LabelColor);
}

export function setCollapsed(ws: string, on: boolean) {
  patch((l) => {
    const collapsed = { ...(l.collapsed ?? {}) };
    if (on) collapsed[ws] = true;
    else delete collapsed[ws];
    return { ...l, collapsed };
  });
  return save(api.wsLayout(ws, { collapsed: on }));
}

export function setAllCollapsed(on: boolean) {
  return Promise.all(workspaces.value.filter((w) => isCollapsed(w.id) !== on).map((w) => setCollapsed(w.id, on)));
}

function saveOrder(ws: string, ids: string[]) {
  patch((l) => ({ ...l, order: { ...(l.order ?? {}), [ws]: ids } }));
  return save(api.wsLayout(ws, { order: ids }));
}

export type Move = "top" | "up" | "down" | "bottom";

/** Move within what the owner sees now (hidden repos that are not shown keep their own slots). */
export function moveRepo(r: RepoView, how: Move) {
  const ws = r.ws;
  const full = orderedRepos(ws).map((x) => x.id);
  const showHidden = !!shownHidden.value[ws];
  const vis = full.filter((id) => showHidden || !prefOf(id).hidden || id === r.id);
  const at = vis.indexOf(r.id);
  const to = how === "top" ? 0 : how === "bottom" ? vis.length - 1 : how === "up" ? at - 1 : at + 1;
  if (at < 0 || to < 0 || to >= vis.length || to === at) return;
  const next = vis.filter((id) => id !== r.id);
  next.splice(to, 0, r.id);
  // put the reordered visible ids back into the slots visible ids occupied
  const slots = full.map((id, i) => (vis.includes(id) ? i : -1)).filter((i) => i >= 0);
  const merged = [...full];
  slots.forEach((slot, i) => (merged[slot] = next[i]));
  return saveOrder(ws, merged);
}

/** Drag and drop: put `dragId` before or after `targetId` in the same folder. */
export function dropRepo(ws: string, dragId: string, targetId: string, after: boolean) {
  if (dragId === targetId) return;
  const full = orderedRepos(ws).map((x) => x.id);
  if (!full.includes(dragId) || !full.includes(targetId)) return;
  const rest = full.filter((id) => id !== dragId);
  const at = rest.indexOf(targetId) + (after ? 1 : 0);
  rest.splice(at, 0, dragId);
  return saveOrder(ws, rest);
}
