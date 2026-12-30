package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gitdeck/internal/config"
	"gitdeck/internal/gitx"
)

const maxUntracked = 5000

func (s *Server) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "version": s.version})
	})
	mux.HandleFunc("GET /api/session", s.handleSession)
	mux.HandleFunc("POST /api/login", s.handleLogin)
	mux.HandleFunc("POST /api/logout", s.handleLogout)
	mux.HandleFunc("GET /api/ws", s.handleWS)

	mux.HandleFunc("GET /api/state", s.handleState)
	mux.HandleFunc("POST /api/workspaces", s.handleAddWorkspace)
	mux.HandleFunc("DELETE /api/workspaces/{id}", s.handleRemoveWorkspace)
	mux.HandleFunc("POST /api/rescan", s.handleRescan)
	mux.HandleFunc("PUT /api/layout/repos/{id}", s.handleRepoPref)
	mux.HandleFunc("PUT /api/layout/workspaces/{id}", s.handleWorkspaceLayout)
	mux.HandleFunc("GET /api/fs", s.handleFS)

	mux.HandleFunc("GET /api/repos/{id}/status", s.repo(s.handleStatus))
	mux.HandleFunc("GET /api/repos/{id}/graph", s.repo(s.handleGraph))
	mux.HandleFunc("GET /api/repos/{id}/commit/{hash}", s.repo(s.handleCommit))
	mux.HandleFunc("GET /api/repos/{id}/diff", s.repo(s.handleDiff))
	mux.HandleFunc("GET /api/repos/{id}/refs", s.repo(s.handleRefs))
	mux.HandleFunc("GET /api/repos/{id}/tree", s.repo(s.handleTree))
	mux.HandleFunc("GET /api/repos/{id}/files", s.repo(s.handleFileList))
	mux.HandleFunc("GET /api/repos/{id}/file", s.repo(s.handleFile))
	mux.HandleFunc("POST /api/repos/{id}/op", s.repo(s.handleOp))

	mux.HandleFunc("GET /api/connections", s.handleConnections)
	mux.HandleFunc("GET /api/connections/options", s.handleConnectOptions)
	mux.HandleFunc("POST /api/connections", s.handleConnect)
	mux.HandleFunc("PUT /api/connections/{id}", s.handleConnectionUpdate)
	mux.HandleFunc("DELETE /api/connections/{id}", s.handleConnectionRemove)
	mux.HandleFunc("GET /api/connections/{id}/repos", s.handleConnectionRepos)
	mux.HandleFunc("POST /api/connections/{id}/clone", s.handleClone)
	mux.HandleFunc("GET /api/clones/{id}", s.handleCloneStatus)

	mux.HandleFunc("GET /api/ai/providers", s.handleAIProviders)
	mux.HandleFunc("PUT /api/ai/settings", s.handleAISettings)
	mux.HandleFunc("POST /api/ai/agents", s.handleAgentAdd)
	mux.HandleFunc("POST /api/ai/agents/{id}/check", s.handleAgentCheck)
	mux.HandleFunc("POST /api/ai/agents/{id}/login", s.handleAgentLogin)
	mux.HandleFunc("DELETE /api/ai/agents/{id}", s.handleAgentRemove)
	mux.HandleFunc("POST /api/repos/{id}/ai", s.repo(s.handleAI))
	mux.HandleFunc("GET /api/repos/{id}/context", s.repo(s.handleContext))
	mux.HandleFunc("PUT /api/repos/{id}/context", s.repo(s.handleContextSave))
	mux.HandleFunc("POST /api/repos/{id}/context/validate", s.repo(s.handleContextValidate))
	mux.HandleFunc("PUT /api/repos/{id}/context/docs", s.repo(s.handleContextDocs))
	mux.HandleFunc("POST /api/repos/{id}/context/generate", s.repo(s.handleContextGenerate))
}

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"authRequired": s.authRequired,
		"authed":       !s.authRequired || s.authed(r),
		"version":      s.version,
	})
}

