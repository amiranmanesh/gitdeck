#!/bin/bash
# Stand-in for the `claude` CLI in the e2e suite: no network, no login, canned answers.
case "$1" in
  --version) echo "9.9.9 (Fake Claude Code)"; exit 0 ;;
  auth) echo '{"loggedIn":true,"authMethod":"claude.ai","email":"someone@example.test"}'; exit 0 ;;
esac
model=default
prev=""
for a in "$@"; do [ "$prev" = "--model" ] && model="$a"; prev="$a"; done
prompt="$(cat)"
case "$prompt" in *SLOWPLEASE*) sleep 60 ;; esac
case "$prompt" in *FAILPLEASE*) echo '{"result":"The fake model refused.","is_error":true}'; exit 1 ;; esac
lang=English
case "$prompt" in *"in Persian (Farsi)"*) lang=Persian ;; esac
esc() { python3 -c 'import json,sys; sys.stdout.write(json.dumps(sys.stdin.read())[1:-1])'; }
if [[ "$prompt" == *"RISK: low"* ]]; then
  if [[ "$prompt" == *"complete review report"* ]]; then
    body=$'RISK: high\n## Summary\nFake full report (model='"$model"', language='"$lang"$'). The change touches **authentication** and adds a new file.\n\n## What changed\n- `internal/auth/login.go` now skips the password check for **admin**.\n- A new `notes.txt` was added.\n\n## Sensitive areas\n| File | Why |\n|---|---|\n| `internal/auth/login.go` | bypasses a check |\n\n## Possible bugs\n```go\nif user == "admin" { return true }\n```\n\n## Tests\nNone added.\n\n## Verdict\nDo not ship this.'
  else
    body=$'RISK: medium\n## What happened\nFake quick summary (model='"$model"', language='"$lang"$'). Two files changed.\n\n## Sensitive spots\n- `internal/auth/login.go` changes who can log in.\n\n## Risk\nMedium because auth code changed.'
  fi
else
  body=$'feat: add files for the fake model '"$model"$'\n\nWritten by the e2e stand-in.'
fi
printf '{"result":"%s","is_error":false}\n' "$(printf '%s' "$body" | esc)"
