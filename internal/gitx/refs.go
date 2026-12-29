package gitx

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Branch is a local or remote-tracking branch.
type Branch struct {
	Name     string `json:"name"`
	Hash     string `json:"hash"`
	Upstream string `json:"upstream,omitempty"`
	Ahead    int    `json:"ahead"`
	Behind   int    `json:"behind"`
	Gone     bool   `json:"gone,omitempty"`
	Current  bool   `json:"current,omitempty"`
	Time     int64  `json:"time"`
	Subject  string `json:"subject"`
}

// Tag is a lightweight or annotated tag.
type Tag struct {
	Name      string `json:"name"`
	Hash      string `json:"hash"` // peeled commit
	Annotated bool   `json:"annotated,omitempty"`
	Time      int64  `json:"time"`
}

// Stash is one stash entry.
type Stash struct {
	Index   int    `json:"index"`
	Hash    string `json:"hash"`
	Message string `json:"message"`
	Time    int64  `json:"time"`
}

// Refs lists everything a branch panel needs.
type Refs struct {
	Head        string   `json:"head"` // current branch name or ""
	Detached    bool     `json:"detached"`
	Branches    []Branch `json:"branches"`
	Remotes     []Branch `json:"remotes"`
	Tags        []Tag    `json:"tags"`
	Stashes     []Stash  `json:"stashes"`
	RemoteNames []string `json:"remoteNames"`
}

var trackRe = regexp.MustCompile(`ahead (\d+)`)
var behindRe = regexp.MustCompile(`behind (\d+)`)

// Refs reads branches, remotes, tags and stashes.
func (r Repo) Refs(ctx context.Context) (*Refs, error) {
	const f = "%(refname)%00%(objectname)%00%(upstream:short)%00%(upstream:track)%00%(HEAD)%00%(creatordate:unix)%00%(subject)%00%(objecttype)%00%(*objectname)"
	out, err := r.read(ctx, "for-each-ref", "--format="+f, "refs/heads", "refs/remotes", "refs/tags")
	if err != nil {
		return nil, err
	}
	refs := &Refs{Branches: []Branch{}, Remotes: []Branch{}, Tags: []Tag{}, Stashes: []Stash{}, RemoteNames: []string{}}
	for _, line := range strings.Split(string(out), "\n") {
		p := strings.Split(line, "\x00")
		if len(p) < 9 {
			continue
		}
		ts, _ := strconv.ParseInt(p[5], 10, 64)
		switch {
		case strings.HasPrefix(p[0], "refs/heads/"):
			b := Branch{Name: strings.TrimPrefix(p[0], "refs/heads/"), Hash: p[1], Upstream: p[2], Current: p[4] == "*", Time: ts, Subject: p[6]}
			if m := trackRe.FindStringSubmatch(p[3]); m != nil {
				b.Ahead, _ = strconv.Atoi(m[1])
			}
			if m := behindRe.FindStringSubmatch(p[3]); m != nil {
				b.Behind, _ = strconv.Atoi(m[1])
			}
			b.Gone = strings.Contains(p[3], "gone")
			refs.Branches = append(refs.Branches, b)
			if b.Current {
				refs.Head = b.Name
			}
		case strings.HasPrefix(p[0], "refs/remotes/"):
			n := strings.TrimPrefix(p[0], "refs/remotes/")
			if strings.HasSuffix(n, "/HEAD") {
				continue
			}
			refs.Remotes = append(refs.Remotes, Branch{Name: n, Hash: p[1], Time: ts, Subject: p[6]})
		case strings.HasPrefix(p[0], "refs/tags/"):
			t := Tag{Name: strings.TrimPrefix(p[0], "refs/tags/"), Hash: p[1], Time: ts}
			if p[7] == "tag" {
				t.Annotated = true
				t.Hash = p[8]
			}
			refs.Tags = append(refs.Tags, t)
		}
	}
	if refs.Head == "" && r.HeadOID(ctx) != "" {
		refs.Detached = true
	}
	if refs.Head == "" && !refs.Detached {
		// unborn branch: ask git for its name
		if out, err := r.read(ctx, "symbolic-ref", "--short", "-q", "HEAD"); err == nil {
			refs.Head = strings.TrimSpace(string(out))
		}
	}
	if out, err := r.read(ctx, "remote"); err == nil {
		for _, n := range strings.Fields(string(out)) {
			refs.RemoteNames = append(refs.RemoteNames, n)
		}
	}
	if out, err := r.read(ctx, "stash", "list", "-z", "--format=%H%x1f%ct%x1f%gs"); err == nil {
		for i, rec := range strings.Split(string(out), "\x00") {
			rec = strings.TrimLeft(rec, "\n")
			if rec == "" {
				continue
			}
			q := strings.SplitN(rec, "\x1f", 3)
			if len(q) < 3 {
				continue
			}
			t, _ := strconv.ParseInt(q[1], 10, 64)
			refs.Stashes = append(refs.Stashes, Stash{Index: i, Hash: q[0], Time: t, Message: q[2]})
		}
	}
	return refs, nil
}

var refRe = regexp.MustCompile(`^[\p{L}\p{N}._/@^~{}+:#%=,-]+$`)

// CheckRef rejects anything that could be mistaken for a git option or
// contains shell-ish control characters.
func CheckRef(s string) error {
	if s == "" || s[0] == '-' || strings.Contains(s, "..") || !refRe.MatchString(s) {
		return fmt.Errorf("invalid ref %q", s)
	}
	return nil
}

// CheckPath validates a repository-relative path.
func CheckPath(p string) error {
	if p == "" || strings.ContainsRune(p, 0) || strings.HasPrefix(p, "/") {
		return fmt.Errorf("invalid path %q", p)
	}
	for _, part := range strings.Split(p, "/") {
		if part == ".." {
			return fmt.Errorf("invalid path %q", p)
		}
	}
	return nil
}

// CheckBranchName asks git whether a name is a valid branch name.
func (r Repo) CheckBranchName(ctx context.Context, name string) error {
	if name == "" || name[0] == '-' {
		return fmt.Errorf("invalid branch name %q", name)
	}
	if _, err := r.read(ctx, "check-ref-format", "--branch", name); err != nil {
		return fmt.Errorf("invalid branch name %q", name)
	}
	return nil
}
