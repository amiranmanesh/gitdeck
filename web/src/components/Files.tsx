import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import * as A from "../actions";
import { api } from "../api";
import { useResource } from "../hooks";
import { current, currentId, filePath, filesOpen, filesRev, selectedCommit, setTreeW, toggleFolder, treeW } from "../store";
import { detectLang, highlightHunk } from "../syntax";
import type { Hunk, TreeEntry } from "../types";
import { openMenuFor, type MenuItem } from "../ui";
import { copyText, plural } from "../util";
import { PathLabel, renderToks, syntaxOn, toggleSyntax } from "./Detail";
import { Icon } from "./Icon";
import { Splitter } from "./Splitter";

const LINE_CAP = 3000;

function bytes(n: number): string {
  if (n < 1024) return n + " B";
  if (n < 1024 * 1024) return (n < 10240 ? (n / 1024).toFixed(1) : Math.round(n / 1024)) + " KB";
  return (n / 1048576).toFixed(1) + " MB";
}

const isHash = (s: string) => /^[0-9a-f]{40}$/.test(s);
const revName = (rev: string) => (isHash(rev) ? rev.slice(0, 7) : rev);

// ---- revision picker -------------------------------------------------------------

async function revMenu(el: Element) {
  const refs = await A.getRefs();
  if (!refs) return;
  const on = filesRev.value;
  const pick = (rev: string) => () => {
    filesRev.value = rev;
    filePath.value = "";
    filesOpen.value = new Set();
  };
  const mark = (rev: string, label: string): MenuItem => ({ label: rev === on ? label + "  ✓" : label, onClick: pick(rev) });
  const items: MenuItem[] = [mark("HEAD", `HEAD (${refs.detached ? "detached" : refs.head || "no commits"})`)];
  const sel = selectedCommit.value;
  if (sel) items.push(mark(sel, `Selected commit ${sel.slice(0, 7)}`));
  if (refs.branches.length) items.push({ sep: true, label: "" });
  for (const b of refs.branches.slice(0, 30)) items.push(mark(b.name, b.name));
  const remotes = refs.remotes.filter((b) => !b.name.endsWith("/HEAD")).slice(0, 15);
  if (remotes.length) items.push({ sep: true, label: "" });
  for (const b of remotes) items.push(mark(b.name, b.name));
  if (refs.tags.length) items.push({ sep: true, label: "" });
  for (const t of refs.tags.slice(0, 20)) items.push(mark(t.name, t.name));
  if (!isHash(on) && on !== "HEAD" && !items.some((i) => i.label.startsWith(on))) items.unshift(mark(on, on));
  if (isHash(on) && on !== sel) items.splice(1, 0, mark(on, `Commit ${on.slice(0, 7)}`));
  openMenuFor(el, items);
}

// ---- folder tree -----------------------------------------------------------------

function Row({ e, depth, open, selected, onClick }: { e: TreeEntry; depth: number; open: boolean; selected: boolean; onClick: () => void }) {
  const dir = e.type === "dir";
  return (
    <button
      class={"trw" + (selected ? " on" : "") + (dir ? " isdir" : "")}
      role="treeitem"
      aria-level={depth + 1}
      aria-expanded={dir ? open : undefined}
      aria-selected={dir ? undefined : selected}
      data-path={e.path}
      tabIndex={-1}
      style={{ paddingLeft: 8 + depth * 14 + "px" }}
      title={e.path}
      onClick={onClick}
    >
      <span class={"tchev" + (open ? " open" : "")}>{dir ? <Icon name="chevron" size={12} /> : null}</span>
      <Icon name={dir ? "folder" : "file"} size={14} />
      <span class="tname">{e.name}</span>
      {e.type === "submodule" && <span class="tmeta">submodule</span>}
      {e.type === "link" && <span class="tmeta">link</span>}
      {e.type === "file" && e.size !== undefined && <span class="tmeta">{bytes(e.size)}</span>}
    </button>
  );
}

function Dir({ path, depth }: { path: string; depth: number }) {
  const id = currentId.value;
  const rev = filesRev.value;
  const res = useResource(() => api.tree(id, rev, path), [id, rev, path], rev === "HEAD");
  const open = filesOpen.value;
  const sel = filePath.value;
  if (res.error && !res.data)
    return (
      <div class="pad inlineerr" style={{ paddingLeft: 8 + depth * 14 + "px" }}>
        {res.error}
      </div>
    );
  if (!res.data) return <div class="tload dimtxt" style={{ paddingLeft: 8 + depth * 14 + "px" }}>Loading…</div>;
  if (res.data.unborn) return <div class="empty small">No commits yet, so there are no files to browse.</div>;
  if (res.data.entries.length === 0) return <div class="tload dimtxt" style={{ paddingLeft: 8 + depth * 14 + "px" }}>{depth === 0 ? "This revision has no files." : "Empty folder"}</div>;
  return (
    <>
      {res.data.entries.map((e) => (
        <div key={e.path} role="none">
          <Row
            e={e}
            depth={depth}
            open={open.has(e.path)}
            selected={e.path === sel}
            onClick={() => {
              if (e.type === "dir") toggleFolder(e.path);
              else if (e.type !== "submodule") filePath.value = e.path;
            }}
          />
          {e.type === "dir" && open.has(e.path) && (
            <div role="group">
              <Dir path={e.path} depth={depth + 1} />
            </div>
          )}
        </div>
      ))}
    </>
  );
}

