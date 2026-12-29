import { useEffect, useState } from "preact/hooks";
import { problem, settingsTab } from "../accounts";
import { aiInfo, aiInfoError, loadAi, modelLabel, ready, saveSettings } from "../ai";
import { api } from "../api";
import { toast } from "../store";
import type { AiPreset, AiProvider, AiSettings } from "../types";
import { confirm } from "../ui";
import { Problem } from "./Accounts";
import { Rich } from "./Modal";

type Act = (key: string, fn: () => Promise<{ ready?: boolean; hint?: string } | void>, okText?: string) => void;

function ProviderRow({ p, busy, act }: { p: AiProvider; busy: string; act: Act }) {
  const remove = async () => {
    if (await confirm({ title: `Remove ${p.name}?`, message: "GitDeck stops using it. The tool and its login stay on your Mac.", submit: "Remove", danger: false })) act(p.id, async () => void (await api.agentRemove(p.id)));
  };
  const working = busy === p.id;
  return (
    <li class="setrow" data-provider={p.id}>
      <div class="setmain">
        <strong>{p.name}</strong>
        <span class={ready(p) ? "setok" : "dimtxt"}>
          {working ? "Checking…" : ready(p) ? "Ready" : p.installed ? "Not ready" : "Not installed"}
          {p.version ? `, version ${p.version}` : ""}
        </span>
        {!ready(p) && p.hint && (
          <span class="sethint">
            <Rich text={p.hint} />
          </span>
        )}
      </div>
      {p.acp && (
        <div class="setact">
          {p.canLogin && p.installed && !p.loggedIn && (
            <button class="btn sm primary" disabled={!!busy} onClick={() => act(p.id, () => api.agentLogin(p.id), `${p.name} is ready`)}>
              Sign in
            </button>
          )}
          <button class="btn sm" disabled={!!busy} onClick={() => act(p.id, () => api.agentCheck(p.id), `${p.name} is ready`)}>
            Check again
          </button>
          <button class="btn sm" disabled={!!busy} onClick={remove}>
            Remove
          </button>
        </div>
      )}
    </li>
  );
}

function PresetRow({ p, busy, act }: { p: AiPreset; busy: string; act: Act }) {
  return (
    <li class="setrow" data-preset={p.id}>
      <div class="setmain">
        <strong>{p.name}</strong>
        <span class="dimtxt">{p.about}</span>
      </div>
      <div class="setact">
        {p.installed ? (
          <button class="btn sm" aria-label={`Add ${p.name}`} disabled={!!busy} onClick={() => act(p.id, () => api.agentAdd({ preset: p.id }), `${p.name} added`)}>
            {busy === p.id ? "Checking…" : "Add"}
          </button>
        ) : (
          <a class="btn sm" href={p.install} target="_blank" rel="noreferrer noopener">
            How to install
          </a>
        )}
      </div>
    </li>
  );
}

function CustomForm({ busy, act }: { busy: string; act: Act }) {
  const [name, setName] = useState("");
  const [command, setCommand] = useState("");
  return (
    <form
      class="setform"
      onSubmit={(e) => {
        e.preventDefault();
        act("custom", async () => {
          const r = await api.agentAdd({ name, command });
          setName("");
          setCommand("");
          return r;
        }, `${name} added`);
      }}
    >
      <label class="field">
        <span class="flabel">Name</span>
        <input type="text" value={name} maxLength={40} autocomplete="off" onInput={(e) => setName((e.target as HTMLInputElement).value)} />
      </label>
      <label class="field">
        <span class="flabel">Command that starts it in ACP mode</span>
        <input type="text" value={command} placeholder="goose acp" autocomplete="off" spellcheck={false} onInput={(e) => setCommand((e.target as HTMLInputElement).value)} />
        <span class="fhint">GitDeck runs this program on your Mac. Add only tools you trust.</span>
      </label>
      <button type="submit" class="btn" disabled={!!busy || !name.trim() || !command.trim()}>
        {busy === "custom" ? "Checking…" : "Add provider"}
      </button>
    </form>
  );
}

