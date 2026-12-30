// Command gitdeckd is the GitDeck daemon: it serves the web UI and the
// git API on a local port so the panel works with or without the Mac app.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"strconv"
	"syscall"
	"time"

	"gitdeck/internal/accounts"
	"gitdeck/internal/config"
	"gitdeck/internal/server"
	"gitdeck/web"
)

// version is the released version; make overrides it with -X main.version=...
var version = "0.1.0"

func main() {
	log.SetFlags(log.LstdFlags | log.Lmsgprefix)
	log.SetPrefix("gitdeckd: ")

	cmd := "serve"
	args := os.Args[1:]
	if len(args) > 0 && isVersionFlag(args[0]) {
		fmt.Println(versionLine())
		return
	}
	if len(args) > 0 && len(args[0]) > 0 && args[0][0] != '-' {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "serve":
		os.Exit(serve(args))
	case "token":
		os.Exit(token(args))
	case "credential":
		os.Exit(credential(args))
	case "version":
		fmt.Println(versionLine())
	case "help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", cmd)
		usage()
		os.Exit(2)
	}
}

// versionLine is what `gitdeckd --version` prints, e.g. "gitdeckd 0.1.0".
func versionLine() string { return "gitdeckd " + version }

func isVersionFlag(a string) bool { return a == "--version" || a == "-version" || a == "-v" }

func usage() {
	fmt.Print(`gitdeckd - GitDeck daemon

Usage:
  gitdeckd [serve] [--home DIR] [--bind ADDR] [--port N] [--ui DIR]
  gitdeckd token  [--home DIR]     print the access token (needed when bound beyond localhost)
  gitdeckd version | --version
  gitdeckd credential [--home DIR] get   git credential helper for connected accounts (GitDeck sets it up itself)

Environment:
  GITDECK_HOME   data directory (same as --home)
  GITDECK_PORT   port to listen on (same as --port; the flag wins)

Config lives in $GITDECK_HOME or ~/Library/Application Support/gitdeck/config.json.
The flags and variables apply to this run only; they are not written to config.json.
`)
}

func loadConfig(fs *flag.FlagSet, args []string) (*config.Config, string, error) {
	home := fs.String("home", "", "data directory (default $GITDECK_HOME or ~/Library/Application Support/gitdeck)")
	bind := fs.String("bind", "", "address to listen on (overrides config; non-loopback requires the token)")
	port := fs.Int("port", 0, "port to listen on (overrides $GITDECK_PORT and config)")
	ui := fs.String("ui", "", "serve the web UI from this directory instead of the embedded copy (development)")
	if err := fs.Parse(args); err != nil {
		return nil, "", err
	}
	h := *home
	if h == "" {
		var err error
		if h, err = config.Home(); err != nil {
			return nil, "", err
		}
	}
	cfg, err := config.Load(h)
	if err != nil {
		return nil, "", err
	}
	// Precedence: --port flag, then GITDECK_PORT, then config.json.
	envPort, err := config.PortFromEnv(os.Getenv)
	if err != nil {
		return nil, "", err
	}
	p := *port
	if p == 0 {
		p = envPort
	}
	cfg.Override(*bind, p)
	uiDir = *ui
	return cfg, h, nil
}

// uiDir is set by --ui; empty means use the embedded UI.
var uiDir string

func token(args []string) int {
	fs := flag.NewFlagSet("token", flag.ContinueOnError)
	cfg, _, err := loadConfig(fs, args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	fmt.Println(cfg.Token)
	return 0
}

// credential is what git runs to get the login of a connected GitHub or GitLab account.
func credential(args []string) int {
	fs := flag.NewFlagSet("credential", flag.ContinueOnError)
	id := fs.String("id", "", "answer only with this connected account")
	cfg, _, err := loadConfig(fs, args)
	if err == nil {
		err = accounts.New(cfg).Credential(context.Background(), *id, fs.Arg(0), os.Stdin, os.Stdout)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "gitdeck:", err)
		return 1
	}
	return 0
}

func serve(args []string) int {
	t0 := time.Now()
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	cfg, home, err := loadConfig(fs, args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	tune()

	addr := net.JoinHostPort(cfg.Bind, strconv.Itoa(cfg.Port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: cannot listen on %s: %v\nAnother gitdeckd may already be running; try `make down` or pick another port with --port.\n", addr, err)
		return 1
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv := server.New(server.Options{Cfg: cfg, UI: uiFS(), Version: version})
	if err := srv.Start(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	httpSrv := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(sctx)
	}()
	go idleTrim(ctx)

	log.Printf("version %s, home %s", version, home)
	log.Printf("listening on http://%s (ready in %s)", addr, time.Since(t0).Round(time.Millisecond))
	if !isLoopback(cfg.Bind) {
		log.Printf("WARNING: bound to %s, reachable from the network. Sign-in with the access token is required (run `gitdeckd token`).", cfg.Bind)
	}
	if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	srv.Close()
	log.Printf("stopped")
	return 0
}

func uiFS() fs.FS {
	if uiDir != "" {
		return os.DirFS(uiDir)
	}
	return web.FS()
}

func isLoopback(b string) bool {
	if b == "" || b == "localhost" {
		return true
	}
	ip := net.ParseIP(b)
	return ip != nil && ip.IsLoopback()
}

// tune keeps the resident set small and lifts the descriptor limit
// (macOS kqueue needs one descriptor per watched directory).
func tune() {
	debug.SetGCPercent(50)
	debug.SetMemoryLimit(160 << 20)
	var rl syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &rl); err == nil {
		want := uint64(10240)
		if rl.Max != 0 && rl.Max < want {
			want = rl.Max
		}
		if rl.Cur < want {
			rl.Cur = want
			_ = syscall.Setrlimit(syscall.RLIMIT_NOFILE, &rl)
		}
	}
}

// idleTrim hands freed heap back to the OS once in a while.
func idleTrim(ctx context.Context) {
	t := time.NewTicker(45 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			debug.FreeOSMemory()
		}
	}
}
