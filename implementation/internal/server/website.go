package server

import (
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// normalizeWebsiteHost validates and normalizes the configured static website
// hostname. It must be a lowercase DNS hostname without scheme, port or path.
func normalizeWebsiteHost(raw string) (string, error) {
	host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(raw), "."))
	if host == "" || len(host) > 253 {
		return "", errors.New("website host is required")
	}
	if strings.ContainsAny(host, " \t\r\n/:@?#[]\\") {
		return "", errors.New("website host must be a hostname without scheme, port or path")
	}
	labels := strings.Split(host, ".")
	for _, label := range labels {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", errors.New("website host has an invalid DNS label")
		}
		for _, r := range label {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
				continue
			}
			return "", errors.New("website host has an invalid DNS label")
		}
	}
	return host, nil
}

func requestHostName(rawHost string) string {
	host := strings.TrimSpace(rawHost)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.ToLower(strings.TrimSuffix(host, "."))
}

func tlsServerName(raw string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(raw), "."))
}

// websiteHandler serves the signed static Cloud Panah website for exactly
// one configured Host header. It never exposes panel API/subscription routes
// on the website host and serves only regular non-symlink files from dir.
type websiteHandler struct {
	dir      string
	host     string
	indexPath string
}

func newWebsiteHandler(dir, host string) (*websiteHandler, error) {
	normalized, err := normalizeWebsiteHost(host)
	if err != nil {
		return nil, err
	}
	cleanDir := filepath.Clean(strings.TrimSpace(dir))
	if cleanDir == "" || !filepath.IsAbs(cleanDir) || strings.ContainsAny(cleanDir, "\x00\r\n") {
		return nil, errors.New("website directory must be a clean absolute path")
	}
	info, statErr := os.Lstat(cleanDir)
	if statErr != nil {
		return nil, statErr
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("website directory is not a safe directory")
	}
	indexPath := filepath.Join(cleanDir, "index.html")
	indexInfo, indexErr := os.Lstat(indexPath)
	if indexErr != nil {
		return nil, indexErr
	}
	if !indexInfo.Mode().IsRegular() || indexInfo.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("website index.html is not a regular non-symlink file")
	}
	return &websiteHandler{dir: cleanDir, host: normalized, indexPath: indexPath}, nil
}

func (h *websiteHandler) matches(r *http.Request) bool {
	return h != nil && requestHostName(r.Host) == h.host
}

func (h *websiteHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// The website host exposes only the static website and a local health
	// endpoint; panel API and subscription routes remain panel-host only.
	if r.URL.Path == "/healthz" {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		body := "{\"status\":\"ok\",\"service\":\"cloud-panah\"}\n"
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = io.WriteString(w, body)
		}
		return
	}
	clean := path.Clean("/" + r.URL.Path)
	if clean == "/api" || strings.HasPrefix(clean, "/api/") || clean == "/sub" || strings.HasPrefix(clean, "/sub/") {
		http.NotFound(w, r)
		return
	}
	if clean == "/" {
		clean = "/index.html"
	}
	rel := strings.TrimPrefix(clean, "/")
	if rel == "" || strings.Contains(rel, "..") || strings.ContainsAny(rel, "\\\x00\r\n") {
		http.NotFound(w, r)
		return
	}
	target := filepath.Join(h.dir, filepath.FromSlash(rel))
	info, err := os.Lstat(target)
	if err != nil || info.IsDir() || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		// SPA-style fallback for extensionless routes only; missing assets 404.
		if err == nil && !info.IsDir() || strings.Contains(path.Base(clean), ".") {
			http.NotFound(w, r)
			return
		}
		target = h.indexPath
		info, err = os.Lstat(target)
		if err != nil || info.IsDir() || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
	}
	f, err := os.Open(target)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; media-src 'self' blob:; style-src 'self'; script-src 'self'; base-uri 'none'; frame-ancestors 'none'")
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}
