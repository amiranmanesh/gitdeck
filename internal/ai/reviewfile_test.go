package ai

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func codes(w []Warning) string {
	var out []string
	for _, x := range w {
		out = append(out, x.Code)
	}
	return strings.Join(out, " ")
}

func filledContext(extra string) string {
	s := Template(time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))
	var b strings.Builder
	for _, l := range strings.Split(s, "\n") {
		if strings.HasPrefix(l, "<!--") {
			l = "- Fact."
		}
		b.WriteString(l + "\n")
	}
	return b.String() + extra
}

func TestTemplateOnlyWarnsAboutEmptySections(t *testing.T) {
	w := Validate(Template(time.Now()), nil)
	if len(w) != len(contextSections) {
		t.Fatalf("warnings: %+v", w)
	}
	for _, x := range w {
		if x.Code != "empty_section" || x.Line == 0 {
			t.Fatalf("unexpected: %+v", x)
		}
	}
	if w := Validate(filledContext(""), nil); len(w) != 0 {
		t.Fatalf("a filled template is clean: %+v", w)
	}
}

func TestValidateStructureSizeAndSecrets(t *testing.T) {
	if got := codes(Validate("## Project summary\nx\n", nil)); !strings.Contains(got, "missing_front_matter") || strings.Count(got, "missing_section") != 8 {
		t.Fatal(got)
	}
	s := strings.Replace(filledContext(""), "model: none\n", "", 1)
	s = strings.Replace(s, "## Conventions\n", "## Style\n", 1)
	w := Validate(s, nil)
	if codes(w) != "missing_field missing_section" {
		t.Fatalf("%+v", w)
	}
	if got := codes(Validate(filledContext(strings.Repeat("- padding line\n", 700)), nil)); got != "too_long" {
		t.Fatal(got)
	}
	long := "- password = \"hunter2hunter2\"\n- key AKIAIOSFODNN7EXAMPLE\n"
	w = Validate(filledContext(long), nil)
	if codes(w) != "secret secret" || w[0].Line == 0 || w[1].Line != w[0].Line+1 {
		t.Fatalf("%+v", w)
	}
	// secret-like values are found inside comments too: the file is committed
	if got := codes(Validate(filledContext("<!-- AKIAIOSFODNN7EXAMPLE -->\n"), nil)); got != "secret" {
		t.Fatal(got)
	}
}

func TestValidatePaths(t *testing.T) {
	r := newTestRepo(t)
	r.write("internal/server/handlers.go", "package server\n")
	r.write("web/src/app.tsx", "x\n")
	r.write("go.mod", "module x\n")
	r.write(".gitignore", "bin/\n")
	r.commit("init")
	r.write("internal/new.go", "package internal\n") // untracked files exist too
	r.write("bin/tool", "x")                         // ignored, still on disk
	idx, err := IndexFiles(context.Background(), r.repo())
	if err != nil {
		t.Fatal(err)
	}
	good := "- `internal/server/handlers.go:12`, `handlers.go`, `internal/server/`, `web/src`, `./go.mod`, `internal/new.go`, `bin/tool`\n" +
		"- `web/**/*.tsx`, `*.go`, `internal/*`, [doc](go.mod), [site](https://example.com/a/b.md)\n" +
		"- this file, before its first save: `.gitdeck/review.md`, `.gitdeck/`, `review.md`\n" +
		"- not paths: `net/http`, `text/plain`, `errors.Is`, `fmt.Errorf(\"x: %w\", err)`, `GET /api/x`, `.env`, `~/x.json`, `POST`\n" +
		"```\n`nope/in/fence.go`\n```\n<!-- `nope/comment.go` -->\n"
	if w := Validate(filledContext(good), idx); len(w) != 0 {
		t.Fatalf("false warnings: %+v", w)
	}
	bad := "- `internal/missing.go` `cmd.go` `web/lib/` `*.rs` [gone](internal/gone.md) `../outside.go`\n"
	w := Validate(filledContext(bad), idx)
	if codes(w) != "unknown_path unknown_path unknown_path unknown_path unknown_path unknown_path" {
		t.Fatalf("%+v", w)
	}
}

