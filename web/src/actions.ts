import { api } from "./api";
import { current, currentId, runOp, toast } from "./store";
import type { Refs } from "./types";
import { ask, confirm, type Field } from "./ui";

/** Every repository change the UI can request. Dialogs live here so the graph,
 *  the branch list and the toolbar behave the same way. */

export const short = (h: string) => h.slice(0, 7);

const curBranch = () => current.value?.summary.branch || "HEAD";

export async function getRefs(): Promise<Refs | null> {
  try {
    return await api.refs(currentId.value);
  } catch (e) {
    toast("err", (e as Error).message);
    return null;
  }
}

export function checkout(ref: string, opts: { detach?: boolean; track?: boolean } = {}) {
  return runOp({ op: "checkout", ref, ...opts }, opts.detach ? `Detached HEAD at ${ref.length > 20 ? short(ref) : ref}` : `Switched to ${ref}`);
}

export async function createBranch(start?: string, startLabel?: string) {
  const v = await ask({
    title: "Create branch",
    message: start ? `New branch starts at ${startLabel ?? short(start)}.` : `New branch starts at the current commit.`,
    fields: [
      { name: "name", label: "Branch name", placeholder: "feature/short-name", required: true },
      { name: "checkout", label: "Switch to the new branch", type: "checkbox", value: true },
    ],
    submit: "Create branch",
  });
  if (!v) return;
  const name = String(v.name).trim();
  await runOp({ op: "branch-create", name, start: start ?? "", checkout: !!v.checkout }, `Branch ${name} created`);
}

export async function renameBranch(name: string) {
  const v = await ask({
    title: "Rename branch",
    fields: [{ name: "newName", label: "New name", value: name, required: true }],
    submit: "Rename",
  });
  if (!v) return;
  const newName = String(v.newName).trim();
  if (!newName || newName === name) return;
  await runOp({ op: "branch-rename", name, newName }, `Renamed to ${newName}`);
}

export async function deleteBranch(name: string) {
  const v = await ask({
    title: `Delete branch ${name}?`,
    message: "The branch label is removed. Commits stay reachable from the reflog for a while.",
    fields: [{ name: "force", label: "Delete even if it is not merged", type: "checkbox", value: false }],
    submit: "Delete branch",
    danger: true,
  });
  if (!v) return;
  await runOp({ op: "branch-delete", name, force: !!v.force, confirm: true }, `Branch ${name} deleted`);
}

export async function deleteRemoteBranch(remote: string, name: string) {
  const ok = await confirm({
    title: `Delete ${remote}/${name} on the server?`,
    message: `This runs git push ${remote} --delete ${name}. Other people lose the branch too.`,
    submit: "Delete on remote",
  });
  if (ok) await runOp({ op: "remote-branch-delete", remote, name, confirm: true }, `${remote}/${name} deleted`);
}

export async function merge(ref: string, label = ref) {
  const v = await ask({
    title: `Merge ${label} into ${curBranch()}`,
    fields: [
      {
        name: "mode",
        label: "How to merge",
        type: "select",
        value: "ff",
        options: [
          { value: "ff", label: "Fast-forward when possible" },
          { value: "noff", label: "Always create a merge commit" },
          { value: "squash", label: "Squash into one change (no commit yet)" },
          { value: "ffonly", label: "Fast-forward only (fail otherwise)" },
        ],
      },
    ],
    submit: "Merge",
  });
  if (v) await runOp({ op: "merge", ref, mode: String(v.mode) }, `Merged ${label}`);
}

export async function rebase(ref: string, label = ref) {
  const ok = await confirm({
    title: `Rebase ${curBranch()} onto ${label}?`,
    message: "Your commits are replayed on top of it and get new hashes. If you already pushed this branch you will need a force push afterwards.",
    submit: "Rebase",
    danger: false,
  });
  if (ok) await runOp({ op: "rebase", ref }, `Rebased onto ${label}`);
}

