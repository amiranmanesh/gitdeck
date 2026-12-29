# gitdeck

A personal Git control center for macOS. Point it at folders that hold many repositories and see all of them at once: a Git Graph style history, uncommitted changes, branches, and a full set of Git actions. It stays reachable in any browser while the Mac app is closed.

![graph](docs/screenshots/graph-1440.png)

## How it fits together

```
GitDeck.app (SwiftUI shell, WKWebView, menu-bar icon, native folder picker)
        │  same UI, same port
        ▼
gitdeckd  (one Go binary: git CLI wrapper + REST/WebSocket + embedded Preact UI)
        │  127.0.0.1:47823   (launchd LaunchAgent keeps it alive)
        ▼
git CLI on your repos          browser: http://127.0.0.1:47823
```

- **Daemon** (`gitdeckd`): runs the `git` CLI, watches `.git` and work trees with fsnotify, pushes changes over WebSocket, serves the UI from inside the binary. About 11 MB resident when idle.
- **Web UI** (`web/`): Preact + TypeScript, no UI framework beyond that. The graph is our own code and virtualized, so only about 55 rows exist in the DOM however long the history is.
- **Mac app** (`app/`): a thin shell. If a daemon already answers on the port (the LaunchAgent), it uses it and leaves it running when you quit. If not, it starts one and stops it on quit. No Electron.

## Requirements

macOS 12+, git, Go (version in `go.mod`, developed with 1.27), a recent Node (developed with 26) and the Xcode command line tools (Swift) for the app.

## Quick start

```sh
make dev          # UI live rebuild + daemon on http://127.0.0.1:47824 (separate config, safe to play with)
make build        # web UI, build/gitdeckd and build/GitDeck.app
make up           # run the built daemon in the background on :47823 (make down stops it)
```

If `go get` cannot reach the default Go proxy, run with `GOPROXY=https://proxy.golang.org,direct make build` (this is the Makefile default).

### Always-on web panel (LaunchAgent)

```sh
make install      # copies gitdeckd to ~/.local/bin and loads dev.gitdeck.daemon (RunAtLoad, KeepAlive)
open http://127.0.0.1:47823
make uninstall    # unloads it and removes plist + binary; add PURGE=1 to delete config and workspace list too
```

Override for testing without touching your real setup: `make install LABEL=dev.gitdeck.test PORT=47911 PREFIX=/tmp/x GITDECK_HOME=/tmp/x-home LOG=/tmp/x.log`.

The log is `~/Library/Logs/dev.gitdeck.daemon.log`.

### The Mac app

```sh
make build
open build/GitDeck.app          # or: make install-app  (copies to ~/Applications)
```

The app is **not signed or notarized**. On first launch, right-click it and choose Open. Cmd+O adds a folder with the native picker; Cmd+Shift+B opens the same panel in your browser; the menu-bar icon has the same shortcuts.

## Using it

- **Add a folder**: the `+` in the sidebar (browser: type or browse a path; app: native picker). gitdeck scans it recursively and skips `node_modules`, `vendor`, `.build` and similar. Remove a folder with its `x`; files on disk are never touched.
- **Switch fast**: `Cmd+K` (or `Ctrl+K`) opens the switcher with fuzzy search over name, path and branch.
- **Graph**: lanes, merge curves, labels for branches, remotes, tags and HEAD, and an "Uncommitted changes" row on top. Click a commit for its files and diff. Right-click or the `...` button for checkout, branch, cherry-pick, revert, reset (soft, mixed, hard) and more.
- **Changes**: staged, unstaged and untracked files with diffs. Stage or unstage per file or per block, commit, amend. Discard asks first.
- **Branches**: create, checkout, rename, delete, merge (fast-forward or merge commit), rebase, stash, tags. Fetch, pull and push have a remote picker. A merge or rebase in progress shows Continue and Abort.
- Anything destructive (hard reset, force push, branch delete, discard) needs an explicit confirmation.
- The page refreshes by itself when files or refs change, also for changes made in a terminal.

## Configuration

`~/Library/Application Support/gitdeck/config.json` (override the folder with `GITDECK_HOME`, file mode 0600):

| Field | Default | Meaning |
|---|---|---|
| `bind` | `127.0.0.1` | Listen address. Anything else turns login on. |
| `port` | `47823` | Port. Also `--port` or `GITDECK_PORT` (app). |
| `token` | generated | Login secret for non-local access. Print with `build/gitdeckd token`. |
| `workspaces` | `[]` | Root folders. Managed from the UI. |

### Reaching it from another device

Set `"bind": "0.0.0.0"` (or a specific LAN address) and restart. gitdeck then refuses every request until you sign in with the token (cookie, HttpOnly + SameSite=Strict, or `Authorization: Bearer <token>`). There is no TLS: use it on a trusted network or put it behind a tunnel or reverse proxy that adds TLS. Write actions are never available without auth.

## Security model

- Local mode answers only loopback host names and rejects cross-origin requests, so a web page cannot talk to the daemon (DNS rebinding and CSRF).
- Every non-GET API call must carry the `X-GitDeck: 1` header.
- Repositories are addressed by an id from the registry, never by a path from the request, and refs and paths are validated before reaching git.
- Destructive operations need `confirm: true` on the server side as well.
- Tokens and secrets are never written into the repo.

## Tests

```sh
make test-go      # go test -race ./... on temporary repositories
make test-e2e     # Playwright at 360x780, 390x844, 768x1024, 1024x768, 1280x800 and 1440x900
make test         # vet + both
```

`tests/` builds its own fixtures under `/tmp/gitdeck-e2e` (never your real repos) and runs a private daemon on port 47901. Screenshots land in `tests/shots/`. A 58,000 commit repository benchmark lives in `tests/e2e/perf.spec.ts` (`npx playwright test --project=perf`).

## Layout

```
cmd/gitdeckd     daemon entry point (serve, token, version)
internal/gitx    git CLI wrapper, log parser, lane layout (graph), status, operations
internal/discover   recursive repository discovery
internal/watch   fsnotify manager, debounced, light watch on .git plus deep watch on the open repo
internal/server  REST + WebSocket, auth, registry
web/             Preact UI (embedded into the daemon with go:embed)
app/             Swift package: the Mac shell
packaging/       LaunchAgent and Info.plist templates
tests/           Playwright suite and fixtures
```

## Known limits

- Interactive rebase (`rebase -i`) is not supported; plain rebase is.
- Block staging works for tracked files, not for untracked ones.
- No clone, remote add, graph search or branch filter yet.
- Under launchd there is no SSH agent unless your keys work without one, so pushes over SSH can fail there. Use the app (it inherits your session) or HTTPS with a credential helper.
- The app is unsigned and built for the machine architecture only.
- A very large history makes the first jump to the middle of the list slower, because git has to walk to that point (about half a second to two seconds on 58,000 commits).