type repoHandler func(w http.ResponseWriter, r *http.Request, e *RepoEntry)

func (s *Server) repo(h repoHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		e := s.reg.Get(r.PathValue("id"))
		if e == nil {
			writeErr(w, http.StatusNotFound, "no_repo", "this repository is not in a workspace any more")
			return
		}
		h(w, r, e)
	}
}

type wsView struct {
	config.Workspace
	Missing bool `json:"missing,omitempty"`
}

type repoView struct {
	*RepoEntry
	Summary Summary `json:"summary"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	wss := s.cfg.Snapshot()
	views := make([]wsView, 0, len(wss))
	for _, ws := range wss {
		views = append(views, wsView{Workspace: ws, Missing: s.reg.Missing(ws.ID)})
	}
	all := s.reg.All()
	repos := make([]repoView, 0, len(all))
	for _, e := range all {
		repos = append(repos, repoView{RepoEntry: e, Summary: e.Summary()})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"version": s.version, "workspaces": views, "repos": repos, "scanning": s.reg.Scanning(),
		"layout": s.cfg.LayoutSnapshot(), "labelColors": config.LabelColors,
	})
}

func (s *Server) handleAddWorkspace(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path    string `json:"path"`
		Confirm bool   `json:"confirm"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	p := strings.TrimSpace(body.Path)
	if p == "~" || strings.HasPrefix(p, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(h, strings.TrimPrefix(p, "~"))
		}
	}
	if !filepath.IsAbs(p) {
		writeErr(w, http.StatusBadRequest, "bad_path", "enter an absolute folder path, for example /Users/you/Projects")
		return
	}
	real, err := filepath.EvalSymlinks(filepath.Clean(p))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "no_folder", "that folder does not exist")
		return
	}
	if fi, err := os.Stat(real); err != nil || !fi.IsDir() {
		writeErr(w, http.StatusBadRequest, "not_dir", "that path is not a folder")
		return
	}
	if what := broadRoot(real); what != "" && !body.Confirm {
		writeErr(w, http.StatusConflict, "broad_root", "that is "+what+", so GitDeck would scan everything inside it. Confirm to add it anyway, or pick a folder that holds your projects.")
		return
	}
	ws, added, err := s.cfg.AddWorkspace(real)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "could not save the workspace list: "+err.Error())
		return
	}
	if added {
		s.Rescan()
	}
	writeJSON(w, http.StatusOK, map[string]any{"workspace": ws, "added": added})
}

// broadRoot names the folders that are almost never meant as a workspace root:
// the filesystem root and the user's whole home folder. It returns "" for any
// other folder. real must already be symlink-resolved.
func broadRoot(real string) string {
	if real == string(filepath.Separator) {
		return "the root of the disk"
	}
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		if rh, err := filepath.EvalSymlinks(h); err == nil {
			h = rh
		}
		if filepath.Clean(h) == real {
			return "your whole home folder"
		}
	}
	return ""
}

func (s *Server) handleRemoveWorkspace(w http.ResponseWriter, r *http.Request) {
	ok, err := s.cfg.RemoveWorkspace(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "could not save the workspace list: "+err.Error())
		return
	}
	if !ok {
		writeErr(w, http.StatusNotFound, "no_workspace", "that workspace is not in the list")
		return
	}
	s.Rescan()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleRescan(w http.ResponseWriter, r *http.Request) {
	s.Rescan()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

type fsEntry struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	IsRepo bool   `json:"isRepo"`
}

