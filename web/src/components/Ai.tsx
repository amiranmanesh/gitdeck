import { signal } from "@preact/signals";
import { useEffect, useState } from "preact/hooks";
import { aiInfo, aiInfoError, aiRuns, cancelAi, contextFor, loadAi, modelLabel, openAiSettings, openContext, openModelMenu, ready, reviewKey, runAi } from "../ai";
import { toast } from "../store";
import { dialog, menu } from "../ui";
import { copyText } from "../util";
import { Icon } from "./Icon";
import { inline, Markdown } from "../md";
import type { AiFinding, AiResult, AiSeen, AiSeenFile } from "../types";

export type Mode = "brief" | "full";

function useSeconds(active: boolean, since: number) {
  const [, force] = useState(0);
  useEffect(() => {
    if (!active) return;
    const t = setInterval(() => force((n) => n + 1), 500);
    return () => clearInterval(t);
  }, [active]);
  return Math.max(0, Math.floor((Date.now() - since) / 1000));
}

/** The provider/model button. Click: quick switch menu. */
export function ModelChip() {
  useEffect(() => {
    void loadAi(false);
  }, []);
  const info = aiInfo.value;
  return (
    <button class="aichip" title="Choose the AI tool and model" aria-label={"AI model: " + modelLabel(info)} onClick={(e) => openModelMenu(e.currentTarget as Element)}>
      <Icon name="sparkle" size={13} />
      <span class="aichip-t">{modelLabel(info)}</span>
      <Icon name="down" size={12} />
    </button>
  );
}

const RISK_TEXT = { low: "Low risk", medium: "Medium risk", high: "High risk" } as const;

function secs(ms: number) {
  const s = Math.round(ms / 1000);
  return s < 60 ? `${s}s` : `${Math.floor(s / 60)}m ${s % 60}s`;
}

const plural = (n: number, one: string) => `${n} ${one}${n === 1 ? "" : "s"}`;
const kb = (n: number) => (n < 1024 ? `${n} B` : `${Math.round(n / 1024)} KB`);

const at = (f: AiFinding) => (f.file ? f.file + (f.line ? `:${f.line}` : "") : "");

function Findings({ list }: { list: AiFinding[] }) {
  const groups = [
    { kind: "definite", title: "Definite issues", none: "No definite issues." },
    { kind: "question", title: "Questions and guesses", none: "No open questions." },
  ] as const;
  return (
    <>
      {groups.map((g) => {
        const items = list.filter((f) => f.kind === g.kind);
        return (
          <section key={g.kind} class={"aifinds " + g.kind} aria-label={g.title}>
            <h4>{g.title}</h4>
            {items.length === 0 && <p class="dimtxt small">{g.none}</p>}
            {items.map((f, i) => (
              <article key={i} class={"aifind" + (f.verified ? "" : " unverified")}>
                <p dir="auto">{inline(f.text, "f" + i)}</p>
                {f.file && (
                  <p class="aiwhere" dir="ltr">
                    {at(f)}
                  </p>
                )}
                {f.quote && (
                  <pre class="aiquote" dir="ltr">
                    {f.quote}
                  </pre>
                )}
                {f.verified ? (
                  <p class="aicheck ok">
                    <Icon name="check" size={12} /> Quote found in the {f.where === "file" ? "file, outside the changed lines" : "change"}
                  </p>
                ) : (
                  <p class="aicheck no">
                    <span class="aibadge warn">Unverified</span> {f.quote ? "GitDeck did not find this line. Check it yourself." : "The AI quoted no line. Check it yourself."}
                  </p>
                )}
              </article>
            ))}
          </section>
        );
      })}
    </>
  );
}

const STATE_TEXT = { full: "Full", cut: "Cut", skipped: "Left out" } as const;

const fileNote = (f: AiSeenFile) =>
  [f.kind === "code" ? "" : f.kind, f.context === "function" ? "whole functions" : f.context === "lines" ? "3 lines around" : "", f.reason ?? ""].filter(Boolean).join(" · ");

