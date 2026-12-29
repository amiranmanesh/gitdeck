package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"

	"gitdeck/internal/config"
)

func sh(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

type env struct {
	t    *testing.T
	s    *Server
	ts   *httptest.Server
	ws   string
	repo string
	cfg  *config.Config
}

// newEnv builds a workspace with two repos (one nested) and starts a server.
func newEnv(t *testing.T, bind string) *env {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "Tester")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Tester")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@example.com")

	ws, _ := filepath.EvalSymlinks(t.TempDir())
	a := filepath.Join(ws, "proj-a")
	b := filepath.Join(ws, "group", "proj-b")
	for _, d := range []string{a, b} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		sh(t, d, "git", "init", "-q", "-b", "main")
		if err := os.WriteFile(filepath.Join(d, "f.txt"), []byte("one\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		sh(t, d, "git", "add", "-A")
		sh(t, d, "git", "commit", "-q", "-m", "first")
	}
	cfg, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg.Bind = bind
	if _, _, err := cfg.AddWorkspace(ws); err != nil {
		t.Fatal(err)
	}
	ui := fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>gitdeck</title>")}}
	s := New(Options{Cfg: cfg, UI: ui, Version: "test"})
	ctx, cancel := context.WithCancel(context.Background())
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(func() { ts.Close(); cancel(); s.Close() })
	e := &env{t: t, s: s, ts: ts, ws: ws, repo: a, cfg: cfg}
	// wait for the initial scan and summaries
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		all := s.reg.All()
		if len(all) == 2 && all[0].Summary().Updated > 0 && all[1].Summary().Updated > 0 {
			return e
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("scan did not finish")
	return nil
}

func (e *env) do(method, path string, body any, hdr map[string]string) (*http.Response, []byte) {
	e.t.Helper()
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, _ := http.NewRequest(method, e.ts.URL+path, rd)
	if method != http.MethodGet {
		req.Header.Set("X-GitDeck", "1")
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		if k == "Host" {
			req.Host = v
			continue
		}
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(resp.Body)
	return resp, buf.Bytes()
}

func (e *env) repoID(name string) string {
	for _, r := range e.s.reg.All() {
		if r.Name == name {
			return r.ID
		}
	}
	e.t.Fatalf("repo %s not found", name)
	return ""
}

func TestStateListsNestedRepos(t *testing.T) {
	e := newEnv(t, "127.0.0.1")
	resp, b := e.do("GET", "/api/state", nil, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
	var st struct {
		Repos []struct {
			Name    string  `json:"name"`
			Rel     string  `json:"rel"`
			Summary Summary `json:"summary"`
		} `json:"repos"`
	}
	if err := json.Unmarshal(b, &st); err != nil {
		t.Fatal(err)
	}
	if len(st.Repos) != 2 {
		t.Fatalf("want 2 repos, got %s", b)
	}
	names := []string{st.Repos[0].Rel, st.Repos[1].Rel}
	if names[0] != "group/proj-b" || names[1] != "proj-a" {
		t.Fatalf("unexpected order %v", names)
	}
	if st.Repos[0].Summary.Branch != "main" || st.Repos[0].Summary.Dirty {
		t.Fatalf("bad summary %+v", st.Repos[0].Summary)
	}
}

func TestLocalModeGuards(t *testing.T) {
	e := newEnv(t, "127.0.0.1")
	// DNS rebinding: a foreign Host header is refused
	if r, _ := e.do("GET", "/api/state", nil, map[string]string{"Host": "evil.example.com"}); r.StatusCode != 403 {
		t.Fatalf("foreign host: %d", r.StatusCode)
	}
	// cross-site request
	if r, _ := e.do("POST", "/api/rescan", nil, map[string]string{"Origin": "http://evil.example.com"}); r.StatusCode != 403 {
		t.Fatalf("foreign origin: %d", r.StatusCode)
	}
	if r, _ := e.do("POST", "/api/rescan", nil, map[string]string{"Origin": "null"}); r.StatusCode != 403 {
		t.Fatalf("null origin: %d", r.StatusCode)
	}
	// missing custom header on writes
	req, _ := http.NewRequest("POST", e.ts.URL+"/api/rescan", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 403 {
		t.Fatalf("missing header: %d", resp.StatusCode)
	}
	// same-origin write works
	origin := e.ts.URL
	if r, b := e.do("POST", "/api/rescan", nil, map[string]string{"Origin": origin}); r.StatusCode != 200 {
		t.Fatalf("same origin: %d %s", r.StatusCode, b)
	}
	// UI shell is served and unknown API paths are 404
	if r, b := e.do("GET", "/", nil, nil); r.StatusCode != 200 || !strings.Contains(string(b), "gitdeck") {
		t.Fatalf("ui: %d %s", r.StatusCode, b)
	}
	if r, _ := e.do("GET", "/some/route", nil, nil); r.StatusCode != 200 {
		t.Fatalf("spa fallback: %d", r.StatusCode)
	}
	if r, _ := e.do("GET", "/api/nope", nil, nil); r.StatusCode != 404 {
		t.Fatalf("api 404: %d", r.StatusCode)
	}
}

func TestLANModeNeedsToken(t *testing.T) {
	e := newEnv(t, "0.0.0.0")
	id := e.repoID("proj-a")
	for _, p := range []string{"/api/state", "/api/repos/" + id + "/status", "/api/fs"} {
		if r, _ := e.do("GET", p, nil, nil); r.StatusCode != 401 {
			t.Fatalf("%s should need auth, got %d", p, r.StatusCode)
		}
	}
	if r, _ := e.do("POST", "/api/repos/"+id+"/op", map[string]any{"op": "stage", "all": true}, nil); r.StatusCode != 401 {
		t.Fatalf("op should need auth, got %d", r.StatusCode)
	}
	// health and session stay public
	if r, _ := e.do("GET", "/api/health", nil, nil); r.StatusCode != 200 {
		t.Fatalf("health %d", r.StatusCode)
	}
	_, b := e.do("GET", "/api/session", nil, nil)
	if !strings.Contains(string(b), `"authRequired":true`) || !strings.Contains(string(b), `"authed":false`) {
		t.Fatalf("session: %s", b)
	}
	// bearer token works
	if r, _ := e.do("GET", "/api/state", nil, map[string]string{"Authorization": "Bearer " + e.cfg.Token}); r.StatusCode != 200 {
		t.Fatalf("bearer: %d", r.StatusCode)
	}
	if r, _ := e.do("GET", "/api/state", nil, map[string]string{"Authorization": "Bearer nope"}); r.StatusCode != 401 {
		t.Fatalf("bad bearer: %d", r.StatusCode)
	}
	// login sets an HttpOnly cookie that does not contain the token
	r, _ := e.do("POST", "/api/login", map[string]string{"token": e.cfg.Token}, nil)
	if r.StatusCode != 200 {
		t.Fatalf("login: %d", r.StatusCode)
	}
	var cookie *http.Cookie
	for _, c := range r.Cookies() {
		if c.Name == cookieName {
			cookie = c
		}
	}
	if cookie == nil || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || strings.Contains(cookie.Value, e.cfg.Token) {
		t.Fatalf("bad cookie %+v", cookie)
	}
	if r, _ := e.do("GET", "/api/state", nil, map[string]string{"Cookie": cookie.String()}); r.StatusCode != 200 {
		t.Fatalf("cookie: %d", r.StatusCode)
	}
	// writes through the cookie still need the custom header
	req, _ := http.NewRequest("POST", e.ts.URL+"/api/rescan", nil)
	req.AddCookie(cookie)
	resp, _ := http.DefaultClient.Do(req)
	resp.Body.Close()
	if resp.StatusCode != 403 {
		t.Fatalf("cookie write without header: %d", resp.StatusCode)
	}
}

func TestLoginThrottle(t *testing.T) {
	e := newEnv(t, "0.0.0.0")
	var last int
	for i := 0; i < 7; i++ {
		r, _ := e.do("POST", "/api/login", map[string]string{"token": "wrong"}, nil)
		last = r.StatusCode
	}
	if last != 429 {
		t.Fatalf("expected throttle, got %d", last)
	}
	// even the right token is refused while throttled
	if r, _ := e.do("POST", "/api/login", map[string]string{"token": e.cfg.Token}, nil); r.StatusCode != 429 {
		t.Fatalf("throttled login: %d", r.StatusCode)
	}
}

func TestStageCommitAndConfirmOverAPI(t *testing.T) {
	e := newEnv(t, "127.0.0.1")
	id := e.repoID("proj-a")
	if err := os.WriteFile(filepath.Join(e.repo, "f.txt"), []byte("one\ntwo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(e.repo, "new.txt"), []byte("n\n"), 0o644)

	_, b := e.do("GET", "/api/repos/"+id+"/status", nil, nil)
	var st struct {
		Unstaged  []struct{ Path string } `json:"unstaged"`
		Untracked []struct{ Path string } `json:"untracked"`
	}
	_ = json.Unmarshal(b, &st)
	if len(st.Unstaged) != 1 || len(st.Untracked) != 1 {
		t.Fatalf("status: %s", b)
	}
	// graph shows the uncommitted row first
	_, b = e.do("GET", "/api/repos/"+id+"/graph?limit=10", nil, nil)
	var g struct {
		Rows []struct {
			Hash string `json:"hash"`
			WIP  bool   `json:"wip"`
		} `json:"rows"`
		WIP   bool `json:"wip"`
		Total int  `json:"total"`
	}
	_ = json.Unmarshal(b, &g)
	if !g.WIP || len(g.Rows) != 2 || !g.Rows[0].WIP || g.Total != 2 {
		t.Fatalf("graph: %s", b)
	}
	// diff of an unstaged file
	_, b = e.do("GET", "/api/repos/"+id+"/diff?kind=unstaged&path=f.txt", nil, nil)
	if !strings.Contains(string(b), "+two") {
		t.Fatalf("diff: %s", b)
	}
	if r, _ := e.do("GET", "/api/repos/"+id+"/diff?kind=unstaged&path=../x", nil, nil); r.StatusCode != 400 {
		t.Fatalf("path traversal must be rejected: %d", r.StatusCode)
	}

	if r, b := e.do("POST", "/api/repos/"+id+"/op", map[string]any{"op": "stage", "all": true}, nil); r.StatusCode != 200 {
		t.Fatalf("stage: %d %s", r.StatusCode, b)
	}
	if r, b := e.do("POST", "/api/repos/"+id+"/op", map[string]any{"op": "commit", "message": "second"}, nil); r.StatusCode != 200 {
		t.Fatalf("commit: %d %s", r.StatusCode, b)
	}
	if got := sh(t, e.repo, "git", "log", "-1", "--format=%s"); got != "second" {
		t.Fatalf("commit missing: %q", got)
	}
	// hard reset without confirm is refused and changes nothing
	r, b := e.do("POST", "/api/repos/"+id+"/op", map[string]any{"op": "reset", "ref": "HEAD~1", "mode": "hard"}, nil)
	if r.StatusCode != 409 || !strings.Contains(string(b), `"code":"confirm"`) {
		t.Fatalf("reset w/o confirm: %d %s", r.StatusCode, b)
	}
	if got := sh(t, e.repo, "git", "log", "-1", "--format=%s"); got != "second" {
		t.Fatalf("history changed: %q", got)
	}
	if r, b := e.do("POST", "/api/repos/"+id+"/op", map[string]any{"op": "reset", "ref": "HEAD~1", "mode": "hard", "confirm": true}, nil); r.StatusCode != 200 {
		t.Fatalf("reset: %d %s", r.StatusCode, b)
	}
	// commit detail
	head := sh(t, e.repo, "git", "rev-parse", "HEAD")
	if r, b := e.do("GET", "/api/repos/"+id+"/commit/"+head, nil, nil); r.StatusCode != 200 || !strings.Contains(string(b), "first") {
		t.Fatalf("commit: %d %s", r.StatusCode, b)
	}
	if r, _ := e.do("GET", "/api/repos/"+id+"/commit/--output=x", nil, nil); r.StatusCode != 400 {
		t.Fatalf("option-like ref must be rejected: %d", r.StatusCode)
	}
	if r, _ := e.do("GET", "/api/repos/deadbeef00/status", nil, nil); r.StatusCode != 404 {
		t.Fatalf("unknown repo: %d", r.StatusCode)
	}
}

func TestWorkspaceAddRemoveAndFS(t *testing.T) {
	e := newEnv(t, "127.0.0.1")
	if r, _ := e.do("POST", "/api/workspaces", map[string]string{"path": "relative/dir"}, nil); r.StatusCode != 400 {
		t.Fatalf("relative: %d", r.StatusCode)
	}
	if r, _ := e.do("POST", "/api/workspaces", map[string]string{"path": filepath.Join(e.ws, "missing")}, nil); r.StatusCode != 400 {
		t.Fatalf("missing: %d", r.StatusCode)
	}
	other, _ := filepath.EvalSymlinks(t.TempDir())
	_ = os.MkdirAll(filepath.Join(other, "solo"), 0o755)
	sh(t, filepath.Join(other, "solo"), "git", "init", "-q")
	r, b := e.do("POST", "/api/workspaces", map[string]string{"path": other}, nil)
	if r.StatusCode != 200 {
		t.Fatalf("add: %d %s", r.StatusCode, b)
	}
	if len(e.s.reg.All()) != 3 {
		t.Fatalf("want 3 repos, got %d", len(e.s.reg.All()))
	}
	var add struct {
		Workspace config.Workspace `json:"workspace"`
	}
	_ = json.Unmarshal(b, &add)

	_, b = e.do("GET", "/api/fs?path="+other, nil, nil)
	if !strings.Contains(string(b), `"name":"solo"`) || !strings.Contains(string(b), `"isRepo":true`) {
		t.Fatalf("fs: %s", b)
	}
	if r, _ := e.do("DELETE", "/api/workspaces/"+add.Workspace.ID, nil, nil); r.StatusCode != 200 {
		t.Fatalf("remove: %d", r.StatusCode)
	}
	if len(e.s.reg.All()) != 2 {
		t.Fatalf("want 2 repos after remove, got %d", len(e.s.reg.All()))
	}
	// nothing on disk was touched
	if _, err := os.Stat(filepath.Join(other, "solo", ".git")); err != nil {
		t.Fatalf("removal must not delete files: %v", err)
	}
	if r, _ := e.do("DELETE", "/api/workspaces/zzzz", nil, nil); r.StatusCode != 404 {
		t.Fatalf("unknown ws: %d", r.StatusCode)
	}
}

func TestBroadRootsNeedConfirmation(t *testing.T) {
	e := newEnv(t, "127.0.0.1")
	home, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("HOME", home)
	_ = os.MkdirAll(filepath.Join(home, "p1"), 0o755)
	sh(t, filepath.Join(home, "p1"), "git", "init", "-q")
	before := len(e.s.cfg.Snapshot())

	for _, p := range []string{home, "~", "/"} {
		r, b := e.do("POST", "/api/workspaces", map[string]string{"path": p}, nil)
		if r.StatusCode != 409 || !strings.Contains(string(b), `"code":"broad_root"`) {
			t.Fatalf("%q must need confirmation, got %d %s", p, r.StatusCode, b)
		}
	}
	if got := len(e.s.cfg.Snapshot()); got != before {
		t.Fatalf("a refused root must not be saved: %d -> %d", before, got)
	}
	// a symlink that points at home is the same folder
	link := filepath.Join(t.TempDir(), "homelink")
	if err := os.Symlink(home, link); err != nil {
		t.Fatal(err)
	}
	if r, _ := e.do("POST", "/api/workspaces", map[string]string{"path": link}, nil); r.StatusCode != 409 {
		t.Fatalf("symlink to home: %d", r.StatusCode)
	}
	// a normal sub folder is fine without any confirmation
	if r, b := e.do("POST", "/api/workspaces", map[string]string{"path": filepath.Join(home, "p1")}, nil); r.StatusCode != 200 {
		t.Fatalf("sub folder: %d %s", r.StatusCode, b)
	}
	// an explicit confirmation adds the home folder
	if r, b := e.do("POST", "/api/workspaces", map[string]any{"path": home, "confirm": true}, nil); r.StatusCode != 200 || !strings.Contains(string(b), `"added":true`) {
		t.Fatalf("confirmed home: %d %s", r.StatusCode, b)
	}
}

func TestWebSocketPushesChanges(t *testing.T) {
	e := newEnv(t, "127.0.0.1")
	id := e.repoID("proj-a")
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(e.ts.URL, "http")+"/api/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	if err := c.Write(ctx, websocket.MessageText, []byte(`{"sub":"`+id+`"}`)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond) // deep watch registration
	_ = os.WriteFile(filepath.Join(e.repo, "live.txt"), []byte("x"), 0o644)

	gotSummary, gotChanged := false, false
	for !(gotSummary && gotChanged) {
		_, data, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("read: %v (summary=%v changed=%v)", err, gotSummary, gotChanged)
		}
		var ev event
		_ = json.Unmarshal(data, &ev)
		if ev.ID != id {
			continue
		}
		switch ev.T {
		case "summary":
			if ev.Summary.Untracked == 1 {
				gotSummary = true
				// The UI shows a loading chip while Updated is zero, so pushed summaries must carry it.
				if ev.Summary.Updated == 0 {
					t.Error("pushed summary has no Updated stamp")
				}
			}
		case "changed":
			gotChanged = true
		}
	}
}

func TestWebSocketRejectsForeignOrigin(t *testing.T) {
	e := newEnv(t, "127.0.0.1")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(e.ts.URL, "http")+"/api/ws", &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{"http://evil.example.com"}},
	})
	if err == nil {
		t.Fatal("foreign origin must not upgrade")
	}
}
