package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/sqlite"
	"h2mp.local/h2mp/internal/testutil"
)

func newInternalHandler(t *testing.T) *Handler {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	clock := testutil.NewFixedClock(time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC))
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "internal.db"), store.Options{Clock: clock})
	testutil.RequireNoError(t, err, "open sqlite")
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.Migrate(ctx, 0); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	master, err := crypto.GenerateMasterKey()
	testutil.RequireNoError(t, err, "master")
	cfg := app.DefaultConfig()
	cfg.PasswordParams = crypto.PasswordParams{MemoryKiB: 8 * 1024, Iterations: 1, Parallelism: 1, SaltLength: 16, KeyLength: 32}
	svc, err := app.New(app.Options{Store: st, Clock: clock, MasterKey: master, Config: cfg, Version: "internal-test"})
	testutil.RequireNoError(t, err, "service")
	h, err := New(svc, Config{Clock: clock})
	testutil.RequireNoError(t, err, "handler")
	return h
}

func TestOpenAPISkeletonMatchesRegisteredRoutes(t *testing.T) {
	h := newInternalHandler(t)
	var spec struct {
		OpenAPI string `json:"openapi"`
		Info    struct {
			Title   string `json:"title"`
			Version string `json:"version"`
		} `json:"info"`
		Paths      map[string]map[string]map[string]any `json:"paths"`
		Components struct {
			SecuritySchemes map[string]any `json:"securitySchemes"`
			Schemas         map[string]any `json:"schemas"`
		} `json:"components"`
	}
	testutil.RequireNoError(t, json.Unmarshal(h.openapi, &spec), "parse openapi")
	if spec.OpenAPI != "3.1.0" {
		t.Fatalf("openapi version=%q want 3.1.0", spec.OpenAPI)
	}
	if spec.Info.Title == "" || spec.Info.Version == "" {
		t.Fatalf("missing openapi info: %+v", spec.Info)
	}
	for _, scheme := range []string{"bearerApiKey", "sessionCookie"} {
		if _, ok := spec.Components.SecuritySchemes[scheme]; !ok {
			t.Fatalf("missing security scheme %s", scheme)
		}
	}
	if _, ok := spec.Components.Schemas["Problem"]; !ok {
		t.Fatal("missing Problem schema")
	}
	specRoutes := map[string]map[string]any{}
	for path, item := range spec.Paths {
		for method, op := range item {
			key := strings.ToUpper(method) + " " + path
			specRoutes[key] = op
		}
	}
	routeSet := map[string]bool{}
	operationIDs := map[string]bool{}
	for _, rt := range h.Routes() {
		key := rt.Method + " " + rt.Path
		if !rt.Documented {
			if _, exists := specRoutes[key]; exists {
				t.Fatalf("undocumented route present in OpenAPI: %s", key)
			}
			continue
		}
		routeSet[key] = true
		op, ok := specRoutes[key]
		if !ok {
			t.Fatalf("documented route missing from OpenAPI: %s", key)
		}
		opID, _ := op["operationId"].(string)
		if opID == "" || operationIDs[opID] {
			t.Fatalf("route %s missing/duplicate operationId %q", key, opID)
		}
		operationIDs[opID] = true
		if summary, _ := op["summary"].(string); summary == "" {
			t.Fatalf("route %s missing summary", key)
		}
		if _, ok := op["responses"].(map[string]any); !ok {
			t.Fatalf("route %s missing responses", key)
		}
		if _, ok := op["security"]; !ok {
			t.Fatalf("route %s missing security", key)
		}
		if strings.Contains(rt.Path, "{id}") {
			params, _ := op["parameters"].([]any)
			foundID := false
			for _, raw := range params {
				param, _ := raw.(map[string]any)
				if param["name"] == "id" && param["in"] == "path" && param["required"] == true {
					foundID = true
				}
			}
			if !foundID {
				t.Fatalf("route %s missing path id parameter", key)
			}
		}
		if rt.JSONBody {
			if _, ok := op["requestBody"].(map[string]any); !ok {
				t.Fatalf("route %s missing requestBody", key)
			}
		}
	}
	for key := range specRoutes {
		if !routeSet[key] {
			t.Fatalf("OpenAPI operation has no registered route: %s", key)
		}
	}
	// Public routes must declare empty security; session/auth routes require schemes.
	for _, rt := range h.Routes() {
		if !rt.Documented {
			continue
		}
		op := specRoutes[rt.Method+" "+rt.Path]
		security, _ := op["security"].([]any)
		if rt.Auth == authPublic && len(security) != 0 {
			t.Fatalf("public route %s has non-empty security", rt.Path)
		}
		if rt.Auth == authSession {
			if len(security) != 1 {
				t.Fatalf("session route %s should require sessionCookie only", rt.Path)
			}
			if _, ok := security[0].(map[string]any)["sessionCookie"]; !ok {
				t.Fatalf("session route %s wrong security scheme", rt.Path)
			}
		}
		if rt.Auth == authAny && len(security) != 2 {
			t.Fatalf("authenticated route %s should accept bearer or session", rt.Path)
		}
	}
	// Served document is public and matches embedded bytes.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/openapi.json", nil)
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("openapi endpoint status=%d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("openapi content-type=%q", ct)
	}
	if rec.Body.String() != string(h.openapi) {
		t.Fatal("served OpenAPI differs from embedded document")
	}
}

