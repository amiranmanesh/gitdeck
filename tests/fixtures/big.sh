#!/bin/bash
# Builds a repo with N commits (default 50000), side branches and merges, via git fast-import.
# Usage: big.sh <target-dir> [N]    (refuses anything outside /tmp or a _scratch folder)
set -eu
T="${1:?usage: big.sh <target-dir> [N]}"
N="${2:-50000}"
case "$T" in
  /tmp/*|/private/tmp/*|/private/var/folders/*|*/_scratch/*) ;;
  *) echo "refusing to build outside /tmp or _scratch: $T" >&2; exit 2 ;;
esac
rm -rf "$T"
mkdir -p "$T"
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_SYSTEM=/dev/null
git -C "$T" init -q -b main
python3 - "$N" <<'PY' | git -C "$T" fast-import --quiet
import sys
n = int(sys.argv[1])
who = ["Ada Tester <ada@example.test>", "Linus Fixture <linus@example.test>", "Grace Sample <grace@example.test>"]
t0 = 1600000000
out = sys.stdout
def commit(ref, mark, i, msg, frm=None, merge=None):
    a = who[i % 3]
    ts = t0 + i * 600
    body = msg.encode()
    out.write(f"commit {ref}\nmark :{mark}\nauthor {a} {ts} +0000\ncommitter {a} {ts} +0000\ndata {len(body)}\n{msg}\n")
    if frm: out.write(f"from :{frm}\n")
    if merge: out.write(f"merge :{merge}\n")
    c = f"content {i}\n"
    out.write(f"M 644 inline f.txt\ndata {len(c)}\n{c}")
    out.write("\n")
mark = 0
tip = None
i = 0
pending = None  # (branch tip mark, merge at i)
while i < n:
    if pending and i >= pending[1]:
        mark += 1
        commit("refs/heads/main", mark, i, f"Merge branch 'topic-{i}' into main", frm=tip, merge=pending[0])
        tip = mark; pending = None; i += 1
        continue
    if i % 25 == 5 and not pending:
        btip = tip
        for k in range(4):
            mark += 1
            commit("refs/heads/tmp", mark, i + k, f"topic work {i}.{k}", frm=btip)
            btip = mark
        pending = (btip, i + 6)
    mark += 1
    commit("refs/heads/main", mark, i, f"Change {i}: tweak module {i % 97}", frm=tip)
    tip = mark
    i += 1
for k in range(0, 20):
    out.write(f"reset refs/tags/v{k}.0\nfrom :{1 + k * max(1, mark // 20)}\n\n")
PY
git -C "$T" update-ref -d refs/heads/tmp || true
git -C "$T" checkout -q -f main
echo "big repo ready: $(git -C "$T" rev-list --count HEAD) commits in $T"
