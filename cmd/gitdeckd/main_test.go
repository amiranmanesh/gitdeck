package main

import (
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestVersionFlags(t *testing.T) {
	for _, a := range []string{"--version", "-version", "-v"} {
		if !isVersionFlag(a) {
			t.Errorf("%s should be a version flag", a)
		}
	}
	for _, a := range []string{"serve", "version", "--port", ""} {
		if isVersionFlag(a) {
			t.Errorf("%q should not be a version flag", a)
		}
	}
	old := version
	defer func() { version = old }()
	version = "0.1.0"
	if got := versionLine(); got != "gitdeckd 0.1.0" {
		t.Errorf("versionLine = %q", got)
	}
}

func TestPortPrecedence(t *testing.T) {
	home := t.TempDir()
	load := func(args ...string) (int, error) {
		cfg, _, err := loadConfig(flag.NewFlagSet("t", flag.ContinueOnError), append([]string{"--home", home}, args...))
		if err != nil {
			return 0, err
		}
		return cfg.Port, nil
	}
	if p, err := load(); err != nil || p != 47823 {
		t.Fatalf("default: %d, %v", p, err)
	}
	t.Setenv("GITDECK_PORT", "47931")
	if p, err := load(); err != nil || p != 47931 {
		t.Fatalf("env: %d, %v", p, err)
	}
	if p, err := load("--port", "47932"); err != nil || p != 47932 {
		t.Fatalf("flag must beat env: %d, %v", p, err)
	}
	t.Setenv("GITDECK_PORT", "nope")
	if _, err := load(); err == nil {
		t.Fatal("a bad GITDECK_PORT must be an error")
	}
}

func TestHomeFromEnv(t *testing.T) {
	home := t.TempDir()
	t.Setenv("GITDECK_HOME", home)
	_, h, err := loadConfig(flag.NewFlagSet("t", flag.ContinueOnError), nil)
	if err != nil || h != home {
		t.Fatalf("home = %q, %v; want %q", h, err, home)
	}
}

func repoFile(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A plain "go build", the Makefile, the UI package and the changelog name the same release.
func TestOneVersionEverywhere(t *testing.T) {
	const want = "0.1.0"
	if version != want {
		t.Errorf("daemon default version = %q, want %q", version, want)
	}
	for name, re := range map[string]string{
		"Makefile":         `(?m)^VERSION\s+\?=\s+(\S+)$`,
		"web/package.json": `"version": "([^"]+)"`,
		"CHANGELOG.md":     `(?m)^## \[([^\]]+)\]`,
	} {
		m := regexp.MustCompile(re).FindStringSubmatch(repoFile(t, name))
		if m == nil || m[1] != want {
			t.Errorf("%s: version %q, want %q", name, m, want)
		}
	}
}

// Spotlight indexes every GitDeck.app it sees, except under a *.noindex folder.
func TestBuildOutputIsHiddenFromSpotlight(t *testing.T) {
	mk := repoFile(t, "Makefile")
	if !regexp.MustCompile(`(?m)^BUILD\s+:=\s+\S+\.noindex$`).MatchString(mk) {
		t.Error("Makefile: BUILD is not a .noindex folder")
	}
	for _, v := range []string{"DAEMON", "APP", "UNI", "DIST"} {
		if !regexp.MustCompile(`(?m)^` + v + `\s+:=\s+\$\(BUILD\)/`).MatchString(mk) {
			t.Errorf("Makefile: %s is not under $(BUILD)", v)
		}
	}
	if !strings.Contains(repoFile(t, ".gitignore"), "\n/build.noindex/\n") {
		t.Error(".gitignore: /build.noindex/ is missing")
	}
	old := regexp.MustCompile(`(?:^|[^.\w])build/(?:dist|gitdeckd|GitDeck\.app)`)
	for _, name := range []string{".github/workflows/release.yml", "README.md", "README.fa.md"} {
		if m := old.FindString(repoFile(t, name)); m != "" {
			t.Errorf("%s still names the old output folder: %q", name, m)
		}
	}
}
