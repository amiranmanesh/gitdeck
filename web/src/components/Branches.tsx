import { useState } from "preact/hooks";
import * as A from "../actions";
import { api } from "../api";
import { useResource } from "../hooks";
import { current, currentId, detailOpen, selectedCommit, selectTab } from "../store";
import type { Branch, Refs } from "../types";
import { openMenuFor, type MenuItem } from "../ui";
import { ago, copyText, fuzzy } from "../util";
import { Icon } from "./Icon";

function viewCommit(hash: string) {
  selectedCommit.value = hash;
  selectTab("graph");
  detailOpen.value = true;
}

function MoreBtn({ items }: { items: () => MenuItem[] }) {
  return (
    <button class="iconbtn sm" aria-label="More actions" onClick={(e) => openMenuFor(e.currentTarget as Element, items())}>
      <Icon name="more" size={15} />
    </button>
  );
}

function BranchRow({ b, remote }: { b: Branch; remote?: boolean }) {
  const here = current.value?.summary.branch || "HEAD";
  const localName = remote ? b.name.slice(b.name.indexOf("/") + 1) : b.name;
  const remoteName = remote ? b.name.slice(0, b.name.indexOf("/")) : "";
  const items = (): MenuItem[] => {
    const m: MenuItem[] = [];
    if (!b.current) m.push({ label: remote ? "Checkout as local branch" : "Checkout", onClick: () => (remote ? A.checkout(b.name, { track: true }) : A.checkout(b.name)) });
    m.push({ label: "Create branch from here…", onClick: () => A.createBranch(b.name, b.name) });
    if (!b.current) {
      m.push({ sep: true, label: "" });
      m.push({ label: `Merge into ${here}…`, onClick: () => A.merge(b.name) });
      m.push({ label: `Rebase ${here} onto it…`, onClick: () => A.rebase(b.name) });
    }
    m.push({ sep: true, label: "" });
    m.push({ label: "Show commit", onClick: () => viewCommit(b.hash) });
    m.push({ label: "Copy name", onClick: () => copyText(b.name) });
    if (!remote) {
      m.push({ label: "Rename…", onClick: () => A.renameBranch(b.name) });
      if (!b.current) m.push({ label: "Delete…", danger: true, onClick: () => A.deleteBranch(b.name) });
    } else m.push({ label: "Delete on remote…", danger: true, onClick: () => A.deleteRemoteBranch(remoteName, localName) });
    return m;
  };
  return (
    <div class={"brow" + (b.current ? " cur" : "")}>
      <button class="bmain" onClick={() => (b.current ? viewCommit(b.hash) : remote ? A.checkout(b.name, { track: true }) : A.checkout(b.name))} title={b.current ? "Current branch" : remote ? "Checkout as local branch" : "Checkout"}>
        <span class="bname">
          {b.current && <Icon name="check" size={13} />}
          <strong>{b.name}</strong>
          {b.upstream && !remote && <span class="dim up">→ {b.upstream}{b.gone ? " (gone)" : ""}</span>}
        </span>
        <span class="bsub">
          {b.subject} <span class="dim">· {ago(b.time)}</span>
        </span>
      </button>
      <span class="bbadges">
        {b.ahead > 0 && <span class="chip ahead">↑{b.ahead}</span>}
        {b.behind > 0 && <span class="chip behind">↓{b.behind}</span>}
      </span>
      <MoreBtn items={items} />
    </div>
  );
}

function Group({ icon, title, count, children, action }: { icon: string; title: string; count: number; children: preact.ComponentChildren; action?: preact.ComponentChildren }) {
  const [open, setOpen] = useState(true);
  return (
    <section class="bgroup">
      <div class="sechead">
        <button class="gtoggle" onClick={() => setOpen(!open)} aria-expanded={open}>
          <span class={"chev" + (open ? " open" : "")}>
            <Icon name="chevron" size={13} />
          </span>
          <Icon name={icon} size={14} />
          <span>{title}</span>
          <span class="count">{count}</span>
        </button>
        <span class="secact">{action}</span>
      </div>
      {open && children}
    </section>
  );
}

