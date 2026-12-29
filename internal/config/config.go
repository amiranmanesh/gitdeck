// Package config stores GitDeck settings and the list of workspaces.
package config

import (
	"crypto/rand"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

// DefaultPort is deliberately uncommon.
const DefaultPort = 47823

// Workspace is a root folder that is scanned for repositories.
type Workspace struct {
	ID   string `json:"id"`
	Path string `json:"path"`
}

// Config is persisted as config.json (mode 0600) in the GitDeck home.
type Config struct {
	Bind       string      `json:"bind"` // 127.0.0.1 by default; any other address requires the token
	Port       int         `json:"port"`
	Token      string      `json:"token"` // login secret, always generated
	Workspaces []Workspace `json:"workspaces"`
	AI         AISettings  `json:"ai"`
	Layout     Layout      `json:"layout"`
	// DocsOff holds the repositories (by registry id) whose project docs are not sent to the AI.
	DocsOff map[string]bool `json:"docsOff,omitempty"`

	Connections []Connection `json:"connections,omitempty"`

	mu   sync.Mutex
	path string

	// stored* hold what config.json says when Bind/Port were overridden for
	// this run (flag or environment), so an override is never written back.
	overridden bool
	storedBind string
	storedPort int
}

// Override sets the listen address and port for this run only. Empty bind
// and zero port leave the stored value alone. config.json keeps its values.
func (c *Config) Override(bind string, port int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.overridden {
		c.overridden, c.storedBind, c.storedPort = true, c.Bind, c.Port
	}
	if bind != "" {
		c.Bind = bind
	}
	if port != 0 {
		c.Port = port
	}
}

// PortFromEnv parses GITDECK_PORT. It returns 0 when unset and an error for a
// value that is not a port number.
func PortFromEnv(getenv func(string) string) (int, error) {
	v := strings.TrimSpace(getenv("GITDECK_PORT"))
	if v == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > 65535 {
		return 0, fmt.Errorf("GITDECK_PORT=%q is not a port number (1-65535)", v)
	}
	return n, nil
}

// Home returns the data directory ($GITDECK_HOME or ~/Library/Application Support/gitdeck).
func Home() (string, error) {
	if h := os.Getenv("GITDECK_HOME"); h != "" {
		return h, nil
	}
	u, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(u, "Library", "Application Support", "gitdeck"), nil
}

// Dir is the folder that holds config.json.
func (c *Config) Dir() string { return filepath.Dir(c.path) }

// WorkspaceID derives a stable id from a path.
func WorkspaceID(path string) string {
	h := sha1.Sum([]byte(path))
	return hex.EncodeToString(h[:])[:8]
}

// Load reads (or creates) the config in home.
func Load(home string) (*Config, error) {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return nil, err
	}
	c := &Config{path: filepath.Join(home, "config.json")}
	b, err := os.ReadFile(c.path)
	switch {
	case err == nil:
		if err := json.Unmarshal(b, c); err != nil {
			return nil, err
		}
	case errors.Is(err, os.ErrNotExist):
	default:
		return nil, err
	}
	dirty := false
	if c.Bind == "" {
		c.Bind, dirty = "127.0.0.1", true
	}
	if c.Port == 0 {
		c.Port, dirty = DefaultPort, true
	}
	if c.Token == "" {
		raw := make([]byte, 24)
		if _, err := rand.Read(raw); err != nil {
			return nil, err
		}
		c.Token, dirty = hex.EncodeToString(raw), true
	}
	if c.Workspaces == nil {
		c.Workspaces, dirty = []Workspace{}, true
	}
	if dirty || errors.Is(err, os.ErrNotExist) {
		if err := c.saveLocked(); err != nil {
			return nil, err
		}
	}
	return c, nil
}

func (c *Config) saveLocked() error {
	out := c
	if c.overridden {
		cp := &Config{Bind: c.storedBind, Port: c.storedPort, Token: c.Token, Workspaces: c.Workspaces, AI: c.AI, Layout: c.Layout, DocsOff: c.DocsOff, Connections: c.Connections}
		out = cp
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.path)
}

// LabelColors are the colors a repository label can have.
var LabelColors = []string{"red", "orange", "yellow", "green", "teal", "blue", "purple", "pink", "gray"}

// MaxLabelRunes bounds the custom label text.
const MaxLabelRunes = 24

