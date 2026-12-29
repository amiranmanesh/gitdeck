import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import { api } from "../api";
import * as A from "../actions";
import { useMedia } from "../hooks";
import { current, currentId, commitFile, detailOpen, selectedCommit, selectTab, tick } from "../store";
import type { Label, Row, Summary } from "../types";
import { openMenuAt, openMenuFor, type MenuItem } from "../ui";
import { copyText, plural, shortDate } from "../util";
import { Icon } from "./Icon";

const CH = 200; // rows per request
const LANE_W = 14;
const PAD = 9;
const OVERSCAN = 12;

// ---- lanes ---------------------------------------------------------------------

const col = (k: number) => `var(--l${k % 10})`;

function LaneSvg({ row, h, w }: { row: Row; h: number; w: number }) {
  const x = (c: number) => PAD + c * LANE_W;
  const mid = h / 2;
  const nx = x(row.col);
  const paths: preact.JSX.Element[] = [];
  const dash = (d?: boolean) => (d ? "3 3" : undefined);

  (row.thru ?? []).forEach((s, i) =>
    paths.push(<path key={"t" + i} d={`M${x(s.c)} 0V${h}`} stroke={col(s.k)} stroke-dasharray={dash(s.d)} />),
  );
  (row.in ?? []).forEach((s, i) => {
    const d = s.c === row.col ? `M${nx} 0V${mid}` : `M${x(s.c)} 0C${x(s.c)} ${mid * 1.1} ${nx} ${mid * 0.9} ${nx} ${mid}`;
    paths.push(<path key={"i" + i} d={d} stroke={col(s.k)} stroke-dasharray={dash(s.d)} />);
  });
  (row.out ?? []).forEach((s, i) => {
    const d = s.c === row.col ? `M${nx} ${mid}V${h}` : `M${nx} ${mid}C${nx} ${mid + mid * 0.9} ${x(s.c)} ${mid + mid * 0.1} ${x(s.c)} ${h}`;
    paths.push(<path key={"o" + i} d={d} stroke={col(s.k)} stroke-dasharray={dash(s.d)} />);
  });

  const isHead = !!row.refs?.some((l) => l.current);
  const merge = row.parents.length > 1;
  let node: preact.JSX.Element;
  if (row.wip) {
    node = <circle cx={nx} cy={mid} r={5} fill="var(--bg)" stroke="var(--accent)" stroke-width="2" stroke-dasharray="2.5 2" />;
  } else if (merge) {
    node = <circle cx={nx} cy={mid} r={4.5} fill="var(--bg)" stroke={col(row.color)} stroke-width="2.4" />;
  } else {
    node = <circle cx={nx} cy={mid} r={isHead ? 5.5 : 4.2} fill={col(row.color)} stroke={isHead ? "var(--text)" : "var(--bg)"} stroke-width={isHead ? 2 : 1.5} />;
  }

  return (
    <svg class="lanes" width={w} height={h} viewBox={`0 0 ${w} ${h}`} aria-hidden="true">
      <g fill="none" stroke-width="2" stroke-linecap="round">
        {paths}
      </g>
      {node}
    </svg>
  );
}

// ---- labels --------------------------------------------------------------------

interface Chip {
  name: string;
  kind: "branch" | "remote" | "tag" | "head";
  current?: boolean;
  remote?: string; // remote also has this branch
}

function chipsFor(labels: Label[] | undefined): Chip[] {
  if (!labels?.length) return [];
  const locals = new Map<string, Chip>();
  const out: Chip[] = [];
  for (const l of labels) {
    if (l.kind === "branch") {
      const c: Chip = { name: l.name, kind: "branch", current: l.current };
      locals.set(l.name, c);
      out.push(c);
    }
  }
  for (const l of labels) {
    if (l.kind === "remote") {
      const i = l.name.indexOf("/");
      const local = locals.get(l.name.slice(i + 1));
      if (local && !local.remote) local.remote = l.name.slice(0, i);
      else out.push({ name: l.name, kind: "remote" });
    } else if (l.kind === "tag") out.push({ name: l.name, kind: "tag" });
    else if (l.kind === "head") out.push({ name: "HEAD", kind: "head", current: true });
  }
  return out.sort((a, b) => Number(!!b.current) - Number(!!a.current));
}

