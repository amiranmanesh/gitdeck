package gitx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ---- helpers ---------------------------------------------------------------

func isolate(t *testing.T) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "Tester")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Tester")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@example.com")
}

func newRepo(t *testing.T) Repo {
	t.Helper()
	isolate(t)
	dir := t.TempDir()
	sh(t, dir, "git", "init", "-q", "-b", "main")
	return Open(dir)
}

func sh(t *testing.T, dir string, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, r Repo, rel, content string) {
	t.Helper()
	p := filepath.Join(r.Path, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func commit(t *testing.T, r Repo, rel, content, msg string) string {
	t.Helper()
	write(t, r, rel, content)
	sh(t, r.Path, "git", "add", "-A")
	sh(t, r.Path, "git", "commit", "-q", "-m", msg)
	return sh(t, r.Path, "git", "rev-parse", "HEAD")
}

func do(t *testing.T, r Repo, o Op) string {
	t.Helper()
	out, err := r.Do(context.Background(), o)
	if err != nil {
		t.Fatalf("op %s: %v", o.Name, err)
	}
	return out
}

func status(t *testing.T, r Repo) *Status {
	t.Helper()
	s, err := r.Status(context.Background(), StatusOpts{})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// ---- status parsing --------------------------------------------------------

func TestParseStatus(t *testing.T) {
	raw := "# branch.oid abc123\x00# branch.head main\x00# branch.upstream origin/main\x00# branch.ab +2 -3\x00" +
		"1 M. N... 100644 100644 100644 aaa bbb staged.txt\x00" +
		"1 .M N... 100644 100644 100644 aaa bbb work tree.txt\x00" +
		"1 MM N... 100644 100644 100644 aaa bbb both.txt\x00" +
		"2 R. N... 100644 100644 100644 aaa bbb R100 new name.txt\x00old name.txt\x00" +
		"u UU N... 100644 100644 100644 100644 a b c conflict.txt\x00" +
		"? new file.txt\x00"
	s, err := ParseStatus([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if s.Branch != "main" || s.Upstream != "origin/main" || s.Ahead != 2 || s.Behind != 3 || s.OID != "abc123" {
		t.Fatalf("header: %+v", s)
	}
	if len(s.Staged) != 3 { // staged, both, rename
		t.Fatalf("staged: %+v", s.Staged)
	}
	if len(s.Unstaged) != 2 { // work tree, both
		t.Fatalf("unstaged: %+v", s.Unstaged)
	}
	if s.Unstaged[0].Path != "work tree.txt" {
		t.Fatalf("path with space: %+v", s.Unstaged)
	}
	var ren Entry
	for _, e := range s.Staged {
		if e.X == "R" {
			ren = e
		}
	}
	if ren.Path != "new name.txt" || ren.Orig != "old name.txt" {
		t.Fatalf("rename: %+v", ren)
	}
	if len(s.Conflicted) != 1 || s.Conflicted[0].Path != "conflict.txt" {
		t.Fatalf("conflict: %+v", s.Conflicted)
	}
	if len(s.Untracked) != 1 || s.Untracked[0].Path != "new file.txt" {
		t.Fatalf("untracked: %+v", s.Untracked)
	}
}

func TestParseStatusDetachedAndUnborn(t *testing.T) {
	s, _ := ParseStatus([]byte("# branch.oid (initial)\x00# branch.head main\x00"))
	if !s.Unborn || s.Branch != "main" {
		t.Fatalf("%+v", s)
	}
	s, _ = ParseStatus([]byte("# branch.oid abc\x00# branch.head (detached)\x00"))
	if !s.Detached || s.Branch != "" {
		t.Fatalf("%+v", s)
	}
}

// ---- graph layout ----------------------------------------------------------

func c(h string, parents ...string) Commit {
	if parents == nil {
		parents = []string{}
	}
	return Commit{Hash: h, Parents: parents}
}

func TestLayoutLinear(t *testing.T) {
	var l Layout
	for i, h := range []string{"c", "b", "a"} {
		var ps []string
		if h == "c" {
			ps = []string{"b"}
		} else if h == "b" {
			ps = []string{"a"}
		}
		row := l.Next(c(h, ps...))
		if row.Col != 0 || row.Width != 1 {
			t.Fatalf("row %d (%s): col=%d width=%d", i, h, row.Col, row.Width)
		}
		if h != "a" && len(row.Out) != 1 {
			t.Fatalf("row %s expected one out lane: %+v", h, row.Out)
		}
		if h == "a" && len(row.Out) != 0 {
			t.Fatalf("root has out lanes: %+v", row.Out)
		}
	}
}

func TestLayoutForkAndMerge(t *testing.T) {
	// m merges f into main:  m(p1=b, p2=f), f(p=a), b(p=a), a
	var l Layout
	m := l.Next(c("m", "b", "f"))
	if m.Col != 0 || len(m.Out) != 2 || m.Out[1].C != 1 {
		t.Fatalf("merge row: %+v", m)
	}
	f := l.Next(c("f", "a"))
	if f.Col != 1 {
		t.Fatalf("feature commit should sit in lane 1, got %d", f.Col)
	}
	if len(f.Thru) != 1 || f.Thru[0].C != 0 {
		t.Fatalf("lane 0 should pass through the feature commit: %+v", f.Thru)
	}
	b := l.Next(c("b", "a"))
	if b.Col != 0 {
		t.Fatalf("b col %d", b.Col)
	}
	// a is expected in lane 1 (from f) and lane 0 (from b): both converge
	if len(b.Out) != 1 || b.Out[0].C != 1 {
		t.Fatalf("b should converge into lane 1: %+v", b.Out)
	}
	a := l.Next(c("a"))
	if a.Col != 1 || len(a.In) != 1 {
		t.Fatalf("a: %+v", a)
	}
}

func TestLayoutConvergingLanesShareColumn(t *testing.T) {
	// two branch tips x and y both have parent p
	var l Layout
	x := l.Next(c("x", "p"))
	y := l.Next(c("y", "p"))
	if x.Col != 0 || y.Col != 1 {
		t.Fatalf("tips: %d %d", x.Col, y.Col)
	}
	if len(y.Out) != 1 || y.Out[0].C != 0 {
		t.Fatalf("y should converge to lane 0: %+v", y.Out)
	}
	p := l.Next(c("p"))
	if p.Col != 0 || len(p.In) != 1 {
		t.Fatalf("p: %+v", p)
	}
}

func TestLayoutOctopusAndWIP(t *testing.T) {
	var l Layout
	w := l.Next(Commit{Hash: WIPHash, Parents: []string{"h"}, WIP: true})
	if len(w.Out) != 1 || !w.Out[0].Dashed {
		t.Fatalf("wip out: %+v", w.Out)
	}
	h := l.Next(c("h", "p1", "p2", "p3"))
	if len(h.In) != 1 || !h.In[0].Dashed {
		t.Fatalf("head should receive the dashed lane: %+v", h.In)
	}
	if len(h.Out) != 3 || h.Out[2].C != 2 {
		t.Fatalf("octopus out: %+v", h.Out)
	}
	if h.Out[0].Dashed {
		t.Fatal("lane after head must not stay dashed")
	}
}

func TestLayoutSnapshotIndependence(t *testing.T) {
	var l Layout
	l.Next(c("a", "b", "c"))
	snap := l.Clone()
	l.Next(c("b", "d"))
	// replaying from the snapshot must give the same answer as the live layout did
	r := snap.Next(c("b", "d"))
	if r.Col != 0 || len(r.Thru) != 1 {
		t.Fatalf("snapshot row: %+v", r)
	}
}

// ---- real repositories -----------------------------------------------------

func TestGraphPagesMatchSinglePage(t *testing.T) {
	r := newRepo(t)
	commit(t, r, "a", "1", "c1")
	for i := 0; i < 6; i++ {
		commit(t, r, "a", fmt.Sprint(i+2), fmt.Sprintf("main %d", i))
	}
	sh(t, r.Path, "git", "switch", "-q", "-c", "feat", "HEAD~3")
	for i := 0; i < 4; i++ {
		commit(t, r, "f", fmt.Sprint(i), fmt.Sprintf("feat %d", i))
	}
	sh(t, r.Path, "git", "switch", "-q", "main")
	sh(t, r.Path, "git", "merge", "-q", "--no-ff", "-m", "merge feat", "feat")
	write(t, r, "dirty", "x")

	ctx := context.Background()
	var g1, g2 Grapher
	whole, err := g1.Page(ctx, r, PageOpts{Limit: 100, WIP: true})
	if err != nil {
		t.Fatal(err)
	}
	if !whole.Rows[0].WIP || whole.Total != len(whole.Rows) {
		t.Fatalf("total=%d rows=%d wip=%v", whole.Total, len(whole.Rows), whole.Rows[0].WIP)
	}
	var paged []Row
	for off := 0; ; {
		p, err := g2.Page(ctx, r, PageOpts{Offset: off, Limit: 4, WIP: true})
		if err != nil {
			t.Fatal(err)
		}
		paged = append(paged, p.Rows...)
		off += len(p.Rows)
		if !p.HasMore {
			break
		}
	}
	if len(paged) != len(whole.Rows) {
		t.Fatalf("paged %d vs whole %d", len(paged), len(whole.Rows))
	}
	for i := range paged {
		a, b := paged[i], whole.Rows[i]
		if a.Hash != b.Hash || a.Col != b.Col || a.Width != b.Width || len(a.Out) != len(b.Out) || len(a.Thru) != len(b.Thru) {
			t.Fatalf("row %d differs: %+v vs %+v", i, a, b)
		}
	}
	// a cold jump (fresh cache, offset > 0) must also agree
	var g3 Grapher
	cold, err := g3.Page(ctx, r, PageOpts{Offset: 5, Limit: 3, WIP: true})
	if err != nil {
		t.Fatal(err)
	}
	for i, row := range cold.Rows {
		w := whole.Rows[5+i]
		if row.Hash != w.Hash || row.Col != w.Col || len(row.Thru) != len(w.Thru) {
			t.Fatalf("cold row %d differs: %+v vs %+v", i, row, w)
		}
	}
	// labels
	var labels []string
	for _, row := range whole.Rows {
		for _, l := range row.Refs {
			labels = append(labels, l.Kind+":"+l.Name)
		}
	}
	joined := strings.Join(labels, ",")
	if !strings.Contains(joined, "branch:main") || !strings.Contains(joined, "branch:feat") {
		t.Fatalf("labels: %s", joined)
	}
}

func TestGraphEmptyRepo(t *testing.T) {
	r := newRepo(t)
	var g Grapher
	p, err := g.Page(context.Background(), r, PageOpts{Limit: 10, WIP: false})
	if err != nil || len(p.Rows) != 0 || p.Total != 0 {
		t.Fatalf("%v %+v", err, p)
	}
	write(t, r, "x", "1")
	p, err = g.Page(context.Background(), r, PageOpts{Limit: 10, WIP: true})
	if err != nil || len(p.Rows) != 1 || !p.Rows[0].WIP {
		t.Fatalf("%v %+v", err, p)
	}
}

func TestStatusStageCommitAmend(t *testing.T) {
	r := newRepo(t)
	commit(t, r, "a.txt", "one\n", "first")
	write(t, r, "a.txt", "two\n")
	write(t, r, "new.txt", "n\n")

	s := status(t, r)
	if len(s.Unstaged) != 1 || len(s.Untracked) != 1 || len(s.Staged) != 0 {
		t.Fatalf("%+v", s)
	}
	do(t, r, Op{Name: "stage", Paths: []string{"a.txt", "new.txt"}})
	s = status(t, r)
	if len(s.Staged) != 2 || len(s.Unstaged) != 0 {
		t.Fatalf("after stage %+v", s)
	}
	do(t, r, Op{Name: "unstage", Paths: []string{"new.txt"}})
	if s = status(t, r); len(s.Staged) != 1 || len(s.Untracked) != 1 {
		t.Fatalf("after unstage %+v", s)
	}
	do(t, r, Op{Name: "commit", Message: "second\n\nbody line"})
	if got := sh(t, r.Path, "git", "log", "-1", "--format=%s"); got != "second" {
		t.Fatalf("subject %q", got)
	}
	do(t, r, Op{Name: "commit", Amend: true, Message: "second (amended)"})
	if got := sh(t, r.Path, "git", "log", "-1", "--format=%s"); got != "second (amended)" {
		t.Fatalf("amended subject %q", got)
	}
	if n := sh(t, r.Path, "git", "rev-list", "--count", "HEAD"); n != "2" {
		t.Fatalf("amend must not add a commit, count=%s", n)
	}
	if _, err := r.Do(context.Background(), Op{Name: "commit", Message: "  "}); err == nil {
		t.Fatal("empty message must fail")
	}
}

func TestUnstageOnUnbornBranch(t *testing.T) {
	r := newRepo(t)
	write(t, r, "a", "1")
	do(t, r, Op{Name: "stage", All: true})
	if s := status(t, r); len(s.Staged) != 1 || !s.Unborn {
		t.Fatalf("%+v", s)
	}
	do(t, r, Op{Name: "unstage", Paths: []string{"a"}})
	if s := status(t, r); len(s.Staged) != 0 || len(s.Untracked) != 1 {
		t.Fatalf("%+v", s)
	}
}

func TestDiscardNeedsConfirmAndWorks(t *testing.T) {
	r := newRepo(t)
	commit(t, r, "a.txt", "one\n", "first")
	write(t, r, "a.txt", "changed\n")
	write(t, r, "junk.txt", "j\n")
	op := Op{Name: "discard", Paths: []string{"a.txt"}, UntrackedPaths: []string{"junk.txt"}}
	if _, err := r.Do(context.Background(), op); !errors.Is(err, ErrConfirm) {
		t.Fatalf("expected ErrConfirm, got %v", err)
	}
	op.Confirm = true
	do(t, r, op)
	if s := status(t, r); s.Dirty() {
		t.Fatalf("still dirty: %+v", s)
	}
	b, _ := os.ReadFile(filepath.Join(r.Path, "a.txt"))
	if string(b) != "one\n" {
		t.Fatalf("content %q", b)
	}
}

func TestHunkStageUnstageDiscard(t *testing.T) {
	r := newRepo(t)
	var sb strings.Builder
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&sb, "line %d\n", i)
	}
	commit(t, r, "f.txt", sb.String(), "base")
	edited := strings.Replace(sb.String(), "line 2\n", "line two\n", 1)
	edited = strings.Replace(edited, "line 38\n", "line thirty-eight\n", 1)
	write(t, r, "f.txt", edited)

	fd, err := r.WorkDiff(context.Background(), "unstaged", "f.txt")
	if err != nil || len(fd.Hunks) != 2 {
		t.Fatalf("hunks=%d err=%v", len(fd.Hunks), err)
	}
	do(t, r, Op{Name: "stage-hunk", Path: "f.txt", Hunk: 1, HunkHeader: fd.Hunks[1].Header})
	staged, _ := r.WorkDiff(context.Background(), "staged", "f.txt")
	unstaged, _ := r.WorkDiff(context.Background(), "unstaged", "f.txt")
	if len(staged.Hunks) != 1 || len(unstaged.Hunks) != 1 {
		t.Fatalf("staged=%d unstaged=%d", len(staged.Hunks), len(unstaged.Hunks))
	}
	if !strings.Contains(strings.Join(staged.Hunks[0].Lines, "\n"), "thirty-eight") {
		t.Fatalf("wrong hunk staged: %v", staged.Hunks[0].Lines)
	}
	// stale header is rejected
	if _, err := r.Do(context.Background(), Op{Name: "stage-hunk", Path: "f.txt", Hunk: 0, HunkHeader: "@@ -9,9 +9,9 @@"}); err == nil {
		t.Fatal("stale hunk header must fail")
	}
	do(t, r, Op{Name: "unstage-hunk", Path: "f.txt", Hunk: 0, HunkHeader: staged.Hunks[0].Header})
	if s := status(t, r); len(s.Staged) != 0 {
		t.Fatalf("still staged: %+v", s.Staged)
	}
	do(t, r, Op{Name: "discard-hunk", Path: "f.txt", Hunk: 0, Confirm: true})
	rest, _ := r.WorkDiff(context.Background(), "unstaged", "f.txt")
	if len(rest.Hunks) != 1 {
		t.Fatalf("one hunk should remain after discarding the other: %d", len(rest.Hunks))
	}
}

func TestUntrackedDiff(t *testing.T) {
	r := newRepo(t)
	commit(t, r, "a", "1", "c")
	write(t, r, "n.txt", "hello\nworld\n")
	fd, err := r.WorkDiff(context.Background(), "untracked", "n.txt")
	if err != nil || len(fd.Hunks) != 1 || len(fd.Hunks[0].Lines) != 2 {
		t.Fatalf("%v %+v", err, fd)
	}
}

func TestBranchOps(t *testing.T) {
	r := newRepo(t)
	commit(t, r, "a", "1", "c1")
	do(t, r, Op{Name: "branch-create", Name2: "feature/x", Checkout: true})
	refs, _ := r.Refs(context.Background())
	if refs.Head != "feature/x" {
		t.Fatalf("head %q", refs.Head)
	}
	do(t, r, Op{Name: "branch-rename", Name2: "feature/x", NewName: "feature/y"})
	do(t, r, Op{Name: "checkout", Ref: "main"})
	refs, _ = r.Refs(context.Background())
	if refs.Head != "main" || len(refs.Branches) != 2 {
		t.Fatalf("%+v", refs)
	}
	if _, err := r.Do(context.Background(), Op{Name: "branch-delete", Name2: "feature/y"}); !errors.Is(err, ErrConfirm) {
		t.Fatalf("delete must need confirm: %v", err)
	}
	do(t, r, Op{Name: "branch-delete", Name2: "feature/y", Confirm: true})
	if _, err := r.Do(context.Background(), Op{Name: "branch-create", Name2: "bad name"}); err == nil {
		t.Fatal("invalid name must fail")
	}
	if _, err := r.Do(context.Background(), Op{Name: "checkout", Ref: "--orphan"}); err == nil {
		t.Fatal("option-like ref must be rejected")
	}
	// detach to a commit
	h := sh(t, r.Path, "git", "rev-parse", "HEAD")
	do(t, r, Op{Name: "checkout", Ref: h, Detach: true})
	if s := status(t, r); !s.Detached {
		t.Fatal("expected detached HEAD")
	}
}

func TestMergeFFAndNoFF(t *testing.T) {
	r := newRepo(t)
	commit(t, r, "a", "1", "c1")
	sh(t, r.Path, "git", "switch", "-q", "-c", "side")
	commit(t, r, "b", "1", "side work")
	sh(t, r.Path, "git", "switch", "-q", "main")
	do(t, r, Op{Name: "merge", Ref: "side", Mode: "ff"})
	if p := sh(t, r.Path, "git", "rev-list", "--parents", "-1", "HEAD"); len(strings.Fields(p)) != 2 {
		t.Fatalf("expected fast-forward, got %q", p)
	}
	sh(t, r.Path, "git", "switch", "-q", "-c", "side2")
	commit(t, r, "c", "1", "side2 work")
	sh(t, r.Path, "git", "switch", "-q", "main")
	do(t, r, Op{Name: "merge", Ref: "side2", Mode: "noff"})
	if p := sh(t, r.Path, "git", "rev-list", "--parents", "-1", "HEAD"); len(strings.Fields(p)) != 3 {
		t.Fatalf("expected merge commit, got %q", p)
	}
}

func TestMergeConflictAbortAndContinue(t *testing.T) {
	r := newRepo(t)
	commit(t, r, "a", "base\n", "c1")
	sh(t, r.Path, "git", "switch", "-q", "-c", "other")
	commit(t, r, "a", "other\n", "other change")
	sh(t, r.Path, "git", "switch", "-q", "main")
	commit(t, r, "a", "main\n", "main change")

	if _, err := r.Do(context.Background(), Op{Name: "merge", Ref: "other"}); err == nil {
		t.Fatal("expected conflict error")
	}
	s := status(t, r)
	if s.State != "merge" || len(s.Conflicted) != 1 {
		t.Fatalf("state=%q conflicts=%d", s.State, len(s.Conflicted))
	}
	fd, err := r.WorkDiff(context.Background(), "conflict", "a")
	if err != nil || !strings.Contains(fd.Raw, "<<<<<<<") {
		t.Fatalf("conflict view: %v %q", err, fd.Raw)
	}
	do(t, r, Op{Name: "abort"})
	if s = status(t, r); s.State != "" || s.Dirty() {
		t.Fatalf("abort left %+v", s)
	}

	// again, resolve with theirs and continue
	_, _ = r.Do(context.Background(), Op{Name: "merge", Ref: "other"})
	do(t, r, Op{Name: "resolve-theirs", Path: "a"})
	do(t, r, Op{Name: "continue"})
	if s = status(t, r); s.State != "" || s.Dirty() {
		t.Fatalf("continue left %+v", s)
	}
	if b, _ := os.ReadFile(filepath.Join(r.Path, "a")); string(b) != "other\n" {
		t.Fatalf("resolved content %q", b)
	}
}

func TestRebaseAndSkip(t *testing.T) {
	r := newRepo(t)
	commit(t, r, "a", "base\n", "c1")
	sh(t, r.Path, "git", "switch", "-q", "-c", "topic")
	commit(t, r, "t", "1", "topic work")
	sh(t, r.Path, "git", "switch", "-q", "main")
	commit(t, r, "m", "1", "main work")
	sh(t, r.Path, "git", "switch", "-q", "topic")
	do(t, r, Op{Name: "rebase", Ref: "main"})
	if got := sh(t, r.Path, "git", "log", "--format=%s", "-3"); got != "topic work\nmain work\nc1" {
		t.Fatalf("log after rebase:\n%s", got)
	}
}

func TestCherryPickRevertReset(t *testing.T) {
	r := newRepo(t)
	commit(t, r, "a", "1", "c1")
	sh(t, r.Path, "git", "switch", "-q", "-c", "side")
	pick := commit(t, r, "p", "1", "to pick")
	sh(t, r.Path, "git", "switch", "-q", "main")
	do(t, r, Op{Name: "cherry-pick", Ref: pick})
	if got := sh(t, r.Path, "git", "log", "-1", "--format=%s"); got != "to pick" {
		t.Fatalf("cherry-pick: %q", got)
	}
	do(t, r, Op{Name: "revert", Ref: "HEAD"})
	if got := sh(t, r.Path, "git", "log", "-1", "--format=%s"); !strings.HasPrefix(got, "Revert") {
		t.Fatalf("revert: %q", got)
	}
	first := sh(t, r.Path, "git", "rev-list", "--max-parents=0", "HEAD")
	if _, err := r.Do(context.Background(), Op{Name: "reset", Mode: "hard", Ref: first}); !errors.Is(err, ErrConfirm) {
		t.Fatalf("hard reset needs confirm: %v", err)
	}
	do(t, r, Op{Name: "reset", Mode: "soft", Ref: "HEAD~1"})
	if s := status(t, r); len(s.Staged) == 0 {
		t.Fatal("soft reset keeps changes staged")
	}
	do(t, r, Op{Name: "reset", Mode: "mixed", Ref: "HEAD"})
	if s := status(t, r); len(s.Staged) != 0 || len(s.Untracked)+len(s.Unstaged) == 0 {
		t.Fatalf("mixed reset: %+v", s)
	}
	do(t, r, Op{Name: "reset", Mode: "hard", Ref: first, Confirm: true})
	if s := status(t, r); s.Dirty() {
		t.Fatalf("hard reset left %+v", s)
	}
	if h := sh(t, r.Path, "git", "rev-parse", "HEAD"); h != first {
		t.Fatalf("HEAD %s != %s", h, first)
	}
}

func TestStashAndTags(t *testing.T) {
	r := newRepo(t)
	commit(t, r, "a", "1", "c1")
	write(t, r, "a", "2")
	write(t, r, "u", "u")
	do(t, r, Op{Name: "stash-push", Message: "wip", Untracked: true})
	if s := status(t, r); s.Dirty() {
		t.Fatalf("stash left %+v", s)
	}
	refs, _ := r.Refs(context.Background())
	if len(refs.Stashes) != 1 || !strings.Contains(refs.Stashes[0].Message, "wip") {
		t.Fatalf("stashes %+v", refs.Stashes)
	}
	do(t, r, Op{Name: "stash-pop", Index: 0})
	if s := status(t, r); len(s.Unstaged) != 1 || len(s.Untracked) != 1 {
		t.Fatalf("pop restored %+v", s)
	}
	do(t, r, Op{Name: "stash-push"})
	if _, err := r.Do(context.Background(), Op{Name: "stash-drop", Index: 0}); !errors.Is(err, ErrConfirm) {
		t.Fatalf("drop needs confirm: %v", err)
	}
	do(t, r, Op{Name: "stash-drop", Index: 0, Confirm: true})

	do(t, r, Op{Name: "tag-create", Name2: "v1"})
	do(t, r, Op{Name: "tag-create", Name2: "v2", Annotation: "release"})
	refs, _ = r.Refs(context.Background())
	if len(refs.Tags) != 2 || !refs.Tags[1].Annotated {
		t.Fatalf("tags %+v", refs.Tags)
	}
	head := sh(t, r.Path, "git", "rev-parse", "HEAD")
	if refs.Tags[1].Hash != head {
		t.Fatalf("annotated tag must resolve to the commit: %s vs %s", refs.Tags[1].Hash, head)
	}
	do(t, r, Op{Name: "tag-delete", Name2: "v1", Confirm: true})
}

func TestFetchPullPushWithLocalRemote(t *testing.T) {
	isolate(t)
	bare := t.TempDir()
	sh(t, bare, "git", "init", "-q", "--bare", "-b", "main")
	r := newRepo(t)
	commit(t, r, "a", "1", "c1")
	sh(t, r.Path, "git", "remote", "add", "origin", bare)
	do(t, r, Op{Name: "push", Remote: "origin", Branch: "main", SetUp: true})

	// second clone pushes a commit, first one fetches and sees "behind 1"
	other := t.TempDir()
	sh(t, other, "git", "clone", "-q", bare, "w")
	w := Open(filepath.Join(other, "w"))
	commit(t, w, "b", "1", "from other")
	sh(t, w.Path, "git", "push", "-q", "origin", "main")

	do(t, r, Op{Name: "fetch", Remote: "origin", Prune: true})
	if s := status(t, r); s.Behind != 1 || s.Ahead != 0 {
		t.Fatalf("ahead/behind %d/%d", s.Ahead, s.Behind)
	}
	do(t, r, Op{Name: "pull", Mode: "ffonly"})
	if s := status(t, r); s.Behind != 0 {
		t.Fatalf("still behind: %+v", s)
	}
	commit(t, r, "c", "1", "local")
	if s := status(t, r); s.Ahead != 1 {
		t.Fatalf("ahead %d", s.Ahead)
	}
	do(t, r, Op{Name: "push"})
	if s := status(t, r); s.Ahead != 0 {
		t.Fatalf("ahead after push %d", s.Ahead)
	}
	if _, err := r.Do(context.Background(), Op{Name: "push", Force: true}); !errors.Is(err, ErrConfirm) {
		t.Fatalf("force push needs confirm: %v", err)
	}
	refs, _ := r.Refs(context.Background())
	if len(refs.RemoteNames) != 1 || refs.RemoteNames[0] != "origin" || len(refs.Remotes) != 1 {
		t.Fatalf("remotes %+v", refs)
	}
}

func TestCommitInfoAndDiff(t *testing.T) {
	r := newRepo(t)
	first := commit(t, r, "a.txt", "one\n", "first")
	write(t, r, "a.txt", "one\ntwo\n")
	write(t, r, "dir/b.txt", "b\n")
	sh(t, r.Path, "git", "add", "-A")
	sh(t, r.Path, "git", "commit", "-q", "-m", "second\n\nlong body")
	head := sh(t, r.Path, "git", "rev-parse", "HEAD")

	ci, err := r.Commit(context.Background(), head)
	if err != nil || len(ci.Files) != 2 || !strings.Contains(ci.Message, "long body") {
		t.Fatalf("%v %+v", err, ci)
	}
	if ci.Files[0].Path != "a.txt" || ci.Files[0].Add != 1 || ci.Files[1].Status != "A" {
		t.Fatalf("files %+v", ci.Files)
	}
	root, err := r.Commit(context.Background(), first)
	if err != nil || len(root.Files) != 1 || root.Files[0].Status != "A" {
		t.Fatalf("root commit: %v %+v", err, root)
	}
	fd, err := r.CommitDiff(context.Background(), head, "a.txt", "")
	if err != nil || len(fd.Hunks) != 1 || fd.Hunks[0].Lines[len(fd.Hunks[0].Lines)-1] != "+two" {
		t.Fatalf("%v %+v", err, fd)
	}
	if _, err := r.Commit(context.Background(), "--output=x"); err == nil {
		t.Fatal("option-like hash must fail")
	}
}

func TestRenameInCommit(t *testing.T) {
	r := newRepo(t)
	commit(t, r, "old.txt", strings.Repeat("content line\n", 20), "c1")
	sh(t, r.Path, "git", "mv", "old.txt", "new.txt")
	sh(t, r.Path, "git", "commit", "-q", "-m", "rename")
	ci, err := r.Commit(context.Background(), "HEAD")
	if err != nil || len(ci.Files) != 1 || ci.Files[0].Status != "R" || ci.Files[0].OldPath != "old.txt" || ci.Files[0].Path != "new.txt" {
		t.Fatalf("%v %+v", err, ci.Files)
	}
}

func TestCheckRefAndPath(t *testing.T) {
	for _, bad := range []string{"", "-x", "--force", "a..b", "a b", "a;b", "$(x)", "a\nb"} {
		if CheckRef(bad) == nil {
			t.Errorf("CheckRef(%q) should fail", bad)
		}
	}
	for _, ok := range []string{"main", "feature/x-1", "HEAD~2", "origin/main", "v1.0.0", "stash@{0}", "abc123"} {
		if err := CheckRef(ok); err != nil {
			t.Errorf("CheckRef(%q): %v", ok, err)
		}
	}
	for _, bad := range []string{"", "/etc/passwd", "../x", "a/../b"} {
		if CheckPath(bad) == nil {
			t.Errorf("CheckPath(%q) should fail", bad)
		}
	}
}

func TestContextCancelKillsGit(t *testing.T) {
	r := newRepo(t)
	commit(t, r, "a", "1", "c")
	ctx, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
	defer cancel()
	time.Sleep(time.Millisecond)
	if _, err := r.read(ctx, "status"); err == nil {
		t.Fatal("expected context error")
	}
}

// A cancelled request must not poison the cache: the next request still sees the whole history.
func TestGraphCancelledCountIsNotCached(t *testing.T) {
	r := newRepo(t)
	for i := 0; i < 5; i++ {
		commit(t, r, "f.txt", fmt.Sprint(i), fmt.Sprintf("c%d", i))
	}
	var g Grapher
	dead, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := g.Page(dead, r, PageOpts{Limit: 100, WIP: true}); err == nil {
		t.Fatal("a cancelled context should fail the page")
	}
	p, err := g.Page(context.Background(), r, PageOpts{Limit: 100, WIP: true})
	if err != nil {
		t.Fatal(err)
	}
	if p.Total != 6 || len(p.Rows) != 6 || p.HasMore {
		t.Fatalf("want 6 rows (5 commits + wip), got total=%d rows=%d more=%v", p.Total, len(p.Rows), p.HasMore)
	}
}