/** What went into the prompt: files, project docs and everything that was cut. */
function SeenPanel({ seen }: { seen: AiSeen }) {
  const sent = seen.files.filter((f) => f.state !== "skipped").length;
  const cut = seen.files.filter((f) => f.state === "cut").length;
  const docs = seen.docs.filter((d) => d.sent > 0).length;
  return (
    <details class="aiseen">
      <summary>
        What the AI saw: {sent} of {plural(seen.files.length, "file")}, {seen.docsOff ? "docs off" : plural(docs, "doc")}
        {cut > 0 ? `, ${cut} cut` : ""}
      </summary>
      <h5>Project docs</h5>
      {seen.docsOff ? (
        <p class="dimtxt small">Not sent: “Send project docs to AI” is off for this repository.</p>
      ) : seen.docs.length === 0 ? (
        <p class="dimtxt small">None found before this change (AGENTS.md, CLAUDE.md, CONTRIBUTING.md, README, .gitdeck/review.md).</p>
      ) : (
        <ul>
          {seen.docs.map((d) => (
            <li key={d.path}>
              <span class="aipath" dir="ltr">
                {d.path}
              </span>
              <span class={"aibadge " + (d.sent === 0 || d.truncated ? "off" : "ok")}>{d.sent === 0 ? "Left out" : d.truncated ? "Trimmed" : "Full"}</span>
              <span class="dimtxt">
                {[d.sent > 0 ? kb(d.sent) : "", d.unverified ? "unverified: added by this change" : "", d.note ?? ""].filter(Boolean).join(" · ")}
              </span>
            </li>
          ))}
        </ul>
      )}
      <h5>Changed files</h5>
      {seen.readCut && <p class="dimtxt small">The change was too large to read in full.</p>}
      <ul>
        {seen.files.map((f) => (
          <li key={f.path}>
            <span class="aipath" dir="ltr">
              {f.path}
            </span>
            <span class={"aibadge " + (f.state === "full" ? "ok" : f.state === "cut" ? "warn" : "off")}>{STATE_TEXT[f.state]}</span>
            <span class="dimtxt">{fileNote(f)}</span>
          </li>
        ))}
      </ul>
      <p class="dimtxt small">About {kb(seen.promptBytes)} of text was sent. Secret-like files and values are withheld.</p>
    </details>
  );
}

function reportText(r: AiResult) {
  const out = [r.text];
  for (const [kind, title] of [["definite", "Definite issues"], ["question", "Questions and guesses"]]) {
    const items = (r.findings ?? []).filter((f) => f.kind === kind);
    if (!items.length) continue;
    out.push(`## ${title}\n` + items.map((f) => `- ${f.verified ? "" : "[Unverified] "}${f.text}${f.file ? ` (${at(f)})` : ""}${f.quote ? `\n  > ${f.quote}` : ""}`).join("\n"));
  }
  return out.filter(Boolean).join("\n\n");
}

