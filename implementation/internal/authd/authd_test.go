package authd

import (
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/crypto"
)

type fakeClock struct {
	wall time.Time
	mono time.Duration
}

func (f *fakeClock) Now() time.Time           { return f.wall }
func (f *fakeClock) Monotonic() time.Duration { return f.mono }
func (f *fakeClock) advance(d time.Duration)  { f.wall = f.wall.Add(d); f.mono += d }

func testUsers(t *testing.T, tenantID, pepperHex string) []SnapshotUser {
	t.Helper()
	pepper, err := DecodeVerifierPepper(pepperHex)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	exp := base.Add(2 * time.Hour)
	credExp := base.Add(10 * time.Minute)
	passHash, err := crypto.HashPassword("correct horse battery", crypto.PasswordParams{MemoryKiB: 8 * 1024, Iterations: 1, Parallelism: 1, SaltLength: 16, KeyLength: 32})
	if err != nil {
		t.Fatal(err)
	}
	users := []SnapshotUser{
		{ID: "u-alice", Username: "alice", Status: "active", ExpiresAt: &exp, Credential: &SnapshotCredential{
			Kind: "userpass", Version: 2, Status: "active", VerifierType: "hmac-sha256",
			Verifier: CredentialLookupHash(pepper, tenantID, "u-alice", "userpass", 2, "alice-secret"),
		}},
		{ID: "u-bob", Username: "bob", Status: "disabled", Credential: &SnapshotCredential{
			Kind: "userpass", Version: 1, Status: "active", VerifierType: "hmac-sha256",
			Verifier: CredentialLookupHash(pepper, tenantID, "u-bob", "userpass", 1, "bob-secret"),
		}},
		{ID: "u-carol", Username: "carol", Status: "active", ExpiresAt: func() *time.Time { v := base.Add(-time.Minute); return &v }(), Credential: &SnapshotCredential{
			Kind: "userpass", Version: 1, Status: "active", VerifierType: "hmac-sha256",
			Verifier: CredentialLookupHash(pepper, tenantID, "u-carol", "userpass", 1, "carol-secret"),
		}},
		{ID: "u-dave", Username: "dave", Status: "active", Credential: &SnapshotCredential{
			Kind: "userpass", Version: 1, Status: "active", VerifierType: "argon2id", Verifier: passHash,
		}},
		{ID: "u-erin", Username: "erin", Status: "active", Credential: &SnapshotCredential{
			Kind: "proxy_password", Version: 3, Status: "active", VerifierType: "hmac-sha256",
			Verifier: CredentialLookupHash(pepper, tenantID, "u-erin", "proxy_password", 3, "erin-single-secret"),
		}},
		{ID: "u-frank", Username: "frank", Status: "quota_exceeded", Credential: &SnapshotCredential{
			Kind: "userpass", Version: 1, Status: "active", VerifierType: "hmac-sha256",
			Verifier: CredentialLookupHash(pepper, tenantID, "u-frank", "userpass", 1, "frank-secret"),
		}},
		{ID: "u-gina", Username: "gina", Status: "active", Credential: &SnapshotCredential{
			Kind: "userpass", Version: 1, Status: "active", VerifierType: "hmac-sha256", ExpiresAt: &credExp,
			Verifier: CredentialLookupHash(pepper, tenantID, "u-gina", "userpass", 1, "gina-secret"),
		}},
		{ID: "u-hank", Username: "hank", Status: "deleted", Credential: &SnapshotCredential{
			Kind: "userpass", Version: 1, Status: "active", VerifierType: "hmac-sha256",
			Verifier: CredentialLookupHash(pepper, tenantID, "u-hank", "userpass", 1, "hank-secret"),
		}},
	}
	return users
}

func testPayload(t *testing.T, tenantID, instanceID string, version int64, issuedAt time.Time, ttl int, users []SnapshotUser, pepper []byte) SnapshotPayload {
	t.Helper()
	return SnapshotPayload{
		Format: SnapshotFormat, SnapshotID: "snap-" + instanceID + "-" + time.Unix(0, version).UTC().Format("150405.000000000"),
		TenantID: tenantID, InstanceID: instanceID, Version: version, IssuedAt: issuedAt.UTC(),
		TTLSeconds: ttl, Policy: SnapshotPolicy{Mode: "http", FailClosed: true, OfflineSnapshotTTLSeconds: ttl},
		VerifierPepper: CredentialPepperHex(pepper), Users: users,
	}
}

