import type { ComponentChildren } from "preact";
import { useEffect, useLayoutEffect, useRef } from "preact/hooks";
import { dialog, menu } from "../ui";
import { Icon } from "./Icon";

/** A window over the page with a title, a close button and Escape to leave. */
export function Modal({ title, onClose, class: cls = "", children }: { title: string; onClose: () => void; class?: string; children: ComponentChildren }) {
  const box = useRef<HTMLDivElement>(null);
  const close = useRef(onClose);
  close.current = onClose;
  useLayoutEffect(() => {
    const before = document.activeElement as HTMLElement | null;
    if (!box.current?.contains(document.activeElement)) box.current?.focus();
    return () => before?.isConnected && before.focus();
  }, []);
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const top = [...document.querySelectorAll('[aria-modal="true"]')].at(-1) === box.current;
      if (e.key === "Escape" && top && !dialog.value && !menu.value) close.current();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);
  return (
    <div class="scrim" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div class={"dialog aimodal " + cls} role="dialog" aria-modal="true" aria-label={title} tabIndex={-1} ref={box}>
        <div class="aimhead">
          <h2>{title}</h2>
          <button class="iconbtn" aria-label="Close" onClick={onClose}>
            <Icon name="x" />
          </button>
        </div>
        {children}
      </div>
    </div>
  );
}

/** Text where `backticks` mark a command. */
export function Rich({ text }: { text: string }) {
  return <>{text.split("`").map((t, i) => (i % 2 ? <code key={i}>{t}</code> : t))}</>;
}
