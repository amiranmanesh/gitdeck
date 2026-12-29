const P: Record<string, string> = {
  branch: "M6 3v12M6 15a3 3 0 1 0 0 6 3 3 0 0 0 0-6zM18 9a3 3 0 1 0 0-6 3 3 0 0 0 0 6zM18 9c0 6-12 3-12 6",
  fetch: "M12 3v12M7 10l5 5 5-5M5 20h14",
  pull: "M12 4v13M6 12l6 6 6-6",
  push: "M12 20V7M6 12l6-6 6 6",
  plus: "M12 5v14M5 12h14",
  x: "M6 6l12 12M18 6L6 18",
  folder: "M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z",
  search: "M11 4a7 7 0 1 0 0 14 7 7 0 0 0 0-14zM21 21l-5-5",
  chevron: "M9 6l6 6-6 6",
  down: "M6 9l6 6 6-6",
  more: "M5 12h.01M12 12h.01M19 12h.01",
  check: "M5 12l5 5 9-10",
  refresh: "M20 11a8 8 0 1 0-2.3 5.7M20 4v7h-7",
  menu: "M4 7h16M4 12h16M4 17h16",
  back: "M15 6l-6 6 6 6",
  tag: "M3 12V4h8l10 10-8 8zM7.5 8.5h.01",
  stash: "M4 7h16M6 7v11a2 2 0 0 0 2 2h8a2 2 0 0 0 2-2V7M9 4h6M10 12h4",
  graph: "M7 4v16M7 8c0 5 10 2 10 8M7 4h.01M7 20h.01M17 16h.01",
  edit: "M4 20h4L19 9l-4-4L4 16zM13 7l4 4",
  trash: "M5 7h14M10 11v6M14 11v6M6 7l1 12a2 2 0 0 0 2 2h6a2 2 0 0 0 2-2l1-12M9 7V4h6v3",
  undo: "M9 14L4 9l5-5M4 9h10a6 6 0 0 1 0 12h-3",
  merge: "M6 3v12M6 15a3 3 0 1 0 0 6 3 3 0 0 0 0-6zM6 9a3 3 0 1 0 0-6M18 21a3 3 0 1 0 0-6 3 3 0 0 0 0 6zM18 15c0-6-12-2-12-6",
  copy: "M9 9h10v10H9zM5 15V5h10",
  cloud: "M7 18a4 4 0 0 1-.6-8 5.5 5.5 0 0 1 10.6 1A3.5 3.5 0 0 1 17 18z",
  warn: "M12 4l9 16H3zM12 10v4M12 17h.01",
  logout: "M10 5H5v14h5M15 8l4 4-4 4M19 12H9",
  commit: "M12 8a4 4 0 1 0 0 8 4 4 0 0 0 0-8zM3 12h5M16 12h5",
  sparkle: "M12 3l1.8 5.2L19 10l-5.2 1.8L12 17l-1.8-5.2L5 10l5.2-1.8zM19 16l.7 2.3L22 19l-2.3.7L19 22l-.7-2.3L16 19l2.3-.7z",
  gear: "M12 9a3 3 0 1 0 0 6 3 3 0 0 0 0-6zM19 12l2-1.5-2-3.4-2.4.7a7 7 0 0 0-1.6-.9L14.6 4h-4l-.4 2.9a7 7 0 0 0-1.6.9L6 7.1 4 10.5 6 12l-2 1.5 2 3.4 2.4-.7c.5.4 1 .7 1.6.9l.4 2.9h4l.4-2.9c.6-.2 1.1-.5 1.6-.9l2.4.7 2-3.4z",
  eye: "M2 12s4-7 10-7 10 7 10 7-4 7-10 7S2 12 2 12zM12 9a3 3 0 1 0 0 6 3 3 0 0 0 0-6z",
  eyeoff: "M2 12s4-7 10-7 10 7 10 7-4 7-10 7S2 12 2 12zM12 9a3 3 0 1 0 0 6 3 3 0 0 0 0-6zM4 4l16 16",
  file: "M7 3h7l5 5v13H7zM14 3v5h5M10 13h6M10 17h6",
  panel: "M4 5h16v14H4zM15 5v14",
  list: "M8 6h12M8 12h12M8 18h12M4 6h.01M4 12h.01M4 18h.01",
};

export function Icon({ name, size = 16 }: { name: string; size?: number }) {
  return (
    <svg class="ic" width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
      <path d={P[name] ?? P.more} />
    </svg>
  );
}
