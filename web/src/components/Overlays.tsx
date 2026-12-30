import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import { api } from "../api";
import { connection, current, probe, dismissToast, repos, scanning, selectRepo, switcherOpen, toasts, workspaces } from "../store";
import { closeMenu, dialog, folderPicker, menu } from "../ui";
import type { FormValues } from "../ui";
import type { FsResp } from "../types";
import { fuzzy } from "../util";
import { Icon } from "./Icon";
import { prefOf } from "../layout";
import { LabelChip, RepoBadges } from "./Sidebar";

// ---- form / confirm dialog ---------------------------------------------------

export function Dialog() {
  const d = dialog.value;
  if (!d) return null;
  return <DialogBody key={d.spec.title + d.spec.message} />;
}

function DialogBody() {
  const d = dialog.value!;
  const { spec, resolve } = d;
  const [vals, setVals] = useState<FormValues>(() => Object.fromEntries((spec.fields ?? []).map((f) => [f.name, f.value ?? (f.type === "checkbox" ? false : "")])));
  const first = useRef<HTMLElement>(null);

  // layout effect: the dialog must own the keyboard before the first key can arrive
  useLayoutEffect(() => {
    first.current?.focus();
  }, []);

  const missing = (spec.fields ?? []).some((f) => f.required && !String(vals[f.name] ?? "").trim());
  const submit = () => {
    if (!missing) resolve(vals);
  };

  return (
    <div class="scrim" onMouseDown={(e) => e.target === e.currentTarget && resolve(null)}>
      <form
        class={"dialog" + (spec.danger ? " danger" : "")}
        role={"dialog" as any}
        aria-modal="true"
        aria-label={spec.title}
        onSubmit={(e) => {
          e.preventDefault();
          submit();
        }}
        onKeyDown={(e) => {
          if (e.key === "Escape") {
            e.stopPropagation(); // closes this dialog only, not the window below it
            resolve(null);
          }
          if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) submit();
        }}
      >
        <h2>{spec.title}</h2>
        {spec.message && <p class="dmsg">{spec.message}</p>}
        {spec.detail && <pre class="ddetail">{spec.detail}</pre>}
        {(spec.fields ?? []).map((f, i) => {
          const common = { id: "f-" + f.name, name: f.name };
          const ref = i === 0 ? (first as any) : undefined;
          if (f.type === "swatch")
            return (
              <div class="field" key={f.name} role="radiogroup" aria-label={f.label}>
                <span class="flabel">{f.label}</span>
                <div class="swatches">
                  {f.options?.map((o) => (
                    <button
                      type="button"
                      key={o.value}
                      role="radio"
                      aria-checked={vals[f.name] === o.value}
                      aria-label={o.label}
                      title={o.label}
                      class={"swatch lc-" + o.value + (vals[f.name] === o.value ? " on" : "")}
                      onClick={() => setVals({ ...vals, [f.name]: o.value })}
                    />
                  ))}
                </div>
              </div>
            );
          return (
            <label class={"field" + (f.type === "checkbox" ? " check" : "")} key={f.name}>
              {f.type !== "checkbox" && <span class="flabel">{f.label}</span>}
              {f.type === "textarea" ? (
                <textarea {...common} ref={ref} rows={4} value={vals[f.name] as string} placeholder={f.placeholder} onInput={(e) => setVals({ ...vals, [f.name]: (e.target as HTMLTextAreaElement).value })} />
              ) : f.type === "select" ? (
                <select {...common} ref={ref} value={vals[f.name] as string} onChange={(e) => setVals({ ...vals, [f.name]: (e.target as HTMLSelectElement).value })}>
                  {f.options?.map((o) => (
                    <option value={o.value} key={o.value}>
                      {o.label}
                    </option>
                  ))}
                </select>
              ) : f.type === "checkbox" ? (
                <>
                  <input type="checkbox" aria-label={f.label} {...common} ref={ref} checked={!!vals[f.name]} onChange={(e) => setVals({ ...vals, [f.name]: (e.target as HTMLInputElement).checked })} />
                  <span class="flabel">{f.label}</span>
                </>
              ) : (
                <input type="text" {...common} ref={ref} value={vals[f.name] as string} placeholder={f.placeholder} autocomplete="off" spellcheck={false} onInput={(e) => setVals({ ...vals, [f.name]: (e.target as HTMLInputElement).value })} />
              )}
              {f.hint && <span class="fhint">{f.hint}</span>}
            </label>
          );
        })}
        <div class="dactions">
          <button type="button" class="btn" onClick={() => resolve(null)}>
            Cancel
          </button>
          <button type="submit" class={"btn " + (spec.danger ? "danger" : "primary")} disabled={missing} ref={!(spec.fields?.length) ? (first as any) : undefined}>
            {spec.submit}
          </button>
        </div>
      </form>
    </div>
  );
}

// ---- context menu ------------------------------------------------------------

