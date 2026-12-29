import { useEffect, useState } from "preact/hooks";
import { connections, hostOf, KIND_NAME, loadConnections, openClone, problem } from "../accounts";
import { api } from "../api";
import { toast } from "../store";
import type { Connection, ConnectionKind, ConnectOptions } from "../types";
import { confirm } from "../ui";
import { Rich } from "./Modal";

type Problem = { message: string; hint?: string } | null;

export function Problem({ p }: { p: Problem }) {
  if (!p) return null;
  return (
    <div class="setproblem" role="alert">
      <strong>{p.message}</strong>
      {p.hint && (
        <span>
          <Rich text={p.hint} />
        </span>
      )}
    </div>
  );
}

const METHOD_NAME = { token: "access token", cli: "command line login" } as const;

function AccountRow({ c }: { c: Connection }) {
  const host = hostOf(c.url);
  const setUseGit = async (on: boolean) => {
    try {
      await api.updateConnection(c.id, on);
      await loadConnections();
    } catch (e) {
      toast("err", problem(e).message);
    }
  };
  const remove = async () => {
    const ok = await confirm({
      title: `Disconnect ${c.login} on ${host}?`,
      message: c.method === "cli" ? "GitDeck stops using this account. Your command line login stays." : `GitDeck deletes its token from your keychain. To cancel the token itself, revoke it on ${host}. Cloned repositories stay on your disk.`,
      submit: "Disconnect",
    });
    if (!ok) return;
    try {
      await api.removeConnection(c.id);
      await loadConnections();
    } catch (e) {
      toast("err", problem(e).message);
    }
  };
  return (
    <li class="setrow" data-account={c.login}>
      <div class="setmain">
        <strong>{c.login}</strong>
        <span class="dimtxt">
          {KIND_NAME[c.kind]}, {host}, {METHOD_NAME[c.method]}
        </span>
        <label class="field check">
          <input type="checkbox" checked={c.useGit} onChange={(e) => setUseGit((e.target as HTMLInputElement).checked)} />
          <span class="flabel">Use for fetch, pull and push over HTTPS</span>
        </label>
      </div>
      <div class="setact">
        <button class="btn sm" onClick={() => openClone(c.id)}>
          Clone a repository
        </button>
        <button class="btn sm" onClick={remove}>
          Disconnect
        </button>
      </div>
    </li>
  );
}

function ConnectForm({ kind, onClose }: { kind: ConnectionKind; onClose: () => void }) {
  const [url, setUrl] = useState(`https://${kind}.com`);
  const [opt, setOpt] = useState<ConnectOptions | null>(null);
  const [token, setToken] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<Problem>(null);

  useEffect(() => {
    let live = true;
    setOpt(null);
    const t = setTimeout(async () => {
      try {
        const o = await api.connectOptions(kind, url);
        if (!live) return;
        setOpt(o);
        setErr(null);
      } catch (e) {
        if (live) setErr(problem(e));
      }
    }, 350);
    return () => {
      live = false;
      clearTimeout(t);
    };
  }, [url]);

  const connect = async (method: "token" | "cli") => {
    setBusy(true);
    setErr(null);
    try {
      const c = await api.connect({ kind, url, method, token: method === "token" ? token : undefined });
      toast("ok", `Connected ${c.login} on ${hostOf(c.url)}`);
      await loadConnections().catch(() => {});
      onClose();
    } catch (e) {
      setErr(problem(e));
      setBusy(false);
    }
  };

  return (
    <form
      class="setform"
      onSubmit={(e) => {
        e.preventDefault();
        void connect("token");
      }}
    >
      <label class="field">
        <span class="flabel">Server address</span>
        <input type="text" value={url} autocomplete="off" spellcheck={false} onInput={(e) => setUrl((e.target as HTMLInputElement).value)} />
        <span class="fhint">{kind === "gitlab" ? "For a self-hosted GitLab, enter its address, such as https://gitlab.example.com" : "Change this only for GitHub Enterprise"}</span>
      </label>
      {url.trim().startsWith("http://") && <p class="setwarn">This address has no encryption. Your token can be read by others on the network.</p>}
      {opt?.cliReady && (
        <div class="setact">
          <span>
            <code>{opt.cli}</code> is already signed in to {hostOf(opt.url)}.
          </span>
          <button type="button" class="btn" disabled={busy} onClick={() => connect("cli")}>
            Use this login
          </button>
        </div>
      )}
      <label class="field">
        <span class="flabel">Access token</span>
        <input type="password" value={token} autocomplete="off" onInput={(e) => setToken((e.target as HTMLInputElement).value)} />
        <span class="fhint">Saved in your macOS keychain.</span>
      </label>
      <p>
        No token yet?{" "}
        <a href={opt?.tokenUrl} target="_blank" rel="noreferrer noopener">
          Create one on {opt ? hostOf(opt.url) : "the server"}
        </a>
        {" "}
        and paste it here. The right scopes are already ticked.
        {kind === "gitlab" && (
          <>
            {" "}
            On an old GitLab, tick <code>api</code> yourself.
          </>
        )}
      </p>
      <button type="submit" class="btn primary" disabled={busy || !token.trim()}>
        {busy ? "Connecting…" : "Connect"}
      </button>
      <Problem p={err} />
    </form>
  );
}

export function AccountsTab() {
  const [adding, setAdding] = useState<ConnectionKind | null>(null);
  const [err, setErr] = useState<Problem>(null);
  useEffect(() => {
    loadConnections().catch((e) => setErr(problem(e)));
  }, []);
  const list = connections.value;
  return (
    <>
      <Problem p={err} />
      {list && list.length === 0 && !adding && <p class="dimtxt">Connect an account to clone its repositories, and to fetch, pull and push over HTTPS without a password prompt.</p>}
      {list && list.length > 0 && (
        <ul class="setlist" aria-label="Connected accounts">
          {list.map((c) => (
            <AccountRow key={c.id} c={c} />
          ))}
        </ul>
      )}
      <section class="setsec">
        <h3>Connect an account</h3>
        <div class="setact" role="group" aria-label="Server type">
          {(["github", "gitlab"] as ConnectionKind[]).map((k) => (
            <button key={k} class="btn" aria-pressed={adding === k} onClick={() => setAdding(adding === k ? null : k)}>
              {k === "gitlab" ? "GitLab or self-hosted" : "GitHub"}
            </button>
          ))}
        </div>
        {adding && <ConnectForm key={adding} kind={adding} onClose={() => setAdding(null)} />}
      </section>
    </>
  );
}
