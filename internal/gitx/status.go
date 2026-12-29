package gitx

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// Entry is one changed path. X/Y are the porcelain status letters for the
// index and the work tree ('.' means unchanged).
type Entry struct {
	Path string `json:"path"`
	Orig string `json:"orig,omitempty"`
	X    string `json:"x"`
	Y    string `json:"y"`
}

// Status is the parsed result of `git status --porcelain=v2 -z --branch`.
type Status struct {
	Branch     string  `json:"branch"`
	OID        string  `json:"oid"`
	Upstream   string  `json:"upstream,omitempty"`
	Detached   bool    `json:"detached"`
	Unborn     bool    `json:"unborn"`
	Ahead      int     `json:"ahead"`
	Behind     int     `json:"behind"`
	Staged     []Entry `json:"staged"`
	Unstaged   []Entry `json:"unstaged"`
	Untracked  []Entry `json:"untracked"`
	Conflicted []Entry `json:"conflicted"`
	State      string  `json:"state"`
}

// Dirty reports whether anything differs from HEAD.
func (s *Status) Dirty() bool {
	return len(s.Staged)+len(s.Unstaged)+len(s.Untracked)+len(s.Conflicted) > 0
}

// ParseStatus parses porcelain v2 output produced with -z and --branch.
func ParseStatus(raw []byte) (*Status, error) {
	s := &Status{Staged: []Entry{}, Unstaged: []Entry{}, Untracked: []Entry{}, Conflicted: []Entry{}}
	toks := strings.Split(string(raw), "\x00")
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if t == "" {
			continue
		}
		switch {
		case strings.HasPrefix(t, "# "):
			parseHeader(s, t[2:])
		case t[0] == '1':
			f := strings.SplitN(t, " ", 9)
			if len(f) < 9 {
				return nil, fmt.Errorf("status: malformed entry %q", t)
			}
			s.add(Entry{Path: f[8], X: f[1][:1], Y: f[1][1:2]})
		case t[0] == '2':
			f := strings.SplitN(t, " ", 10)
			if len(f) < 10 {
				return nil, fmt.Errorf("status: malformed rename %q", t)
			}
			orig := ""
			if i+1 < len(toks) {
				i++
				orig = toks[i]
			}
			s.add(Entry{Path: f[9], Orig: orig, X: f[1][:1], Y: f[1][1:2]})
		case t[0] == 'u':
			f := strings.SplitN(t, " ", 11)
			if len(f) < 11 {
				return nil, fmt.Errorf("status: malformed unmerged %q", t)
			}
			s.Conflicted = append(s.Conflicted, Entry{Path: f[10], X: f[1][:1], Y: f[1][1:2]})
		case t[0] == '?':
			s.Untracked = append(s.Untracked, Entry{Path: t[2:], X: "?", Y: "?"})
		}
	}
	return s, nil
}

func (s *Status) add(e Entry) {
	if e.X != "." {
		s.Staged = append(s.Staged, e)
	}
	if e.Y != "." {
		s.Unstaged = append(s.Unstaged, e)
	}
}

func parseHeader(s *Status, h string) {
	k, v, _ := strings.Cut(h, " ")
	switch k {
	case "branch.oid":
		if v == "(initial)" {
			s.Unborn = true
		} else {
			s.OID = v
		}
	case "branch.head":
		if v == "(detached)" {
			s.Detached = true
		} else {
			s.Branch = v
		}
	case "branch.upstream":
		s.Upstream = v
	case "branch.ab":
		f := strings.Fields(v)
		if len(f) == 2 {
			a, _ := strconv.Atoi(strings.TrimPrefix(f[0], "+"))
			b, _ := strconv.Atoi(strings.TrimPrefix(f[1], "-"))
			s.Ahead, s.Behind = a, b
		}
	}
}

// StatusOpts tunes Status.
type StatusOpts struct {
	// Collapse untracked directories into one entry (fast for huge trees).
	CollapseUntracked bool
}

// Status runs git status and adds the in-progress operation state.
func (r Repo) Status(ctx context.Context, o StatusOpts) (*Status, error) {
	mode := "--untracked-files=all"
	if o.CollapseUntracked {
		mode = "--untracked-files=normal"
	}
	out, err := r.read(ctx, "status", "--porcelain=v2", "-z", "--branch", mode)
	if err != nil {
		return nil, err
	}
	s, err := ParseStatus(out)
	if err != nil {
		return nil, err
	}
	s.State = r.State(ctx)
	return s, nil
}
