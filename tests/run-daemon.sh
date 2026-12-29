#!/bin/bash
# Starts a throwaway gitdeckd for the e2e suite: fresh fixtures under /tmp, own port, own config home.
set -eu
HERE="$(cd "$(dirname "$0")" && pwd)"
ROOT="$(cd "$HERE/.." && pwd)"
E=/tmp/gitdeck-e2e
PORT="${GITDECK_E2E_PORT:-47901}"
export PATH=/opt/homebrew/bin:$PATH
export GOPROXY="${GOPROXY:-https://proxy.golang.org,direct}"
rm -rf "$E"
mkdir -p "$E"
"$HERE/fixtures/make.sh" "$E/ws" >&2
(cd "$ROOT" && go build -o "$E/gitdeckd" ./cmd/gitdeckd) >&2
# the AI buttons talk to stand-in CLIs, never to the real Claude Code or Codex
mkdir -p "$E/home" "$E/codex-home"
cat > "$E/codex-home/models_cache.json" <<JSON
{"models":[{"slug":"gpt-fake-1","display_name":"GPT Fake 1","visibility":"list","supported_reasoning_levels":[{"effort":"low"}]},{"slug":"gpt-hidden","display_name":"Hidden","visibility":"hide"}]}
JSON
export CODEX_HOME="$E/codex-home"
cat > "$E/home/config.json" <<JSON
{"ai":{"claudePath":"$HERE/fixtures/fake-claude.sh","codexPath":"$HERE/fixtures/fake-codex.sh"}}
JSON
exec "$E/gitdeckd" serve --home "$E/home" --port "$PORT"