export async function cherryPick(hash: string, parents: number) {
  let mainline = 0;
  if (parents > 1) {
    const v = await ask({
      title: "Cherry-pick a merge commit",
      message: "Choose which parent counts as the mainline.",
      fields: [{ name: "m", label: "Mainline parent", type: "select", value: "1", options: Array.from({ length: parents }, (_, i) => ({ value: String(i + 1), label: `Parent ${i + 1}` })) }],
      submit: "Cherry-pick",
    });
    if (!v) return;
    mainline = Number(v.m);
  }
  await runOp({ op: "cherry-pick", ref: hash, mainline }, `Cherry-picked ${short(hash)}`);
}

export async function revert(hash: string, parents: number) {
  let mainline = 0;
  if (parents > 1) {
    const v = await ask({
      title: "Revert a merge commit",
      message: "Choose which parent counts as the mainline.",
      fields: [{ name: "m", label: "Mainline parent", type: "select", value: "1", options: Array.from({ length: parents }, (_, i) => ({ value: String(i + 1), label: `Parent ${i + 1}` })) }],
      submit: "Revert",
    });
    if (!v) return;
    mainline = Number(v.m);
  }
  await runOp({ op: "revert", ref: hash, mainline }, `Reverted ${short(hash)}`);
}

export async function reset(ref: string, mode: "soft" | "mixed" | "hard", label = short(ref)) {
  const text = {
    soft: "Moves the branch only. Everything after it stays staged.",
    mixed: "Moves the branch and unstages changes. Files on disk stay as they are.",
    hard: "Moves the branch and throws away every uncommitted change in tracked files. This cannot be undone.",
  }[mode];
  const ok = await confirm({ title: `Reset ${curBranch()} to ${label} (${mode})?`, message: text, submit: `Reset ${mode}`, danger: mode === "hard" });
  if (ok) await runOp({ op: "reset", ref, mode, confirm: true }, `Reset to ${label}`);
}

export async function createTag(ref?: string) {
  const v = await ask({
    title: "Create tag",
    message: ref ? `Tag points at ${short(ref)}.` : "Tag points at the current commit.",
    fields: [
      { name: "name", label: "Tag name", placeholder: "v1.0.0", required: true },
      { name: "annotation", label: "Message (makes it an annotated tag)", type: "textarea" },
    ],
    submit: "Create tag",
  });
  if (!v) return;
  const name = String(v.name).trim();
  await runOp({ op: "tag-create", name, ref: ref ?? "", annotation: String(v.annotation ?? "").trim() }, `Tag ${name} created`);
}

export async function deleteTag(name: string) {
  const ok = await confirm({ title: `Delete tag ${name}?`, message: "Only the local tag is removed.", submit: "Delete tag" });
  if (ok) await runOp({ op: "tag-delete", name, confirm: true }, `Tag ${name} deleted`);
}

export async function pushTag(name: string, remoteNames: string[]) {
  const remote = await pickRemote(remoteNames, `Push tag ${name}`);
  if (remote) await runOp({ op: "push-tag", remote, name }, `Tag ${name} pushed to ${remote}`);
}

export async function stashPush() {
  const v = await ask({
    title: "Stash changes",
    message: "Saves your uncommitted work and gives you a clean tree.",
    fields: [
      { name: "message", label: "Message (optional)", placeholder: "work in progress" },
      { name: "untracked", label: "Include untracked files", type: "checkbox", value: true },
    ],
    submit: "Stash",
  });
  if (v) await runOp({ op: "stash-push", message: String(v.message ?? "").trim(), includeUntracked: !!v.untracked }, "Changes stashed");
}

export const stashApply = (index: number) => runOp({ op: "stash-apply", index }, "Stash applied");
export const stashPop = (index: number) => runOp({ op: "stash-pop", index }, "Stash applied and removed");
export async function stashDrop(index: number) {
  const ok = await confirm({ title: `Drop stash ${index}?`, message: "The stashed changes are deleted.", submit: "Drop stash" });
  if (ok) await runOp({ op: "stash-drop", index, confirm: true }, "Stash dropped");
}

export const sequence = (op: "continue" | "abort" | "skip", okText: string) => runOp({ op }, okText);

// ---- network -----------------------------------------------------------------

