package accounts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gitdeck/internal/config"
)

const goodToken = "glpat-0123456789abcdef"

func newService(t *testing.T) (*Service, *config.Config) {
	t.Helper()
	t.Setenv("GITDECK_SECRETS", "file")
	t.Setenv("PATH", t.TempDir()) // no real gh or glab
	cfg, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return New(cfg), cfg
}

func answer(w http.ResponseWriter, code int, v any) {
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func code(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func TestNormalizeURL(t *testing.T) {
	good := map[string]string{
		"":                                "https://gitlab.com",
		"git.Example.com":                 "https://git.example.com",
		" https://git.example.com:8443/ ": "https://git.example.com:8443",
		"http://10.0.0.5/gitlab/":         "http://10.0.0.5/gitlab",
	}
	for in, want := range good {
		if got, err := NormalizeURL(GitLab, in); err != nil || got != want {
			t.Errorf("%q = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"ftp://x.com", "https://", "https://me:pw@x.com", "https://x.com/a b", "https://x.com/../y", "https://x.com\nhelper=evil", "file:///etc/passwd", "https://-x/.."} {
		if got, err := NormalizeURL(GitLab, in); err == nil {
			t.Errorf("%q accepted as %q", in, got)
		}
	}
}

func TestCloneURL(t *testing.T) {
	if u, err := CloneURL("https://git.example.com", "group/sub/my.repo"); err != nil || u != "https://git.example.com/group/sub/my.repo.git" {
		t.Fatalf("%q %v", u, err)
	}
	if _, err := CloneURL("https://github.com", "me/.github"); err != nil {
		t.Fatal(err)
	}
	for _, in := range []string{"", "one", "a/../b", "a/..", "-a/b", "a/-b", "a//b", "a/b?x", "a/b c", "https://evil/x"} {
		if u, err := CloneURL("https://git.example.com", in); err == nil {
			t.Errorf("%q accepted as %q", in, u)
		}
	}
}

func TestTokenConnectionAndCredential(t *testing.T) {
	s, cfg := newService(t)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /gl/api/v4/user", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+goodToken {
			answer(w, 401, map[string]string{"message": "401 Unauthorized"})
			return
		}
		answer(w, 200, map[string]string{"username": "ada", "name": "Ada"})
	})
	mux.HandleFunc("GET /gl/api/v4/projects", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("membership") != "true" || r.URL.Query().Get("search") != "demo" {
			t.Errorf("query: %s", r.URL.RawQuery)
		}
		answer(w, 200, []map[string]any{{"path": "demo", "path_with_namespace": "team/demo", "visibility": "private"}})
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()
	base := ts.URL + "/gl"
	ctx := context.Background()

	if _, err := s.Connect(ctx, GitLab, base, MethodToken, "wrong-token"); code(err) != CodeSignIn {
		t.Fatalf("wrong token: %v", err)
	}
	c, err := s.Connect(ctx, GitLab, base+"/", MethodToken, " "+goodToken+"\n")
	if err != nil || c.Login != "ada" || !c.UseGit {
		t.Fatalf("connect: %+v %v", c, err)
	}
	again, err := s.Connect(ctx, GitLab, base, MethodToken, goodToken)
	if err != nil || again.ID != c.ID || len(s.List()) != 1 {
		t.Fatalf("a second sign-in must replace the first: %+v %v", s.List(), err)
	}
	repos, more, err := s.Repos(ctx, c.ID, " Demo", 1)
	if err != nil || more || len(repos) != 1 || repos[0].FullName != "team/demo" || !repos[0].Private {
		t.Fatalf("repos: %+v %v", repos, err)
	}

	raw, _ := os.ReadFile(filepath.Join(cfg.Dir(), "config.json"))
	if strings.Contains(string(raw), goodToken) {
		t.Fatal("the token is in config.json")
	}

	host := strings.TrimPrefix(ts.URL, "http://")
	ask := func(id, in string) string {
		var out bytes.Buffer
		if err := s.Credential(ctx, id, "get", strings.NewReader(in), &out); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	want := "username=ada\npassword=" + goodToken + "\n"
	if got := ask("", "protocol=http\nhost="+host+"\n\n"); got != want {
		t.Fatalf("credential: %q", got)
	}
	for _, in := range []string{"protocol=https\nhost=" + host + "\n\n", "protocol=http\nhost=evil.example\n\n", ""} {
		if got := ask("", in); got != "" {
			t.Fatalf("credential leaked for %q: %q", in, got)
		}
	}

	conf, err := s.GitConfig([]string{ts.URL + "/team/demo.git", "git@github.com:x/y.git"})
	if err != nil || len(conf) != 2 || conf[0] != "credential."+ts.URL+".helper=" || strings.Contains(conf[1], goodToken) {
		t.Fatalf("git config: %q %v", conf, err)
	}
	if conf, _ := s.GitConfig([]string{"https://github.com/x/y.git"}); len(conf) != 0 {
		t.Fatalf("other servers must keep their helpers: %q", conf)
	}
	if _, err := s.SetUseGit(c.ID, false); err != nil {
		t.Fatal(err)
	}
	if conf, _ := s.GitConfig([]string{ts.URL + "/team/demo.git"}); len(conf) != 0 {
		t.Fatalf("switched off, still used: %q", conf)
	}
	if got := ask("", "protocol=http\nhost="+host+"\n\n"); got != "" {
		t.Fatalf("switched off, still answered: %q", got)
	}
	if got := ask(c.ID, "protocol=http\nhost="+host+"\n\n"); got != want { // a clone names the account
		t.Fatalf("by id: %q", got)
	}

	if err := s.Remove(c.ID); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(filepath.Join(cfg.Dir(), "secrets")); len(left) != 0 || len(s.List()) != 0 {
		t.Fatalf("left behind: %v %v", left, s.List())
	}
}

func TestGitHubScopeAndRedirect(t *testing.T) {
	s, _ := newService(t)
	var stolen string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stolen = r.Header.Get("Authorization")
	}))
	defer other.Close()
	scopes := "gist"
	redirect := false
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if redirect {
			http.Redirect(w, r, other.URL+r.URL.Path, http.StatusFound)
			return
		}
		w.Header().Set("X-OAuth-Scopes", scopes)
		answer(w, 200, map[string]string{"login": "ada"})
	}))
	defer ts.Close()
	ctx := context.Background()
	if _, err := s.Connect(ctx, GitHub, ts.URL, MethodToken, goodToken); code(err) != CodeSignIn {
		t.Fatalf("a token without repo must be refused: %v", err)
	}
	scopes = "gist, repo"
	if _, err := s.Connect(ctx, GitHub, ts.URL, MethodToken, goodToken); err != nil {
		t.Fatal(err)
	}
	redirect = true
	if _, err := s.Connect(ctx, GitHub, ts.URL, MethodToken, goodToken); code(err) != CodeServer || stolen != "" {
		t.Fatalf("redirect: %v, token sent on: %q", err, stolen)
	}
}

func TestCLIConnection(t *testing.T) {
	s, cfg := newService(t)
	bin := t.TempDir()
	script := "#!/bin/sh\nIFS= read -r a; IFS= read -r b\n[ \"$b\" = \"host=$FAKE_HOST\" ] || exit 1\necho username=ada\necho password=cli-token-1\n"
	if err := os.WriteFile(filepath.Join(bin, "glab"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":/bin:/usr/bin")
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answer(w, 200, map[string]string{"username": "ada"})
	}))
	defer ts.Close()
	ctx := context.Background()
	if o, err := s.Options(ctx, GitLab, ts.URL); err != nil || !o.CLIFound || o.CLIReady {
		t.Fatalf("signed out: %+v %v", o, err)
	}
	t.Setenv("FAKE_HOST", strings.TrimPrefix(ts.URL, "http://"))
	if o, err := s.Options(ctx, GitLab, ts.URL); err != nil || !o.CLIReady {
		t.Fatalf("signed in: %+v %v", o, err)
	}
	c, err := s.Connect(ctx, GitLab, ts.URL, MethodCLI, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(cfg.Dir(), "secrets", c.ID)); err == nil {
		t.Fatal("the token of glab must not be copied")
	}
}
