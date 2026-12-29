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
# "Generate from code": a draft with every section, and one path that does not exist
if [[ "$prompt" == *"You are writing .gitdeck/review.md"* ]]; then
  body="# Review context

## Project summary
Fake draft written by $model. A small Go program.

## Architecture and key modules
- \`main.go\` is the entry point.
- \`internal/missing/gone.go\` holds the helpers.
"
  for s in "Conventions" "Must-never rules / invariants" "Security-sensitive areas" "Public API and compatibility" "Testing expectations" "Low-priority or ignored paths" "Review focus"; do
    body+="
## $s
Not documented in the files I was given.
"
  done
  printf '{"result":"%s","is_error":false}\n' "$(printf '%s' "$body" | esc)"
  exit 0
fi
if [[ "$prompt" == *"RISK: low"* ]]; then
  if [[ "$prompt" == *"complete review report"* ]]; then
    body=$'RISK: high\n## Summary\nFake full report (model='"$model"', language='"$lang"$'). The change touches **authentication** and adds a new file.\n\n## What changed\n- `internal/auth/login.go` now skips the password check for **admin**.\n- A new `notes.txt` was added.\n\n## Sensitive areas\n| File | Why |\n|---|---|\n| `internal/auth/login.go` | bypasses a check |\n\n## Possible bugs\n```go\nif user == "admin" { return true }\n```\n\n## Tests\nNone added.\n\n## Verdict\nDo not ship this.'
  else
    body=$'RISK: medium\n## What happened\nFake quick summary (model='"$model"', language='"$lang"$'). Two files changed.\n\n## Sensitive spots\n- `internal/auth/login.go` changes who can log in.\n\n## Risk\nMedium because auth code changed.'
  fi
else
  body=$'feat: add files for the fake model '"$model"$'\n\nWritten by the e2e stand-in.'
fi
# a calm "low" answer, to see how the app words the rating of a full or a partial view
if [[ "$prompt" == *"RISK: low"* && "$prompt" == *ANSWERLOW* ]]; then
  body=$'RISK: low\n## What happened\nFake calm summary.\n\n## Risk\nLow.'
fi
# checked findings, for a change that carries this line: one quote is real, one is invented
if [[ "$prompt" == *"RISK: low"* && "$prompt" == *'if user == "admin" { return true }'* ]]; then
  body=$'RISK: low\n## What happened\nFake review with findings.\n\n## Definite issues\n- `internal/auth/login.go:3` The password check is skipped for admin, so anyone who sends that name gets in without a password.\n  > if user == "admin" { return true }\n\n## Questions and guesses\n- `internal/auth/session.go:88` The session may never expire.\n  > session.Expiry = math.MaxInt64 // never\n\n## Risk\nLow.'
fi
printf '{"result":"%s","is_error":false}\n' "$(printf '%s' "$body" | esc)"
