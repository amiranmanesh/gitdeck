package ai

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"gitdeck/internal/gitx"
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

// Every name QA sent through the three AI paths, plus the variants of the rule.
func TestSecretFileNames(t *testing.T) {
	for _, tc := range []struct {
		path   string
		secret bool
	}{
		{".env", true}, {".env.local", true}, {"sub/.env.production", true}, {".ENV", true},
		{"prod.env", true}, {"config/app.env", true}, {"docker.env", true}, {"PROD.ENV", true},
		{"prod.env.bak", true}, {"app.env~", true}, {"config/db.env.old", true}, {"myenv", true},
		{"certs/server.pem", true}, {"deploy/server.key", true}, {"server.pem.bak", true}, {"server.key.old", true},
		{"tls.key.2024", true}, {"cert.pem~", true}, {"id_rsa", true}, {"keys/id_ed25519", true}, {"id_rsa.bak", true},
		{"id_rsa_work", true}, {"store.p12", true}, {"store.p12.bak", true}, {"cert.pfx", true}, {"release.keystore", true},
		{"release.keystore.bak", true}, {"secrets/db.txt", true}, {".secrets/token.txt", true}, {"deploy/Secrets/a.yaml", true},
		{"credentials.json", true}, {"config/secrets.yaml", true}, {".npmrc", true}, {".netrc", true},
		{"docker-compose.yml", false}, {"config.yaml", false}, {"README.md", false}, {"main.go", false}, {"Makefile", false},
		{".env.example", false}, {"env.go", false}, {"src/env.ts", false}, {"id_rsa.pub", false}, {"src/keyboard.ts", false},
		{"internal/secretsmanager/client.go", false}, {"docs/environment.md", false}, {"scripts/env.sh", false},
		// D6
		{"env.prod", true}, {"env.yaml", true}, {"config/env.yaml", true}, {"env/production", true}, {"deploy/env/app.yaml", true},
		{"env.prod.bak", true}, {"my_id_rsa", true}, {"keys/deploy_id_ed25519", true}, {"ssh/host-id_ecdsa.old", true}, {"work.id_rsa", true},
		{"terraform.tfstate", true}, {"terraform.tfstate.backup", true}, {"infra/prod.tfstate", true}, {"prod.tfvars", true},
		{"terraform.tfvars.json", true}, {"kubeconfig", true}, {"kubeconfig.yaml", true}, {"clusters/prod.kubeconfig", true},
		{".kube/config", true}, {"service-account.json", true}, {"service-account-prod.json", true}, {"keys/my_service_account.json", true},
		{".docker/config.json", true}, {"home/.docker/config.json", true}, {".npmrc", true}, {".pypirc", true}, {".netrc", true},
		{"env.example", false}, {"env.d.ts", false}, {"src/env.py", false}, {"docs/env.md", false}, {"environment.yaml", false},
		{"terraform.tfvars.example", false}, {"main.tf", false}, {"kubeconfig.go", false}, {"my_id_rsa.pub", false}, {"valid_rsa.go", false},
		{"grid_dsa.py", false}, {"k8s/serviceaccount.yaml", false}, {"service-account.yaml", false}, {"docker/config.json", false},
	} {
		if got := SensitivePath(tc.path); got != tc.secret {
			t.Errorf("%s: sensitive = %v, want %v", tc.path, got, tc.secret)
		}
	}
}

// The same file rule holds for Review, Commit message and Generate.
func TestSecretFilesNeverReachAnyPrompt(t *testing.T) {
	ctx := context.Background()
	for i, name := range []string{".env", ".env.local", "sub/.env.production", ".ENV", "certs/server.pem", "deploy/server.key", "id_rsa",
		"keys/id_ed25519", "credentials.json", "config/secrets.yaml", ".npmrc", ".netrc", "store.p12", "prod.env", "config/app.env",
		"docker.env", "server.pem.bak", "server.key.old", "cert.pfx", "release.keystore", "secrets/db.txt", ".secrets/db.txt",
		"env.prod", "env/production", "config/env.yaml", "my_id_rsa", "deploy_id_ed25519", "old_id_ecdsa", "terraform.tfstate",
		"prod.tfvars", "kubeconfig", "service-account.json", ".docker/config.json", ".pypirc"} {
		t.Run(fmt.Sprintf("%02d_%s", i, strings.ReplaceAll(name, "/", "_")), func(t *testing.T) {
			r := newTestRepo(t)
			r.write("main.go", "package main\n")
			// a body no value pattern knows, so only the file rule can keep it out
			r.write(name, "plain CANARYold\n")
			r.git("add", "-A", "-f")
			r.git("commit", "-qm", "init")
			r.write(name, "plain CANARYnew\n")
			r.write("main.go", "package main\n\n// changed\n")
			m, err := r.repo().WorkMaterial(ctx, "all")
			if err != nil {
				t.Fatal(err)
			}
			for _, task := range []string{TaskReview, TaskCommitMessage} {
				b := BuildPrompt(PromptInput{Task: task, Mode: ModeBrief, Material: m})
				if strings.Contains(b.Prompt, "CANARY") {
					t.Errorf("%s: the content of %s was sent", task, name)
				}
			}
			gen, _, err := generationPrompt(ctx, r.repo(), false)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(gen, "CANARY") {
				t.Errorf("generate: the content of %s was sent", name)
			}
		})
	}
}

