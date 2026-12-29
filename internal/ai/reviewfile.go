package ai

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strings"
	"time"

	"gitdeck/internal/gitx"
)

// The review context file (.gitdeck/review.md) has a fixed shape: YAML front matter and
// the sections below. See docs/review-context.md.

// ContextMaxBytes is the size a review context file should stay under: it is sent with
// every review.
const ContextMaxBytes = 8 << 10

// contextEditMax is the largest file GitDeck reads or writes.
const contextEditMax = 64 << 10

var contextSections = []struct{ name, help string }{
	{"Project summary", "What this project is and who uses it, in two or three sentences."},
	{"Architecture and key modules", "The main parts and what each one does, with their paths in backticks."},
	{"Conventions", "How code is written here: errors, naming, layering, tests next to code, commit style."},
	{"Must-never rules / invariants", "Things a change must never do or break. The most useful section for a reviewer."},
	{"Security-sensitive areas", "Authentication, secrets, input from outside, running commands, file access."},
	{"Public API and compatibility", "What others depend on: endpoints, config keys, file formats, database schema."},
	{"Testing expectations", "What must be tested, and how the tests are run."},
	{"Low-priority or ignored paths", "Generated, vendored or example code that needs little attention."},
	{"Review focus", "What the owner wants a reviewer to look at first."},
}

func frontMatter(generatedBy, model string, now time.Time) string {
	return "---\nversion: 1\ngenerated_by: " + generatedBy + "\nmodel: " + model + "\ndate: " + now.Format("2006-01-02") + "\n---\n"
}

// Template is an empty review context file.
func Template(now time.Time) string {
	var b strings.Builder
	b.WriteString(frontMatter("manual", "none", now))
	b.WriteString("\n# Review context\n")
	for _, s := range contextSections {
		fmt.Fprintf(&b, "\n## %s\n<!-- %s -->\n", s.name, s.help)
	}
	return b.String()
}

// Warning is one thing the validator found.
type Warning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Line    int    `json:"line,omitempty"`
}

var (
	codeToken = regexp.MustCompile("`([^`\n]+)`")
	linkToken = regexp.MustCompile(`\]\(([^)\s]+)\)`)
	lineRef   = regexp.MustCompile(`:\d+(?:[-–]\d+)?$`)
)

var pathExts = map[string]bool{".go": true, ".ts": true, ".tsx": true, ".js": true, ".jsx": true, ".mjs": true, ".cjs": true,
	".json": true, ".yaml": true, ".yml": true, ".toml": true, ".md": true, ".mdx": true, ".sql": true, ".py": true, ".rs": true,
	".swift": true, ".kt": true, ".java": true, ".rb": true, ".php": true, ".cs": true, ".c": true, ".h": true, ".cpp": true,
	".sh": true, ".mod": true, ".css": true, ".scss": true, ".html": true, ".proto": true, ".prisma": true, ".xml": true,
	".gradle": true, ".lock": true, ".svg": true, ".plist": true, ".tf": true, ".vue": true, ".svelte": true}

// FileIndex answers whether a path mentioned in a context file exists.
type FileIndex struct {
	files map[string]bool
	dirs  map[string]bool
	bases map[string]bool
	top   map[string]bool
	root  string
}

// IndexFiles lists the files of a repository for the validator.
func IndexFiles(ctx context.Context, repo gitx.Repo) (*FileIndex, error) {
	files, err := repo.WorkFiles(ctx, true)
	if err != nil {
		return nil, err
	}
	x := &FileIndex{files: map[string]bool{}, dirs: map[string]bool{}, bases: map[string]bool{}, top: map[string]bool{}, root: repo.Path}
	for _, f := range files {
		x.files[f] = true
		x.bases[path.Base(f)] = true
		first, _, _ := strings.Cut(f, "/")
		x.top[first] = true
		for d := path.Dir(f); d != "."; d = path.Dir(d) {
			x.dirs[d] = true
		}
	}
	return x, nil
}

