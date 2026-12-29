// Package config stores gitdeck settings and the list of workspaces.
package config

import (
	"crypto/rand"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

// DefaultPort is deliberately uncommon.
const DefaultPort = 47823

// Workspace is a root folder that is scanned for repositories.
type Workspace struct {
	ID   string `json:"id"`
	Path string `json:"path"`
}

// Config is persisted as config.json (mode 0600) in the gitdeck home.
type Config struct {
	Bind       string      `json:"bind"` // 127.0.0.1 by default; any other address requires the token
	Port       int         `json:"port"`
	Token      string      `json:"token"` // login secret, always generated
	Workspaces []Workspace `json:"workspaces"`

	mu   sync.Mutex
	path string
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
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.path)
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
			return true, c.saveLocked()
		}
	}
	return false, nil
}
