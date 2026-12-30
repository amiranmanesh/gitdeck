// Package server is the HTTP/WebSocket face of GitDeck: it owns the repo
// registry, the file watcher and the embedded web UI.
package server

import (
	"context"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	"gitdeck/internal/accounts"
	"gitdeck/internal/ai"
	"gitdeck/internal/config"
	"gitdeck/internal/watch"
)

// Options configures a Server.
type Options struct {
	Cfg     *config.Config
	UI      fs.FS // built web UI (index.html at the root); may be nil in tests
	Version string
}

// Server wires everything together.
type Server struct {
	cfg     *config.Config
	ui      fs.FS
	version string

	token        string
	session      string
	loopback     bool
	authRequired bool
	throttle     *throttle

	ai       *ai.Service
	accounts *accounts.Service
	clones   clones
	reg      *Registry
	hub      *Hub
	watcher  *watch.Manager

	syncMu  sync.Mutex
	sem     chan struct{}
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	started time.Time
}

// New builds a server; call Start to begin scanning and watching.
func New(o Options) *Server {
	s := &Server{
		cfg: o.Cfg, ui: o.UI, version: o.Version,
		token: o.Cfg.Token, session: sessionValue(o.Cfg.Token),
		loopback: isLoopbackBind(o.Cfg.Bind),
		throttle: newThrottle(),
		reg:      NewRegistry(),
		sem:      make(chan struct{}, 4),
		started:  time.Now(),
	}
	// Auth is mandatory as soon as the server is reachable from other machines.
	s.authRequired = !s.loopback
	s.hub = newHub(s.setFull)
	s.ai = newAI(o.Cfg)
	s.accounts = accounts.New(o.Cfg)
	return s
}

func (s *Server) setFull(id string, on bool) {
	if e := s.reg.Get(id); e != nil && s.watcher != nil {
		s.watcher.SetFull(e.Path, on)
	}
}

// Start begins watching and scanning in the background.
func (s *Server) Start(ctx context.Context) error {
	s.ctx, s.cancel = context.WithCancel(ctx)
	w, err := watch.New(250*time.Millisecond, s.onRepoChanged)
	if err != nil {
		return err
	}
	s.watcher = w
	s.wg.Add(2)
	go func() { defer s.wg.Done(); s.Rescan() }()
	go func() { defer s.wg.Done(); s.background() }()
	return nil
}

// Close stops the background work.
func (s *Server) Close() {
	if s.cancel != nil {
		s.cancel()
	}
	if s.watcher != nil {
		s.watcher.Close()
	}
	s.wg.Wait()
}

// Rescan discovers repos again and refreshes every summary.
func (s *Server) Rescan() {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	added, removed := s.reg.Sync(s.ctx, s.cfg.Snapshot())
	for _, e := range removed {
		s.watcher.Forget(e.Path)
	}
	_ = added
	for _, e := range s.reg.All() {
		if d := gitDirOf(s.ctx, e); d != "" {
			s.watcher.Light(e.Path, d)
		}
	}
	s.hub.broadcast(event{T: "repos"}, "")
	s.refreshAll()
	// subscribed repos keep their deep watch after a rescan
	for _, id := range s.hub.Subscribed() {
		s.setFull(id, true)
	}
}

func (s *Server) refreshAll() {
	var wg sync.WaitGroup
	for _, e := range s.reg.All() {
		wg.Add(1)
		s.sem <- struct{}{}
		go func(e *RepoEntry) {
			defer wg.Done()
			defer func() { <-s.sem }()
			s.refreshOne(e, false)
		}(e)
	}
	wg.Wait()
}

// refreshOne recomputes a summary and tells browsers about it.
func (s *Server) refreshOne(e *RepoEntry, force bool) {
	sum, changed := ComputeSummary(s.ctx, e)
	if changed {
		s.hub.broadcast(event{T: "summary", ID: e.ID, Summary: &sum}, "")
	}
	if changed || force {
		s.hub.broadcast(event{T: "changed", ID: e.ID}, e.ID)
	}
}

func (s *Server) onRepoChanged(p string) {
	if e := s.reg.ByPath(p); e != nil && s.ctx.Err() == nil {
		s.refreshOne(e, true)
	}
}

// background refreshes sidebar badges and polls repos whose watch is incomplete.
func (s *Server) background() {
	slow := time.NewTicker(60 * time.Second)
	fast := time.NewTicker(3 * time.Second)
	defer slow.Stop()
	defer fast.Stop()
	var n int
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-slow.C:
			s.refreshAll()
		case <-fast.C:
			n++
			for _, id := range s.hub.Subscribed() {
				e := s.reg.Get(id)
				if e == nil {
					continue
				}
				degraded := s.watcher.Degraded(e.Path)
				// full watch is the primary signal; the poll is only a safety net
				if degraded || n%7 == 0 {
					s.pollOne(e)
				}
			}
		}
	}
}

// pollOne compares a status fingerprint and nudges subscribers when it moved.
func (s *Server) pollOne(e *RepoEntry) {
	before := e.Summary()
	sum, _ := ComputeSummary(s.ctx, e)
	if sum.Staged != before.Staged || sum.Unstaged != before.Unstaged || sum.Untracked != before.Untracked ||
		sum.Branch != before.Branch || sum.Ahead != before.Ahead || sum.Behind != before.Behind {
		s.hub.broadcast(event{T: "summary", ID: e.ID, Summary: &sum}, "")
		s.hub.broadcast(event{T: "changed", ID: e.ID}, e.ID)
	}
}

// Handler returns the full HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	s.routes(mux)
	mux.HandleFunc("/", s.serveUI)
	return s.guard(gzipMW(mux))
}

func (s *Server) serveUI(w http.ResponseWriter, r *http.Request) {
	if s.ui == nil || strings.HasPrefix(r.URL.Path, "/api/") {
		http.NotFound(w, r)
		return
	}
	p := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if p == "" {
		p = "index.html"
	}
	b, err := fs.ReadFile(s.ui, p)
	if err != nil {
		// single page app: unknown paths fall back to the shell, files with an extension are real 404s
		if path.Ext(p) != "" {
			http.NotFound(w, r)
			return
		}
		p = "index.html"
		b, err = fs.ReadFile(s.ui, p)
		if err != nil {
			http.Error(w, "web UI is not built: run `make web`", http.StatusServiceUnavailable)
			return
		}
	}
	if ct := mime.TypeByExtension(path.Ext(p)); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	if strings.HasPrefix(p, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	_, _ = w.Write(b)
}

func logf(format string, a ...any) { log.Printf("gitdeckd: "+format, a...) }
