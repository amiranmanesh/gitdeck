package main

import (
	"flag"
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