func TestResolveClientIPTrustedProxyRules(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	cases := []struct {
		name    string
		remote  string
		xff     string
		trusted []netip.Prefix
		want    string
	}{
		{"default disabled ignores XFF", "203.0.113.5:1234", "198.51.100.1", nil, "203.0.113.5"},
		{"untrusted peer ignores XFF", "192.0.2.9:443", "198.51.100.1", trusted, "192.0.2.9"},
		{"trusted peer no XFF", "10.1.2.3:443", "", trusted, "10.1.2.3"},
		{"trusted peer rightmost untrusted", "10.1.2.3:443", "198.51.100.1, 203.0.113.7", trusted, "203.0.113.7"},
		{"trusted peer skips trusted suffix", "10.1.2.3:443", "203.0.113.7, 10.2.2.2", trusted, "203.0.113.7"},
		{"trusted peer multiple trusted hops", "10.1.2.3:443", "203.0.113.7, 10.2.2.2, 10.3.3.3", trusted, "203.0.113.7"},
		{"spoofed left entry ignored", "10.1.2.3:443", "1.2.3.4, 203.0.113.7", trusted, "203.0.113.7"},
		{"malformed stops and keeps last valid trusted peer", "10.1.2.3:443", "not-an-ip", trusted, "10.1.2.3"},
		{"malformed rightmost", "10.1.2.3:443", "203.0.113.7, bogus", trusted, "10.1.2.3"},
		{"all trusted returns leftmost", "10.1.2.3:443", "10.9.9.9, 10.2.2.2", trusted, "10.9.9.9"},
		{"ipv6 peer unmapped", "[::ffff:10.1.2.3]:443", "203.0.113.8", []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}, "203.0.113.8"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "http://example.test/", nil)
			req.RemoteAddr = tc.remote
			if tc.xff != "" {
				req.Header.Set("X-Forwarded-For", tc.xff)
			}
			if got := resolveClientIP(req, tc.trusted); got != tc.want {
				t.Fatalf("resolveClientIP=%q want %q", got, tc.want)
			}
		})
	}
}

func TestRequestSchemeOnlyHonorsForwardedProtoFromTrustedProxy(t *testing.T) {
	h := newInternalHandler(t)
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	h.cfg.TrustedProxies = trusted
	req := httptest.NewRequest(http.MethodGet, "http://example.test/", nil)
	req.RemoteAddr = "10.1.1.1:443"
	req.Header.Set("X-Forwarded-Proto", "https")
	if got := h.requestScheme(req); got != "https" {
		t.Fatalf("trusted forwarded proto=%q want https", got)
	}
	req.RemoteAddr = "203.0.113.9:443"
	if got := h.requestScheme(req); got != "http" {
		t.Fatalf("untrusted forwarded proto=%q want http", got)
	}
	h.cfg.TrustedProxies = nil
	req.RemoteAddr = "10.1.1.1:443"
	if got := h.requestScheme(req); got != "http" {
		t.Fatalf("default forwarded proto=%q want http", got)
	}
}
