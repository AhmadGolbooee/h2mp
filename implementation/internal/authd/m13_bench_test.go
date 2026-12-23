package authd

import (
	"crypto/ed25519"
	"strings"
	"testing"
	"time"
)

func BenchmarkM13AuthdDecisionHMAC(b *testing.B) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		b.Fatal(err)
	}
	tenant, instance := "tenant-bench", "instance-bench"
	pepper := []byte(strings.Repeat("p", 32))
	clock := &fakeClock{wall: time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)}
	users := testUsers(&testing.T{}, tenant, CredentialPepperHex(pepper))
	payload := testPayload(&testing.T{}, tenant, instance, clock.wall.UnixNano(), clock.wall, 900, users, pepper)
	envelope, err := SignSnapshot(priv, payload)
	if err != nil {
		b.Fatal(err)
	}
	cache, err := NewSnapshotCache(CacheOptions{
		InstanceID: instance, TenantID: tenant, PublicKey: pub,
		Now: clock.Now, Monotonic: clock.Monotonic, MaxSkew: 60 * time.Second,
	})
	if err != nil {
		b.Fatal(err)
	}
	if err := cache.Apply(envelope); err != nil {
		b.Fatal(err)
	}
	if d := cache.Decide("alice:alice-secret"); !d.Allow {
		b.Fatalf("snapshot decision not allow: %+v", d)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if d := cache.Decide("alice:alice-secret"); !d.Allow {
			b.Fatalf("decision denied: %+v", d)
		}
	}
	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "decisions/s")
}
