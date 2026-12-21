package web_test

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"h2mp.local/h2mp/internal/web"
)

func TestEmbeddedSPAStrictCSPFallbackAndBackendPassthrough(t *testing.T) {
	backend := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'none'")
		w.Header().Set("X-Test-Backend", "1")
		w.WriteHeader(http.StatusTeapot)
		_, _ = w.Write([]byte("backend:" + r.URL.Path))
	})
	handler := web.New(backend)

	// Index is served with strict CSP, no-store and no inline script/style.
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("index status=%d", rec.Code)
	}
	csp := rec.Header().Get("Content-Security-Policy")
	for _, required := range []string{"default-src 'self'", "script-src 'self'", "style-src 'self'", "frame-ancestors 'none'", "base-uri 'none'", "object-src 'none'"} {
		if !strings.Contains(csp, required) {
			t.Fatalf("CSP missing %q: %q", required, csp)
		}
	}
	if strings.Contains(csp, "unsafe-inline") || strings.Contains(csp, "unsafe-eval") {
		t.Fatalf("CSP weakens script/style policy: %q", csp)
	}
	if rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("index headers: %v", rec.Header())
	}
	html := rec.Body.String()
	if !strings.Contains(html, `<div id="app">`) || strings.Contains(html, "style=") {
		t.Fatalf("unexpected index HTML: %s", html)
	}
	for rest := html; ; {
		start := strings.Index(rest, "<script")
		if start < 0 {
			break
		}
		end := strings.Index(rest[start:], ">")
		if end < 0 {
			t.Fatalf("unterminated script tag: %s", html)
		}
		tag := rest[start : start+end+1]
		if !strings.Contains(tag, "src=") {
			t.Fatalf("index contains inline script: %s", tag)
		}
		rest = rest[start+end+1:]
	}

	// SPA history fallback serves the index for extensionless application routes.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/users/01a299de-4a73-74a4-81c8-153b8c6ed1ca", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" || !strings.Contains(rec.Body.String(), `<div id="app">`) {
		t.Fatalf("SPA fallback: %d %v", rec.Code, rec.Header())
	}

	// Unknown files are not rewritten to index.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/missing.js", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing asset status=%d", rec.Code)
	}

	// Hashed build assets are immutable and have a JavaScript MIME type.
	var assetName string
	_ = fs.WalkDir(web.EmbeddedFS(), "dist/assets", func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && strings.HasSuffix(path, ".js") && assetName == "" {
			assetName = strings.TrimPrefix(path, "dist")
		}
		return nil
	})
	if assetName == "" {
		t.Fatal("no embedded JS asset found")
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, assetName, nil))
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/javascript") ||
		!strings.Contains(rec.Header().Get("Cache-Control"), "immutable") || rec.Body.Len() == 0 {
		t.Fatalf("asset serving: %d %v size=%d", rec.Code, rec.Header(), rec.Body.Len())
	}

	// HEAD returns headers only.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodHead, assetName, nil))
	if rec.Code != http.StatusOK || rec.Body.Len() != 0 {
		t.Fatalf("HEAD asset: %d body=%d", rec.Code, rec.Body.Len())
	}

	// Public protocol, API, health and non-GET requests reach the backend unchanged.
	for _, path := range []string{"/api/v1/users", "/sub/v1/token", "/agent/v1/register", "/healthz", "/readyz"} {
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusTeapot || rec.Body.String() != "backend:"+path || rec.Header().Get("X-Test-Backend") != "1" {
			t.Fatalf("backend passthrough %s: %d body=%q headers=%v", path, rec.Code, rec.Body.String(), rec.Header())
		}
		if rec.Header().Get("Content-Security-Policy") != "default-src 'none'" {
			t.Fatalf("backend CSP was overwritten for %s: %q", path, rec.Header().Get("Content-Security-Policy"))
		}
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/users", nil))
	if rec.Code != http.StatusTeapot || !strings.HasPrefix(rec.Body.String(), "backend:/users") {
		t.Fatalf("non-GET passthrough: %d %q", rec.Code, rec.Body.String())
	}

	// Favicon from public/ is served with a non-immutable cache policy.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/favicon.svg", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/svg+xml" || rec.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("favicon: %d %v", rec.Code, rec.Header())
	}
}
