import { useRef, useState } from "preact/hooks";

/**
 * A draggable divider between two panes. The pane it resizes sits on one side:
 * `grow` is +1 when dragging right makes that pane wider (a pane on the left of
 * the handle) and -1 when dragging left makes it wider (a pane on the right).
 * The pane's current width comes from `measure()`, so an automatic width works.
 * Pointer drag, arrow keys (Shift = bigger steps) and double click (reset).
 */
export function Splitter({
  label,
  grow,
  measure,
  min,
  max,
  onSize,
  onReset,
  class: cls = "",
}: {
  label: string;
  grow: 1 | -1;
  measure: () => number;
  min: number;
  max: () => number;
  onSize: (w: number) => void;
  onReset: () => void;
  class?: string;
}) {
  const [drag, setDrag] = useState(false);
  const start = useRef({ x: 0, w: 0 });
  const [now, setNow] = useState(0);
  const clamp = (w: number) => Math.max(min, Math.min(max(), Math.round(w)));

  const down = (e: PointerEvent) => {
    if (e.button !== undefined && e.button !== 0) return;
    (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
    start.current = { x: e.clientX, w: measure() };
    setDrag(true);
    document.body.classList.add("resizing");
    e.preventDefault();
  };
  const move = (e: PointerEvent) => {
    if (!drag) return;
    const w = clamp(start.current.w + (e.clientX - start.current.x) * grow);
    setNow(w);
    onSize(w);
  };
  const up = (e: PointerEvent) => {
    if (!drag) return;
    setDrag(false);
    document.body.classList.remove("resizing");
    try {
      (e.currentTarget as HTMLElement).releasePointerCapture(e.pointerId);
    } catch {
      /* already released */
    }
  };
  const key = (e: KeyboardEvent) => {
    const step = e.shiftKey ? 64 : 16;
    let w = measure();
    if (e.key === "ArrowLeft") w += -step * grow;
    else if (e.key === "ArrowRight") w += step * grow;
    else if (e.key === "Home") w = min;
    else if (e.key === "End") w = max();
    else if (e.key === "Enter" || e.key === "Escape") return onReset();
    else return;
    e.preventDefault();
    w = clamp(w);
    setNow(w);
    onSize(w);
  };

  return (
    <div
      class={"splitter " + cls + (drag ? " drag" : "")}
      role="separator"
      aria-orientation="vertical"
      aria-label={label}
      aria-valuemin={min}
      aria-valuemax={max()}
      aria-valuenow={now || measure()}
      tabIndex={0}
      title="Drag to resize. Double click to reset."
      onPointerDown={down}
      onPointerMove={move}
      onPointerUp={up}
      onPointerCancel={up}
      onLostPointerCapture={() => {
        setDrag(false);
        document.body.classList.remove("resizing");
      }}
      onDblClick={onReset}
      onKeyDown={key}
    />
  );
}
