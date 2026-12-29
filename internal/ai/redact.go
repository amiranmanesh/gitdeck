// Package ai asks the Claude Code and Codex command line tools that are already
// installed and signed in on this Mac to summarise changes. No API keys are
// involved: the CLIs use their own logins.
package ai

import (
	"path"
	"regexp"
	"strings"
)

// SensitivePath reports whether a file name suggests secrets, in which case its
// content is never sent to a model (only the name and the line counts are).
func SensitivePath(p string) bool {
	base := strings.ToLower(path.Base(p))
	switch {
	case strings.HasPrefix(base, ".env"):
		for _, ok := range []string{".example", ".sample", ".template", ".dist", ".defaults"} {
			if strings.HasSuffix(base, ok) {
				return false
			}
		}
		return true
	case strings.HasPrefix(base, "id_rsa"), strings.HasPrefix(base, "id_ed25519"), strings.HasPrefix(base, "id_ecdsa"), strings.HasPrefix(base, "id_dsa"):
		return !strings.HasSuffix(base, ".pub")
	case strings.HasPrefix(base, "secrets."), strings.HasPrefix(base, "secret."), strings.HasPrefix(base, "credentials"):
		return true
	}
	switch path.Ext(base) {
	case ".pem", ".key", ".p12", ".pfx", ".keystore", ".jks", ".kdbx", ".gpg", ".asc":
		return true
	}
	switch base {
	case ".npmrc", ".netrc", ".pgpass", ".htpasswd", "token", "tokens.json":
		return true
	}
	return false
}

var redactors = []struct {
	re   *regexp.Regexp
	with string
}{
	{regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?(-----END [A-Z ]*PRIVATE KEY-----|$)`), "[REDACTED PRIVATE KEY]"},
	{regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`), "[REDACTED AWS KEY]"},
	{regexp.MustCompile(`\b(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{30,}\b`), "[REDACTED GITHUB TOKEN]"},
	{regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{40,}\b`), "[REDACTED GITHUB TOKEN]"},
	{regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{20,}\b`), "[REDACTED API KEY]"},
	{regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9-]{10,}\b`), "[REDACTED SLACK TOKEN]"},
	{regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{5,}\b`), "[REDACTED JWT]"},
	{regexp.MustCompile(`(?i)((?:password|passwd|secret|api[_-]?key|access[_-]?token|auth[_-]?token)["']?\s*[:=]\s*["'])([^"'\s]{8,})(["'])`), "${1}[REDACTED]${3}"},
	{regexp.MustCompile(`(?i)(://[^/\s:@]+:)([^/\s@]{4,})(@)`), "${1}[REDACTED]${3}"},
}

// Redact masks well-known secret shapes in text that is about to leave the machine.
func Redact(s string) string {
	for _, r := range redactors {
		s = r.re.ReplaceAllString(s, r.with)
	}
	return s
}
