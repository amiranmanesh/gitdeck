export function splitPath(p: string): { dir: string; name: string } {
  const i = p.lastIndexOf("/");
  return i < 0 ? { dir: "", name: p } : { dir: p.slice(0, i + 1), name: p.slice(i + 1) };
}

const MON = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
const p2 = (n: number) => String(n).padStart(2, "0");

/** Compact date for the graph column: time today, day+time this year, else day+year. */
export function shortDate(sec: number, now = new Date()): string {
  const d = new Date(sec * 1000);
  if (d.toDateString() === now.toDateString()) return `${p2(d.getHours())}:${p2(d.getMinutes())}`;
  const base = `${d.getDate()} ${MON[d.getMonth()]}`;
  if (d.getFullYear() === now.getFullYear()) return `${base} ${p2(d.getHours())}:${p2(d.getMinutes())}`;
  return `${base} ${d.getFullYear()}`;
}

export function fullDate(sec: number): string {
  const d = new Date(sec * 1000);
  return `${d.getDate()} ${MON[d.getMonth()]} ${d.getFullYear()}, ${p2(d.getHours())}:${p2(d.getMinutes())}`;
}

export function ago(sec: number, now = Date.now()): string {
  const s = Math.max(0, Math.round(now / 1000 - sec));
  if (s < 60) return "just now";
  const m = Math.round(s / 60);
  if (m < 60) return `${m} min ago`;
  const h = Math.round(m / 60);
  if (h < 24) return `${h} h ago`;
  const d = Math.round(h / 24);
  if (d < 30) return `${d} d ago`;
  const mo = Math.round(d / 30);
  if (mo < 12) return `${mo} mo ago`;
  return `${Math.round(mo / 12)} y ago`;
}

/** Lower is better, -1 means no match. Substring beats subsequence. */
export function fuzzy(hay: string, needle: string): number {
  hay = hay.toLowerCase();
  needle = needle.toLowerCase();
  if (!needle) return 0;
  const at = hay.indexOf(needle);
  if (at >= 0) return at;
  let i = 0;
  let score = 100;
  for (const ch of hay) {
    if (ch === needle[i]) {
      i++;
      score++;
      if (i === needle.length) return score;
    }
  }
  return -1;
}

export function plural(n: number, one: string, many = one + "s") {
  return `${n} ${n === 1 ? one : many}`;
}

export async function copyText(s: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(s);
    return true;
  } catch {
    const ta = document.createElement("textarea");
    ta.value = s;
    ta.style.position = "fixed";
    ta.style.opacity = "0";
    document.body.appendChild(ta);
    ta.select();
    let ok = false;
    try {
      ok = document.execCommand("copy");
    } catch {
      /* ignore */
    }
    ta.remove();
    return ok;
  }
}