export function MenuLayer() {
  const m = menu.value;
  const ref = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState({ x: 0, y: 0 });

  useLayoutEffect(() => {
    if (!m) return;
    const el = ref.current;
    const w = el?.offsetWidth ?? 220;
    const h = el?.offsetHeight ?? 200;
    setPos({
      x: Math.max(8, Math.min(m.x, window.innerWidth - w - 8)),
      y: Math.max(8, Math.min(m.y, window.innerHeight - h - 8)),
    });
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && closeMenu();
    const onDown = (e: MouseEvent) => {
      if (!ref.current?.contains(e.target as Node)) closeMenu();
    };
    window.addEventListener("keydown", onKey);
    window.addEventListener("mousedown", onDown, true);
    window.addEventListener("resize", closeMenu);
    return () => {
      window.removeEventListener("keydown", onKey);
      window.removeEventListener("mousedown", onDown, true);
      window.removeEventListener("resize", closeMenu);
    };
  }, [m]);

  if (!m) return null;
  return (
    <div class="menu" ref={ref} role="menu" style={{ left: pos.x + "px", top: pos.y + "px" }}>
      {m.items.map((it, i) =>
        it.sep ? (
          <div class="msep" key={i} role="separator" />
        ) : (
          <button
            key={i}
            role="menuitem"
            class={"mitem" + (it.danger ? " danger" : "")}
            disabled={it.disabled}
            onClick={() => {
              closeMenu();
              it.onClick?.();
            }}
          >
            <span>{it.label}</span>
            {it.hint && <span class="mhint">{it.hint}</span>}
          </button>
        ),
      )}
    </div>
  );
}

// ---- toasts ------------------------------------------------------------------

export function Toasts() {
  return (
    <div class="toasts" aria-live="polite">
      {toasts.value.map((t) => (
        <div class={"toast " + t.kind} key={t.id} role={t.kind === "err" ? "alert" : "status"}>
          <div class="ttext">
            <strong>{t.text}</strong>
            {t.detail && <pre>{t.detail}</pre>}
          </div>
          <button class="iconbtn" aria-label="Dismiss" onClick={() => dismissToast(t.id)}>
            <Icon name="x" size={14} />
          </button>
        </div>
      ))}
    </div>
  );
}

export function ConnectionBanner({ class: cls = "" }: { class?: string }) {
  if (connection.value === "ok") return null;
  return (
    <div class={"banner warn connbanner " + cls} role="alert" data-testid="offline-banner">
      <Icon name="warn" />
      <span class="bmsg">Offline: GitDeck cannot reach its daemon. What you see may be out of date. Reconnecting automatically…</span>
      <button class="btn sm" onClick={() => void probe()}>
        Retry now
      </button>
    </div>
  );
}

// ---- repo switcher (Cmd+K) -----------------------------------------------------

export function Switcher() {
  const open = switcherOpen.value;
  const [q, setQ] = useState("");
  const [idx, setIdx] = useState(0);
  const input = useRef<HTMLInputElement>(null);
  const list = useRef<HTMLDivElement>(null);

  useLayoutEffect(() => {
    if (open) {
      setQ("");
      setIdx(0);
      setTimeout(() => input.current?.focus(), 0);
    }
  }, [open]);

  const results = useMemo(() => {
    const cur = current.value?.id;
    const scored = repos.value
      .map((r) => {
        const parts = [fuzzy(r.name, q), fuzzy(r.rel, q), fuzzy(r.summary.branch || "", q)];
        const s = Math.min(...parts.map((n, k) => (n < 0 ? 9999 : n + k)));
        return { r, s };
      })
      .filter((x) => x.s < 9999 || !q);
    scored.sort((a, b) => (q ? a.s - b.s : (b.r.summary.dirty ? 1 : 0) - (a.r.summary.dirty ? 1 : 0) || (a.r.id === cur ? 1 : 0) - (b.r.id === cur ? 1 : 0)));
    return scored.map((x) => x.r);
  }, [q, repos.value, open]);

  useEffect(() => {
    list.current?.querySelector<HTMLElement>(`[data-idx="${idx}"]`)?.scrollIntoView({ block: "nearest" });
  }, [idx]);

  if (!open) return null;
  const close = () => (switcherOpen.value = false);
  const pick = (i: number) => {
    const r = results[i];
    if (r) {
      selectRepo(r.id);
      close();
    }
  };
  return (
    <div class="scrim top" onMouseDown={(e) => e.target === e.currentTarget && close()}>
      <div class="switcher" role="dialog" aria-modal="true" aria-label="Switch repository">
        <div class="swin">
          <Icon name="search" />
          <input
            ref={input}
            value={q}
            placeholder="Jump to a repository"
            aria-label="Search repositories"
            autocomplete="off"
            spellcheck={false}
            onInput={(e) => {
              setQ((e.target as HTMLInputElement).value);
              setIdx(0);
            }}
            onKeyDown={(e) => {
              if (e.key === "Escape") close();
              else if (e.key === "ArrowDown") {
                e.preventDefault();
                setIdx((i) => Math.min(results.length - 1, i + 1));
              } else if (e.key === "ArrowUp") {
                e.preventDefault();
                setIdx((i) => Math.max(0, i - 1));
              } else if (e.key === "Enter") {
                e.preventDefault();
                pick(idx);
              }
            }}
          />
          <kbd>esc</kbd>
        </div>
        <div class="swlist" ref={list} role="listbox">
          {results.length === 0 && <div class="empty small">No repository matches “{q}”.</div>}
          {results.map((r, i) => (
            <button key={r.id} data-idx={i} role="option" aria-selected={i === idx} class={"swrow" + (i === idx ? " on" : "")} onMouseMove={() => setIdx(i)} onClick={() => pick(i)}>
              <span class="swname">
                <span class="swline">
                  <strong>{r.name}</strong>
                  <LabelChip id={r.id} />
                  {prefOf(r.id).hidden && <span class="dim swhidden">hidden</span>}
                </span>
                {r.rel !== "." && r.rel !== r.name && <span class="dim">{r.rel.slice(0, r.rel.length - r.name.length)}</span>}
              </span>
              <RepoBadges r={r} />
            </button>
          ))}
        </div>
        <div class="swfoot">
          <span>
            <kbd>↑</kbd> <kbd>↓</kbd> move
          </span>
          <span>
            <kbd>↵</kbd> open
          </span>
          <span class="dim">
            {repos.value.length} repositories{scanning.value ? ", scanning…" : ""} in {workspaces.value.length} folder{workspaces.value.length === 1 ? "" : "s"}
          </span>
        </div>
      </div>
    </div>
  );
}