// Files that are sent have their unquoted values masked, on all three paths.
func TestUnquotedSecretsNeverReachAnyPrompt(t *testing.T) {
	ctx := context.Background()
	files := map[string]string{
		"docker-compose.yml": "services:\n  db:\n    environment:\n      POSTGRES_PASSWORD: CANARYcompose_1\n      - MYSQL_ROOT_PASSWORD=CANARYlist_2\n",
		"config.yaml":        "db:\n  password: CANARYyaml_3\n  client-secret: CANARYyaml_4\n",
		"README.md":          "# App\n\nDB_PASSWORD=CANARYreadme_5\n\ncurl -H \"Authorization: Bearer CANARYbearer6abcdefghij\" x\n",
		"Makefile":           "run:\n\tAPI_TOKEN=CANARYmake_7 ./x\n\tAWS_SECRET_ACCESS_KEY=\"CANARYquoted_8\" ./y\n",
		"main.go":            "package main\n\n// local: DB_PASSWORD=CANARYcomment_9\nconst sample = `\npassword: CANARYraw10\n`\n",
	}
	r := newTestRepo(t)
	for name := range files {
		r.write(name, "start\n")
	}
	r.commit("init")
	for name, body := range files {
		r.write(name, body)
	}
	m, err := r.repo().WorkMaterial(ctx, "all")
	if err != nil {
		t.Fatal(err)
	}
	prompts := map[string]string{}
	for _, task := range []string{TaskReview, TaskCommitMessage} {
		prompts[task] = BuildPrompt(PromptInput{Task: task, Mode: ModeFull, Material: m}).Prompt
	}
	gen, _, err := generationPrompt(ctx, r.repo(), false)
	if err != nil {
		t.Fatal(err)
	}
	prompts["generate"] = gen
	for path, p := range prompts {
		for _, leak := range regexp.MustCompile(`CANARY\w+`).FindAllString(p, -1) {
			t.Errorf("%s: leaked %s", path, leak)
		}
		if !strings.Contains(p, "docker-compose.yml") || !strings.Contains(p, "POSTGRES_PASSWORD") {
			t.Errorf("%s: the file itself should still be sent", path)
		}
	}
}

func TestRedactUnquotedValues(t *testing.T) {
	for _, in := range []string{
		"DB_PASSWORD=hunter2hunter2", "DB_PASSWORD: hunter2hunter2", "password = hunter2hunter2", "+  passwd: hunter2",
		"export AWS_SECRET_ACCESS_KEY=hunter2/hunter2+x", "PRIVATE_KEY=0xhunter2", "api_key: hunter2", "  apiKey: hunter2",
		"-      ACCESS_KEY: hunter2", "\tAPI_TOKEN=hunter2 ./run", "docker run -e DB_PASSWORD=hunter2 img", "--token=hunter2",
		"SECRET_PHRASE: hunter2 and more words", "POSTGRES_PASSWORD: ${DB_PASSWORD:-hunter2}", "{\"password\": 123456789}",
		"Authorization: Bearer hunter2hunter2hunter2", "-H 'Authorization: Bearer hunter2hunter2'",
		"req.Header.Set(\"Authorization\", \"Bearer hunter2hunter2\")", "AWS_SECRET_ACCESS_KEY=\"hunter2hunter2\"",
		"GITHUB_TOKEN := hunter2", "MY_TOKEN ?= hunter2",
		// quotes escaped inside a string
		`body := "password = \"hunter2hunter2\""`, `"{\"token\": \"hunter2hunter2\"}"`,
	} {
		if out := Redact(in); strings.Contains(out, "hunter2") || strings.Contains(out, "123456789") {
			t.Errorf("leaked: %q -> %q", in, out)
		}
	}
	for _, in := range []string{
		"POSTGRES_PASSWORD: ${DB_PASSWORD}", "TOKEN=$(cat token.txt)", "token: ${{ secrets.GITHUB_TOKEN }}", "API_TOKEN=<your token>",
		"  id-token: write", "max_tokens: 4096", "requireToken: true", "password: string", "secrets: inherit",
		"Token: the API returns one for each user.", "- Secrets: never commit them.", "if token == \"\" {",
	} {
		if out := Redact(in); out != in {
			t.Errorf("over-redacted: %q -> %q", in, out)
		}
	}
}

