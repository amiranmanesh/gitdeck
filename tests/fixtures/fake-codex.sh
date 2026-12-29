#!/bin/bash
# Stand-in for the `codex` CLI in the e2e suite.
case "$1" in
  --version) echo "codex-cli 9.9.9"; exit 0 ;;
  login) echo "Logged in using ChatGPT"; exit 0 ;;
esac
out=""; model=default; prev=""
for a in "$@"; do
  [ "$prev" = "-o" ] && out="$a"
  [ "$prev" = "-m" ] && model="$a"
  prev="$a"
done
prompt="$(cat)"
if [[ "$prompt" == *"You are writing .gitdeck/review.md"* ]]; then
  printf '# Review context\n\n## Project summary\nFake Codex draft (model=%s).\n' "$model" > "$out"
elif [[ "$prompt" == *"RISK: low"* ]]; then
  printf 'RISK: low\n## What happened\nFake Codex review (model=%s). Small change.\n\n## Sensitive spots\nNone found.\n\n## Risk\nLow.\n' "$model" > "$out"
else
  printf 'chore: codex says hi (%s)' "$model" > "$out"
fi
