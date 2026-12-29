package ai

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"gitdeck/internal/findbin"
)

// Agent is a command line tool that speaks the Agent Client Protocol
// (https://agentclientprotocol.com): JSON-RPC, one message per line, over stdio.
type Agent struct {
	ID, Name string
	Command  []string
	Ready    bool // result of the last check
	Hint     string
	Version  string
	Models   []Model
}

// Preset is an ACP agent GitDeck knows how to start.
type Preset struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	About   string   `json:"about"`
	Command []string `json:"command"`
	Install string   `json:"install"` // page with the install steps
	Login   string   `json:"login"`   // terminal command that signs in

	authMethod string // ACP sign-in that opens the browser, "" when the tool has none
	mode       string // session mode that asks before, or never does, an edit
}

// Presets is the list behind "Add a provider".
var Presets = []Preset{
	{ID: "antigravity", Name: "Antigravity", About: "Gemini models with your Google account", Command: []string{"agy", "acp"},
		Install: "https://antigravity.google/docs/cli/install", Login: "agy login", authMethod: "oauth-personal", mode: "default"},
	{ID: "gemini", Name: "Gemini CLI", About: "For a Gemini API key or a company Google account", Command: []string{"gemini", "--acp"},
		Install: "https://github.com/google-gemini/gemini-cli#-installation", Login: "gemini", authMethod: "oauth-personal", mode: "default"},
	{ID: "copilot", Name: "GitHub Copilot", About: "Uses your Copilot plan", Command: []string{"copilot", "--acp"},
		Install: "https://docs.github.com/en/copilot/how-tos/copilot-cli/set-up-copilot-cli/install-copilot-cli", Login: "copilot login"},
	{ID: "opencode", Name: "OpenCode", About: "Any provider you set up in OpenCode", Command: []string{"opencode", "acp"},
		Install: "https://opencode.ai/docs/", Login: "opencode auth login", mode: "plan"},
}

// PresetByID returns a known agent.
func PresetByID(id string) (Preset, bool) {
	for _, p := range Presets {
		if p.ID == id {
			return p, true
		}
	}
	return Preset{}, false
}

// Installed reports whether the preset's tool is on this Mac.
func (p Preset) Installed() bool { return findbin.Find(p.Command[0], "") != "" }

// SplitCommand cuts a command line into words; quotes keep spaces together. No shell is involved.
func SplitCommand(s string) ([]string, error) {
	var out []string
	var cur strings.Builder
	var quote rune
	word := false
	for _, r := range s {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			cur.WriteRune(r)
		case r == '\'' || r == '"':
			quote, word = r, true
		case r == ' ' || r == '\t':
			if word {
				out = append(out, cur.String())
				cur.Reset()
				word = false
			}
		default:
			cur.WriteRune(r)
			word = true
		}
	}
	if quote != 0 {
		return nil, errors.New("a quote is not closed")
	}
	if word {
		out = append(out, cur.String())
	}
	if len(out) == 0 || out[0] == "" {
		return nil, errors.New("the command is empty")
	}
	return out, nil
}

func detectAgent(a Agent) ProviderInfo {
	p := ProviderInfo{ID: a.ID, Name: a.Name, ACP: true, Command: strings.Join(a.Command, " "), Version: a.Version, Hint: a.Hint,
		LoggedIn: a.Ready, Models: append([]Model{{"", "Default"}}, a.Models...), args: a.Command[1:]}
	if ps, ok := PresetByID(a.ID); ok {
		p.CanLogin = ps.authMethod != ""
	}
	p.path = findbin.Find(a.Command[0], "")
	p.Installed = p.path != ""
	if !p.Installed {
		p.LoggedIn, p.Hint = false, a.Command[0]+" was not found on this Mac."
	}
	return p
}

// ---- protocol ----------------------------------------------------------------------

type rpcError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

const authRequired = -32000

type rpcMsg struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *rpcError       `json:"error"`
}

type acpConn struct {
	name   string
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stderr *capBuf
	in     chan rpcMsg // closed when the agent closes its output
	next   int
	closed bool

	text    strings.Builder // answer after the last tool call
	earlier string          // answer before it
	asked   map[string]bool // tool calls that asked for permission
	misused string          // tool the agent used without asking
}

