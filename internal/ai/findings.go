package ai

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Kinds of findings.
const (
	FindingDefinite = "definite"
	FindingQuestion = "question"
)

// Finding is one point of a review. Verified means the line it quotes really is in the
// diff or in the file, so the model did not invent the code it talks about.
type Finding struct {
	Kind     string `json:"kind"`
	Text     string `json:"text"`
	File     string `json:"file,omitempty"`
	Line     int    `json:"line,omitempty"`
	Quote    string `json:"quote,omitempty"`
	Verified bool   `json:"verified"`
	Where    string `json:"where,omitempty"` // diff or file
}

var (
	findingHead = regexp.MustCompile(`(?i)^#{2,4}\s+(definite issues?|questions?( and| &)? guess(es)?)\s*:?\s*$`)
	itemStart   = regexp.MustCompile(`^ {0,1}(?:[-*+]|\d+[.)])\s+(.*)$`)
	noneItem    = regexp.MustCompile(`^[\W_]*(?i:none|no (definite )?(issues?|questions?)|nothing|هیچ)[^\n]{0,60}$`)
	codeSpan    = regexp.MustCompile("`([^`\\s]+?)(?::(\\d+)(?:[-–]\\d+)?)?`")
	bareLoc     = regexp.MustCompile(`^\**([\w./@-]+\.[A-Za-z0-9]+):(\d+)`)
	moreNames   = regexp.MustCompile(`^\s*(?:,|&|and\s|و\s)`)
)

// ParseFindings takes the two findings sections out of a review. checked is false when
// the answer has neither, so there was nothing to verify.
func ParseFindings(text string) (rest string, out []Finding, checked bool) {
	var keep, item []string
	kind := ""
	flush := func() {
		if len(item) > 0 {
			if f, ok := parseFinding(kind, item); ok {
				out = append(out, f)
			}
		}
		item = nil
	}
	fence := false
	for _, l := range strings.Split(text, "\n") {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "```") {
			fence = !fence
		}
		if !fence && strings.HasPrefix(t, "#") {
			flush()
			if m := findingHead.FindStringSubmatch(t); m != nil {
				kind, checked = FindingQuestion, true
				if strings.HasPrefix(strings.ToLower(m[1]), "definite") {
					kind = FindingDefinite
				}
				continue
			}
			kind = ""
		}
		if kind == "" {
			keep = append(keep, l)
			continue
		}
		if m := itemStart.FindStringSubmatch(l); m != nil && !fence {
			flush()
			item = []string{m[1]}
			continue
		}
		if t == "" && !fence {
			continue
		}
		item = append(item, l)
	}
	flush()
	return strings.TrimSpace(strings.Join(keep, "\n")), out, checked
}

func parseFinding(kind string, lines []string) (Finding, bool) {
	f := Finding{Kind: kind}
	var words, quote []string
	fence := false
	for _, l := range lines {
		t := strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(t, "```"):
			fence = !fence
		case fence:
			quote = append(quote, l)
		case strings.HasPrefix(t, ">"):
			q := strings.TrimSpace(strings.TrimPrefix(t, ">"))
			if len(q) > 1 && strings.HasPrefix(q, "`") && strings.HasSuffix(q, "`") {
				q = strings.Trim(q, "`")
			}
			if q != "" && !strings.HasPrefix(q, "```") {
				quote = append(quote, q)
			}
		default:
			words = append(words, t)
		}
	}
	text := strings.TrimSpace(strings.Join(words, " "))
	if len(quote) == 0 && noneItem.MatchString(text) {
		return f, false
	}
	if m := bareLoc.FindStringSubmatch(text); m != nil {
		f.File, f.Line = m[1], atoi(m[2])
		text = text[len(m[0]):]
	} else {
		for _, m := range codeSpan.FindAllStringSubmatchIndex(text, -1) {
			name, _, _ := strings.Cut(text[m[2]:m[3]], ":") // "a.go:" or "a.go:LINE"
			if !strings.ContainsAny(name, "./") || strings.ContainsAny(name, "()=\"'") {
				continue
			}
			f.File = name
			if m[4] >= 0 {
				f.Line = atoi(text[m[4]:m[5]])
			}
			if strings.Trim(text[:m[0]], "* ") == "" && !moreNames.MatchString(text[m[1]:]) {
				text = text[m[1]:] // the location leads the sentence: it is shown on its own
			}
			break
		}
	}
	f.Text = strings.TrimSpace(strings.TrimLeft(text, "*:—–- "))
	f.Quote = strings.ReplaceAll(strings.Trim(strings.Join(quote, "\n"), "\n"), "\u200b", "")
	if f.Text == "" && f.Quote == "" {
		return f, false
	}
	return f, true
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

type codeLine struct {
	text string // normalised
	n    int    // line number, on the old side for removed lines
}

func normaliseLine(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "\u200b", "")), " ")
}

var hunkHead = regexp.MustCompile(`^@@ -(\d+)(?:,\d+)? \+(\d+)`)

