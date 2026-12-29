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
exec "$E/gitdeckd" serve --home "$E/home" --port "$PORT"
