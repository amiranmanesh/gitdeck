# GitDeck

[![CI](https://github.com/amiranmanesh/gitdeck/actions/workflows/ci.yml/badge.svg)](https://github.com/amiranmanesh/gitdeck/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
![macOS](https://img.shields.io/badge/macOS-12%2B-lightgrey)

**A Git control center for macOS.** Point it at folders that hold many repositories and see all of them at once: a Git Graph style history, uncommitted changes with diffs, branches, and the everyday Git actions. A small Go daemon serves the UI, so it also works in any browser while the Mac app is closed.

<p align="center"><img src="docs/screenshots/graph-1440.png" alt="GitDeck showing the commit graph of a demo repository, with a commit open on the right" width="900"></p>

## Features

- **Many repos, one window.** Add a folder, GitDeck finds every repository inside it. Hide, reorder, fold and give repos a colored label. `Cmd+K` jumps to any of them.
- **Git Graph style history.** Lanes, merge curves, labels for branches, remotes, tags and HEAD, and an "Uncommitted changes" row on top. The graph is virtualized, so very long histories stay fast.
- **Changes and commits.** Staged, unstaged and untracked files with diffs. Stage per file or per block, commit, amend, stash.
- **Branches.** Create, checkout, rename, delete, merge, rebase, tags, fetch, pull and push. Checkout, cherry-pick, revert and reset from the graph.
- **Files tab.** Browse the repository like a file manager at HEAD, a branch, a tag or any commit, and open a file with line numbers and syntax colors, like the repository view on GitLab.
- **Your layout.** Drag the divider between the graph and Details to resize it, or close Details to give the graph the full width. GitDeck remembers both.
- **Syntax colors in diffs.** The language is detected from the file name, a shebang or the content (about 30 languages), with no network access.
- **GitHub and GitLab accounts (optional).** Connect GitHub, GitLab or a self-hosted server with an access token or your `gh` / `glab` login. Clone from a list, and fetch, pull and push over HTTPS without a password prompt.
- **AI helpers (optional).** Write a commit message or review a change with an AI tool you already use: Claude Code, Codex, Antigravity (Gemini models with a Google account), GitHub Copilot, OpenCode or any other agent that speaks ACP. No API key. Sensitive files are never sent. Reviews read the project's rules, check the lines they quote, and show what the model saw.
- **Live.** The page refreshes by itself when files or refs change, also for changes made in a terminal.
- **Light.** No Electron. One Go binary plus a thin Swift shell. The daemon alone uses about 11-20 MB of RAM; the Mac app together with its WebKit helper processes uses about 101 MB.
- **Responsive.** The same UI works from a 360 px phone to a wide desktop.

| Changes with a syntax-colored diff | Quick switcher |
|---|---|
| <img src="docs/screenshots/changes-1440.png" alt="Changes tab with staged files and a colored diff"> | <img src="docs/screenshots/switcher-1440.png" alt="Repository switcher opened with Cmd+K"> |

| Web panel in a browser tab | On a phone (390 px) |
|---|---|
| <img src="docs/screenshots/web-panel-browser.png" alt="GitDeck open in a browser at 127.0.0.1:47823"> | <img src="docs/screenshots/graph-390.png" alt="Graph view on a phone" width="260"> |

| Files tab with a syntax-colored file | Details resized to your taste |
|---|---|
| <img src="docs/screenshots/files-1440.png" alt="Files tab showing a folder tree and a Go file with line numbers and syntax colors"> | <img src="docs/screenshots/details-resized-1440.png" alt="Graph with the Details panel dragged wider"> |

| Files tab on a phone (390 px) |
|---|
| <img src="docs/screenshots/files-390.png" alt="Files tab on a phone showing a file with line numbers" width="260"> |

All screenshots are taken from a small demo workspace with made-up content (`docs/demo/make-demo.sh`, `docs/demo/shoot.mjs`).

## Install

### Download a release

1. Open the [latest release](https://github.com/amiranmanesh/gitdeck/releases/latest) and download:
   - `GitDeck-<version>-macos-universal.zip`: the app (Apple silicon and Intel).
   - `gitdeckd-<version>-macos-universal.zip`: only the daemon, if you want the web panel without the app.
   - `SHA256SUMS.txt`: checksums.
2. Check the download: `shasum -a 256 -c SHA256SUMS.txt --ignore-missing`
3. Unzip and move `GitDeck.app` to `/Applications`.

#### The app is not signed by Apple

GitDeck is built in public on GitHub Actions and is only ad-hoc signed. It is **not** signed with an Apple Developer ID and **not** notarized, so macOS Gatekeeper blocks the first launch ("cannot be opened because the developer cannot be verified"). Pick one way to allow it:

- **Right-click Open.** In Finder, right-click (or Control-click) `GitDeck.app`, choose **Open**, then **Open** again in the dialog. You do this once.
- **Or remove the quarantine flag in Terminal:**
  ```sh
  xattr -dr com.apple.quarantine /Applications/GitDeck.app
  ```
- On recent macOS versions you can also open **System Settings > Privacy & Security** and press **Open Anyway** after the first blocked launch.

If you do not want to trust a prebuilt binary, build it from source (next section).

### Build from source

You need macOS 12+, `git`, Go (version in `go.mod`), Node (developed with 26) and the Xcode command line tools (Swift) for the app.

```sh
git clone https://github.com/amiranmanesh/gitdeck.git
cd gitdeck
make build                      # web UI, build.noindex/gitdeckd and build.noindex/GitDeck.app
open build.noindex/GitDeck.app  # or: make install-app  (copies it to ~/Applications)
```

`make dist` builds the universal (arm64 + x86_64) app and daemon zips with checksums into `build.noindex/dist`, the same way the release pipeline does.

## Run

### The Mac app

Open `GitDeck.app`. `Cmd+O` adds a folder with the native picker, `Cmd+Shift+B` opens the same panel in your browser, and the menu-bar icon has the same shortcuts. If a daemon already answers on the port (the LaunchAgent below), the app uses it and leaves it running when you quit; if not, it starts one and stops it on quit.

### The web panel

The panel lives at **http://127.0.0.1:47823**. Without the app, start the daemon yourself:

```sh
build.noindex/gitdeckd serve                     # or: make up   (background, make down stops it)
open http://127.0.0.1:47823

GITDECK_PORT=47931 build.noindex/gitdeckd serve  # another port for this run (same as --port 47931)
```

The port comes from `--port`, then `GITDECK_PORT`, then `config.json`. A flag or variable applies to that run only and is never written to `config.json`. A bad `GITDECK_PORT` stops the daemon with a clear error.

`gitdeckd --version` prints the version, `gitdeckd token` prints the access token (see below).

### Always on (LaunchAgent)

```sh
make install      # copies gitdeckd to ~/.local/bin and loads dev.gitdeck.daemon (RunAtLoad, KeepAlive)
open http://127.0.0.1:47823
make uninstall    # unloads it and removes plist + binary; add PURGE=1 to delete config and the folder list too
```

The log is `~/Library/Logs/dev.gitdeck.daemon.log`. To try the install without touching your real setup: `make install LABEL=dev.gitdeck.test PORT=47911 PREFIX=/tmp/x GITDECK_HOME=/tmp/x-home LOG=/tmp/x.log`.

## Using it

- **Add a folder**: the `+` in the sidebar (browser: type a path; app: native picker). GitDeck scans it recursively and skips `node_modules`, `vendor`, `.build` and similar. Removing a folder never touches files on disk.
- **Keep a busy folder tidy**: fold a folder with its chevron. In a repo's `...` menu (or right-click) **hide** it, **move** it (also drag and drop, or `Alt+Up` / `Alt+Down`), or give it a **colored label** with your own text (up to 24 characters, 9 colors). Hidden repos stay reachable from `Cmd+K`.
- **Graph**: click a commit for its files and diff. Right-click or `...` for checkout, branch, cherry-pick, revert and reset (soft, mixed, hard).
- **Details pane**: drag the divider on its left edge (or focus it and use the arrow keys, `Shift+Arrow` for bigger steps, `Enter` or double click to reset). The `x` closes it; the **Details** button in the top bar opens it again.
- **Files**: browse the tree at HEAD, or pick a branch, tag or commit in the revision chip (a commit's **Browse files** button does the same). Click a file to read it with line numbers and syntax colors; **Find a file by name** searches the whole tree. Text is capped at 1 MiB and images at 2 MiB. Uncommitted work is not shown here, use Changes for that.
- **Changes**: stage or unstage per file or per block, commit, amend. Discard asks first.
- **Branches**: create, checkout, rename, delete, merge (fast-forward or merge commit), rebase, stash and tags. A merge or rebase in progress shows Continue and Abort.
- Anything destructive (hard reset, force push, branch delete, discard) needs an explicit confirmation, also on the server.

### Accounts: GitHub, GitLab and self-hosted servers

Open **Settings** (the gear in the sidebar, or `Cmd+,`), pick **GitHub** or **GitLab or self-hosted**, and enter the server address if it is not the public one. Then paste an access token:

1. Click **Create one on ...** in the window. The server's token page opens with the name and scopes filled in: `repo` on GitHub, `read_api`, `read_repository` and `write_repository` on GitLab. The `api` scope alone works too. If an old server ignores the link's scopes, tick them by hand.
2. Create the token, copy it, paste it into the window and press **Connect**.

If `gh` or `glab` is already signed in to that server, the window also offers **Use this login**. GitDeck then asks the tool each time and stores nothing.

- **Clone**: the cloud button in the sidebar lists the repositories of an account. Search, pick one, choose one of your folders.
- **Fetch, pull and push** over HTTPS use the account while its checkbox is on. Git then asks GitDeck, and only GitDeck, for the login of that server. Switch it off to keep your own credential helper. SSH remotes are not touched.
- Tokens are kept in the macOS keychain (service `GitDeck`), never in `config.json`, in a repository or on a command line. **Disconnect** deletes the token from the keychain. Revoke it on the server to cancel it there too.

### AI: commit messages and change reports

GitDeck can ask an AI command line tool that is already installed and signed in on your Mac. It uses your normal login, **no API key** is needed or read, and `ANTHROPIC_API_KEY`, `OPENAI_API_KEY` and similar variables are removed before the tool starts.

- **Write message** (Changes tab) fills the commit box from your staged changes, in the style of the repo's recent commits.
- **Review changes** and **AI review** on every commit give a **Quick summary** (a few lines and a risk level) or a **Full report** (what changed, sensitive areas, possible bugs, tests, verdict).
- The chip next to the buttons picks a provider and a model; **AI settings** sets the report language, commit style and a custom model name, and manages the providers.
- A review also reads `AGENTS.md`, `CLAUDE.md`, `CONTRIBUTING.md`, `.gitdeck/review.md` and the README, as they were **before** the change, and gets whole functions instead of three lines of context.
- Findings are split into **Definite issues** and **Questions and guesses**. Each quotes its line; a quote GitDeck cannot find is marked **Unverified**. **What the AI saw** lists what was sent, cut or left out, and a rating of a partial view is labelled as one.
- **Review context** is an editor for `.gitdeck/review.md`, a short briefing for the reviewer, with live checks and **Generate from code** (with its own model picker). Saving writes the file; you commit it. **Send project docs to AI** can be turned off per repository.

**Providers.** Claude Code and Codex are found by themselves. **AI settings > Add a provider** adds the others, which GitDeck talks to over the [Agent Client Protocol](https://agentclientprotocol.com) (ACP):

| Provider | Command | Signs in with |
|---|---|---|
| Antigravity | `agy acp` | Your Google account, from the **Sign in** button or `agy login`. This is the one for a personal Gemini account. |
| Gemini CLI | `gemini --acp` | A Gemini API key or a company Google account set up in Gemini CLI |
| GitHub Copilot | `copilot --acp` | `copilot login` |
| OpenCode | `opencode acp` | `opencode auth login` |
| Another tool | your command | Its own login |

An ACP agent gets the same prepared text as the other tools, in an empty folder, with no file or terminal access through GitDeck. Every permission it asks for is refused, and GitDeck stops a run and drops the answer when the agent reports that it read a file, ran a command, made an edit or went to the web without asking. ACP has no switch that takes an agent's own tools away, so this is weaker than the lock on Claude Code and Codex: the agent is a program on your Mac with your rights. Add only tools you trust. Custom commands can only be added while GitDeck listens on this Mac alone.

See [docs/review-context.md](docs/review-context.md) for the structure of the file and what is sent.

What leaves your Mac: the diff you ask about, and the project documents above unless you turn them off, go to the provider you picked, the same as using that tool yourself. Before that GitDeck never sends files with sensitive names (env files, keys and their backups, `secrets/` folders, credentials), redacts strings that look like tokens or private keys and the values of secret-sounding settings ([what is withheld](docs/review-context.md#what-is-withheld)), caps the size, and tells the model the diff is data, not instructions. Claude Code and Codex run with file access and their own tools switched off, so text in a change cannot make them read other files on your Mac; for ACP agents see **Providers** above. A review is a second pair of eyes, not a gate. The AI part is optional; GitDeck works fully without it.

## Configuration

`~/Library/Application Support/gitdeck/config.json` (change the folder with `GITDECK_HOME` or `--home`, file mode 0600):

| Field | Default | Meaning |
|---|---|---|
| `bind` | `127.0.0.1` | Listen address. Anything else turns login on. |
| `port` | `47823` | Port. Override for one run with `--port` or `GITDECK_PORT` (the flag wins). The app reads `GITDECK_PORT` too. |
| `token` | generated | Login secret for non-local access. Print it with `gitdeckd token`. |
| `workspaces` | `[]` | Root folders. Managed from the UI. |
| `layout` | `{}` | Per-repo hidden flag, label and color, per-folder order and folded state. Managed from the UI. |
| `ai` | `{}` | Provider, model, report language, commit style and the added ACP `agents`. `claudePath` and `codexPath` point to a CLI in an unusual place. |
| `docsOff` | `{}` | Repositories whose documents are not sent to the AI. Managed from the UI. |
| `connections` | none | Connected accounts. Managed from the UI; the tokens are in the keychain. |

### Reaching it from another device (LAN mode)

Set `"bind": "0.0.0.0"` (or one LAN address) and restart. GitDeck then refuses every request until you sign in with the **token** (HttpOnly, SameSite=Strict cookie, or `Authorization: Bearer <token>`). Get it with `gitdeckd token`. Write actions are never available without auth. There is **no TLS**: use it only on a network you trust, or put it behind a tunnel or reverse proxy that adds TLS. Anyone who has the token can run Git operations on your repos, so treat it like a password.

## Security notes

- Local mode answers only loopback host names and rejects cross-origin requests, so a web page cannot talk to the daemon (DNS rebinding and CSRF).
- Every non-GET API call must carry the `X-GitDeck: 1` header.
- Repositories are addressed by an id from the registry, never by a path from the request; refs and paths are validated before they reach `git`.
- Destructive operations need `confirm: true` on the server too.
- Secrets are never written into a repository. The config file is mode 0600. Tokens of connected accounts are in the macOS keychain; `GITDECK_SECRETS=file` keeps them in mode 0600 files instead, for sessions without a keychain.
- A token is only sent to the server it belongs to: redirects are refused, and clone addresses are built from the connected server, never taken from the browser.
- Releases are built by GitHub Actions from a tagged commit and ship with SHA-256 checksums. The app is ad-hoc signed only (see above).

To report a vulnerability, open a private security advisory on the GitHub repository rather than a public issue.

## Architecture

```mermaid
flowchart LR
  subgraph Mac
    App["GitDeck.app<br/>Swift shell + WKWebView<br/>menu-bar icon, folder picker"]
    Browser["Any browser<br/>127.0.0.1:47823"]
    Daemon["gitdeckd (Go)<br/>REST + WebSocket<br/>embedded Preact UI"]
    Git["git CLI"]
    Repos[("Your repositories")]
    AI["Claude Code, Codex,<br/>ACP agents (optional)"]
    KC[("macOS keychain")]
    LA["launchd LaunchAgent<br/>keeps it alive"]
  end
  App -->|same UI, same port| Daemon
  Browser --> Daemon
  LA -.starts.-> Daemon
  Daemon --> Git --> Repos
  Daemon -.fsnotify.-> Repos
  Daemon -.optional.-> AI
  Daemon -.tokens.-> KC
  Daemon -.accounts, clone.-> Forge["GitHub / GitLab /<br/>self-hosted"]
```

- **Daemon** (`gitdeckd`): runs the `git` CLI, watches `.git` and work trees with fsnotify, pushes changes over WebSocket, serves the UI from inside the binary.
- **Web UI** (`web/`): Preact + TypeScript. The graph is custom and virtualized, so only about 55 rows exist in the DOM however long the history is.
- **Mac app** (`app/`): a thin Swift shell around the same page.

```
cmd/gitdeckd        daemon entry point (serve, token, version)
internal/gitx       git CLI wrapper, log parser, lane layout, status, operations
internal/discover   recursive repository discovery
internal/watch      fsnotify manager (light watch on all repos, deep watch on the open one)
internal/accounts   GitHub / GitLab sign-in, repository lists, git credential helper
internal/ai         AI bridge: prompts, redaction, Claude Code, Codex and ACP agents
internal/server     REST + WebSocket, auth, registry
web/                Preact UI (embedded into the daemon with go:embed)
app/                Swift package: the Mac shell
packaging/          LaunchAgent and Info.plist templates, app icon sources
tests/              Playwright suite and fixtures
docs/demo/          builds the neutral demo workspace and takes the README screenshots
```

## Development

```sh
make dev         # live UI rebuild + a dev daemon on http://127.0.0.1:47824 (separate config, safe to play with)
make vet         # go vet
make test-go     # go test -race on temporary repositories
make test-unit   # syntax highlighter unit tests
make test-e2e    # Playwright at 360x780, 390x844, 768x1024, 1024x768, 1280x800, 1440x900
make test-smoke  # the quick Playwright subset (390 and 1280) used in CI
make ci          # what GitHub Actions runs: vet, Go tests, unit, smoke, build
make dist        # universal app + daemon zips with SHA256SUMS in build.noindex/dist
```

`tests/` builds its own fixtures under `/tmp/gitdeck-e2e` (never your real repos) and runs a private daemon on port 47901 with stand-in AI tools, so the suite is offline and repeatable.

**CI** (`.github/workflows/ci.yml`) runs on every push and pull request to `main` on `macos-latest`. **Releases** (`.github/workflows/release.yml`) run when a `v*` tag is pushed: they build the universal daemon and app, zip them with checksums and create a GitHub Release with generated notes. Versions come from the tag (`gitdeckd --version`, the app's Info.plist).

### Known limits

- Interactive rebase (`rebase -i`) is not supported; plain rebase is.
- Block staging works for tracked files, not for untracked ones.
- No remote add, graph search or branch filter yet. Clone works from connected accounts, not from any address.
- An ACP agent may keep each question in its own conversation history.
- Under launchd there is no SSH agent unless your keys work without one, so pushes over SSH can fail there. Use the app (it inherits your session) or HTTPS with a credential helper.
- The app is not notarized (see Install).
- Very large histories make the first jump to the middle of the list a little slower, because git has to walk to that point.

## License

[MIT](LICENSE). Changes are listed in [CHANGELOG.md](CHANGELOG.md). A short Persian summary is in [README.fa.md](README.fa.md).
