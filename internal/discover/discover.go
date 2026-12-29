// Package discover finds git repositories below a root folder.
package discover

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// DefaultSkip lists directory names that are never entered.
var DefaultSkip = map[string]bool{
	"node_modules": true, "vendor": true, ".build": true, "Pods": true, "target": true,
	"__pycache__": true, ".venv": true, "venv": true, ".gradle": true, "DerivedData": true,
	"Library": true, ".Trash": true,
}

// MaxDepth bounds how deep below the root repositories are searched.
const MaxDepth = 8

// Found is one discovered repository.
type Found struct {
	Path string // absolute
	Rel  string // relative to the root ("." for the root itself)
}

// Scan walks root and returns every directory that contains a .git entry.
// Nested repositories are included; hidden directories (except the root) and
// the DefaultSkip names are not entered. Symlinked directories are ignored.
func Scan(ctx context.Context, root string) ([]Found, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() {
		return nil, fs.ErrInvalid
	}
	var out []Found
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		name := d.Name()
		if p != root {
			if DefaultSkip[name] || strings.HasPrefix(name, ".") {
				return fs.SkipDir
			}
			rel, _ := filepath.Rel(root, p)
			if strings.Count(rel, string(filepath.Separator)) >= MaxDepth {
				return fs.SkipDir
			}
		}
		if _, err := os.Lstat(filepath.Join(p, ".git")); err == nil {
			rel, _ := filepath.Rel(root, p)
			out = append(out, Found{Path: p, Rel: rel})
		}
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Rel) < strings.ToLower(out[j].Rel) })
	return out, err
}