function onTreeKey(e: KeyboardEvent) {
  const items = Array.from((e.currentTarget as HTMLElement).querySelectorAll<HTMLElement>('[role="treeitem"]'));
  const i = items.indexOf(document.activeElement as HTMLElement);
  if (i < 0) return;
  const cur = items[i];
  const isDir = cur.getAttribute("aria-expanded") !== null;
  const opened = cur.getAttribute("aria-expanded") === "true";
  const path = cur.dataset.path ?? "";
  let to: HTMLElement | undefined;
  if (e.key === "ArrowDown") to = items[i + 1];
  else if (e.key === "ArrowUp") to = items[i - 1];
  else if (e.key === "Home") to = items[0];
  else if (e.key === "End") to = items[items.length - 1];
  else if (e.key === "ArrowRight" && isDir) {
    if (!opened) toggleFolder(path);
    else to = items[i + 1];
  } else if (e.key === "ArrowLeft") {
    if (isDir && opened) toggleFolder(path);
    else {
      const lvl = Number(cur.getAttribute("aria-level"));
      for (let k = i - 1; k >= 0; k--) if (Number(items[k].getAttribute("aria-level")) < lvl) {
        to = items[k];
        break;
      }
    }
  } else return;
  e.preventDefault();
  to?.focus();
}

// ---- name filter -----------------------------------------------------------------

function FilterResults({ q }: { q: string }) {
  const id = currentId.value;
  const rev = filesRev.value;
  const res = useResource(() => api.fileList(id, rev), [id, rev], false);
  const terms = q.toLowerCase().split(/\s+/).filter(Boolean);
  const hits = useMemo(() => (res.data ? res.data.files.filter((f) => { const l = f.toLowerCase(); return terms.every((t) => l.includes(t)); }) : []), [res.data, q]);
  if (res.error && !res.data) return <div class="pad inlineerr">{res.error}</div>;
  if (!res.data) return <div class="tload dimtxt">Searching…</div>;
  if (hits.length === 0) return <div class="empty small">No file name contains “{q}”.</div>;
  const reveal = (p: string) => {
    const parts = p.split("/").slice(0, -1);
    const n = new Set(filesOpen.value);
    parts.forEach((_, k) => n.add(parts.slice(0, k + 1).join("/")));
    filesOpen.value = n;
    filePath.value = p;
  };
  return (
    <div role="group" aria-label="Matching files">
      {hits.slice(0, 200).map((p) => (
        <button key={p} class={"trw hit" + (p === filePath.value ? " on" : "")} onClick={() => reveal(p)} title={p}>
          <Icon name="file" size={14} />
          <PathLabel path={p} />
        </button>
      ))}
      {hits.length > 200 && <div class="tload dimtxt">{hits.length - 200} more. Type more letters to narrow it down.</div>}
      {res.data.more && <div class="tload dimtxt">Very large repository: only the first files are searched.</div>}
    </div>
  );
}

// ---- file viewer -----------------------------------------------------------------

