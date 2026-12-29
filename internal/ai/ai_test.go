package ai

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gitdeck/internal/gitx"
)

const fakeClaude = `#!/bin/sh
case "$1" in
  --version) echo "9.9.9 (Fake)"; exit 0;;
  auth) echo '{"loggedIn":true,"authMethod":"claude.ai","email":"secret@example.com"}'; exit 0;;
esac
cat > "$FAKE_DIR/claude.prompt"
echo "$@" > "$FAKE_DIR/claude.args"
echo "KEY=$ANTHROPIC_API_KEY MENTIONS_OFF=$CLAUDE_CODE_DISABLE_FILE_MENTIONS" > "$FAKE_DIR/claude.env"
if [ -f "$FAKE_DIR/claude.fail" ]; then echo '{"result":"boom","is_error":true}'; exit 1; fi
if [ -f "$FAKE_DIR/claude.sleep" ]; then sleep 30; fi
if grep -q "RISK:" "$FAKE_DIR/claude.prompt"; then
  printf '%s' '{"result":"RISK: medium\n## What happened\nSomething.","is_error":false}'
else
  printf '%s' '{"result":"` + "```" + `\nfeat: add thing\n\nbody line\n` + "```" + `","is_error":false}'
fi
`

const fakeCodex = `#!/bin/sh
case "$1" in
  --version) echo "codex-cli 1.2.3"; exit 0;;
  login) echo "Logged in using ChatGPT"; exit 0;;
esac
out=""
prev=""
for a in "$@"; do
  if [ "$prev" = "-o" ]; then out="$a"; fi
  prev="$a"
done
cat > "$FAKE_DIR/codex.prompt"
echo "$@" > "$FAKE_DIR/codex.args"
printf 'fix: from codex' > "$out"
`

func fakeEnv(t *testing.T) (dir string, svc *Service) {
	t.Helper()
	dir = t.TempDir()
	for name, body := range map[string]string{"claude": fakeClaude, "codex": fakeCodex} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("FAKE_DIR", dir)
	t.Setenv("ANTHROPIC_API_KEY", "must-not-reach-the-cli")
	t.Setenv("CODEX_HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_AUTHOR_NAME", "T")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@e.x")
	t.Setenv("GIT_COMMITTER_NAME", "T")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@e.x")
	st := Settings{ClaudePath: filepath.Join(dir, "claude"), CodexPath: filepath.Join(dir, "codex"), Lang: "en", Style: "auto"}
	s, err := New(filepath.Join(dir, "work"), func() Settings { return st })
	if err != nil {
		t.Fatal(err)
	}
	return dir, s
}

