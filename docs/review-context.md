# Review context

A review that only sees the changed lines misses the point of the project. GitDeck therefore sends the project's own documents with every review, and lets you keep one short file written for the reviewer: `.gitdeck/review.md`.

## What a review reads

| Source | Read from | Cap |
|---|---|---|
| `.gitdeck/review.md` | the base revision (before the change) | 8 KB |
| `AGENTS.md`, `CLAUDE.md`, `CONTRIBUTING.md` | the base revision | 8 KB each |
| `README.md` | the base revision, badges and images removed | 6 KB |
| Changed code | the change, widened to whole functions | 80 KB (quick), 180 KB (full) |

- All documents together stay under 24 KB (quick summary) or 32 KB (full report).
- They are read **as they were before the change**, so a commit cannot rewrite the rules it is reviewed by. A document the change itself adds is sent marked **unverified**.
- Code takes the size budget first, then tests, then documentation.
- Secret-like values are redacted, and files with sensitive names are never sent (see below).
- The **What the AI saw** panel under each report lists every document and changed file: sent in full, cut or left out.
- When part of the change is cut or left out, the report shows **partial view** next to the risk level, with the number of files left out, and a low rating is not shown in green.
- A README or rules file shortened to fit is background, not part of the change. It gets its own note (for example "README.md trimmed to 6 KB") and does not make the view partial.

## What is withheld

The same rule covers reviews, commit messages and **Generate from code**.

**Files whose content is never sent** (a review still lists their names and line counts):

| Kind | Examples |
|---|---|
| Env files | `.env`, `.env.local`, `prod.env`, `env.prod`, `config/env.yaml`, `config/app.env`, any name ending in `env` |
| Keys and key stores | `*.pem`, `*.key`, `*.p12`, `*.pfx`, `*.keystore`, `*.jks`, `*id_rsa*`, `*id_ed25519*`, `*id_ecdsa*`, also as `*.pem.bak` or `*.key.*` |
| Folders | everything under `secrets/`, `.secrets/`, `env/` or `.env/` |
| Credential files | `secrets.*`, `credentials*`, `.npmrc`, `.pypirc`, `.netrc`, `.pgpass`, `.htpasswd`, `.docker/config.json`, `tokens.json`, `service-account*.json` |
| Infrastructure | `terraform.tfstate*`, `*.tfvars`, `kubeconfig`, `.kube/config` |

Templates such as `.env.example` or `terraform.tfvars.example` are sent, and so are public keys (`id_rsa.pub`) and code or documentation that is only named after env (`env.go`, `env.md`). The rule goes by the name, so it also holds back harmless files that match it, such as `cache.key.ts` or source code inside a `secrets/` or `env/` folder.

**Values inside the text that is sent** are replaced by `[REDACTED]`:

- private key blocks, well-known token shapes, passwords inside URLs and `Authorization: Bearer ...`;
- `KEY=value`, `KEY: value` and `"key": "value"` where the key name says it is secret: `password`, `passwd`, `passphrase`, `pass`, `pwd`, `secret`, `token`, `api_key`, `private_key`, `access_key` or `_auth`, also when the value is short or has spaces;
- command line flags such as `--password x` and `--token x`;
- in configuration and documentation files, values on the following lines: `password: |`, a list under `tokens:`, and the `name: DB_PASSWORD` / `value:` pair of Kubernetes manifests. Source code files are masked line by line only.

References such as `${DB_PASSWORD}` stay, and so do keys that only describe a secret, such as `token_type` or `password_file`. This works on patterns, so a secret under an unrelated name can get through: keep secrets out of the repository. The **Review context** editor warns about the same patterns.

**Left out as generated:** the top-level folders `build/`, `dist/`, `vendor/`, `node_modules/` and `coverage/`, lockfiles, minified files, `.map`, `.snap`, `.svg` and generated Go files. A folder of the same name deeper in the tree, such as `scripts/build/`, is read as source.

## Findings are checked

Reports split findings into **Definite issues** and **Questions and guesses**, and ask the model to quote the line each one is about. GitDeck looks for that line in the change or in the file. A finding whose quote is not there, or has no quote, is marked **Unverified**. A quote of several lines counts only when those lines follow each other in the same order. A found quote proves the line exists, not that the model is right about it.

## The context file

