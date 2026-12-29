package gitx

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const emptyTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"

// Hunk is one @@ block. Lines keep their leading ' ', '+', '-' or '\' marker.
type Hunk struct {
	Header   string   `json:"header"`
	OldStart int      `json:"oldStart"`
	NewStart int      `json:"newStart"`
	Lines    []string `json:"lines"`
}

// FileDiff is the parsed diff of one file.
type FileDiff struct {
	Path      string   `json:"path"`
	OldPath   string   `json:"oldPath,omitempty"`
	Binary    bool     `json:"binary,omitempty"`
	Hunks     []Hunk   `json:"hunks"`
	Raw       string   `json:"raw,omitempty"` // set for combined (conflict) diffs
	Truncated bool     `json:"truncated,omitempty"`
	header    []string // lines before the first hunk, needed to build patches
}

var hunkRe = regexp.MustCompile(`^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@`)

const maxDiffLines = 20000

// ParseDiff parses unified diff output of one or more files.
func ParseDiff(raw string) []FileDiff {
	var files []FileDiff
	var cur *FileDiff
	var hunk *Hunk
	total := 0
	flush := func() {
		if hunk != nil && cur != nil {
			cur.Hunks = append(cur.Hunks, *hunk)
		}
		hunk = nil
	}
	for _, line := range strings.Split(raw, "\n") {
		if strings.HasPrefix(line, "diff --cc ") || strings.HasPrefix(line, "diff --combined ") {
			flush()
			files = append(files, FileDiff{Path: strings.TrimPrefix(strings.TrimPrefix(line, "diff --cc "), "diff --combined "), Hunks: []Hunk{}, Raw: ""})
			cur = &files[len(files)-1]
			cur.Raw = line + "\n"
			continue
		}
		if cur != nil && cur.Raw != "" {
			cur.Raw += line + "\n"
			continue
		}
		if strings.HasPrefix(line, "diff --git ") {
			flush()
			files = append(files, FileDiff{Hunks: []Hunk{}})
			cur = &files[len(files)-1]
			a, b := splitGitHeader(strings.TrimPrefix(line, "diff --git "))
			cur.Path, cur.OldPath = b, a
			cur.header = []string{line}
			continue
		}
		if cur == nil {
			continue
		}
		if hunk == nil {
			if m := hunkRe.FindStringSubmatch(line); m != nil {
				o, _ := strconv.Atoi(m[1])
				n, _ := strconv.Atoi(m[2])
				hunk = &Hunk{Header: line, OldStart: o, NewStart: n, Lines: []string{}}
				continue
			}
			cur.header = append(cur.header, line)
			switch {
			case strings.HasPrefix(line, "rename from "):
				cur.OldPath = strings.TrimPrefix(line, "rename from ")
			case strings.HasPrefix(line, "rename to "):
				cur.Path = strings.TrimPrefix(line, "rename to ")
			case strings.HasPrefix(line, "Binary files "), strings.HasPrefix(line, "GIT binary patch"):
				cur.Binary = true
			}
			continue
		}
		if m := hunkRe.FindStringSubmatch(line); m != nil {
			flush()
			o, _ := strconv.Atoi(m[1])
			n, _ := strconv.Atoi(m[2])
			hunk = &Hunk{Header: line, OldStart: o, NewStart: n, Lines: []string{}}
			continue
		}
		if line == "" {
			continue // trailing newline
		}
		if strings.HasPrefix(line, "diff ") {
			continue
		}
		total++
		if total > maxDiffLines {
			cur.Truncated = true
			continue
		}
		hunk.Lines = append(hunk.Lines, line)
	}
	flush()
	for i := range files {
		if files[i].OldPath == files[i].Path {
			files[i].OldPath = ""
		}
	}
	return files
}

// splitGitHeader extracts a/ and b/ paths from "a/x b/x" (unquoted form).
func splitGitHeader(s string) (string, string) {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "\"") {
		// quoted names: best effort, split on the b/ side
		if i := strings.LastIndex(s, " \"b/"); i > 0 {
			return unq(s[:i]), unq(s[i+1:])
		}
	}
	if i := strings.Index(s, " b/"); i > 0 {
		return strings.TrimPrefix(s[:i], "a/"), s[i+3:]
	}
	return s, s
}

func unq(s string) string {
	if u, err := strconv.Unquote(s); err == nil {
		s = u
	}
	s = strings.TrimPrefix(s, "a/")
	return strings.TrimPrefix(s, "b/")
}

// Patch builds a standalone patch for one hunk of the file.
func (f FileDiff) Patch(i int) (string, error) {
	if i < 0 || i >= len(f.Hunks) {
		return "", fmt.Errorf("hunk %d out of range", i)
	}
	h := f.Hunks[i]
	var b strings.Builder
	for _, l := range f.header {
		b.WriteString(l)
		b.WriteByte('\n')
	}
	b.WriteString(h.Header)
	b.WriteByte('\n')
	for _, l := range h.Lines {
		b.WriteString(l)
		b.WriteByte('\n')
	}
	return b.String(), nil
}

// CommitFile is one entry in a commit's file list.
type CommitFile struct {
	Path    string `json:"path"`
	OldPath string `json:"oldPath,omitempty"`
	Status  string `json:"status"` // A M D R C T
	Add     int    `json:"add"`
	Del     int    `json:"del"`
	Binary  bool   `json:"binary,omitempty"`
}

// CommitInfo is the detail view of a commit.
type CommitInfo struct {
	Hash       string       `json:"hash"`
	Parents    []string     `json:"parents"`
	Author     string       `json:"author"`
	Email      string       `json:"email"`
	Time       int64        `json:"time"`
	Committer  string       `json:"committer"`
	CommitTime int64        `json:"commitTime"`
	Message    string       `json:"message"`
	Files      []CommitFile `json:"files"`
}

