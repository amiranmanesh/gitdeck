import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import { settingsTab } from "../accounts";
import { aiInfo, contextFor, loadAi, modelLabel, ready } from "../ai";
import { api, ApiError } from "../api";
import { bumpTick, repos, toast } from "../store";
import { highlightHunk } from "../syntax";
import type { ContextDraft, ContextView, ContextWarning } from "../types";
import { confirm, dialog, menu } from "../ui";
import { Icon } from "./Icon";

/** The editor of a repository's review context file (.gitdeck/review.md). */
export function ContextEditor() {
  const id = contextFor.value;
  return id ? <Editor key={id} repoId={id} /> : null;
}

const MODEL_KEY = "gitdeck.genModel";

const message = (e: unknown) => (e instanceof ApiError ? e.message : String(e));
const bytes = (s: string) => new TextEncoder().encode(s).length;
const kb = (n: number) => (n < 1024 ? `${n} B` : `${(n / 1024).toFixed(1)} KB`);

type Row = [kind: " " | "+" | "-", text: string];

/** Line diff of two small texts (the file is at most 64 KB). */
function diffLines(a: string, b: string): Row[] {
  const x = a === "" ? [] : a.replace(/\n$/, "").split("\n");
  const y = b === "" ? [] : b.replace(/\n$/, "").split("\n");
  let head = 0;
  while (head < x.length && head < y.length && x[head] === y[head]) head++;
  let tail = 0;
  while (tail < x.length - head && tail < y.length - head && x[x.length - 1 - tail] === y[y.length - 1 - tail]) tail++;
  const p = x.slice(head, x.length - tail);
  const q = y.slice(head, y.length - tail);
  const mid: Row[] = [];
  if (p.length * q.length > 4_000_000) {
    mid.push(...p.map((l): Row => ["-", l]), ...q.map((l): Row => ["+", l]));
  } else {
    const n = q.length + 1;
    const lcs = new Uint32Array((p.length + 1) * n);
    for (let i = p.length - 1; i >= 0; i--)
      for (let j = q.length - 1; j >= 0; j--) lcs[i * n + j] = p[i] === q[j] ? lcs[(i + 1) * n + j + 1] + 1 : Math.max(lcs[(i + 1) * n + j], lcs[i * n + j + 1]);
    let i = 0;
    let j = 0;
    while (i < p.length || j < q.length) {
      if (i < p.length && j < q.length && p[i] === q[j]) {
        mid.push([" ", p[i]]);
        i++;
        j++;
      } else if (i < p.length && (j >= q.length || lcs[(i + 1) * n + j] >= lcs[i * n + j + 1])) {
        mid.push(["-", p[i++]]);
      } else {
        mid.push(["+", q[j++]]);
      }
    }
  }
  return [...x.slice(0, head).map((l): Row => [" ", l]), ...mid, ...x.slice(x.length - tail).map((l): Row => [" ", l])];
}

/** A textarea over its own highlighted copy; both layers share one grid cell and wrap alike. */
function Source({ text, onInput, area }: { text: string; onInput: (v: string) => void; area: { current: HTMLTextAreaElement | null } }) {
  const lines = useMemo(() => {
    const raw = text.split("\n");
    const colors = highlightHunk({ header: "", oldStart: 1, newStart: 1, lines: raw.map((l) => " " + l) }, "md");
    return raw.map((l, i) => ({ l, toks: colors[i] }));
  }, [text]);
  return (
    <div class="ced" dir="ltr">
      <pre aria-hidden="true">
        {lines.map(({ l, toks }, i) => (
          <span key={i} data-l={i + 1}>
            {toks ? toks.map(([c, t], j) => (c ? <span key={j} class={"t-" + c}>{t}</span> : t)) : l}
            {"\n"}
          </span>
        ))}
      </pre>
      <textarea
        ref={area}
        aria-label="Context file text"
        value={text}
        spellcheck={false}
        autocapitalize="off"
        autocomplete="off"
        onInput={(e) => onInput((e.target as HTMLTextAreaElement).value)}
      />
    </div>
  );
}

function Diff({ from, to }: { from: string; to: string }) {
  const rows = useMemo(() => diffLines(from, to), [from, to]);
  const changed = rows.some((r) => r[0] !== " ");
  return (
    <div class="cdiff" dir="ltr" role="region" aria-label="Changes against the saved file" tabIndex={0}>
      {!changed && <p class="dimtxt small">Same as the saved file.</p>}
      {rows.map(([k, t], i) => (
        <div key={i} class={k === "+" ? "add" : k === "-" ? "del" : ""}>
          <span class="sign">{k}</span>
          {t || " "}
        </div>
      ))}
    </div>
  );
}

