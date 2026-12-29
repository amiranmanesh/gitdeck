package server

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"gitdeck/internal/config"
	"gitdeck/internal/discover"
	"gitdeck/internal/gitx"
)

// Summary is the compact per-repo state shown in the sidebar.
type Summary struct {
	Branch     string `json:"branch"`
	Detached   bool   `json:"detached"`
	Unborn     bool   `json:"unborn"`
	Upstream   string `json:"upstream,omitempty"`
	Ahead      int    `json:"ahead"`
	Behind     int    `json:"behind"`
	Staged     int    `json:"staged"`
	Unstaged   int    `json:"unstaged"`
	Untracked  int    `json:"untracked"`
	Conflicted int    `json:"conflicted"`
	State      string `json:"state,omitempty"`
	Dirty      bool   `json:"dirty"`
	Error      string `json:"error,omitempty"`
	Updated    int64  `json:"updated"`
}

// RepoEntry is one known repository.
type RepoEntry struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
	Rel  string `json:"rel"`
	WS   string `json:"ws"`

	mu      sync.Mutex // serialises write operations
	grapher gitx.Grapher
	sum     Summary
	sumMu   sync.RWMutex
}

// Summary returns the latest cached summary.
func (e *RepoEntry) Summary() Summary {
	e.sumMu.RLock()
	defer e.sumMu.RUnlock()
	return e.sum
}

func (e *RepoEntry) setSummary(s Summary) (changed bool) {
	e.sumMu.Lock()
	defer e.sumMu.Unlock()
	old := e.sum
	s.Updated = old.Updated
	changed = s != old
	if changed {
		s.Updated = time.Now().UnixMilli()
	}
	e.sum = s
	return changed
}

// Repo opens the git wrapper for the entry.
func (e *RepoEntry) Repo() gitx.Repo { return gitx.Open(e.Path) }

func repoID(path string) string {
	h := sha1.Sum([]byte("repo:" + path))
	return hex.EncodeToString(h[:])[:10]
}

// Registry maps workspaces to the repositories found below them.
type Registry struct {
	mu       sync.RWMutex
	byID     map[string]*RepoEntry
	byPath   map[string]*RepoEntry
	order    []*RepoEntry
	missing  map[string]bool // workspace id -> folder is gone
	scanning bool
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{byID: map[string]*RepoEntry{}, byPath: map[string]*RepoEntry{}, missing: map[string]bool{}}
}

// Get looks a repo up by id.
func (r *Registry) Get(id string) *RepoEntry {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.byID[id]
}

// ByPath looks a repo up by its absolute path.
func (r *Registry) ByPath(p string) *RepoEntry {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.byPath[p]
}

// All returns the repos in display order.
func (r *Registry) All() []*RepoEntry {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]*RepoEntry(nil), r.order...)
}

// Scanning reports whether a scan is in progress.
func (r *Registry) Scanning() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.scanning
}

// Missing reports whether the folder of a workspace no longer exists.
func (r *Registry) Missing(wsID string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.missing[wsID]
}

// Sync rescans all workspaces. It returns the entries that are new and the ones that vanished.
func (r *Registry) Sync(ctx context.Context, wss []config.Workspace) (added, removed []*RepoEntry) {
	r.mu.Lock()
	r.scanning = true
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		r.scanning = false
		r.mu.Unlock()
	}()

	var order []*RepoEntry
	seen := map[string]bool{}
	missing := map[string]bool{}
	byPath := map[string]*RepoEntry{}
	var fresh []*RepoEntry

	r.mu.RLock()
	old := r.byPath
	r.mu.RUnlock()

	for _, ws := range wss {
		found, err := discover.Scan(ctx, ws.Path)
		if err != nil {
			missing[ws.ID] = true
			continue
		}
		for _, f := range found {
			if seen[f.Path] {
				continue
			}
			seen[f.Path] = true
			e := old[f.Path]
			if e == nil {
				name := filepath.Base(f.Path)
				e = &RepoEntry{ID: repoID(f.Path), Name: name, Path: f.Path, Rel: f.Rel, WS: ws.ID}
				fresh = append(fresh, e)
			} else if e.WS != ws.ID || e.Rel != f.Rel {
				// same repo reached through another workspace: keep one entry, refresh labels
				e.WS, e.Rel = ws.ID, f.Rel
			}
			byPath[f.Path] = e
			order = append(order, e)
		}
	}
	for p, e := range old {
		if _, ok := byPath[p]; !ok {
			removed = append(removed, e)
		}
	}
	byID := make(map[string]*RepoEntry, len(order))
	for _, e := range order {
		byID[e.ID] = e
	}
	r.mu.Lock()
	r.byID, r.byPath, r.order, r.missing = byID, byPath, order, missing
	r.mu.Unlock()
	return fresh, removed
}

// ComputeSummary runs git status for one repo and stores the result.
func ComputeSummary(ctx context.Context, e *RepoEntry) (Summary, bool) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var s Summary
	st, err := e.Repo().Status(ctx, gitx.StatusOpts{CollapseUntracked: true})
	if err != nil {
		s.Error = errText(err)
		changed := e.setSummary(s)
		return e.Summary(), changed
	}
	s = Summary{
		Branch: st.Branch, Detached: st.Detached, Unborn: st.Unborn, Upstream: st.Upstream,
		Ahead: st.Ahead, Behind: st.Behind,
		Staged: len(st.Staged), Unstaged: len(st.Unstaged), Untracked: len(st.Untracked), Conflicted: len(st.Conflicted),
		State: st.State, Dirty: st.Dirty(),
	}
	changed := e.setSummary(s)
	// Return the stored copy: it carries the Updated stamp the UI uses to drop its loading state.
	return e.Summary(), changed
}

// gitDirOf returns the git directory used for the light watch.
func gitDirOf(ctx context.Context, e *RepoEntry) string {
	p := filepath.Join(e.Path, ".git")
	if fi, err := os.Stat(p); err == nil && fi.IsDir() {
		return p
	}
	d, err := e.Repo().GitDir(ctx)
	if err != nil {
		return ""
	}
	return d
}

func sortedByName(es []*RepoEntry) {
	sort.SliceStable(es, func(i, j int) bool {
		return strings.ToLower(es[i].Rel) < strings.ToLower(es[j].Rel)
	})
}
