package ai

import (
	"strings"
	"testing"
)

func TestSensitivePath(t *testing.T) {
	yes := []string{".env", "app/.env.local", "id_rsa", "certs/server.pem", "a/b/secrets.yaml", "credentials.json", ".npmrc", "x.p12"}
	no := []string{".env.example", "main.go", "id_rsa.pub", "README.md", "src/keyboard.ts", "env.go"}
	for _, p := range yes {
		if !SensitivePath(p) {
			t.Errorf("%s should be sensitive", p)
		}
	}
	for _, p := range no {
		if SensitivePath(p) {
			t.Errorf("%s should not be sensitive", p)
		}
	}
}

func TestRedact(t *testing.T) {
	in := "+aws = AKIAABCDEFGHIJKLMNOP\n+tok = ghp_" + strings.Repeat("a", 36) + "\n+password = \"hunter2hunter2\"\n+url = postgres://bob:s3cretpass@db/x\n+key: sk-" + strings.Repeat("Z", 30) + "\n-----BEGIN RSA PRIVATE KEY-----\nMIIabc\n-----END RSA PRIVATE KEY-----\n+keep = 1"
	out := Redact(in)
	for _, leak := range []string{"AKIAABCDEFGHIJKLMNOP", "ghp_aaaa", "hunter2hunter2", "s3cretpass", "sk-ZZZ", "MIIabc"} {
		if strings.Contains(out, leak) {
			t.Errorf("leaked %q in %q", leak, out)
		}
	}
	if !strings.Contains(out, "+keep = 1") {
		t.Errorf("over-redacted: %q", out)
	}
}
