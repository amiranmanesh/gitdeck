package server

import (
	"encoding/json"
	"strings"
	"testing"

	"gitdeck/internal/config"
)

func TestLayoutEndpoints(t *testing.T) {
	e := newEnv(t, "127.0.0.1")
	a, b := e.repoID("proj-a"), e.repoID("proj-b")
	wsID := config.WorkspaceID(e.ws)

	// needs the CSRF header like every write
	if resp, _ := e.do("PUT", "/api/layout/repos/"+a, map[string]any{"hidden": true}, map[string]string{"X-GitDeck": ""}); resp.StatusCode == 200 {
		t.Fatal("write without X-GitDeck must be refused")
	}

	resp, body := e.do("PUT", "/api/layout/repos/"+a, map[string]any{"hidden": true, "label": "Work", "color": "green"}, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	resp, body = e.do("PUT", "/api/layout/repos/"+a, map[string]any{"color": "hotpink"}, nil)
	if resp.StatusCode != 400 || !strings.Contains(string(body), "bad_color") {
		t.Fatalf("bad color: %d %s", resp.StatusCode, body)
	}
	resp, _ = e.do("PUT", "/api/layout/repos/deadbeef", map[string]any{"hidden": true}, nil)
	if resp.StatusCode != 404 {
		t.Fatalf("unknown repo: %d", resp.StatusCode)
	}
	resp, body = e.do("PUT", "/api/layout/workspaces/"+wsID, map[string]any{"collapsed": true, "order": []string{b, "bogus", a, b}}, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	resp, _ = e.do("PUT", "/api/layout/workspaces/nope", map[string]any{"collapsed": true}, nil)
	if resp.StatusCode != 404 {
		t.Fatalf("unknown workspace: %d", resp.StatusCode)
	}

	_, body = e.do("GET", "/api/state", nil, nil)
	var st struct {
		Layout      config.Layout `json:"layout"`
		LabelColors []string      `json:"labelColors"`
	}
	if err := json.Unmarshal(body, &st); err != nil {
		t.Fatal(err)
	}
	if p := st.Layout.Repos[a]; !p.Hidden || p.Label != "Work" || p.Color != "green" {
		t.Fatalf("pref %+v", p)
	}
	if o := st.Layout.Order[wsID]; len(o) != 2 || o[0] != b || o[1] != a {
		t.Fatalf("order %v", o)
	}
	if !st.Layout.Collapsed[wsID] || len(st.LabelColors) == 0 {
		t.Fatalf("state %s", body)
	}
	// hiding never touches the repository itself: it stays addressable
	if resp, _ := e.do("GET", "/api/repos/"+a+"/status", nil, nil); resp.StatusCode != 200 {
		t.Fatalf("hidden repo must still answer: %d", resp.StatusCode)
	}
}
