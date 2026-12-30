package accounts

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Kinds of Git servers.
const (
	GitHub = "github"
	GitLab = "gitlab"
)

// Repo is one repository an account can reach.
type Repo struct {
	FullName string `json:"fullName"` // owner/name, on GitLab with every subgroup
	Name     string `json:"name"`
	About    string `json:"about,omitempty"`
	Private  bool   `json:"private,omitempty"`
	Archived bool   `json:"archived,omitempty"`
	Updated  string `json:"updated,omitempty"`
}

// NormalizeURL cleans a server address typed by the user: "git.example.com" becomes
// "https://git.example.com". An empty value means the public server.
func NormalizeURL(kind, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = "https://" + kind + ".com"
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || !hostRe.MatchString(u.Host) {
		return "", badRequest("That is not a server address. Enter it like https://gitlab.example.com")
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return "", badRequest("The server address must start with https:// or http://")
	}
	if u.User != nil {
		return "", badRequest("Leave the user name and password out of the server address.")
	}
	p := strings.Trim(u.Path, "/")
	if p != "" && !pathRe.MatchString(p) {
		return "", badRequest("The path in that server address is not valid.")
	}
	out := u.Scheme + "://" + strings.ToLower(u.Host)
	if p != "" {
		out += "/" + p
	}
	return out, nil
}