// startACP launches the agent in the private work folder. browser keeps the tool allowed
// to open a browser, which most refuse when CI is set.
func startACP(ctx context.Context, p ProviderInfo, dir string, browser bool) (*acpConn, error) {
	cmd := exec.CommandContext(ctx, p.path, p.args...)
	cmd.Dir = dir
	for _, kv := range cleanEnv(p.path) {
		if !browser || kv != "CI=1" {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 3 * time.Second
	c := &acpConn{name: p.Name, cmd: cmd, stderr: &capBuf{max: 16 << 10}, in: make(chan rpcMsg, 64), asked: map[string]bool{}}
	cmd.Stderr = c.stderr
	var err error
	if c.stdin, err = cmd.StdinPipe(); err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, &Error{Code: CodeUnavailable, Msg: p.Name + " could not start: " + err.Error()}
	}
	go func() {
		defer close(c.in)
		sc := bufio.NewScanner(out)
		sc.Buffer(make([]byte, 64<<10), 16<<20)
		for sc.Scan() {
			var m rpcMsg
			if json.Unmarshal(sc.Bytes(), &m) != nil {
				continue // some tools print a banner first
			}
			select {
			case c.in <- m:
			case <-ctx.Done():
				return
			}
		}
	}()
	return c, nil
}

// close ends the agent: closing stdin is the polite way, the process group is killed after a moment.
func (c *acpConn) close() {
	if c.closed {
		return
	}
	c.closed = true
	_ = c.stdin.Close()
	t := time.AfterFunc(700*time.Millisecond, func() { _ = syscall.Kill(-c.cmd.Process.Pid, syscall.SIGKILL) })
	for range c.in { // the pipe must be drained before Wait
	}
	_ = c.cmd.Wait()
	t.Stop()
	_ = syscall.Kill(-c.cmd.Process.Pid, syscall.SIGKILL) // helpers the agent left behind
}

func (c *acpConn) send(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = c.stdin.Write(append(b, '\n'))
	return err
}

// call sends a request and serves the agent until the answer arrives.
func (c *acpConn) call(ctx context.Context, method string, params, result any) error {
	c.next++
	id := fmt.Sprint(c.next)
	// A failed write means the agent is gone; the closed channel below reports why.
	_ = c.send(map[string]any{"jsonrpc": "2.0", "id": c.next, "method": method, "params": params})
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case m, ok := <-c.in:
			switch {
			case !ok:
				if ctx.Err() != nil {
					return ctx.Err()
				}
				c.close() // the reason on stderr is complete once the process is gone
				msg := errText(c.stderr.String(), 400)
				if msg == "" {
					msg = "it stopped without an answer"
				}
				return &Error{Code: CodeFailed, Msg: c.name + " failed: " + msg, Hint: "Check that the tool is up to date and supports ACP."}
			case m.Method != "":
				c.serve(m)
				if c.misused != "" {
					return &Error{Code: CodeFailed, Msg: c.name + " started to use a tool (" + c.misused + ") without asking, so GitDeck stopped it.", Hint: "Turn off automatic approval in the settings of " + c.name + ", or pick another provider."}
				}
			case string(m.ID) == id:
				if m.Error != nil {
					return c.rpcFailure(m.Error)
				}
				if result == nil {
					return nil
				}
				return json.Unmarshal(m.Result, result)
			}
		}
	}
}

func (c *acpConn) rpcFailure(e *rpcError) error {
	if e.Code == authRequired {
		return &Error{Code: CodeUnavailable, Msg: c.name + " is not signed in."}
	}
	msg := e.Message
	var d struct {
		Details string `json:"details"`
		Message string `json:"message"`
	}
	if json.Unmarshal(e.Data, &d) == nil {
		if extra := d.Details + d.Message; extra != "" && !strings.Contains(msg, extra) {
			msg += ": " + extra
		}
	}
	return &Error{Code: CodeFailed, Msg: c.name + " failed: " + tail(msg, 600)}
}

// serve handles what the agent sends on its own: text, tool calls and questions.
// GitDeck only wants an answer in text, so every permission is refused.
func (c *acpConn) serve(m rpcMsg) {
	if len(m.ID) > 0 && string(m.ID) != "null" {
		if m.Method != "session/request_permission" {
			_ = c.send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32601, "message": "not supported by GitDeck"}})
			return
		}
		var p struct {
			ToolCall struct {
				ID string `json:"toolCallId"`
			} `json:"toolCall"`
			Options []struct {
				ID   string `json:"optionId"`
				Kind string `json:"kind"`
			} `json:"options"`
		}
		_ = json.Unmarshal(m.Params, &p)
		c.asked[p.ToolCall.ID] = true
		outcome := map[string]string{"outcome": "cancelled"}
		for _, o := range p.Options {
			if o.Kind == "reject_once" {
				outcome = map[string]string{"outcome": "selected", "optionId": o.ID}
			}
		}
		_ = c.send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{"outcome": outcome}})
		return
	}
	if m.Method != "session/update" {
		return
	}
	var p struct {
		Update struct {
			Kind    string          `json:"sessionUpdate"`
			Content json.RawMessage `json:"content"`
			ID      string          `json:"toolCallId"`
			Title   string          `json:"title"`
			Tool    string          `json:"kind"`
			Status  string          `json:"status"`
		} `json:"update"`
	}
	if json.Unmarshal(m.Params, &p) != nil {
		return
	}
	u := p.Update
	switch u.Kind {
	case "agent_message_chunk":
		var t struct {
			Text string `json:"text"`
		}
		_ = json.Unmarshal(u.Content, &t)
		if c.text.Len() < 1<<20 {
			c.text.WriteString(t.Text)
		}
	case "tool_call", "tool_call_update":
		if c.text.Len() > 0 { // what came before a tool call is commentary, not the answer
			c.earlier = c.text.String()
			c.text.Reset()
		}
		switch u.Tool {
		case "read", "search", "edit", "delete", "move", "execute", "fetch":
			if (u.Status == "in_progress" || u.Status == "completed") && !c.asked[u.ID] {
				c.misused = u.Tool
			}
		}
	}
}

