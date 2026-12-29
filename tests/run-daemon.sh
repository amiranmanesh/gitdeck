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
# "agy" is a stand-in ACP agent that is signed out at first; gh and glab exist but have no login
mkdir -p "$E/bin" "$E/acp"
touch "$E/acp/signed-out"
printf '#!/bin/sh\nexec python3 "%s" --state "%s"\n' "$HERE/fixtures/fake-acp.py" "$E/acp" > "$E/bin/agy"
printf '#!/bin/sh\nexit 1\n' | tee "$E/bin/gh" > "$E/bin/glab"
chmod +x "$E/bin/"*
export PATH="$E/bin:$PATH"
export GITDECK_SECRETS=file # tokens of the fake accounts must not reach the real keychain
cat > "$E/home/config.json" <<JSON
{"ai":{"claudePath":"$HERE/fixtures/fake-claude.sh","codexPath":"$HERE/fixtures/fake-codex.sh"}}
JSON
exec "$E/gitdeckd" serve --home "$E/home" --port "$PORT"
