import { signal } from "@preact/signals";
import { useState } from "preact/hooks";
import { openClone, openSettings } from "../accounts";
import { api, ApiError } from "../api";
import { dropRepo, editLabel, isCollapsed, moveRepo, orderedRepos, prefOf, setAllCollapsed, setCollapsed, setHidden, setLabel, shownHidden, toggleShowHidden } from "../layout";
import { currentId, hasNative, layout, loadState, pickFolderNative, repos, scanning, selectRepo, session, sidebarOpen, switcherOpen, toast, workspaces } from "../store";
import type { RepoView } from "../types";
import { confirm, openMenuAt, openMenuFor, pickFolderWeb } from "../ui";
import { fuzzy, plural } from "../util";
import { Icon } from "./Icon";

export async function addFolder() {
  const path = hasNative() ? await pickFolderNative() : await pickFolderWeb();
  if (!path) return;
  try {
    let r;
    try {
      r = await api.addWorkspace(path);
    } catch (e) {
      // A bare home folder or the disk root is rarely meant: ask before adding it.
      if (!(e instanceof ApiError) || e.code !== "broad_root") throw e;
      const ok = await confirm({
        title: "Add this whole folder?",
        message: e.message,
        detail: path,
        submit: "Add anyway",
        danger: false,
      });
      if (!ok) return;
      r = await api.addWorkspace(path, true);
    }
    await loadState();
    toast("ok", r.added ? "Folder added" : "That folder is already in the list");
  } catch (e) {
    toast("err", (e as Error).message);
  }
}

export function RepoBadges({ r }: { r: RepoView }) {
  const s = r.summary;
  if (!s.updated) return <span class="badges"><span class="chip skeleton">loading</span></span>;
  if (s.error) return <span class="badges"><span class="chip conflict" title={s.error}>unreadable</span></span>;
  const dirtyTotal = s.staged + s.unstaged + s.untracked;
  const tip = [s.staged && `${s.staged} staged`, s.unstaged && `${s.unstaged} modified`, s.untracked && `${s.untracked} new`].filter(Boolean).join(", ");
  return (
    <span class="badges">
      <span class="chip branch" title={s.upstream ? `${s.branch} tracks ${s.upstream}` : s.branch}>
        <Icon name="branch" size={12} />
        <span class="ct">{s.detached ? "detached HEAD" : s.branch || "no commits yet"}</span>
      </span>
      {s.state && <span class="chip state">{s.state}</span>}
      {s.conflicted > 0 && <span class="chip conflict" title={plural(s.conflicted, "conflicted file")}>!{s.conflicted}</span>}
      {s.ahead > 0 && <span class="chip ahead" title={`${plural(s.ahead, "commit")} to push`}>↑{s.ahead}</span>}
      {s.behind > 0 && <span class="chip behind" title={`${plural(s.behind, "commit")} to pull`}>↓{s.behind}</span>}
      {dirtyTotal > 0 && (
        <span class="chip dirty" title={tip}>
          <span class="dot" />
          {dirtyTotal}
        </span>
      )}
    </span>
  );
}

/** The colored custom tag of a repository (nothing when it has none). */
export function LabelChip({ id }: { id: string }) {
  const p = prefOf(id);
  if (!p.label && !p.color) return null;
  return (
    <span class={"lchip lc-" + (p.color ?? "blue")} title={p.label ? `Label: ${p.label}` : undefined}>
      {p.label || <span class="sr-only">colored label</span>}
    </span>
  );
}

function repoMenuItems(r: RepoView) {
  const p = prefOf(r.id);
  const list = orderedRepos(r.ws).filter((x) => !!shownHidden.value[r.ws] || !prefOf(x.id).hidden || x.id === r.id);
  const at = list.findIndex((x) => x.id === r.id);
  return [
    { label: "Move to top", disabled: at <= 0, onClick: () => moveRepo(r, "top") },
    { label: "Move up", disabled: at <= 0, hint: "Alt ↑", onClick: () => moveRepo(r, "up") },
    { label: "Move down", disabled: at < 0 || at >= list.length - 1, hint: "Alt ↓", onClick: () => moveRepo(r, "down") },
    { sep: true, label: "" },
    { label: p.label || p.color ? "Edit label…" : "Add label…", onClick: () => editLabel(r) },
    ...(p.label || p.color ? [{ label: "Remove label", onClick: () => setLabel(r, "", "") }] : []),
    { sep: true, label: "" },
    p.hidden ? { label: "Show in list again", onClick: () => setHidden(r, false) } : { label: "Hide from list", onClick: () => setHidden(r, true) },
  ];
}

const drag = signal<{ id: string; ws: string } | null>(null);
const over = signal<{ id: string; after: boolean } | null>(null);