/** Shows the run for (repo, target, mode): progress, error or the finished report. */
export function AiPanel({ repoId, target, mode }: { repoId: string; target: string; mode: Mode }) {
  const key = reviewKey(repoId, target, mode);
  const run = aiRuns.value[key];
  const running = run?.status === "running";
  const elapsed = useSeconds(running, run?.startedAt ?? 0);
  const go = (refresh: boolean) => runAi(repoId, key, { task: "review", mode, target, refresh });
  if (!run) return null;

  if (run.status === "running")
    return (
      <div class="aipanel" role="status" aria-live="polite">
        <div class="aiprog">
          <span class="spinner" aria-hidden="true" />
          <span>
            {mode === "full" ? "Writing the full report" : "Writing the quick summary"}… {elapsed}s
          </span>
          <button class="btn sm" onClick={() => cancelAi(key)}>
            Cancel
          </button>
        </div>
        {mode === "full" && elapsed > 20 && <p class="dimtxt small">Full reports read more of the diff and can take a minute or two.</p>}
      </div>
    );

  if (run.status === "error" && run.error)
    return (
      <div class="aipanel">
        <p class="inlineerr" role="alert">
          <strong>{run.error.code === "no_changes" ? "Nothing to review." : "The AI review did not work."}</strong> {run.error.message}
        </p>
        {run.error.hint && <p class="dimtxt small">{run.error.hint}</p>}
        <div class="aiact">
          {run.error.code !== "no_changes" && (
            <button class="btn sm" onClick={() => go(true)}>
              <Icon name="refresh" size={13} /> Try again
            </button>
          )}
          <button class="btn sm" onClick={() => openAiSettings()}>
            AI settings
          </button>
        </div>
      </div>
    );

  const r = run.result!;
  // a rating of a partial view must never read as "all clear"
  const leftOut = r.filesTotal - r.filesShown;
  const partial = !!r.truncated || leftOut > 0;
  const view = partial ? ", partial view" + (leftOut > 0 ? ` (${plural(leftOut, "file")} left out)` : "") : "";
  // shortened project docs are background, not part of the change: a note of their own
  const trimmed = (r.seen?.docs ?? []).filter((d) => d.truncated).map((d) => (d.sent > 0 ? `${d.path} trimmed to ${kb(d.sent)}` : `${d.path} left out (size limit)`));
  return (
    <div class="aipanel">
      <div class="aimeta">
        {r.risk && <span class={"airisk " + (partial && r.risk === "low" ? "medium" : r.risk)}>{RISK_TEXT[r.risk] + view}</span>}
        <span class="aiby">
          {r.provider} · {r.model} · {secs(r.ms)}
          {r.cached ? " · saved result" : ""}
        </span>
      </div>
      {partial && (
        <p class="aiwarn" role="note">
          <strong>The AI did not see all of this change.</strong> {r.risk ? "The risk rating covers only what it read." : "The report covers only what it read."} Open “What the AI saw” below.
        </p>
      )}
      {trimmed.length > 0 && <p class="dimtxt small aitrim">{trimmed.join(", ")}.</p>}
      <Markdown text={r.text} />
      {r.checked ? (
        <Findings list={r.findings ?? []} />
      ) : (
        r.seen && <p class="dimtxt small">This answer has no findings in the expected form, so GitDeck could not check any quoted lines.</p>
      )}
      {r.seen && <SeenPanel seen={r.seen} />}
      {!r.seen && (r.truncated || (r.skipped && r.skipped.length > 0) || r.filesShown < r.filesTotal) && (
        <p class="dimtxt small ainote" title={(r.skipped ?? []).join("\n")}>
          Based on {r.filesShown} of {r.filesTotal} files. Lockfiles, binaries, secret-like files and very large diffs were summarised or left out.
        </p>
      )}
      <div class="aiact">
        <button
          class="btn sm"
          onClick={async () => {
            const ok = await copyText(reportText(r));
            toast(ok ? "ok" : "err", ok ? "Report copied" : "Could not copy");
          }}
        >
          <Icon name="copy" size={13} /> Copy
        </button>
        <button class="btn sm" onClick={() => go(true)}>
          <Icon name="refresh" size={13} /> Run again
        </button>
      </div>
    </div>
  );
}