function Chips({ row }: { row: Row }) {
  const chips = useMemo(() => chipsFor(row.refs), [row]);
  if (!chips.length) return null;
  const shown = chips.slice(0, 3);
  const rest = chips.slice(3);
  return (
    <span class="refs">
      {shown.map((c) => (
        <span key={c.kind + c.name} class={`ref ${c.kind}${c.current ? " cur" : ""}`} style={{ "--c": col(row.color) }} title={c.remote ? `${c.name} (also on ${c.remote})` : c.name}>
          {c.kind === "tag" && <Icon name="tag" size={11} />}
          <span class="rn">{c.name}</span>
          {c.remote && <Icon name="cloud" size={11} />}
        </span>
      ))}
      {rest.length > 0 && (
        <span class="ref more" title={rest.map((c) => c.name).join(", ")}>
          +{rest.length}
        </span>
      )}
    </span>
  );
}

// ---- context menu ----------------------------------------------------------------

function commitItems(row: Row, cur: Summary | undefined): MenuItem[] {
  const h = row.hash;
  const labels = row.refs ?? [];
  const locals = labels.filter((l) => l.kind === "branch");
  const remotes = labels.filter((l) => l.kind === "remote");
  const tags = labels.filter((l) => l.kind === "tag");
  const isHead = labels.some((l) => l.current);
  const here = cur?.branch || "HEAD";
  const items: MenuItem[] = [];

  for (const l of locals) if (!l.current) items.push({ label: `Checkout ${l.name}`, onClick: () => A.checkout(l.name) });
  for (const r of remotes) {
    const local = r.name.slice(r.name.indexOf("/") + 1);
    if (!locals.some((l) => l.name === local)) items.push({ label: `Checkout ${r.name} as local branch`, onClick: () => A.checkout(r.name, { track: true }) });
  }
  items.push({ label: "Checkout this commit (detached)", disabled: isHead, onClick: () => A.checkout(h, { detach: true }) });
  items.push({ sep: true, label: "" });
  items.push({ label: "Create branch here…", onClick: () => A.createBranch(h) });
  items.push({ label: "Create tag here…", onClick: () => A.createTag(h) });
  items.push({ sep: true, label: "" });
  for (const l of locals) {
    if (l.current) continue;
    items.push({ label: `Merge ${l.name} into ${here}…`, onClick: () => A.merge(l.name) });
    items.push({ label: `Rebase ${here} onto ${l.name}…`, onClick: () => A.rebase(l.name) });
  }
  if (!isHead) {
    items.push({ label: "Merge this commit into current…", onClick: () => A.merge(h, A.short(h)) });
    items.push({ label: "Cherry-pick this commit", onClick: () => A.cherryPick(h, row.parents.length) });
  }
  items.push({ label: "Revert this commit", onClick: () => A.revert(h, row.parents.length) });
  if (!isHead) {
    items.push({ sep: true, label: "" });
    items.push({ label: `Reset ${here} here (soft)…`, onClick: () => A.reset(h, "soft") });
    items.push({ label: `Reset ${here} here (mixed)…`, onClick: () => A.reset(h, "mixed") });
    items.push({ label: `Reset ${here} here (hard)…`, danger: true, onClick: () => A.reset(h, "hard") });
  }
  items.push({ sep: true, label: "" });
  items.push({ label: "Copy hash", hint: A.short(h), onClick: () => copyText(h) });
  items.push({ label: "Copy message", onClick: () => copyText(row.subject) });
  for (const l of locals) if (!l.current) items.push({ label: `Delete branch ${l.name}…`, danger: true, onClick: () => A.deleteBranch(l.name) });
  for (const t of tags) items.push({ label: `Delete tag ${t.name}…`, danger: true, onClick: () => A.deleteTag(t.name) });
  return items;
}

