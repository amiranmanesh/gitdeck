// Package watch turns file system events of git repositories into debounced
// "this repo changed" callbacks.
//
// Every known repo gets a light watch (its git directory only, one kqueue
// descriptor). Repos that a browser is looking at get a full watch: the ref
// directories and every work-tree directory that is not obviously noise.
package watch

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

// MaxDirs bounds the number of work-tree directories watched per repo.
// Beyond it the repo is reported as degraded and the caller should poll.
const MaxDirs = 4000

var skipNames = map[string]bool{
	"node_modules": true, "vendor": true, ".build": true, "Pods": true, "target": true,
	"__pycache__": true, ".venv": true, "venv": true, ".gradle": true, "DerivedData": true,
	".next": true, ".cache": true, ".DS_Store": true, "dist": true,
}

type repoState struct {
	root     string
	gitDir   string
	full     bool
	degraded bool
	dirs     map[string]struct{}
}

// Manager owns one fsnotify watcher for all repos.
type Manager struct {
	w        *fsnotify.Watcher
	debounce time.Duration
	onChange func(repoPath string)

	mu     sync.Mutex
	repos  map[string]*repoState
	dirs   map[string]string // watched dir -> repo path
	timers map[string]*time.Timer
	closed bool
	done   chan struct{}
}

// New starts the event loop. onChange runs on its own goroutine.
func New(debounce time.Duration, onChange func(repoPath string)) (*Manager, error) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	m := &Manager{
		w: w, debounce: debounce, onChange: onChange,
		repos: map[string]*repoState{}, dirs: map[string]string{}, timers: map[string]*time.Timer{},
		done: make(chan struct{}),
	}
	go m.loop()
	return m, nil
}

// Close stops the watcher.
func (m *Manager) Close() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	for _, t := range m.timers {
		t.Stop()
	}
	m.mu.Unlock()
	_ = m.w.Close()
	<-m.done
}

func (m *Manager) addDir(st *repoState, dir string) bool {
	if _, ok := st.dirs[dir]; ok {
		return true
	}
	if err := m.w.Add(dir); err != nil {
		return false
	}
	st.dirs[dir] = struct{}{}
	m.dirs[dir] = st.root
	return true
}

func (m *Manager) dropDir(st *repoState, dir string) {
	if _, ok := st.dirs[dir]; ok {
		_ = m.w.Remove(dir)
		delete(st.dirs, dir)
		delete(m.dirs, dir)
	}
}

// Light registers a repo with a watch on its git directory.
func (m *Manager) Light(root, gitDir string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return
	}
	if _, ok := m.repos[root]; ok {
		return
	}
	st := &repoState{root: root, gitDir: gitDir, dirs: map[string]struct{}{}}
	m.repos[root] = st
	m.addDir(st, gitDir)
}

// SetFull switches the deep watch on or off.
func (m *Manager) SetFull(root string, on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st, ok := m.repos[root]
	if !ok || m.closed || st.full == on {
		return
	}
	st.full = on
	if !on {
		for d := range st.dirs {
			if d != st.gitDir {
				m.dropDir(st, d)
			}
		}
		st.degraded = false
		return
	}
	for _, sub := range []string{"refs/heads", "refs/tags", "refs/remotes"} {
		base := filepath.Join(st.gitDir, filepath.FromSlash(sub))
		_ = filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
			if err == nil && d.IsDir() {
				m.addDir(st, p)
			}
			return nil
		})
	}
	m.walkTree(st, root)
}

// Degraded reports that the work tree is too large to watch completely.
func (m *Manager) Degraded(root string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	st, ok := m.repos[root]
	return ok && st.degraded
}

// Forget removes every watch of a repo.
func (m *Manager) Forget(root string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st, ok := m.repos[root]
	if !ok {
		return
	}
	for d := range st.dirs {
		m.dropDir(st, d)
	}
	delete(m.repos, root)
	if t, ok := m.timers[root]; ok {
		t.Stop()
		delete(m.timers, root)
	}
}

// walkTree adds every non-noise directory below dir. Caller holds m.mu.
func (m *Manager) walkTree(st *repoState, dir string) {
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if p != st.root {
			if skipNames[d.Name()] || d.Name() == ".git" {
				return fs.SkipDir
			}
			if _, e := os.Lstat(filepath.Join(p, ".git")); e == nil {
				return fs.SkipDir // nested repository has its own watcher
			}
		}
		if len(st.dirs) >= MaxDirs {
			st.degraded = true
			return fs.SkipDir
		}
		m.addDir(st, p)
		return nil
	})
}

func (m *Manager) loop() {
	defer close(m.done)
	for {
		select {
		case ev, ok := <-m.w.Events:
			if !ok {
				return
			}
			m.handle(ev)
		case _, ok := <-m.w.Errors:
			if !ok {
				return
			}
		}
	}
}

func (m *Manager) handle(ev fsnotify.Event) {
	dir := filepath.Dir(ev.Name)
	base := filepath.Base(ev.Name)
	m.mu.Lock()
	root, ok := m.dirs[dir]
	if !ok {
		if r, ok2 := m.dirs[ev.Name]; ok2 && ev.Has(fsnotify.Remove|fsnotify.Rename) {
			if st := m.repos[r]; st != nil {
				m.dropDir(st, ev.Name)
			}
		}
		m.mu.Unlock()
		return
	}
	st := m.repos[root]
	inGit := dir == st.gitDir || strings.HasPrefix(dir, st.gitDir+string(os.PathSeparator))
	// lock files are transient; the rename that follows is what matters
	if strings.HasSuffix(base, ".lock") || base == ".DS_Store" {
		m.mu.Unlock()
		return
	}
	// kqueue reports attribute-only changes (for example git touching .git/index while it reads) as
	// CHMOD. Reacting to them would feed back into the refresh that caused them.
	if inGit && ev.Op == fsnotify.Chmod {
		m.mu.Unlock()
		return
	}
	if st.full && !inGit && ev.Has(fsnotify.Create) {
		if fi, err := os.Lstat(ev.Name); err == nil && fi.IsDir() && !skipNames[base] && base != ".git" {
			m.walkTree(st, ev.Name)
		}
	}
	if ev.Has(fsnotify.Remove | fsnotify.Rename) {
		if _, watched := m.dirs[ev.Name]; watched {
			m.dropDir(st, ev.Name)
		}
	}
	if t, ok := m.timers[root]; ok {
		t.Reset(m.debounce)
	} else if !m.closed {
		m.timers[root] = time.AfterFunc(m.debounce, func() {
			m.mu.Lock()
			delete(m.timers, root)
			closed := m.closed
			m.mu.Unlock()
			if !closed {
				m.onChange(root)
			}
		})
	}
	m.mu.Unlock()
}