func (r Repo) parentRev(ctx context.Context, hash string) string {
	out, err := r.read(ctx, "rev-parse", "--verify", "-q", hash+"^1")
	if err != nil {
		return emptyTree
	}
	return strings.TrimSpace(string(out))
}

// Commit returns the commit message and the files it changed (against its first parent).
func (r Repo) Commit(ctx context.Context, hash string) (*CommitInfo, error) {
	if err := CheckRef(hash); err != nil {
		return nil, err
	}
	out, err := r.read(ctx, "show", "-s", "--format=%H%x1f%P%x1f%an%x1f%ae%x1f%at%x1f%cn%x1f%ct%x1f%B", hash)
	if err != nil {
		return nil, err
	}
	f := strings.SplitN(string(out), "\x1f", 8)
	if len(f) < 8 {
		return nil, fmt.Errorf("commit: unexpected output")
	}
	ci := &CommitInfo{Hash: f[0], Parents: strings.Fields(f[1]), Author: f[2], Email: f[3], Committer: f[5], Message: strings.TrimRight(f[7], "\n")}
	ci.Time, _ = strconv.ParseInt(f[4], 10, 64)
	ci.CommitTime, _ = strconv.ParseInt(f[6], 10, 64)
	parent := r.parentRev(ctx, ci.Hash)

	names, err := r.read(ctx, "diff", "-z", "-M", "--name-status", parent, ci.Hash)
	if err != nil {
		return nil, err
	}
	nums, err := r.read(ctx, "diff", "-z", "-M", "--numstat", parent, ci.Hash)
	if err != nil {
		return nil, err
	}
	ci.Files = parseCommitFiles(names, nums)
	return ci, nil
}

func parseCommitFiles(names, nums []byte) []CommitFile {
	files := []CommitFile{}
	t := strings.Split(string(names), "\x00")
	for i := 0; i < len(t); i++ {
		if t[i] == "" {
			continue
		}
		st := t[i][:1]
		if st == "R" || st == "C" {
			if i+2 < len(t) {
				files = append(files, CommitFile{Status: st, OldPath: t[i+1], Path: t[i+2]})
			}
			i += 2
			continue
		}
		if i+1 < len(t) {
			files = append(files, CommitFile{Status: st, Path: t[i+1]})
		}
		i++
	}
	// numstat -z: "add\tdel\tpath\0" or "add\tdel\t\0old\0new\0" for renames
	n := strings.Split(string(nums), "\x00")
	idx := 0
	for i := 0; i < len(n) && idx < len(files); i++ {
		if n[i] == "" {
			continue
		}
		parts := strings.SplitN(n[i], "\t", 3)
		if len(parts) < 3 {
			continue
		}
		if parts[2] == "" { // rename: next two tokens are paths
			i += 2
		}
		f := &files[idx]
		if parts[0] == "-" {
			f.Binary = true
		} else {
			f.Add, _ = strconv.Atoi(parts[0])
			f.Del, _ = strconv.Atoi(parts[1])
		}
		idx++
	}
	return files
}

// CommitDiff returns the diff of one file in a commit.
func (r Repo) CommitDiff(ctx context.Context, hash, path, oldPath string) (*FileDiff, error) {
	if err := CheckRef(hash); err != nil {
		return nil, err
	}
	if err := CheckPath(path); err != nil {
		return nil, err
	}
	parent := r.parentRev(ctx, hash)
	args := []string{"diff", "-M", "--no-ext-diff", "--no-color", parent, hash, "--", path}
	if oldPath != "" {
		if err := CheckPath(oldPath); err != nil {
			return nil, err
		}
		args = append(args, oldPath)
	}
	out, err := r.read(ctx, args...)
	if err != nil {
		return nil, err
	}
	return firstFile(ParseDiff(string(out)), path), nil
}

func firstFile(fs []FileDiff, path string) *FileDiff {
	if len(fs) == 0 {
		return &FileDiff{Path: path, Hunks: []Hunk{}}
	}
	return &fs[0]
}

// WorkDiff returns the diff of one working-tree path.
// kind: "unstaged", "staged", "untracked" or "conflict".
func (r Repo) WorkDiff(ctx context.Context, kind, path string) (*FileDiff, error) {
	if err := CheckPath(path); err != nil {
		return nil, err
	}
	switch kind {
	case "staged":
		out, err := r.read(ctx, "diff", "--cached", "-M", "--no-ext-diff", "--no-color", "--", path)
		if err != nil {
			return nil, err
		}
		return firstFile(ParseDiff(string(out)), path), nil
	case "unstaged":
		out, err := r.read(ctx, "diff", "--no-ext-diff", "--no-color", "--", path)
		if err != nil {
			return nil, err
		}
		return firstFile(ParseDiff(string(out)), path), nil
	case "untracked":
		out, err := r.run(ctx, runOpts{ok: []int{1}, maxOut: 4 << 20}, "diff", "--no-index", "--no-ext-diff", "--no-color", "--", "/dev/null", path)
		if err != nil {
			return nil, err
		}
		fd := firstFile(ParseDiff(string(out)), path)
		fd.Path = path
		return fd, nil
	case "conflict":
		b, err := os.ReadFile(filepath.Join(r.Path, filepath.FromSlash(path)))
		if err != nil {
			return nil, err
		}
		if len(b) > 512<<10 {
			b = b[:512<<10]
		}
		return &FileDiff{Path: path, Hunks: []Hunk{}, Raw: string(b)}, nil
	}
	return nil, fmt.Errorf("unknown diff kind %q", kind)
}
