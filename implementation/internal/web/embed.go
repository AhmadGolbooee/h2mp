// Package web embeds the built Vue SPA and serves it with strict CSP and
// history fallback while delegating API/public protocol paths to the API.
package web

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

//go:embed all:dist
var embedded embed.FS

const (
	SPAContentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'; object-src 'none'"
)

// Handler serves the embedded SPA and delegates API/public paths to API.
type Handler struct {
	api  http.Handler
	dist fs.FS
}

// EmbeddedFS exposes the embedded build files for tests and diagnostics.
func EmbeddedFS() fs.FS { return embedded }

func New(apiHandler http.Handler) http.Handler {
	dist, err := fs.Sub(embedded, "dist")
	if err != nil {
		return apiHandler
	}
	return &Handler{api: apiHandler, dist: dist}
}

func isBackendPath(p string) bool {
	return strings.HasPrefix(p, "/api/") || strings.HasPrefix(p, "/sub/") ||
		strings.HasPrefix(p, "/agent/") || strings.HasPrefix(p, "/agent/v1/") ||
		p == "/healthz" || p == "/readyz"
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if isBackendPath(r.URL.Path) {
		h.api.ServeHTTP(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		h.api.ServeHTTP(w, r)
		return
	}
	clean := path.Clean("/" + r.URL.Path)
	if strings.Contains(clean, "\x00") {
		http.NotFound(w, r)
		return
	}
	if strings.HasPrefix(clean, "/assets/") {
		h.serveAsset(w, r, clean, true)
		return
	}
	if clean != "/" {
		name := strings.TrimPrefix(clean, "/")
		if f, err := h.dist.Open(name); err == nil {
			_ = f.Close()
			h.serveAsset(w, r, clean, false)
			return
		}
	}
	// History fallback for SPA routes (no extension) and root.
	if clean == "/" || path.Ext(clean) == "" {
		h.serveIndex(w, r)
		return
	}
	http.NotFound(w, r)
}

func setSPASecurityHeaders(w http.ResponseWriter, r *http.Request) {
	header := w.Header()
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("X-Frame-Options", "DENY")
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("Content-Security-Policy", SPAContentSecurityPolicy)
	header.Set("Permissions-Policy", "geolocation=(), microphone=(), camera=()")
	if r.TLS != nil {
		header.Set("Strict-Transport-Security", "max-age=31536000")
	}
}

func (h *Handler) serveAsset(w http.ResponseWriter, r *http.Request, clean string, immutable bool) {
	data, err := fs.ReadFile(h.dist, strings.TrimPrefix(clean, "/"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	setSPASecurityHeaders(w, r)
	switch path.Ext(clean) {
	case ".js":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	case ".css":
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	case ".html":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	case ".svg":
		w.Header().Set("Content-Type", "image/svg+xml")
	case ".png":
		w.Header().Set("Content-Type", "image/png")
	case ".json":
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
	default:
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	if immutable {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	_, _ = w.Write(data)
}

func (h *Handler) serveIndex(w http.ResponseWriter, r *http.Request) {
	data, err := fs.ReadFile(h.dist, "index.html")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	setSPASecurityHeaders(w, r)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.ServeContent(w, r, "index.html", time.Time{}, strings.NewReader(string(data)))
}