// RepoPref is what the owner decided about one repository in the sidebar.
type RepoPref struct {
	Hidden bool   `json:"hidden,omitempty"`
	Label  string `json:"label,omitempty"`
	Color  string `json:"color,omitempty"`
}

// Layout holds sidebar presentation choices. Repositories are keyed by their
// registry id, folders by workspace id; nothing here is a path.
type Layout struct {
	Repos     map[string]RepoPref `json:"repos,omitempty"`
	Order     map[string][]string `json:"order,omitempty"`     // workspace id -> repository ids, first = most important
	Collapsed map[string]bool     `json:"collapsed,omitempty"` // workspace id -> list is folded
}

func (l Layout) clone() Layout {
	o := Layout{}
	if len(l.Repos) > 0 {
		o.Repos = make(map[string]RepoPref, len(l.Repos))
		for k, v := range l.Repos {
			o.Repos[k] = v
		}
	}
	if len(l.Order) > 0 {
		o.Order = make(map[string][]string, len(l.Order))
		for k, v := range l.Order {
			o.Order[k] = append([]string(nil), v...)
		}
	}
	if len(l.Collapsed) > 0 {
		o.Collapsed = make(map[string]bool, len(l.Collapsed))
		for k, v := range l.Collapsed {
			o.Collapsed[k] = v
		}
	}
	return o
}

// LayoutSnapshot returns a copy of the sidebar layout.
func (c *Config) LayoutSnapshot() Layout {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Layout.clone()
}

// ValidColor reports whether name is one of LabelColors.
func ValidColor(name string) bool {
	for _, c := range LabelColors {
		if c == name {
			return true
		}
	}
	return false
}

// CleanLabel trims the text, drops control characters and cuts it to MaxLabelRunes.
func CleanLabel(s string) string {
	out := make([]rune, 0, len(s))
	space := false
	for _, r := range s {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			space = len(out) > 0
			continue
		}
		if space {
			out = append(out, ' ')
			space = false
		}
		out = append(out, r)
		if len(out) >= MaxLabelRunes {
			break
		}
	}
	return string(out)
}

// SetRepoPref changes the sidebar preferences of one repository. Nil fields are left alone.
func (c *Config) SetRepoPref(id string, hidden *bool, label, color *string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	p := c.Layout.Repos[id]
	if hidden != nil {
		p.Hidden = *hidden
	}
	if label != nil {
		p.Label = CleanLabel(*label)
	}
	if color != nil {
		p.Color = *color
	}
	if p.Label == "" && color == nil {
		p.Color = ""
	}
	if p.Label != "" && p.Color == "" {
		p.Color = "blue"
	}
	if c.Layout.Repos == nil {
		c.Layout.Repos = map[string]RepoPref{}
	}
	if p == (RepoPref{}) {
		delete(c.Layout.Repos, id)
	} else {
		c.Layout.Repos[id] = p
	}
	return c.saveLocked()
}

// SetOrder stores the repository order of one workspace (ids may repeat only once).
func (c *Config) SetOrder(ws string, ids []string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	seen := map[string]bool{}
	clean := make([]string, 0, len(ids))
	for _, id := range ids {
		if id != "" && !seen[id] {
			seen[id] = true
			clean = append(clean, id)
		}
	}
	if c.Layout.Order == nil {
		c.Layout.Order = map[string][]string{}
	}
	if len(clean) == 0 {
		delete(c.Layout.Order, ws)
	} else {
		c.Layout.Order[ws] = clean
	}
	return c.saveLocked()
}

// SetCollapsed folds or unfolds the repository list of a workspace.
func (c *Config) SetCollapsed(ws string, on bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Layout.Collapsed == nil {
		c.Layout.Collapsed = map[string]bool{}
	}
	if on {
		c.Layout.Collapsed[ws] = true
	} else {
		delete(c.Layout.Collapsed, ws)
	}
	return c.saveLocked()
}

// Snapshot returns a copy of the workspace list.
func (c *Config) Snapshot() []Workspace {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]Workspace(nil), c.Workspaces...)
}

// AddWorkspace registers a root folder; it is a no-op when already present.
func (c *Config) AddWorkspace(path string) (Workspace, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, w := range c.Workspaces {
		if w.Path == path {
			return w, false, nil
		}
	}
	w := Workspace{ID: WorkspaceID(path), Path: path}
	c.Workspaces = append(c.Workspaces, w)
	return w, true, c.saveLocked()
}