function RepoRow({ r, ws }: { r: RepoView; ws: string }) {
  const p = prefOf(r.id);
  const prefix = r.rel !== "." && r.rel.length > r.name.length ? r.rel.slice(0, r.rel.length - r.name.length) : "";
  const o = over.value;
  const cls = ["repowrap", p.color ? "lc-" + p.color : "", p.hidden ? "ishidden" : "", drag.value?.id === r.id ? "dragging" : "", o?.id === r.id ? (o.after ? "drop-after" : "drop-before") : ""].filter(Boolean).join(" ");
  return (
    <div
      class={cls}
      data-repo={r.name}
      draggable={true}
      onDragStart={(e) => {
        drag.value = { id: r.id, ws };
        e.dataTransfer?.setData("text/plain", r.name);
        if (e.dataTransfer) e.dataTransfer.effectAllowed = "move";
      }}
      onDragOver={(e) => {
        const d = drag.value;
        if (!d || d.ws !== ws || d.id === r.id) return;
        e.preventDefault();
        const box = (e.currentTarget as HTMLElement).getBoundingClientRect();
        const after = e.clientY > box.top + box.height / 2;
        if (over.value?.id !== r.id || over.value.after !== after) over.value = { id: r.id, after };
      }}
      onDrop={(e) => {
        e.preventDefault();
        const d = drag.value;
        if (d && d.ws === ws) dropRepo(ws, d.id, r.id, !!over.value?.after);
        drag.value = null;
        over.value = null;
      }}
      onDragEnd={() => {
        drag.value = null;
        over.value = null;
      }}
      onContextMenu={(e) => {
        e.preventDefault();
        openMenuAt(e.clientX, e.clientY, repoMenuItems(r));
      }}
    >
      <button
        class={"repo" + (r.id === currentId.value ? " on" : "")}
        aria-current={r.id === currentId.value ? "true" : undefined}
        onClick={() => selectRepo(r.id)}
        onKeyDown={(e) => {
          if (e.altKey && (e.key === "ArrowUp" || e.key === "ArrowDown")) {
            e.preventDefault();
            const el = e.currentTarget as HTMLElement;
            Promise.resolve(moveRepo(r, e.key === "ArrowUp" ? "up" : "down")).then(() => requestAnimationFrame(() => el.isConnected && document.querySelector<HTMLElement>(`[data-repo="${CSS.escape(r.name)}"] .repo`)?.focus()));
          }
        }}
      >
        <span class="rtop">
          <span class="rname">
            {prefix && <span class="dim">{prefix}</span>}
            <strong>{r.name}</strong>
          </span>
          <LabelChip id={r.id} />
        </span>
        <RepoBadges r={r} />
      </button>
      <button class="iconbtn sm rmore" aria-label={`Options for ${r.name}`} aria-haspopup="menu" title="Hide, move or label" onClick={(e) => openMenuFor(e.currentTarget as Element, repoMenuItems(r))}>
        <Icon name="more" size={15} />
      </button>
    </div>
  );
}