func TestSnapshotDecisionMatrixAndOfflinePolicy(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	tenant, instance := "tenant-1", "instance-1"
	pepper := []byte(strings.Repeat("p", 32))
	clock := &fakeClock{wall: time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)}
	users := testUsers(t, tenant, CredentialPepperHex(pepper))
	payload := testPayload(t, tenant, instance, int64(clock.wall.UnixNano()), clock.wall, 900, users, pepper)
	envelope, err := SignSnapshot(priv, payload)
	if err != nil {
		t.Fatal(err)
	}
	cache, err := NewSnapshotCache(CacheOptions{
		InstanceID: instance, TenantID: tenant, PublicKey: pub,
		Now: clock.Now, Monotonic: clock.Monotonic, MaxSkew: 60 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	// No snapshot denies new sessions.
	if d := cache.Decide("alice:alice-secret"); d.Allow || d.Reason != ReasonNoSnapshot {
		t.Fatalf("no snapshot decision: %+v", d)
	}
	if err := cache.Apply(envelope); err != nil {
		t.Fatalf("apply valid snapshot: %v", err)
	}
	cases := []struct {
		auth   string
		want   bool
		reason string
	}{
		{"alice:alice-secret", true, ReasonOK},
		{"alice:wrong", false, ReasonBadCredential},
		{"alice:alice-secret:extra", false, ReasonBadCredential},
		{"mallory:whatever", false, ReasonUnknownUser},
		{"onlypassword", false, ReasonUnknownUser},
		{"bob:bob-secret", false, ReasonUserDisabled},
		{"carol:carol-secret", false, ReasonUserExpired},
		{"dave:correct horse battery", true, ReasonOK},
		{"dave:wrong password", false, ReasonBadCredential},
		{"erin-single-secret", true, ReasonOK},
		{"erin-wrong", false, ReasonUnknownUser},
		{"frank:frank-secret", false, ReasonUserQuotaExceededStatus},
		{"gina:gina-secret", true, ReasonOK},
		{"hank:hank-secret", false, ReasonUserDeleted},
	}
	for _, tc := range cases {
		d := cache.Decide(tc.auth)
		if d.Allow != tc.want || d.Reason != tc.reason {
			switch tc.auth {
			case "alice:alice-secret":
				if !d.Allow || d.UserID != "u-alice" || d.Username != "alice" || d.CredentialVersion != 2 {
					t.Fatalf("alice decision mapping: %+v", d)
				}
			case "erin-single-secret":
				if !d.Allow || d.UserID != "u-erin" || d.CredentialKind != "proxy_password" || d.CredentialVersion != 3 {
					t.Fatalf("erin decision mapping: %+v", d)
				}
			}
			if d.Reason != tc.reason || d.Allow != tc.want {
				t.Fatalf("auth %q: got %+v want allow=%v reason=%s", tc.auth, d, tc.want, tc.reason)
			}
		}
	}
	// Credential expiry at T+10m (inside the 15m snapshot TTL).
	clock.advance(11 * time.Minute)
	if d := cache.Decide("gina:gina-secret"); d.Allow || d.Reason != ReasonCredentialExpired {
		t.Fatalf("credential expiry not enforced: %+v", d)
	}
	// Snapshot wall expiry at exactly TTL (deadline comparison >=).
	clock.wall = payload.IssuedAt.Add(900 * time.Second)
	clock.mono = 899 * time.Second
	if d := cache.Decide("alice:alice-secret"); d.Allow || d.Reason != ReasonSnapshotExpiredWall {
		t.Fatalf("wall deadline not fail-closed: %+v", d)
	}
	// Monotonic cap blocks new auth even after wall rollback.
	clock.wall = payload.IssuedAt.Add(10 * time.Second)
	clock.mono = 900 * time.Second
	if d := cache.Decide("alice:alice-secret"); d.Allow || d.Reason != ReasonSnapshotExpiredMono {
		t.Fatalf("monotonic cap not enforced: %+v", d)
	}
	fresh, _, _, _ := cache.Status()
	if fresh {
		t.Fatal("expired cache reported fresh")
	}
}

func TestSnapshotValidationTamperReplaySkewAndReplacement(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	otherPub, otherPriv, _ := ed25519.GenerateKey(nil)
	clock := &fakeClock{wall: time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)}
	tenant, instance := "tenant-1", "instance-1"
	pepper := []byte(strings.Repeat("q", 32))
	users := testUsers(t, tenant, CredentialPepperHex(pepper))
	baseVersion := int64(1000)
	payload := testPayload(t, tenant, instance, baseVersion, clock.wall, 900, users, pepper)
	env, _ := SignSnapshot(priv, payload)
	cache, _ := NewSnapshotCache(CacheOptions{InstanceID: instance, TenantID: tenant, PublicKey: pub, Now: clock.Now, Monotonic: clock.Monotonic, MaxSkew: 60 * time.Second})
	if err := cache.Apply(env); err != nil {
		t.Fatal(err)
	}
	// Tampered payload rejected and previous snapshot unchanged.
	tampered := env
	var p map[string]any
	_ = json.Unmarshal(env.Payload, &p)
	p["users"] = []any{}
	tampered.Payload, _ = json.Marshal(p)
	if err := cache.Apply(tampered); err == nil {
		t.Fatal("tampered payload accepted")
	}
	if d := cache.Decide("alice:alice-secret"); !d.Allow {
		t.Fatal("tampered update invalidated prior valid snapshot")
	}
	// Wrong signing key rejected.
	wrongKey, _ := SignSnapshot(otherPriv, payload)
	if err := cache.Apply(wrongKey); err == nil {
		t.Fatal("wrong signing key accepted")
	}
	_ = otherPub
	// Wrong instance/tenant rejected.
	wrongInstance := payload
	wrongInstance.Version = baseVersion + 1
	wrongInstance.InstanceID = "instance-2"
	if env, err := SignSnapshot(priv, wrongInstance); err != nil || cache.Apply(env) == nil {
		t.Fatal("wrong instance accepted")
	}
	wrongTenant := payload
	wrongTenant.Version = baseVersion + 2
	wrongTenant.TenantID = "tenant-2"
	if env, err := SignSnapshot(priv, wrongTenant); err != nil || cache.Apply(env) == nil {
		t.Fatal("wrong tenant accepted")
	}
	// Same-version replay / rollback rejected.
	if err := cache.Apply(env); err == nil {
		t.Fatal("same version replay accepted")
	}
	old := payload
	old.Version = baseVersion - 1
	if env, err := SignSnapshot(priv, old); err != nil || cache.Apply(env) == nil {
		t.Fatal("version rollback accepted")
	}
	// Future beyond skew rejected; within skew accepted with shorter validity.
	future := payload
	future.Version = baseVersion + 3
	future.IssuedAt = clock.wall.Add(61 * time.Second)
	if env, err := SignSnapshot(priv, future); err != nil || cache.Apply(env) == nil {
		t.Fatal("future beyond skew accepted")
	}
	future.IssuedAt = clock.wall.Add(30 * time.Second)
	future.Version = baseVersion + 4
	future.TTLSeconds = 900
	future.Policy.OfflineSnapshotTTLSeconds = 900
	if env, err := SignSnapshot(priv, future); err != nil {
		t.Fatal(err)
	} else if err := cache.Apply(env); err != nil {
		t.Fatalf("future within skew rejected: %v", err)
	}
	// Already expired snapshot rejected.
	expired := payload
	expired.Version = baseVersion + 5
	expired.IssuedAt = clock.wall.Add(-time.Hour)
	expired.TTLSeconds = 900
	if env, err := SignSnapshot(priv, expired); err != nil || cache.Apply(env) == nil {
		t.Fatal("already expired snapshot accepted")
	}
	// TTL above approved maximum rejected at validation.
	tooLong := payload
	tooLong.Version = baseVersion + 6
	tooLong.TTLSeconds = 901
	tooLong.Policy.OfflineSnapshotTTLSeconds = 901
	if env, err := SignSnapshot(priv, tooLong); err != nil || cache.Apply(env) == nil {
		t.Fatal("TTL above 900 accepted")
	}
	// Refresh v2 accepted and replaces.
	clock.advance(2 * time.Minute)
	refresh := testPayload(t, tenant, instance, baseVersion+10, clock.wall, 900, users, pepper)
	refreshEnv, _ := SignSnapshot(priv, refresh)
	if err := cache.Apply(refreshEnv); err != nil {
		t.Fatalf("refresh accepted failed: %v", err)
	}
	if d := cache.Decide("alice:alice-secret"); !d.Allow {
		t.Fatalf("refresh decision failed: %+v", d)
	}
}

