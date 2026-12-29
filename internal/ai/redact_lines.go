package ai

import (
	"context"
	"regexp"
	"strings"
	"unicode"

	"gitdeck/internal/gitx"
)

// Secrets are not always on the line that names them: a YAML block or list, a
// Kubernetes name/value pair and a command line flag are read here.

var (
	secretWord  = regexp.MustCompile(`(?i)password|passwd|passphrase|secret|token|api[_-]?key|private[_-]?key|access[_-]?key`)
	versionLike = regexp.MustCompile(`^[\^~>=<]{0,2}v?\d+(\.\d+){1,3}(-[\w.]+)?$`)
)

// Last words of keys that describe a secret instead of holding one.
var describing = map[string]bool{}

func init() {
	for _, w := range strings.Fields("type url uri file path name id ttl expiry expires timeout endpoint length len count limit policy header " +
		"field env label hint placeholder error message msg title prefix regex pattern mode algorithm alg stdin store provider source") {
		describing[w] = true
	}
}

func mayNameSecret(s string) bool {
	low := strings.ToLower(s)
	for _, w := range []string{"pass", "secret", "token", "key", "pwd", "_auth"} {
		if strings.Contains(low, w) {
			return true
		}
	}
	return false
}

// nameWords splits DB_PASS, db.pass, --db-pass and dbPass into their words.
func nameWords(key string) []string {
	var sb strings.Builder
	var prev rune
	for _, r := range key {
		if unicode.IsUpper(r) && unicode.IsLower(prev) {
			sb.WriteByte(' ')
		}
		if r == '_' || r == '.' || r == '-' {
			sb.WriteByte(' ')
		} else {
			sb.WriteRune(unicode.ToLower(r))
		}
		prev = r
	}
	return strings.Fields(sb.String())
}

// secretName reports whether the name of a key or a flag says that its value is secret.
func secretName(key string) bool {
	if secretWord.MatchString(key) || strings.HasSuffix(strings.ToLower(key), "_auth") {
		return true
	}
	for _, w := range nameWords(key) {
		switch {
		case w == "pwd", w == "pass", strings.HasSuffix(w, "pwd") && w != "oldpwd":
			return true
		case strings.HasSuffix(w, "pass"): // DBPASS, PGPASS, smtppass
			switch w {
			case "bypass", "compass", "surpass", "overpass", "underpass", "encompass":
			default:
				return true
			}
		}
	}
	return false
}

func describes(key string) bool {
	w := nameWords(key)
	return len(w) > 1 && describing[w[len(w)-1]]
}

// diffLine separates the +, - or space of a patch from the line itself.
type diffLine struct{ mark, body string }

func isPatch(lines []string) bool {
	return len(lines) > 0 && (strings.HasPrefix(lines[0], "diff --git ") || strings.HasPrefix(lines[0], "@@"))
}

func splitDiff(lines []string) []diffLine {
	out := make([]diffLine, len(lines))
	patch, inHunk := isPatch(lines), false
	for i, l := range lines {
		switch {
		case patch && strings.HasPrefix(l, "diff --git "):
			inHunk = false
		case patch && strings.HasPrefix(l, "@@"):
			inHunk = true
		case inHunk && l != "" && strings.ContainsRune("+- ", rune(l[0])):
			out[i] = diffLine{l[:1], l[1:]}
			continue
		}
		out[i] = diffLine{"", l}
	}
	return out
}

func indentOf(s string) int { return len(s) - len(strings.TrimLeft(s, " \t")) }

