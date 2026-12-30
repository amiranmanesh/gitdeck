# Changelog

All notable changes to GitDeck are listed here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses [Semantic Versioning](https://semver.org/).

## Unreleased

### Added
- **Accounts**: connect GitHub, GitLab and self-hosted servers (GitLab, GitHub Enterprise) with an access token, created from a link with everything filled in, or with the login of `gh` / `glab`. Tokens are kept in the macOS keychain.
- **Clone** a repository from a connected account into one of your folders, with search and progress.
- **Fetch, pull and push over HTTPS** use the connected account, per account and only for its server.
- **More AI providers** over the Agent Client Protocol (ACP): Antigravity, Gemini CLI, GitHub Copilot, OpenCode and custom commands, with a check, sign-in from the app where the tool offers it, and the models of each tool.
- **Settings** window for accounts and AI (gear in the sidebar, `Cmd+,`, and **Settings…** in the app menu).

### Fixed
- `Escape` in a question on top of another window closes the question only.

## [0.1.0] - 2026-12-29

First public release.

### Security
- The AI tools cannot read files from your Mac: Claude Code runs without tools and `@path` mentions are defused, and Codex runs with no access to the disk and without your MCP servers, hooks or plugins.
- One rule keeps secret files out of reviews, commit messages and **Generate from code**: env files under any name (`prod.env`, `env.prod`, `config/env.yaml`, `env/` folders), key files and their backups (`*id_rsa*`, `*id_ed25519*`, `*id_ecdsa*`, `*.pem.bak`, `*.p12`, `*.pfx`, `*.keystore`), Terraform state and `*.tfvars`, `kubeconfig`, `service-account*.json`, `.docker/config.json`, `.npmrc`, `.pypirc`, `.netrc` and everything under `secrets/` or `.secrets/`.
- Secret values in the text that is sent are redacted: quoted or not, short or with spaces, on the same line or the following ones (YAML blocks and lists, Kubernetes `name`/`value` pairs), and after `--password` or `--token`. The context file editor warns about the same patterns.

### Added
- **Multi-repo workspace**: add folders, repositories are discovered recursively; quick switcher (`Cmd+K`) with fuzzy search over name, path and branch.
- **Git Graph style history**: lanes, merge curves, labels for branches, remotes, tags and HEAD, an "Uncommitted changes" row, virtualized rendering for very long histories.
- **Changes**: staged, unstaged and untracked files, per-file and per-block staging, commit, amend, stash, discard with confirmation.
- **Branches and tags**: create, checkout, rename, delete, merge (fast-forward or merge commit), rebase with Continue and Abort, fetch, pull and push with a remote picker.
- **Commit actions** from the graph: checkout, new branch, cherry-pick, revert, reset (soft, mixed, hard).
- **Sidebar management**: hide, reorder (menu, drag and drop, `Alt+Arrow`), fold folders, and colored labels with custom text.
- **Resizable and closable Details**: drag the divider between the graph and Details (arrow keys work too, double click resets; the width is remembered), and close Details when it is empty or when a commit is selected to give the graph the whole width. A **Details** button in the top bar brings it back.
- **Files tab**: browse the repository like a file manager at HEAD, a branch, a tag or any commit ("Browse files" on a commit). Lazy folders, keyboard navigation, find-a-file filter, resizable list, and a viewer with line numbers, syntax colors, image preview and messages for binary, empty and very large files.
- **Syntax colors** in diffs for about 30 languages, detected from file name, shebang or content, with a language chip to turn colors off.
- **AI helpers (optional)**: commit message writer, quick summary and full report for changes and commits, through the Claude Code or Codex CLI (no API key); sensitive files withheld and secrets redacted before anything is sent.
- **Web panel** on `127.0.0.1:47823`, usable in any browser; live refresh over WebSocket when files or refs change.
- **Mac app** (SwiftUI/WKWebView shell) with menu-bar icon and native folder picker; **LaunchAgent** (`make install`) to keep the panel always on.
- **LAN mode**: binding beyond localhost requires a token (HttpOnly cookie or Bearer header).
- **Security**: loopback-only Host and Origin checks (DNS rebinding and CSRF), `X-GitDeck` header on writes, repos addressed by id, server-side confirmation for destructive operations.
- **Responsive UI** from 360 px phones to wide desktops, covered by Playwright tests at six viewports.
- **Release pipeline**: GitHub Actions CI (vet, Go tests, UI build, Playwright smoke, app build) and a tag-driven release workflow that builds a universal (arm64 + x86_64) app and daemon with SHA-256 checksums; `gitdeckd --version`.
- Reviews read `.gitdeck/review.md`, `AGENTS.md`, `CLAUDE.md`, `CONTRIBUTING.md` and the README from the revision before the change.
- Whole enclosing functions are sent instead of three lines of context, and code takes the size budget before tests and documentation.
- Findings are split into **Definite issues** and **Questions and guesses**; each quoted line is checked and marked **Unverified** when it is not there.
- A **What the AI saw** panel. When part of a change was cut or left out, the risk level says **partial view** with the number of files left out. A shortened README or rules file gets its own note instead.
- **Review context**: view and edit `.gitdeck/review.md` with live checks, compare, reset to template, and **Generate from code** with its own model picker. Nothing is committed for you.
- A per-repository switch, **Send project docs to AI**.

### Fixed before release (QA findings)
- Building from source no longer leaves a second GitDeck.app for Spotlight to list: build output is in `build.noindex/`.
- Only the top-level `build/`, `dist/`, `vendor/`, `node_modules/` and `coverage/` folders are treated as generated, so a source file such as `scripts/build/release.sh` is reviewed.
- The daemon honours `GITDECK_PORT` and `GITDECK_HOME`, not only `--port`; overrides are never saved to `config.json`.
- The Details overlay at 700-1279 px no longer covers the top bar: tabs and Fetch/Pull/Push stay visible, and back/forward or a deep link does not reopen it.
- An offline banner with automatic reconnect (1 s to 8 s backoff) and a **Retry now** button appears when the daemon or an API call is unreachable.
- Accessible names for the checkboxes in dialogs and the commit form, a visible focus ring on the graph grid, one "Close details" button instead of two, and the commit hash plus copy button stay on one line at 360 px.
- Adding a folder can no longer put your whole home folder or `/` in the workspace by mistake: the folder picker ignores late answers for a folder you already left and starts clean each time, "Use this folder" stays off until the typed path is opened, and the daemon asks for confirmation (HTTP 409 `broad_root`) before accepting `$HOME` or `/`.
- On short landscape screens (for example 740x360) the Changes list keeps a usable height and the commit box scrolls into reach.
- README: corrected the memory figures (daemon alone about 11-20 MB, the app with its WebKit helpers about 101 MB) and refreshed the screenshots with the Files tab and resizable Details.

### Known limits
- The app is ad-hoc signed only and not notarized: see the README for the Gatekeeper step.
- No interactive rebase, clone, remote add, graph search or branch filter yet.

[0.1.0]: https://github.com/amiranmanesh/gitdeck/releases/tag/v0.1.0