// RemoveWorkspace forgets a root folder (nothing on disk is touched).
func (c *Config) RemoveWorkspace(id string) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, w := range c.Workspaces {
		if w.ID == id {
			c.Workspaces = append(c.Workspaces[:i], c.Workspaces[i+1:]...)
			delete(c.Layout.Order, id)
			delete(c.Layout.Collapsed, id)
			return true, c.saveLocked()
		}
	}
	return false, nil
}

// AISettings choose how the local AI tools are used. Nothing here is a secret:
// the tools keep their own logins.
type AISettings struct {
	Provider   string    `json:"provider"`   // "" = first one that is ready, "claude", "codex" or the id of an agent below
	Model      string    `json:"model"`      // "" = the tool's own default
	Lang       string    `json:"lang"`       // "en" or "fa"
	Style      string    `json:"style"`      // commit message style: "auto", "conventional" or "plain"
	ClaudePath string    `json:"claudePath"` // optional absolute path overrides
	CodexPath  string    `json:"codexPath"`
	Agents     []AIAgent `json:"agents,omitempty"` // added by the user, spoken to over ACP
}

// AIAgent is a command line tool that speaks the Agent Client Protocol. Ready,
// Hint, Version and Models remember the last check, so listing starts no process.
type AIAgent struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Command []string  `json:"command"`
	Ready   bool      `json:"ready"`
	Hint    string    `json:"hint,omitempty"`
	Version string    `json:"version,omitempty"`
	Models  []AIModel `json:"models,omitempty"`
}

// AIModel is one model an agent offered.
type AIModel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// AISettings returns a copy of the AI settings with defaults filled in.
func (c *Config) AISettings() AISettings {
	c.mu.Lock()
	defer c.mu.Unlock()
	a := c.AI
	a.Agents = slices.Clone(a.Agents)
	if a.Lang == "" {
		a.Lang = "en"
	}
	if a.Style == "" {
		a.Style = "auto"
	}
	return a
}

// SetAI stores new AI settings (the caller validates them).
func (c *Config) SetAI(a AISettings) error {
	return c.UpdateAI(func(cur *AISettings) { *cur = a })
}

// UpdateAI changes the AI settings in one step, so parallel changes are not lost.
func (c *Config) UpdateAI(fn func(*AISettings)) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	a := c.AI
	a.Agents = slices.Clone(a.Agents)
	fn(&a)
	c.AI = a
	return c.saveLocked()
}

// SendDocs reports whether project docs go to the AI for a repository (the default).
func (c *Config) SendDocs(repo string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.DocsOff[repo]
}

// SetSendDocs stores that choice.
func (c *Config) SetSendDocs(repo string, send bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if send {
		delete(c.DocsOff, repo)
	} else {
		if c.DocsOff == nil {
			c.DocsOff = map[string]bool{}
		}
		c.DocsOff[repo] = true
	}
	return c.saveLocked()
}

// Connection is a signed-in account on a Git server. The token is not here: it
// lives in the macOS keychain under the connection id.
type Connection struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`   // "github" or "gitlab"
	URL    string `json:"url"`    // server address, e.g. https://gitlab.example.com
	Login  string `json:"login"`  // user name on that server
	Name   string `json:"name"`   // display name
	Method string `json:"method"` // "token" or "cli" (gh / glab keeps the login)
	UseGit bool   `json:"useGit"` // answer git's credential question for this server
}

// ConnectionList returns a copy of the connected accounts.
func (c *Config) ConnectionList() []Connection {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.Connections)
}

// PutConnection adds a connection or replaces the one with the same id.
func (c *Config) PutConnection(n Connection) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	list := slices.Clone(c.Connections)
	if i := slices.IndexFunc(list, func(x Connection) bool { return x.ID == n.ID }); i >= 0 {
		list[i] = n
	} else {
		list = append(list, n)
	}
	c.Connections = list
	return c.saveLocked()
}

// RemoveConnection forgets an account.
func (c *Config) RemoveConnection(id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Connections = slices.DeleteFunc(slices.Clone(c.Connections), func(x Connection) bool { return x.ID == id })
	return c.saveLocked()
}