var (
	// a secret key whose value comes on the following lines
	blockOpener = regexp.MustCompile(`^([ \t]*(?:-[ \t]+)?)(?:export[ \t]+)?["']?([A-Za-z0-9_.-]+)["']?[ \t]*([:=])[ \t]*(\||>|\[|"""|''')?[+-]?[0-9]*[ \t]*(?:#.*)?$`)
	mappingLine = regexp.MustCompile(`^(?:-[ \t]+)?["']?[A-Za-z0-9_.\-/]+["']?[ \t]*:(?:[ \t]|$)`)
	scalarLine  = regexp.MustCompile(`^([ \t]*(?:-[ \t]+)?)(.*?)([ \t]*,?[ \t]*(?:[ \t]#.*)?)$`)
	fileName    = regexp.MustCompile(`\.[A-Za-z]{1,4}$`)

	flagArg    = regexp.MustCompile("(^|[ \t\"'`\\[(])(--?[A-Za-z][A-Za-z0-9-]*)([\"']?[ \t]*,[ \t]*|[ \t]+)")
	switchFlag = regexp.MustCompile(`^--?(no|ask|skip|use|with|enable|disable|allow|require)-`)

	pairName   = regexp.MustCompile(`(?i)^([ \t]*(?:-[ \t]+)?)["']?(?:name|key)["']?[ \t]*[:=][ \t]*["']?([A-Za-z0-9_.-]+)["']?[ \t]*,?[ \t]*(?:#.*)?$`)
	pairValue  = regexp.MustCompile(`(?i)^([ \t]*(?:-[ \t]+)?["']?value["']?[ \t]*[:=][ \t]*)(.*)$`)
	pairInline = regexp.MustCompile(`(?i)["']?(?:name|key)["']?[ \t]*:[ \t]*["']?([A-Za-z0-9_.-]+)["']?[ \t]*,[ \t]*["']?value["']?[ \t]*:[ \t]*`)
)

// maskScalar masks a value that stands alone on a line. strict is for running
// text, where only something that looks like a key or a password is masked.
func maskScalar(line string, strict bool) string {
	m := scalarLine.FindStringSubmatch(line)
	if m == nil {
		return line
	}
	lead, v, tail := m[1], m[2], m[3]
	open, close := "", ""
	if q := openingQuote(v); q != "" && len(v) >= 2*len(q) && strings.HasSuffix(v, q) {
		open, close, v = q, q, v[len(q):len(v)-len(q)]
	}
	if v == "" || reference.MatchString(v) || harmlessValues[strings.ToLower(v)] || strings.Trim(v, "[]{}(),") == "" {
		return line
	}
	if strict && (strings.ContainsAny(v, " \t`") || !hasDigit.MatchString(v) || fileName.MatchString(v)) {
		return line
	}
	return lead + open + "[REDACTED]" + close + tail
}

// maskValue masks what follows "value:", quoted or not.
func maskValue(v string) string {
	if q := openingQuote(v); q != "" {
		n := strings.Index(v[len(q):], q)
		if n <= 0 || reference.MatchString(v[len(q):len(q)+n]) {
			return v
		}
		return q + "[REDACTED]" + v[len(q)+n:]
	}
	n := strings.IndexAny(v, ",}")
	if c := strings.Index(v, " #"); c >= 0 && (n < 0 || c < n) {
		n = c
	}
	if n < 0 {
		n = len(v)
	}
	s := strings.TrimRight(v[:n], " \t\r")
	if s == "" || s[0] == '|' || s[0] == '>' || reference.MatchString(s) || harmlessValues[strings.ToLower(s)] {
		return v
	}
	return "[REDACTED]" + v[len(s):]
}

// redactFlags masks the value after --password, --token and the like.
func redactFlags(line string, kind textKind) string {
	if !strings.Contains(line, "-") || !mayNameSecret(line) {
		return line
	}
	found := flagArg.FindAllStringSubmatchIndex(line, -1)
	for i := len(found) - 1; i >= 0; i-- {
		m := found[i]
		flag, gap := line[m[4]:m[5]], line[m[6]:m[7]]
		if !secretName(flag) || describes(flag) || switchFlag.MatchString(flag) {
			continue
		}
		rest := line[m[1]:]
		start := m[1]
		var v string
		if q := openingQuote(rest); q != "" {
			n := strings.Index(rest[len(q):], q)
			if n <= 0 {
				continue
			}
			v, start = rest[len(q):len(q)+n], start+len(q)
			// "--token " + tok closes a string, it does not open a value
			if v[0] == ' ' || v[0] == '+' || (kind == codeText && strings.ContainsAny(v, " \t")) {
				continue
			}
		} else {
			if strings.Contains(gap, ",") {
				continue // exec("--token", tok) passes a variable
			}
			n := strings.IndexAny(rest, " \t\"'`,;)]}")
			if n < 0 {
				n = len(rest)
			}
			v = strings.TrimRight(rest[:n], ".:")
			if plainWord.MatchString(rest[:n]) && wordFollows.MatchString(rest[n:]) {
				continue // a sentence, such as "pass --token when calling"
			}
		}
		if v == "" || strings.ContainsRune("-|&<>+=", rune(v[0])) || reference.MatchString(v) || harmlessValues[strings.ToLower(v)] {
			continue
		}
		line = line[:start] + "[REDACTED]" + line[start+len(v):]
	}
	return line
}