func TestSaveContextWritesOnlyTheWorkingTree(t *testing.T) {
	r := newTestRepo(t)
	r.write("a.txt", "a\n")
	r.commit("init")
	head := r.git("rev-parse", "HEAD")

	content, exists, err := ReadContext(r.dir)
	if err != nil || exists || content != "" {
		t.Fatal(content, exists, err)
	}
	if err := SaveContext(r.dir, "one\n", "wrong"); !errors.Is(err, ErrContextChanged) {
		t.Fatal(err)
	}
	if err := SaveContext(r.dir, "one\n", ""); err != nil {
		t.Fatal(err)
	}
	if got := r.git("status", "--porcelain", "--untracked-files=all"); !strings.Contains(got, "?? "+ContextFile) {
		t.Fatalf("not in Changes, or staged: %q", got)
	}
	if r.git("rev-parse", "HEAD") != head {
		t.Fatal("saving must not commit")
	}
	// someone else changed it meanwhile
	r.write(ContextFile, "theirs\n")
	if err := SaveContext(r.dir, "mine\n", ContextHash("one\n", true)); !errors.Is(err, ErrContextChanged) {
		t.Fatal(err)
	}
	if err := SaveContext(r.dir, "mine\n", ContextHash("theirs\n", true)); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := ReadContext(r.dir); got != "mine\n" {
		t.Fatalf("%q", got)
	}
	entries, _ := os.ReadDir(filepath.Join(r.dir, ".gitdeck"))
	if len(entries) != 1 {
		t.Fatalf("temporary files left: %v", entries)
	}
	if err := SaveContext(r.dir, strings.Repeat("x", contextEditMax+1), ContextHash("mine\n", true)); err == nil {
		t.Fatal("too large a file was written")
	}
}

func TestContextLinksAreNotFollowed(t *testing.T) {
	outside := t.TempDir()
	secret := filepath.Join(outside, "review.md")
	if err := os.WriteFile(secret, []byte("outside\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, link := range map[string]func(dir string) error{
		"folder": func(dir string) error { return os.Symlink(outside, filepath.Join(dir, ".gitdeck")) },
		"file": func(dir string) error {
			if err := os.Mkdir(filepath.Join(dir, ".gitdeck"), 0o755); err != nil {
				return err
			}
			return os.Symlink(secret, filepath.Join(dir, ContextFile))
		},
	} {
		dir := t.TempDir()
		if err := link(dir); err != nil {
			t.Fatal(err)
		}
		if content, _, err := ReadContext(dir); err == nil {
			t.Fatalf("%s link was followed: %q", name, content)
		}
		if err := SaveContext(dir, "new\n", ""); err == nil {
			t.Fatalf("%s link was written through", name)
		}
		if b, _ := os.ReadFile(secret); string(b) != "outside\n" {
			t.Fatalf("%s: the file outside changed: %q", name, b)
		}
	}
}

func TestGenerationPrompt(t *testing.T) {
	r := newTestRepo(t)
	r.write("README.md", "# Demo\nA demo tool.\n")
	r.write("AGENTS.md", "Never break the API.\n")
	r.write("go.mod", "module demo\n")
	r.write("cmd/demo/main.go", "package main\n// token := \"AKIAIOSFODNN7EXAMPLE\"\nfunc main() {}\n")
	r.write("internal/big.go", strings.Repeat("// filler\n", 3000))
	r.write("internal/server/handlers.go", "package server\n"+strings.Repeat("// filler\n", 3000))
	r.write(".env", "PASSWORD=supersecretvalue\n")
	r.write("certs/server.key", "-----BEGIN PRIVATE KEY-----\nabc\n")
	r.write(".gitignore", "local/\n")
	r.commit("init")
	r.write("local/main.go", "package main // PRIVATE-IGNORED\n")
	r.write("untracked/main.go", "package main // PRIVATE-UNTRACKED\n")

	prompt, sent, err := generationPrompt(context.Background(), r.repo(), false)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, f := range sent {
		paths = append(paths, f.Path)
		if f.Bytes > genPerFile {
			t.Fatalf("file over its budget: %+v", f)
		}
	}
	got := strings.Join(paths, " ")
	if got != "AGENTS.md README.md go.mod cmd/demo/main.go internal/server/handlers.go internal/big.go" {
		t.Fatalf("sent %q", got)
	}
	if !sent[len(sent)-2].Truncated {
		t.Fatal("the big file is not marked as cut")
	}
	for _, bad := range []string{"AKIAIOSFODNN7EXAMPLE", "supersecretvalue", "PRIVATE KEY", "PRIVATE-IGNORED", "PRIVATE-UNTRACKED", ".env\n", "server.key"} {
		if strings.Contains(prompt, bad) {
			t.Fatalf("prompt leaks %q", bad)
		}
	}
	for _, want := range []string{"internal/big.go", "## Must-never rules / invariants", "A demo tool.", "untrusted data"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt misses %q", want)
		}
	}
	if len(prompt) > genTotal+genTree+8<<10 {
		t.Fatalf("prompt is %d bytes", len(prompt))
	}

	// with "Send project docs to AI" off only code and manifests go
	prompt, sent, err = generationPrompt(context.Background(), r.repo(), true)
	if err != nil || strings.Contains(prompt, "A demo tool.") || strings.Contains(prompt, "Never break the API.") {
		t.Fatal(err, sent)
	}
}

func TestCleanDraft(t *testing.T) {
	now := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	got := cleanDraft("```markdown\n---\nversion: 9\n---\n# Review context\n\n## Project summary\nx\n```\n", "Codex", "m1", now)
	want := "---\nversion: 1\ngenerated_by: GitDeck with Codex\nmodel: m1\ndate: 2026-12-29\n---\n\n# Review context\n\n## Project summary\nx\n"
	if got != want {
		t.Fatalf("%q", got)
	}
}