// patchRuns returns the stretches of adjacent lines a quote may come from: each hunk as
// the diff shows it, as it reads after the change and as it read before it. Blank lines
// are dropped, so a quote may leave them out.
func patchRuns(patch string) [][]codeLine {
	var out [][]codeLine
	var shown, after, before []codeLine
	flush := func() {
		out = append(out, shown, after, before)
		shown, after, before = nil, nil, nil
	}
	oldN, newN, in := 0, 0, false
	for _, l := range strings.Split(patch, "\n") {
		if m := hunkHead.FindStringSubmatch(l); m != nil {
			flush()
			oldN, newN, in = atoi(m[1]), atoi(m[2]), true
			continue
		}
		if !in || l == "" || !strings.ContainsRune("+- ", rune(l[0])) {
			continue
		}
		c := codeLine{normaliseLine(l[1:]), newN}
		if l[0] == '-' {
			c.n = oldN
		}
		if c.text != "" {
			shown = append(shown, c)
			if l[0] != '-' {
				after = append(after, c)
			}
			if l[0] != '+' {
				before = append(before, c)
			}
		}
		if l[0] != '+' {
			oldN++
		}
		if l[0] != '-' {
			newN++
		}
	}
	flush()
	return out
}

func fileRuns(text string) [][]codeLine {
	var out []codeLine
	for i, l := range strings.Split(text, "\n") {
		if t := normaliseLine(l); t != "" {
			out = append(out, codeLine{t, i + 1})
		}
	}
	return [][]codeLine{out}
}

// A quote shorter than this (spaces not counted) matches too much to prove anything.
const minQuote = 8

type quoteLine struct {
	variants []string // as written, and without a copied diff marker
	size     int      // characters that are not spaces
}

func (q quoteLine) in(text string) bool {
	for _, v := range q.variants {
		if text == v || (q.size >= 12 && strings.Contains(text, v)) {
			return true
		}
	}
	return false
}

// findQuote looks for the lines of the quote next to each other and in the same order.
// It returns the line number of the first one, preferring a match near the line the model
// named. An ellipsis is allowed at either end only: inside, it would hide a gap.
func findQuote(quote string, runs [][]codeLine, near int) (int, bool) {
	var lines []string
	for _, l := range strings.Split(quote, "\n") {
		if l = normaliseLine(l); l != "" && l != "+" && l != "-" {
			lines = append(lines, l)
		}
	}
	ellipsis := func(s string) bool { return s == "..." || s == "…" }
	for len(lines) > 0 && ellipsis(lines[0]) {
		lines = lines[1:]
	}
	for len(lines) > 0 && ellipsis(lines[len(lines)-1]) {
		lines = lines[:len(lines)-1]
	}
	want, total := make([]quoteLine, len(lines)), 0
	for i, l := range lines {
		q := quoteLine{variants: []string{l}}
		if l[0] == '+' || l[0] == '-' {
			if bare := strings.TrimSpace(l[1:]); bare != "" {
				q.variants = append(q.variants, bare)
			}
		}
		for _, r := range q.variants[len(q.variants)-1] {
			if !unicode.IsSpace(r) {
				q.size++
			}
		}
		want[i], total = q, total+q.size
	}
	if total < minQuote {
		return 0, false
	}
	at, ok := 0, false
	for _, run := range runs {
	next:
		for i := 0; i+len(want) <= len(run); i++ {
			for j, q := range want {
				if !q.in(run[i+j].text) {
					continue next
				}
			}
			if n := run[i].n; !ok || abs(n-near) < abs(at-near) {
				at, ok = n, true
			}
		}
	}
	return at, ok
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// matchFile finds the changed file a finding names; models sometimes shorten a path.
func matchFile(name string, sent map[string]string) string {
	name = strings.TrimPrefix(name, "./")
	if _, ok := sent[name]; ok {
		return name
	}
	found := ""
	for p := range sent {
		if strings.HasSuffix(p, "/"+name) {
			if found != "" {
				return "" // ambiguous
			}
			found = p
		}
	}
	return found
}

// verifyFindings checks each quote against the patches that were sent and then against
// the whole changed file, which read returns redacted.
func verifyFindings(list []Finding, sent map[string]string, read func(path string) (string, bool)) {
	patches := map[string][][]codeLine{}
	runsOf := func(p string) [][]codeLine {
		if _, ok := patches[p]; !ok {
			patches[p] = patchRuns(sent[p])
		}
		return patches[p]
	}
	for i := range list {
		f := &list[i]
		if f.Quote == "" {
			continue
		}
		var paths []string
		if f.File != "" {
			p := matchFile(f.File, sent)
			if p == "" {
				continue // it names a file that is not part of the change
			}
			f.File = p
			paths = []string{p}
		} else {
			for p := range sent {
				paths = append(paths, p)
			}
		}
		for _, p := range paths {
			if n, ok := findQuote(f.Quote, runsOf(p), f.Line); ok {
				f.File, f.Line, f.Verified, f.Where = p, n, true, "diff"
				break
			}
		}
		if f.Verified || len(paths) != 1 {
			continue
		}
		if text, ok := read(paths[0]); ok {
			if n, ok := findQuote(f.Quote, fileRuns(text), f.Line); ok {
				f.Line, f.Verified, f.Where = n, true, "file"
			}
		}
	}
}