func gitRepo(t *testing.T) gitx.Repo {
	t.Helper()
	d := t.TempDir()
	run := func(args ...string) {
		c := exec.Command("git", args...)
		c.Dir = d
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	run("init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(d, "a.txt"), []byte("one\n"), 0o644)
	run("add", ".")
	run("commit", "-q", "-m", "init")
	return gitx.Open(d)
}

func TestProvidersAndCommitMessage(t *testing.T) {
	dir, s := fakeEnv(t)
	ps := s.Providers(context.Background(), true)
	if len(ps) != 2 || !ps[0].LoggedIn || !ps[1].LoggedIn || ps[0].Version != "9.9.9" || ps[1].Version != "1.2.3" {
		t.Fatalf("providers: %+v", ps)
	}
	repo := gitRepo(t)
	os.WriteFile(filepath.Join(repo.Path, "a.txt"), []byte("one\ntwo\n"), 0o644)
	os.WriteFile(filepath.Join(repo.Path, ".env"), []byte("TOKEN=supersecretvalue1\n"), 0o644)
	os.WriteFile(filepath.Join(repo.Path, "k.go"), []byte("var k = \"AKIAABCDEFGHIJKLMNOP\"\n"), 0o644)

	res, err := s.Run(context.Background(), Request{Repo: repo, Task: TaskCommitMessage, Provider: "claude", Model: "haiku"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "feat: add thing\n\nbody line" || res.Provider != "Claude Code" || res.Model != "haiku" {
		t.Fatalf("result: %+v", res)
	}
	prompt, _ := os.ReadFile(filepath.Join(dir, "claude.prompt"))
	for _, leak := range []string{"supersecretvalue1", "AKIAABCDEFGHIJKLMNOP"} {
		if strings.Contains(string(prompt), leak) {
			t.Fatalf("prompt leaks %q", leak)
		}
	}
	if !strings.Contains(string(prompt), "a.txt") || !strings.Contains(string(prompt), ".env: content withheld") {
		t.Fatalf("prompt missing pieces:\n%s", prompt)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "claude.args"))
	for _, want := range []string{"-p", "--tools", "--model haiku", "--effort low", "--no-session-persistence"} {
		if !strings.Contains(string(args), want) {
			t.Fatalf("args %q lack %q", args, want)
		}
	}
	env, _ := os.ReadFile(filepath.Join(dir, "claude.env"))
	if strings.TrimSpace(string(env)) != "KEY= MENTIONS_OFF=1" {
		t.Fatalf("API key leaked into the CLI env: %s", env)
	}

	// codex path
	res, err = s.Run(context.Background(), Request{Repo: repo, Task: TaskCommitMessage, Provider: "codex"})
	if err != nil || res.Text != "fix: from codex" || res.ProviderID != "codex" {
		t.Fatalf("codex: %v %+v", err, res)
	}
	cargs, _ := os.ReadFile(filepath.Join(dir, "codex.args"))
	if !strings.Contains(string(cargs), "--ignore-user-config") || strings.Contains(string(cargs), " -m ") {
		t.Fatalf("codex args: %s", cargs)
	}
}

func TestReviewCommitCachesAndParsesRisk(t *testing.T) {
	_, s := fakeEnv(t)
	repo := gitRepo(t)
	head := repo.HeadOID(context.Background())
	r1, err := s.Run(context.Background(), Request{Repo: repo, Task: TaskReview, Mode: ModeBrief, Target: head, Provider: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	if r1.Risk != "medium" || !strings.HasPrefix(r1.Text, "## What happened") || r1.Cached {
		t.Fatalf("r1: %+v", r1)
	}
	r2, _ := s.Run(context.Background(), Request{Repo: repo, Task: TaskReview, Mode: ModeBrief, Target: head, Provider: "claude"})
	if r2 == nil || !r2.Cached {
		t.Fatalf("expected cache hit: %+v", r2)
	}
	r3, _ := s.Run(context.Background(), Request{Repo: repo, Task: TaskReview, Mode: ModeBrief, Target: head, Provider: "claude", Refresh: true})
	if r3 == nil || r3.Cached {
		t.Fatalf("refresh must bypass cache: %+v", r3)
	}
}

func TestErrors(t *testing.T) {
	dir, s := fakeEnv(t)
	repo := gitRepo(t)
	_, err := s.Run(context.Background(), Request{Repo: repo, Task: TaskCommitMessage, Provider: "claude"})
	var e *Error
	if !errors.As(err, &e) || e.Code != CodeNoChanges {
		t.Fatalf("want no_changes, got %v", err)
	}
	os.WriteFile(filepath.Join(repo.Path, "a.txt"), []byte("x\n"), 0o644)
	if _, err = s.Run(context.Background(), Request{Repo: repo, Task: TaskCommitMessage, Provider: "claude", Model: "--evil"}); !errors.As(err, &e) || e.Code != CodeBadRequest {
		t.Fatalf("bad model: %v", err)
	}
	os.WriteFile(filepath.Join(dir, "claude.fail"), nil, 0o644)
	if _, err = s.Run(context.Background(), Request{Repo: repo, Task: TaskCommitMessage, Provider: "claude"}); !errors.As(err, &e) || e.Code != CodeFailed || !strings.Contains(e.Msg, "boom") {
		t.Fatalf("failure: %v", err)
	}
	// missing CLI
	st := Settings{ClaudePath: filepath.Join(dir, "nope"), CodexPath: filepath.Join(dir, "nope2")}
	s2, _ := New(filepath.Join(dir, "w2"), func() Settings { return st })
	t.Setenv("PATH", "/usr/bin:/bin")
	if _, err = s2.Run(context.Background(), Request{Repo: repo, Task: TaskCommitMessage}); !errors.As(err, &e) || e.Code != CodeUnavailable || e.Hint == "" {
		t.Fatalf("unavailable: %v", err)
	}
}

func TestCancelKillsCLI(t *testing.T) {
	dir, s := fakeEnv(t)
	repo := gitRepo(t)
	os.WriteFile(filepath.Join(repo.Path, "a.txt"), []byte("y\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "claude.sleep"), nil, 0o644)
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(600 * time.Millisecond); cancel() }()
	t0 := time.Now()
	_, err := s.Run(ctx, Request{Repo: repo, Task: TaskCommitMessage, Provider: "claude"})
	if !errors.Is(err, context.Canceled) || time.Since(t0) > 10*time.Second {
		t.Fatalf("cancel: %v after %v", err, time.Since(t0))
	}
}

func TestBuildPromptBudget(t *testing.T) {
	big := "diff --git a/big.txt b/big.txt\nnew file mode 100644\n--- /dev/null\n+++ b/big.txt\n@@ -0,0 +1,9000 @@\n" + strings.Repeat("+line of text here\n", 9000)
	m := &gitx.Material{Source: "working tree", Files: gitx.SplitPatch(big + "diff --git a/small.go b/small.go\n--- a/small.go\n+++ b/small.go\n@@ -1 +1 @@\n-a\n+b\n" +
		"diff --git a/package-lock.json b/package-lock.json\n--- a/package-lock.json\n+++ b/package-lock.json\n@@ -1 +1 @@\n-x\n+y\n")}
	b := BuildPrompt(PromptInput{Task: TaskReview, Mode: ModeBrief, Lang: "fa", Material: m})
	if len(b.Prompt) > 80<<10 {
		t.Fatalf("prompt too large: %d", len(b.Prompt))
	}
	if !b.Truncated || b.FilesTotal != 3 || b.FilesShown != 2 || len(b.Skipped) != 1 {
		t.Fatalf("built: %+v", b)
	}
	if !strings.Contains(b.Prompt, "Persian") || !strings.Contains(b.Prompt, "+b\n") || strings.Contains(b.Prompt, "-x\n") {
		t.Fatal("prompt content wrong")
	}
}

func TestParseRiskAndCleanMessage(t *testing.T) {
	if r, b := ParseRisk("RISK: High\n\n## A\nx"); r != "high" || b != "## A\nx" {
		t.Fatalf("%q %q", r, b)
	}
	if r, b := ParseRisk("**RISK: low**\nrest"); r != "low" || b != "rest" {
		t.Fatalf("%q %q", r, b)
	}
	if r, _ := ParseRisk("no risk line"); r != "" {
		t.Fatal("should be empty")
	}
	if got := CleanMessage("\"fix: x\"  \n"); got != "fix: x" {
		t.Fatalf("%q", got)
	}
}

func TestErrText(t *testing.T) {
	log := "WARN something\nERROR: The 'x' model is not supported.\nhook: done\nERROR: The 'x' model is not supported.\n"
	if got := errText(log, 600); got != "The 'x' model is not supported." {
		t.Fatalf("errText = %q", got)
	}
	if got := errText("plain failure", 600); got != "plain failure" {
		t.Fatalf("errText plain = %q", got)
	}
}
