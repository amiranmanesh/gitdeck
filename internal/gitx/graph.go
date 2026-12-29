package gitx

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"strconv"
	"strings"
	"sync"
)

// WIPHash is the pseudo commit hash of the "uncommitted changes" row.
const WIPHash = "WIP"

// Label is a ref decoration shown next to a commit.
type Label struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"` // branch, remote, tag, head
	Current bool   `json:"current,omitempty"`
}

// Commit is one log entry.
type Commit struct {
	Hash    string   `json:"hash"`
	Parents []string `json:"parents"`
	Author  string   `json:"author"`
	Time    int64    `json:"time"`
	Subject string   `json:"subject"`
	Refs    []Label  `json:"refs,omitempty"`
	WIP     bool     `json:"wip,omitempty"`
}

// Seg is one lane segment of a row. C is the lane (column) index.
type Seg struct {
	C      int  `json:"c"`
	Color  int  `json:"k"`
	Dashed bool `json:"d,omitempty"`
}

// Row is a commit plus the geometry needed to draw its slice of the graph.
//
//	In:   lanes entering the node from the top edge of the row
//	Thru: lanes passing straight through the row
//	Out:  lanes leaving the node towards the bottom edge (one per parent)
type Row struct {
	Commit
	Col   int   `json:"col"`
	Color int   `json:"color"`
	Width int   `json:"width"`
	In    []Seg `json:"in,omitempty"`
	Thru  []Seg `json:"thru,omitempty"`
	Out   []Seg `json:"out,omitempty"`
}

type lane struct {
	hash   string
	color  int
	dashed bool
}

// Layout is the lane assignment state carried from one row to the next.
// It is a plain value so it can be snapshotted between pages.
type Layout struct {
	lanes     []lane
	nextColor int
}

// Clone returns an independent copy.
func (l Layout) Clone() Layout {
	return Layout{lanes: append([]lane(nil), l.lanes...), nextColor: l.nextColor}
}

func (l *Layout) freeSlot() int {
	for i, ln := range l.lanes {
		if ln.hash == "" {
			return i
		}
	}
	l.lanes = append(l.lanes, lane{})
	return len(l.lanes) - 1
}

func (l *Layout) newColor() int {
	c := l.nextColor
	l.nextColor++
	return c
}

func (l *Layout) find(hash string) int {
	for i, ln := range l.lanes {
		if ln.hash == hash {
			return i
		}
	}
	return -1
}

// Next lays out one commit and advances the state. Commits must be fed in
// log order (children before parents).
func (l *Layout) Next(c Commit) Row {
	row := Row{Commit: c}
	topWidth := len(l.lanes)

	var matches []int
	for i, ln := range l.lanes {
		if ln.hash == c.Hash {
			matches = append(matches, i)
		}
	}
	var col, color int
	if len(matches) > 0 {
		col = matches[0]
		color = l.lanes[col].color
	} else {
		col = l.freeSlot()
		color = l.newColor()
	}
	row.Col, row.Color = col, color

	for _, i := range matches {
		row.In = append(row.In, Seg{C: i, Color: l.lanes[i].color, Dashed: l.lanes[i].dashed})
	}
	for i, ln := range l.lanes {
		if ln.hash != "" && ln.hash != c.Hash {
			row.Thru = append(row.Thru, Seg{C: i, Color: ln.color, Dashed: ln.dashed})
		}
	}
	for _, i := range matches {
		l.lanes[i] = lane{}
	}

	for pi, p := range c.Parents {
		if j := l.find(p); j >= 0 {
			row.Out = append(row.Out, Seg{C: j, Color: l.lanes[j].color})
			continue
		}
		slot := col
		clr := color
		if pi > 0 {
			slot = l.freeSlot()
			clr = l.newColor()
		}
		for slot >= len(l.lanes) {
			l.lanes = append(l.lanes, lane{})
		}
		l.lanes[slot] = lane{hash: p, color: clr, dashed: c.WIP}
		row.Out = append(row.Out, Seg{C: slot, Color: clr, Dashed: c.WIP})
	}

	for len(l.lanes) > 0 && l.lanes[len(l.lanes)-1].hash == "" {
		l.lanes = l.lanes[:len(l.lanes)-1]
	}
	w := col + 1
	if topWidth > w {
		w = topWidth
	}
	if len(l.lanes) > w {
		w = len(l.lanes)
	}
	row.Width = w
	return row
}

