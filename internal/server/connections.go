package server

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"time"

	"gitdeck/internal/accounts"
	"gitdeck/internal/config"
	"gitdeck/internal/gitx"
)

func writeAccountErr(w http.ResponseWriter, err error) {
	var ae *accounts.Error
	if !errors.As(err, &ae) {
		if errors.Is(err, context.Canceled) {
			return // the client went away
		}
		writeErr(w, http.StatusInternalServerError, "internal", errText(err))
		return
	}
	status := http.StatusBadGateway
	switch ae.Code {
	case accounts.CodeBadRequest:
		status = http.StatusBadRequest
	case accounts.CodeNotFound:
		status = http.StatusNotFound
	case accounts.CodeSignIn:
		status = http.StatusUnprocessableEntity // 401 would mean GitDeck's own login
	}
	writeJSON(w, status, map[string]string{"error": ae.Msg, "code": ae.Code, "hint": ae.Hint})
}

func (s *Server) handleConnections(w http.ResponseWriter, r *http.Request) {
	list := s.accounts.List()
	if list == nil {
		list = []config.Connection{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"connections": list})
}

func (s *Server) handleConnectOptions(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := reqCtx(r, 20*time.Second)
	defer cancel()
	o, err := s.accounts.Options(ctx, r.URL.Query().Get("kind"), r.URL.Query().Get("url"))
	if err != nil {
		writeAccountErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, o)
}

func (s *Server) handleConnect(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind   string `json:"kind"`
		URL    string `json:"url"`
		Method string `json:"method"`
		Token  string `json:"token"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	ctx, cancel := reqCtx(r, 45*time.Second)
	defer cancel()
	c, err := s.accounts.Connect(ctx, in.Kind, in.URL, in.Method, in.Token)
	if err != nil {
		writeAccountErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) handleConnectionUpdate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		UseGit bool `json:"useGit"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	c, err := s.accounts.SetUseGit(r.PathValue("id"), in.UseGit)
	if err != nil {
		writeAccountErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) handleConnectionRemove(w http.ResponseWriter, r *http.Request) {
	if err := s.accounts.Remove(r.PathValue("id")); err != nil {
		writeAccountErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleConnectionRepos(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	ctx, cancel := reqCtx(r, 60*time.Second)
	defer cancel()
	repos, more, err := s.accounts.Repos(ctx, r.PathValue("id"), q.Get("q"), page)
	if err != nil {
		writeAccountErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"repos": repos, "more": more})
}

// ---- clone ---------------------------------------------------------------------------

// cloneJob is one clone; the browser polls it because a clone can outlive a request.
type cloneJob struct {
	ID       string `json:"id"`
	Status   string `json:"status"` // running, done or error
	Progress string `json:"progress,omitempty"`
	Error    string `json:"error,omitempty"`
	RepoID   string `json:"repoId,omitempty"`
}

type clones struct {
	mu   sync.Mutex
	seq  int
	jobs map[string]*cloneJob
}

func (c *clones) add() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.jobs == nil {
		c.jobs = map[string]*cloneJob{}
	}
	c.seq++
	id := itoa(c.seq)
	delete(c.jobs, itoa(c.seq-50)) // finished long ago
	c.jobs[id] = &cloneJob{ID: id, Status: "running"}
	return id
}

func (c *clones) update(id string, fn func(*cloneJob)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if j := c.jobs[id]; j != nil {
		fn(j)
	}
}

const cloneTimeout = 60 * time.Minute

var folderRe = regexp.MustCompile(`^[^/\\\x00-\x1f]{1,120}$`)

func (s *Server) handleClone(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Repo      string `json:"repo"`      // full name on the server
		Workspace string `json:"workspace"` // id of a folder GitDeck already lists
		Folder    string `json:"folder"`    // name of the new folder in it
	}
	if !readJSON(w, r, &in) {
		return
	}
	c, err := s.accounts.Get(r.PathValue("id"))
	if err != nil {
		writeAccountErr(w, err)
		return
	}
	addr, err := accounts.CloneURL(c.URL, in.Repo)
	if err != nil {
		writeAccountErr(w, err)
		return
	}
	root := ""
	for _, ws := range s.cfg.Snapshot() {
		if ws.ID == in.Workspace {
			root = ws.Path
		}
	}
	if root == "" {
		writeErr(w, http.StatusNotFound, "no_workspace", "that folder is not in the list any more")
		return
	}
	if !folderRe.MatchString(in.Folder) || in.Folder[0] == '.' || in.Folder[0] == '-' {
		writeErr(w, http.StatusBadRequest, "bad_folder", "use a plain folder name, without slashes and not starting with a dot or dash")
		return
	}
	dest := filepath.Join(root, in.Folder)
	if _, err := os.Lstat(dest); err == nil {
		writeErr(w, http.StatusConflict, "folder_exists", in.Folder+" already exists in that folder. Choose another name.")
		return
	}
	id := s.clones.add()
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		repoID, err := s.clone(c, addr, dest, func(p string) {
			s.clones.update(id, func(j *cloneJob) { j.Progress = p })
		})
		s.clones.update(id, func(j *cloneJob) {
			j.Status, j.RepoID = "done", repoID
			if err != nil {
				j.Status, j.Error = "error", errText(err)
			}
		})
	}()
	writeJSON(w, http.StatusAccepted, map[string]string{"id": id})
}

func (s *Server) clone(c config.Connection, addr, dest string, progress func(string)) (string, error) {
	ctx, cancel := context.WithTimeout(s.ctx, cloneTimeout)
	defer cancel()
	conf, err := s.accounts.CloneConfig(c)
	if err != nil {
		return "", err
	}
	if err := gitx.Clone(ctx, addr, dest, conf, progress); err != nil {
		return "", err
	}
	s.Rescan()
	if e := s.reg.ByPath(dest); e != nil {
		return e.ID, nil
	}
	return "", nil
}

func (s *Server) handleCloneStatus(w http.ResponseWriter, r *http.Request) {
	s.clones.mu.Lock()
	j, ok := s.clones.jobs[r.PathValue("id")]
	var out cloneJob
	if ok {
		out = *j
	}
	s.clones.mu.Unlock()
	if !ok {
		writeErr(w, http.StatusNotFound, "no_clone", "this clone is not known any more")
		return
	}
	writeJSON(w, http.StatusOK, out)
}