// handleFS lists sub folders so the web UI can offer a folder picker.
func (s *Server) handleFS(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	home, _ := os.UserHomeDir()
	if p == "" {
		p = home
	}
	p = filepath.Clean(p)
	if !filepath.IsAbs(p) {
		writeErr(w, http.StatusBadRequest, "bad_path", "path must be absolute")
		return
	}
	ents, err := os.ReadDir(p)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "unreadable", "cannot open that folder: "+errText(err))
		return
	}
	showHidden := r.URL.Query().Get("hidden") == "1"
	out := make([]fsEntry, 0, len(ents))
	for _, d := range ents {
		name := d.Name()
		if !showHidden && strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(p, name)
		isDir := d.IsDir()
		if d.Type()&os.ModeSymlink != 0 {
			if fi, err := os.Stat(full); err == nil && fi.IsDir() {
				isDir = true
			}
		}
		if !isDir {
			continue
		}
		_, gerr := os.Stat(filepath.Join(full, ".git"))
		out = append(out, fsEntry{Name: name, Path: full, IsRepo: gerr == nil})
		if len(out) >= 2000 {
			break
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	parent := filepath.Dir(p)
	if parent == p {
		parent = ""
	}
	_, selfRepo := os.Stat(filepath.Join(p, ".git"))
	writeJSON(w, http.StatusOK, map[string]any{
		"path": p, "parent": parent, "home": home, "entries": out, "isRepo": selfRepo == nil,
	})
}

func reqCtx(r *http.Request, d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), d)
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request, e *RepoEntry) {
	ctx, cancel := reqCtx(r, 30*time.Second)
	defer cancel()
	st, err := e.Repo().Status(ctx, gitx.StatusOpts{})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "git", errText(err))
		return
	}
	truncated := false
	if len(st.Untracked) > maxUntracked {
		st.Untracked = st.Untracked[:maxUntracked]
		truncated = true
	}
	writeJSON(w, http.StatusOK, struct {
		*gitx.Status
		UntrackedTruncated bool `json:"untrackedTruncated,omitempty"`
	}{st, truncated})
}

func (s *Server) handleGraph(w http.ResponseWriter, r *http.Request, e *RepoEntry) {
	ctx, cancel := reqCtx(r, 60*time.Second)
	defer cancel()
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	if offset < 0 {
		offset = 0
	}
	order := q.Get("order")
	var wip bool
	switch q.Get("wip") {
	case "1":
		wip = true
	case "0":
		wip = false
	default:
		if st, err := e.Repo().Status(ctx, gitx.StatusOpts{CollapseUntracked: true}); err == nil {
			wip = st.Dirty()
		}
	}
	page, err := e.grapher.Page(ctx, e.Repo(), gitx.PageOpts{Offset: offset, Limit: limit, Order: order, WIP: wip})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "git", errText(err))
		return
	}
	writeJSON(w, http.StatusOK, struct {
		*gitx.GraphPage
		WIP bool `json:"wip"`
	}{page, wip})
}

func (s *Server) handleCommit(w http.ResponseWriter, r *http.Request, e *RepoEntry) {
	hash := r.PathValue("hash")
	if err := gitx.CheckRef(hash); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_ref", errText(err))
		return
	}
	ctx, cancel := reqCtx(r, 30*time.Second)
	defer cancel()
	ci, err := e.Repo().Commit(ctx, hash)
	if err != nil {
		writeErr(w, http.StatusNotFound, "git", errText(err))
		return
	}
	writeJSON(w, http.StatusOK, ci)
}

func (s *Server) handleDiff(w http.ResponseWriter, r *http.Request, e *RepoEntry) {
	q := r.URL.Query()
	path := q.Get("path")
	if err := gitx.CheckPath(path); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_path", errText(err))
		return
	}
	ctx, cancel := reqCtx(r, 30*time.Second)
	defer cancel()
	var (
		fd  *gitx.FileDiff
		err error
	)
	if c := q.Get("commit"); c != "" {
		if err := gitx.CheckRef(c); err != nil {
			writeErr(w, http.StatusBadRequest, "bad_ref", errText(err))
			return
		}
		old := q.Get("old")
		if old != "" {
			if err := gitx.CheckPath(old); err != nil {
				writeErr(w, http.StatusBadRequest, "bad_path", errText(err))
				return
			}
		}
		fd, err = e.Repo().CommitDiff(ctx, c, path, old)
	} else {
		switch kind := q.Get("kind"); kind {
		case "staged", "unstaged", "untracked", "conflict":
			fd, err = e.Repo().WorkDiff(ctx, kind, path)
		default:
			writeErr(w, http.StatusBadRequest, "bad_kind", "kind must be staged, unstaged, untracked or conflict")
			return
		}
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "git", errText(err))
		return
	}
	if fd == nil {
		fd = &gitx.FileDiff{Path: path, Hunks: []gitx.Hunk{}}
	}
	writeJSON(w, http.StatusOK, fd)
}

