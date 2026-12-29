import * as A from "../actions";
import { WIDE, busy, current, detailCollapsed, detailOpen, selectTab, sidebarOpen, tab, toggleDetails, type Tab } from "../store";
import { useMedia } from "../hooks";
import { openMenuFor, type MenuItem } from "../ui";
import { Icon } from "./Icon";

function Split({ icon, label, badge, title, onMain, items, disabled }: { icon: string; label: string; badge?: string; title: string; onMain: () => void; items: () => MenuItem[]; disabled?: boolean }) {
  return (
    <span class="split">
      <button class="btn tool" onClick={onMain} title={title} aria-label={title} disabled={disabled}>
        <Icon name={icon} />
        <span class="tl">{label}</span>
        {badge && <span class="tbadge">{badge}</span>}
      </button>
      <button class="btn tool chev" aria-label={`${label} options`} onClick={(e) => openMenuFor(e.currentTarget as Element, items())}>
        <Icon name="down" size={14} />
      </button>
    </span>
  );
}

async function branchMenu(el: Element) {
  const refs = await A.getRefs();
  if (!refs) return;
  const items: MenuItem[] = [{ label: "New branch…", onClick: () => A.createBranch() }, { sep: true, label: "" }];
  for (const b of refs.branches.slice(0, 40)) items.push({ label: b.current ? `${b.name} (current)` : b.name, disabled: b.current, onClick: () => A.checkout(b.name) });
  if (refs.branches.length > 40) items.push({ label: `…and ${refs.branches.length - 40} more in the Branches tab`, disabled: true });
  openMenuFor(el, items);
}

export function Toolbar() {
  const wide = useMedia(WIDE);
  const r = current.value;
  if (!r) return null;
  const s = r.summary;
  const dirty = s.staged + s.unstaged + s.untracked + s.conflicted;
  const tabs: { id: Tab; label: string; icon: string; badge?: number }[] = [
    { id: "graph", label: "Graph", icon: "graph" },
    { id: "changes", label: "Changes", icon: "list", badge: dirty },
    { id: "branches", label: "Branches", icon: "branch" },
    { id: "files", label: "Files", icon: "file" },
  ];
  const showToggle = tab.value === "graph" || tab.value === "changes";
  const detailsOn = wide ? !detailCollapsed.value : detailOpen.value;
  const onKeyTabs = (e: KeyboardEvent) => {
    const i = tabs.findIndex((t) => t.id === tab.value);
    if (e.key === "ArrowRight") selectTab(tabs[(i + 1) % tabs.length].id);
    else if (e.key === "ArrowLeft") selectTab(tabs[(i + tabs.length - 1) % tabs.length].id);
    else return;
    e.preventDefault();
    requestAnimationFrame(() => (document.querySelector('[role="tab"][aria-selected="true"]') as HTMLElement | null)?.focus());
  };

  return (
    <header class="topbar">
      <div class="trow">
        <button class="iconbtn only-small" aria-label="Open repository list" onClick={() => (sidebarOpen.value = true)}>
          <Icon name="menu" />
        </button>
        <div class="ttitle">
          <strong class="rname" title={r.path}>
            {r.name}
          </strong>
          <button class="chip branch big" onClick={(e) => branchMenu(e.currentTarget as Element)} title="Switch branch" aria-label={`Current branch ${s.branch || "none"}. Switch branch`}>
            <Icon name="branch" size={13} />
            <span class="ct">{s.detached ? "detached HEAD" : s.branch || "no commits yet"}</span>
            <Icon name="down" size={12} />
          </button>
          {s.state && <span class="chip state">{s.state}</span>}
        </div>
        <div class="tools">
          {busy.value > 0 && <span class="spinner" role="status" aria-label="Working" />}
          <Split
            icon="fetch"
            label="Fetch"
            title="Fetch from all remotes"
            onMain={() => A.fetchAll()}
            items={() => [
              { label: "Fetch all remotes", onClick: () => A.fetchAll() },
              { label: "Fetch all and prune", onClick: () => A.fetchAll(true) },
              { label: "Fetch from…", onClick: () => A.netDialog("fetch") },
            ]}
          />
          <Split
            icon="pull"
            label="Pull"
            badge={s.behind ? `↓${s.behind}` : undefined}
            title={s.upstream ? `Pull from ${s.upstream}` : "Pull"}
            onMain={() => A.pull("merge")}
            items={() => [
              { label: "Pull (merge)", onClick: () => A.pull("merge") },
              { label: "Pull (rebase)", onClick: () => A.pull("rebase") },
              { label: "Pull (fast-forward only)", onClick: () => A.pull("ffonly") },
              { label: "Pull from…", onClick: () => A.netDialog("pull") },
            ]}
          />
          <Split
            icon="push"
            label="Push"
            badge={s.ahead ? `↑${s.ahead}` : undefined}
            title={s.upstream ? `Push to ${s.upstream}` : "Push (sets the upstream)"}
            onMain={() => A.push()}
            items={() => [
              { label: "Push", onClick: () => A.push() },
              { label: "Force push (with lease)…", danger: true, onClick: () => A.push(true) },
              { label: "Push to…", onClick: () => A.netDialog("push") },
            ]}
          />
        </div>
      </div>
      <div class="tabsrow">
      <div class="tabs" role="tablist" aria-label="Views" onKeyDown={onKeyTabs}>
        {tabs.map((t) => (
          <button key={t.id} role="tab" aria-selected={tab.value === t.id} tabIndex={tab.value === t.id ? 0 : -1} class={"tab" + (tab.value === t.id ? " on" : "")} onClick={() => selectTab(t.id)}>
            <Icon name={t.icon} size={14} />
            <span>{t.label}</span>
            {t.badge ? <span class="tcount">{t.badge}</span> : null}
          </button>
        ))}
      </div>
        {showToggle && (
          <button class="btn sm detailtoggle" aria-pressed={detailsOn} title={detailsOn ? "Hide the details pane" : "Show the details pane"} onClick={toggleDetails}>
            <Icon name="panel" size={14} />
            <span>Details</span>
          </button>
        )}
      </div>
    </header>
  );
}