/** The two buttons (quick / full) with their panel; used in the commit detail and the modal. */
export function AiReview({ repoId, target, compact }: { repoId: string; target: string; compact?: boolean }) {
  const [mode, setMode] = useState<Mode | null>(null);
  // keep the selection when the same commit is shown again
  useEffect(() => {
    const m = (["full", "brief"] as Mode[]).find((x) => aiRuns.value[reviewKey(repoId, target, x)]);
    setMode(m ?? null);
    void loadAi(false);
  }, [repoId, target]);

  const pick = (m: Mode) => {
    setMode(m);
    const run = aiRuns.value[reviewKey(repoId, target, m)];
    if (!run || run.status === "error") void runAi(repoId, reviewKey(repoId, target, m), { task: "review", mode: m, target });
  };
  const busy = (m: Mode) => aiRuns.value[reviewKey(repoId, target, m)]?.status === "running";
  const none = aiInfo.value && !aiInfo.value.providers.some(ready);

  return (
    <section class={"aireview" + (compact ? " compact" : "")} aria-label="AI review">
      <div class="aihead">
        <span class="aititle">
          <Icon name="sparkle" size={14} /> AI review
        </span>
        <ModelChip />
      </div>
      <button class="linkbtn aictxbtn" onClick={() => openContext(repoId)}>
        Review context
      </button>
      <div class="seg" role="group" aria-label="Report size">
        <button class="btn sm" aria-pressed={mode === "brief"} onClick={() => pick("brief")}>
          {busy("brief") && <span class="spinner sm" aria-hidden="true" />}
          Quick summary
        </button>
        <button class="btn sm" aria-pressed={mode === "full"} onClick={() => pick("full")}>
          {busy("full") && <span class="spinner sm" aria-hidden="true" />}
          Full report
        </button>
      </div>
      {none && !mode && (
        <p class="dimtxt small">
          Neither Claude Code nor Codex is ready on this Mac. <button class="linkbtn" onClick={() => openAiSettings()}>See what is missing</button>
        </p>
      )}
      {aiInfoError.value && !aiInfo.value && <p class="dimtxt small">{aiInfoError.value}</p>}
      {mode && <AiPanel repoId={repoId} target={target} mode={mode} />}
    </section>
  );
}

// ---- modal for the uncommitted changes -----------------------------------------------------------

export const aiModal = signal<{ repoId: string; target: string; mode: Mode; title: string } | null>(null);

export function openReview(repoId: string, target: string, mode: Mode, title: string) {
  aiModal.value = { repoId, target, mode, title };
  const key = reviewKey(repoId, target, mode);
  const run = aiRuns.value[key];
  // the working tree changes all the time, so every open starts a fresh run
  if (target === "work" || !run || run.status === "error") void runAi(repoId, key, { task: "review", mode, target, refresh: true });
}

export function AiModal() {
  const m = aiModal.value;
  if (!m) return null;
  const close = () => (aiModal.value = null);
  const key = reviewKey(m.repoId, m.target, m.mode);
  const run = aiRuns.value[key];
  const pick = (mode: Mode) => {
    aiModal.value = { ...m, mode };
    const r = aiRuns.value[reviewKey(m.repoId, m.target, mode)];
    if (!r || r.status === "error") void runAi(m.repoId, reviewKey(m.repoId, m.target, mode), { task: "review", mode, target: m.target, refresh: true });
  };
  return <ModalFrame title={m.title} onClose={close} cur={m.mode} onPick={pick} running={run?.status === "running"} onContext={() => openContext(m.repoId)}>
    <AiPanel repoId={m.repoId} target={m.target} mode={m.mode} />
  </ModalFrame>;
}

function ModalFrame({ title, onClose, cur, onPick, running, onContext, children }: { title: string; onClose: () => void; cur: Mode; onPick: (m: Mode) => void; running: boolean; onContext: () => void; children: any }) {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && !dialog.value && !menu.value && !contextFor.value && onClose();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);
  return (
    <div class="scrim" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div class="dialog aimodal" role="dialog" aria-modal="true" aria-label={title}>
        <div class="aimhead">
          <h2>{title}</h2>
          <button class="iconbtn" aria-label="Close" onClick={onClose}>
            <Icon name="x" />
          </button>
        </div>
        <div class="aimbar">
          <div class="seg" role="group" aria-label="Report size">
            <button class="btn sm" aria-pressed={cur === "brief"} onClick={() => onPick("brief")}>
              Quick summary
            </button>
            <button class="btn sm" aria-pressed={cur === "full"} onClick={() => onPick("full")}>
              Full report
            </button>
          </div>
          <span class="aimtools">
            <button class="linkbtn" onClick={onContext}>
              Review context
            </button>
            <ModelChip />
          </span>
        </div>
        <div class="aimbody" aria-busy={running}>{children}</div>
      </div>
    </div>
  );
}
