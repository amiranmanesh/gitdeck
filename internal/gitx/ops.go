package gitx

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Op is a request to change a repository. Only fields relevant to the named
// operation are read.
type Op struct {
	Name string `json:"op"`

	Paths          []string `json:"paths,omitempty"`
	UntrackedPaths []string `json:"untrackedPaths,omitempty"`
	All            bool     `json:"all,omitempty"`
	Path           string   `json:"path,omitempty"`
	Hunk           int      `json:"hunk"`
	HunkHeader     string   `json:"hunkHeader,omitempty"`

	Message string `json:"message,omitempty"`
	Amend   bool   `json:"amend,omitempty"`

	Ref      string `json:"ref,omitempty"`
	Name2    string `json:"name,omitempty"`    // branch/tag name, new name
	NewName  string `json:"newName,omitempty"` // rename target
	Start    string `json:"start,omitempty"`   // start point for create
	Mode     string `json:"mode,omitempty"`    // merge: ff|noff|squash, reset: soft|mixed|hard, pull: merge|rebase|ffonly
	Remote   string `json:"remote,omitempty"`
	Branch   string `json:"branch,omitempty"`
	Index    int    `json:"index"`
	Mainline int    `json:"mainline,omitempty"`

	Checkout   bool   `json:"checkout,omitempty"`
	Detach     bool   `json:"detach,omitempty"`
	Track      bool   `json:"track,omitempty"`
	Force      bool   `json:"force,omitempty"`
	Prune      bool   `json:"prune,omitempty"`
	SetUp      bool   `json:"setUpstream,omitempty"`
	Untracked  bool   `json:"includeUntracked,omitempty"`
	Tags       bool   `json:"tags,omitempty"`
	Confirm    bool   `json:"confirm,omitempty"`
	Annotation string `json:"annotation,omitempty"`
}

// ErrConfirm is returned when a destructive operation arrives without confirm=true.
var ErrConfirm = errors.New("this operation is destructive and needs confirmation")

// Destructive reports whether the op needs an explicit confirmation.
func (o Op) Destructive() bool {
	switch o.Name {
	case "discard", "discard-hunk", "branch-delete", "remote-branch-delete", "stash-drop", "tag-delete", "remote-tag-delete":
		return true
	case "reset":
		return o.Mode == "hard"
	case "push":
		return o.Force
	}
	return false
}

func checkPaths(ps []string) error {
	for _, p := range ps {
		if err := CheckPath(p); err != nil {
			return err
		}
	}
	return nil
}

