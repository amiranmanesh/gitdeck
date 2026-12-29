package ai

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"gitdeck/internal/gitx"
)

// Settings are the user's choices (a copy of config.AISettings, to keep this package standalone).
type Settings struct {
	Provider, Model, Lang, Style, ClaudePath, CodexPath string
}

// Request is one AI job.
type Request struct {
	Repo     gitx.Repo
	Task     string // TaskCommitMessage or TaskReview
	Mode     string // ModeBrief or ModeFull (review only)
	Target   string // "work" or a commit hash (review only)
	Provider string // optional overrides of the saved settings
	Model    string
	Refresh  bool // skip the cache
}

// Result is what the UI shows.
type Result struct {
	Text       string   `json:"text"`
	Risk       string   `json:"risk,omitempty"`
	Provider   string   `json:"provider"`
	ProviderID string   `json:"providerId"`
	Model      string   `json:"model"`
	Ms         int64    `json:"ms"`
	FilesShown int      `json:"filesShown"`
	FilesTotal int      `json:"filesTotal"`
	Skipped    []string `json:"skipped,omitempty"`
	Truncated  bool     `json:"truncated,omitempty"`
	Cached     bool     `json:"cached,omitempty"`
	Hash       string   `json:"hash,omitempty"`
	Source     string   `json:"source,omitempty"` // what was read: commit, staged, working tree
}

// Service runs the CLIs. It is safe for concurrent use.
type Service struct {
	Settings func() Settings
	workDir  string
	sem      chan struct{}

	mu       sync.Mutex
	provs    []ProviderInfo
	provAt   time.Time
	provKey  string
	cache    map[string]*Result
	cacheOrd []string
}

// New creates a service. workDir is an empty private directory the CLIs run in, so
// settings, hooks or MCP servers of a repository can never be picked up.
func New(workDir string, settings func() Settings) (*Service, error) {
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		return nil, err
	}
	return &Service{Settings: settings, workDir: workDir, sem: make(chan struct{}, 2), cache: map[string]*Result{}}, nil
}

const provTTL = 45 * time.Second

// Providers lists the CLIs with their state; the answer is cached briefly.
func (s *Service) Providers(ctx context.Context, force bool) []ProviderInfo {
	st := s.Settings()
	key := st.ClaudePath + "|" + st.CodexPath
	s.mu.Lock()
	if !force && s.provs != nil && s.provKey == key && time.Since(s.provAt) < provTTL {
		out := append([]ProviderInfo(nil), s.provs...)
		s.mu.Unlock()
		return out
	}
	s.mu.Unlock()
	var cl, cx ProviderInfo
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); cl = detectClaude(ctx, st.ClaudePath, s.workDir) }()
	go func() { defer wg.Done(); cx = detectCodex(ctx, st.CodexPath, s.workDir) }()
	wg.Wait()
	out := []ProviderInfo{cl, cx}
	s.mu.Lock()
	s.provs, s.provAt, s.provKey = out, time.Now(), key
	s.mu.Unlock()
	return append([]ProviderInfo(nil), out...)
}

// Invalidate forgets cached provider state (after the settings changed).
func (s *Service) Invalidate() {
	s.mu.Lock()
	s.provs = nil
	s.mu.Unlock()
}

func (s *Service) pick(ctx context.Context, want string) (ProviderInfo, error) {
	provs := s.Providers(ctx, false)
	if want != "" {
		for _, p := range provs {
			if p.ID == want {
				if !p.Installed || !p.LoggedIn {
					// the cache may be stale: look once more before refusing
					for _, q := range s.Providers(ctx, true) {
						if q.ID == want && q.Installed && q.LoggedIn {
							return q, nil
						}
					}
					return p, &Error{Code: CodeUnavailable, Msg: p.Name + " is not ready on this Mac.", Hint: p.Hint}
				}
				return p, nil
			}
		}
		return ProviderInfo{}, &Error{Code: CodeBadRequest, Msg: "unknown provider " + want}
	}
	for _, p := range provs {
		if p.Installed && p.LoggedIn {
			return p, nil
		}
	}
	hint := "Install and sign in to Claude Code (`claude`, then /login) or Codex (`codex login`)."
	return ProviderInfo{}, &Error{Code: CodeUnavailable, Msg: "No AI command line tool is ready: neither Claude Code nor Codex is installed and signed in.", Hint: hint}
}

func effortFor(task, mode string) string {
	if task == TaskReview && mode == ModeFull {
		return "medium"
	}
	return "low"
}

func timeoutFor(task, mode string) time.Duration {
	if task == TaskReview && mode == ModeFull {
		return 8 * time.Minute
	}
	return 3 * time.Minute
}

