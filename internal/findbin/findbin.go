// Package findbin locates command line tools. A LaunchAgent starts with a short
// PATH, so the usual install folders are searched too.
package findbin

import (
	"os"
	"os/exec"
	"path/filepath"
)

var extraDirs = []string{"/opt/homebrew/bin", "/usr/local/bin", ".local/bin", ".claude/local", ".npm-global/bin", ".bun/bin", ".volta/bin", ".opencode/bin"}

func runnable(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0
}

// Find returns the path of a tool or "": explicit override first, then PATH, then the
// usual install dirs. name may itself be an absolute path.
func Find(name, override string) string {
	if override == "" && filepath.IsAbs(name) {
		override = name
	}
	if override != "" {
		if runnable(override) {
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
		if p := filepath.Join(d, name); runnable(p) {
			return p
		}
	}
	return ""
}
