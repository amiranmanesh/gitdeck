package gitx

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// FilePatch is the unified diff of one file, split out of a larger patch so a
// caller can budget how much of each file it reads.
type FilePatch struct {
	Path      string `json:"path"`
	OldPath   string `json:"oldPath,omitempty"`
	Status    string `json:"status"` // A M D R
	Add       int    `json:"add"`
	Del       int    `json:"del"`
	Binary    bool   `json:"binary,omitempty"`
	Untracked bool   `json:"untracked,omitempty"`
	Patch     string `json:"-"`
}

// Material is everything an AI review needs to know about a change.
type Material struct {
	Source    string // "commit", "staged", "unstaged", "working tree"
	Commit    *CommitInfo
	Files     []FilePatch
	Truncated bool // the raw patch was cut at the read cap

	Base   string // the revision before the change, "" when there is none
	Head   string // the commit under review, "" for uncommitted work
	Staged bool   // only the index was compared

	revs []string // the revision arguments of the diff, to repeat it
}

const (
	materialMaxOut     = 6 << 20
	materialMaxUntrack = 40
	materialUntrackCap = 32 << 10
)

// CommitMaterial returns the per-file patches of a commit against its first parent.
func (r Repo) CommitMaterial(ctx context.Context, hash string) (*Material, error) {
	ci, err := r.Commit(ctx, hash)
	if err != nil {
		return nil, err
	}
	parent := r.parentRev(ctx, ci.Hash)
	m := &Material{Source: "commit", Commit: ci, Base: parent, Head: ci.Hash, revs: []string{parent, ci.Hash}}
	out, err := r.run(ctx, runOpts{maxOut: materialMaxOut}, diffArgs(m.revs)...)
	if err != nil {
		return nil, err
	}
	m.Files, m.Truncated = SplitPatch(string(out)), len(out) >= materialMaxOut
	return m, nil
}

func diffArgs(revs []string, extra ...string) []string {
	args := []string{"diff", "-M", "-U3", "--no-ext-diff", "--no-textconv", "--no-color"}
	return append(append(args, extra...), revs...)
}

// FunctionPatches repeats the diff of m with every hunk widened to the whole function
// around it, keyed by path. attributesFile and config teach git where functions start.
// Untracked files are not included: their patch already is the whole file.
func (r Repo) FunctionPatches(ctx context.Context, m *Material, attributesFile string, config ...string) (map[string]string, error) {
	var args []string
	if attributesFile != "" {
		args = append(args, "-c", "core.attributesFile="+attributesFile)
	}
	for _, c := range config {
		args = append(args, "-c", c)
	}
	args = append(args, diffArgs(m.revs, "--function-context")...)
	out, err := r.run(ctx, runOpts{maxOut: materialMaxOut}, args...)
	if err != nil {
		return nil, err
	}
	res := map[string]string{}
	files := SplitPatch(string(out))
	if len(out) >= materialMaxOut && len(files) > 0 {
		files = files[:len(files)-1] // the last one is cut in the middle
	}
	for _, f := range files {
		res[f.Path] = f.Patch
	}
	return res, nil
}

// WorkMaterial returns the patches of the working tree.
// scope: "staged" (index vs HEAD), "all" (work tree + untracked vs HEAD) or
// "auto" (staged when anything is staged, otherwise all).
func (r Repo) WorkMaterial(ctx context.Context, scope string) (*Material, error) {
	st, err := r.Status(ctx, StatusOpts{})
	if err != nil {
		return nil, err
	}
	if scope == "auto" {
		scope = "all"
		if len(st.Staged) > 0 {
			scope = "staged"
		}
	}
	m := &Material{Source: "working tree"}
	if !st.Unborn {
		m.Base = "HEAD"
	}
	switch scope {
	case "staged":
		m.Source, m.Staged = "staged", true
		m.revs = []string{"--cached"}
	case "all":
		if st.Unborn {
			m.revs = []string{"--cached"} // nothing to compare with yet: the index is all there is
		} else {
			m.revs = []string{"HEAD"}
		}
	default:
		return nil, fmt.Errorf("unknown scope %q", scope)
	}
	out, err := r.run(ctx, runOpts{maxOut: materialMaxOut}, diffArgs(m.revs)...)
	if err != nil {
		return nil, err
	}
	m.Files = SplitPatch(string(out))
	m.Truncated = len(out) >= materialMaxOut
	if scope == "all" {
		// untracked files are new files nobody has diffed yet; synthesize their patches
		for i, e := range st.Untracked {
			if i >= materialMaxUntrack {
				m.Truncated = true
				break
			}
			if fp, ok := r.untrackedPatch(e.Path); ok {
				m.Files = append(m.Files, fp)
			}
		}
	}
	return m, nil
}

