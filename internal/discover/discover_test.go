package discover

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func mk(t *testing.T, root string, paths ...string) {
	t.Helper()
	for _, p := range paths {
		if err := os.MkdirAll(filepath.Join(root, p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func TestScanFindsNestedAndSkips(t *testing.T) {
	root := t.TempDir()
	mk(t, root,
		"a/.git",
		"group/b/.git",
		"group/b/inner/c/.git", // nested repo inside a repo
		"node_modules/x/.git",
		"group/vendor/y/.git",
		"app/.build/z/.git",
		".hidden/h/.git",
		"plain/dir",
	)
	// a worktree-style repo has .git as a file
	if err := os.WriteFile(filepath.Join(root, "group", "wt.git-placeholder"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	mk(t, root, "group/wt")
	if err := os.WriteFile(filepath.Join(root, "group", "wt", ".git"), []byte("gitdir: /elsewhere"), 0o644); err != nil {
		t.Fatal(err)
	}
	// symlinked directory must not be followed
	if err := os.Symlink(filepath.Join(root, "a"), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}

	got, err := Scan(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	var rels []string
	for _, f := range got {
		rels = append(rels, f.Rel)
	}
	want := []string{"a", "group/b", "group/b/inner/c", "group/wt"}
	if len(rels) != len(want) {
		t.Fatalf("got %v want %v", rels, want)
	}
	for i := range want {
		if rels[i] != want[i] {
			t.Fatalf("got %v want %v", rels, want)
		}
	}
}

func TestScanRootItselfIsRepo(t *testing.T) {
	root := t.TempDir()
	mk(t, root, ".git", "sub/.git")
	got, _ := Scan(context.Background(), root)
	if len(got) != 2 || got[0].Rel != "." {
		t.Fatalf("%+v", got)
	}
}

func TestScanMissingRoot(t *testing.T) {
	if _, err := Scan(context.Background(), "/definitely/not/here"); err == nil {
		t.Fatal("expected error")
	}
}
