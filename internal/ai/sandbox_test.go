package ai

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func flagValue(args []string, flag string) []string {
	var out []string
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			out = append(out, args[i+1])
		}
	}
	return out
}

func TestClaudeRunIsLockedDown(t *testing.T) {
	args := claudeArgs("haiku", "low")
	if got := flagValue(args, "--tools"); len(got) != 1 || got[0] != "" {
		t.Errorf("tools must be disabled, got %q", got)
	}
	if got := flagValue(args, "--settings"); len(got) != 1 || !strings.Contains(got[0], `"blockReadsOutsideWorkingDirectories":true`) {
		t.Errorf("outside reads must be blocked, got %q", got)
	}
	if !slices.Contains(args, "--strict-mcp-config") {
		t.Error("MCP servers must be off")
	}
	if !slices.Contains(cleanEnv("/usr/bin/true"), "CLAUDE_CODE_DISABLE_FILE_MENTIONS=1") {
		t.Error("@file mentions must be disabled")
	}
}

func TestCodexRunIsLockedDown(t *testing.T) {
	args := codexArgs("/work", "/out.txt", "m1", "low")
	if slices.Contains(args, "--sandbox") {
		t.Error("--sandbox read-only lets Codex read every file of the user")
	}
	for _, f := range []string{"--strict-config", "--ignore-user-config", "--ignore-rules", "--ephemeral"} {
		if !slices.Contains(args, f) {
			t.Errorf("missing %s", f)
		}
	}
	for _, f := range []string{"shell_tool", "unified_exec", "hooks", "apps", "plugins", "multi_agent", "view_image"} {
		if !slices.Contains(flagValue(args, "--disable"), f) {
			t.Errorf("%s must be disabled", f)
		}
	}
	conf := strings.Join(flagValue(args, "-c"), "\n")
	for _, want := range []string{`default_permissions="gitdeck"`, `":workspace_roots"="read"`, `"/tmp"="deny"`, `":tmpdir"="deny"`, "project_doc_max_bytes=0"} {
		if !strings.Contains(conf, want) {
			t.Errorf("config is missing %s", want)
		}
	}
	if strings.Contains(conf, `"write"`) || strings.Contains(conf, `":root"`) {
		t.Errorf("sandbox grants too much: %s", conf)
	}
}

func TestMentionGuard(t *testing.T) {
	in := "see @/etc/passwd and @~/x, mail a@b.c"
	g := guardMentions(in)
	if strings.Contains(g, "@/") || strings.Contains(g, "@~") {
		t.Errorf("mention not broken: %q", g)
	}
	if unguardMentions(g) != in {
		t.Errorf("round trip changed the text: %q", unguardMentions(g))
	}
}

func TestCodexConfigModel(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	if codexConfigModel() != "" {
		t.Error("no config file")
	}
	write := func(s string) {
		if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for conf, want := range map[string]string{
		"model = \"gpt-x\" # mine\n[profiles.a]\nmodel = \"other\"\n": "gpt-x",
		"model_provider = \"x\"\nmodel='y.1'\n":                       "y.1",
		"[profiles.a]\nmodel = \"other\"\n":                           "",
		"model = \"--dangerously-bypass\"\n":                          "",
	} {
		write(conf)
		if got := codexConfigModel(); got != want {
			t.Errorf("%q: got %q, want %q", conf, got, want)
		}
	}
}
