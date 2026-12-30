import { useEffect, useRef, useState } from "preact/hooks";
import { clone, cloneFrom, cloning, connections, hostOf, problem } from "../accounts";
import { api } from "../api";
import { toast, workspaces } from "../store";
import type { RemoteRepo } from "../types";
import { ago } from "../util";
import { Problem } from "./Accounts";
import { Icon } from "./Icon";
import { Modal } from "./Modal";
import { addFolder } from "./Sidebar";

export function CloneWindow() {
  if (cloneFrom.value === null) return null;
  return <CloneBody />;
}

function CloneBody() {
  const list = connections.value ?? [];
  const [conn, setConn] = useState(cloneFrom.value || list[0]?.id || "");
  const [q, setQ] = useState("");
  const [page, setPage] = useState(1);
  const [found, setFound] = useState<RemoteRepo[] | null>(null);
  const [more, setMore] = useState(false);
  const [pick, setPick] = useState<RemoteRepo | null>(null);
  const [ws, setWs] = useState(workspaces.value[0]?.id ?? "");
  const [folder, setFolder] = useState("");
  const [err, setErr] = useState<{ message: string; hint?: string } | null>(null);
  const close = () => (cloneFrom.value = null);
  const shown = useRef(true);
  useEffect(() => () => void (shown.current = false), []);

  useEffect(() => {
    let live = true;
    if (page === 1) setFound(null);
    const t = setTimeout(
      async () => {
        try {
          const r = await api.connectionRepos(conn, q.trim(), page);
          if (!live) return;
          setFound((old) => (page > 1 && old ? [...old, ...r.repos] : r.repos));
          setMore(r.more);
          setErr(null);
        } catch (e) {
          if (!live) return;
          setFound((old) => old ?? []);
          setMore(false);
          setErr(problem(e));
        }
      },
      q ? 350 : 0,
    );
    return () => {
      live = false;
      clearTimeout(t);
    };
  }, [conn, q, page]);

  // a folder added from here becomes the choice
  useEffect(() => {
    if (!workspaces.value.some((w) => w.id === ws)) setWs(workspaces.value[0]?.id ?? "");
  }, [workspaces.value]);

  const choose = (r: RemoteRepo) => {
    setPick(r);
    setFolder(r.name.replace(/^[.-]+/, "") || "repo");
    setErr(null);
  };
  const go = async () => {
    if (!pick) return;
    setErr(null);
    const failed = await clone(conn, pick, ws, folder.trim());
    if (!shown.current) {
      if (failed) toast("err", `Could not clone ${pick.name}`, failed);
    } else if (failed) setErr({ message: failed });
    else close();
  };
  const running = cloning.value;

  return (
    <Modal title="Clone a repository" class="settings" onClose={close}>
      {running ? (
        <div class="aimbody setbody">
          <div class="aiprog" role="status">
            <span class="spinner" aria-hidden="true" />
            <span>Cloning {running.repo}…</span>
          </div>
          {running.progress && <p class="dimtxt mono cloneprog">{running.progress}</p>}
          <p class="dimtxt">You can close this window. The clone continues.</p>
        </div>
      ) : pick ? (
        <form
          class="aimbody setbody setform"
          onSubmit={(e) => {
            e.preventDefault();
            void go();
          }}
        >
          <p>
            <strong>{pick.fullName}</strong>
          </p>
          {workspaces.value.length === 0 ? (
            <>
              <p class="dimtxt">Add a folder to GitDeck first. The clone goes inside it.</p>
              <button type="button" class="btn" onClick={addFolder}>
                <Icon name="folder" /> Add a folder
              </button>
            </>
          ) : (
            <>
              <label class="field">
                <span class="flabel">Inside this folder</span>
                <select value={ws} onChange={(e) => setWs((e.target as HTMLSelectElement).value)}>
                  {workspaces.value.map((w) => (
                    <option key={w.id} value={w.id}>
                      {w.path}
                    </option>
                  ))}
                </select>
              </label>
              <label class="field">
                <span class="flabel">Name of the new folder</span>
                <input type="text" value={folder} autocomplete="off" spellcheck={false} onInput={(e) => setFolder((e.target as HTMLInputElement).value)} />
              </label>
            </>
          )}
          <Problem p={err} />
          <div class="dactions">
            <button type="button" class="btn" onClick={() => setPick(null)}>
              Back
            </button>
            <button type="submit" class="btn primary" disabled={!ws || !folder.trim()}>
              Clone
            </button>
          </div>
        </form>
      ) : (
        <>
          <div class="clonebar">
            {list.length > 1 && (
              <label class="field">
                <span class="flabel">Account</span>
                <select
                  value={conn}
                  onChange={(e) => {
                    setPage(1);
                    setConn((e.target as HTMLSelectElement).value);
                  }}
                >
                  {list.map((c) => (
                    <option key={c.id} value={c.id}>
                      {c.login} on {hostOf(c.url)}
                    </option>
                  ))}
                </select>
              </label>
            )}
            <label class="field">
              <span class="flabel">Find a repository</span>
              <input
                type="text"
                value={q}
                autocomplete="off"
                spellcheck={false}
                onInput={(e) => {
                  setPage(1);
                  setQ((e.target as HTMLInputElement).value);
                }}
              />
            </label>
          </div>
          <Problem p={err} />
          <div class="aimbody" aria-busy={found === null}>
            {found === null ? (
              <p class="dimtxt">Loading repositories…</p>
            ) : found.length === 0 ? (
              !err && <p class="dimtxt">{q ? `No repository matches "${q}".` : "This account has no repositories yet."}</p>
            ) : (
              <ul class="setlist" aria-label="Repositories">
                {found.map((r) => (
                  <li key={r.fullName}>
                    <button class="clonerow" onClick={() => choose(r)}>
                      <span class="setmain">
                        <strong>{r.fullName}</strong>
                        {r.about && <span class="dimtxt cloneabout">{r.about}</span>}
                      </span>
                      <span class="dimtxt clonemeta">{[r.private && "private", r.archived && "archived", r.updated && ago(Date.parse(r.updated) / 1000)].filter(Boolean).join(", ")}</span>
                    </button>
                  </li>
                ))}
              </ul>
            )}
            {more && found && (
              <button class="btn sm clonemore" onClick={() => setPage(page + 1)}>
                Show more
              </button>
            )}
          </div>
        </>
      )}
    </Modal>
  );
}