export function Sidebar() {
  const [q, setQ] = useState("");
  const wss = workspaces.value;
  const all = repos.value;
  void layout.value; // re-render when the layout changes
  const matches = (r: RepoView) => !q || fuzzy(r.name, q) >= 0 || fuzzy(r.rel, q) >= 0;
  const hiddenIn = (ws: string) => all.filter((r) => r.ws === ws && prefOf(r.id).hidden).length;

  const removeWs = async (id: string, path: string) => {
    const ok = await confirm({
      title: "Remove this folder?",
      message: `GitDeck stops listing the repositories under ${path}. Nothing is deleted from disk.`,
      submit: "Remove folder",
      danger: false,
    });
    if (!ok) return;
    try {
      await api.removeWorkspace(id);
      await loadState();
      toast("ok", "Folder removed from GitDeck");
    } catch (e) {
      toast("err", (e as Error).message);
    }
  };

  return (
    <aside class={"sidebar" + (sidebarOpen.value ? " open" : "")} aria-label="Repositories">
      <div class="sbhead">
        <div class="brand" aria-label="GitDeck">
          <svg viewBox="0 0 32 32" width="22" height="22" aria-hidden="true">
            <path d="M9 26V6" fill="none" stroke="var(--l0)" stroke-width="2.6" stroke-linecap="round" />
            <path d="M9 22c0-5 13-2 13-7v-2c0-5-13-3-13-7" fill="none" stroke="var(--l1)" stroke-width="2.6" stroke-linecap="round" />
            <circle cx="9" cy="26" r="2.6" fill="var(--l2)" />
            <circle cx="22" cy="15" r="2.6" fill="var(--l1)" />
            <circle cx="9" cy="6" r="3.4" fill="var(--accent)" />
          </svg>
          <span>GitDeck</span>
        </div>
        <div class="sbtools">
          <button class="iconbtn" title="Rescan folders" aria-label="Rescan folders" onClick={() => api.rescan().then(loadState).catch((e) => toast("err", e.message))}>
            <Icon name="refresh" />
          </button>
          <button class="iconbtn" title="Add folder" aria-label="Add folder" onClick={addFolder}>
            <Icon name="plus" />
          </button>
          <button class="iconbtn" title="Clone from GitHub or GitLab" aria-label="Clone a repository" onClick={() => openClone()}>
            <Icon name="cloud" />
          </button>
          <button class="iconbtn" title="Settings (⌘,)" aria-label="Settings" onClick={openSettings}>
            <Icon name="gear" />
          </button>
          <button class="iconbtn only-small" aria-label="Close sidebar" onClick={() => (sidebarOpen.value = false)}>
            <Icon name="x" />
          </button>
        </div>
      </div>

      <button class="switchbtn" onClick={() => (switcherOpen.value = true)} aria-label="Quick switch repository">
        <Icon name="search" />
        <span>Switch repository</span>
        <kbd>⌘K</kbd>
      </button>

      {wss.length > 1 && (
        <div class="sbbulk">
          <button class="linkbtn" onClick={() => setAllCollapsed(true)}>
            Collapse all
          </button>
          <button class="linkbtn" onClick={() => setAllCollapsed(false)}>
            Expand all
          </button>
        </div>
      )}

      {all.length > 8 && (
        <input class="sbfilter" placeholder="Filter list" aria-label="Filter repositories" value={q} onInput={(e) => setQ((e.target as HTMLInputElement).value)} />
      )}

      <nav class="sblist">
        {wss.length === 0 && (
          <div class="empty">
            <p>No folders yet.</p>
            <button class="btn primary" onClick={addFolder}>
              <Icon name="folder" /> Add a folder
            </button>
          </div>
        )}
        {wss.map((w) => {
          const total = all.filter((r) => r.ws === w.id).length;
          const nHidden = hiddenIn(w.id);
          const showHidden = !!shownHidden.value[w.id];
          const folded = isCollapsed(w.id) && !q;
          const rs = orderedRepos(w.id).filter((r) => matches(r) && (showHidden || !prefOf(r.id).hidden));
          const label = w.path.split("/").filter(Boolean).slice(-2).join("/");
          const listId = "ws-" + w.id;
          return (
            <section key={w.id} class={"wsgroup" + (folded ? " folded" : "")} data-ws={label}>
              <header title={w.path}>
                <button class="wstoggle" aria-expanded={!folded} aria-controls={folded ? undefined : listId} aria-label={`${folded ? "Expand" : "Collapse"} ${label || w.path}`} onClick={() => setCollapsed(w.id, !isCollapsed(w.id))}>
                  <span class={"chev" + (folded ? "" : " open")}>
                    <Icon name="chevron" size={14} />
                  </span>
                  <Icon name="folder" size={14} />
                  <span class="wsname">{label || w.path}</span>
                </button>
                <span class="count" title={nHidden ? `${total - nHidden} shown, ${nHidden} hidden` : undefined}>{total - nHidden}</span>
                {nHidden > 0 && (
                  <button
                    class={"iconbtn sm hidbtn" + (showHidden ? " on" : "")}
                    aria-pressed={showHidden}
                    aria-label={`${showHidden ? "Stop showing" : "Show"} ${nHidden} hidden in ${label || w.path}`}
                    title={showHidden ? "Hide the hidden repositories again" : `${nHidden} hidden: click to show them`}
                    onClick={() => toggleShowHidden(w.id)}
                  >
                    <Icon name={showHidden ? "eye" : "eyeoff"} size={14} />
                    <span class="hidn">{nHidden}</span>
                  </button>
                )}
                <button class="iconbtn sm" aria-label={`Remove folder ${w.path}`} title="Remove folder from GitDeck" onClick={() => removeWs(w.id, w.path)}>
                  <Icon name="x" size={13} />
                </button>
              </header>
              {w.missing && <div class="note warn">This folder is missing on disk.</div>}
              {!folded && (
              <div id={listId} class="wslist">
                {rs.map((r) => (
                  <RepoRow key={r.id} r={r} ws={w.id} />
                ))}
                {rs.length === 0 && total === 0 && !w.missing && !scanning.value && <div class="note">No Git repositories found in this folder.</div>}
                {rs.length === 0 && total > 0 && nHidden === total && !showHidden && !q && (
                  <div class="note">
                    All {total} repositories are hidden.{" "}
                    <button class="linkbtn" onClick={() => toggleShowHidden(w.id)}>
                      Show them
                    </button>
                  </div>
                )}
              </div>
              )}
            </section>
          );
        })}
        {scanning.value && <div class="note">Scanning…</div>}
      </nav>

      <footer class="sbfoot">
        <span>
          {plural(all.filter((r) => !prefOf(r.id).hidden).length, "repository", "repositories")}
        </span>
        {session.value?.authRequired && (
          <button
            class="linkbtn"
            onClick={async () => {
              await api.logout();
              location.reload();
            }}
          >
            Sign out
          </button>
        )}
        <span class="dim">{session.value?.version}</span>
      </footer>
    </aside>
  );
}