// Do executes an operation and returns git's output text.
func (r Repo) Do(ctx context.Context, o Op) (string, error) {
	if o.Destructive() && !o.Confirm {
		return "", ErrConfirm
	}
	if err := checkPaths(o.Paths); err != nil {
		return "", err
	}
	if err := checkPaths(o.UntrackedPaths); err != nil {
		return "", err
	}
	for _, s := range []string{o.Ref, o.Start, o.Remote, o.Branch} {
		if s != "" {
			if err := CheckRef(s); err != nil {
				return "", err
			}
		}
	}

	switch o.Name {
	case "stage":
		if o.All {
			return r.write(ctx, "add", "-A")
		}
		return r.write(ctx, append([]string{"add", "--"}, o.Paths...)...)
	case "unstage":
		return r.unstage(ctx, o)
	case "stage-hunk", "unstage-hunk", "discard-hunk":
		return r.hunkOp(ctx, o)
	case "discard":
		return r.discard(ctx, o)
	case "resolve-ours", "resolve-theirs":
		if err := CheckPath(o.Path); err != nil {
			return "", err
		}
		side := "--ours"
		if o.Name == "resolve-theirs" {
			side = "--theirs"
		}
		if _, err := r.write(ctx, "checkout", side, "--", o.Path); err != nil {
			return "", err
		}
		return r.write(ctx, "add", "--", o.Path)

	case "commit":
		return r.commit(ctx, o)

	case "checkout":
		if o.Ref == "" {
			return "", errors.New("ref required")
		}
		switch {
		case o.Detach:
			return r.write(ctx, "switch", "--detach", o.Ref)
		case o.Track:
			return r.write(ctx, "switch", "--track", o.Ref)
		default:
			return r.write(ctx, "switch", o.Ref)
		}
	case "branch-create":
		if err := r.CheckBranchName(ctx, o.Name2); err != nil {
			return "", err
		}
		start := o.Start
		if o.Checkout {
			args := []string{"switch", "-c", o.Name2}
			if start != "" {
				args = append(args, start)
			}
			return r.write(ctx, args...)
		}
		args := []string{"branch", o.Name2}
		if start != "" {
			args = append(args, start)
		}
		return r.write(ctx, args...)
	case "branch-rename":
		if err := r.CheckBranchName(ctx, o.NewName); err != nil {
			return "", err
		}
		if err := CheckRef(o.Name2); err != nil {
			return "", err
		}
		return r.write(ctx, "branch", "-m", o.Name2, o.NewName)
	case "branch-delete":
		if err := CheckRef(o.Name2); err != nil {
			return "", err
		}
		flag := "-d"
		if o.Force {
			flag = "-D"
		}
		return r.write(ctx, "branch", flag, o.Name2)
	case "remote-branch-delete":
		if o.Remote == "" || o.Name2 == "" {
			return "", errors.New("remote and name required")
		}
		if err := CheckRef(o.Name2); err != nil {
			return "", err
		}
		return r.write(ctx, "push", o.Remote, "--delete", o.Name2)

	case "merge":
		if o.Ref == "" {
			return "", errors.New("ref required")
		}
		args := []string{"merge", "--no-edit"}
		switch o.Mode {
		case "noff":
			args = append(args, "--no-ff")
		case "squash":
			args = append(args, "--squash")
		case "ffonly":
			args = append(args, "--ff-only")
		default:
			args = append(args, "--ff")
		}
		return r.write(ctx, append(args, o.Ref)...)
	case "rebase":
		if o.Ref == "" {
			return "", errors.New("ref required")
		}
		return r.write(ctx, "rebase", o.Ref)
	case "cherry-pick":
		args := []string{"cherry-pick"}
		if o.Mainline > 0 {
			args = append(args, "-m", strconv.Itoa(o.Mainline))
		}
		return r.write(ctx, append(args, o.Ref)...)
	case "revert":
		args := []string{"revert", "--no-edit"}
		if o.Mainline > 0 {
			args = append(args, "-m", strconv.Itoa(o.Mainline))
		}
		return r.write(ctx, append(args, o.Ref)...)
	case "reset":
		switch o.Mode {
		case "soft", "mixed", "hard":
		default:
			return "", errors.New("mode must be soft, mixed or hard")
		}
		if o.Ref == "" {
			return "", errors.New("ref required")
		}
		return r.write(ctx, "reset", "--"+o.Mode, o.Ref)

	case "continue", "abort", "skip":
		return r.sequence(ctx, o.Name)

	case "stash-push":
		args := []string{"stash", "push"}
		if o.Untracked {
			args = append(args, "-u")
		}
		if o.Message != "" {
			args = append(args, "-m", o.Message)
		}
		if len(o.Paths) > 0 {
			args = append(args, "--")
			args = append(args, o.Paths...)
		}
		return r.write(ctx, args...)
	case "stash-apply", "stash-pop", "stash-drop":
		if o.Index < 0 {
			return "", errors.New("invalid stash index")
		}
		verb := strings.TrimPrefix(o.Name, "stash-")
		return r.write(ctx, "stash", verb, "stash@{"+strconv.Itoa(o.Index)+"}")

	case "tag-create":
		if o.Name2 == "" {
			return "", errors.New("name required")
		}
		if _, err := r.read(ctx, "check-ref-format", "refs/tags/"+o.Name2); err != nil || strings.HasPrefix(o.Name2, "-") {
			return "", fmt.Errorf("invalid tag name %q", o.Name2)
		}
		args := []string{"tag"}
		if o.Annotation != "" {
			args = append(args, "-a", "-m", o.Annotation)
		}
		args = append(args, o.Name2)
		if o.Ref != "" {
			args = append(args, o.Ref)
		}
		return r.write(ctx, args...)
	case "tag-delete":
		if err := CheckRef(o.Name2); err != nil {
			return "", err
		}
		return r.write(ctx, "tag", "-d", o.Name2)
	case "remote-tag-delete":
		if err := CheckRef(o.Name2); err != nil || o.Remote == "" {
			return "", errors.New("remote and tag required")
		}
		return r.write(ctx, "push", o.Remote, "--delete", "refs/tags/"+o.Name2)

	case "fetch":
		args := []string{"fetch"}
		if o.Prune {
			args = append(args, "--prune")
		}
		if o.Tags {
			args = append(args, "--tags")
		}
		if o.Remote == "" {
			args = append(args, "--all")
		} else {
			args = append(args, o.Remote)
		}
		return r.write(ctx, args...)
	case "pull":
		args := []string{"pull", "--no-edit"}
		switch o.Mode {
		case "rebase":
			args = append(args, "--rebase")
		case "ffonly":
			args = append(args, "--ff-only")
		default:
			args = append(args, "--no-rebase")
		}
		if o.Remote != "" {
			args = append(args, o.Remote)
			if o.Branch != "" {
				args = append(args, o.Branch)
			}
		}
		return r.write(ctx, args...)
	case "push":
		args := []string{"push"}
		if o.SetUp {
			args = append(args, "-u")
		}
		if o.Force {
			args = append(args, "--force-with-lease")
		}
		if o.Tags {
			args = append(args, "--tags")
		}
		if o.Remote != "" {
			args = append(args, o.Remote)
			if o.Branch != "" {
				args = append(args, o.Branch)
			}
		}
		return r.write(ctx, args...)
	case "push-tag":
		if o.Remote == "" || o.Name2 == "" {
			return "", errors.New("remote and tag required")
		}
		if err := CheckRef(o.Name2); err != nil {
			return "", err
		}
		return r.write(ctx, "push", o.Remote, "refs/tags/"+o.Name2)
	}
	return "", fmt.Errorf("unknown operation %q", o.Name)
}

