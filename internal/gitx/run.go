// Package gitx wraps the git CLI. All repository state is read from and
// written through git itself, so behaviour always matches the user's git.
package gitx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
)

// Repo is a handle to a working tree on disk.
type Repo struct {
	Path   string
	Config []string // extra `git -c` values, for example a credential helper
}

// Open returns a handle for path. It does not touch the disk.
func Open(path string) Repo { return Repo{Path: path} }

// Error is returned when git exits non-zero.
type Error struct {
	Args []string
	Out  string
	Code int
}

func (e *Error) Error() string {
	msg := strings.TrimSpace(e.Out)
	if msg == "" {
		return fmt.Sprintf("git %s failed (exit %d)", strings.Join(e.Args, " "), e.Code)
	}
	return msg
}

type runOpts struct {
	stdin  io.Reader
	write  bool  // false: set GIT_OPTIONAL_LOCKS=0 so reads never touch the index
	ok     []int // extra exit codes treated as success
	maxOut int   // 0 = default cap
	stderr *string
}

const defaultMaxOut = 64 << 20

type capWriter struct {
	buf    bytes.Buffer
	max    int
	over   bool
	cancel context.CancelFunc
}

func (w *capWriter) Write(p []byte) (int, error) {
	if w.over {
		return len(p), nil
	}
	if w.buf.Len()+len(p) > w.max {
		w.buf.Write(p[:w.max-w.buf.Len()])
		w.over = true
		if w.cancel != nil {
			w.cancel()
		}
		return len(p), nil
	}
	return w.buf.Write(p)
}

func baseEnv(write bool) []string {
	env := append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"GIT_EDITOR=true",
		"GIT_SEQUENCE_EDITOR=true",
		"GIT_PAGER=cat",
		"LC_ALL=C",
	)
	if !write {
		env = append(env, "GIT_OPTIONAL_LOCKS=0")
	}
	return env
}

// run executes git in the repository and returns stdout.
func (r Repo) run(ctx context.Context, o runOpts, args ...string) ([]byte, error) {
	full := append([]string{"-C", r.Path, "-c", "core.quotepath=false", "-c", "color.ui=false", "-c", "advice.detachedHead=false", "--no-pager"}, append(configArgs(r.Config), args...)...)
	rctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(rctx, "git", full...)
	cmd.Env = baseEnv(o.write)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	if o.stdin != nil {
		cmd.Stdin = o.stdin
	}
	max := o.maxOut
	if max == 0 {
		max = defaultMaxOut
	}
	out := &capWriter{max: max, cancel: cancel}
	var stderr bytes.Buffer
	cmd.Stdout = out
	cmd.Stderr = &stderr
	err := cmd.Run()
	if o.stderr != nil {
		*o.stderr = stderr.String()
	}
	if out.over {
		return out.buf.Bytes(), nil // truncated on purpose
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			for _, c := range o.ok {
				if ee.ExitCode() == c {
					return out.buf.Bytes(), nil
				}
			}
			msg := stderr.String()
			if strings.TrimSpace(msg) == "" {
				msg = out.buf.String()
			}
			return out.buf.Bytes(), &Error{Args: args, Out: msg, Code: ee.ExitCode()}
		}
		return nil, fmt.Errorf("git %s: %w", args[0], err)
	}
	return out.buf.Bytes(), nil
}

func configArgs(kv []string) []string {
	var out []string
	for _, c := range kv {
		out = append(out, "-c", c)
	}
	return out
}

// read runs a read-only git command.
func (r Repo) read(ctx context.Context, args ...string) ([]byte, error) {
	return r.run(ctx, runOpts{}, args...)
}

// write runs a mutating git command and returns combined stdout text.
func (r Repo) write(ctx context.Context, args ...string) (string, error) {
	var se string
	out, err := r.run(ctx, runOpts{write: true, stderr: &se}, args...)
	return joinOut(out, se), err
}

func joinOut(stdout []byte, stderr string) string {
	return strings.TrimSpace(strings.TrimSpace(string(stdout)) + "\n" + strings.TrimSpace(stderr))
}

var gitDirCache sync.Map

// GitDir returns the absolute git directory (works for worktrees and submodules).
func (r Repo) GitDir(ctx context.Context) (string, error) {
	if v, ok := gitDirCache.Load(r.Path); ok {
		return v.(string), nil
	}
	out, err := r.read(ctx, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", err
	}
	d := strings.TrimSpace(string(out))
	gitDirCache.Store(r.Path, d)
	return d, nil
}

// State reports an in-progress operation: merge, rebase, cherry-pick, revert, bisect or "".
func (r Repo) State(ctx context.Context) string {
	gd, err := r.GitDir(ctx)
	if err != nil {
		return ""
	}
	exists := func(n string) bool { _, e := os.Stat(filepath.Join(gd, n)); return e == nil }
	switch {
	case exists("rebase-merge") || exists("rebase-apply"):
		return "rebase"
	case exists("MERGE_HEAD"):
		return "merge"
	case exists("CHERRY_PICK_HEAD"):
		return "cherry-pick"
	case exists("REVERT_HEAD"):
		return "revert"
	case exists("BISECT_LOG"):
		return "bisect"
	}
	return ""
}

// HeadOID returns the commit HEAD points to, or "" on an unborn branch.
func (r Repo) HeadOID(ctx context.Context) string {
	out, err := r.read(ctx, "rev-parse", "--verify", "-q", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