func (c *acpConn) answer() string {
	if s := c.text.String(); strings.TrimSpace(s) != "" {
		return s
	}
	return c.earlier
}

type acpInit struct {
	Agent struct {
		Version string `json:"version"`
	} `json:"agentInfo"`
}

func (c *acpConn) initialize(ctx context.Context) (acpInit, error) {
	var r acpInit
	err := c.call(ctx, "initialize", map[string]any{
		"protocolVersion":    1,
		"clientCapabilities": map[string]any{"fs": map[string]bool{"readTextFile": false, "writeTextFile": false}, "terminal": false},
		"clientInfo":         map[string]string{"name": "gitdeck", "title": "GitDeck", "version": "1"},
	}, &r)
	return r, err
}

type acpChoice struct {
	Value   string      `json:"value"`
	Name    string      `json:"name"`
	Options []acpChoice `json:"options"` // set when the entry is a group
}

type acpOption struct {
	ID       string      `json:"id"`
	Category string      `json:"category"`
	Current  any         `json:"currentValue"`
	Options  []acpChoice `json:"options"`
}

type acpSession struct {
	ID      string      `json:"sessionId"`
	Options []acpOption `json:"configOptions"`
	Models  struct {    // older way to offer models
		Available []struct {
			ID   string `json:"modelId"`
			Name string `json:"name"`
		} `json:"availableModels"`
	} `json:"models"`
	Modes struct {
		Current   string `json:"currentModeId"`
		Available []struct {
			ID string `json:"id"`
		} `json:"availableModes"`
	} `json:"modes"`
}

func (c *acpConn) newSession(ctx context.Context, dir string) (acpSession, error) {
	var s acpSession
	err := c.call(ctx, "session/new", map[string]any{"cwd": dir, "mcpServers": []any{}}, &s)
	return s, err
}

func (s acpSession) option(category string) *acpOption {
	for i := range s.Options {
		if s.Options[i].Category == category {
			return &s.Options[i]
		}
	}
	return nil
}

func (o *acpOption) has(v string) bool {
	return o != nil && hasChoice(o.Options, v)
}

func hasChoice(cs []acpChoice, v string) bool {
	for _, c := range cs {
		if c.Value == v || hasChoice(c.Options, v) {
			return true
		}
	}
	return false
}

const maxModels = 300

func (s acpSession) models() []Model {
	var out []Model
	add := func(id, name string) {
		if id == "" || !ValidModel(id) || len(out) >= maxModels {
			return
		}
		if name == "" {
			name = id
		}
		out = append(out, Model{id, name})
	}
	if o := s.option("model"); o != nil {
		var walk func([]acpChoice)
		walk = func(cs []acpChoice) {
			for _, c := range cs {
				add(c.Value, c.Name)
				walk(c.Options)
			}
		}
		walk(o.Options)
		return out
	}
	for _, m := range s.Models.Available {
		add(m.ID, m.Name)
	}
	return out
}

// configure picks the model, a low thinking level and a mode that does not edit files.
func (c *acpConn) configure(ctx context.Context, s acpSession, mode, model, effort string) error {
	set := func(o *acpOption, v string) error {
		return c.call(ctx, "session/set_config_option", map[string]any{"sessionId": s.ID, "configId": o.ID, "value": v}, nil)
	}
	if model != "" {
		if o := s.option("model"); o != nil {
			if err := set(o, model); err != nil {
				return err
			}
		} else if err := c.call(ctx, "session/set_model", map[string]any{"sessionId": s.ID, "modelId": model}, nil); err != nil {
			return err
		}
	}
	if o := s.option("thought_level"); o.has(effort) && o.Current != effort {
		// not every model has levels; the answer is only slower without this
		if err := set(o, effort); err != nil && ctx.Err() != nil {
			return ctx.Err()
		}
	}
	if mode != "" && s.Modes.Current != mode {
		for _, m := range s.Modes.Available {
			if m.ID == mode {
				return c.call(ctx, "session/set_mode", map[string]any{"sessionId": s.ID, "modeId": mode}, nil)
			}
		}
		if o := s.option("mode"); o.has(mode) && o.Current != mode {
			return set(o, mode)
		}
	}
	return nil
}

