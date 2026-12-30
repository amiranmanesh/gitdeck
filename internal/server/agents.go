package server

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"gitdeck/internal/ai"
	"gitdeck/internal/config"
)

func toAgent(a config.AIAgent) ai.Agent {
	out := ai.Agent{ID: a.ID, Name: a.Name, Command: a.Command, Ready: a.Ready, Hint: a.Hint, Version: a.Version}
	for _, m := range a.Models {
		out.Models = append(out.Models, ai.Model{ID: m.ID, Name: m.Name})
	}
	return out
}

func fromAgent(a ai.Agent) config.AIAgent {
	out := config.AIAgent{ID: a.ID, Name: a.Name, Command: a.Command, Ready: a.Ready, Hint: a.Hint, Version: a.Version}
	for _, m := range a.Models {
		out.Models = append(out.Models, config.AIModel{ID: m.ID, Name: m.Name})
	}
	return out
}

const maxAgents = 20

// handleAgentAdd adds a known ACP agent, or a custom command, and checks it.
func (s *Server) handleAgentAdd(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Preset  string `json:"preset"`
		Name    string `json:"name"`
		Command string `json:"command"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	var a ai.Agent
	if in.Preset != "" {
		p, ok := ai.PresetByID(in.Preset)
		if !ok {
			writeErr(w, http.StatusBadRequest, ai.CodeBadRequest, "that provider is not known")
			return
		}
		a = ai.Agent{ID: p.ID, Name: p.Name, Command: p.Command}
	} else {
		// A custom command runs any program, so it may only come from this Mac itself.
		if !s.loopback {
			writeErr(w, http.StatusForbidden, "local_only", "Custom commands can only be added when GitDeck listens on this Mac alone. Add it to config.json instead.")
			return
		}
		name := strings.TrimSpace(in.Name)
		if name == "" || utf8.RuneCountInString(name) > 40 {
			writeErr(w, http.StatusBadRequest, ai.CodeBadRequest, "enter a name of up to 40 characters")
			return
		}
		cmd, err := ai.SplitCommand(in.Command)
		if err != nil || len(in.Command) > 1000 {
			writeErr(w, http.StatusBadRequest, ai.CodeBadRequest, "enter the command that starts the agent in ACP mode, for example: goose acp")
			return
		}
		b := make([]byte, 4)
		if _, err := rand.Read(b); err != nil {
			writeErr(w, http.StatusInternalServerError, "internal", err.Error())
			return
		}
		a = ai.Agent{ID: "acp-" + hex.EncodeToString(b), Name: name, Command: cmd}
	}
	if len(s.cfg.AISettings().Agents) >= maxAgents {
		writeErr(w, http.StatusBadRequest, ai.CodeBadRequest, "remove a provider first, the list is full")
		return
	}
	s.checkAndSave(w, r, a, true)
}

func (s *Server) agent(w http.ResponseWriter, r *http.Request) (ai.Agent, bool) {
	for _, a := range s.cfg.AISettings().Agents {
		if a.ID == r.PathValue("id") && len(a.Command) > 0 && s.ai != nil {
			return toAgent(a), true
		}
	}
	writeErr(w, http.StatusNotFound, "no_agent", "that AI provider is not in the list any more")
	return ai.Agent{}, false
}

func (s *Server) checkAndSave(w http.ResponseWriter, r *http.Request, a ai.Agent, add bool) {
	if s.ai == nil {
		writeErr(w, http.StatusServiceUnavailable, ai.CodeUnavailable, "the AI helper could not start")
		return
	}
	ctx, cancel := reqCtx(r, 60*time.Second)
	defer cancel()
	s.saveAgent(w, r, s.ai.CheckAgent(ctx, a), add)
}

// saveAgent stores the result of a check. An agent that was removed meanwhile stays removed.
func (s *Server) saveAgent(w http.ResponseWriter, r *http.Request, a ai.Agent, add bool) {
	if r.Context().Err() != nil {
		return // the client went away; its check was cut short and says nothing
	}
	err := s.cfg.UpdateAI(func(st *config.AISettings) {
		i := slices.IndexFunc(st.Agents, func(x config.AIAgent) bool { return x.ID == a.ID })
		if i >= 0 {
			st.Agents[i] = fromAgent(a)
		} else if add {
			st.Agents = append(st.Agents, fromAgent(a))
		}
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "config", "could not save the settings")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": a.ID, "ready": a.Ready, "hint": a.Hint})
}

func (s *Server) handleAgentCheck(w http.ResponseWriter, r *http.Request) {
	if a, ok := s.agent(w, r); ok {
		s.checkAndSave(w, r, a, false)
	}
}

func (s *Server) handleAgentLogin(w http.ResponseWriter, r *http.Request) {
	a, ok := s.agent(w, r)
	if !ok {
		return
	}
	a, err := s.ai.LoginAgent(r.Context(), a)
	if err != nil {
		writeAIErr(w, err)
		return
	}
	s.saveAgent(w, r, a, false)
}

func (s *Server) handleAgentRemove(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	err := s.cfg.UpdateAI(func(a *config.AISettings) {
		a.Agents = slices.DeleteFunc(a.Agents, func(x config.AIAgent) bool { return x.ID == id })
		if a.Provider == id {
			a.Provider, a.Model = "", ""
		}
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "config", "could not save the settings")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
