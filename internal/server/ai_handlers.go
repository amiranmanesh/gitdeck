package server

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"time"

	"gitdeck/internal/ai"
	"gitdeck/internal/config"
	"gitdeck/internal/gitx"
)

func newAI(cfg *config.Config) *ai.Service {
	svc, err := ai.New(filepath.Join(cfg.Dir(), "ai-work"), func() ai.Settings {
		a := cfg.AISettings()
		return ai.Settings{Provider: a.Provider, Model: a.Model, Lang: a.Lang, Style: a.Style, ClaudePath: a.ClaudePath, CodexPath: a.CodexPath}
	})
	if err != nil {
		return nil
	}
	return svc
}

// aiSettingsView is what the UI may see and change (binary paths are config-file only).
type aiSettingsView struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Lang     string `json:"lang"`
	Style    string `json:"style"`
}

func (s *Server) aiView() aiSettingsView {
	a := s.cfg.AISettings()
	return aiSettingsView{Provider: a.Provider, Model: a.Model, Lang: a.Lang, Style: a.Style}
}

func (s *Server) handleAIProviders(w http.ResponseWriter, r *http.Request) {
	if s.ai == nil {
		writeErr(w, http.StatusServiceUnavailable, ai.CodeUnavailable, "the AI helper could not start")
		return
	}
	ctx, cancel := reqCtx(r, 40*time.Second)
	defer cancel()
	provs := s.ai.Providers(ctx, r.URL.Query().Get("refresh") == "1")
	writeJSON(w, http.StatusOK, map[string]any{"providers": provs, "settings": s.aiView()})
}

func (s *Server) handleAISettings(w http.ResponseWriter, r *http.Request) {
	var in aiSettingsView
	if !readJSON(w, r, &in) {
		return
	}
	if in.Provider != "" && in.Provider != "claude" && in.Provider != "codex" {
		writeErr(w, http.StatusBadRequest, ai.CodeBadRequest, "provider must be claude, codex or empty")
		return
	}
	if !ai.ValidModel(in.Model) {
		writeErr(w, http.StatusBadRequest, ai.CodeBadRequest, "invalid model name")
		return
	}
	if in.Lang != "en" && in.Lang != "fa" {
		writeErr(w, http.StatusBadRequest, ai.CodeBadRequest, "language must be en or fa")
		return
	}
	switch in.Style {
	case "auto", "conventional", "plain":
	default:
		writeErr(w, http.StatusBadRequest, ai.CodeBadRequest, "style must be auto, conventional or plain")
		return
	}
	cur := s.cfg.AISettings()
	cur.Provider, cur.Model, cur.Lang, cur.Style = in.Provider, in.Model, in.Lang, in.Style
	if err := s.cfg.SetAI(cur); err != nil {
		writeErr(w, http.StatusInternalServerError, "config", "could not save the settings")
		return
	}
	if s.ai != nil {
		s.ai.Invalidate()
	}
	writeJSON(w, http.StatusOK, s.aiView())
}

type aiBody struct {
	Task     string `json:"task"`   // commit-message | review
	Mode     string `json:"mode"`   // brief | full
	Target   string `json:"target"` // "work" or a commit hash
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Refresh  bool   `json:"refresh"`
}

func (s *Server) handleAI(w http.ResponseWriter, r *http.Request, e *RepoEntry) {
	if s.ai == nil {
		writeErr(w, http.StatusServiceUnavailable, ai.CodeUnavailable, "the AI helper could not start")
		return
	}
	var in aiBody
	if !readJSON(w, r, &in) {
		return
	}
	if in.Provider != "" && in.Provider != "claude" && in.Provider != "codex" {
		writeErr(w, http.StatusBadRequest, ai.CodeBadRequest, "provider must be claude or codex")
		return
	}
	if in.Target != "" && in.Target != "work" {
		if err := gitx.CheckRef(in.Target); err != nil {
			writeErr(w, http.StatusBadRequest, ai.CodeBadRequest, errText(err))
			return
		}
	}
	// r.Context() is cancelled when the browser aborts the request, which kills the CLI.
	res, err := s.ai.Run(r.Context(), ai.Request{
		Repo: e.Repo(), Task: in.Task, Mode: in.Mode, Target: in.Target,
		Provider: in.Provider, Model: in.Model, Refresh: in.Refresh, NoDocs: !s.cfg.SendDocs(e.ID),
	})
	if err != nil {
		writeAIErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func writeAIErr(w http.ResponseWriter, err error) {
	var ae *ai.Error
	switch {
	case errors.As(err, &ae):
		status := http.StatusBadGateway
		switch ae.Code {
		case ai.CodeBadRequest:
			status = http.StatusBadRequest
		case ai.CodeNoChanges:
			status = http.StatusUnprocessableEntity
		case ai.CodeUnavailable:
			status = http.StatusFailedDependency
		}
		writeJSON(w, status, map[string]string{"error": ae.Msg, "code": ae.Code, "hint": ae.Hint})
	case errors.Is(err, context.Canceled):
		// the client went away; nothing to answer
	default:
		writeErr(w, http.StatusInternalServerError, "git", errText(err))
	}
}
