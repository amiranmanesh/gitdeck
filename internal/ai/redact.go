// Package ai asks AI command line tools that are already installed and signed in on
// this Mac to summarise changes: Claude Code, Codex and any agent that speaks the
// Agent Client Protocol. No API keys are involved: the tools use their own logins.
package ai

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// Endings of keys and key stores. They count after any dot, so server.pem.bak,
// tls.key.old and release.keystore.2024 are covered too.
var keyParts = map[string]bool{"pem": true, "key": true, "p12": true, "pfx": true, "keystore": true, "jks": true, "kdbx": true, "gpg": true, "asc": true}

var (
	privateKeyName = regexp.MustCompile(`(^|[._-])id_(rsa|ed25519|ecdsa|dsa)`)
	templateName   = regexp.MustCompile(`\.(example|sample|template|dist|defaults)$`)
	backupEnding   = regexp.MustCompile(`(~|[._-](bak|backup|old|orig|save|swp|tmp|copy))+$`)
)

// SensitivePath reports whether a file name suggests secrets, in which case its
// content is never sent to a model (only the name and the line counts are). It is the
// one rule behind reviews, commit messages and "Generate from code".
func SensitivePath(p string) bool {
	lp := strings.ToLower(p)
	for _, dir := range strings.Split(path.Dir(lp), "/") {
		if dir == "secrets" || dir == ".secrets" || dir == "env" || dir == ".env" {
			return true
		}
	}
	if lp == ".docker/config.json" || strings.HasSuffix(lp, "/.docker/config.json") || lp == ".kube/config" || strings.HasSuffix(lp, "/.kube/config") {
		return true
	}
	base := path.Base(lp)
	plain := backupEnding.ReplaceAllString(base, "") // the name a backup was made of
	parts := strings.Split(plain, ".")
	ext := path.Ext(plain)
	// env.go or kubeconfig.ts are source and env.md is documentation
	config := !notSettings[ext] && !templateName.MatchString(base)
	switch {
	case strings.HasPrefix(base, ".env") && templateName.MatchString(base):
		return false
	// .env.local, prod.env, docker.env, app.env.production, myenv
	case strings.HasPrefix(base, ".env"), strings.HasSuffix(plain, "env"), slices.Contains(parts[1:], "env") && !templateName.MatchString(base):
		return true
	// env.prod, env.yaml, kubeconfig, kubeconfig.yaml, prod.kubeconfig
	case config && (strings.HasPrefix(plain, "env.") || plain == "kubeconfig" || strings.HasPrefix(plain, "kubeconfig.") || ext == ".kubeconfig"):
		return true
	case strings.HasSuffix(plain, ".json") && (strings.Contains(plain, "service-account") || strings.Contains(plain, "service_account")):
		return true
	case slices.Contains(parts[1:], "tfstate"), slices.Contains(parts[1:], "tfvars") && !templateName.MatchString(base):
		return true
	// id_rsa, my_id_rsa, deploy-id_ed25519.old, but not valid_rsa.go
	case privateKeyName.MatchString(base):
		return !strings.HasSuffix(base, ".pub")
	case strings.HasPrefix(base, "secrets."), strings.HasPrefix(base, "secret."), strings.HasPrefix(base, "credentials"):
		return true
	}
	for _, part := range parts[1:] {
		if keyParts[part] {
			return true
		}
	}
	switch plain {
	case ".npmrc", ".netrc", "_netrc", ".pypirc", ".pgpass", ".htpasswd", "token", "tokens.json":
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
	// "Authorization: Bearer x", also as a header name and value in code
	{regexp.MustCompile("(?i)(authorization[\"'`]?[ \t]*[:=,][ \t]*[\"'`]?(?:bearer|basic|token)[ \t]+)([A-Za-z0-9._~+/=-]{8,})"), "${1}[REDACTED]"},
}

// How assignments are read, which depends on what kind of text they are in.
type textKind int

const (
	proseText textKind = iota // documents, commit messages, scripts and anything unknown
	dataText                  // configuration: every value is a literal
	codeText                  // source code: an unquoted value is mostly a name, not a secret
)

var kindByExt = map[string]textKind{}

func init() {
	for _, e := range strings.Fields(".yml .yaml .toml .ini .conf .cfg .properties .json .tfvars") {
		kindByExt[e] = dataText
	}
	for _, e := range strings.Fields(".go .js .jsx .ts .tsx .mjs .cjs .py .rb .java .kt .kts .swift .rs .c .h .cc .cpp .hpp .cs .php .scala .m .mm .dart .vue .svelte") {
		kindByExt[e] = codeText
	}
}

// Redact masks well-known secret shapes in text that is about to leave the machine.
func Redact(s string) string { return redact(s, proseText) }

// redactFile is Redact for the content or the patch of the file at p.
func redactFile(p, s string) string { return redact(s, kindOf(p)) }

func kindOf(p string) textKind { return kindByExt[strings.ToLower(path.Ext(p))] }

func redact(s string, kind textKind) string {
	for _, r := range redactors {
		s = r.re.ReplaceAllString(s, r.with)
	}
	return strings.Join(redactLines(strings.Split(s, "\n"), kind), "\n")
}

var (
	// NAME=value, NAME: value and friends, where the name says the value is secret
	secretAssign = regexp.MustCompile("(?i)([a-z0-9_.-]*(?:password|passwd|passphrase|secret|token|api[_-]?key|private[_-]?key|access[_-]?key|pass|pwd|_auth)[a-z0-9_.-]*)" +
		"(\\\\?[\"'`]?\\]?[ \t]*)(::=|:=|\\?=|\\+=|=>|=|:)([ \t]*)")
	envKey      = regexp.MustCompile(`^[-.]*[A-Z0-9_.-]*[A-Z][A-Z0-9_.-]*$`)
	lineStart   = regexp.MustCompile(`^[+\- ]?[ \t]*(?:-[ \t]+)?(?:export[ \t]+)?["']?$`)
	commentLine = regexp.MustCompile(`^[+\- ]?[ \t]*(?://|#|/\*|\* |<!--)`)
	reference   = regexp.MustCompile(`^(\$[0-9@*#?]|\$\{[A-Za-z_]\w*\}?|\$\(.*|\$\{\{.*|\$[A-Za-z_]\w*|\{\{.*|<[^>]*>?|%[sdvq].*|\*+|\.\.\.|…|x{3,}|\[REDACTED.*)$`)
	shortNumber = regexp.MustCompile(`^\d{1,5}[a-z]{0,2}$`)
	callExpr    = regexp.MustCompile(`^[&*!]?[A-Za-z_][\w.]*\(`)
	memberExpr  = regexp.MustCompile(`[A-Za-z_]\??\.[A-Za-z_]`)
	plainWord   = regexp.MustCompile(`^[A-Za-z][a-z']*[.!?,:]?$`)
	wordFollows = regexp.MustCompile("^[ \t]+[A-Za-z(`]")
	hasDigit    = regexp.MustCompile(`\d`)
	hasLetter   = regexp.MustCompile(`[A-Za-z]`)
)

// Values that are settings or type names, not secrets.
var harmlessValues = map[string]bool{}

func init() {
	for _, v := range strings.Fields("true false null nil none undefined yes no on off ~ inherit read write required optional " +
		"string number boolean bool int int64 str bytes any unknown object [ { [] {} | |- > >-") {
		harmlessValues[v] = true
	}
}

// openingQuote is the quote a value starts with, also one escaped inside a string (\").
func openingQuote(v string) string {
	for _, q := range []string{`"`, `'`, "`", `\"`, `\'`} {
		if strings.HasPrefix(v, q) {
			return q
		}
	}
	return ""
}

// redactAssignments masks the values that one line gives to secret-sounding names.
func redactAssignments(line string, kind textKind) string {
	// most lines name nothing secret: skip the expression for them
	if !mayNameSecret(line) {
		return line
	}
	found := secretAssign.FindAllStringSubmatchIndex(line, -1)
	// from the right, so that the positions further left stay valid
	for i := len(found) - 1; i >= 0; i-- {
		m := found[i]
		key, sep, value := line[m[2]:m[3]], line[m[6]:m[7]], line[m[1]:]
		if !secretName(key) {
			continue // compass, bypass and the like
		}
		tight := m[5] == m[4] && m[9] == m[8]
		if key == "PASS" && sep == ":" {
			continue // the output of a test run
		}
		if value == "" || (sep == "=" && (value[0] == '=' || value[0] == '~')) || (sep == ":" && (value[0] == ':' || strings.HasPrefix(value, "//"))) {
			continue // nothing assigned, a comparison, a scope operator or a URL scheme
		}
		env := envKey.MatchString(key)
		start, end := m[1], m[1]
		if quote := openingQuote(value); quote != "" {
			n := strings.Index(value[len(quote):], quote)
			if n <= 0 {
				continue
			}
			v := value[len(quote) : len(quote)+n]
			if reference.MatchString(v) || harmlessValues[strings.ToLower(v)] {
				continue
			}
			// a short value, or one with spaces, is also a secret unless the key
			// only describes one (token_type), or it is a version or a UI sentence
			spaced := strings.ContainsAny(v, " \t")
			if !env && (len(v) < 8 || spaced) && (describes(key) || versionLike.MatchString(v) || (spaced && kind == codeText)) {
				continue
			}
			start, end = m[1]+len(quote), m[1]+len(quote)+n
		} else {
			n := strings.IndexAny(value, " \t\"'`")
			if kind != codeText && sep == ":" && (env || kind == dataText) && lineStart.MatchString(line[:m[2]]) {
				// a YAML value runs to the end of the line or to its comment
				if n = strings.Index(value, " #"); n < 0 {
					n = len(strings.TrimRight(value, " \t\r"))
				}
			}
			if n < 0 {
				n = len(value)
			}
			v := strings.TrimRight(value[:n], ",;}] \t\r")
			if v == "" || reference.MatchString(v) || harmlessValues[strings.ToLower(strings.TrimRight(v, "."))] || harmlessValues[value[:n]] {
				continue
			}
			if shortNumber.MatchString(v) && !strings.Contains(strings.ToLower(key), "pass") {
				continue // a lifetime or a limit, such as max_tokens: 4096
			}
			if kind != dataText {
				if callExpr.MatchString(v) {
					continue
				}
				comment := commentLine.MatchString(line[:m[2]]) || strings.Contains(line[:m[2]], "//")
				switch {
				case env && sep == "=" && tight: // an env line, wherever it is quoted
				case kind == codeText && !comment:
					// code has no unquoted literals, except inside multi-line strings
					if len(v) < 8 || !hasDigit.MatchString(v) || !hasLetter.MatchString(v) || strings.ContainsAny(v, "()[]{}<>") || memberExpr.MatchString(v) {
						continue
					}
				case !env && !(sep == "=" && tight) && plainWord.MatchString(v) && wordFollows.MatchString(value[n:]):
					continue // a sentence, such as "Secrets: never commit them."
				}
			}
			end = m[1] + len(v)
		}
		line = line[:start] + "[REDACTED]" + line[end:]
	}
	return line
}

// Endings of files that are source code or documentation, never a settings file.
var notSettings = map[string]bool{}

func init() {
	for _, e := range strings.Fields(".go .js .jsx .ts .tsx .mjs .cjs .py .rb .java .kt .kts .swift .rs .c .h .cc .cpp .hpp .cs .php .scala .m .mm .dart .vue .svelte .sh .md .mdx .rst .adoc") {
		notSettings[e] = true
	}
}
