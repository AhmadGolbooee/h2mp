package api_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/api"
	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/postgres"
	"h2mp.local/h2mp/internal/store/sqlite"
	"h2mp.local/h2mp/internal/testutil"
)

type m13APIEnv struct {
	base   string
	client *http.Client
	svc    *app.Service
	st     store.Store
	clock  *testutil.FixedClock
	boot   app.BootstrapResult
	scope  domain.TenantScope
}

func m13BenchOpenStore(b *testing.B, ctx context.Context, clock *testutil.FixedClock, dir string) store.Store {
	b.Helper()
	dsn := strings.TrimSpace(os.Getenv("H2MP_BENCH_POSTGRES_DSN"))
	if dsn == "" {
		st, err := sqlite.Open(ctx, filepath.Join(dir, "api-bench.db"), store.Options{Clock: clock})
		if err != nil {
			b.Fatalf("open sqlite: %v", err)
		}
		b.Cleanup(func() { _ = st.Close() })
		if _, err := st.Migrate(ctx, 0); err != nil {
			b.Fatalf("migrate sqlite: %v", err)
		}
		return st
	}
	admin, err := postgres.Open(ctx, dsn, store.Options{Clock: clock, IDs: domain.NewIDGenerator(clock)})
	if err != nil {
		b.Fatalf("open postgres admin: %v", err)
	}
	b.Cleanup(func() { _ = admin.Close() })
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		b.Fatal(err)
	}
	schema := "m13_api_" + hex.EncodeToString(buf)
	if _, err := admin.DB().ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		b.Fatalf("create schema: %v", err)
	}
	b.Cleanup(func() {
		_, _ = admin.DB().ExecContext(context.Background(), "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
	})
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	st, err := postgres.Open(ctx, dsn+sep+"search_path="+schema, store.Options{Clock: clock, IDs: domain.NewIDGenerator(clock)})
	if err != nil {
		b.Fatalf("open postgres: %v", err)
	}
	b.Cleanup(func() { _ = st.Close() })
	if _, err := st.Migrate(ctx, 0); err != nil {
		b.Fatalf("migrate postgres: %v", err)
	}
	return st
}

func newM13APIEnv(b *testing.B, productionPasswordParams bool) *m13APIEnv {
	b.Helper()
	ctx := context.Background()
	clock := testutil.NewFixedClock(time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC))
	dir := b.TempDir()
	st := m13BenchOpenStore(b, ctx, clock, dir)
	master, err := crypto.GenerateMasterKey()
	if err != nil {
		b.Fatal(err)
	}
	cfg := app.DefaultConfig()
	if !productionPasswordParams {
		cfg.PasswordParams = crypto.PasswordParams{MemoryKiB: 8 * 1024, Iterations: 1, Parallelism: 1, SaltLength: 16, KeyLength: 32}
	}
	cfg.SessionIdleTimeout = 30 * time.Minute
	cfg.SessionAbsoluteTimeout = 24 * time.Hour
	cfg.BootstrapTTL = 15 * time.Minute
	cfg.TOTPChallengeTTL = 2 * time.Minute
	cfg.TOTPChallengeAttempts = 3
	cfg.MaxFailedLogins = 100
	cfg.LockoutDuration = time.Minute
	cfg.RecoveryCodeCount = 4
	cfg.CursorTTL = time.Hour
	cfg.BackupDir = filepath.Join(dir, "backups")
	cfg.RestoreDir = filepath.Join(dir, "restore")
	svc, err := app.New(app.Options{Store: st, Clock: clock, MasterKey: master, Config: cfg, Version: "m13-bench"})
	if err != nil {
		b.Fatal(err)
	}
	boot, err := svc.Bootstrap(ctx, app.BootstrapInput{})
	if err != nil {
		b.Fatal(err)
	}
	h, err := api.New(svc, api.Config{Clock: clock, LoginRateLimit: 100000, TOTPRateLimit: 100000})
	if err != nil {
		b.Fatal(err)
	}
	ts := httptest.NewServer(h)
	b.Cleanup(ts.Close)
	jar, err := cookiejar.New(nil)
	if err != nil {
		b.Fatal(err)
	}
	client := &http.Client{Jar: jar, Timeout: 30 * time.Second}
	// Login with one-time password and change password over the real HTTP API.
	resp, body := m13HTTP(b, client, ts.URL, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"tenant_slug": "default", "username": "owner", "password": boot.OneTimePassword,
	}, false)
	if resp.StatusCode != http.StatusOK {
		b.Fatalf("login: %d %s", resp.StatusCode, body)
	}
	resp, body = m13HTTP(b, client, ts.URL, http.MethodPost, "/api/v1/auth/password/change", map[string]string{
		"current_password": boot.OneTimePassword, "new_password": "M13-Bench-Owner-Pass-2026!",
	}, true)
	if resp.StatusCode != http.StatusOK {
		b.Fatalf("change password: %d %s", resp.StatusCode, body)
	}
	scope, err := domain.NewTenantScope(boot.TenantID)
	if err != nil {
		b.Fatal(err)
	}
	return &m13APIEnv{base: ts.URL, client: client, svc: svc, st: st, clock: clock, boot: boot, scope: scope}
}