// logFormat: hash, parents, author, author time, decorations, subject; NUL terminated.
const logFormat = "%H%x1f%P%x1f%an%x1f%at%x1f%D%x1f%s"

// ParseLog parses `git log -z --decorate=full --format=logFormat` output.
func ParseLog(raw []byte) []Commit {
	var out []Commit
	for _, rec := range strings.Split(string(raw), "\x00") {
		rec = strings.TrimLeft(rec, "\n")
		if rec == "" {
			continue
		}
		f := strings.SplitN(rec, "\x1f", 6)
		if len(f) < 6 {
			continue
		}
		t, _ := strconv.ParseInt(f[3], 10, 64)
		c := Commit{Hash: f[0], Author: f[2], Time: t, Subject: f[5], Parents: []string{}}
		if f[1] != "" {
			c.Parents = strings.Fields(f[1])
		}
		c.Refs = parseDecorations(f[4])
		out = append(out, c)
	}
	return out
}

func parseDecorations(d string) []Label {
	if d == "" {
		return nil
	}
	var labels []Label
	for _, tok := range strings.Split(d, ", ") {
		switch {
		case strings.HasPrefix(tok, "HEAD -> refs/heads/"):
			labels = append(labels, Label{Name: strings.TrimPrefix(tok, "HEAD -> refs/heads/"), Kind: "branch", Current: true})
		case tok == "HEAD":
			labels = append(labels, Label{Name: "HEAD", Kind: "head", Current: true})
		case strings.HasPrefix(tok, "refs/heads/"):
			labels = append(labels, Label{Name: strings.TrimPrefix(tok, "refs/heads/"), Kind: "branch"})
		case strings.HasPrefix(tok, "refs/remotes/"):
			n := strings.TrimPrefix(tok, "refs/remotes/")
			if strings.HasSuffix(n, "/HEAD") {
				continue
			}
			labels = append(labels, Label{Name: n, Kind: "remote"})
		case strings.HasPrefix(tok, "tag: refs/tags/"):
			labels = append(labels, Label{Name: strings.TrimPrefix(tok, "tag: refs/tags/"), Kind: "tag"})
		}
	}
	return labels
}

// GraphPage is one page of laid-out rows.
type GraphPage struct {
	Rows    []Row  `json:"rows"`
	Offset  int    `json:"offset"`
	Total   int    `json:"total"`
	HasMore bool   `json:"hasMore"`
	Key     string `json:"key"`
}

// PageOpts selects a page.
type PageOpts struct {
	Offset int
	Limit  int
	Order  string // "date" (default) or "topo"
	WIP    bool   // prepend the uncommitted-changes row
}

// Grapher caches lane snapshots so sequential pages continue where the
// previous one stopped without re-reading the log.
type Grapher struct {
	mu    sync.Mutex
	key   string
	total int
	snaps map[int]Layout
}

func orderFlag(o string) string {
	if o == "topo" {
		return "--topo-order"
	}
	return "--date-order"
}

func (r Repo) refArgs(ctx context.Context) ([]string, string) {
	args := []string{"--branches", "--remotes", "--tags"}
	head := r.HeadOID(ctx)
	if head != "" {
		args = append(args, "HEAD")
	}
	return args, head
}

func (r Repo) fingerprint(ctx context.Context, head string) (string, error) {
	out, err := r.read(ctx, "for-each-ref", "--format=%(objectname) %(refname)", "refs/heads", "refs/remotes", "refs/tags")
	if err != nil {
		return "", err
	}
	h := sha1.New()
	h.Write(out)
	h.Write([]byte("\nHEAD " + head))
	return hex.EncodeToString(h.Sum(nil))[:16], nil
}