func TestSnapshotTTLZeroAndMultiInstanceIsolation(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	clock := &fakeClock{wall: time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)}
	pepper := []byte(strings.Repeat("z", 32))
	users := testUsers(t, "t", CredentialPepperHex(pepper))
	payload := testPayload(t, "t", "inst-a", 1, clock.wall, 0, users, pepper)
	env, _ := SignSnapshot(priv, payload)
	cacheA, _ := NewSnapshotCache(CacheOptions{InstanceID: "inst-a", TenantID: "t", PublicKey: pub, Now: clock.Now, Monotonic: clock.Monotonic})
	if err := cacheA.Apply(env); err != nil {
		t.Fatalf("TTL 0 snapshot should load as immediately expired: %v", err)
	}
	if d := cacheA.Decide("alice:alice-secret"); d.Allow || d.Reason != ReasonSnapshotExpiredWall {
		t.Fatalf("TTL 0 snapshot granted offline grace: %+v", d)
	}
	if fresh, _, _, _ := cacheA.Status(); fresh {
		t.Fatal("TTL 0 snapshot reported fresh")
	}
	// Independent caches: invalid snapshot for B leaves A valid.
	payloadB := testPayload(t, "t", "inst-b", 1, clock.wall, 900, users, pepper)
	envB, _ := SignSnapshot(priv, payloadB)
	cacheB, _ := NewSnapshotCache(CacheOptions{InstanceID: "inst-b", TenantID: "t", PublicKey: pub, Now: clock.Now, Monotonic: clock.Monotonic})
	if err := cacheB.Apply(envB); err != nil {
		t.Fatal(err)
	}
	badB, _ := SignSnapshot(priv, testPayload(t, "t", "inst-b", 2, clock.wall, 900, users, pepper))
	badB.Payload[len(badB.Payload)-1] ^= 1
	if err := cacheB.Apply(badB); err == nil {
		t.Fatal("tampered B update accepted")
	}
	if d := cacheB.Decide("alice:alice-secret"); !d.Allow {
		t.Fatalf("invalid B update broke B prior snapshot: %+v", d)
	}
}

