package main

import "testing"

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