// RecentSubjects returns the subjects of the last n commits (newest first), or nil.
func (r Repo) RecentSubjects(ctx context.Context, n int) []string {
	if r.HeadOID(ctx) == "" {
		return nil
	}
	out, err := r.read(ctx, "log", fmt.Sprintf("-n%d", n), "--no-merges", "--format=%s")
	if err != nil {
		return nil
	}
	var subs []string
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			subs = append(subs, l)
		}
	}
	return subs
}

// untrackedPatch builds a "new file" patch for an untracked regular file.
func (r Repo) untrackedPatch(rel string) (FilePatch, bool) {
	if CheckPath(rel) != nil {
		return FilePatch{}, false
	}
	full := filepath.Join(r.Path, filepath.FromSlash(rel))
	fi, err := os.Lstat(full)
	if err != nil || !fi.Mode().IsRegular() {
		return FilePatch{}, false // symlinks, directories (nested repos) and devices are skipped
	}
	fp := FilePatch{Path: rel, Status: "A", Untracked: true}
	f, err := os.Open(full)
	if err != nil {
		return FilePatch{}, false
	}
	defer f.Close()
	buf, _ := io.ReadAll(io.LimitReader(f, materialUntrackCap))
	if bytes.IndexByte(buf, 0) >= 0 {
		fp.Binary = true
		fp.Patch = fmt.Sprintf("diff --git a/%s b/%s\nnew file mode 100644\nBinary files /dev/null and b/%s differ\n", rel, rel, rel)
		return fp, true
	}
	text := string(buf)
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if text == "" {
		lines = nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "diff --git a/%s b/%s\nnew file mode 100644\n--- /dev/null\n+++ b/%s\n", rel, rel, rel)
	if len(lines) > 0 {
		fmt.Fprintf(&b, "@@ -0,0 +1,%d @@\n", len(lines))
		for _, l := range lines {
			b.WriteString("+" + l + "\n")
		}
	}
	if fi.Size() > materialUntrackCap {
		b.WriteString("\\ (file continues, only the beginning is included)\n")
	}
	fp.Add = len(lines)
	fp.Patch = b.String()
	return fp, true
}

// SplitPatch splits `git diff` output into one FilePatch per file.
func SplitPatch(raw string) []FilePatch {
	var out []FilePatch
	var cur *FilePatch
	var body strings.Builder
	inHunk := false
	flush := func() {
		if cur != nil {
			cur.Patch = body.String()
			out = append(out, *cur)
		}
		cur = nil
		body.Reset()
		inHunk = false
	}
	for _, line := range strings.SplitAfter(raw, "\n") {
		if line == "" {
			continue
		}
		bare := strings.TrimRight(line, "\n")
		if strings.HasPrefix(bare, "diff --git ") {
			flush()
			a, b := splitGitHeader(strings.TrimPrefix(bare, "diff --git "))
			cur = &FilePatch{Path: b, Status: "M"}
			if a != b {
				cur.OldPath = a
			}
		}
		if cur == nil {
			continue
		}
		body.WriteString(line)
		switch {
		case strings.HasPrefix(bare, "@@"):
			inHunk = true
		case !inHunk && strings.HasPrefix(bare, "new file mode"):
			cur.Status = "A"
		case !inHunk && strings.HasPrefix(bare, "deleted file mode"):
			cur.Status = "D"
		case !inHunk && strings.HasPrefix(bare, "rename from "):
			cur.Status = "R"
			cur.OldPath = strings.TrimPrefix(bare, "rename from ")
		case !inHunk && strings.HasPrefix(bare, "rename to "):
			cur.Path = strings.TrimPrefix(bare, "rename to ")
		case !inHunk && (strings.HasPrefix(bare, "Binary files ") || strings.HasPrefix(bare, "GIT binary patch")):
			cur.Binary = true
		case inHunk && strings.HasPrefix(bare, "+"):
			cur.Add++
		case inHunk && strings.HasPrefix(bare, "-"):
			cur.Del++
		}
	}
	flush()
	return out
}