// pathLike decides whether a token in the text is meant to be a path of the repository.
// Package names such as net/http and expressions must not be reported as missing files.
func (x *FileIndex) pathLike(tok string) (string, bool) {
	tok = strings.TrimPrefix(lineRef.ReplaceAllString(strings.TrimRight(tok, ".,;:"), ""), "./")
	if tok == "" || len(tok) > 200 || strings.ContainsAny(tok, " \t(){}=<>\"'|$&;,") || strings.Contains(tok, "://") ||
		strings.HasPrefix(tok, "-") || strings.HasPrefix(tok, "~") || strings.HasPrefix(tok, "/") ||
		strings.HasPrefix(tok, "@") || strings.HasPrefix(tok, "#") || strings.HasPrefix(tok, "...") {
		return "", false
	}
	ext := path.Ext(tok)
	slash := strings.Contains(strings.TrimSuffix(tok, "/"), "/")
	switch {
	case strings.HasSuffix(tok, "/"):
		return tok, true
	case pathExts[ext] && tok != ext: // ".env" or ".ts" alone names a kind of file
		return tok, true
	case slash:
		first, _, _ := strings.Cut(tok, "/")
		return tok, x.top[first]
	}
	return "", false
}

func globRegexp(glob string) *regexp.Regexp {
	q := regexp.QuoteMeta(glob)
	q = strings.ReplaceAll(q, `\*\*/`, `(.*/)?`)
	q = strings.ReplaceAll(q, `\*\*`, `.*`)
	q = strings.ReplaceAll(q, `\*`, `[^/]*`)
	q = strings.ReplaceAll(q, `\?`, `[^/]`)
	return regexp.MustCompile("^" + q + "$")
}

func (x *FileIndex) exists(p string) bool {
	if strings.ContainsAny(p, "*?") {
		re := globRegexp(strings.TrimSuffix(p, "/"))
		anywhere := !strings.Contains(strings.TrimSuffix(p, "/"), "/")
		for _, set := range []map[string]bool{x.files, x.dirs} {
			for f := range set {
				if re.MatchString(f) || (anywhere && re.MatchString(path.Base(f))) {
					return true
				}
			}
		}
		return false
	}
	clean := path.Clean(p)
	// the context file may name itself before it has ever been saved
	if clean == ContextFile || clean == path.Dir(ContextFile) || clean == path.Base(ContextFile) {
		return true
	}
	if x.files[clean] || x.dirs[clean] || (!strings.Contains(p, "/") && x.bases[clean]) {
		return true
	}
	// ignored files and folders (build output, local config) still exist
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return false
	}
	root, err := os.OpenRoot(x.root)
	if err != nil {
		return false
	}
	defer root.Close()
	_, err = root.Lstat(clean)
	return err == nil
}

// Validate reports what is wrong with a context file. index may be nil, then paths are
// not checked.
func Validate(content string, index *FileIndex) []Warning {
	warns := []Warning{}
	add := func(code string, line int, format string, args ...any) {
		if len(warns) < 50 {
			warns = append(warns, Warning{Code: code, Line: line, Message: fmt.Sprintf(format, args...)})
		}
	}
	content = strings.ReplaceAll(content, "\r\n", "\n")
	if len(content) > ContextMaxBytes {
		add("too_long", 0, "The file is %d bytes; keep it under %d. Reviews cut what does not fit.", len(content), ContextMaxBytes)
	}

	lines := strings.Split(content, "\n")
	body := 0
	if lines[0] != "---" {
		add("missing_front_matter", 1, "The file should start with front matter (version, generated_by, model, date).")
	} else {
		meta := map[string]string{}
		for i := 1; i < len(lines); i++ {
			if lines[i] == "---" {
				body = i + 1
				break
			}
			if k, v, ok := strings.Cut(lines[i], ":"); ok {
				meta[strings.TrimSpace(k)] = strings.TrimSpace(v)
			}
		}
		if body == 0 {
			add("missing_front_matter", 1, "The front matter is not closed with ---.")
		} else {
			for _, k := range []string{"version", "generated_by", "model", "date"} {
				if meta[k] == "" {
					add("missing_field", 1, "The front matter has no %q.", k)
				}
			}
		}
	}

	// hide comments, keeping the line numbers
	text := htmlComment.ReplaceAllStringFunc(strings.Join(lines[body:], "\n"), func(c string) string {
		return strings.Repeat("\n", strings.Count(c, "\n"))
	})
	found := map[string]int{} // section -> heading line
	filled := map[string]bool{}
	section, fence := "", false
	for i, l := range strings.Split(text, "\n") {
		n := body + i + 1
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "```") {
			fence = !fence
		}
		if !fence && strings.HasPrefix(l, "## ") {
			section = strings.ToLower(strings.TrimSpace(l[3:]))
			found[section] = n
			continue
		}
		if t != "" {
			filled[section] = true
		}
		if fence || index == nil {
			continue
		}
		var toks []string
		for _, m := range codeToken.FindAllStringSubmatch(l, -1) {
			toks = append(toks, m[1])
		}
		for _, m := range linkToken.FindAllStringSubmatch(l, -1) {
			toks = append(toks, m[1])
		}
		for _, tok := range toks {
			if p, ok := index.pathLike(tok); ok && !index.exists(p) {
				add("unknown_path", n, "`%s` is not in this repository.", p)
			}
		}
	}
	for _, s := range contextSections {
		key := strings.ToLower(s.name)
		if n, ok := found[key]; !ok {
			add("missing_section", 0, "The section %q is missing.", s.name)
		} else if !filled[key] {
			add("empty_section", n, "%q is empty.", s.name)
		}
	}
	// the whole text, so that a value on the line after its key is seen too
	masked := redactLines(lines, proseText)
	for i, l := range lines {
		if masked[i] != l || Redact(l) != l {
			add("secret", i+1, "This looks like a secret. Remove it: the file is committed and sent with every review.")
		}
	}
	return warns
}