// Source code is full of names like token and password; only literal values are masked.
func TestCodeIsNotOverRedacted(t *testing.T) {
	code := []string{
		"token := nextToken()", "password = r.FormValue(\"password\")", "secret := cfg.Secret", "const apiKey = process.env.API_KEY;",
		"Token: token,", "password: hashedPassword,", "if token == \"\" {", "password: string;", "token = request.headers",
		"case tokenString: return value", "const tokenTTL = 24 * time.Hour", "self.password = password", "access_key = settings[\"key\"]",
	}
	patch := "diff --git a/auth.ts b/auth.ts\n--- a/auth.ts\n+++ b/auth.ts\n@@ -1 +1," + strconv.Itoa(len(code)) + " @@\n+" + strings.Join(code, "\n+") + "\n"
	b := BuildPrompt(PromptInput{Task: TaskReview, Mode: ModeFull, Material: &gitx.Material{Files: gitx.SplitPatch(patch)}})
	for _, l := range code {
		if !strings.Contains(b.Prompt, "+"+l+"\n") {
			t.Errorf("over-redacted in code: %q -> %q", l, Redact(l))
		}
	}
}

func TestValidatorWarnsOnUnquotedSecrets(t *testing.T) {
	for _, l := range []string{
		"password = \"hunter2hunter2\"", "password = hunter2hunter2", "DB_PASSWORD: hunter2hunter2", "postgres://u:hunter2hunter2@h/db",
		"ghp_" + strings.Repeat("a", 36), "Authorization: Bearer abcdefghijklmnopqrstuvwxyz123456", "- API_TOKEN=hunter2",
	} {
		if got := codes(Validate(filledContext("- "+l+"\n"), nil)); got != "secret" {
			t.Errorf("%q: warnings = %q, want secret", l, got)
		}
	}
	for _, l := range []string{"Tokens: never log them.", "`DB_PASSWORD` comes from the environment.", "Secrets live in `secrets/` and are not committed."} {
		if got := codes(Validate(filledContext("- "+l+"\n"), nil)); got != "" {
			t.Errorf("%q: warnings = %q, want none", l, got)
		}
	}
}