// ---- the list ----------------------------------------------------------------------

interface Store {
  id: string;
  key: string;
  wip: boolean;
  total: number;
  chunks: Map<number, Row[]>;
  prev: Map<number, Row[]>;
  pending: Set<number>;
  maxW: number;
}

function useRowH() {
  const big = useMedia("(pointer: coarse), (max-width: 639px)");
  return big ? 36 : 28;
}

export function GraphView() {
  const id = currentId.value;
  const t = tick.value;
  const cur = current.value?.summary;
  const rowH = useRowH();
  const [ver, setVer] = useState(0);
  const [box, setBox] = useState({ w: 800, h: 600 });
  const [top, setTop] = useState(0);
  const [err, setErr] = useState("");
  const scroller = useRef<HTMLDivElement>(null);
  const st = useRef<Store>({ id, key: "", wip: false, total: 0, chunks: new Map(), prev: new Map(), pending: new Set(), maxW: 1 });
  if (st.current.id !== id) st.current = { id, key: "", wip: false, total: 0, chunks: new Map(), prev: new Map(), pending: new Set(), maxW: 1 };
  const s = st.current;

  useLayoutEffect(() => {
    const el = scroller.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setBox({ w: el.clientWidth, h: el.clientHeight }));
    ro.observe(el);
    setBox({ w: el.clientWidth, h: el.clientHeight });
    return () => ro.disconnect();
  }, []);

  const load = (ci: number) => {
    if (s.pending.has(ci)) return;
    s.pending.add(ci);
    const first = ci === 0;
    api
      .graph(id, ci * CH, CH, first ? undefined : s.wip)
      .then((p) => {
        if (st.current !== s) return;
        if (p.key !== s.key) {
          // refs or wip state changed: restart, keep the old rows on screen until replaced
          s.prev = s.chunks.size ? s.chunks : s.prev;
          s.chunks = new Map();
          s.key = p.key;
          s.wip = p.wip;
          s.maxW = 1;
        }
        s.total = p.total;
        s.chunks.set(ci, p.rows);
        for (const r of p.rows) if (r.width > s.maxW) s.maxW = r.width;
        setErr("");
        setVer((v) => v + 1);
      })
      .catch((e: Error) => setErr(e.message))
      .finally(() => s.pending.delete(ci));
  };

  // live refresh: reload the first chunk, it carries the key
  useEffect(() => {
    load(0);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [id, t]);

  const first = Math.max(0, Math.floor(top / rowH) - OVERSCAN);
  const last = Math.min(Math.max(s.total, 1) - 1, Math.ceil((top + box.h) / rowH) + OVERSCAN);

  useEffect(() => {
    if (!s.key) return;
    for (let ci = Math.floor(first / CH); ci <= Math.floor(last / CH); ci++) if (!s.chunks.has(ci)) load(ci);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [ver, first, last, id]);

  const getRow = (i: number): Row | undefined => s.chunks.get(Math.floor(i / CH))?.[i % CH] ?? s.prev.get(Math.floor(i / CH))?.[i % CH];

  const narrow = box.w < 640;
  const maxLanes = narrow ? 5 : 16;
  const lanes = Math.min(Math.max(s.maxW, 2), maxLanes);
  const gw = PAD * 2 + (lanes - 1) * LANE_W;

  const select = (r: Row) => {
    if (r.wip) {
      selectTab("changes");
      return;
    }
    selectedCommit.value = r.hash;
    commitFile.value = null;
    detailOpen.value = true;
  };

  const onKey = (e: KeyboardEvent) => {
    if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
    e.preventDefault();
    let idx = -1;
    for (const [ci, rows] of s.chunks) {
      const k = rows.findIndex((r) => r.hash === selectedCommit.value);
      if (k >= 0) idx = ci * CH + k;
    }
    const next = Math.max(0, Math.min(s.total - 1, idx + (e.key === "ArrowDown" ? 1 : -1)));
    const r = getRow(next);
    if (r && !r.wip) {
      selectedCommit.value = r.hash;
      commitFile.value = null;
    }
    const el = scroller.current;
    if (el) {
      const y = next * rowH;
      if (y < el.scrollTop) el.scrollTop = y;
      else if (y + rowH > el.scrollTop + el.clientHeight) el.scrollTop = y + rowH - el.clientHeight;
    }
  };

  const rows: preact.JSX.Element[] = [];
  if (s.total > 0) {
    for (let i = first; i <= last; i++) {
      const r = getRow(i);
      const style = { transform: `translateY(${i * rowH}px)`, height: `${rowH}px` };
      if (!r) {
        rows.push(
          <div key={"s" + i} class="grow sk" style={style}>
            <span class="lanecell" style={{ width: gw }} />
            <span class="gmsg">
              <span class="skbar" style={{ width: `${30 + ((i * 37) % 40)}%` }} />
            </span>
          </div>,
        );
        continue;
      }
      const sel = !r.wip && r.hash === selectedCommit.value;
      rows.push(
        <div
          key={r.hash}
          class={"grow" + (sel ? " on" : "") + (r.wip ? " wip" : "")}
          style={style}
          role="row"
          aria-selected={sel}
          onClick={() => select(r)}
          onContextMenu={(e) => {
            if (r.wip) return;
            e.preventDefault();
            openMenuAt(e.clientX, e.clientY, commitItems(r, cur));
          }}
        >
          <span class="lanecell" style={{ width: gw }}>
            <LaneSvg row={r} h={rowH} w={gw} />
          </span>
          <span class="gmsg">
            {r.wip ? (
              <>
                <span class="wiptitle">Uncommitted changes</span>
                {cur && (
                  <span class="wipcounts">
                    {[cur.staged && `${cur.staged} staged`, cur.unstaged && `${cur.unstaged} modified`, cur.untracked && `${cur.untracked} new`, cur.conflicted && `${cur.conflicted} conflicted`].filter(Boolean).join(", ")}
                  </span>
                )}
              </>
            ) : (
              <>
                <Chips row={r} />
                <span class="subject" title={r.subject}>
                  {r.subject}
                </span>
              </>
            )}
          </span>
          {!r.wip && (
            <>
              <span class="gauthor" title={r.author}>
                {r.author}
              </span>
              <span class="gdate">{shortDate(r.time)}</span>
              <span class="ghash">{r.hash.slice(0, 7)}</span>
              <button
                class="rowmore"
                aria-label="Commit actions"
                onClick={(e) => {
                  e.stopPropagation();
                  openMenuFor(e.currentTarget as Element, commitItems(r, cur));
                }}
              >
                <Icon name="more" size={15} />
              </button>
            </>
          )}
        </div>,
      );
    }
  }

  const loadingFirst = !s.key && !err;
  return (
    <div class="graph" style={{ "--row-h": `${rowH}px` }}>
      <div class="gheader" aria-hidden="true">
        <span style={{ width: gw }}>Graph</span>
        <span class="gmsg">Description</span>
        <span class="gauthor">Author</span>
        <span class="gdate">Date</span>
        <span class="ghash">Commit</span>
        <span class="rowmore" />
      </div>
      <div class="gscroll" ref={scroller} tabIndex={0} role="grid" aria-label={`Commit graph, ${plural(Math.max(0, s.total - (s.wip ? 1 : 0)), "commit")}`} onScroll={(e) => setTop((e.currentTarget as HTMLElement).scrollTop)} onKeyDown={onKey}>
        <div class="gspacer" style={{ height: `${s.total * rowH}px` }}>
          {rows}
        </div>
        {loadingFirst && <div class="gnote">Reading history…</div>}
        {s.key && s.total === 0 && (
          <div class="gnote">
            <strong>No commits yet.</strong>
            <span>Stage some files in Changes and make the first commit.</span>
          </div>
        )}
        {err && !s.key && (
          <div class="gnote err">
            <strong>Could not read the history.</strong>
            <span>{err}</span>
          </div>
        )}
      </div>
    </div>
  );
}
