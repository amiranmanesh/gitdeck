package gitx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// RemoteURLs lists the fetch and push addresses of every remote.
func (r Repo) RemoteURLs(ctx context.Context) []string {
	out, err := r.read(ctx, "config", "--get-regexp", `^remote\..*\.(push)?url$`)
	if err != nil {
		return nil
	}
	var urls []string
	for _, l := range strings.Split(string(out), "\n") {
		if _, u, ok := strings.Cut(l, " "); ok {
			urls = append(urls, u)
		}
	}
	return urls
}

// progressWriter keeps the tail of git's stderr and reports each progress line.
type progressWriter struct {
	line []byte
	tail []string
	on   func(string)
}

func (w *progressWriter) Write(p []byte) (int, error) {
	for _, b := range p {
		if b != '\r' && b != '\n' {
			if len(w.line) < 4096 {
				w.line = append(w.line, b)
			}
			continue
		}
		l := string(bytes.TrimSpace(w.line))
		w.line = w.line[:0]
		if l == "" {
			continue
		}
		w.on(l)
		if b == '\n' {
			w.tail = append(w.tail, l)
			if len(w.tail) > 12 {
				w.tail = w.tail[1:]
			}
		}
	}
	return len(p), nil
}

// Clone copies a remote repository into dest, a folder that must not exist yet.
// A failed or cancelled clone leaves nothing behind.
func Clone(ctx context.Context, url, dest string, config []string, progress func(string)) (err error) {
	if err := os.Mkdir(dest, 0o755); err != nil { // atomic, so the clean-up below only ever removes our own folder
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("%s already exists", dest)
		}
		return err
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(dest)
		}
	}()
	args := append(configArgs(config), "clone", "--progress", "--", url, dest)
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Env = baseEnv(true)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 3 * time.Second
	w := &progressWriter{on: progress}
	cmd.Stderr = w
	runErr := cmd.Run()
	_, _ = w.Write([]byte("\n"))
	if runErr != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &Error{Args: []string{"clone"}, Out: strings.Join(w.tail, "\n"), Code: cmd.ProcessState.ExitCode()}
	}
	return nil
}
