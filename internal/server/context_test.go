package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gitdeck/internal/config"
)

const fakeDraftSh = `#!/bin/sh
case "$1" in
  --version) echo "1.0.0 (Fake)"; exit 0;;
  auth) echo '{"loggedIn":true}'; exit 0;;
esac
cat > "$0.prompt"
printf '%s' '{"result":"# Review context\n\n## Project summary\nsee ` + "`f.txt`" + ` and ` + "`gone/x.go`" + `","is_error":false}'
`

type ctxView struct {
	Exists   bool   `json:"exists"`
	Content  string `json:"content"`
	Hash     string `json:"hash"`
	Template string `json:"template"`
	SendDocs bool   `json:"sendDocs"`
	Warnings []struct{ Code string }
}

func TestContextEndpoints(t *testing.T) {
	e := newEnv(t, "127.0.0.1")
	t.Setenv("PATH", "/usr/bin:/bin")
	dir := t.TempDir()
	fake := filepath.Join(dir, "claude")
	if err := os.WriteFile(fake, []byte(fakeDraftSh), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := e.cfg.SetAI(config.AISettings{ClaudePath: fake, CodexPath: filepath.Join(dir, "none")}); err != nil {
		t.Fatal(err)
	}
	id := e.repoID("proj-a")
	url := "/api/repos/" + id + "/context"
	file := filepath.Join(e.repo, ".gitdeck", "review.md")

	get := func() ctxView {
		resp, b := e.do("GET", url, nil, nil)
		if resp.StatusCode != 200 {
			t.Fatalf("get %d: %s", resp.StatusCode, b)
		}
		var v ctxView
		if err := json.Unmarshal(b, &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	v := get()
	if v.Exists || v.Hash != "" || !v.SendDocs || !strings.Contains(v.Template, "## Review focus") || len(v.Warnings) != 0 {
		t.Fatalf("fresh: %+v", v)
	}

	// generating returns a draft and writes nothing
	resp, b := e.do("POST", url+"/generate", map[string]string{"provider": "claude", "model": "opus"}, nil)
	for _, want := range []string{"generated_by: GitDeck with Claude Code", "model: opus", `"files":[`, "unknown_path", "missing_section"} {
		if resp.StatusCode != 200 || !strings.Contains(string(b), want) {
			t.Fatalf("generate %d, want %q: %s", resp.StatusCode, want, b)
		}
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("generate wrote the file")
	}
	if resp, _ = e.do("POST", url+"/generate", map[string]string{"model": "--bad"}, nil); resp.StatusCode != 400 {
		t.Fatalf("bad model: %d", resp.StatusCode)
	}

	resp, b = e.do("POST", url+"/validate", map[string]string{"content": "hello"}, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(b), "missing_front_matter") {
		t.Fatalf("validate %d: %s", resp.StatusCode, b)
	}

	// saving
	if resp, _ = e.do("PUT", url, map[string]string{"content": "one\n", "baseHash": ""}, map[string]string{"X-GitDeck": ""}); resp.StatusCode < 400 {
		t.Fatal("a save without the header must be refused")
	}
	resp, b = e.do("PUT", url, map[string]string{"content": "one\n", "baseHash": ""}, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("save %d: %s", resp.StatusCode, b)
	}
	if got, _ := os.ReadFile(file); string(got) != "one\n" {
		t.Fatalf("%q", got)
	}
	if resp, b = e.do("PUT", url, map[string]string{"content": "two\n", "baseHash": ""}, nil); resp.StatusCode != 409 || !strings.Contains(string(b), "changed") {
		t.Fatalf("stale save %d: %s", resp.StatusCode, b)
	}
	v = get()
	if !v.Exists || v.Content != "one\n" || v.Hash == "" || len(v.Warnings) == 0 {
		t.Fatalf("saved: %+v", v)
	}

	// the docs switch is per repository, survives a restart and reaches the prompt
	if resp, _ = e.do("PUT", url+"/docs", map[string]string{}, nil); resp.StatusCode != 400 {
		t.Fatalf("empty switch: %d", resp.StatusCode)
	}
	if resp, _ = e.do("PUT", url+"/docs", map[string]bool{"send": false}, nil); resp.StatusCode != 200 || get().SendDocs {
		t.Fatalf("switch off: %d", resp.StatusCode)
	}
	again, err := config.Load(e.cfg.Dir())
	if err != nil || again.SendDocs(id) || !again.SendDocs("another") {
		t.Fatal("not stored", err)
	}
	_ = os.WriteFile(filepath.Join(e.repo, "f.txt"), []byte("one\ntwo\n"), 0o644)
	resp, b = e.do("POST", "/api/repos/"+id+"/ai", map[string]string{"task": "review", "mode": "brief", "provider": "claude"}, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(b), `"docsOff":true`) {
		t.Fatalf("review %d: %s", resp.StatusCode, b)
	}
	if prompt, _ := os.ReadFile(fake + ".prompt"); strings.Contains(string(prompt), "<project-docs>") {
		t.Fatal("docs were sent although switched off")
	}
	e.do("PUT", url+"/docs", map[string]bool{"send": true}, nil)
	resp, b = e.do("POST", "/api/repos/"+id+"/ai", map[string]string{"task": "review", "mode": "brief", "provider": "claude"}, nil)
	if prompt, _ := os.ReadFile(fake + ".prompt"); resp.StatusCode != 200 || !strings.Contains(string(prompt), "UNVERIFIED: added by the change under review") {
		t.Fatalf("an uncommitted review.md must go in as unverified: %d %s", resp.StatusCode, b)
	}
}
