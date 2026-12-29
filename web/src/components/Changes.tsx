import { signal } from "@preact/signals";
import { useState } from "preact/hooks";
import * as A from "../actions";
import { aiRuns, cancelAi, clearAi, msgKey, openContext, runAi } from "../ai";
import { api } from "../api";
import { useResource } from "../hooks";
import { currentId, detailOpen, runOp, selectedFile, toast, type FileKind } from "../store";
import type { Entry, Status } from "../types";
import { confirm, openMenuFor } from "../ui";
import { plural, splitPath } from "../util";
import { ModelChip, openReview } from "./Ai";
import { Icon } from "./Icon";

// commit message drafts survive tab and repo switches
const drafts = signal<Record<string, string>>({});
const amends = signal<Record<string, boolean>>({});

const STATE_TEXT: Record<string, string> = {
  merge: "Merge in progress",
  rebase: "Rebase in progress",
  "cherry-pick": "Cherry-pick in progress",
  revert: "Revert in progress",
  bisect: "Bisect in progress",
};

function letter(kind: FileKind, e: Entry): string {
  if (kind === "untracked") return "?";
  if (kind === "conflict") return "!";
  const c = kind === "staged" ? e.x : e.y;
  return c && c !== " " && c !== "." ? c : "M";
}

function FileRow({ kind, e }: { kind: FileKind; e: Entry }) {
  const sel = selectedFile.value;
  const on = sel?.kind === kind && sel.path === e.path;
  const { dir, name } = splitPath(e.path);
  const open = () => {
    selectedFile.value = { kind, path: e.path };
    detailOpen.value = true;
  };
  const stage = () => runOp({ op: "stage", paths: [e.path] });
  const unstage = () => runOp({ op: "unstage", paths: [e.path] });
  const discard = async () => {
    const untracked = kind === "untracked";
    const ok = await confirm({
      title: untracked ? `Delete ${name}?` : `Discard changes to ${name}?`,
      message: untracked ? "This file is not tracked by Git. It is removed from disk and cannot be restored." : "Your edits in this file are lost. This cannot be undone.",
      submit: untracked ? "Delete file" : "Discard changes",
    });
    if (!ok) return;
    await runOp(untracked ? { op: "discard", untrackedPaths: [e.path], confirm: true } : { op: "discard", paths: [e.path], confirm: true }, untracked ? "File deleted" : "Changes discarded");
  };
  return (
    <div class={"frow" + (on ? " on" : "")} role="button" tabIndex={0} onClick={open} onKeyDown={(ev) => (ev.key === "Enter" || ev.key === " ") && (ev.preventDefault(), open())}>
      <span class={"fst s" + letter(kind, e)} title={kind}>
        {letter(kind, e)}
      </span>
      <span class="plabel" title={e.orig ? `${e.orig} → ${e.path}` : e.path}>
        {dir && <span class="dim">{dir}</span>}
        <strong>{name}</strong>
      </span>
      <span class="facts" onClick={(ev) => ev.stopPropagation()}>
        {kind === "staged" && (
          <button class="iconbtn sm" aria-label={`Unstage ${e.path}`} title="Unstage" onClick={unstage}>
            <Icon name="x" size={14} />
          </button>
        )}
        {(kind === "unstaged" || kind === "untracked") && (
          <>
            <button class="iconbtn sm" aria-label={`Discard ${e.path}`} title={kind === "untracked" ? "Delete file" : "Discard changes"} onClick={discard}>
              <Icon name="undo" size={14} />
            </button>
            <button class="iconbtn sm" aria-label={`Stage ${e.path}`} title="Stage" onClick={stage}>
              <Icon name="plus" size={14} />
            </button>
          </>
        )}
        {kind === "conflict" && (
          <button class="iconbtn sm" aria-label={`Mark ${e.path} resolved`} title="Mark resolved (stage)" onClick={stage}>
            <Icon name="check" size={14} />
          </button>
        )}
      </span>
    </div>
  );
}

function Section({ title, count, children, actions }: { title: string; count: number; children: preact.ComponentChildren; actions?: preact.ComponentChildren }) {
  return (
    <section class="csec">
      <div class="sechead">
        <span>
          {title} <span class="count">{count}</span>
        </span>
        <span class="secact">{actions}</span>
      </div>
      {children}
    </section>
  );
}