// ---- reading and saving ------------------------------------------------------

// ErrContextChanged means the file on disk is not the one the editor started from.
var ErrContextChanged = errors.New("the file changed on disk since it was opened")

// ContextHash identifies a version of the file; "" means there is no file.
func ContextHash(content string, exists bool) string {
	if !exists {
		return ""
	}
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

// contextRoot opens the repository and refuses a .gitdeck or review.md that is a link or
// something else than a folder and a file, so nothing outside can be read or written.
func contextRoot(dir string) (*os.Root, bool, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, false, err
	}
	for _, p := range []string{path.Dir(ContextFile), ContextFile} {
		fi, err := root.Lstat(p)
		if errors.Is(err, fs.ErrNotExist) {
			return root, false, nil
		}
		if err == nil {
			if p == ContextFile && !fi.Mode().IsRegular() {
				err = fmt.Errorf("%s is not a normal file, GitDeck leaves it alone", p)
			} else if p != ContextFile && !fi.IsDir() {
				err = fmt.Errorf("%s is not a normal folder, GitDeck leaves it alone", p)
			}
		}
		if err != nil {
			root.Close()
			return nil, false, err
		}
	}
	return root, true, nil
}

// ReadContext returns the context file of the working tree.
func ReadContext(dir string) (content string, exists bool, err error) {
	root, exists, err := contextRoot(dir)
	if err != nil {
		return "", false, err
	}
	defer root.Close()
	if !exists {
		return "", false, nil
	}
	f, err := root.Open(ContextFile)
	if err != nil {
		return "", false, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, contextEditMax+1))
	if err != nil {
		return "", false, err
	}
	if len(b) > contextEditMax {
		return "", false, fmt.Errorf("%s is larger than %d KB", ContextFile, contextEditMax>>10)
	}
	return string(b), true, nil
}

// SaveContext writes the context file into the working tree. It never stages or commits.
// baseHash is the version the editor started from.
func SaveContext(dir, content, baseHash string) error {
	if len(content) > contextEditMax {
		return fmt.Errorf("the file is larger than %d KB", contextEditMax>>10)
	}
	old, exists, err := ReadContext(dir)
	if err != nil {
		return err
	}
	if ContextHash(old, exists) != baseHash {
		return ErrContextChanged
	}
	root, _, err := contextRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.Mkdir(path.Dir(ContextFile), 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	rnd := make([]byte, 6)
	if _, err := rand.Read(rnd); err != nil {
		return err
	}
	tmp := ContextFile + "." + hex.EncodeToString(rnd) + ".tmp"
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, werr := f.WriteString(content)
	cerr := f.Close()
	if err := errors.Join(werr, cerr); err != nil {
		_ = root.Remove(tmp)
		return err
	}
	if err := root.Rename(tmp, ContextFile); err != nil {
		_ = root.Remove(tmp)
		return err
	}
	return nil
}