func TestRateLimiterPerInstanceAndBounds(t *testing.T) {
	clock := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	l1 := NewRateLimiter(2, time.Minute, 16)
	l2 := NewRateLimiter(2, time.Minute, 16)
	if !l1.Check("192.0.2.1:1234", "alice:pw", clock) || !l1.Check("192.0.2.1:1234", "alice:pw", clock) {
		t.Fatal("first attempts denied")
	}
	if l1.Check("192.0.2.1:1234", "alice:pw", clock) {
		t.Fatal("rate limit not enforced")
	}
	// Another instance is unaffected.
	if !l2.Check("192.0.2.1:1234", "alice:pw", clock) {
		t.Fatal("cross-instance rate limit leaked")
	}
	// Different source address for same user is still limited by user bucket.
	if l1.Check("192.0.2.2:1234", "alice:pw", clock) {
		t.Fatal("per-user rate limit bypassed by addr change")
	}
	// Different user on same address is still limited by addr bucket.
	if l1.Check("192.0.2.1:1234", "bob:pw", clock) {
		t.Fatal("per-address rate limit bypassed by user change")
	}
	l1.Reset()
	if !l1.Check("192.0.2.1:1234", "alice:pw", clock) {
		t.Fatal("reset did not clear")
	}
	// Bounded key map.
	small := NewRateLimiter(1, time.Minute, 2)
	_ = small.Allow("k1", clock)
	_ = small.Allow("k2", clock)
	if small.Allow("k3", clock) {
		t.Fatal("limiter exceeded max key bound")
	}
}

