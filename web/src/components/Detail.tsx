import { signal } from "@preact/signals";
import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import * as A from "../actions";
import { api } from "../api";
import { useResource } from "../hooks";
import { WIDE, browseFiles, closeDetails, detailOpen, commitFile, currentId, runOp, selectedCommit, selectedFile, setDetailW, tab, type FileKind } from "../store";
import { detectLang, highlightHunk, type Tok } from "../syntax";
import type { FileDiff, Hunk } from "../types";
import { confirm } from "../ui";
import { copyText, fullDate, plural, splitPath } from "../util";
import { AiReview } from "./Ai";
import { Icon } from "./Icon";
import { ConnectionBanner } from "./Overlays";
import { Splitter } from "./Splitter";

const LINE_CAP = 3000;

/** Syntax coloring in diffs; one switch for all files, remembered between sessions. */
export const syntaxOn = signal(readSyntax());
function readSyntax(): boolean {
  try {
    return localStorage.getItem("gitdeck.syntax") !== "off";
  } catch {
    return true;
  }
}
export function toggleSyntax() {
  syntaxOn.value = !syntaxOn.value;
  try {
    localStorage.setItem("gitdeck.syntax", syntaxOn.value ? "on" : "off");
  } catch {
    /* private mode: the switch just will not persist */
  }
}

export const renderToks = (toks: Tok[]) => toks.map(([c, t], i) => (c ? <span key={i} class={"t-" + c}>{t}</span> : t));

export type DiffSource = { t: "work"; kind: FileKind; path: string } | { t: "commit"; hash: string; path: string; old?: string };

export function PathLabel({ path }: { path: string }) {
  const { dir, name } = splitPath(path);
  return (
    <span class="plabel" title={path}>
      {dir && <span class="dim">{dir}</span>}
      <strong>{name}</strong>
    </span>
  );
}

function HunkView({ h, idx, src, path, limit, lang }: { h: Hunk; idx: number; src: DiffSource; path: string; limit: number; lang: string | null }) {
  let o = h.oldStart;
  let n = h.newStart;
  const canAct = src.t === "work" && (src.kind === "staged" || src.kind === "unstaged");
  const kind = src.t === "work" ? src.kind : "";
  const act = async (op: "stage-hunk" | "unstage-hunk" | "discard-hunk") => {
    if (op === "discard-hunk") {
      const ok = await confirm({ title: "Discard this change?", message: "The lines in this block go back to what is staged. This cannot be undone.", submit: "Discard block" });
      if (!ok) return;
      await runOp({ op, path, hunk: idx, hunkHeader: h.header, confirm: true }, "Block discarded");
    } else await runOp({ op, path, hunk: idx, hunkHeader: h.header }, op === "stage-hunk" ? "Block staged" : "Block unstaged");
  };
  const shown = h.lines.slice(0, limit);
  const colors = useMemo(() => (lang ? highlightHunk(h, lang, shown.length) : null), [h, lang, shown.length]);
  return (
    <div class="hunk">
      <div class="hhead">
        <code>{h.header}</code>
        {canAct && (
          <span class="hact">
            {kind === "unstaged" && (
              <>
                <button class="btn sm" onClick={() => act("stage-hunk")}>
                  Stage block
                </button>
                <button class="btn sm danger" onClick={() => act("discard-hunk")}>
                  Discard block
                </button>
              </>
            )}
            {kind === "staged" && (
              <button class="btn sm" onClick={() => act("unstage-hunk")}>
                Unstage block
              </button>
            )}
          </span>
        )}
      </div>
      <div class="hbody">
        {shown.map((ln, i) => {
          const m = ln[0];
          let a = "",
            b = "",
            cls = "ctx";
          if (m === "+") {
            b = String(n++);
            cls = "add";
          } else if (m === "-") {
            a = String(o++);
            cls = "del";
          } else if (m === "\\") {
            cls = "meta";
          } else {
            a = String(o++);
            b = String(n++);
          }
          return (
            <div key={i} class={"dl " + cls}>
              <span class="ln">{a}</span>
              <span class="ln">{b}</span>
              <span class="lt">{m === "\\" ? ln : colors?.[i]?.length ? renderToks(colors[i]!) : ln.slice(1) || " "}</span>
            </div>
          );
        })}
      </div>
    </div>
  );
}

