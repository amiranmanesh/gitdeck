package ai

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func acpAgent(t *testing.T, id string) (Agent, string) {
	t.Helper()
	script, err := filepath.Abs("../../tests/fixtures/fake-acp.py")
	if err != nil {
		t.Fatal(err)
	}
	state := t.TempDir()
	return Agent{ID: id, Name: "Fake Agent", Command: []string{script, "--state", state}}, state
}

func acpService(t *testing.T, a *Agent) *Service {
	t.Helper()
	dir := t.TempDir()
	none := filepath.Join(dir, "none")
	s, err := New(filepath.Join(dir, "work"), func() Settings {
		return Settings{ClaudePath: none, CodexPath: none, Agents: []Agent{*a}}
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestACPCheckSignInAndRun(t *testing.T) {
	fakeEnv(t)
	a, state := acpAgent(t, "antigravity")
	s := acpService(t, &a)
	ctx := context.Background()
	_ = os.WriteFile(filepath.Join(state, "signed-out"), nil, 0o644)

	a = s.CheckAgent(ctx, a)
	if a.Ready || !strings.Contains(a.Hint, "agy login") {
		t.Fatalf("signed out: %+v", a)
	}
	a, err := s.LoginAgent(ctx, a)
	if err != nil || !a.Ready || a.Hint != "" || a.Version != "7.7.7" {
		t.Fatalf("sign in: %+v %v", a, err)
	}
	if !slices.Equal(a.Models, []Model{{"gemini-fake", "Gemini Fake"}, {"gemini-fake-pro", "Gemini Fake Pro"}}) {
		t.Fatalf("models: %+v", a.Models)
	}

	ps := s.Providers(ctx, false)
	if len(ps) != 3 || !ps[2].ACP || !ps[2].LoggedIn || !ps[2].CanLogin || len(ps[2].Models) != 3 {
		t.Fatalf("providers: %+v", ps)
	}

	repo := gitRepo(t)
	os.WriteFile(filepath.Join(repo.Path, "a.txt"), []byte("one\ntwo\n"), 0o644)
	res, err := s.Run(ctx, Request{Repo: repo, Task: TaskCommitMessage, Provider: "antigravity", Model: "gemini-fake-pro"})
	if err != nil {
		t.Fatal(err)
	}
	// chosen model, low thinking, a mode that asks, the permission refused, no commentary
	if res.Text != "docs: written over acp (gemini-fake-pro, low, default, no)" {
		t.Fatalf("text: %q", res.Text)
	}
	// Auto picks the agent when Claude Code and Codex are missing
	if res, err = s.Run(ctx, Request{Repo: repo, Task: TaskReview, Mode: ModeBrief}); err != nil || res.ProviderID != "antigravity" || res.Risk != "low" {
		t.Fatalf("auto: %+v %v", res, err)
	}
}

func TestACPFailures(t *testing.T) {
	fakeEnv(t)
	ctx := context.Background()
	a, _ := acpAgent(t, "acp-1234")
	a.Ready = true
	s := acpService(t, &a)
	repo := gitRepo(t)
	os.WriteFile(filepath.Join(repo.Path, "ROGUEPLEASE.txt"), []byte("x\n"), 0o644)
	var e *Error
	if _, err := s.Run(ctx, Request{Repo: repo, Task: TaskCommitMessage, Provider: a.ID}); !errors.As(err, &e) || !strings.Contains(e.Msg, "without asking") {
		t.Fatalf("a tool used without asking must stop the run: %v", err)
	}
	os.WriteFile(filepath.Join(repo.Path, "ROGUEPLEASEREAD.txt"), []byte("x\n"), 0o644)
	if _, err := s.Run(ctx, Request{Repo: repo, Task: TaskReview, Mode: ModeBrief, Provider: a.ID}); !errors.As(err, &e) || !strings.Contains(e.Msg, "(read) without asking") {
		t.Fatalf("reading a file without asking must stop the run: %v", err)
	}
	if _, err := s.LoginAgent(ctx, a); !errors.As(err, &e) || e.Code != CodeBadRequest {
		t.Fatalf("custom agents have no in-app sign-in: %v", err)
	}
	quits := s.CheckAgent(ctx, Agent{ID: "x", Name: "Old tool", Command: []string{"/bin/sh", "-c", "echo 'unknown option --acp' >&2; exit 1"}})
	if quits.Ready || !strings.Contains(quits.Hint, "unknown option --acp") {
		t.Fatalf("quits: %+v", quits)
	}
	if gone := s.CheckAgent(ctx, Agent{ID: "x", Name: "Gone", Command: []string{"/nope/agent"}}); gone.Ready || !strings.Contains(gone.Hint, "not found") {
		t.Fatalf("gone: %+v", gone)
	}
}

func TestSplitCommand(t *testing.T) {
	got, err := SplitCommand(`"/Applications/My Agent.app/run"  acp --name 'a b' ""`)
	if err != nil || !slices.Equal(got, []string{"/Applications/My Agent.app/run", "acp", "--name", "a b", ""}) {
		t.Fatalf("%q %v", got, err)
	}
	for _, bad := range []string{"", "  ", `run "x`, `""`} {
		if got, err := SplitCommand(bad); err == nil {
			t.Errorf("%q accepted: %q", bad, got)
		}
	}
}