function StateBanner({ st }: { st: Status }) {
  if (!st.state) return null;
  const left = st.conflicted.length;
  const skippable = st.state === "rebase" || st.state === "cherry-pick" || st.state === "revert";
  const abort = async () => {
    const ok = await confirm({ title: `Abort the ${st.state}?`, message: "Git goes back to how things were before it started. Conflict resolutions you made are lost.", submit: `Abort ${st.state}` });
    if (ok) await A.sequence("abort", `${st.state} aborted`);
  };
  return (
    <div class="statebanner" role="status">
      <Icon name="warn" />
      <div class="sbtext">
        <strong>{STATE_TEXT[st.state] ?? st.state}</strong>
        <span>{left > 0 ? `${plural(left, "file")} still ${left === 1 ? "has" : "have"} conflicts. Fix them, mark each as resolved, then continue.` : "All conflicts are resolved. Continue to finish."}</span>
      </div>
      <div class="sbact">
        <button class="btn primary sm" disabled={left > 0} onClick={() => A.sequence("continue", "Continued")}>
          Continue
        </button>
        {skippable && (
          <button class="btn sm" onClick={() => A.sequence("skip", "Skipped")}>
            Skip
          </button>
        )}
        <button class="btn sm danger" onClick={abort}>
          Abort
        </button>
      </div>
    </div>
  );
}

function CommitBox({ st }: { st: Status }) {
  const id = currentId.value;
  const msg = drafts.value[id] ?? "";
  const amend = !!amends.value[id];
  const [busy, setBusy] = useState(false);
  const staged = st.staged.length;
  const can = !busy && st.conflicted.length === 0 && (amend || (staged > 0 && msg.trim() !== ""));
  const setMsg = (v: string) => (drafts.value = { ...drafts.value, [id]: v });

  const toggleAmend = async (on: boolean) => {
    amends.value = { ...amends.value, [id]: on };
    if (on && !msg.trim()) {
      try {
        const c = await api.commit(id, "HEAD");
        setMsg(c.message.trim());
      } catch {
        /* no commits yet: the server reports it on commit */
      }
    }
  };

  const submit = async () => {
    if (!can) return;
    setBusy(true);
    const ok = await runOp({ op: "commit", message: msg, amend }, amend ? "Commit amended" : "Committed");
    setBusy(false);
    if (ok) {
      setMsg("");
      amends.value = { ...amends.value, [id]: false };
    }
  };

  const mk = msgKey(id);
  const writing = aiRuns.value[mk]?.status === "running";
  const writeErr = aiRuns.value[mk]?.status === "error" ? aiRuns.value[mk].error : undefined;
  const total = staged + st.unstaged.length + st.untracked.length;
  const write = async () => {
    if (writing) return;
    if (msg.trim() && !amend) {
      const ok = await confirm({ title: "Replace the message you wrote?", message: "The AI will write a new message from your changes and replace the text in the box.", submit: "Replace", danger: false });
      if (!ok) return;
    }
    const r = await runAi(id, mk, { task: "commit-message" });
    if (r) {
      setMsg(r.text);
      clearAi(mk);
      toast("ok", `Message written by ${r.provider}`, `${r.model} · ${Math.round(r.ms / 1000)}s · from ${r.source === "staged" ? "the staged files" : "all changes"}`);
    }
  };
  const reviewMenu = (el: Element) =>
    openMenuFor(el, [
      { label: "Quick summary", hint: "short", onClick: () => openReview(id, "work", "brief", "Review of uncommitted changes") },
      { label: "Full report", hint: "detailed", onClick: () => openReview(id, "work", "full", "Review of uncommitted changes") },
      { sep: true, label: "" },
      { label: "Review context…", onClick: () => openContext(id) },
    ]);

  const hint = st.conflicted.length
    ? "Resolve the conflicts first."
    : amend
      ? "Amends the last commit with the staged files."
      : staged === 0
        ? "Stage files to commit them."
        : msg.trim() === ""
          ? "Write a message."
          : "";

  return (
    <div class="commitbox">
      <textarea
        aria-label="Commit message"
        placeholder={amend ? "Message (empty keeps the old one)" : "Commit message"}
        rows={3}
        value={msg}
        onInput={(e) => setMsg((e.target as HTMLTextAreaElement).value)}
        onKeyDown={(e) => {
          if ((e.metaKey || e.ctrlKey) && e.key === "Enter") {
            e.preventDefault();
            submit();
          }
        }}
      />
      <div class="cbrow aibar">
        <button class="btn sm" disabled={total === 0 && !writing} onClick={writing ? () => cancelAi(mk) : write} title="Let the AI write the message from your changes">
          {writing ? <span class="spinner sm" aria-hidden="true" /> : <Icon name="sparkle" size={13} />}
          {writing ? "Writing… Cancel" : "Write message"}
        </button>
        <button class="btn sm" disabled={total === 0} onClick={(e) => reviewMenu(e.currentTarget as Element)} title="Summary and risks of your uncommitted changes">
          Review changes <Icon name="down" size={12} />
        </button>
        <ModelChip />
      </div>
      {writeErr && (
        <p class="inlineerr small" role="alert">
          <strong>Could not write the message.</strong> {writeErr.message} {writeErr.hint}
        </p>
      )}
      <div class="cbrow">
        <label class="check">
          <input type="checkbox" aria-label="Amend last commit" checked={amend} onChange={(e) => toggleAmend((e.target as HTMLInputElement).checked)} />
          <span>Amend last commit</span>
        </label>
        <button class="linkbtn" onClick={() => A.stashPush()}>
          Stash all
        </button>
      </div>
      <div class="cbrow">
        <span class="hint">{hint}</span>
        <button class="btn primary" disabled={!can} onClick={submit}>
          {amend ? "Amend commit" : staged > 0 ? `Commit ${plural(staged, "file")}` : "Commit"}
        </button>
      </div>
    </div>
  );
}

