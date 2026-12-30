import { useEffect } from "preact/hooks";
import { cloneFrom, openSettings, settingsTab } from "../accounts";
import { useMedia } from "../hooks";
import { WIDE, connection, current, detailCollapsed, detailOpen, detailW, loaded, repos, scanning, session, sidebarOpen, switcherOpen, tab, workspaces } from "../store";
import { dialog, folderPicker, menu } from "../ui";
import { AiModal, aiModal } from "./Ai";
import { ContextEditor } from "./ContextEditor";
import { contextFor } from "../ai";
import { Branches } from "./Branches";
import { Changes } from "./Changes";
import { CloneWindow } from "./Clone";
import { Detail } from "./Detail";
import { Files } from "./Files";
import { GraphView } from "./GraphView";
import { Icon } from "./Icon";
import { Login } from "./Login";
import { ConnectionBanner, Dialog, FolderPicker, MenuLayer, Switcher, Toasts } from "./Overlays";
import { Settings } from "./Settings";
import { addFolder, Sidebar } from "./Sidebar";
import { Toolbar } from "./Toolbar";

function Welcome() {
  const none = workspaces.value.length === 0;
  return (
    <div class="welcome">
      <svg viewBox="0 0 120 80" width="120" height="80" aria-hidden="true">
        <path d="M36 70V10" fill="none" stroke="var(--l0)" stroke-width="4" stroke-linecap="round" />
        <path d="M36 58c0-14 40-6 40-20v-6c0-14-40-8-40-22" fill="none" stroke="var(--l1)" stroke-width="4" stroke-linecap="round" />
        <circle cx="36" cy="70" r="7" fill="var(--l2)" />
        <circle cx="76" cy="35" r="7" fill="var(--l1)" />
        <circle cx="36" cy="10" r="9" fill="var(--accent)" />
      </svg>
      {!loaded.value ? (
        <p class="dimtxt">Loading…</p>
      ) : none ? (
        <>
          <h1>Pick a folder with your projects</h1>
          <p class="dimtxt">GitDeck finds every Git repository inside it, nested ones too, and keeps their graph, changes and branches one click apart.</p>
          <button class="btn primary" onClick={addFolder}>
            <Icon name="folder" /> Add a folder
          </button>
        </>
      ) : scanning.value ? (
        <p class="dimtxt">Looking for repositories…</p>
      ) : repos.value.length === 0 ? (
        <>
          <h1>No repositories in these folders</h1>
          <p class="dimtxt">Add another folder, or run git init inside a project and rescan.</p>
          <button class="btn primary" onClick={addFolder}>
            <Icon name="folder" /> Add a folder
          </button>
        </>
      ) : (
        <>
          <h1>Choose a repository</h1>
          <p class="dimtxt">Pick one from the list, or press ⌘K to search.</p>
          <button class="btn" onClick={() => (switcherOpen.value = true)}>
            Switch repository
          </button>
        </>
      )}
    </div>
  );
}

export function App() {
  const sess = session.value;
  const wide = useMedia(WIDE);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        switcherOpen.value = !switcherOpen.value;
      } else if ((e.metaKey || e.ctrlKey) && e.key === ",") {
        e.preventDefault();
        openSettings();
      } else if (e.key === "Escape" && !aiModal.value && !contextFor.value && !settingsTab.value && cloneFrom.value === null && !dialog.value && !menu.value && !folderPicker.value && !switcherOpen.value) {
        if (detailOpen.value) detailOpen.value = false;
        else if (sidebarOpen.value) sidebarOpen.value = false;
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  const r = current.value;
  useEffect(() => {
    document.title = r ? `${r.name} · GitDeck` : "GitDeck";
  }, [r?.name]);

  if (!sess) return <div class="boot">Starting GitDeck…</div>;
  if (sess.authRequired && !sess.authed) return <Login />;

  const t = tab.value;
  const hasDetail = !!r && (t === "graph" || t === "changes");
  const folded = wide && detailCollapsed.value; // wide screens: the user folded the column away
  const w = detailW.value;
  return (
    <div class={"app" + (hasDetail && !folded ? " withdetail" : "")} style={w ? { "--detail-w": w + "px" } : undefined}>
      <Sidebar />
      {sidebarOpen.value && <div class="drawerscrim" onClick={() => (sidebarOpen.value = false)} />}
      <main class="main">
        {connection.value === "down" && <ConnectionBanner />}
        {r ? (
          <>
            <Toolbar />
            <div class="content">
              {t === "graph" && <GraphView key={r.id} />}
              {t === "changes" && <Changes key={r.id} />}
              {t === "branches" && <Branches key={r.id} />}
              {t === "files" && <Files key={r.id} />}
            </div>
          </>
        ) : (
          <Welcome />
        )}
      </main>
      {hasDetail && !folded && <Detail />}
      {hasDetail && detailOpen.value && <div class="detailscrim" onClick={() => (detailOpen.value = false)} />}
      <AiModal />
      <ContextEditor />
      <Settings />
      <CloneWindow />
      <Dialog />
      <MenuLayer />
      <Switcher />
      <FolderPicker />
      <Toasts />
    </div>
  );
}
