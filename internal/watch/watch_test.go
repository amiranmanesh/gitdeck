package watch

import (
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func tmpRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	dir, _ = filepath.EvalSymlinks(dir)
	cmd := exec.Command("git", "init", "-q", "-b", "main")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	return dir
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("timed out waiting for condition")
}

func TestFullWatchDebouncesWorkTreeEvents(t *testing.T) {
	repo := tmpRepo(t)
	var n atomic.Int32
	m, err := New(80*time.Millisecond, func(string) { n.Add(1) })
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	m.Light(repo, filepath.Join(repo, ".git"))
	m.SetFull(repo, true)

	// a burst of writes must collapse into one callback
	for i := 0; i < 10; i++ {
		_ = os.WriteFile(filepath.Join(repo, "f.txt"), []byte{byte(i)}, 0o644)
	}
	waitFor(t, func() bool { return n.Load() >= 1 })
	time.Sleep(250 * time.Millisecond)
	if got := n.Load(); got != 1 {
		t.Fatalf("burst should debounce to 1 callback, got %d", got)
	}

	// new nested directories are picked up
	_ = os.MkdirAll(filepath.Join(repo, "a", "b"), 0o755)
	time.Sleep(250 * time.Millisecond)
	before := n.Load()
	_ = os.WriteFile(filepath.Join(repo, "a", "b", "deep.txt"), []byte("x"), 0o644)
	waitFor(t, func() bool { return n.Load() > before })
}

func TestLightWatchSeesGitDirButNotWorkTree(t *testing.T) {
	repo := tmpRepo(t)
	var n atomic.Int32
	m, _ := New(50*time.Millisecond, func(string) { n.Add(1) })
	defer m.Close()
	m.Light(repo, filepath.Join(repo, ".git"))

	_ = os.WriteFile(filepath.Join(repo, "f.txt"), []byte("x"), 0o644)
	time.Sleep(300 * time.Millisecond)
	if n.Load() != 0 {
		t.Fatalf("work tree writes must be ignored by the light watch, got %d", n.Load())
	}
	cmd := exec.Command("git", "-C", repo, "add", "f.txt")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	waitFor(t, func() bool { return n.Load() >= 1 })
}

func TestSkippedDirsAreNotWatched(t *testing.T) {
	repo := tmpRepo(t)
	_ = os.MkdirAll(filepath.Join(repo, "node_modules", "pkg"), 0o755)
	_ = os.MkdirAll(filepath.Join(repo, "src"), 0o755)
	var n atomic.Int32
	m, _ := New(50*time.Millisecond, func(string) { n.Add(1) })
	defer m.Close()
	m.Light(repo, filepath.Join(repo, ".git"))
	m.SetFull(repo, true)
	time.Sleep(100 * time.Millisecond)
	_ = os.WriteFile(filepath.Join(repo, "node_modules", "pkg", "i.js"), []byte("x"), 0o644)
	time.Sleep(300 * time.Millisecond)
	if n.Load() != 0 {
		t.Fatalf("node_modules must be ignored, got %d callbacks", n.Load())
	}
	_ = os.WriteFile(filepath.Join(repo, "src", "a.go"), []byte("x"), 0o644)
	waitFor(t, func() bool { return n.Load() >= 1 })
}

func TestSetFullOffReleasesDirs(t *testing.T) {
	repo := tmpRepo(t)
	_ = os.MkdirAll(filepath.Join(repo, "src"), 0o755)
	m, _ := New(50*time.Millisecond, func(string) {})
	defer m.Close()
	m.Light(repo, filepath.Join(repo, ".git"))
	m.SetFull(repo, true)
	m.mu.Lock()
	full := len(m.repos[repo].dirs)
	m.mu.Unlock()
	m.SetFull(repo, false)
	m.mu.Lock()
	light := len(m.repos[repo].dirs)
	m.mu.Unlock()
	if !(full > 1 && light == 1) {
		t.Fatalf("full=%d light=%d", full, light)
	}
}

// Reading git state must not wake the watcher: attribute-only events on .git files are ignored.
func TestGitDirAttributeOnlyChangesAreIgnored(t *testing.T) {
	repo := tmpRepo(t)
	head := filepath.Join(repo, ".git", "HEAD")
	var n atomic.Int32
	m, _ := New(50*time.Millisecond, func(string) { n.Add(1) })
	defer m.Close()
	m.Light(repo, filepath.Join(repo, ".git"))
	for i := 0; i < 3; i++ {
		_ = os.Chmod(head, 0o600)
		_ = os.Chmod(head, 0o644)
	}
	time.Sleep(400 * time.Millisecond)
	if n.Load() != 0 {
		t.Fatalf("chmod-only events inside .git must not trigger refreshes, got %d", n.Load())
	}
}
