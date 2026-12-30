package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gitdeck/internal/accounts"
	"gitdeck/internal/config"
)

// The test binary plays gitdeckd when git asks it for credentials.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "credential" { // credential --home DIR [--id ID] get
		id := ""
		if len(os.Args) > 6 {
			id = os.Args[5]
		}
		cfg, err := config.Load(os.Args[3])
		if err == nil {
			err = accounts.New(cfg).Credential(context.Background(), id, os.Args[len(os.Args)-1], os.Stdin, os.Stdout)
		}
		if err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

const forgeToken = "glpat-server-test-token"

// fakeGitLab serves the API and real git over HTTP; both need the token.
func fakeGitLab(t *testing.T) *httptest.Server {
	t.Helper()
	root := t.TempDir()
	bare := filepath.Join(root, "team", "demo.git")
	src := t.TempDir()
	sh(t, src, "git", "init", "-q", "-b", "main")
	_ = os.WriteFile(filepath.Join(src, "f.txt"), []byte("one\n"), 0o644)
	sh(t, src, "git", "add", "-A")
	sh(t, src, "git", "commit", "-q", "-m", "first")
	sh(t, src, "git", "clone", "-q", "--bare", src, bare)
	sh(t, bare, "git", "config", "http.receivepack", "true")
	backend := &cgi.Handler{
		Path: filepath.Join(sh(t, src, "git", "--exec-path"), "git-http-backend"),
		Env:  []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1"},
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/v4/") {
			if r.Header.Get("Authorization") != "Bearer "+forgeToken {
				w.WriteHeader(401)
				_, _ = w.Write([]byte(`{}`))
				return
			}
			if r.URL.Path == "/api/v4/user" {
				_, _ = w.Write([]byte(`{"username":"ada","name":"Ada"}`))
				return
			}
			_, _ = w.Write([]byte(`[{"path":"demo","path_with_namespace":"team/demo","visibility":"private"}]`))
			return
		}
		if u, p, ok := r.BasicAuth(); !ok || u != "ada" || p != forgeToken {
			w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
			w.WriteHeader(401)
			return
		}
		backend.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)
	return ts
}

func TestConnectCloneAndPush(t *testing.T) {
	t.Setenv("GITDECK_SECRETS", "file")
	e := newEnv(t, "127.0.0.1")
	gl := fakeGitLab(t)

	resp, b := e.do("POST", "/api/connections", map[string]string{"kind": "gitlab", "url": gl.URL, "method": "token", "token": "not-the-token"}, nil)
	if resp.StatusCode != 422 {
		t.Fatalf("wrong token: %d %s", resp.StatusCode, b)
	}
	resp, b = e.do("POST", "/api/connections", map[string]string{"kind": "gitlab", "url": gl.URL, "method": "token", "token": forgeToken}, nil)
	var c config.Connection
	_ = json.Unmarshal(b, &c)
	if resp.StatusCode != 200 || c.Login != "ada" || strings.Contains(string(b), forgeToken) {
		t.Fatalf("connect: %d %s", resp.StatusCode, b)
	}
	if _, b = e.do("GET", "/api/connections", nil, nil); strings.Contains(string(b), forgeToken) || !strings.Contains(string(b), c.ID) {
		t.Fatalf("list: %s", b)
	}
	if resp, b = e.do("GET", "/api/connections/"+c.ID+"/repos", nil, nil); resp.StatusCode != 200 || !strings.Contains(string(b), "team/demo") {
		t.Fatalf("repos: %d %s", resp.StatusCode, b)
	}

	ws := e.cfg.Snapshot()[0].ID
	path := "/api/connections/" + c.ID + "/clone"
	for _, bad := range []map[string]string{
		{"repo": "team/demo", "workspace": ws, "folder": "../out"},
		{"repo": "team/demo", "workspace": ws, "folder": "-x"},
		{"repo": "team/demo", "workspace": ws, "folder": ".git"},
		{"repo": "team/demo", "workspace": ws, "folder": "proj-a"},
		{"repo": "team/demo", "workspace": "nope", "folder": "x"},
		{"repo": "../../etc", "workspace": ws, "folder": "x"},
	} {
		if resp, b = e.do("POST", path, bad, nil); resp.StatusCode < 400 {
			t.Fatalf("accepted %v: %s", bad, b)
		}
	}

	clone := func(repo, folder string) cloneJob {
		t.Helper()
		resp, b := e.do("POST", path, map[string]string{"repo": repo, "workspace": ws, "folder": folder}, nil)
		var j cloneJob
		_ = json.Unmarshal(b, &j)
		if resp.StatusCode != 202 {
			t.Fatalf("clone: %d %s", resp.StatusCode, b)
		}
		id := j.ID
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(30 * time.Millisecond) {
			_, b = e.do("GET", "/api/clones/"+id, nil, nil)
			_ = json.Unmarshal(b, &j)
			if j.Status != "running" {
				return j
			}
		}
		t.Fatal("clone did not finish")
		return j
	}
	if j := clone("team/missing", "missing"); j.Status != "error" || j.Error == "" {
		t.Fatalf("missing repo: %+v", j)
	}
	if _, err := os.Stat(filepath.Join(e.ws, "missing")); err == nil {
		t.Fatal("a failed clone left its folder")
	}
	// the account is not used for everyday git, but a clone from it still signs in
	if resp, b = e.do("PUT", "/api/connections/"+c.ID, map[string]bool{"useGit": false}, nil); resp.StatusCode != 200 {
		t.Fatalf("update: %s", b)
	}
	j := clone("team/demo", "demo copy")
	if j.Status != "done" || j.RepoID == "" {
		t.Fatalf("clone: %+v", j)
	}
	dir := filepath.Join(e.ws, "demo copy")
	if raw, _ := os.ReadFile(filepath.Join(dir, ".git", "config")); strings.Contains(string(raw), forgeToken) || strings.Contains(string(raw), "helper") {
		t.Fatalf("the clone's config has sign-in data: %s", raw)
	}

	_ = os.WriteFile(filepath.Join(dir, "f.txt"), []byte("two\n"), 0o644)
	sh(t, dir, "git", "commit", "-q", "-am", "second")
	push := map[string]any{"op": "push"}
	if resp, _ = e.do("POST", "/api/repos/"+j.RepoID+"/op", push, nil); resp.StatusCode == 200 {
		t.Fatal("push must fail while the account is not used for git")
	}
	e.do("PUT", "/api/connections/"+c.ID, map[string]bool{"useGit": true}, nil)
	if resp, b = e.do("POST", "/api/repos/"+j.RepoID+"/op", push, nil); resp.StatusCode != 200 {
		t.Fatalf("push: %d %s", resp.StatusCode, b)
	}

	if resp, _ = e.do("DELETE", "/api/connections/"+c.ID, nil, nil); resp.StatusCode != 200 {
		t.Fatalf("remove: %d", resp.StatusCode)
	}
	if resp, _ = e.do("GET", "/api/connections/"+c.ID+"/repos", nil, nil); resp.StatusCode != 404 {
		t.Fatalf("after remove: %d", resp.StatusCode)
	}
}

func TestCustomAgentsAreLocalOnly(t *testing.T) {
	e := newEnv(t, "0.0.0.0")
	resp, b := e.do("POST", "/api/ai/agents", map[string]string{"name": "X", "command": "/bin/echo hi"}, map[string]string{"Authorization": "Bearer " + e.cfg.Token})
	if resp.StatusCode != 403 || !strings.Contains(string(b), "local_only") || len(e.cfg.AISettings().Agents) != 0 {
		t.Fatalf("a remote browser added a command: %d %s", resp.StatusCode, b)
	}
}
