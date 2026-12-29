// Package accounts signs in to GitHub and GitLab (hosted or self-managed), lists the
// repositories of an account and answers git's credential question for its server.
package accounts

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"gitdeck/internal/config"
	"gitdeck/internal/findbin"
)

// Ways to sign in.
const (
	MethodToken = "token" // a personal access token
	MethodCLI   = "cli"   // the login of the gh or glab command line tool
)

// Error codes the HTTP layer turns into status codes.
const (
	CodeBadRequest = "bad_request"
	CodeSignIn     = "sign_in" // the server refused the token
	CodeServer     = "server"  // the server is unreachable or answered nonsense
	CodeNotFound   = "no_connection"
)

// Error is a user-facing failure.
type Error struct{ Code, Msg, Hint string }

func (e *Error) Error() string { return e.Msg }

func badRequest(msg string) error { return &Error{Code: CodeBadRequest, Msg: msg} }

// Service manages the connected accounts. It is safe for concurrent use.
type Service struct {
	cfg     *config.Config
	secrets secretStore
	http    *http.Client
}

// New creates the service for a GitDeck home.
func New(cfg *config.Config) *Service {
	return &Service{
		cfg: cfg, secrets: newSecretStore(cfg.Dir()),
		http: &http.Client{
			Timeout:       25 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

func newID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func checkKind(kind string) error {
	if kind != GitHub && kind != GitLab {
		return badRequest("The server type must be github or gitlab.")
	}
	return nil
}

func (s *Service) find(id string) (config.Connection, error) {
	for _, c := range s.cfg.ConnectionList() {
		if c.ID == id {
			return c, nil
		}
	}
	return config.Connection{}, &Error{Code: CodeNotFound, Msg: "This account is not connected any more."}
}

// Get returns one connection.
func (s *Service) Get(id string) (config.Connection, error) { return s.find(id) }

// List returns every connected account.
func (s *Service) List() []config.Connection { return s.cfg.ConnectionList() }

// Options tells the UI which ways to sign in work for a server and where its pages are.
type Options struct {
	URL      string `json:"url"`
	CLI      string `json:"cli"`      // gh or glab
	CLIFound bool   `json:"cliFound"` // the tool is installed
	CLIReady bool   `json:"cliReady"` // and signed in to this server
	TokenURL string `json:"tokenUrl"` // the page that creates a token, already filled in
}

const (
	githubScopes = "repo"
	gitlabScopes = "read_api read_repository write_repository"
)

// Options looks up the ways to sign in to a server.
func (s *Service) Options(ctx context.Context, kind, rawURL string) (*Options, error) {
	if err := checkKind(kind); err != nil {
		return nil, err
	}
	base, err := NormalizeURL(kind, rawURL)
	if err != nil {
		return nil, err
	}
	o := &Options{URL: base, CLI: cliName(kind)}
	if kind == GitLab {
		o.TokenURL = base + "/-/user_settings/personal_access_tokens?" + url.Values{"name": {"GitDeck"}, "scopes": {strings.ReplaceAll(gitlabScopes, " ", ",")}}.Encode()
	} else {
		o.TokenURL = base + "/settings/tokens/new?" + url.Values{"description": {"GitDeck"}, "scopes": {githubScopes}}.Encode()
	}
	o.CLIFound = findbin.Find(o.CLI, "") != ""
	if o.CLIFound {
		_, _, err := cliCredential(ctx, kind, base)
		o.CLIReady = err == nil
	}
	return o, nil
}

// Connect signs in with a token, or with the login gh or glab already has.
func (s *Service) Connect(ctx context.Context, kind, rawURL, method, token string) (config.Connection, error) {
	var none config.Connection
	if err := checkKind(kind); err != nil {
		return none, err
	}
	base, err := NormalizeURL(kind, rawURL)
	if err != nil {
		return none, err
	}
	switch method {
	case MethodToken:
		token = strings.TrimSpace(token)
		if !tokenRe.MatchString(token) {
			return none, badRequest("That does not look like an access token.")
		}
		return s.save(ctx, kind, base, method, token)
	case MethodCLI:
		_, tok, err := cliCredential(ctx, kind, base)
		if err != nil {
			return none, err
		}
		return s.save(ctx, kind, base, method, tok)
	}
	return none, badRequest("The sign-in method must be token or cli.")
}

var tokenRe = regexp.MustCompile(`^[\x21-\x7e]{8,1000}$`)

// save checks who the token belongs to and stores the connection. Signing in again to
// the same account replaces it.
func (s *Service) save(ctx context.Context, kind, base, method, token string) (config.Connection, error) {
	u, err := s.user(ctx, kind, base, token)
	if err != nil {
		return config.Connection{}, err
	}
	c := config.Connection{Kind: kind, URL: base, Login: u.Login, Name: u.Name, Method: method, UseGit: true}
	for _, old := range s.cfg.ConnectionList() {
		if old.Kind == kind && old.URL == base && strings.EqualFold(old.Login, u.Login) {
			c.ID, c.UseGit = old.ID, old.UseGit
		}
	}
	if c.ID == "" {
		if c.ID, err = newID(); err != nil {
			return config.Connection{}, err
		}
	}
	if method == MethodCLI {
		err = s.secrets.del(c.ID) // gh or glab keeps the token; GitDeck stores none
	} else {
		err = s.secrets.put(c.ID, token)
	}
	if err != nil {
		return config.Connection{}, err
	}
	return c, s.cfg.PutConnection(c)
}

// SetUseGit turns the credential helper for one account on or off.
func (s *Service) SetUseGit(id string, on bool) (config.Connection, error) {
	c, err := s.find(id)
	if err != nil {
		return c, err
	}
	c.UseGit = on
	return c, s.cfg.PutConnection(c)
}

// Remove disconnects an account and deletes its token from the keychain.
func (s *Service) Remove(id string) error {
	if _, err := s.find(id); err != nil {
		return err
	}
	if err := s.secrets.del(id); err != nil {
		return err
	}
	return s.cfg.RemoveConnection(id)
}

// token returns the token of a connection.
func (s *Service) token(ctx context.Context, c config.Connection) (string, error) {
	if c.Method == MethodCLI {
		_, tok, err := cliCredential(ctx, c.Kind, c.URL)
		return tok, err
	}
	tok, err := s.secrets.get(c.ID)
	if errors.Is(err, errNoSecret) {
		return "", &Error{Code: CodeSignIn, Msg: "The saved token for " + hostOf(c.URL) + " is gone.", Hint: "Connect the account again."}
	}
	return tok, err
}

// ---- gh and glab -------------------------------------------------------------------

func cliName(kind string) string {
	if kind == GitLab {
		return "glab"
	}
	return "gh"
}

// cliCredential asks gh or glab for its login the way git does. Both tools renew
// their own tokens when needed.
func cliCredential(ctx context.Context, kind, base string) (user, token string, err error) {
	name := cliName(kind)
	bin := findbin.Find(name, "")
	host := hostOf(base)
	login := name + " auth login --hostname " + host
	if bin == "" {
		return "", "", &Error{Code: CodeSignIn, Msg: "The " + name + " command line tool is not installed.", Hint: "Install it with `brew install " + name + "`, then run `" + login + "`."}
	}
	u, _ := url.Parse(base)
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "auth", "git-credential", "get")
	cmd.Dir = os.TempDir()
	cmd.Stdin = strings.NewReader("protocol=" + u.Scheme + "\nhost=" + host + "\n\n")
	cmd.WaitDelay = 2 * time.Second
	var out bytes.Buffer
	cmd.Stdout = &out
	runErr := cmd.Run()
	f := parseCredential(&out)
	if runErr != nil || f["password"] == "" {
		return "", "", &Error{Code: CodeSignIn, Msg: name + " is not signed in to " + host + ".", Hint: "Run `" + login + "` in a terminal."}
	}
	return f["username"], f["password"], nil
}

func parseCredential(r io.Reader) map[string]string {
	f := map[string]string{}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), "=")
		if !ok {
			break
		}
		f[k] = v
	}
	return f
}