// browseRev reads and validates ?rev= (default HEAD).
func browseRev(w http.ResponseWriter, r *http.Request) (string, bool) {
	rev := r.URL.Query().Get("rev")
	if rev == "" {
		rev = "HEAD"
	}
	if err := gitx.CheckRef(rev); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_ref", errText(err))
		return "", false
	}
	return rev, true
}

// handleTree lists one directory at a revision (a file manager view; read only).
func (s *Server) handleTree(w http.ResponseWriter, r *http.Request, e *RepoEntry) {
	rev, ok := browseRev(w, r)
	if !ok {
		return
	}
	dir := strings.Trim(r.URL.Query().Get("path"), "/")
	if dir != "" {
		if err := gitx.CheckPath(dir); err != nil {
			writeErr(w, http.StatusBadRequest, "bad_path", errText(err))
			return
		}
	}
	ctx, cancel := reqCtx(r, 30*time.Second)
	defer cancel()
	repo := e.Repo()
	if rev == "HEAD" && repo.HeadOID(ctx) == "" {
		writeJSON(w, http.StatusOK, map[string]any{"rev": rev, "path": dir, "entries": []gitx.TreeEntry{}, "unborn": true})
		return
	}
	entries, err := repo.Tree(ctx, rev, dir)
	if err != nil {
		writeErr(w, http.StatusNotFound, "no_tree", errText(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rev": rev, "path": dir, "entries": entries})
}

// handleFileList returns every file path at a revision, for the name filter.
func (s *Server) handleFileList(w http.ResponseWriter, r *http.Request, e *RepoEntry) {
	rev, ok := browseRev(w, r)
	if !ok {
		return
	}
	ctx, cancel := reqCtx(r, 30*time.Second)
	defer cancel()
	repo := e.Repo()
	if rev == "HEAD" && repo.HeadOID(ctx) == "" {
		writeJSON(w, http.StatusOK, map[string]any{"rev": rev, "files": []string{}})
		return
	}
	files, more, err := repo.FileList(ctx, rev)
	if err != nil {
		writeErr(w, http.StatusNotFound, "no_tree", errText(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rev": rev, "files": files, "more": more})
}

// handleFile returns one file as stored at a revision.
func (s *Server) handleFile(w http.ResponseWriter, r *http.Request, e *RepoEntry) {
	rev, ok := browseRev(w, r)
	if !ok {
		return
	}
	p := r.URL.Query().Get("path")
	if err := gitx.CheckPath(p); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_path", errText(err))
		return
	}
	ctx, cancel := reqCtx(r, 30*time.Second)
	defer cancel()
	fc, err := e.Repo().File(ctx, rev, p)
	if err != nil {
		writeErr(w, http.StatusNotFound, "no_file", errText(err))
		return
	}
	writeJSON(w, http.StatusOK, fc)
}

func (s *Server) handleRefs(w http.ResponseWriter, r *http.Request, e *RepoEntry) {
	ctx, cancel := reqCtx(r, 30*time.Second)
	defer cancel()
	refs, err := e.Repo().Refs(ctx)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "git", errText(err))
		return
	}
	writeJSON(w, http.StatusOK, refs)
}

// usesNetwork reports whether an operation talks to a remote.
func usesNetwork(op string) bool {
	switch op {
	case "fetch", "pull", "push", "push-tag", "remote-branch-delete", "remote-tag-delete":
		return true
	}
	return false
}

func opTimeout(name string) time.Duration {
	if usesNetwork(name) {
		return 3 * time.Minute
	}
	return 60 * time.Second
}

func (s *Server) handleOp(w http.ResponseWriter, r *http.Request, e *RepoEntry) {
	var op gitx.Op
	if !readJSON(w, r, &op) {
		return
	}
	if op.Name == "" {
		writeErr(w, http.StatusBadRequest, "no_op", "the request needs an op name")
		return
	}
	// One write at a time per repo: git's own index lock would otherwise fail the second request.
	e.mu.Lock()
	ctx, cancel := context.WithTimeout(s.ctx, opTimeout(op.Name))
	repo, out := e.Repo(), ""
	var err error
	if usesNetwork(op.Name) {
		repo.Config, err = s.accounts.GitConfig(repo.RemoteURLs(ctx))
	}
	if err == nil {
		out, err = repo.Do(ctx, op)
	}
	cancel()
	e.mu.Unlock()
	s.afterWrite(e)

	if err != nil {
		status, code := http.StatusUnprocessableEntity, "git"
		if errors.Is(err, gitx.ErrConfirm) {
			status, code = http.StatusConflict, "confirm"
		}
		writeJSON(w, status, apiError{Error: errText(err), Code: code, Output: out})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "output": out})
}

// afterWrite refreshes the summary right away instead of waiting for the file watcher.
func (s *Server) afterWrite(e *RepoEntry) {
	go s.refreshOne(e, true)
}

// handleRepoPref hides, unhides or labels one repository in the sidebar.
// Nothing on disk is touched; the choice only lives in GitDeck's config.
func (s *Server) handleRepoPref(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Hidden *bool   `json:"hidden"`
		Label  *string `json:"label"`
		Color  *string `json:"color"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	id := r.PathValue("id")
	if s.reg.Get(id) == nil {
		writeErr(w, http.StatusNotFound, "no_repo", "this repository is not in a workspace any more")
		return
	}
	if body.Color != nil && *body.Color != "" && !config.ValidColor(*body.Color) {
		writeErr(w, http.StatusBadRequest, "bad_color", "pick one of: "+strings.Join(config.LabelColors, ", "))
		return
	}
	if body.Label != nil && utf8.RuneCountInString(strings.TrimSpace(*body.Label)) > config.MaxLabelRunes*4 {
		writeErr(w, http.StatusBadRequest, "bad_label", fmt.Sprintf("keep the label under %d characters", config.MaxLabelRunes))
		return
	}
	if err := s.cfg.SetRepoPref(id, body.Hidden, body.Label, body.Color); err != nil {
		writeErr(w, http.StatusInternalServerError, "save_failed", "could not save the layout: "+err.Error())
		return
	}
	s.hub.broadcast(event{T: "repos"}, "")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "layout": s.cfg.LayoutSnapshot()})
}

// handleWorkspaceLayout folds a folder's repository list or stores its order.
func (s *Server) handleWorkspaceLayout(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Collapsed *bool    `json:"collapsed"`
		Order     []string `json:"order"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	ws := r.PathValue("id")
	known := false
	for _, x := range s.cfg.Snapshot() {
		if x.ID == ws {
			known = true
		}
	}
	if !known {
		writeErr(w, http.StatusNotFound, "no_workspace", "that workspace is not in the list")
		return
	}
	if len(body.Order) > 5000 {
		writeErr(w, http.StatusBadRequest, "bad_order", "too many repositories in the order list")
		return
	}
	if body.Collapsed != nil {
		if err := s.cfg.SetCollapsed(ws, *body.Collapsed); err != nil {
			writeErr(w, http.StatusInternalServerError, "save_failed", "could not save the layout: "+err.Error())
			return
		}
	}
	if body.Order != nil {
		ids := make([]string, 0, len(body.Order))
		for _, id := range body.Order {
			if e := s.reg.Get(id); e != nil && e.WS == ws {
				ids = append(ids, id)
			}
		}
		if err := s.cfg.SetOrder(ws, ids); err != nil {
			writeErr(w, http.StatusInternalServerError, "save_failed", "could not save the layout: "+err.Error())
			return
		}
	}
	s.hub.broadcast(event{T: "repos"}, "")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "layout": s.cfg.LayoutSnapshot()})
}
