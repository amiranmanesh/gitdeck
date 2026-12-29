import { useState } from "preact/hooks";
import { api } from "../api";
import { currentId, hasNative, loadState, pickFolderNative, repos, scanning, selectRepo, session, sidebarOpen, switcherOpen, toast, workspaces } from "../store";
import type { RepoView } from "../types";
import { confirm, pickFolderWeb } from "../ui";
import { fuzzy, plural } from "../util";
import { Icon } from "./Icon";

export async function addFolder() {
  const path = hasNative() ? await pickFolderNative() : await pickFolderWeb();
  if (!path) return;
  try {
    const r = await api.addWorkspace(path);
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

export function Sidebar() {
  const [q, setQ] = useState("");
  const wss = workspaces.value;
  const all = repos.value;
  const filtered = q ? all.filter((r) => fuzzy(r.name, q) >= 0 || fuzzy(r.rel, q) >= 0) : all;

  const removeWs = async (id: string, path: string) => {
    const ok = await confirm({
      title: "Remove this folder?",
      message: `gitdeck stops listing the repositories under ${path}. Nothing is deleted from disk.`,
      submit: "Remove folder",
      danger: false,
    });
    if (!ok) return;
    try {
      await api.removeWorkspace(id);
      await loadState();
      toast("ok", "Folder removed from gitdeck");
    } catch (e) {
      toast("err", (e as Error).message);
    }
  };

  return (
    <aside class={"sidebar" + (sidebarOpen.value ? " open" : "")} aria-label="Repositories">
      <div class="sbhead">
        <div class="brand" aria-label="gitdeck">
          <svg viewBox="0 0 32 32" width="22" height="22" aria-hidden="true">
            <path d="M9 26V6" fill="none" stroke="var(--l0)" stroke-width="2.6" stroke-linecap="round" />
            <path d="M9 22c0-5 13-2 13-7v-2c0-5-13-3-13-7" fill="none" stroke="var(--l1)" stroke-width="2.6" stroke-linecap="round" />
            <circle cx="9" cy="26" r="2.6" fill="var(--l2)" />
            <circle cx="22" cy="15" r="2.6" fill="var(--l1)" />
            <circle cx="9" cy="6" r="3.4" fill="var(--accent)" />
          </svg>
          <span>gitdeck</span>
        </div>
        <div class="sbtools">
          <button class="iconbtn" title="Rescan folders" aria-label="Rescan folders" onClick={() => api.rescan().then(loadState).catch((e) => toast("err", e.message))}>
            <Icon name="refresh" />
          </button>
          <button class="iconbtn" title="Add folder" aria-label="Add folder" onClick={addFolder}>
            <Icon name="plus" />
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
          const rs = filtered.filter((r) => r.ws === w.id);
          const total = all.filter((r) => r.ws === w.id).length;
          const label = w.path.split("/").filter(Boolean).slice(-2).join("/");
          return (
            <section key={w.id} class="wsgroup">
              <header title={w.path}>
                <Icon name="folder" size={14} />
                <span class="wsname">{label || w.path}</span>
                <span class="count">{total}</span>
                <button class="iconbtn sm" aria-label={`Remove folder ${w.path}`} title="Remove folder from gitdeck" onClick={() => removeWs(w.id, w.path)}>
                  <Icon name="x" size={13} />
                </button>
              </header>
              {w.missing && <div class="note warn">This folder is missing on disk.</div>}
              {rs.map((r) => {
                const prefix = r.rel !== "." && r.rel.length > r.name.length ? r.rel.slice(0, r.rel.length - r.name.length) : "";
                return (
                  <button key={r.id} class={"repo" + (r.id === currentId.value ? " on" : "")} aria-current={r.id === currentId.value ? "true" : undefined} onClick={() => selectRepo(r.id)}>
                    <span class="rname">
                      {prefix && <span class="dim">{prefix}</span>}
                      <strong>{r.name}</strong>
                    </span>
                    <RepoBadges r={r} />
                  </button>
                );
              })}
              {rs.length === 0 && total === 0 && !w.missing && !scanning.value && <div class="note">No Git repositories found in this folder.</div>}
            </section>
          );
        })}
        {scanning.value && <div class="note">Scanning…</div>}
      </nav>

      <footer class="sbfoot">
        <span>
          {plural(all.length, "repository", "repositories")}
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