func TestCallbackSecretVerifier(t *testing.T) {
	secret, err := GenerateCallbackSecret()
	if err != nil || len(secret) < 32 {
		t.Fatalf("secret generation: %q %v", secret, err)
	}
	other, _ := GenerateCallbackSecret()
	if secret == other {
		t.Fatal("secrets reused")
	}
	stored := HashCallbackSecret(secret)
	if !VerifyCallbackSecret(secret, stored) || VerifyCallbackSecret(other, stored) || strings.Contains(stored, secret) {
		t.Fatal("callback secret verifier invalid")
	}
}

func TestConfigStrictValidation(t *testing.T) {
	dir := t.TempDir()
	cfg := DefaultConfig()
	cfg.ControlSocket = filepath.Join(dir, "control.sock")
	cfg.StateDir = filepath.Join(dir, "state")
	cfg.RuntimeDir = filepath.Join(dir, "run")
	cfg.CPSocket = filepath.Join(dir, "cp.sock")
	if err := cfg.Validate(); err != nil {
		t.Fatalf("default config invalid: %v", err)
	}
	path := filepath.Join(dir, "authd.json")
	data, _ := json.Marshal(cfg)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadConfig(path)
	if err != nil || loaded.StateDir != cfg.StateDir {
		t.Fatalf("load config: %+v %v", loaded, err)
	}
	// Group-readable config rejected (POSIX mode enforcement; Windows chmod is a no-op).
	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadConfig(path); err == nil {
			t.Fatal("group-readable config accepted")
		}
		if err := os.Chmod(path, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Unknown field/duplicate key rejected.
	bad := strings.Replace(string(data), `"log_level":"info"`, `"log_level":"info","extra":1`, 1)
	_ = os.WriteFile(path, []byte(bad), 0o600)
	if _, err := LoadConfig(path); err == nil {
		t.Fatal("unknown config field accepted")
	}
	bad = strings.Replace(string(data), `"log_level":"info"`, `"log_level":"info","log_level":"debug"`, 1)
	_ = os.WriteFile(path, []byte(bad), 0o600)
	if _, err := LoadConfig(path); err == nil {
		t.Fatal("duplicate config key accepted")
	}
	// Unsafe paths / limits.
	for _, mutate := range []func(*Config){
		func(c *Config) { c.ControlSocket = "relative.sock" },
		func(c *Config) { c.StateDir = "/" },
		func(c *Config) { c.MaxConcurrency = 0 },
		func(c *Config) { c.RequestTimeoutSeconds = 9 },
		func(c *Config) { c.RateLimitAttempts = 0 },
		func(c *Config) { c.LogLevel = "trace" },
	} {
		badCfg := cfg
		mutate(&badCfg)
		if err := badCfg.Validate(); err == nil {
			t.Fatalf("invalid config accepted: %+v", badCfg)
		}
	}
}

func TestPKICAAndLeafLifecycle(t *testing.T) {
	base := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	clock := &fakeClock{wall: base}
	stateDir := filepath.Join(t.TempDir(), "state")
	runDir := filepath.Join(t.TempDir(), "run")
	pki, err := NewPKI(stateDir, runDir, clock.Now)
	if err != nil {
		t.Fatal(err)
	}
	ca, _, err := pki.EnsureCA()
	if err != nil {
		t.Fatalf("ensure CA: %v", err)
	}
	if !ca.IsCA || !ca.NotAfter.After(base.Add(365*24*time.Hour)) {
		t.Fatalf("CA metadata invalid: %+v", ca)
	}
	caKeyInfo, err := os.Stat(filepath.Join(stateDir, "pki", "ca.key"))
	if err != nil || (runtime.GOOS != "windows" && caKeyInfo.Mode().Perm() != 0o600) {
		t.Fatalf("CA key mode: %v %v", caKeyInfo, err)
	}
	runtimeCA, err := os.ReadFile(filepath.Join(runDir, "ca.pem"))
	if err != nil || !strings.Contains(string(runtimeCA), "BEGIN CERTIFICATE") {
		t.Fatalf("runtime CA missing: %v", err)
	}
	if info, _ := os.Stat(filepath.Join(runDir, "ca.pem")); runtime.GOOS != "windows" && info.Mode().Perm() != 0o644 {
		t.Fatalf("runtime CA mode=%o", info.Mode().Perm())
	}
	// CA key is never published in runtime dir.
	if _, err := os.Stat(filepath.Join(runDir, "ca.key")); err == nil {
		t.Fatal("CA key exposed in runtime dir")
	}
	// Runtime CA file is safely recreated if the runtime path is removed.
	if err := os.Remove(filepath.Join(runDir, "ca.pem")); err != nil {
		t.Fatal(err)
	}
	if err := pki.EnsureRuntimeCA(); err != nil {
		t.Fatalf("recreate runtime CA: %v", err)
	}
	if _, err := os.Stat(filepath.Join(runDir, "ca.pem")); err != nil {
		t.Fatalf("runtime CA not recreated: %v", err)
	}
	pair, err := pki.EnsureInstanceCert("instance-1")
	if err != nil {
		t.Fatalf("ensure instance cert: %v", err)
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(leaf.IPAddresses) != 1 || !leaf.IPAddresses[0].Equal([]byte{127, 0, 0, 1}) {
		t.Fatalf("leaf IP SANs invalid: %+v", leaf.IPAddresses)
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	if _, err := leaf.Verify(x509.VerifyOptions{DNSName: "127.0.0.1", Roots: roots, CurrentTime: base}); err != nil {
		t.Fatalf("leaf verification failed: %v", err)
	}
	// Untrusted CA fails verification.
	otherPKI, _ := NewPKI(filepath.Join(t.TempDir(), "state2"), filepath.Join(t.TempDir(), "run2"), clock.Now)
	otherCA, _, _ := otherPKI.EnsureCA()
	otherRoots := x509.NewCertPool()
	otherRoots.AddCert(otherCA)
	if _, err := leaf.Verify(x509.VerifyOptions{DNSName: "127.0.0.1", Roots: otherRoots, CurrentTime: base}); err == nil {
		t.Fatal("untrusted CA accepted leaf")
	}
	// Expired validity fails verification.
	if _, err := leaf.Verify(x509.VerifyOptions{DNSName: "127.0.0.1", Roots: roots, CurrentTime: leaf.NotAfter.Add(time.Second)}); err == nil {
		t.Fatal("expired leaf accepted")
	}
	// Private TLS material files are 0600.
	for _, name := range []string{"instance-1.crt", "instance-1.key"} {
		info, err := os.Stat(filepath.Join(stateDir, "pki", "instances", name))
		if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
			t.Fatalf("instance pki file %s mode invalid: %v %v", name, info, err)
		}
	}
	// Renewal after 61 days issues a new leaf; CA remains trusted.
	clock.advance(61 * 24 * time.Hour)
	renewed, err := pki.EnsureInstanceCert("instance-1")
	if err != nil {
		t.Fatal(err)
	}
	newLeaf, _ := x509.ParseCertificate(renewed.Certificate[0])
	if newLeaf.SerialNumber.Cmp(leaf.SerialNumber) == 0 {
		t.Fatal("near-expiry leaf was not renewed")
	}
	rootsNow := x509.NewCertPool()
	caNow, _, err := pki.EnsureCA()
	if err != nil {
		t.Fatal(err)
	}
	rootsNow.AddCert(caNow)
	if _, err := newLeaf.Verify(x509.VerifyOptions{DNSName: "127.0.0.1", Roots: rootsNow, CurrentTime: clock.Now()}); err != nil {
		t.Fatalf("renewed leaf verification failed: %v", err)
	}
	// Existing tls config helper uses the leaf; sanity check PEM modes.
	pemBlock, _ := pem.Decode(runtimeCA)
	if pemBlock == nil || pemBlock.Type != "CERTIFICATE" {
		t.Fatal("runtime CA PEM invalid")
	}
	_ = tls.VersionTLS12
}
