import { useEffect, useRef, useState } from "preact/hooks";
import { tick } from "./store";

export interface Resource<T> {
  data?: T;
  error?: string;
  loading: boolean;
}

/**
 * Loads data when `deps` change and reloads silently (keeping the old data
 * on screen) every time the live-refresh tick moves.
 */
export function useResource<T>(fn: () => Promise<T>, deps: unknown[], live = true): Resource<T> {
  const t = live ? tick.value : 0;
  const key = JSON.stringify(deps);
  const [state, setState] = useState<{ key: string } & Resource<T>>({ key, loading: true });
  const fnRef = useRef(fn);
  fnRef.current = fn;

  useEffect(() => {
    let alive = true;
    setState((p) => (p.key === key ? { ...p, loading: true } : { key, loading: true }));
    fnRef
      .current()
      .then((data) => alive && setState({ key, data, loading: false }))
      .catch((e: Error) => alive && setState((p) => ({ key, data: p.key === key ? p.data : undefined, error: e.message, loading: false })));
    return () => {
      alive = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key, t]);

  return state.key === key ? state : { loading: true };
}

export function useMedia(query: string): boolean {
  const [m, setM] = useState(() => window.matchMedia(query).matches);
  useEffect(() => {
    const mq = window.matchMedia(query);
    const on = () => setM(mq.matches);
    mq.addEventListener("change", on);
    on();
    return () => mq.removeEventListener("change", on);
  }, [query]);
  return m;
}