func m13HTTP(b *testing.B, client *http.Client, base, method, path string, body any, csrf bool) (*http.Response, []byte) {
	b.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			b.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, base+path, reader)
	if err != nil {
		b.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if csrf {
		for _, cookie := range client.Jar.Cookies(req.URL) {
			if cookie.Name == "h2mp_csrf" {
				req.Header.Set("X-CSRF-Token", cookie.Value)
			}
		}
		req.Header.Set("Origin", base)
	}
	resp, err := client.Do(req)
	if err != nil {
		b.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		b.Fatal(err)
	}
	return resp, raw
}

func BenchmarkM13APIDashboard(b *testing.B) {
	e := newM13APIEnv(b, false)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		resp, body := m13HTTP(b, e.client, e.base, http.MethodGet, "/api/v1/dashboard?range=7d", nil, false)
		if resp.StatusCode != http.StatusOK {
			b.Fatalf("dashboard: %d %s", resp.StatusCode, body)
		}
	}
	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "requests/s")
}

func BenchmarkM13APIMetricsQuery(b *testing.B) {
	e := newM13APIEnv(b, false)
	ctx := context.Background()
	now := e.clock.Now().UTC()
	metrics := make([]domain.MonitoringMetric, 0, 1000)
	for i := 0; i < 1000; i++ {
		id, err := domain.NewID()
		if err != nil {
			b.Fatal(err)
		}
		metrics = append(metrics, domain.MonitoringMetric{
			ID: id, TenantID: &e.boot.TenantID, MetricName: "collector_up", Labels: "{}",
			TS: now.Add(-time.Duration(i) * time.Second), Value: 1, Granularity: "raw", CreatedAt: now,
		})
	}
	if err := e.st.Monitoring().InsertMetrics(ctx, e.scope, metrics); err != nil {
		b.Fatal(err)
	}
	escape := func(v string) string {
		return strings.NewReplacer(":", "%3A", "+", "%2B", " ", "%20").Replace(v)
	}
	from := escape(now.Add(-2 * time.Hour).Format(time.RFC3339))
	to := escape(now.Add(time.Minute).Format(time.RFC3339))
	path := fmt.Sprintf("/api/v1/metrics/query?metrics=collector_up&from=%s&to=%s&limit=500", from, to)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		resp, body := m13HTTP(b, e.client, e.base, http.MethodGet, path, nil, false)
		if resp.StatusCode != http.StatusOK {
			b.Fatalf("metrics query: %d %s", resp.StatusCode, body)
		}
	}
	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "queries/s")
}

func BenchmarkM13APIUsersList(b *testing.B) {
	e := newM13APIEnv(b, false)
	ctx := context.Background()
	owner := mustOwnerFromEnv(e)
	for i := 0; i < 100; i++ {
		if _, err := e.svc.CreateUser(ctx, owner, app.CreateUserInput{
			Username: fmt.Sprintf("benchuser%03d", i), DisplayName: fmt.Sprintf("Bench %03d", i),
		}); err != nil {
			b.Fatalf("seed user %d: %v", i, err)
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		resp, body := m13HTTP(b, e.client, e.base, http.MethodGet, "/api/v1/users?limit=50", nil, false)
		if resp.StatusCode != http.StatusOK {
			b.Fatalf("users list: %d %s", resp.StatusCode, body)
		}
	}
	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "requests/s")
}

func BenchmarkM13APILoginProductionArgon2id(b *testing.B) {
	e := newM13APIEnv(b, true)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		jar, err := cookiejar.New(nil)
		if err != nil {
			b.Fatal(err)
		}
		client := &http.Client{Jar: jar, Timeout: 30 * time.Second}
		resp, body := m13HTTP(b, client, e.base, http.MethodPost, "/api/v1/auth/login", map[string]string{
			"tenant_slug": "default", "username": "owner", "password": "M13-Bench-Owner-Pass-2026!",
		}, false)
		if resp.StatusCode != http.StatusOK {
			b.Fatalf("login: %d %s", resp.StatusCode, body)
		}
	}
	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "logins/s")
}

func mustOwnerFromEnv(e *m13APIEnv) *app.Principal {
	// The benchmark client has a live session; authenticate it through the
	// service by creating an owner principal from the session cookie is not
	// exposed here, so use the bootstrap administrator id via a fresh login.
	// This helper is only used for seeding and is called once per benchmark.
	ctx := context.Background()
	login, err := e.svc.Login(ctx, app.LoginInput{Username: "owner", Password: "M13-Bench-Owner-Pass-2026!", ClientIP: "127.0.0.1", UserAgent: "m13-bench"})
	if err != nil {
		panic(err)
	}
	principal, err := e.svc.AuthenticateSession(ctx, login.SessionToken)
	if err != nil {
		panic(err)
	}
	return principal
}
