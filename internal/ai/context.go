package ai

import (
	"context"
	"io"
	"os"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"

	"gitdeck/internal/gitx"
)

// ContextFile is the review context GitDeck lets the owner edit and generate.
const ContextFile = ".gitdeck/review.md"

// Kinds of project documents.
const (
	DocReview = "review-context"
	DocRules  = "rules"
	DocReadme = "readme"
)

// Doc is one project document that goes into a review prompt.
type Doc struct {
	Path       string `json:"path"`
	Kind       string `json:"kind"`
	Bytes      int    `json:"bytes"` // size in the repository
	Sent       int    `json:"sent"`  // bytes in the prompt
	Truncated  bool   `json:"truncated,omitempty"`
	Unverified bool   `json:"unverified,omitempty"` // added by the change under review
	Note       string `json:"note,omitempty"`       // why it was cut or left out
	text       string
}

var docList = []struct {
	names []string
	kind  string
	limit int
}{
	{[]string{ContextFile}, DocReview, 8 << 10},
	{[]string{"AGENTS.md"}, DocRules, 8 << 10},
	{[]string{"CLAUDE.md"}, DocRules, 8 << 10},
	{[]string{"CONTRIBUTING.md"}, DocRules, 8 << 10},
	{[]string{"README.md", "readme.md", "Readme.md"}, DocReadme, 6 << 10},
}

const docReadMax = 256 << 10

// collectDocs reads the project rules and the README as they were before the change, so
// that a change cannot rewrite the rules it is reviewed by. A document the change itself
// adds is included and marked unverified.
func collectDocs(ctx context.Context, repo gitx.Repo, m *gitx.Material, total int) []Doc {
	changed := map[string]bool{}
	for _, f := range m.Files {
		if f.Status == "A" || f.Status == "R" {
			changed[f.Path] = true
		}
	}
	var docs []Doc
	seen := map[string]bool{}
	left := total
	for _, d := range docList {
		for _, name := range d.names {
			text, ok := "", false
			if m.Base != "" {
				text, ok = readAtRev(ctx, repo, m.Base, name)
			}
			unverified := false
			if !ok && changed[name] {
				switch {
				case m.Head != "":
					text, ok = readAtRev(ctx, repo, m.Head, name)
				case m.Staged:
					text, ok = readAtRev(ctx, repo, "", name)
				default:
					text, ok = readWorktree(repo.Path, name)
				}
				unverified = true
			}
			if !ok {
				continue
			}
			doc := Doc{Path: name, Kind: d.kind, Bytes: len(text), Unverified: unverified}
			text = Redact(strings.ToValidUTF8(text, "\uFFFD"))
			if d.kind == DocReadme {
				text = trimReadme(text)
			}
			text = strings.TrimSpace(text)
			if text == "" || seen[text] {
				break
			}
			seen[text] = true
			limit := min(d.limit, left)
			if len(text) > limit {
				doc.Truncated = true
				if limit < 500 {
					doc.Note = "left out: over the size budget for documents"
					docs = append(docs, doc)
					break
				}
				doc.Note = "cut at the size limit"
				text = cutUTF8(cutAtLine(text, limit), limit)
			}
			doc.text, doc.Sent = text, len(text)
			left -= len(text)
			docs = append(docs, doc)
			break
		}
	}
	return docs
}

func cutUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// linkTarget resolves a symlink at p to a path inside the repository. Links that leave it,
// point into .git or at a file that may hold secrets are refused.
func linkTarget(p, target string) (string, bool) {
	target = strings.TrimSpace(target)
	if target == "" || path.IsAbs(target) {
		return "", false
	}
	t := path.Clean(path.Join(path.Dir(p), target))
	if t == "." || t == ".." || strings.HasPrefix(t, "../") || insideGitDir(t) || SensitivePath(t) {
		return "", false
	}
	return t, true
}

func insideGitDir(p string) bool {
	for _, part := range strings.Split(p, "/") {
		if strings.EqualFold(part, ".git") {
			return true
		}
	}
	return false
}