async function pickRemote(names: string[], title: string): Promise<string | null> {
  if (names.length === 0) {
    toast("err", "This repository has no remote.", "Add one in a terminal: git remote add origin <url>");
    return null;
  }
  if (names.length === 1) return names[0];
  const v = await ask({ title, fields: [{ name: "remote", label: "Remote", type: "select", value: names[0], options: names.map((n) => ({ value: n, label: n })) }], submit: "Continue" });
  return v ? String(v.remote) : null;
}

export async function fetchAll(prune = false) {
  await runOp({ op: "fetch", prune }, prune ? "Fetched and pruned all remotes" : "Fetched all remotes");
}

export async function pull(mode: "merge" | "rebase" | "ffonly") {
  await runOp({ op: "pull", mode }, "Pulled");
}

/** Push the current branch; first push of a branch sets its upstream. */
export async function push(force = false) {
  const s = current.value?.summary;
  if (!s || s.detached || !s.branch) {
    toast("err", "Nothing to push from a detached HEAD.", "Create or switch to a branch first.");
    return;
  }
  if (force) {
    const ok = await confirm({
      title: `Force push ${s.branch}?`,
      message: "This rewrites the branch on the server (with lease: it fails if someone else pushed meanwhile).",
      submit: "Force push",
    });
    if (!ok) return;
  }
  if (s.upstream) {
    await runOp({ op: "push", force, confirm: force }, force ? "Force pushed" : "Pushed");
    return;
  }
  const refs = await getRefs();
  if (!refs) return;
  const remote = await pickRemote(refs.remoteNames, `Push ${s.branch} to`);
  if (!remote) return;
  await runOp({ op: "push", remote, branch: s.branch, setUpstream: true, force, confirm: force }, `Pushed ${s.branch} to ${remote}`);
}

/** Full control dialog: remote, branch and flags. */
export async function netDialog(kind: "fetch" | "pull" | "push") {
  const refs = await getRefs();
  if (!refs) return;
  if (refs.remoteNames.length === 0) {
    toast("err", "This repository has no remote.", "Add one in a terminal: git remote add origin <url>");
    return;
  }
  const s = current.value?.summary;
  const remotes = refs.remoteNames.map((n) => ({ value: n, label: n }));
  const fields: Field[] = [{ name: "remote", label: "Remote", type: "select", value: refs.remoteNames[0], options: kind === "fetch" ? [{ value: "", label: "All remotes" }, ...remotes] : remotes }];
  if (kind !== "fetch") fields.push({ name: "branch", label: "Branch", type: "text", value: s?.branch ?? "" });
  const extra: Field[] =
    kind === "fetch"
      ? [
          { name: "prune", label: "Prune branches deleted on the server", type: "checkbox", value: false },
          { name: "tags", label: "Fetch all tags", type: "checkbox", value: false },
        ]
      : kind === "pull"
        ? [{ name: "mode", label: "How to integrate", type: "select", value: "merge", options: [{ value: "merge", label: "Merge" }, { value: "rebase", label: "Rebase" }, { value: "ffonly", label: "Fast-forward only" }] }]
        : [
            { name: "setUpstream", label: "Track this remote branch", type: "checkbox", value: !s?.upstream },
            { name: "tags", label: "Push all tags", type: "checkbox", value: false },
            { name: "force", label: "Force (with lease)", type: "checkbox", value: false },
          ];
  const v = await ask({ title: { fetch: "Fetch", pull: "Pull", push: "Push" }[kind], fields: [...fields, ...extra], submit: { fetch: "Fetch", pull: "Pull", push: "Push" }[kind], danger: false });
  if (!v) return;
  const force = kind === "push" && !!v.force;
  if (force) {
    const ok = await confirm({ title: "Force push?", message: "This rewrites the branch on the server (with lease).", submit: "Force push" });
    if (!ok) return;
  }
  const base = { remote: String(v.remote), branch: String(v.branch ?? "").trim() };
  if (kind === "fetch") await runOp({ op: "fetch", remote: base.remote, prune: !!v.prune, tags: !!v.tags }, "Fetched");
  else if (kind === "pull") await runOp({ op: "pull", ...base, mode: String(v.mode) }, "Pulled");
  else await runOp({ op: "push", ...base, setUpstream: !!v.setUpstream, tags: !!v.tags, force, confirm: force }, "Pushed");
}