function List({ refs, q }: { refs: Refs; q: string }) {
  const f = <T extends { name: string }>(xs: T[]) => (q ? xs.filter((x) => fuzzy(x.name, q) >= 0) : xs);
  const branches = f(refs.branches);
  const remotes = f(refs.remotes);
  const tags = f(refs.tags);
  const stashes = q ? refs.stashes.filter((s) => fuzzy(s.message, q) >= 0) : refs.stashes;
  return (
    <>
      <Group
        icon="branch"
        title="Local branches"
        count={branches.length}
        action={
          <button class="linkbtn" onClick={() => A.createBranch()}>
            New branch
          </button>
        }
      >
        {branches.map((b) => (
          <BranchRow key={b.name} b={b} />
        ))}
        {branches.length === 0 && <div class="note">{q ? "No match." : refs.detached ? "HEAD is detached and there are no local branches." : "No branches yet. Make the first commit."}</div>}
      </Group>
      <Group icon="cloud" title="Remote branches" count={remotes.length}>
        {remotes.map((b) => (
          <BranchRow key={b.name} b={b} remote />
        ))}
        {remotes.length === 0 && <div class="note">{q ? "No match." : refs.remoteNames.length ? "Nothing fetched yet. Use Fetch." : "No remote is configured for this repository."}</div>}
      </Group>
      <Group
        icon="tag"
        title="Tags"
        count={tags.length}
        action={
          <button class="linkbtn" onClick={() => A.createTag()}>
            New tag
          </button>
        }
      >
        {tags.map((t) => (
          <div class="brow" key={t.name}>
            <button class="bmain" onClick={() => viewCommit(t.hash)}>
              <span class="bname">
                <strong>{t.name}</strong>
                {t.annotated && <span class="dim up">annotated</span>}
              </span>
              <span class="bsub dim">{ago(t.time)}</span>
            </button>
            <MoreBtn
              items={() => [
                { label: "Show commit", onClick: () => viewCommit(t.hash) },
                { label: "Checkout (detached)", onClick: () => A.checkout(t.name, { detach: true }) },
                { label: "Create branch from here…", onClick: () => A.createBranch(t.name, t.name) },
                { label: "Push to remote…", onClick: () => A.pushTag(t.name, refs.remoteNames) },
                { label: "Copy name", onClick: () => copyText(t.name) },
                { sep: true, label: "" },
                { label: "Delete…", danger: true, onClick: () => A.deleteTag(t.name) },
              ]}
            />
          </div>
        ))}
        {tags.length === 0 && <div class="note">{q ? "No match." : "No tags."}</div>}
      </Group>
      <Group
        icon="stash"
        title="Stashes"
        count={stashes.length}
        action={
          <button class="linkbtn" onClick={() => A.stashPush()}>
            Stash changes
          </button>
        }
      >
        {stashes.map((s) => (
          <div class="brow" key={s.index}>
            <button class="bmain" onClick={() => A.stashApply(s.index)} title="Apply stash">
              <span class="bname">
                <strong>{s.message || `stash@{${s.index}}`}</strong>
              </span>
              <span class="bsub dim">stash@{"{" + s.index + "}"} · {ago(s.time)}</span>
            </button>
            <MoreBtn
              items={() => [
                { label: "Apply", onClick: () => A.stashApply(s.index) },
                { label: "Pop (apply and remove)", onClick: () => A.stashPop(s.index) },
                { sep: true, label: "" },
                { label: "Drop…", danger: true, onClick: () => A.stashDrop(s.index) },
              ]}
            />
          </div>
        ))}
        {stashes.length === 0 && <div class="note">{q ? "No match." : "Nothing stashed."}</div>}
      </Group>
    </>
  );
}

export function Branches() {
  const id = currentId.value;
  const res = useResource(() => api.refs(id), [id]);
  const [q, setQ] = useState("");
  if (res.error && !res.data)
    return (
      <div class="empty center">
        <p class="inlineerr">
          <strong>Could not read branches.</strong> {res.error}
        </p>
      </div>
    );
  if (!res.data) return <div class="empty center"><p class="dimtxt">Reading branches…</p></div>;
  return (
    <div class="branches">
      <div class="bfilter">
        <Icon name="search" size={14} />
        <input placeholder="Filter branches, tags and stashes" aria-label="Filter refs" value={q} onInput={(e) => setQ((e.target as HTMLInputElement).value)} />
      </div>
      <List refs={res.data} q={q} />
    </div>
  );
}