// readAtRev returns a text file of a revision ("" is the index).
func readAtRev(ctx context.Context, repo gitx.Repo, rev, p string) (string, bool) {
	if rev != "" && isLinkAt(ctx, repo, rev, p) {
		fc, err := repo.File(ctx, rev, p)
		if err != nil {
			return "", false
		}
		t, ok := linkTarget(p, fc.Content)
		if !ok || isLinkAt(ctx, repo, rev, t) {
			return "", false
		}
		p = t
	}
	fc, err := repo.File(ctx, rev, p)
	if err != nil || fc.Binary {
		return "", false
	}
	return fc.Content, true
}

func isLinkAt(ctx context.Context, repo gitx.Repo, rev, p string) bool {
	dir := path.Dir(p)
	if dir == "." {
		dir = ""
	}
	entries, err := repo.Tree(ctx, rev, dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.Path == p {
			return e.Type == "link"
		}
	}
	return false
}

// readWorktree returns a text file of the working tree. os.Root keeps every step inside
// the repository, whatever symlinks are on the way.
func readWorktree(dir, p string) (string, bool) {
	if gitx.CheckPath(p) != nil || insideGitDir(p) {
		return "", false
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", false
	}
	defer root.Close()
	fi, err := root.Lstat(p)
	if err != nil {
		return "", false
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		target, err := root.Readlink(p)
		if err != nil {
			return "", false
		}
		t, ok := linkTarget(p, target)
		if !ok {
			return "", false
		}
		p = t
		if fi, err = root.Lstat(p); err != nil {
			return "", false
		}
	}
	if !fi.Mode().IsRegular() {
		return "", false
	}
	f, err := root.Open(p)
	if err != nil {
		return "", false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, docReadMax))
	if err != nil || strings.IndexByte(string(b), 0) >= 0 {
		return "", false
	}
	return string(b), true
}

var (
	htmlComment = regexp.MustCompile(`(?s)<!--.*?-->`)
	pictureLine = regexp.MustCompile(`^\s*(\[?!\[|<img\b|<picture\b|</picture>|<source\b|<p\b[^>]*>\s*$|</p>|<div\b[^>]*>\s*$|</div>|<a\b[^>]*>\s*$|</a>|<br\s*/?>)`)
	blankRuns   = regexp.MustCompile(`\n{3,}`)
)

// trimReadme drops badges, pictures and comments: they cost budget and tell a reviewer nothing.
func trimReadme(s string) string {
	s = htmlComment.ReplaceAllString(s, "")
	var keep []string
	for _, l := range strings.Split(s, "\n") {
		if !pictureLine.MatchString(l) {
			keep = append(keep, strings.TrimRight(l, " \t\r"))
		}
	}
	return blankRuns.ReplaceAllString(strings.Join(keep, "\n"), "\n\n")
}

var docTags = strings.NewReplacer("</doc>", "< /doc>", "<doc ", "< doc ", "</project-docs>", "< /project-docs>",
	"<project-docs>", "< project-docs>", "<diff>", "< diff>", "</diff>", "< /diff>")

// writeDocs adds the documents to a prompt.
func writeDocs(b *strings.Builder, docs []Doc) {
	open := false
	for _, d := range docs {
		if d.text == "" {
			continue
		}
		if !open {
			b.WriteString("\nProject documents (background and rules of the project, see above):\n<project-docs>\n")
			open = true
		}
		status := "as it was before this change"
		if d.Unverified {
			status = "UNVERIFIED: added by the change under review"
		}
		b.WriteString("<doc path=\"" + d.Path + "\" status=\"" + status + "\">\n")
		b.WriteString(docTags.Replace(d.text))
		if d.Truncated {
			b.WriteString("\n[... cut here]")
		}
		b.WriteString("\n</doc>\n")
	}
	if open {
		b.WriteString("</project-docs>\n")
	}
}
