package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const cookieName = "gitdeck_session"

// isLoopbackBind reports whether the listener only accepts local connections.
func isLoopbackBind(bind string) bool {
	if bind == "" || bind == "localhost" {
		return true
	}
	ip := net.ParseIP(strings.Trim(bind, "[]"))
	return ip != nil && ip.IsLoopback()
}

func hostOnly(h string) string {
	if host, _, err := net.SplitHostPort(h); err == nil {
		return strings.Trim(host, "[]")
	}
	return strings.Trim(h, "[]")
}

func loopbackHost(h string) bool {
	switch strings.ToLower(hostOnly(h)) {
	case "127.0.0.1", "localhost", "::1":
		return true
	}
	return false
}

// sessionValue is what the cookie holds: a keyed hash of the token, never the token itself.
func sessionValue(token string) string {
	m := hmac.New(sha256.New, []byte(token))
	m.Write([]byte("gitdeck-session-v1"))
	return hex.EncodeToString(m.Sum(nil))
}

func safeEq(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// throttle slows down brute-force login attempts per client address.
type throttle struct {
	mu sync.Mutex
	m  map[string]*attempt
}

type attempt struct {
	fails int
	until time.Time
}

func newThrottle() *throttle { return &throttle{m: map[string]*attempt{}} }

func (t *throttle) blocked(ip string) time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	if a, ok := t.m[ip]; ok && time.Now().Before(a.until) {
		return time.Until(a.until)
	}
	return 0
}

func (t *throttle) fail(ip string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	a := t.m[ip]
	if a == nil {
		a = &attempt{}
		t.m[ip] = a
	}
	a.fails++
	if a.fails >= 5 {
		d := time.Duration(1<<min(a.fails-5, 4)) * 15 * time.Second
		a.until = time.Now().Add(d)
	}
}

func (t *throttle) ok(ip string) {
	t.mu.Lock()
	delete(t.m, ip)
	t.mu.Unlock()
}

func clientIP(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}

// authed reports whether the request carries a valid session cookie or bearer token.
func (s *Server) authed(r *http.Request) bool {
	if c, err := r.Cookie(cookieName); err == nil && safeEq(c.Value, s.session) {
		return true
	}
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		return safeEq(strings.TrimPrefix(h, "Bearer "), s.token)
	}
	return false
}

// guard wraps the whole handler with the request checks that protect git write actions.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// DNS rebinding: in local mode only loopback host names are served.
		if s.loopback && !loopbackHost(r.Host) {
			writeErr(w, http.StatusForbidden, "host_not_allowed", "this host name is not allowed")
			return
		}
		// Cross-site requests: an Origin that differs from Host is never accepted.
		if o := r.Header.Get("Origin"); o != "" && o != "null" {
			u, err := url.Parse(o)
			if err != nil || !strings.EqualFold(u.Host, r.Host) {
				writeErr(w, http.StatusForbidden, "bad_origin", "cross-origin requests are not allowed")
				return
			}
		} else if o == "null" {
			writeErr(w, http.StatusForbidden, "bad_origin", "cross-origin requests are not allowed")
			return
		}
		api := strings.HasPrefix(r.URL.Path, "/api/")
		if api && r.Method != http.MethodGet && r.Method != http.MethodHead {
			// A custom header forces a CORS preflight, which this server never answers.
			if r.Header.Get("X-GitDeck") != "1" {
				writeErr(w, http.StatusForbidden, "missing_header", "missing X-GitDeck header")
				return
			}
		}
		if api && s.authRequired && !publicAPI(r.URL.Path) && !s.authed(r) {
			writeErr(w, http.StatusUnauthorized, "auth_required", "sign in with the access token first")
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

func publicAPI(p string) bool {
	switch p {
	case "/api/health", "/api/session", "/api/login":
		return true
	}
	return false
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if d := s.throttle.blocked(ip); d > 0 {
		w.Header().Set("Retry-After", itoa(int(d.Seconds())+1))
		writeErr(w, http.StatusTooManyRequests, "throttled", "too many wrong tokens, wait a moment and try again")
		return
	}
	var body struct {
		Token string `json:"token"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if !safeEq(strings.TrimSpace(body.Token), s.token) {
		s.throttle.fail(ip)
		writeErr(w, http.StatusUnauthorized, "bad_token", "that token is not correct")
		return
	}
	s.throttle.ok(ip)
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: s.session, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, MaxAge: 60 * 60 * 24 * 30,
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
