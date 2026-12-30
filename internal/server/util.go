package server

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"gitdeck/internal/accounts"
	"gitdeck/internal/gitx"
)

func itoa(i int) string { return strconv.Itoa(i) }

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

type apiError struct {
	Error  string `json:"error"`
	Code   string `json:"code,omitempty"`
	Output string `json:"output,omitempty"`
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, apiError{Error: msg, Code: code})
}

func errText(err error) string {
	var ge *gitx.Error
	if errors.As(err, &ge) {
		return strings.TrimSpace(ge.Error())
	}
	var ae *accounts.Error
	if errors.As(err, &ae) {
		return strings.TrimSpace(ae.Msg + " " + ae.Hint)
	}
	return err.Error()
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", "the request body is not valid JSON")
		return false
	}
	return true
}

// gzip for text responses: keeps LAN use light, harmless on loopback.
var gzPool = sync.Pool{New: func() any { return gzip.NewWriter(nil) }}

type gzWriter struct {
	http.ResponseWriter
	gz   *gzip.Writer
	used bool
	hdr  bool
}

func compressible(ct string) bool {
	return strings.HasPrefix(ct, "application/json") || strings.HasPrefix(ct, "text/") ||
		strings.HasPrefix(ct, "application/javascript") || strings.HasPrefix(ct, "image/svg")
}

func (g *gzWriter) WriteHeader(code int) {
	if g.hdr {
		return
	}
	g.hdr = true
	h := g.Header()
	if compressible(h.Get("Content-Type")) && h.Get("Content-Encoding") == "" && code != http.StatusNoContent && code != http.StatusNotModified {
		g.used = true
		h.Set("Content-Encoding", "gzip")
		h.Add("Vary", "Accept-Encoding")
		h.Del("Content-Length")
		g.gz = gzPool.Get().(*gzip.Writer)
		g.gz.Reset(g.ResponseWriter)
	}
	g.ResponseWriter.WriteHeader(code)
}

func (g *gzWriter) Write(b []byte) (int, error) {
	if !g.hdr {
		if g.Header().Get("Content-Type") == "" {
			g.Header().Set("Content-Type", http.DetectContentType(b))
		}
		g.WriteHeader(http.StatusOK)
	}
	if g.used {
		return g.gz.Write(b)
	}
	return g.ResponseWriter.Write(b)
}

func (g *gzWriter) close() {
	if g.used {
		_ = g.gz.Close()
		gzPool.Put(g.gz)
	}
}

func gzipMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/ws" || !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			next.ServeHTTP(w, r)
			return
		}
		gw := &gzWriter{ResponseWriter: w}
		defer gw.close()
		next.ServeHTTP(gw, r)
	})
}
