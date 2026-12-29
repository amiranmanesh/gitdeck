package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadCreatesSecureDefaults(t *testing.T) {
	home := t.TempDir()
	c, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	if c.Bind != "127.0.0.1" || c.Port != DefaultPort || len(c.Token) < 32 {
		t.Fatalf("%+v", c)
	}
	st, err := os.Stat(filepath.Join(home, "config.json"))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("config must be 0600: %v %v", err, st)
	}
	again, _ := Load(home)
	if again.Token != c.Token {
		t.Fatal("token must be stable across loads")
	}
}

func TestWorkspaceAddRemovePersist(t *testing.T) {
	home := t.TempDir()
	c, _ := Load(home)
	w, added, err := c.AddWorkspace("/tmp/x")
	if err != nil || !added {
		t.Fatal(err, added)
	}
	if _, added, _ := c.AddWorkspace("/tmp/x"); added {
		t.Fatal("duplicate must not be added")
	}
	re, _ := Load(home)
	if len(re.Workspaces) != 1 || re.Workspaces[0].ID != w.ID {
		t.Fatalf("%+v", re.Workspaces)
	}
	if ok, _ := re.RemoveWorkspace(w.ID); !ok {
		t.Fatal("remove failed")
	}
	re2, _ := Load(home)
	if len(re2.Workspaces) != 0 {
		t.Fatalf("%+v", re2.Workspaces)
	}
}

func TestLayoutPersistsAndCleans(t *testing.T) {
	home := t.TempDir()
	c, _ := Load(home)
	yes := true
	label, color := "  Ship   it\tnow\n", "red"
	if err := c.SetRepoPref("r1", &yes, &label, &color); err != nil {
		t.Fatal(err)
	}
	if err := c.SetOrder("w1", []string{"b", "a", "b", ""}); err != nil {
		t.Fatal(err)
	}
	if err := c.SetCollapsed("w1", true); err != nil {
		t.Fatal(err)
	}
	re, _ := Load(home)
	l := re.LayoutSnapshot()
	if p := l.Repos["r1"]; !p.Hidden || p.Label != "Ship it now" || p.Color != "red" {
		t.Fatalf("%+v", p)
	}
	if o := l.Order["w1"]; len(o) != 2 || o[0] != "b" || o[1] != "a" {
		t.Fatalf("order %v", o)
	}
	if !l.Collapsed["w1"] {
		t.Fatal("collapsed lost")
	}
	// a label without a color falls back to blue; clearing everything drops the entry
	no, text, none := false, "Main", ""
	_ = c.SetRepoPref("r2", nil, &text, nil)
	if c.LayoutSnapshot().Repos["r2"].Color != "blue" {
		t.Fatal("default color")
	}
	_ = c.SetRepoPref("r2", &no, &none, &none)
	if _, ok := c.LayoutSnapshot().Repos["r2"]; ok {
		t.Fatal("empty pref must be removed")
	}
	long := "ééééééééééééééééééééééééééééééééééééé"
	_ = c.SetRepoPref("r3", nil, &long, nil)
	if n := len([]rune(c.LayoutSnapshot().Repos["r3"].Label)); n != MaxLabelRunes {
		t.Fatalf("label runes %d", n)
	}
	// removing the workspace forgets its order and fold state
	w, _, _ := c.AddWorkspace("/tmp/layout-x")
	_ = c.SetOrder(w.ID, []string{"a"})
	_ = c.SetCollapsed(w.ID, true)
	_, _ = c.RemoveWorkspace(w.ID)
	l = c.LayoutSnapshot()
	if _, ok := l.Order[w.ID]; ok || l.Collapsed[w.ID] {
		t.Fatalf("stale layout %+v", l)
	}
}
