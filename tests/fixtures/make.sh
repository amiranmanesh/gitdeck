#!/bin/bash
# Builds a disposable workspace of git repos for GitDeck tests.
# Usage: make.sh <target-dir>   (refuses anything outside /tmp, /private/tmp or a _scratch folder)
set -eu

T="${1:?usage: make.sh <target-dir>}"
case "$T" in
  /tmp/*|/private/tmp/*|/private/var/folders/*|*/_scratch/*) ;;
  *) echo "refusing to build fixtures outside /tmp or _scratch: $T" >&2; exit 2 ;;
esac

rm -rf "$T"
mkdir -p "$T"
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_SYSTEM=/dev/null
export GIT_AUTHOR_NAME="Ada Tester" GIT_AUTHOR_EMAIL="ada@example.test"
export GIT_COMMITTER_NAME="Ada Tester" GIT_COMMITTER_EMAIL="ada@example.test"
G="git -c init.defaultBranch=main -c commit.gpgsign=false -c core.hooksPath=/dev/null"
n=0
commit() { # commit <repo> <message> [file] [content]
  n=$((n + 1))
  local d=$((1700000000 + n * 3600 * 5))
  export GIT_AUTHOR_DATE="@$d +0000" GIT_COMMITTER_DATE="@$d +0000"
  local f="${3:-file$n.txt}"
  printf '%s\n' "${4:-line $n}" >>"$1/$f"
  $G -C "$1" add -A
  $G -C "$1" commit -q -m "$2"
}

# --- alpha: busy history with branches, merges, tags, a remote ---------------------------
A="$T/alpha"
mkdir -p "$A"
$G -C "$A" init -q
commit "$A" "Initial commit" README.md "# alpha"
commit "$A" "Add parser skeleton" parser.go "package alpha"
$G -C "$A" tag v0.1.0
$G -C "$A" switch -q -c feature/login
commit "$A" "Login form" login.go
commit "$A" "Login validation" login.go
$G -C "$A" switch -q main
commit "$A" "Fix parser edge case" parser.go "// fix"
$G -C "$A" switch -q -c feature/billing
commit "$A" "Billing model" billing.go
$G -C "$A" switch -q main
$G -C "$A" merge -q --no-ff feature/login -m "Merge branch 'feature/login'"
commit "$A" "Tune logging" log.go
$G -C "$A" switch -q feature/billing
commit "$A" "Billing totals" billing.go
$G -C "$A" switch -q main
$G -C "$A" merge -q --no-ff feature/billing -m "Merge branch 'feature/billing'"
$G -C "$A" tag -a v0.2.0 -m "Second release"
commit "$A" "Prepare 0.3" CHANGELOG.md "## 0.3"
$G -C "$A" switch -q -c hotfix/crash
commit "$A" "Hotfix crash on empty input" parser.go "// hotfix"
$G -C "$A" switch -q main
# a bare remote so ahead/behind and remote branch labels exist
$G clone -q --bare "$A" "$T/_remotes/alpha.git"
$G -C "$A" remote add origin "$T/_remotes/alpha.git"
$G -C "$A" fetch -q origin
$G -C "$A" branch -q -u origin/main main
commit "$A" "Local only change" local.txt
commit "$A" "Another local change" local.txt
# dirty tree: staged, unstaged, untracked, deleted
printf 'staged change\n' >>"$A/parser.go"
$G -C "$A" add parser.go
printf '\nunstaged change\n' >>"$A/README.md"
printf 'package alpha\n// brand new\n' >"$A/newfile.go"
printf 'scratch notes\n' >"$A/notes.txt"
$G -C "$A" stash list >/dev/null

# --- nested/beta: clean repo ---------------------------------------------------------------
B="$T/nested/beta"
mkdir -p "$B"
$G -C "$B" init -q
commit "$B" "Initial commit" README.md "# beta"
commit "$B" "Add config" config.json '{"a":1}'

# --- nested/deep/gamma: mid-merge with a conflict ------------------------------------------
C="$T/nested/deep/gamma"
mkdir -p "$C"
$G -C "$C" init -q
commit "$C" "Initial commit" shared.txt "base"
$G -C "$C" switch -q -c topic
printf 'topic side\n' >"$C/shared.txt"
$G -C "$C" commit -q -am "Topic edits shared.txt"
$G -C "$C" switch -q main
printf 'main side\n' >"$C/shared.txt"
$G -C "$C" commit -q -am "Main edits shared.txt"
$G -C "$C" merge topic >/dev/null 2>&1 || true

# --- delta: a repo to be mutated by tests (commit, branch, discard) -----------------------
D="$T/delta"
mkdir -p "$D"
$G -C "$D" init -q
commit "$D" "Initial commit" README.md "# delta"
commit "$D" "Add main" main.go "package main"
printf 'one\ntwo\nthree\nfour\nfive\nsix\nseven\neight\nnine\nten\n' >"$D/numbers.txt"
$G -C "$D" add numbers.txt
$G -C "$D" commit -q -m "Add numbers"
printf 'one\nTWO\nthree\nfour\nfive\nsix\nseven\neight\nNINE\nten\n' >"$D/numbers.txt"
printf 'draft\n' >"$D/todo.txt"

# --- must be skipped by discovery -----------------------------------------------------------
S="$T/nested/node_modules/skipme"
mkdir -p "$S"
$G -C "$S" init -q
commit "$S" "should never show" a.txt

echo "fixtures ready in $T"
