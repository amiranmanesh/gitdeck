package server

import (
	"context"
	"errors"
	"net/http"
	"time"

	"gitdeck/internal/ai"
)

// Handlers of the review context file (.gitdeck/review.md) of a repository. Saving only
// writes the working tree: GitDeck never stages or commits it.

type contextView struct {
	Path     string       `json:"path"`
	Exists   bool         `json:"exists"`
	Content  string       `json:"content"`
	Hash     string       `json:"hash"`
	Template string       `json:"template"`
	SendDocs bool         `json:"sendDocs"`
	Ignored  bool         `json:"ignored"` // git would not show the file in Changes
	Warnings []ai.Warning `json:"warnings"`
	MaxBytes int          `json:"maxBytes"`
}

func (s *Server) contextWarnings(ctx context.Context, e *RepoEntry, content string) []ai.Warning {
	// without the file list the paths are not checked, the rest still is
	index, _ := ai.IndexFiles(ctx, e.Repo())
	return ai.Validate(content, index)
}

func (s *Server) writeContext(w http.ResponseWriter, r *http.Request, e *RepoEntry) {
	ctx, cancel := reqCtx(r, 30*time.Second)
	defer cancel()
	content, exists, err := ai.ReadContext(e.Repo().Path)
	if err != nil {
		writeErr(w, http.StatusConflict, "context_file", err.Error())
		return
	}
	v := contextView{Path: ai.ContextFile, Exists: exists, Content: content, Hash: ai.ContextHash(content, exists),
		Template: ai.Template(time.Now()), SendDocs: s.cfg.SendDocs(e.ID), Ignored: e.Repo().Ignored(ctx, ai.ContextFile),
		Warnings: []ai.Warning{}, MaxBytes: ai.ContextMaxBytes}
	if exists {
		v.Warnings = s.contextWarnings(ctx, e, content)
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) handleContext(w http.ResponseWriter, r *http.Request, e *RepoEntry) {
	s.writeContext(w, r, e)
}

func (s *Server) handleContextSave(w http.ResponseWriter, r *http.Request, e *RepoEntry) {
	var in struct {
		Content  string `json:"content"`
		BaseHash string `json:"baseHash"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if err := ai.SaveContext(e.Repo().Path, in.Content, in.BaseHash); err != nil {
		if errors.Is(err, ai.ErrContextChanged) {
			writeErr(w, http.StatusConflict, "changed", "The file changed on disk since you opened it. Compare it with your text, then save again.")
			return
		}
		writeErr(w, http.StatusConflict, "context_file", "Could not save: "+err.Error())
		return
	}
	s.writeContext(w, r, e)
}

func (s *Server) handleContextValidate(w http.ResponseWriter, r *http.Request, e *RepoEntry) {
	var in struct {
		Content string `json:"content"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	ctx, cancel := reqCtx(r, 30*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, map[string]any{"warnings": s.contextWarnings(ctx, e, in.Content)})
}

func (s *Server) handleContextDocs(w http.ResponseWriter, r *http.Request, e *RepoEntry) {
	var in struct {
		Send *bool `json:"send"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Send == nil {
		writeErr(w, http.StatusBadRequest, ai.CodeBadRequest, "send must be true or false")
		return
	}
	if err := s.cfg.SetSendDocs(e.ID, *in.Send); err != nil {
		writeErr(w, http.StatusInternalServerError, "config", "could not save the settings")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"sendDocs": *in.Send})
}

// handleContextGenerate drafts the file and returns it; nothing is written. Cancel is
// the browser aborting the request, which kills the CLI.
func (s *Server) handleContextGenerate(w http.ResponseWriter, r *http.Request, e *RepoEntry) {
	if s.ai == nil {
		writeErr(w, http.StatusServiceUnavailable, ai.CodeUnavailable, "the AI helper could not start")
		return
	}
	var in struct {
		Provider string `json:"provider"`
		Model    string `json:"model"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Provider != "" && in.Provider != "claude" && in.Provider != "codex" {
		writeErr(w, http.StatusBadRequest, ai.CodeBadRequest, "provider must be claude or codex")
		return
	}
	draft, err := s.ai.Generate(r.Context(), ai.GenerateRequest{
		Repo: e.Repo(), Provider: in.Provider, Model: in.Model, NoDocs: !s.cfg.SendDocs(e.ID),
	})
	if err != nil {
		writeAIErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, draft)
}
