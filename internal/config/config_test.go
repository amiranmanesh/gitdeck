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
