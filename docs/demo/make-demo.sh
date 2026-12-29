#!/bin/bash
# Builds the neutral demo workspace used for the README screenshots.
# Fictional people, fictional projects, example.com addresses. Usage: make-demo.sh <dir under /tmp>
set -eu
T="${1:?usage: make-demo.sh <dir under /tmp>}"
case "$T" in /tmp/*|/private/tmp/*) ;; *) echo "refusing to build outside /tmp: $T" >&2; exit 2 ;; esac
rm -rf "$T"; mkdir -p "$T"
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_SYSTEM=/dev/null
G="git -c init.defaultBranch=main -c commit.gpgsign=false -c core.hooksPath=/dev/null"
BASE=$(date -u -j -f "%Y-%m-%d %H:%M" "2026-11-02 09:00" +%s)
n=0
who() { case "$1" in
  mara) A_NAME="Mara Quinn"; A_MAIL="mara@example.com" ;;
  jon)  A_NAME="Jon Reyes";  A_MAIL="jon@example.com" ;;
  sam)  A_NAME="Sam Okoye";  A_MAIL="sam@example.com" ;;
esac
  export GIT_AUTHOR_NAME="$A_NAME" GIT_AUTHOR_EMAIL="$A_MAIL" GIT_COMMITTER_NAME="$A_NAME" GIT_COMMITTER_EMAIL="$A_MAIL"; }
tick() { n=$((n + 1)); local d=$((BASE + n * 3600 * 7)); export GIT_AUTHOR_DATE="@$d +0000" GIT_COMMITTER_DATE="@$d +0000"; }
put() { mkdir -p "$(dirname "$1/$2")"; cat >"$1/$2"; }          # put <repo> <file> < content
ci() { who "$2"; tick; $G -C "$1" add -A; $G -C "$1" commit -q -m "$3"; }  # ci <repo> <person> <message>
merge() { who "$2"; tick; $G -C "$1" merge -q --no-ff "$3" -m "$4"; }      # merge <repo> <person> <branch> <message>
sw() { $G -C "$1" switch -q "$2"; }
nb() { $G -C "$1" switch -q -c "$2"; }

# ---------------------------------------------------------------- orbit-api (Go, busy history)
A="$T/Projects/orbit-api"; mkdir -p "$A"; $G -C "$A" init -q
put "$A" README.md <<'E'
# orbit-api

Small HTTP API for the Orbit order service.
E
put "$A" go.mod <<'E'
module example.com/orbit/api

go 1.22
E
ci "$A" mara "Initial commit"
put "$A" main.go <<'E'
package main

import (
	"log"
	"net/http"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ok"))
	})
	log.Fatal(http.ListenAndServe(":8080", mux))
}
E
ci "$A" mara "Add HTTP server skeleton"
put "$A" internal/orders/store.go <<'E'
package orders

import "sync"

// Store keeps orders in memory. It is safe for concurrent use.
type Store struct {
	mu     sync.Mutex
	orders map[string]Order
}

type Order struct {
	ID    string
	Items []string
	Total int
}

func NewStore() *Store { return &Store{orders: map[string]Order{}} }

func (s *Store) Put(o Order) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.orders[o.ID] = o
}
E
ci "$A" jon "Add in-memory order store"
$G -C "$A" tag v0.1.0
nb "$A" feature/orders-api
put "$A" internal/orders/handler.go <<'E'
package orders

import (
	"encoding/json"
	"net/http"
)

type Handler struct{ Store *Store }

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	var o Order
	if err := json.NewDecoder(r.Body).Decode(&o); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	h.Store.Put(o)
	w.WriteHeader(http.StatusCreated)
}
E
ci "$A" jon "Add orders handler"
echo "// TODO: reject orders without items" >>"$A/internal/orders/handler.go"
ci "$A" jon "Validate order payload"
sw "$A" main
put "$A" Dockerfile <<'E'
FROM golang:1.22 AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -o /orbit-api .

FROM gcr.io/distroless/static
COPY --from=build /orbit-api /orbit-api
EXPOSE 8080
ENTRYPOINT ["/orbit-api"]
E
ci "$A" sam "Add Dockerfile"
nb "$A" feature/rate-limit
put "$A" internal/ratelimit/limiter.go <<'E'
package ratelimit

import "time"

// Bucket is a simple token bucket.
type Bucket struct {
	tokens float64
	rate   float64
	last   time.Time
}
E
ci "$A" sam "Add token bucket limiter"
echo "// Allow reports whether one more request may pass." >>"$A/internal/ratelimit/limiter.go"
ci "$A" sam "Document the limiter API"
sw "$A" main
merge "$A" jon feature/orders-api "Merge branch 'feature/orders-api'"
echo "log.Printf(\"request id %s\", id)" >>"$A/README.md"
ci "$A" mara "Log request ids"
nb "$A" fix/empty-cart
echo "// empty carts are rejected" >>"$A/internal/orders/store.go"
ci "$A" jon "Reject empty orders"
sw "$A" main
merge "$A" mara feature/rate-limit "Merge branch 'feature/rate-limit'"
$G -C "$A" tag -a v1.0.0 -m "First stable release"
merge "$A" mara fix/empty-cart "Merge branch 'fix/empty-cart'"
put "$A" CHANGELOG.md <<'E'
# Changelog

## 1.1.0
- Orders API, rate limiting and a Dockerfile.
E
ci "$A" mara "Prepare 1.1.0"
$G -C "$A" tag -a v1.1.0 -m "Orders API and rate limiting"
nb "$A" feature/webhooks
put "$A" internal/webhook/sender.go <<'E'
package webhook

// Sender posts order events to a customer URL (sketch).
type Sender struct{ URL string }
E
ci "$A" mara "Sketch webhook sender"
sw "$A" main
$G clone -q --bare "$A" "$T/_remotes/orbit-api.git"
$G -C "$A" remote add origin "$T/_remotes/orbit-api.git"
$G -C "$A" fetch -q origin
$G -C "$A" branch -q -u origin/main main
echo "// total must not be negative" >>"$A/internal/orders/store.go"
ci "$A" jon "Tighten order validation"
# uncommitted work: Go, YAML, Dockerfile, Markdown, a new file
python3 - "$A" <<'PY'
import sys
a = sys.argv[1]
p = a + "/internal/orders/handler.go"
s = open(p).read().replace("// TODO: reject orders without items\n", "")
s = s.replace('''	h.Store.Put(o)
	w.WriteHeader(http.StatusCreated)
}''', '''	if len(o.Items) == 0 {
		http.Error(w, "an order needs at least one item", http.StatusUnprocessableEntity)
		return
	}
	h.Store.Put(o)
	w.Header().Set("Location", "/orders/"+o.ID)
	w.WriteHeader(http.StatusCreated)
}

/* List returns every order, newest first.
   Pagination comes later. */
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(h.Store.All())
}''')
open(p, "w").write(s)
d = a + "/Dockerfile"
s = open(d).read().replace("golang:1.22", "golang:1.23").replace("EXPOSE 8080", "EXPOSE 8080\nHEALTHCHECK CMD [\"/orbit-api\", \"-health\"]")
open(d, "w").write(s)
open(a + "/config.yaml", "w").write('''server:
  port: 8080          # listen port
  timeout: 15s