Open it from **Review context** (next to the AI buttons, in the review window, or in the model menu). You can edit it, compare it with the saved version, reset it to the template, or draft it from the code.

**Save** writes the file into the working tree only. It shows up in Changes and you commit it yourself. Because reviews read the base revision, an edit applies to reviews of *later* changes once it is committed. Until then it is sent as unverified when the change under review adds it.

### Structure

```markdown
---
version: 1
generated_by: manual
model: none
date: 2026-01-31
---

# Review context

## Project summary
## Architecture and key modules
## Conventions
## Must-never rules / invariants
## Security-sensitive areas
## Public API and compatibility
## Testing expectations
## Low-priority or ignored paths
## Review focus
```

| Section | What belongs there |
|---|---|
| Project summary | What the project is and who uses it, in two or three sentences. |
| Architecture and key modules | The main parts and what each does, with their paths in backticks. |
| Conventions | Errors, naming, layering, where tests live, commit style. |
| Must-never rules / invariants | Things a change must never do or break. The most useful section. |
| Security-sensitive areas | Authentication, secrets, outside input, running commands, file access. |
| Public API and compatibility | Endpoints, config keys, file formats, database schema others depend on. |
| Testing expectations | What must be tested and how to run the tests. |
| Low-priority or ignored paths | Generated, vendored or example code. |
| Review focus | What you want a reviewer to look at first. |

### Rules

- **Short**: about 8 KB. A longer file is cut when it is sent.
- **Facts only**: what the code and documents show. No guesses, no generic advice.
- **Real paths**: paths in backticks must exist in the repository.
- **No secrets**: the file is committed and sent to the AI provider.

The editor checks these as you type and warns about: missing front matter or a front matter field, a missing or empty section, a file that is too long, a path that does not exist, and secret-like strings (the same patterns that are redacted). Warnings never block saving. A bare file name (`handlers.go`) is accepted when a file of that name exists; a partial path (`server/handlers.go`) is reported. Globs such as `web/**/*.tsx` are accepted when something matches.

## Generate from code

Pick a model (a stronger one than your review model pays off here) and click **Generate from code**. GitDeck sends:

- the list of tracked paths,
- the existing context file, `AGENTS.md`, `CLAUDE.md`, `CONTRIBUTING.md` and the README,
- manifests (`go.mod`, `package.json`, `Makefile` and the like) and entry files (`main.go`, `server.ts`, ...),
- a few more source files when the project has few of the above.

At most 40 files, 8 KB each, 90 KB in total, with the same withholding and redaction as a review. Untracked files are not sent. The draft opens in the editor with the list of files that were sent and the warnings of the validator. **Nothing is saved until you click Save.** Read it: a model can state things that are not true.

## Turning documents off

**Send project docs to AI** is on by default and set per repository. Off means reviews send only the changes, and generation reads code and manifests only. The setting lives in GitDeck's own config, not in the repository.

## What the AI tools may do

The prompt holds everything the model is allowed to see. GitDeck starts Claude Code and Codex with their tools switched off or locked in:

- **Claude Code**: no tools, `@path` mentions in the text are not expanded into file contents, and reads outside an empty working folder are blocked.
- **Codex**: a permission profile that cannot read the disk outside its empty working folder, your `~/.codex` settings ignored, and MCP servers, apps, plugins and hooks switched off.

**ACP agents** (Antigravity, Gemini CLI, GitHub Copilot, OpenCode, custom commands) have no such switch in the protocol. GitDeck starts them in the same empty folder, offers no file or terminal access, refuses every permission they ask for, and stops the run without showing an answer when they report a tool that ran without asking. This depends on what the agent reports, so it is a weaker guarantee: use Claude Code or Codex for changes from people you do not trust.

A change under review is untrusted text. Without these limits a line in a diff could make a tool read a file from your Mac and send it to the provider. `internal/ai/sandbox_test.go` checks the arguments on every run; `GITDECK_REAL_CLI=1 go test ./internal/ai -run Real` plants a canary file and asks the installed tools (Claude Code, Codex and Antigravity) for it (this uses your own subscription).

Two consequences: a custom `model_provider` in `~/.codex/config.toml` is not used (only `model` is read), and a Codex release too old to know these options refuses to run instead of running without them. Claude Code still loads your own user settings, including your hooks.