export function DiffView({ src, onBack }: { src: DiffSource; onBack?: () => void }) {
  const id = currentId.value;
  const [limit, setLimit] = useState(LINE_CAP);
  const key = src.t === "work" ? [src.kind, src.path] : [src.hash, src.path, src.old];
  const res = useResource<FileDiff>(() => (src.t === "work" ? api.workDiff(id, src.kind, src.path) : api.commitDiff(id, src.hash, src.path, src.old)), [id, src.t, ...key], src.t === "work");
  const d = res.data;
  const path = src.path;
  const sample = useMemo(() => (d && !d.binary ? d.hunks.slice(0, 3).flatMap((h) => h.lines.filter((l) => l[0] !== "-").map((l) => l.slice(1))).slice(0, 80) : []), [d]);
  const detected = useMemo(() => (d && !d.binary && !d.raw ? detectLang(path, sample) : null), [d, path, sample]);
  const lang = detected && syntaxOn.value ? detected.id : null;
  let budget = limit;
  const total = d ? d.hunks.reduce((a, h) => a + h.lines.length, 0) : 0;

  return (
    <div class="diff">
      <div class="dhead">
        {onBack && (
          <button class="iconbtn" aria-label="Back" onClick={onBack}>
            <Icon name="back" />
          </button>
        )}
        <PathLabel path={path} />
        {detected && (
          <button class="langchip" aria-pressed={syntaxOn.value} title={syntaxOn.value ? "Syntax colors on. Click to turn off." : "Syntax colors off. Click to turn on."} onClick={toggleSyntax}>
            {detected.name}
          </button>
        )}
        {src.t === "work" && src.kind === "conflict" && (
          <span class="dact">
            <button class="btn sm" onClick={() => runOp({ op: "resolve-ours", path }, "Kept your version and staged it")}>
              Keep ours
            </button>
            <button class="btn sm" onClick={() => runOp({ op: "resolve-theirs", path }, "Took their version and staged it")}>
              Take theirs
            </button>
          </span>
        )}
      </div>
      <div class="dbody">
        {res.loading && !d && <div class="pad dimtxt">Loading diff…</div>}
        {res.error && !d && (
          <div class="pad inlineerr">
            <strong>Could not load this diff.</strong> {res.error}
          </div>
        )}
        {d?.binary && <div class="pad dimtxt">Binary file, no text diff to show.</div>}
        {d && !d.binary && d.raw !== undefined && d.raw !== "" && src.t === "work" && src.kind === "conflict" && (
          <pre class="rawconf">
            {d.raw.split("\n").map((l, i) => (
              <div key={i} class={/^(<{7}|={7}|>{7})/.test(l) ? "cm" : ""}>
                {l || " "}
              </div>
            ))}
          </pre>
        )}
        {d && !d.binary && !d.raw && d.hunks.length === 0 && <div class="pad dimtxt">{src.t === "work" && src.kind === "untracked" ? "This file is empty." : "No changes in this file (mode or whitespace only)."}</div>}
        {d &&
          !d.binary &&
          !d.raw &&
          d.hunks.map((h, i) => {
            if (budget <= 0) return null;
            const lim = budget;
            budget -= h.lines.length;
            return <HunkView key={h.header + i} h={h} idx={i} src={src} path={path} limit={lim} lang={lang} />;
          })}
        {total > limit && (
          <div class="pad">
            <button class="btn" onClick={() => setLimit(limit + LINE_CAP)}>
              Show {Math.min(LINE_CAP, total - limit)} more lines ({total - limit} hidden)
            </button>
          </div>
        )}
        {d?.truncated && <div class="pad dimtxt">This diff is very large and was cut off. Use a terminal for the rest.</div>}
      </div>
    </div>
  );
}

const STATUS: Record<string, string> = { A: "added", M: "modified", D: "deleted", R: "renamed", C: "copied", T: "type changed" };