// ---- git ---------------------------------------------------------------------------

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// helperConfig makes git ask GitDeck, and only GitDeck, about one server. The empty value
// drops the helpers configured before it; otherwise git would also hand GitDeck's token to
// them (for example osxkeychain) to store. With an id only that account answers.
func (s *Service) helperConfig(origin, id string) ([]string, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	helper := "!" + shellQuote(exe) + " credential --home " + shellQuote(s.cfg.Dir())
	if id != "" {
		helper += " --id " + id
	}
	return []string{"credential." + origin + ".helper=", "credential." + origin + ".helper=" + helper}, nil
}

// CloneConfig is GitConfig for a clone the user started from one account. It works even
// when the account is not used for the everyday fetch, pull and push.
func (s *Service) CloneConfig(c config.Connection) ([]string, error) {
	return s.helperConfig(originOf(c.URL), c.ID)
}

// GitConfig returns the `git -c` values that make git ask GitDeck for the credentials of
// connected servers. remotes are the addresses about to be used. Other servers keep the
// user's own credential helpers.
func (s *Service) GitConfig(remotes []string) ([]string, error) {
	used := map[string]bool{}
	for _, r := range remotes {
		if u, err := url.Parse(r); err == nil && u.Host != "" {
			used[u.Scheme+"://"+strings.ToLower(u.Host)] = true
		}
	}
	var out []string
	done := map[string]bool{}
	for _, c := range s.cfg.ConnectionList() {
		origin := originOf(c.URL)
		if !c.UseGit || !used[origin] {
			continue
		}
		if !done[origin] {
			done[origin] = true
			h, err := s.helperConfig(origin, "")
			if err != nil {
				return nil, err
			}
			out = append(out, h...)
		}
	}
	return out, nil
}

func originOf(base string) string {
	u, err := url.Parse(base)
	if err != nil {
		return base
	}
	return u.Scheme + "://" + u.Host
}

// Credential answers `git credential` for a connected server. It runs in its own short
// process started by git.
func (s *Service) Credential(ctx context.Context, id, op string, in io.Reader, out io.Writer) error {
	if op != "get" {
		return nil // nothing to store or erase
	}
	f := parseCredential(in)
	origin := f["protocol"] + "://" + strings.ToLower(f["host"])
	var pick *config.Connection
	for _, c := range s.cfg.ConnectionList() {
		if originOf(c.URL) != origin || (id != "" && c.ID != id) || (id == "" && !c.UseGit) {
			continue
		}
		if pick == nil || strings.EqualFold(c.Login, f["username"]) {
			pick = &c
		}
	}
	if pick == nil {
		return nil
	}
	user, tok := pick.Login, ""
	if pick.Method == MethodCLI {
		u, t, err := cliCredential(ctx, pick.Kind, pick.URL)
		if err != nil {
			return err
		}
		if u != "" {
			user = u
		}
		tok = t
	} else {
		t, err := s.secrets.get(pick.ID)
		if err != nil {
			return err
		}
		tok = t
	}
	_, err := fmt.Fprintf(out, "username=%s\npassword=%s\n", user, tok)
	return err
}