// D7: the forms QA still found in a prompt. Every value holds "Qz" and a number.
func TestHardSecretFormsNeverReachAnyPrompt(t *testing.T) {
	ctx := context.Background()
	list := func(changed string) string {
		var b strings.Builder
		b.WriteString("auth:\n  tokens:\n")
		for i := 1; i <= 12; i++ {
			v := fmt.Sprintf("Qz90item%d", i)
			if i == 9 {
				v = changed
			}
			fmt.Fprintf(&b, "    - %s\n", v)
		}
		return b.String()
	}
	files := map[string]string{
		"conf.json":  "{\n  \"password\": \"Qz01ab\",\n  \"secret\": \"Qz02 two words\",\n  \"keep\": \"KEEPjson\"\n}\n",
		"app.yaml":   "password: \"Qz03\"\nclient_secret: 'Qz04 yy zz'\nkeep: KEEPyaml\n",
		"block.yaml": "db:\n  password: |\n    Qz05block\n    Qz06second\n  keep: KEEPblock\ntokens:\n  - Qz07plain\n  - \"Qz08quoted\"\nother:\n  - KEEPlist\napi_key:\n  Qz09next\n",
		"deploy.yaml": "env:\n  - name: DB_PASSWORD\n    value: Qz10k8s\n  - value: \"Qz11 before\"\n    name: API_TOKEN\n" +
			"  - name: DB_HOST\n    value: KEEPhost\n  - name: SMTP_PASS\n    value: |\n      Qz12folded\n",
		"task.json":    "[\n  {\"name\": \"DB_PASSWORD\", \"value\": \"Qz13inline\"},\n  {\n    \"name\": \"TOKEN\",\n    \"value\": \"Qz14two\"\n  }\n]\n",
		"run.sh":       "DB_PASS=Qz15\nPWD=Qz16\n_auth=Qz17\ntool --password Qz18flag --token \"Qz19 flag\"\ntool -password Qz20go --api-key Qz21\n",
		"args.yaml":    "args:\n  - --token\n  - Qz22argv\ncommand: [\"x\", \"--password\", \"Qz23arr\"]\n",
		"README.md":    "# App\n\n```yaml\ntokens:\n  - Qzfence\n```\n\nnpm --token Qz25readme\n\npassword:\n  Qz26nextline\n\nKEEPprose\n",
		"config.toml":  "secret = \"\"\"\nQz27toml\n\"\"\"\ntokens = [\n  \"Qz28array\",\n]\nname = \"KEEPtoml\"\n",
		"main.py":      "password = \"Qz29\"\nkeep = \"KEEPpy\"\n",
		"service.yaml": list("Qz91after"),
	}
	dir, s := fakeEnv(t)
	r := newTestRepo(t)
	for name := range files {
		r.write(name, "start\n")
	}
	// only one item deep inside a list changes: the key is not part of the hunk
	r.write("service.yaml", list("Qz92before"))
	r.commit("init")
	for name, body := range files {
		r.write(name, body)
	}
	leaked := regexp.MustCompile(`Qz\w+`)
	prompts := map[string]string{}
	for _, task := range []string{TaskReview, TaskCommitMessage} {
		if _, err := s.Run(ctx, Request{Repo: r.repo(), Task: task, Mode: ModeFull, Provider: "claude"}); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(dir, "claude.prompt"))
		if err != nil {
			t.Fatal(err)
		}
		prompts[task] = string(b)
	}
	gen, _, err := generationPrompt(ctx, r.repo(), false)
	if err != nil {
		t.Fatal(err)
	}
	prompts["generate"] = gen
	for task, p := range prompts {
		for _, v := range leaked.FindAllString(p, -1) {
			t.Errorf("%s: leaked %s", task, v)
		}
	}
	// the files are still reviewed, only the values are masked
	for _, keep := range []string{"KEEPjson", "KEEPyaml", "KEEPblock", "KEEPlist", "KEEPhost", "KEEPprose", "KEEPtoml", "KEEPpy", "DB_PASSWORD", "[REDACTED]"} {
		if !strings.Contains(prompts[TaskReview], keep) {
			t.Errorf("review: %q is missing", keep)
		}
	}
}

func TestOrdinaryLinesAreNotMasked(t *testing.T) {
	for _, in := range []string{
		"{\"token_type\": \"Bearer\"}", "\"jsonwebtoken\": \"^9.0.0\"", "tokenEndpoint: \"/oauth\"", "compass: \"north\"", "bypass: \"never\"",
		"--- PASS: TestParse (0.00s)", "PASS: 12 checks", "docker login --password-stdin", "gh --token-file token.txt", "psql --no-password mydb",
		"Pass --token when calling the API.", "tool --token $API_TOKEN", "tool --password <password>", "exec.Command(\"x\", \"--token\", tok)",
		"secrets:\n  inherit", "env:\n  - name: DB_HOST\n    value: db", "- name: DB_PASSWORD_FILE\n  value: /run/pw",
		"Secrets:\n- never commit them\n- `middleware/auth2.go` reads them", "Tokens:\n  - are stored in the keychain",
		"password:\nThe user picks one.", "- name: DB_PASSWORD\n  valueFrom:\n    secretKeyRef:\n      name: db\n      key: url",
	} {
		if out := Redact(in); out != in {
			t.Errorf("over-redacted: %q -> %q", in, out)
		}
	}
}

func TestValidatorWarnsOnHardSecretForms(t *testing.T) {
	for _, l := range []string{
		`"password": "abc123"`, `secret: "two words"`, "password: |\n    abc123xyz", "tokens:\n  - abc123xyz", "password:\n  abc123xyz",
		"- name: DB_PASSWORD\n  value: abc123", "DB_PASS=abc123", "PWD=abc123", "_auth=abc123", "tool --password abc123", "tool --token abc123",
	} {
		if got := codes(Validate(filledContext("- rule\n\n"+l+"\n"), nil)); got != "secret" {
			t.Errorf("%q: warnings = %q, want secret", l, got)
		}
	}
}