// Page returns rows [Offset, Offset+Limit) of the graph.
func (g *Grapher) Page(ctx context.Context, r Repo, o PageOpts) (*GraphPage, error) {
	if o.Limit <= 0 || o.Limit > 2000 {
		o.Limit = 400
	}
	refs, head := r.refArgs(ctx)
	fp, err := r.fingerprint(ctx, head)
	if err != nil {
		return nil, err
	}
	key := fp + "/" + o.Order + "/" + strconv.FormatBool(o.WIP)

	g.mu.Lock()
	defer g.mu.Unlock()
	if g.key != key || g.snaps == nil {
		// Count first and only then publish the new key: a cancelled or failed count must never be
		// cached, otherwise the graph would stay truncated until the refs change.
		total := 0
		if len(refs) > 3 || head != "" || hasAnyRef(ctx, r) {
			args := append([]string{"rev-list", "--count"}, refs...)
			out, err := r.read(ctx, args...)
			if err != nil {
				return nil, err
			}
			total, _ = strconv.Atoi(strings.TrimSpace(string(out)))
		}
		if o.WIP {
			total++
		}
		g.key = key
		g.snaps = map[int]Layout{0: {}}
		g.total = total
	}
	page := &GraphPage{Offset: o.Offset, Total: g.total, Key: key, Rows: []Row{}}

	wipRows := 0
	if o.WIP {
		wipRows = 1
	}
	st, ok := g.snaps[o.Offset]
	if !ok {
		// Cold jump: replay the log up to the offset with a minimal format.
		st = Layout{}
		if o.WIP {
			st.Next(Commit{Hash: WIPHash, Parents: parentsOf(head), WIP: true})
		}
		want := o.Offset - wipRows
		if want > 0 {
			args := append([]string{"log", orderFlag(o.Order), "-z", "--format=%H%x1f%P", "--max-count=" + strconv.Itoa(want)}, refs...)
			out, err := r.read(ctx, args...)
			if err != nil {
				return nil, err
			}
			for _, rec := range strings.Split(string(out), "\x00") {
				rec = strings.TrimLeft(rec, "\n")
				if rec == "" {
					continue
				}
				h, ps, _ := strings.Cut(rec, "\x1f")
				st.Next(Commit{Hash: h, Parents: strings.Fields(ps)})
			}
		}
		g.snaps[o.Offset] = st.Clone()
	}
	st = st.Clone()

	need := o.Limit
	if o.Offset == 0 && o.WIP {
		page.Rows = append(page.Rows, st.Next(Commit{Hash: WIPHash, Parents: parentsOf(head), Subject: "Uncommitted changes", WIP: true}))
		need--
	}
	skip := o.Offset - wipRows
	if skip < 0 {
		skip = 0
	}
	if need > 0 && (head != "" || len(refs) > 3 || hasAnyRef(ctx, r)) {
		args := append([]string{"log", orderFlag(o.Order), "-z", "--decorate=full", "--format=" + logFormat,
			"--skip=" + strconv.Itoa(skip), "--max-count=" + strconv.Itoa(need)}, refs...)
		out, err := r.read(ctx, args...)
		if err != nil {
			return nil, err
		}
		for _, c := range ParseLog(out) {
			page.Rows = append(page.Rows, st.Next(c))
		}
	}
	end := o.Offset + len(page.Rows)
	g.snaps[end] = st.Clone()
	page.HasMore = end < g.total
	return page, nil
}

func parentsOf(head string) []string {
	if head == "" {
		return []string{}
	}
	return []string{head}
}

func hasAnyRef(ctx context.Context, r Repo) bool {
	out, err := r.read(ctx, "for-each-ref", "--count=1", "--format=%(refname)", "refs/heads", "refs/remotes", "refs/tags")
	return err == nil && len(strings.TrimSpace(string(out))) > 0
}