const acpPreamble = "Answer with text only. Do not use tools, do not run commands and do not read or change files: everything you need is below.\n\n"

// runACP asks an agent one question in a fresh session.
func runACP(ctx context.Context, p ProviderInfo, dir, prompt, model, effort string) (string, error) {
	c, err := startACP(ctx, p, dir, false)
	if err != nil {
		return "", err
	}
	defer c.close()
	preset, _ := PresetByID(p.ID)
	fail := func(err error) (string, error) {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		var e *Error
		if errors.As(err, &e) && e.Code == CodeUnavailable && e.Hint == "" {
			e.Hint = loginHint(p.ID, p.Name)
		}
		return "", err
	}
	if _, err := c.initialize(ctx); err != nil {
		return fail(err)
	}
	s, err := c.newSession(ctx, dir)
	if err != nil {
		return fail(err)
	}
	if err := c.configure(ctx, s, preset.mode, model, effort); err != nil {
		return fail(err)
	}
	var r struct {
		StopReason string `json:"stopReason"`
	}
	err = c.call(ctx, "session/prompt", map[string]any{"sessionId": s.ID, "prompt": []any{map[string]string{"type": "text", "text": acpPreamble + prompt}}}, &r)
	if err != nil {
		return fail(err)
	}
	if strings.TrimSpace(c.answer()) == "" {
		return "", &Error{Code: CodeFailed, Msg: fmt.Sprintf("%s gave no answer (%s).", p.Name, r.StopReason), Hint: "Try another model."}
	}
	return c.answer(), nil
}

func loginHint(id, name string) string {
	if ps, ok := PresetByID(id); ok {
		return "Sign in under AI settings, or run `" + ps.Login + "` in a terminal."
	}
	return "Sign in with the tool's own command in a terminal, then check it again under AI settings."
}

// CheckAgent starts the agent once, to learn whether it is signed in and which models it has.
func (s *Service) CheckAgent(ctx context.Context, a Agent) Agent {
	a.Ready, a.Hint = false, ""
	p := detectAgent(a)
	if !p.Installed {
		a.Hint = p.Hint
		return a
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	err := func() error {
		c, err := startACP(ctx, p, s.workDir, false)
		if err != nil {
			return err
		}
		defer c.close()
		info, err := c.initialize(ctx)
		if err != nil {
			return err
		}
		a.Version = tail(info.Agent.Version, 40)
		sess, err := c.newSession(ctx, s.workDir)
		if err != nil {
			return err
		}
		a.Models = sess.models()
		return nil
	}()
	var e *Error
	switch {
	case err == nil:
		a.Ready = true
	case errors.Is(err, context.DeadlineExceeded):
		a.Hint = a.Name + " did not answer within 45 seconds. Is this an ACP command?"
	case errors.As(err, &e) && e.Code == CodeUnavailable && e.Hint == "":
		a.Hint = "Not signed in. " + loginHint(a.ID, a.Name)
		if ps, ok := PresetByID(a.ID); ok { // shown in AI settings itself
			a.Hint = "Not signed in. Run `" + ps.Login + "` in a terminal, then check again."
			if ps.authMethod != "" {
				a.Hint = "Not signed in. Press Sign in, or run `" + ps.Login + "` in a terminal."
			}
		}
	case errors.As(err, &e):
		a.Hint = strings.TrimSpace(e.Msg + " " + e.Hint)
	default:
		a.Hint = err.Error()
	}
	return a
}

// LoginAgent runs the agent's own browser sign-in and checks it afterwards.
func (s *Service) LoginAgent(ctx context.Context, a Agent) (Agent, error) {
	ps, ok := PresetByID(a.ID)
	if !ok || ps.authMethod == "" {
		return a, &Error{Code: CodeBadRequest, Msg: a.Name + " has no sign-in GitDeck can start.", Hint: loginHint(a.ID, a.Name)}
	}
	p := detectAgent(a)
	if !p.Installed {
		return a, &Error{Code: CodeUnavailable, Msg: p.Hint}
	}
	lctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	c, err := startACP(lctx, p, s.workDir, true)
	if err != nil {
		return a, err
	}
	_, err = c.initialize(lctx)
	if err == nil {
		err = c.call(lctx, "authenticate", map[string]any{"methodId": ps.authMethod}, nil)
	}
	c.close()
	if errors.Is(err, context.DeadlineExceeded) {
		err = &Error{Code: CodeUnavailable, Msg: "The sign-in was not finished within 5 minutes.", Hint: loginHint(a.ID, a.Name)}
	}
	if err != nil {
		return a, err
	}
	return s.CheckAgent(ctx, a), nil
}