export function CommitDetail({ hash }: { hash: string }) {
  const id = currentId.value;
  const res = useResource(() => api.commit(id, hash), [id, hash], false);
  const c = res.data;
  if (res.error && !c)
    return (
      <div class="pad inlineerr">
        <strong>Could not read this commit.</strong> {res.error}
      </div>
    );
  if (!c) return <div class="pad dimtxt">Loading commit…</div>;
  const [subject, ...rest] = c.message.split("\n");
  const body = rest.join("\n").trim();
  const adds = c.files.reduce((a, f) => a + f.add, 0);
  const dels = c.files.reduce((a, f) => a + f.del, 0);
  return (
    <div class="cdetail">
      <div class="cmeta">
        <h2>{subject}</h2>
        {body && <pre class="cbody">{body}</pre>}
        <dl>
          <dt>Author</dt>
          <dd>
            {c.author} <span class="dim">{c.email}</span>
          </dd>
          <dt>Date</dt>
          <dd>{fullDate(c.time)}</dd>
          {(c.committer !== c.author || c.commitTime !== c.time) && (
            <>
              <dt>Committed</dt>
              <dd>
                {c.committer}, {fullDate(c.commitTime)}
              </dd>
            </>
          )}
          <dt>Commit</dt>
          <dd>
            <code class="hashfull">{c.hash}</code>
            <button class="iconbtn sm" aria-label="Copy hash" title="Copy hash" onClick={() => copyText(c.hash)}>
              <Icon name="copy" size={13} />
            </button>
          </dd>
          {c.parents.length > 0 && (
            <>
              <dt>{c.parents.length > 1 ? "Parents" : "Parent"}</dt>
              <dd>
                {c.parents.map((p) => (
                  <button key={p} class="linkbtn mono" onClick={() => (selectedCommit.value = p)}>
                    {p.slice(0, 7)}
                  </button>
                ))}
              </dd>
            </>
          )}
        </dl>
        <div class="cactions">
          <button class="btn sm" onClick={() => browseFiles(c.hash)} title="Browse every file as it was in this commit">
            Browse files
          </button>
          <button class="btn sm" onClick={() => A.checkout(c.hash, { detach: true })}>
            Checkout
          </button>
          <button class="btn sm" onClick={() => A.createBranch(c.hash)}>
            New branch
          </button>
          <button class="btn sm" onClick={() => A.cherryPick(c.hash, c.parents.length)}>
            Cherry-pick
          </button>
          <button class="btn sm" onClick={() => A.revert(c.hash, c.parents.length)}>
            Revert
          </button>
        </div>
        <AiReview repoId={id} target={c.hash} />
      </div>
      <div class="cfiles">
        <div class="sechead">
          <span>{plural(c.files.length, "file")} changed</span>
          <span class="stat">
            <span class="plus">+{adds}</span> <span class="minus">−{dels}</span>
          </span>
        </div>
        {c.files.length === 0 && <div class="pad dimtxt">No file changes (empty or merge commit).</div>}
        {c.files.map((f) => (
          <button key={f.path} class="frow" onClick={() => (commitFile.value = { path: f.path, old: f.oldPath })}>
            <span class={"fst s" + f.status[0]} title={STATUS[f.status[0]] ?? f.status}>
              {f.status[0]}
            </span>
            <PathLabel path={f.path} />
            <span class="stat">
              {f.binary ? (
                <span class="dim">binary</span>
              ) : (
                <>
                  <span class="plus">+{f.add}</span> <span class="minus">−{f.del}</span>
                </>
              )}
            </span>
          </button>
        ))}
      </div>
    </div>
  );
}

/**
 * Between 700px and 1279px the pane is an overlay. It starts under the top bar
 * so the repo name, tabs and Fetch/Pull/Push never get covered; this publishes
 * where the bar ends as --detail-top (CSS ignores it on phones, where the pane
 * is a full-screen sheet).
 */
function useTopbarOffset() {
  useEffect(() => {
    const root = document.documentElement;
    const bar = document.querySelector<HTMLElement>(".topbar");
    const set = () => root.style.setProperty("--detail-top", bar ? Math.round(bar.getBoundingClientRect().bottom) + "px" : "0px");
    set();
    window.addEventListener("resize", set);
    const ro = bar && typeof ResizeObserver !== "undefined" ? new ResizeObserver(set) : undefined;
    if (bar) ro?.observe(bar);
    return () => {
      window.removeEventListener("resize", set);
      ro?.disconnect();
      root.style.removeProperty("--detail-top");
    };
  }, []);
}

/** Right-hand pane (third column on wide screens, overlay below 1280px). */
export function Detail() {
  const t = tab.value;
  useTopbarOffset();
  const el = useRef<HTMLElement>(null);
  let body: preact.JSX.Element;
  let title = "Details";
  if (t === "graph" && selectedCommit.value) {
    const cf = commitFile.value;
    if (cf) {
      title = "File changes";
      body = <DiffView key={selectedCommit.value + cf.path} src={{ t: "commit", hash: selectedCommit.value, path: cf.path, old: cf.old }} onBack={() => (commitFile.value = null)} />;
    } else {
      title = "Commit " + selectedCommit.value.slice(0, 7);
      body = <CommitDetail key={selectedCommit.value} hash={selectedCommit.value} />;
    }
  } else if (t === "changes" && selectedFile.value) {
    const f = selectedFile.value;
    title = "Changes";
    body = <DiffView key={f.kind + f.path} src={{ t: "work", kind: f.kind, path: f.path }} />;
  } else {
    body = (
      <div class="empty center">
        <p>{t === "graph" ? "Select a commit to see its files and changes." : t === "changes" ? "Select a file to see what changed." : ""}</p>
      </div>
    );
  }
  return (
    <aside ref={el} class={"detail" + (detailOpen.value ? " open" : "")} aria-label="Details">
      <Splitter
        class="dsplit"
        label="Resize details"
        grow={-1}
        measure={() => el.current?.getBoundingClientRect().width ?? 0}
        min={300}
        max={() => Math.max(300, Math.min(1100, window.innerWidth - (window.matchMedia(WIDE).matches ? 272 + 560 : 40)))}
        onSize={setDetailW}
        onReset={() => setDetailW(0)}
      />
      <div class="dtop">
        <span class="dtitle">{title}</span>
        <button class="iconbtn" aria-label="Close details" title="Close details" onClick={closeDetails}>
          <Icon name="x" />
        </button>
      </div>
      <ConnectionBanner class="in-detail" />
      <div class="dscroll">{body}</div>
    </aside>
  );
}