// Run executes a job. Cancelling ctx kills the CLI.
func (s *Service) Run(ctx context.Context, rq Request) (*Result, error) {
	st := s.Settings()
	switch rq.Task {
	case TaskCommitMessage:
		rq.Mode = ModeBrief
	case TaskReview:
		if rq.Mode != ModeBrief && rq.Mode != ModeFull {
			return nil, &Error{Code: CodeBadRequest, Msg: "mode must be brief or full"}
		}
		if rq.Target == "" {
			rq.Target = "work"
		}
	default:
		return nil, &Error{Code: CodeBadRequest, Msg: "unknown task"}
	}
	if !ValidModel(rq.Model) {
		return nil, &Error{Code: CodeBadRequest, Msg: "invalid model name"}
	}
	provID := rq.Provider
	model := rq.Model
	if provID == "" {
		provID = st.Provider
		if model == "" && st.Provider != "" {
			model = st.Model
		}
	}
	prov, err := s.pick(ctx, provID)
	if err != nil {
		return nil, err
	}
	if rq.Provider == "" && provID == "" {
		model = "" // the saved model belongs to a provider that was not chosen explicitly
	}
	lang, style := st.Lang, st.Style
	if lang != "fa" {
		lang = "en"
	}

	// gather the material
	var mat *gitx.Material
	immutable := false
	if rq.Task == TaskReview && rq.Target != "work" {
		mat, err = rq.Repo.CommitMaterial(ctx, rq.Target)
		immutable = true
	} else if rq.Task == TaskReview {
		mat, err = rq.Repo.WorkMaterial(ctx, "all")
	} else {
		mat, err = rq.Repo.WorkMaterial(ctx, "auto")
	}
	if err != nil {
		return nil, err
	}
	if len(mat.Files) == 0 {
		return nil, &Error{Code: CodeNoChanges, Msg: "There are no changes to look at."}
	}

	key := ""
	if immutable && mat.Commit != nil {
		key = strings.Join([]string{rq.Repo.Path, mat.Commit.Hash, rq.Task, rq.Mode, prov.ID, model, lang, style}, "\x00")
		if !rq.Refresh {
			s.mu.Lock()
			if r, ok := s.cache[key]; ok {
				c := *r
				c.Cached = true
				s.mu.Unlock()
				return &c, nil
			}
			s.mu.Unlock()
		}
	}

	in := PromptInput{Task: rq.Task, Mode: rq.Mode, Lang: lang, Style: style, Material: mat}
	if st, e := rq.Repo.Status(ctx, gitx.StatusOpts{}); e == nil {
		in.Branch = st.Branch
	}
	if rq.Task == TaskCommitMessage {
		in.Recent = rq.Repo.RecentSubjects(ctx, 8)
	}
	built := BuildPrompt(in)

	select {
	case s.sem <- struct{}{}:
		defer func() { <-s.sem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	rctx, cancel := context.WithTimeout(ctx, timeoutFor(rq.Task, rq.Mode))
	defer cancel()
	t0 := time.Now()
	raw, err := runProvider(rctx, prov, s.workDir, built.Prompt, model, effortFor(rq.Task, rq.Mode))
	if err != nil {
		if errors.Is(rctx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
			return nil, &Error{Code: CodeFailed, Msg: fmt.Sprintf("%s took longer than %d minutes and was stopped.", prov.Name, int(timeoutFor(rq.Task, rq.Mode).Minutes()))}
		}
		return nil, err
	}
	res := &Result{Provider: prov.Name, ProviderID: prov.ID, Model: model, Ms: time.Since(t0).Milliseconds(),
		FilesShown: built.FilesShown, FilesTotal: built.FilesTotal, Skipped: built.Skipped, Truncated: built.Truncated}
	if res.Model == "" {
		res.Model = "default"
	}
	if rq.Task == TaskCommitMessage {
		res.Text = CleanMessage(raw)
	} else {
		res.Risk, res.Text = ParseRisk(raw)
	}
	res.Source = mat.Source
	if mat.Commit != nil {
		res.Hash = mat.Commit.Hash
	}
	if res.Text == "" {
		return nil, &Error{Code: CodeFailed, Msg: prov.Name + " returned an empty answer."}
	}
	if key != "" {
		s.mu.Lock()
		if _, ok := s.cache[key]; !ok {
			s.cacheOrd = append(s.cacheOrd, key)
			if len(s.cacheOrd) > 64 {
				delete(s.cache, s.cacheOrd[0])
				s.cacheOrd = s.cacheOrd[1:]
			}
		}
		c := *res
		s.cache[key] = &c
		s.mu.Unlock()
	}
	return res, nil
}