var (
	hostRe = regexp.MustCompile(`^(\[[0-9A-Fa-f:.]+\]|[A-Za-z0-9.-]+)(:[0-9]{1,5})?$`)
	pathRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*(/[A-Za-z0-9_][A-Za-z0-9._-]*)*$`)
	// owner/name; GitHub and GitLab allow a leading dot in the name (".github").
	fullNameRe = regexp.MustCompile(`^[A-Za-z0-9_.][A-Za-z0-9._-]*(/[A-Za-z0-9_.][A-Za-z0-9._-]*)+$`)
)

// CloneURL builds the HTTPS address of a repository from its full name, so the browser
// can never make the daemon clone from somewhere else.
func CloneURL(base, fullName string) (string, error) {
	bad := !fullNameRe.MatchString(fullName)
	for _, seg := range strings.Split(fullName, "/") {
		bad = bad || seg == "." || seg == ".."
	}
	if bad {
		return "", badRequest("That repository name is not valid.")
	}
	return base + "/" + fullName + ".git", nil
}

func apiBase(kind, base string) string {
	if kind == GitLab {
		return base + "/api/v4"
	}
	if base == "https://github.com" {
		return "https://api.github.com"
	}
	if host, ok := strings.CutPrefix(base, "https://"); ok && strings.HasSuffix(host, ".ghe.com") {
		return "https://api." + host
	}
	return base + "/api/v3"
}

func hostOf(base string) string {
	u, err := url.Parse(base)
	if err != nil {
		return base
	}
	return u.Host
}

// netError explains why a server could not be reached.
func netError(base string, err error) error {
	host := hostOf(base)
	var cert *tls.CertificateVerificationError
	switch {
	case errors.Is(err, context.Canceled):
		return err
	case errors.As(err, &cert):
		return &Error{Code: CodeServer, Msg: "The certificate of " + host + " is not trusted.", Hint: "If your company uses its own certificate authority, add its root certificate to Keychain Access and mark it as trusted."}
	case errors.Is(err, context.DeadlineExceeded):
		return &Error{Code: CodeServer, Msg: host + " did not answer in time.", Hint: "Check the address, your network and your VPN."}
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return &Error{Code: CodeServer, Msg: "Could not reach " + host + ": " + err.Error(), Hint: "Check the address, your network and your VPN."}
}

// do sends one request and decodes the JSON answer. Redirects are not followed, so a
// token never travels to another address.
func (s *Service) do(ctx context.Context, base, addr, token string, out any) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "GitDeck")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := s.http.Do(req)
	if err != nil {
		return nil, netError(base, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return resp, netError(base, err)
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		e := &Error{Code: CodeServer, Msg: hostOf(base) + " sent GitDeck to another address."}
		if u, err := resp.Location(); err == nil {
			e.Hint = "Use the server's final address, probably " + u.Scheme + "://" + u.Host
		}
		return resp, e
	}
	if jerr := json.Unmarshal(b, out); jerr != nil && resp.StatusCode < 300 {
		return resp, &Error{Code: CodeServer, Msg: hostOf(base) + " did not answer like a Git server.", Hint: "Check the address. It is the one you open in the browser, without the path of a project."}
	}
	return resp, nil
}

func (s *Service) get(ctx context.Context, kind, base, path, token string, out any) (*http.Response, error) {
	resp, err := s.do(ctx, base, apiBase(kind, base)+path, token, out)
	if err != nil {
		return resp, err
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return resp, &Error{Code: CodeSignIn, Msg: hostOf(base) + " did not accept the token.", Hint: "The token may be wrong, expired or revoked. Create a new one and connect again."}
	case resp.StatusCode == http.StatusForbidden && resp.Header.Get("X-RateLimit-Remaining") == "0":
		return resp, &Error{Code: CodeServer, Msg: hostOf(base) + " limits the number of requests. Try again later."}
	case resp.StatusCode == http.StatusForbidden:
		return resp, &Error{Code: CodeSignIn, Msg: hostOf(base) + " refused access.", Hint: "The token is missing a scope. Create a new one from the link in Settings, Accounts."}
	case resp.StatusCode == http.StatusNotFound:
		return resp, &Error{Code: CodeServer, Msg: hostOf(base) + " has no API at this address.", Hint: "Check the server type and the address."}
	case resp.StatusCode >= 300:
		return resp, &Error{Code: CodeServer, Msg: fmt.Sprintf("%s answered with error %d.", hostOf(base), resp.StatusCode)}
	}
	return resp, nil
}

type forgeUser struct{ Login, Name string }

func (s *Service) user(ctx context.Context, kind, base, token string) (forgeUser, error) {
	var u struct {
		Login    string `json:"login"`    // GitHub
		Username string `json:"username"` // GitLab
		Name     string `json:"name"`
	}
	resp, err := s.get(ctx, kind, base, "/user", token, &u)
	if err != nil {
		return forgeUser{}, err
	}
	login := u.Login
	if kind == GitLab {
		login = u.Username
	}
	if login == "" {
		return forgeUser{}, &Error{Code: CodeServer, Msg: hostOf(base) + " did not say who you are.", Hint: "Check the server type and the address."}
	}
	// Classic and OAuth tokens list their scopes; without "repo" private repositories and
	// pushes would fail later. Fine-grained and app tokens have permissions instead.
	scopes := resp.Header.Get("X-OAuth-Scopes")
	scoped := scopes != "" || strings.HasPrefix(token, "ghp_") || strings.HasPrefix(token, "gho_")
	if kind == GitHub && scoped && !hasScope(scopes, "repo") {
		return forgeUser{}, &Error{Code: CodeSignIn, Msg: "This GitHub token has no repo scope.", Hint: "Create a token with the repo scope, or a fine-grained token with Contents: read and write."}
	}
	return forgeUser{Login: login, Name: u.Name}, nil
}

func hasScope(list, want string) bool {
	for _, s := range strings.Split(list, ",") {
		if strings.TrimSpace(s) == want {
			return true
		}
	}
	return false
}

const perPage = 50

func (s *Service) repoPage(ctx context.Context, kind, base, token, q string, page int) ([]Repo, bool, error) {
	v := url.Values{"page": {strconv.Itoa(page)}, "per_page": {strconv.Itoa(perPage)}}
	if kind == GitLab {
		v.Set("membership", "true")
		v.Set("order_by", "last_activity_at")
		if q != "" {
			v.Set("search", q)
			v.Set("search_namespaces", "true")
		}
		var ps []struct {
			Path       string `json:"path"`
			Full       string `json:"path_with_namespace"`
			About      string `json:"description"`
			Visibility string `json:"visibility"`
			Archived   bool   `json:"archived"`
			Updated    string `json:"last_activity_at"`
		}
		if _, err := s.get(ctx, kind, base, "/projects?"+v.Encode(), token, &ps); err != nil {
			return nil, false, err
		}
		out := make([]Repo, 0, len(ps))
		for _, p := range ps {
			out = append(out, Repo{FullName: p.Full, Name: p.Path, About: p.About, Private: p.Visibility != "public", Archived: p.Archived, Updated: p.Updated})
		}
		return out, len(ps) == perPage, nil
	}
	v.Set("sort", "pushed")
	var rs []struct {
		Name     string `json:"name"`
		Full     string `json:"full_name"`
		About    string `json:"description"`
		Private  bool   `json:"private"`
		Archived bool   `json:"archived"`
		Updated  string `json:"pushed_at"`
	}
	if _, err := s.get(ctx, kind, base, "/user/repos?"+v.Encode(), token, &rs); err != nil {
		return nil, false, err
	}
	out := make([]Repo, 0, len(rs))
	for _, r := range rs {
		out = append(out, Repo{FullName: r.Full, Name: r.Name, About: r.About, Private: r.Private, Archived: r.Archived, Updated: r.Updated})
	}
	return out, len(rs) == perPage, nil
}

// githubSearchPages bounds a GitHub name search: its list has no search parameter, so
// the newest pages are read and filtered here.
// ponytail: 500 newest repositories; use the search API if someone has more.
const githubSearchPages = 10

// Repos lists the repositories of an account, newest first.
func (s *Service) Repos(ctx context.Context, id, q string, page int) (repos []Repo, more bool, err error) {
	c, err := s.find(id)
	if err != nil {
		return nil, false, err
	}
	token, err := s.token(ctx, c)
	if err != nil {
		return nil, false, err
	}
	q = strings.ToLower(strings.TrimSpace(q))
	if page < 1 {
		page = 1
	}
	if c.Kind == GitLab || q == "" {
		return s.repoPage(ctx, c.Kind, c.URL, token, q, page)
	}
	out := []Repo{}
	for p := 1; p <= githubSearchPages; p++ {
		rs, next, err := s.repoPage(ctx, c.Kind, c.URL, token, "", p)
		if err != nil {
			return nil, false, err
		}
		for _, r := range rs {
			if strings.Contains(strings.ToLower(r.FullName), q) {
				out = append(out, r)
			}
		}
		if !next {
			break
		}
	}
	return out, false, nil
}
