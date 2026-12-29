package gitx

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestMaterialCommitAndWork(t *testing.T) {
	r := newRepo(t)
	ctx := context.Background()
	h1 := commit(t, r, "a.txt", "one\ntwo\n", "first")
	write(t, r, "a.txt", "one\ntwo\nthree\n")
	write(t, r, "dir/b.go", "package b\n")
	h2 := commit(t, r, "dir/b.go", "package b\n", "second")

	m, err := r.CommitMaterial(ctx, h2)
	if err != nil {
		t.Fatal(err)
	}
	if m.Commit == nil || len(m.Files) != 2 {
		t.Fatalf("want 2 files, got %+v", m.Files)
	}
	byPath := map[string]FilePatch{}
	for _, f := range m.Files {
		byPath[f.Path] = f
	}
	if a := byPath["a.txt"]; a.Add != 1 || a.Del != 0 || a.Status != "M" {
		t.Fatalf("a.txt: %+v", a)
	}
	if b := byPath["dir/b.go"]; b.Status != "A" || b.Add != 1 {
		t.Fatalf("b.go: %+v", b)
	}
	// root commit diffs against the empty tree
	m1, err := r.CommitMaterial(ctx, h1)
	if err != nil || len(m1.Files) != 1 || m1.Files[0].Status != "A" {
		t.Fatalf("root: %v %+v", err, m1)
	}

	// work tree: modified + untracked text + untracked binary + symlink
	write(t, r, "a.txt", "ONE\ntwo\nthree\n")
	write(t, r, "new.txt", "x\ny\n")
	if err := os.WriteFile(filepath.Join(r.Path, "blob.bin"), []byte{0, 1, 2}, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/passwd", filepath.Join(r.Path, "link")); err != nil {
		t.Fatal(err)
	}
	w, err := r.WorkMaterial(ctx, "auto")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]FilePatch{}
	for _, f := range w.Files {
		got[f.Path] = f
	}
	if _, ok := got["link"]; ok {
		t.Fatal("symlink must be skipped")
	}
	if f := got["new.txt"]; !f.Untracked || f.Add != 2 {
		t.Fatalf("new.txt: %+v", f)
	}
	if f := got["blob.bin"]; !f.Binary {
		t.Fatalf("blob.bin: %+v", f)
	}
	if f := got["a.txt"]; f.Add != 1 || f.Del != 1 {
		t.Fatalf("a.txt: %+v", f)
	}

	// staged scope only sees the index
	sh(t, r.Path, "git", "add", "a.txt")
	w, err = r.WorkMaterial(ctx, "auto")
	if err != nil || len(w.Files) != 1 || w.Source != "staged" {
		t.Fatalf("staged: %v %+v", err, w)
	}
}

func TestMaterialUnbornRepo(t *testing.T) {
	r := newRepo(t)
	write(t, r, "x.txt", "hi\n")
	sh(t, r.Path, "git", "add", "x.txt")
	write(t, r, "y.txt", "yo\n")
	w, err := r.WorkMaterial(context.Background(), "all")
	if err != nil || len(w.Files) != 2 {
		t.Fatalf("%v %+v", err, w)
	}
	if subs := r.RecentSubjects(context.Background(), 5); subs != nil {
		t.Fatalf("unborn should have no subjects: %v", subs)
	}
}

func TestSplitPatchRename(t *testing.T) {
	raw := "diff --git a/old.txt b/new.txt\nsimilarity index 90%\nrename from old.txt\nrename to new.txt\nindex 1..2 100644\n--- a/old.txt\n+++ b/new.txt\n@@ -1 +1 @@\n-a\n+b\n"
	fs := SplitPatch(raw)
	if len(fs) != 1 || fs[0].Status != "R" || fs[0].Path != "new.txt" || fs[0].OldPath != "old.txt" || fs[0].Add != 1 || fs[0].Del != 1 {
		t.Fatalf("%+v", fs)
	}
}
