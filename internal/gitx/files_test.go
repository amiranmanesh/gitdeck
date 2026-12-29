package gitx

import (
	"context"
	"strings"
	"testing"
)

func TestTreeAndFile(t *testing.T) {
	r := newRepo(t)
	ctx := context.Background()
	commit(t, r, "README.md", "# hi\n", "one")
	write(t, r, "src/zeta.go", "package zeta\n")
	write(t, r, "src/Alpha.go", "package alpha\n")
	write(t, r, "src/deep/x.txt", "x\n")
	write(t, r, "bin.dat", "a\x00b")
	write(t, r, "pic.png", "\x89PNG\x00\x00")
	sh(t, r.Path, "git", "add", "-A")
	sh(t, r.Path, "git", "commit", "-q", "-m", "two")

	root, err := r.Tree(ctx, "HEAD", "")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range root {
		names = append(names, e.Type+":"+e.Name)
	}
	if got := strings.Join(names, ","); got != "dir:src,file:bin.dat,file:pic.png,file:README.md" {
		t.Fatalf("root order = %s", got)
	}
	sub, err := r.Tree(ctx, "HEAD", "src")
	if err != nil {
		t.Fatal(err)
	}
	if len(sub) != 3 || sub[0].Name != "deep" || sub[1].Name != "Alpha.go" || sub[1].Path != "src/Alpha.go" || sub[1].Size == 0 {
		t.Fatalf("src = %+v", sub)
	}
	if _, err := r.Tree(ctx, "HEAD", "nope"); err == nil {
		t.Fatal("missing dir should fail")
	}

	files, more, err := r.FileList(ctx, "HEAD")
	if err != nil || more || len(files) != 6 {
		t.Fatalf("files = %v more=%v err=%v", files, more, err)
	}

	f, err := r.File(ctx, "HEAD", "src/Alpha.go")
	if err != nil || f.Binary || f.Content != "package alpha\n" || f.Size != 14 {
		t.Fatalf("file = %+v err=%v", f, err)
	}
	b, err := r.File(ctx, "HEAD", "bin.dat")
	if err != nil || !b.Binary || b.Content != "" || b.Image != "" {
		t.Fatalf("binary = %+v err=%v", b, err)
	}
	p, err := r.File(ctx, "HEAD", "pic.png")
	if err != nil || !p.Binary || !strings.HasPrefix(p.Image, "data:image/png;base64,") {
		t.Fatalf("picture = %+v err=%v", p, err)
	}
	if _, err := r.File(ctx, "HEAD", "src"); err == nil {
		t.Fatal("a directory is not a file")
	}
	// an older revision still shows what was there then
	old, err := r.Tree(ctx, "HEAD~1", "")
	if err != nil || len(old) != 1 {
		t.Fatalf("old tree = %+v err=%v", old, err)
	}
}

func TestFileTruncatesBigText(t *testing.T) {
	r := newRepo(t)
	commit(t, r, "big.txt", strings.Repeat("0123456789\n", 120000), "big")
	f, err := r.File(context.Background(), "HEAD", "big.txt")
	if err != nil || !f.Truncated || len(f.Content) != maxFileBytes || f.Size != 1320000 {
		t.Fatalf("big = trunc=%v len=%d size=%d err=%v", f != nil && f.Truncated, len(f.Content), f.Size, err)
	}
}
