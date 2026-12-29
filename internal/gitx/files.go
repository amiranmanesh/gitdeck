package gitx

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// TreeEntry is one row of a directory listing at a revision.
type TreeEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Type string `json:"type"` // dir, file, link or submodule
	Size int64  `json:"size,omitempty"`
}

// Tree lists one directory of the repository at rev. dir is "" for the root.
// Directories come first, then files, both sorted by name without regard to case.
func (r Repo) Tree(ctx context.Context, rev, dir string) ([]TreeEntry, error) {
	spec := rev
	if dir != "" {
		spec = rev + ":" + dir
	}
	out, err := r.read(ctx, "ls-tree", "-z", "-l", spec)
	if err != nil {
		return nil, err
	}
	entries := []TreeEntry{}
	for _, rec := range bytes.Split(out, []byte{0}) {
		tab := bytes.IndexByte(rec, '\t')
		if tab < 0 {
			continue
		}
		meta := strings.Fields(string(rec[:tab]))
		if len(meta) < 4 {
			continue
		}
		name := string(rec[tab+1:])
		e := TreeEntry{Name: name, Path: path.Join(dir, name)}
		switch {
		case meta[1] == "tree":
			e.Type = "dir"
		case meta[1] == "commit":
			e.Type = "submodule"
		case meta[0] == "120000":
			e.Type = "link"
		default:
			e.Type = "file"
		}
		if n, err := strconv.ParseInt(meta[3], 10, 64); err == nil {
			e.Size = n
		}
		entries = append(entries, e)
	}
	sort.SliceStable(entries, func(i, j int) bool {
		di, dj := entries[i].Type == "dir", entries[j].Type == "dir"
		if di != dj {
			return di
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
	return entries, nil
}

// maxFileList caps how many paths FileList returns.
const maxFileList = 50000

// FileList returns every file path at rev (for the file name filter). More is
// true when the list was cut at maxFileList.
func (r Repo) FileList(ctx context.Context, rev string) (files []string, more bool, err error) {
	out, err := r.run(ctx, runOpts{maxOut: 8 << 20}, "ls-tree", "-r", "-z", "--name-only", rev)
	if err != nil {
		return nil, false, err
	}
	files = []string{}
	for _, p := range bytes.Split(out, []byte{0}) {
		if len(p) == 0 {
			continue
		}
		if len(files) >= maxFileList {
			return files, true, nil
		}
		files = append(files, string(p))
	}
	return files, false, nil
}

// FileContent is a file as stored at a revision.
type FileContent struct {
	Path      string `json:"path"`
	Rev       string `json:"rev"`
	Size      int64  `json:"size"`
	Binary    bool   `json:"binary,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	Content   string `json:"content,omitempty"`
	Image     string `json:"image,omitempty"` // data: URL for small pictures
}

const (
	maxFileBytes  = 1 << 20 // text shown at most
	maxImageBytes = 2 << 20
)

var imageMIME = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif",
	".webp": "image/webp", ".svg": "image/svg+xml", ".ico": "image/x-icon", ".bmp": "image/bmp", ".avif": "image/avif",
}

// File reads path at rev. Text is cut at 1 MiB; binary files carry no content
// except small pictures, which come back as a data URL.
func (r Repo) File(ctx context.Context, rev, p string) (*FileContent, error) {
	spec := rev + ":" + p
	typ, err := r.read(ctx, "cat-file", "-t", spec)
	if err != nil {
		return nil, err
	}
	if t := strings.TrimSpace(string(typ)); t != "blob" {
		return nil, fmt.Errorf("%s is a %s, not a file", p, t)
	}
	sz, err := r.read(ctx, "cat-file", "-s", spec)
	if err != nil {
		return nil, err
	}
	size, _ := strconv.ParseInt(strings.TrimSpace(string(sz)), 10, 64)
	fc := &FileContent{Path: p, Rev: rev, Size: size}
	mime := imageMIME[strings.ToLower(path.Ext(p))]
	limit := maxFileBytes
	if mime != "" && mime != "image/svg+xml" {
		limit = maxImageBytes
	}
	out, err := r.run(ctx, runOpts{maxOut: limit + 1}, "cat-file", "blob", spec)
	if err != nil {
		return nil, err
	}
	head := out
	if len(head) > 8000 {
		head = head[:8000]
	}
	if bytes.IndexByte(head, 0) >= 0 {
		fc.Binary = true
		if mime != "" && int64(len(out)) <= int64(limit) {
			fc.Image = "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(out)
		}
		return fc, nil
	}
	if len(out) > limit {
		out = out[:limit]
		fc.Truncated = true
	}
	if mime == "image/svg+xml" && !fc.Truncated {
		fc.Image = "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(out)
	}
	if !utf8.Valid(out) {
		out = []byte(strings.ToValidUTF8(string(out), "\uFFFD"))
	}
	fc.Content = string(out)
	return fc, nil
}

// WorkFiles lists the files of the working tree: tracked ones, and with untracked also the
// new ones that are not ignored.
func (r Repo) WorkFiles(ctx context.Context, untracked bool) ([]string, error) {
	args := []string{"ls-files", "-z", "--cached"}
	if untracked {
		args = append(args, "--others", "--exclude-standard")
	}
	out, err := r.run(ctx, runOpts{maxOut: 8 << 20}, args...)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, p := range bytes.Split(out, []byte{0}) {
		if len(p) == 0 {
			continue
		}
		if len(files) >= maxFileList {
			break
		}
		files = append(files, string(p))
	}
	return files, nil
}

// Ignored reports whether git ignores a path.
func (r Repo) Ignored(ctx context.Context, p string) bool {
	_, err := r.read(ctx, "check-ignore", "-q", "--", p)
	return err == nil
}