// ---- web folder picker ---------------------------------------------------------

export function FolderPicker() {
  const fp = folderPicker.value;
  const [data, setData] = useState<FsResp | null>(null);
  const [err, setErr] = useState("");
  const [typed, setTyped] = useState("");
  const [hidden, setHidden] = useState(false);
  const [busy, setBusy] = useState(false);
  // Only the newest request may change what the picker shows. Without this a slow
  // answer (the starting home folder) can land after the user already went deeper,
  // and "Use this folder" would then pick the wrong folder.
  const seq = useRef(0);
  const pathInput = useRef<HTMLInputElement>(null);

  const go = (p?: string, h = hidden) => {
    const mine = ++seq.current;
    setErr("");
    setBusy(true);
    api
      .fs(p, h)
      .then((d) => {
        if (mine !== seq.current) return;
        setData(d);
        setTyped(d.path);
        setBusy(false);
      })
      .catch((e: Error) => {
        if (mine !== seq.current) return;
        setErr(e.message);
        setBusy(false);
      });
  };
  const open = !!fp;
  useEffect(() => {
    if (open) {
      // start clean: nothing left over from the last time the picker was open
      setData(null);
      setTyped("");
      go();
    } else {
      seq.current++; // drop answers that are still on their way
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);

  if (!fp) return null;
  return (
    <div class="scrim" onMouseDown={(e) => e.target === e.currentTarget && fp.resolve(null)}>
      <div class="dialog picker" role="dialog" aria-modal="true" aria-label="Choose a folder" onKeyDown={(e) => e.key === "Escape" && fp.resolve(null)}>
        <h2>Choose a folder</h2>
        <p class="dmsg">Pick a folder that contains your Git projects. GitDeck finds every repository inside it, nested ones too.</p>
        <form
          class="pathrow"
          onSubmit={(e) => {
            e.preventDefault();
            // read the field itself: state may not have re-rendered yet after a very fast type + Enter
            go(pathInput.current ? pathInput.current.value : typed);
          }}
        >
          <input ref={pathInput} value={typed} aria-label="Folder path" spellcheck={false} onInput={(e) => setTyped((e.target as HTMLInputElement).value)} />
          <button class="btn" type="submit">
            Go
          </button>
        </form>
        {err && <div class="inlineerr">{err}</div>}
        <div class="fslist" role="listbox" aria-label="Folders">
          {data?.parent && (
            <button class="fsrow" onClick={() => go(data.parent)}>
              <Icon name="back" /> <span>..</span>
            </button>
          )}
          {data?.entries.map((e) => (
            <button class="fsrow" key={e.path} onClick={() => go(e.path)}>
              <Icon name={e.isRepo ? "branch" : "folder"} />
              <span>{e.name}</span>
              {e.isRepo && <span class="chip tiny">repo</span>}
            </button>
          ))}
          {data && data.entries.length === 0 && <div class="empty small">No sub folders here.</div>}
        </div>
        <label class="field check">
          <input
            type="checkbox"
            aria-label="Show hidden folders"
            checked={hidden}
            onChange={(e) => {
              const v = (e.target as HTMLInputElement).checked;
              setHidden(v);
              go(data?.path, v);
            }}
          />
          <span class="flabel">Show hidden folders</span>
        </label>
        <div class="dactions">
          <button class="btn" onClick={() => fp.resolve(null)}>
            Cancel
          </button>
          <button class="btn primary" disabled={!data || busy || typed !== data.path} title={data && typed !== data.path ? "Press Go to open the path you typed first" : undefined} onClick={() => data && !busy && typed === data.path && fp.resolve(data.path)}>
            Use this folder
          </button>
        </div>
      </div>
    </div>
  );
}