rateLimit:
  enabled: true
  perMinute: 120
''')
open(a + "/README.md", "a").write("\n## Run\n\n```sh\ngo run . # http://localhost:8080/healthz\n```\n")
PY
$G -C "$A" add README.md Dockerfile config.yaml

# ---------------------------------------------------------------- orbit-web (TypeScript + CSS)
W="$T/Projects/orbit-web"; mkdir -p "$W"; $G -C "$W" init -q
put "$W" package.json <<'E'
{ "name": "orbit-web", "version": "0.3.0", "private": true }
E
ci "$W" sam "Initial commit"
put "$W" src/app.ts <<'E'
export async function loadOrders(): Promise<string[]> {
  const res = await fetch("/api/orders");
  return res.json();
}
E
ci "$W" sam "Load orders from the API"
put "$W" src/styles.css <<'E'
.order-list { display: grid; gap: 8px; }
.order-list li { padding: 12px; border-radius: 8px; }
E
ci "$W" mara "Style the order list"
nb "$W" feature/dark-mode
echo "@media (prefers-color-scheme: dark) { body { background: #111; color: #eee; } }" >>"$W/src/styles.css"
ci "$W" mara "Add dark mode"
sw "$W" main
echo "export const PAGE_SIZE = 20;" >>"$W/src/app.ts"
ci "$W" sam "Add page size constant"
echo "const draft = true;" >>"$W/src/app.ts"

# ---------------------------------------------------------------- notes-cli
N="$T/Projects/notes-cli"; mkdir -p "$N"; $G -C "$N" init -q
put "$N" README.md <<'E'
# notes-cli
Take notes from the terminal.
E
ci "$N" jon "Initial commit"
put "$N" notes.py <<'E'
#!/usr/bin/env python3
import sys

def add(text):
    with open("notes.txt", "a") as f:
        f.write(text + "\n")

if __name__ == "__main__":
    add(" ".join(sys.argv[1:]))
E
ci "$N" jon "Add the note command"
$G -C "$N" tag v0.1.0
echo "# search is next" >>"$N/notes.py"
ci "$N" jon "Leave a note for search"

# ---------------------------------------------------------------- Experiments (a second folder)
for r in sandbox-rs pixel-garden docs-site; do
  R="$T/Experiments/$r"; mkdir -p "$R"; $G -C "$R" init -q
  put "$R" README.md <<E
# $r
E
  ci "$R" sam "Initial commit"
  echo "notes" >>"$R/NOTES.md"
  ci "$R" sam "Add notes"
done
echo "demo workspace ready: $T"