export function Changes() {
  const id = currentId.value;
  const res = useResource(() => api.status(id), [id]);
  const st = res.data;
  if (res.error && !st)
    return (
      <div class="empty center">
        <p class="inlineerr">
          <strong>Could not read the working tree.</strong> {res.error}
        </p>
      </div>
    );
  if (!st) return <div class="empty center"><p class="dimtxt">Reading changes…</p></div>;

  const total = st.staged.length + st.unstaged.length + st.untracked.length + st.conflicted.length;
  const discardAll = async () => {
    const ok = await confirm({ title: `Discard all changes to ${plural(st.unstaged.length, "file")}?`, message: "Your edits in tracked files are lost. Untracked files stay. This cannot be undone.", submit: "Discard all" });
    if (ok) await runOp({ op: "discard", paths: st.unstaged.map((e) => e.path), confirm: true }, "Changes discarded");
  };

  return (
    <div class="changes">
      <div class="clist">
        <StateBanner st={st} />
        {total === 0 && !st.state && (
          <div class="empty center">
            <Icon name="check" size={22} />
            <p>
              <strong>Working tree clean.</strong>
            </p>
            <p class="dimtxt">Edit a file in your editor and it shows up here.</p>
          </div>
        )}
        {st.conflicted.length > 0 && (
          <Section title="Conflicts" count={st.conflicted.length}>
            {st.conflicted.map((e) => (
              <FileRow key={"c" + e.path} kind="conflict" e={e} />
            ))}
          </Section>
        )}
        {st.staged.length > 0 && (
          <Section
            title="Staged"
            count={st.staged.length}
            actions={
              <button class="linkbtn" onClick={() => runOp({ op: "unstage", paths: st.staged.map((e) => e.path) })}>
                Unstage all
              </button>
            }
          >
            {st.staged.map((e) => (
              <FileRow key={"s" + e.path} kind="staged" e={e} />
            ))}
          </Section>
        )}
        {st.unstaged.length > 0 && (
          <Section
            title="Changes"
            count={st.unstaged.length}
            actions={
              <>
                <button class="linkbtn danger" onClick={discardAll}>
                  Discard all
                </button>
                <button class="linkbtn" onClick={() => runOp({ op: "stage", paths: st.unstaged.map((e) => e.path) })}>
                  Stage all
                </button>
              </>
            }
          >
            {st.unstaged.map((e) => (
              <FileRow key={"u" + e.path} kind="unstaged" e={e} />
            ))}
          </Section>
        )}
        {st.untracked.length > 0 && (
          <Section
            title="Untracked"
            count={st.untracked.length}
            actions={
              <button class="linkbtn" onClick={() => runOp({ op: "stage", paths: st.untracked.map((e) => e.path) })}>
                Stage all
              </button>
            }
          >
            {st.untracked.map((e) => (
              <FileRow key={"n" + e.path} kind="untracked" e={e} />
            ))}
            {st.untrackedTruncated && <div class="note warn">Only the first 5000 untracked files are listed. Add a .gitignore for build output.</div>}
          </Section>
        )}
      </div>
      <CommitBox st={st} />
    </div>
  );
}