function FileViewer({ rev, path, onBack }: { rev: string; path: string; onBack?: () => void }) {
  const id = currentId.value;
  const res = useResource(() => api.file(id, rev, path), [id, rev, path], rev === "HEAD");
  const [limit, setLimit] = useState(LINE_CAP);
  useEffect(() => setLimit(LINE_CAP), [path, rev]);
  const f = res.data;
  const lines = useMemo(() => {
    if (!f || f.binary || f.content === undefined) return [];
    const l = f.content.split("\n");
    if (l.length > 1 && l[l.length - 1] === "") l.pop();
    return f.content === "" ? [] : l;
  }, [f]);
  const detected = useMemo(() => (f && !f.binary ? detectLang(path, lines.slice(0, 80)) : null), [f, path, lines]);
  const lang = detected && syntaxOn.value ? detected.id : null;
  const colors = useMemo(() => {
    if (!lang || lines.length === 0) return null;
    const h: Hunk = { header: "", oldStart: 1, newStart: 1, lines: lines.slice(0, limit).map((l) => " " + l) };
    return highlightHunk(h, lang, h.lines.length);
  }, [lang, lines, limit]);

  return (
    <div class="fview-in">
      <div class="dhead fvhead">
        {onBack && (
          <button class="iconbtn" aria-label="Back to the file list" onClick={onBack}>
            <Icon name="back" />
          </button>
        )}
        <PathLabel path={path} />
        {detected && (
          <button class="langchip" aria-pressed={syntaxOn.value} title={syntaxOn.value ? "Syntax colors on. Click to turn off." : "Syntax colors off. Click to turn on."} onClick={toggleSyntax}>
            {detected.name}
          </button>
        )}
        <span class="fvmeta dim">
          {f ? (f.binary ? bytes(f.size) : `${plural(lines.length, "line")} · ${bytes(f.size)}`) : ""}
          {" · "}
          {revName(rev)}
        </span>
        <button class="iconbtn sm" aria-label="Copy path" title="Copy path" onClick={() => copyText(path)}>
          <Icon name="copy" size={13} />
        </button>
        {f && !f.binary && f.content && !f.truncated && (
          <button class="btn sm" onClick={() => copyText(f.content ?? "")}>
            Copy file
          </button>
        )}
      </div>
      <div class="fvbody" tabIndex={0} aria-label={"Contents of " + path}>
        {res.loading && !f && <div class="pad dimtxt">Loading file…</div>}
        {res.error && !f && (
          <div class="pad inlineerr">
            <strong>Could not open this file.</strong> {res.error}
          </div>
        )}
        {f?.image && (
          <div class="fvimg">
            <img src={f.image} alt={path} />
          </div>
        )}
        {f?.binary && !f.image && <div class="pad dimtxt">Binary file ({bytes(f.size)}), there is no text to show.</div>}
        {f && !f.binary && lines.length === 0 && <div class="pad dimtxt">This file is empty.</div>}
        {f && !f.binary && lines.length > 0 && (
          <div class="fcode">
            {lines.slice(0, limit).map((ln, i) => (
              <div key={i} class="dl ctx">
                <span class="ln">{i + 1}</span>
                <span class="lt">{colors?.[i]?.length ? renderToks(colors[i]!) : ln || " "}</span>
              </div>
            ))}
          </div>
        )}
        {lines.length > limit && (
          <div class="pad">
            <button class="btn" onClick={() => setLimit(limit + LINE_CAP)}>
              Show {Math.min(LINE_CAP, lines.length - limit)} more lines ({lines.length - limit} hidden)
            </button>
          </div>
        )}
        {f?.truncated && <div class="pad dimtxt">This file is large ({bytes(f.size)}), so only the first megabyte is shown.</div>}
      </div>
    </div>
  );
}

// ---- the tab ---------------------------------------------------------------------

export function Files() {
  const r = current.value;
  const rev = filesRev.value;
  const sel = filePath.value;
  const [q, setQ] = useState("");
  const tree = useRef<HTMLDivElement>(null);
  const body = useRef<HTMLDivElement>(null);
  const w = treeW.value;
  if (!r) return null;
  const head = rev === "HEAD";
  return (
    <div class="files">
      <div class="fbar">
        <button class="chip branch big" onClick={(e) => revMenu(e.currentTarget as Element)} title="Choose the branch, tag or commit to browse" aria-label={`Browsing ${head ? "HEAD" : revName(rev)}. Change revision`}>
          <Icon name={isHash(rev) ? "commit" : "branch"} size={13} />
          <span class="ct">{head ? `HEAD · ${r.summary.detached ? "detached" : r.summary.branch || "no commits"}` : revName(rev)}</span>
          <Icon name="down" size={12} />
        </button>
        <label class="ffilter">
          <Icon name="search" size={14} />
          <input type="search" placeholder="Find a file by name" aria-label="Find a file by name" value={q} onInput={(e) => setQ((e.target as HTMLInputElement).value)} />
        </label>
        {!head && (
          <button class="linkbtn" onClick={() => (filesRev.value = "HEAD")}>
            Back to HEAD
          </button>
        )}
      </div>
      <div ref={body} class={"fbody" + (sel ? " has-file" : "")} style={w ? { "--tree-w": w + "px" } : undefined}>
        <div ref={tree} class="ftree">
          <div class="tscroll" role={q.trim() ? undefined : "tree"} aria-label="Files" onKeyDown={onTreeKey}>
            {q.trim() ? <FilterResults q={q.trim()} /> : <Dir path="" depth={0} />}
          </div>
          <Splitter
            class="tsplit"
            label="Resize the file list"
            grow={1}
            measure={() => tree.current?.getBoundingClientRect().width ?? 0}
            min={160}
            max={() => Math.max(200, (body.current?.getBoundingClientRect().width ?? 800) - 280)}
            onSize={setTreeW}
            onReset={() => setTreeW(0)}
          />
        </div>
        <section class="fview" aria-label="File contents">
          {sel ? (
            <FileViewer key={rev + "\0" + sel} rev={rev} path={sel} onBack={() => (filePath.value = "")} />
          ) : (
            <div class="empty center">
              <Icon name="file" size={28} />
              <p>Pick a file on the left to read it with syntax colors.</p>
              <p class="dimtxt">Browsing {head ? "the current state of this branch" : `“${revName(rev)}”`}. Use the arrow keys in the list.</p>
            </div>
          )}
        </section>
      </div>
    </div>
  );
}