function Defaults({ s, providers }: { s: AiSettings; providers: AiProvider[] }) {
  const known = !s.provider || !!providers.find((p) => p.id === s.provider)?.models.some((m) => m.id === s.model);
  const [provider, setProvider] = useState(s.provider);
  const [model, setModel] = useState(known ? s.model : "");
  const [custom, setCustom] = useState(known ? "" : s.model);
  const [lang, setLang] = useState(s.lang);
  const [style, setStyle] = useState(s.style);
  const models = providers.find((p) => p.id === provider)?.models ?? [];

  // a provider that was removed cannot stay selected
  useEffect(() => {
    if (provider && !providers.some((p) => p.id === provider)) {
      setProvider("");
      setModel("");
    }
  }, [providers]);

  const save = async () => {
    const other = provider ? custom.trim() : "";
    if (other && !/^[A-Za-z0-9][A-Za-z0-9._:/-]{0,63}$/.test(other)) {
      toast("err", "That model name is not valid", "Use letters, digits and . _ : / - only.");
      return;
    }
    if (await saveSettings({ provider, model: other || model, lang, style })) {
      toast("ok", "AI settings saved", modelLabel(aiInfo.value));
      settingsTab.value = "";
    }
  };
  const val = (e: Event) => (e.target as HTMLSelectElement).value;
  return (
    <form
      class="setform"
      onSubmit={(e) => {
        e.preventDefault();
        void save();
      }}
    >
      <div class="setgrid">
        <label class="field">
          <span class="flabel">Provider</span>
          <select
            value={provider}
            onChange={(e) => {
              setProvider(val(e));
              setModel("");
              setCustom("");
            }}
          >
            <option value="">Auto: the first one that is ready</option>
            {providers.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name + (ready(p) ? "" : p.installed ? " (not ready)" : " (not installed)")}
              </option>
            ))}
          </select>
        </label>
        <label class="field">
          <span class="flabel">Model</span>
          <select value={model} disabled={!provider} onChange={(e) => setModel(val(e))}>
            {(provider ? models : [{ id: "", name: "Default" }]).map((m) => (
              <option key={m.id} value={m.id}>
                {m.name}
              </option>
            ))}
          </select>
        </label>
        <label class="field">
          <span class="flabel">Report language</span>
          <select value={lang} onChange={(e) => setLang(val(e) as AiSettings["lang"])}>
            <option value="en">English</option>
            <option value="fa">Persian (فارسی), code terms stay in English</option>
          </select>
        </label>
        <label class="field">
          <span class="flabel">Commit message style</span>
          <select value={style} onChange={(e) => setStyle(val(e) as AiSettings["style"])}>
            <option value="auto">Follow this repository's recent commits</option>
            <option value="conventional">Conventional Commits (feat: fix: ...)</option>
            <option value="plain">Plain sentence</option>
          </select>
        </label>
        {provider && (
          <label class="field">
            <span class="flabel">Other model name (optional)</span>
            <input type="text" value={custom} autocomplete="off" spellcheck={false} onInput={(e) => setCustom((e.target as HTMLInputElement).value)} />
          </label>
        )}
      </div>
      <div class="dactions">
        <button type="submit" class="btn primary">
          Save
        </button>
      </div>
    </form>
  );
}

export function AiTab() {
  const [busy, setBusy] = useState("");
  const [err, setErr] = useState<{ message: string; hint?: string } | null>(null);
  const [custom, setCustom] = useState(false);
  useEffect(() => {
    void loadAi(true);
  }, []);
  const info = aiInfo.value;
  const act: Act = async (key, fn, okText) => {
    setBusy(key);
    setErr(null);
    try {
      const r = await fn();
      await loadAi(true);
      if (okText && r?.ready) toast("ok", okText);
    } catch (e) {
      setErr(problem(e));
    } finally {
      setBusy("");
    }
  };
  if (!info) return aiInfoError.value ? <Problem p={{ message: aiInfoError.value }} /> : <p class="dimtxt">Looking for AI tools…</p>;
  const presets = info.presets.filter((p) => !info.providers.some((x) => x.id === p.id));
  return (
    <>
      <p class="dimtxt">
        GitDeck uses AI tools that are signed in on this Mac. No API key is needed. The changes you ask about go to the provider you pick. Files such as .env and keys are never sent.
      </p>
      <Defaults s={info.settings} providers={info.providers} />
      <section class="setsec">
        <div class="sethead">
          <h3>Providers</h3>
          <button class="linkbtn" disabled={!!busy} onClick={() => act("all", async () => {})}>
            Refresh
          </button>
        </div>
        <Problem p={err} />
        <ul class="setlist" aria-label="AI providers">
          {info.providers.map((p) => (
            <ProviderRow key={p.id} p={p} busy={busy} act={act} />
          ))}
        </ul>
      </section>
      <section class="setsec">
        <h3>Add a provider</h3>
        {presets.length > 0 && (
          <ul class="setlist" aria-label="Providers to add">
            {presets.map((p) => (
              <PresetRow key={p.id} p={p} busy={busy} act={act} />
            ))}
          </ul>
        )}
        {info.customAllowed && (
          <button class="linkbtn setmore" aria-expanded={custom} onClick={() => setCustom(!custom)}>
            Another tool that speaks ACP
          </button>
        )}
        {custom && info.customAllowed && <CustomForm busy={busy} act={act} />}
      </section>
    </>
  );
}