// block is a secret key whose value is still being read.
type block struct {
	col  int
	kind string // "|", ">", `"""`, `'''`, "[" or "" for a value or list below the key
}

func openBlock(body string) *block {
	m := blockOpener.FindStringSubmatch(body)
	if m == nil || !secretName(m[2]) || describes(m[2]) || (m[3] == "=" && (m[4] == "" || m[4] == "|" || m[4] == ">")) {
		return nil
	}
	return &block{col: len(m[1]), kind: m[4]}
}

// line masks one line of the block and reports whether the block goes on.
func (b *block) line(body string, strict bool) (string, bool) {
	t := strings.TrimSpace(body)
	if t == "" {
		return body, true
	}
	ind := indentOf(body)
	switch b.kind {
	case `"""`, `'''`:
		if i := strings.Index(body, b.kind); i >= 0 {
			if strings.TrimSpace(body[:i]) == "" {
				return body, false
			}
			return body[:indentOf(body)] + "[REDACTED]" + body[i:], false
		}
		return body[:ind] + "[REDACTED]", true
	case "|", ">":
		if ind <= b.col {
			return body, false
		}
		return body[:ind] + "[REDACTED]", true
	case "[":
		if strings.HasPrefix(t, "]") || ind <= b.col {
			return body, false
		}
		return maskScalar(body, strict), true
	}
	item := strings.HasPrefix(t, "- ")
	if ind < b.col || (ind == b.col && !item) {
		return body, false
	}
	if strings.HasPrefix(t, "#") || mappingLine.MatchString(t) {
		return body, true // nested keys are judged by their own names
	}
	return maskScalar(body, strict), true
}

// maskBlocks follows block scalars, lists and flags that take the next item.
func maskBlocks(lines []diffLine, out []string, kind textKind) {
	var b *block
	fence, flagged := false, false
	for i, l := range lines {
		if l.mark == "" && (strings.HasPrefix(l.body, "@@") || strings.HasPrefix(l.body, "diff --git ")) {
			b, flagged = nil, false
			// git names the enclosing key after the second @@
			if parts := strings.SplitN(l.body, "@@", 3); len(parts) == 3 {
				b = openBlock(strings.TrimPrefix(parts[2], " "))
			}
			continue
		}
		t := strings.TrimSpace(l.body)
		if strings.HasPrefix(t, "```") {
			fence, b, flagged = !fence, nil, false
			continue
		}
		strict := kind == proseText && !fence
		if flagged && t != "" {
			flagged = false
			if v := strings.TrimLeft(strings.TrimPrefix(t, "- "), `"'`); !strings.HasPrefix(v, "-") {
				out[i] = l.mark + maskScalar(l.body, false)
				continue
			}
		}
		// "- --token" or "--password", on a line of its own
		if f := strings.Trim(strings.TrimPrefix(t, "- "), `"', `); strings.HasPrefix(f, "-") && !strings.ContainsAny(f, " =") && secretName(f) && !describes(f) && !switchFlag.MatchString(f) {
			flagged = strings.HasPrefix(t, "- ") || strings.HasSuffix(t, ",")
		}
		if n := openBlock(l.body); n != nil {
			b = n
			continue
		}
		if b != nil {
			masked, on := b.line(l.body, strict)
			if !on {
				b = nil
			}
			if masked != l.body {
				out[i] = l.mark + masked
			}
		}
	}
}

