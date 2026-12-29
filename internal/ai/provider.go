package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

// Error codes the HTTP layer turns into status codes.
const (
	CodeUnavailable = "ai_unavailable" // CLI missing or signed out
	CodeFailed      = "ai_failed"
	CodeNoChanges   = "no_changes"
	CodeBadRequest  = "bad_request"
	CodeBusy        = "ai_busy"
)

// Error is a user-facing failure.
type Error struct {
	Code string
	Msg  string
	Hint string
}

func (e *Error) Error() string { return e.Msg }

// Model is one selectable model of a provider.
type Model struct {
	ID   string `json:"id"` // "" is the CLI's own default
	Name string `json:"name"`
}

// ProviderInfo describes one CLI for the UI. It never contains account details.
type ProviderInfo struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Installed bool    `json:"installed"`
	LoggedIn  bool    `json:"loggedIn"`
	Version   string  `json:"version,omitempty"`
	Hint      string  `json:"hint,omitempty"`
	Models    []Model `json:"models"`
	path      string
	levels    map[string][]string // codex: model -> supported reasoning levels
}

var modelRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,63}$`)

// ValidModel accepts "" (default) or a conservative model name that cannot be mistaken for a flag.
func ValidModel(m string) bool { return m == "" || modelRe.MatchString(m) }

var extraDirs = []string{"/opt/homebrew/bin", "/usr/local/bin", ".local/bin", ".claude/local", ".npm-global/bin", ".bun/bin", ".volta/bin"}

// findBinary locates a CLI: explicit override first, then PATH, then the usual install dirs
// (a LaunchAgent starts with a short PATH).
func findBinary(name, override string) string {
	if override != "" {
		if fi, err := os.Stat(override); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
			return override
		}
		return ""
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	home, _ := os.UserHomeDir()
	for _, d := range extraDirs {
		if !filepath.IsAbs(d) {
			d = filepath.Join(home, d)
		}
		p := filepath.Join(d, name)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
			return p
		}
	}
	return ""
}

// cleanEnv drops API-key variables so the CLIs fall back to their own subscription login,
// and makes sure node based CLIs can find node next to them.
func cleanEnv(bin string) []string {
	drop := map[string]bool{"ANTHROPIC_API_KEY": true, "ANTHROPIC_AUTH_TOKEN": true, "OPENAI_API_KEY": true, "CODEX_API_KEY": true, "OPENAI_BASE_URL": true, "ANTHROPIC_BASE_URL": true}
	var env []string
	path := ""
	for _, kv := range os.Environ() {
		k, v, _ := strings.Cut(kv, "=")
		if drop[k] {
			continue
		}
		if k == "PATH" {
			path = v
			continue
		}
		env = append(env, kv)
	}
	dirs := []string{filepath.Dir(bin), "/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/bin"}
	if path != "" {
		dirs = append(dirs, path)
	}
	env = append(env, "PATH="+strings.Join(dirs, ":"), "NO_COLOR=1", "CI=1",
		// Claude Code otherwise attaches any file an "@path" in the prompt points at, even with no tools.
		"CLAUDE_CODE_DISABLE_FILE_MENTIONS=1")
	// Claude Code finds its keychain login through USER; a bare environment may not have it.
	if os.Getenv("USER") == "" {
		if u, err := user.Current(); err == nil && u.Username != "" {
			env = append(env, "USER="+u.Username)
			if os.Getenv("LOGNAME") == "" {
				env = append(env, "LOGNAME="+u.Username)
			}
		}
	}
	return env
}

type capBuf struct {
	b   bytes.Buffer
	max int
	cut bool
}

func (c *capBuf) Write(p []byte) (int, error) {
	if room := c.max - c.b.Len(); room > 0 {
		if len(p) > room {
			c.b.Write(p[:room])
			c.cut = true
		} else {
			c.b.Write(p)
		}
	} else {
		c.cut = true
	}
	return len(p), nil
}

// execCLI runs a CLI in its own process group; cancelling ctx kills the whole group.
func execCLI(ctx context.Context, bin, dir, stdin string, args ...string) (stdout, stderr string, err error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Env = cleanEnv(bin)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 3 * time.Second
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var so, se capBuf
	so.max, se.max = 4<<20, 16<<10
	cmd.Stdout, cmd.Stderr = &so, &se
	err = cmd.Run()
	return so.b.String(), se.b.String(), err
}

// errText picks the useful part of a CLI's stderr: its "ERROR:" lines (de-duplicated) when it has
// any, otherwise the last n bytes. Codex prints a long start-up log before the real reason.
func errText(s string, n int) string {
	var keep []string
	seen := map[string]bool{}
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "ERROR:") && !seen[l] {
			seen[l] = true
			keep = append(keep, strings.TrimSpace(strings.TrimPrefix(l, "ERROR:")))
		}
	}
	if len(keep) > 0 {
		return tail(strings.Join(keep, " "), n)
	}
	return tail(s, n)
}

func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		s = "..." + s[len(s)-n:]
	}
	return s
}

// ---- detection -------------------------------------------------------------

func detectClaude(ctx context.Context, override, dir string) ProviderInfo {
	p := ProviderInfo{ID: "claude", Name: "Claude Code", Models: []Model{
		{"", "Default"}, {"fable", "Fable"}, {"opus", "Opus"}, {"sonnet", "Sonnet"}, {"haiku", "Haiku (fastest)"},
	}}
	p.path = findBinary("claude", override)
	if p.path == "" {
		p.Hint = "Install Claude Code, then run `claude` once and sign in with /login."
		return p
	}
	p.Installed = true
	c, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if out, _, err := execCLI(c, p.path, dir, "", "--version"); err == nil {
		p.Version = strings.TrimSpace(strings.SplitN(out, " ", 2)[0])
	}
	out, _, _ := execCLI(c, p.path, dir, "", "auth", "status")
	var st struct {
		LoggedIn bool `json:"loggedIn"` // the email in this output is deliberately not decoded
	}
	if json.Unmarshal([]byte(out), &st) == nil {
		p.LoggedIn = st.LoggedIn
	}
	if !p.LoggedIn {
		p.Hint = "Not signed in. Run `claude` in a terminal and use /login."
	}
	return p
}

func detectCodex(ctx context.Context, override, dir string) ProviderInfo {
	p := ProviderInfo{ID: "codex", Name: "Codex (GPT)", Models: []Model{{"", "Default"}}}
	p.path = findBinary("codex", override)
	if p.path == "" {
		p.Hint = "Install the Codex CLI, then run `codex login`."
		return p
	}
	p.Installed = true
	c, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if out, _, err := execCLI(c, p.path, dir, "", "--version"); err == nil {
		fs := strings.Fields(out)
		if len(fs) > 0 {
			p.Version = fs[len(fs)-1]
		}
	}
	out, errOut, err := execCLI(c, p.path, dir, "", "login", "status")
	p.LoggedIn = err == nil && strings.Contains(strings.ToLower(out+errOut), "logged in")
	if !p.LoggedIn {
		p.Hint = "Not signed in. Run `codex login` in a terminal."
	}
	models, levels := codexModels()
	p.Models = append(p.Models, models...)
	p.levels = levels
	return p
}

// codexHome is where the Codex CLI keeps its settings and login.
func codexHome() string {
	if home := os.Getenv("CODEX_HOME"); home != "" {
		return home
	}
	u, _ := os.UserHomeDir()
	return filepath.Join(u, ".codex")
}

// codexModels reads the model list the Codex CLI itself caches.
func codexModels() ([]Model, map[string][]string) {
	b, err := os.ReadFile(filepath.Join(codexHome(), "models_cache.json"))
	if err != nil {
		return nil, nil
	}
	var doc struct {
		Models []struct {
			Slug        string `json:"slug"`
			DisplayName string `json:"display_name"`
			Visibility  string `json:"visibility"`
			Levels      []struct {
				Effort string `json:"effort"`
			} `json:"supported_reasoning_levels"`
		} `json:"models"`
	}
	if json.Unmarshal(b, &doc) != nil {
		return nil, nil
	}
	var ms []Model
	levels := map[string][]string{}
	for _, m := range doc.Models {
		if m.Visibility != "list" || !ValidModel(m.Slug) {
			continue
		}
		name := m.DisplayName
		if name == "" {
			name = m.Slug
		}
		ms = append(ms, Model{m.Slug, name})
		for _, l := range m.Levels {
			levels[m.Slug] = append(levels[m.Slug], l.Effort)
		}
	}
	return ms, levels
}

// ---- running ---------------------------------------------------------------

func hasLevel(ls []string, want string) bool {
	for _, l := range ls {
		if l == want {
			return true
		}
	}
	return false
}

// The CLIs see text from a repository, which anybody who can get a commit into it controls.
// Every run is therefore locked down so that nothing outside the prompt can be read.

// claudeSettings is a second lock next to --tools "" and CLAUDE_CODE_DISABLE_FILE_MENTIONS.
const claudeSettings = `{"permissions":{"blockReadsOutsideWorkingDirectories":true}}`

func claudeArgs(model, effort string) []string {
	args := []string{"-p", "--output-format", "json", "--no-session-persistence", "--tools", "",
		"--disable-slash-commands", "--strict-mcp-config", "--setting-sources", "user",
		"--settings", claudeSettings, "--effort", effort}
	if model != "" {
		args = append(args, "--model", model)
	}
	return args
}

// codexFilesystem is all a Codex sandbox may read: the platform basics and the (empty) work
// directory. The temp directories are denied because the basics would include them.
const codexFilesystem = `permissions.gitdeck.filesystem={":minimal"="read",":workspace_roots"="read",":tmpdir"="deny","/tmp"="deny","/private/tmp"="deny"}`

// codexDisabled are the Codex features that could read, run or reach something.
var codexDisabled = []string{"hooks", "shell_tool", "unified_exec", "apps", "plugins", "multi_agent", "view_image",
	"computer_use", "browser_use", "image_generation", "goals", "tool_suggest"}

// codexArgs deliberately ignores the user's config.toml and rules: they can add MCP servers,
// hooks and "always allow" command rules. A Codex that does not know one of these flags
// fails instead of running unprotected.
func codexArgs(workDir, outPath, model, effort string) []string {
	args := []string{"exec", "--ephemeral", "--skip-git-repo-check", "-C", workDir, "-o", outPath,
		"--strict-config", "--ignore-user-config", "--ignore-rules",
		"-c", `default_permissions="gitdeck"`, "-c", codexFilesystem, "-c", "project_doc_max_bytes=0",
		"--no-subagents", "--web-search", "disabled"}
	for _, f := range codexDisabled {
		args = append(args, "--disable", f)
	}
	if model != "" {
		args = append(args, "-m", model)
	}
	if effort != "" {
		args = append(args, "--effort", effort)
	}
	return append(args, "-")
}

// codexConfigModel is the model the user picked in Codex itself. It is read here because the
// run ignores config.toml.
func codexConfigModel() string {
	b, err := os.ReadFile(filepath.Join(codexHome(), "config.toml"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			break // only top-level keys
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(k) != "model" {
			continue
		}
		v = strings.TrimSpace(v)
		if len(v) < 2 || (v[0] != '"' && v[0] != '\'') {
			return ""
		}
		end := strings.IndexByte(v[1:], v[0])
		if end < 0 || !ValidModel(v[1:1+end]) {
			return ""
		}
		return v[1 : 1+end]
	}
	return ""
}

// A zero width space after every "@" stops "@path" from being read as a file mention.
const mentionGuard = "@\u200b"

func guardMentions(s string) string { return strings.ReplaceAll(s, "@", mentionGuard) }

func unguardMentions(s string) string { return strings.ReplaceAll(s, mentionGuard, "@") }

// runProvider sends the prompt through the CLI and returns the model's answer.
func runProvider(ctx context.Context, p ProviderInfo, workDir, prompt, model, effort string) (string, error) {
	out, err := runCLI(ctx, p, workDir, guardMentions(prompt), model, effort)
	return unguardMentions(out), err
}

func runCLI(ctx context.Context, p ProviderInfo, workDir, prompt, model, effort string) (string, error) {
	switch p.ID {
	case "claude":
		out, se, err := execCLI(ctx, p.path, workDir, prompt, claudeArgs(model, effort)...)
		var res struct {
			Result  string `json:"result"`
			IsError bool   `json:"is_error"`
			Subtype string `json:"subtype"`
		}
		jerr := json.Unmarshal([]byte(out), &res)
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if jerr == nil && !res.IsError && strings.TrimSpace(res.Result) != "" {
			return res.Result, nil
		}
		msg := errText(se, 600)
		if jerr == nil && res.Result != "" {
			msg = tail(res.Result, 600)
		}
		if msg == "" && err != nil {
			msg = err.Error()
		}
		if msg == "" {
			msg = "empty answer"
		}
		return "", &Error{Code: CodeFailed, Msg: "Claude Code failed: " + msg}
	case "codex":
		// The answer file lives next to the work directory, out of the sandbox's reach.
		outDir := workDir + "-out"
		if err := os.MkdirAll(outDir, 0o700); err != nil {
			return "", err
		}
		f, err := os.CreateTemp(outDir, "out-*.txt")
		if err != nil {
			return "", err
		}
		outPath := f.Name()
		f.Close()
		defer os.Remove(outPath)
		if model == "" {
			model = codexConfigModel()
		}
		if !hasLevel(p.levels[model], effort) {
			effort = ""
		}
		_, se, runErr := execCLI(ctx, p.path, workDir, prompt, codexArgs(workDir, outPath, model, effort)...)
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		b, _ := os.ReadFile(outPath)
		if runErr == nil && strings.TrimSpace(string(b)) != "" {
			return string(b), nil
		}
		msg := errText(se, 600)
		if msg == "" && runErr != nil {
			msg = runErr.Error()
		}
		if msg == "" {
			msg = "empty answer"
		}
		e := &Error{Code: CodeFailed, Msg: "Codex failed: " + msg}
		if strings.Contains(msg, "unexpected argument") || strings.Contains(msg, "unknown feature") || strings.Contains(msg, "unknown configuration") {
			e.Hint = "Update the Codex CLI: GitDeck only runs a version that can be locked down."
		}
		if strings.Contains(msg, "not supported") {
			e.Hint = "Pick a specific model with the model button next to this message (Default uses the model from your own Codex settings)."
		}
		return "", e
	}
	return "", fmt.Errorf("unknown provider %q", p.ID)
}