func (r Repo) unstage(ctx context.Context, o Op) (string, error) {
	if r.HeadOID(ctx) == "" { // unborn branch: nothing to restore from
		if o.All {
			return r.write(ctx, "rm", "-r", "--cached", "-q", "--", ".")
		}
		return r.write(ctx, append([]string{"rm", "-r", "--cached", "-q", "--"}, o.Paths...)...)
	}
	if o.All {
		return r.write(ctx, "reset", "-q")
	}
	return r.write(ctx, append([]string{"restore", "--staged", "--"}, o.Paths...)...)
}

func (r Repo) discard(ctx context.Context, o Op) (string, error) {
	var out string
	if len(o.Paths) > 0 {
		s, err := r.write(ctx, append([]string{"restore", "--worktree", "--"}, o.Paths...)...)
		if err != nil {
			return s, err
		}
		out = s
	}
	if len(o.UntrackedPaths) > 0 {
		s, err := r.write(ctx, append([]string{"clean", "-f", "-d", "--"}, o.UntrackedPaths...)...)
		if err != nil {
			return s, err
		}
		out += s
	}
	return out, nil
}

func (r Repo) hunkOp(ctx context.Context, o Op) (string, error) {
	if err := CheckPath(o.Path); err != nil {
		return "", err
	}
	kind := "unstaged"
	if o.Name == "unstage-hunk" {
		kind = "staged"
	}
	fd, err := r.WorkDiff(ctx, kind, o.Path)
	if err != nil {
		return "", err
	}
	if o.Hunk < 0 || o.Hunk >= len(fd.Hunks) || (o.HunkHeader != "" && fd.Hunks[o.Hunk].Header != o.HunkHeader) {
		return "", errors.New("the file changed since the diff was loaded; refresh and try again")
	}
	patch, err := fd.Patch(o.Hunk)
	if err != nil {
		return "", err
	}
	args := []string{"apply", "--recount", "--whitespace=nowarn", "-"}
	switch o.Name {
	case "stage-hunk":
		args = []string{"apply", "--cached", "--recount", "--whitespace=nowarn", "-"}
	case "unstage-hunk":
		args = []string{"apply", "--cached", "-R", "--recount", "--whitespace=nowarn", "-"}
	case "discard-hunk":
		args = []string{"apply", "-R", "--recount", "--whitespace=nowarn", "-"}
	}
	var se string
	out, err := r.run(ctx, runOpts{write: true, stdin: strings.NewReader(patch), stderr: &se}, args...)
	return joinOut(out, se), err
}

func (r Repo) commit(ctx context.Context, o Op) (string, error) {
	msg := strings.TrimSpace(o.Message)
	args := []string{"commit", "--cleanup=strip"}
	if o.Amend {
		args = append(args, "--amend")
		if msg == "" {
			args = append(args, "--no-edit")
			var se string
			out, err := r.run(ctx, runOpts{write: true, stderr: &se}, args...)
			return joinOut(out, se), err
		}
	} else if msg == "" {
		return "", errors.New("commit message is empty")
	}
	args = append(args, "-F", "-")
	var se string
	out, err := r.run(ctx, runOpts{write: true, stdin: strings.NewReader(msg + "\n"), stderr: &se}, args...)
	return joinOut(out, se), err
}

func (r Repo) sequence(ctx context.Context, action string) (string, error) {
	state := r.State(ctx)
	var cmd string
	switch state {
	case "merge":
		if action == "skip" {
			return "", errors.New("merge cannot be skipped")
		}
		cmd = "merge"
	case "rebase", "cherry-pick", "revert":
		cmd = state
	default:
		return "", errors.New("nothing is in progress")
	}
	return r.write(ctx, cmd, "--"+action)
}
