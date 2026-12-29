import { useState } from "preact/hooks";
import { api, ApiError } from "../api";
import { session, start } from "../store";

export function Login() {
  const [token, setToken] = useState("");
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);

  const submit = async (e: Event) => {
    e.preventDefault();
    if (!token.trim() || busy) return;
    setBusy(true);
    setErr("");
    try {
      await api.login(token.trim());
      session.value = { ...(session.value ?? { authRequired: true, version: "" }), authRequired: true, authed: true };
      await start();
    } catch (ex) {
      const a = ex as ApiError;
      setErr(a.status === 429 ? a.message : a.status === 401 ? "That token is not right. Run gitdeckd token on the Mac to print the current one." : a.message);
    } finally {
      setBusy(false);
    }
  };

  return (
    <main class="login">
      <form class="logincard" onSubmit={submit}>
        <svg viewBox="0 0 32 32" width="34" height="34" aria-hidden="true">
          <path d="M10 7v18M10 13c0 6 12 2 12 9" fill="none" stroke="var(--l0)" stroke-width="2.6" stroke-linecap="round" />
          <circle cx="10" cy="7" r="3" fill="var(--l1)" />
          <circle cx="10" cy="25" r="3" fill="var(--l2)" />
          <circle cx="22" cy="22" r="3" fill="var(--accent)" />
        </svg>
        <h1>Sign in to GitDeck</h1>
        <p class="dimtxt">This GitDeck is reachable over the network, so it asks for the access token. It is stored in the config file on the Mac.</p>
        <label class="field">
          <span class="flabel">Access token</span>
          <input type="password" autocomplete="current-password" value={token} onInput={(e) => setToken((e.target as HTMLInputElement).value)} autoFocus />
        </label>
        {err && <div class="inlineerr" role="alert">{err}</div>}
        <button class="btn primary" type="submit" disabled={!token.trim() || busy}>
          {busy ? "Signing in…" : "Sign in"}
        </button>
      </form>
    </main>
  );
}
