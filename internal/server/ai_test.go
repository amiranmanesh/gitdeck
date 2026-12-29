package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gitdeck/internal/config"
)

const fakeClaudeSh = `#!/bin/sh
case "$1" in
  --version) echo "1.0.0 (Fake)"; exit 0;;
  auth) echo '{"loggedIn":true,"email":"private@example.com"}'; exit 0;;
esac
cat > /dev/null
printf '%s' '{"result":"feat: change f.txt","is_error":false}'
`

func TestAIEndpoints(t *testing.T) {
	e := newEnv(t, "127.0.0.1")
	t.Setenv("PATH", "/usr/bin:/bin") // codex must not be found in the system dirs of this test
	dir := t.TempDir()
	fake := filepath.Join(dir, "claude")
	if err := os.WriteFile(fake, []byte(fakeClaudeSh), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := e.cfg.SetAI(config.AISettings{ClaudePath: fake, CodexPath: filepath.Join(dir, "none")}); err != nil {
		t.Fatal(err)
	}
	id := e.repoID("proj-a")

	resp, b := e.do("GET", "/api/ai/providers?refresh=1", nil, nil)
	if resp.StatusCode != 200 || strings.Contains(string(b), "private@example.com") {
		t.Fatalf("providers %d: %s", resp.StatusCode, b)
	}
	var pv struct {
		Providers []struct {
			ID        string `json:"id"`
			Installed bool   `json:"installed"`
			LoggedIn  bool   `json:"loggedIn"`
		} `json:"providers"`
		Settings struct{ Lang string } `json:"settings"`
	}
	_ = json.Unmarshal(b, &pv)
	if len(pv.Providers) != 2 || !pv.Providers[0].LoggedIn || pv.Providers[1].Installed || pv.Settings.Lang != "en" {
		t.Fatalf("providers: %s", b)
	}

	// settings validation
	if resp, _ = e.do("PUT", "/api/ai/settings", map[string]string{"provider": "claude", "model": "--bad", "lang": "en", "style": "auto"}, nil); resp.StatusCode != 400 {
		t.Fatalf("bad model accepted: %d", resp.StatusCode)
	}
	if resp, _ = e.do("PUT", "/api/ai/settings", map[string]string{"provider": "claude", "model": "haiku", "lang": "fa", "style": "conventional"}, nil); resp.StatusCode != 200 {
		t.Fatalf("settings: %d", resp.StatusCode)
	}
	if got := e.cfg.AISettings(); got.Model != "haiku" || got.Lang != "fa" || got.ClaudePath != fake {
		t.Fatalf("saved: %+v", got)
	}

	// nothing to commit
	resp, b = e.do("POST", "/api/repos/"+id+"/ai", map[string]string{"task": "commit-message"}, nil)
	if resp.StatusCode != 422 || !strings.Contains(string(b), "no_changes") {
		t.Fatalf("no changes: %d %s", resp.StatusCode, b)
	}
	_ = os.WriteFile(filepath.Join(e.repo, "f.txt"), []byte("one\ntwo\n"), 0o644)
	resp, b = e.do("POST", "/api/repos/"+id+"/ai", map[string]string{"task": "commit-message"}, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(b), "feat: change f.txt") {
		t.Fatalf("commit message: %d %s", resp.StatusCode, b)
	}
	// bad ref and missing header
	if resp, _ = e.do("POST", "/api/repos/"+id+"/ai", map[string]string{"task": "review", "mode": "brief", "target": "--upload-pack=x"}, nil); resp.StatusCode != 400 {
		t.Fatalf("bad ref: %d", resp.StatusCode)
	}
	resp, _ = e.do("POST", "/api/repos/"+id+"/ai", map[string]string{"task": "commit-message"}, map[string]string{"X-GitDeck": ""})
	if resp.StatusCode < 400 {
		t.Fatalf("missing header must be refused, got %d", resp.StatusCode)
	}
	// codex is not installed: explicit choice gives a helpful failure
	resp, b = e.do("POST", "/api/repos/"+id+"/ai", map[string]string{"task": "commit-message", "provider": "codex"}, nil)
	if resp.StatusCode != 424 || !strings.Contains(string(b), "codex login") {
		t.Fatalf("unavailable: %d %s", resp.StatusCode, b)
	}
}