// maskPairs masks "value:" next to a "name:" that says it is secret, as in
// Kubernetes, ECS and Render manifests.
func maskPairs(lines []diffLine, out []string) {
	mask := func(j, col int) {
		m := pairValue.FindStringSubmatch(lines[j].body)
		if masked := maskValue(m[2]); masked != m[2] {
			out[j] = lines[j].mark + m[1] + masked
		}
		if v := strings.TrimSpace(m[2]); v != "" && (v[0] == '|' || v[0] == '>') {
			for k := j + 1; k < len(lines); k++ {
				body := lines[k].body
				if strings.TrimSpace(body) == "" {
					continue
				}
				if indentOf(body) <= col {
					break
				}
				out[k] = lines[k].mark + body[:indentOf(body)] + "[REDACTED]"
			}
		}
	}
	// valueAt returns the column of a "value:" line, or -1
	valueAt := func(body string) int {
		if m := pairValue.FindStringSubmatch(body); m != nil {
			return strings.IndexFunc(m[1], func(r rune) bool { return !strings.ContainsRune(" \t-", r) })
		}
		return -1
	}
	for i, l := range lines {
		if m := pairInline.FindStringSubmatchIndex(l.body); m != nil && secretName(l.body[m[2]:m[3]]) && !describes(l.body[m[2]:m[3]]) {
			head, tail := l.body[:m[1]], l.body[m[1]:]
			if masked := maskValue(tail); masked != tail {
				out[i] = l.mark + head + masked
			}
			continue
		}
		m := pairName.FindStringSubmatch(l.body)
		if m == nil || !secretName(m[2]) || describes(m[2]) {
			continue
		}
		col := len(m[1])
		for _, step := range []int{1, -1} {
			// a name that starts its list item has nothing of its own above it
			if step < 0 && strings.Contains(m[1], "-") {
				continue
			}
			for j := i + step; j >= 0 && j < len(lines); j += step {
				body := lines[j].body
				if strings.TrimSpace(body) == "" {
					continue
				}
				if c := valueAt(body); c == col {
					mask(j, col)
					if strings.HasPrefix(strings.TrimSpace(body), "-") {
						break
					}
					continue
				}
				if indentOf(body) < col || pairName.MatchString(body) {
					break
				}
			}
		}
	}
}

// redactLines masks line by line and keeps the number of lines.
func redactLines(lines []string, kind textKind) []string {
	split := splitDiff(lines)
	out := make([]string, len(lines))
	for i, l := range split {
		out[i] = l.mark + redactFlags(redactAssignments(l.body, kind), kind)
	}
	// source code has names, not literal values, on the lines below a key
	if kind != codeText {
		maskBlocks(split, out, kind)
		maskPairs(split, out)
	}
	return out
}

// hiddenLines reads the whole changed files, so that a line of a patch is masked
// also when the key that makes it secret is outside the hunk. The result maps,
// per file, a line to what may be sent instead.
func hiddenLines(ctx context.Context, repo gitx.Repo, m *gitx.Material) map[string]map[string]string {
	out := map[string]map[string]string{}
	for _, f := range m.Files {
		kind := kindOf(f.Path)
		if f.Binary || kind == codeText || SensitivePath(f.Path) || generatedReason(f.Path) != "" {
			continue
		}
		old := f.Path
		if f.OldPath != "" {
			old = f.OldPath
		}
		var texts []string
		if m.Base != "" && !SensitivePath(old) {
			if t, ok := readAtRev(ctx, repo, m.Base, old); ok {
				texts = append(texts, t)
			}
		}
		if t, ok := readAfter(ctx, repo, m, f.Path); ok {
			texts = append(texts, t)
		}
		for _, t := range texts {
			lines := strings.Split(strings.TrimSuffix(t, "\n"), "\n")
			for i, r := range redactLines(lines, kind) {
				if r != lines[i] && strings.TrimSpace(lines[i]) != "" {
					if out[f.Path] == nil {
						out[f.Path] = map[string]string{}
					}
					out[f.Path][lines[i]] = r
				}
			}
		}
	}
	return out
}

// redactPatch is redactFile for a patch, with the lines that only the whole file
// shows to be secret.
func redactPatch(p, patch string, hidden map[string]string) string {
	if len(hidden) > 0 {
		lines := strings.Split(patch, "\n")
		for i, l := range splitDiff(lines) {
			if r, ok := hidden[l.body]; ok && l.mark != "" {
				lines[i] = l.mark + r
			}
		}
		patch = strings.Join(lines, "\n")
	}
	return redactFile(p, patch)
}