interface Choice {
  value: string;
  label: string;
  disabled?: boolean;
}

function choices(): Choice[] {
  const info = aiInfo.value;
  const out: Choice[] = [{ value: "|", label: info ? `Same as reviews (${modelLabel(info)})` : "Same as reviews" }];
  for (const p of info?.providers ?? []) {
    for (const m of p.models) {
      out.push({ value: `${p.id}|${m.id}`, label: `${p.name} · ${m.name}${ready(p) ? "" : p.installed ? " (not signed in)" : " (not installed)"}`, disabled: !ready(p) });
    }
  }
  return out;
}

function stored() {
  try {
    return localStorage.getItem(MODEL_KEY) ?? "|";
  } catch {
    return "|";
  }
}

function Editor({ repoId }: { repoId: string }) {
  const [view, setView] = useState<ContextView | null>(null);
  const [loadError, setLoadError] = useState("");
  const [text, setText] = useState("");
  const [tab, setTab] = useState<"edit" | "diff">("edit");
  const [warnings, setWarnings] = useState<ContextWarning[]>([]);
  const [draft, setDraft] = useState<{ d: ContextDraft; before: string } | null>(null);
  const [gen, setGen] = useState<{ since: number; ctl: AbortController } | null>(null);
  const [genError, setGenError] = useState<{ message: string; hint?: string } | null>(null);
  const [saveError, setSaveError] = useState<{ message: string; changed: boolean } | null>(null);
  const [saving, setSaving] = useState(false);
  const [model, setModel] = useState(stored);
  const [now, setNow] = useState(Date.now());
  const area = useRef<HTMLTextAreaElement>(null);
  const box = useRef<HTMLDivElement>(null);

  const initial = view ? (view.exists ? view.content : view.template) : "";
  const dirty = !!view && text !== initial;
  const repo = repos.value.find((r) => r.id === repoId);

  const load = async () => {
    setLoadError("");
    try {
      const v = await api.context(repoId);
      setView(v);
      setText(v.exists ? v.content : v.template);
      setWarnings(v.warnings);
    } catch (e) {
      setLoadError(message(e));
    }
  };

  const running = useRef<AbortController | null>(null);
  const textRef = useRef(text);
  textRef.current = text;
  useEffect(() => {
    void load();
    void loadAi(false);
    return () => running.current?.abort();
  }, []);

  // live validation
  useEffect(() => {
    if (!view) return;
    if (!view.exists && text === view.template) {
      setWarnings([]);
      return;
    }
    const ctl = new AbortController();
    const t = setTimeout(() => {
      api
        .checkContext(repoId, text, ctl.signal)
        .then((r) => setWarnings(r.warnings))
        .catch(() => {});
    }, 400);
    return () => {
      clearTimeout(t);
      ctl.abort();
    };
  }, [text, view?.hash]);

  useEffect(() => {
    if (!gen) return;
    const t = setInterval(() => setNow(Date.now()), 500);
    return () => clearInterval(t);
  }, [gen]);

  const close = async () => {
    if (dirty || running.current) {
      const ok = await confirm({
        title: running.current ? "Stop generating and close?" : "Discard unsaved changes?",
        message: running.current ? "The draft is still being written. Closing cancels it." : "What you typed here has not been saved.",
        submit: running.current ? "Stop and close" : "Discard",
      });
      if (!ok) return;
    }
    contextFor.value = "";
  };
  const closeRef = useRef(close);
  closeRef.current = close;
  useEffect(() => {
    // capture phase: a dialog or menu on top is still open while this runs
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || dialog.value || menu.value || settingsTab.value) return;
      e.stopPropagation(); // the review window under this one must stay open
      void closeRef.current();
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, []);

  const save = async () => {
    if (!view || saving) return;
    setSaving(true);
    setSaveError(null);
    try {
      const v = await api.saveContext(repoId, text, view.hash);
      setView(v);
      setText(v.content);
      setWarnings(v.warnings);
      setDraft(null);
      setTab("edit");
      bumpTick();
      toast("ok", "Saved " + v.path, v.ignored ? "Git ignores this path, so it does not show in Changes." : "Commit it from Changes when you are ready.");
    } catch (e) {
      setSaveError({ message: message(e), changed: e instanceof ApiError && e.code === "changed" });
    } finally {
      setSaving(false);
    }
  };

  // keeps the text in the editor and compares it with what is on disk now
  const compare = async () => {
    try {
      const v = await api.context(repoId);
      setView(v);
      setSaveError(null);
      setTab("diff");
    } catch (e) {
      setSaveError({ message: message(e), changed: false });
    }
  };

  const reset = async () => {
    if (!view) return;
    if (dirty && !(await confirm({ title: "Reset to the template?", message: "This replaces the text in the editor. The saved file changes only when you click Save.", submit: "Reset" }))) return;
    setText(view.template);
    setDraft(null);
    setTab("edit");
  };

  const generate = async () => {
    const ctl = new AbortController();
    running.current = ctl;
    setGen({ since: Date.now(), ctl });
    setNow(Date.now());
    setGenError(null);
    const [provider, m] = chosen.split("|");
    try {
      const d = await api.generateContext(repoId, provider, m, ctl.signal);
      // "before" stays the text from before the first draft
      const current = textRef.current;
      setDraft((old) => ({ d, before: old?.before ?? current }));
      setText(d.content);
      setTab(view?.exists ? "diff" : "edit");
    } catch (e) {
      if (!(e instanceof ApiError && e.code === "aborted")) setGenError({ message: message(e), hint: e instanceof ApiError ? e.hint : undefined });
    } finally {
      if (running.current === ctl) {
        running.current = null;
        setGen(null);
      }
    }
  };

  const goTo = (line: number) => {
    setTab("edit");
    requestAnimationFrame(() => {
      const ta = area.current;
      if (!ta) return;
      const pos = ta.value.split("\n").slice(0, line - 1).join("\n").length + (line > 1 ? 1 : 0);
      ta.focus({ preventScroll: true });
      ta.setSelectionRange(pos, pos);
      box.current?.querySelector(`[data-l="${line}"]`)?.scrollIntoView({ block: "center" });
    });
  };

  const pickModel = (v: string) => {
    setModel(v);
    try {
      localStorage.setItem(MODEL_KEY, v);
    } catch {
      /* private mode */
    }
  };

  const toggleDocs = async (send: boolean) => {
    if (!view) return;
    try {
      await api.sendDocs(repoId, send);
      setView((v) => v && { ...v, sendDocs: send });
    } catch (e) {
      toast("err", "Could not change the setting", message(e));
      setView((v) => v && { ...v });
    }
  };

  const options = choices();
  const chosen = options.some((o) => o.value === model && !o.disabled) ? model : "|";

  const size = bytes(text);
  const state = !view ? "" : draft ? "Generated draft, not saved" : dirty ? "Unsaved changes" : view.exists ? "Saved" : "Not created yet: this is the template";
  const title = "Review context" + (repo ? ` · ${repo.name}` : "");

  return (
    <div class="scrim" onMouseDown={(e) => e.target === e.currentTarget && void close()}>
      <div class="dialog ctxmodal" role="dialog" aria-modal="true" aria-label={title}>
        <div class="aimhead">
          <h2>{title}</h2>
          <button class="iconbtn" aria-label="Close" onClick={() => void close()}>
            <Icon name="x" />
          </button>
        </div>

        <div class="ctxbody" ref={box}>
          {loadError && (
            <div>
              <p class="inlineerr" role="alert">
                <strong>Could not open the file.</strong> {loadError}
              </p>
              <button class="btn sm" onClick={() => void load()}>
                Try again
              </button>
            </div>
          )}
          {!view && !loadError && <span class="spinner" role="status" aria-label="Loading" />}
          {view && (
            <>
              <div class="ctxside">
              <p class="ctxmeta">
                <code dir="ltr">{view.path}</code>
                <span class={"aibadge " + (draft || dirty ? "warn" : view.exists ? "ok" : "off")} role="status">
                  {state}
                </span>
                <span class={"dimtxt small" + (size > view.maxBytes ? " over" : "")}>
                  {kb(size)} of {kb(view.maxBytes)}
                </span>
              </p>
              <p class="dimtxt small">Project rules and background the AI reads with every review. Saving only writes the file; you commit it yourself.</p>
              {view.ignored && <p class="aiwarn">Git ignores this path in this repository, so the file will not show in Changes.</p>}

              <div class="ctxdocs">
                <label class="check">
                  <input type="checkbox" checked={view.sendDocs} onChange={(e) => void toggleDocs((e.target as HTMLInputElement).checked)} />
                  <span>Send project docs to AI</span>
                </label>
                <p class="dimtxt small">
                  {view.sendDocs
                    ? "Reviews include this file, AGENTS.md, CLAUDE.md, CONTRIBUTING.md and the README, as they were before the change, with secret-like values removed."
                    : "Off for this repository: reviews send only the changes, and Generate reads code and manifests only."}
                </p>
              </div>

              <div class="ctxgen" role="group" aria-label="Generate from code">
                <label class="ctxmodel">
                  <span class="flabel">Model for generating</span>
                  <select value={chosen} disabled={!!gen} onChange={(e) => pickModel((e.target as HTMLSelectElement).value)}>
                    {options.map((o) => (
                      <option key={o.value} value={o.value} disabled={o.disabled}>
                        {o.label}
                      </option>
                    ))}
                  </select>
                </label>
                {gen ? (
                  <div class="aiprog" role="status" aria-live="polite">
                    <span class="spinner" aria-hidden="true" />
                    <span>Reading the repository and writing a draft… {Math.max(0, Math.floor((now - gen.since) / 1000))}s</span>
                    <button class="btn sm" onClick={() => gen.ctl.abort()}>
                      Cancel
                    </button>
                  </div>
                ) : (
                  <button class="btn sm" onClick={() => void generate()}>
                    <Icon name="sparkle" size={13} /> Generate from code
                  </button>
                )}
              </div>
              {genError && (
                <p class="inlineerr small" role="alert">
                  <strong>Could not generate the file.</strong> {genError.message} {genError.hint}
                </p>
              )}
              {draft && (
                <div class="ctxdraft">
                  <p>
                    <strong>Draft from {draft.d.provider} · {draft.d.model}.</strong> Nothing is saved until you click Save. Check every line: the AI can be wrong.
                  </p>
                  <details>
                    <summary>
                      {draft.d.files.length} file{draft.d.files.length === 1 ? "" : "s"} sent, plus the list of tracked paths
                    </summary>
                    <ul>
                      {draft.d.files.map((f) => (
                        <li key={f.path}>
                          <span class="aipath" dir="ltr">
                            {f.path}
                          </span>
                          <span class="dimtxt">
                            {kb(f.bytes)}
                            {f.truncated ? " · cut" : ""}
                          </span>
                        </li>
                      ))}
                    </ul>
                  </details>
                  <button
                    class="linkbtn"
                    onClick={() => {
                      setText(draft.before);
                      setDraft(null);
                      setTab("edit");
                    }}
                  >
                    Discard draft
                  </button>
                </div>
              )}

              {warnings.length > 0 && (
                <details class="ctxwarns" open={warnings.length <= 3}>
                  <summary>
                    {warnings.length} warning{warnings.length === 1 ? "" : "s"}
                  </summary>
                  <ul>
                    {warnings.map((w, i) => (
                      <li key={i}>
                        {w.line ? (
                          <button class="linkbtn" onClick={() => goTo(w.line!)}>
                            Line {w.line}
                          </button>
                        ) : null}{" "}
                        {w.message}
                      </li>
                    ))}
                  </ul>
                </details>
              )}
              </div>

              <div class="ctxmain">
              <div class="seg" role="group" aria-label="View">
                <button class="btn sm" aria-pressed={tab === "edit"} onClick={() => setTab("edit")}>
                  Edit
                </button>
                <button class="btn sm" aria-pressed={tab === "diff"} onClick={() => setTab("diff")}>
                  Compare with saved
                </button>
              </div>

              {tab === "edit" ? <Source text={text} onInput={setText} area={area} /> : <Diff from={view.exists ? view.content : ""} to={text} />}
              </div>
            </>
          )}
        </div>

        {view && (
          <div class="ctxfoot">
            {saveError && (
              <p class="inlineerr small" role="alert">
                {saveError.message}{" "}
                {saveError.changed && (
                  <button class="linkbtn" onClick={() => void compare()}>
                    Compare with the file on disk
                  </button>
                )}
              </p>
            )}
            <button class="btn" onClick={() => void reset()} disabled={!!gen}>
              Reset to template
            </button>
            <button class="btn primary" onClick={() => void save()} disabled={saving || !!gen || (view.exists && !dirty)}>
              {saving ? "Saving…" : "Save"}
            </button>
          </div>
        )}
      </div>
    </div>
  );
}
