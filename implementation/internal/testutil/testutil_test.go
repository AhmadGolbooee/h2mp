package testutil_test

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/testutil"
	"h2mp.local/h2mp/internal/version"
)

func TestFixedClock(t *testing.T) {
	start := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	clock := testutil.NewFixedClock(start)
	testutil.RequireEqual(t, clock.Now(), start, "initial time")
	clock.Advance(90 * time.Minute)
	testutil.RequireEqual(t, clock.Now(), start.Add(90*time.Minute), "advanced time")
	next := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	clock.Set(next)
	testutil.RequireEqual(t, clock.Now(), next, "set time")
}

func TestEphemeralKeypairAndSHA256(t *testing.T) {
	pub, priv := testutil.EphemeralKeypair(t)
	testutil.Require(t, len(pub) > 0 && len(priv) > 0, "empty keypair")
	testutil.RequireEqual(t, testutil.SHA256Hex([]byte("abc")), "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad", "sha256 abc")
}

func TestSetBuildInfoRestores(t *testing.T) {
	original := version.Build()
	t.Run("override", func(t *testing.T) {
		testutil.SetBuildInfo(t, "9.9.9-test", "deadbeef", "2026-12-19T00:00:00Z", "true")
		info := version.Build()
		testutil.RequireEqual(t, info.Version, "9.9.9-test", "version")
		testutil.RequireEqual(t, info.Commit, "deadbeef", "commit")
		testutil.RequireEqual(t, info.Date, "2026-12-19T00:00:00Z", "date")
		testutil.RequireEqual(t, info.Dirty, "true", "dirty")
	})
	after := version.Build()
	testutil.RequireEqual(t, after, original, "restored build info")
}

func TestTempDirWriteFileAndDecodeJSON(t *testing.T) {
	dir := testutil.TempDir(t)
	testutil.WriteFile(t, dir, "sample.json", []byte(`{"ok":true}`))
	var parsed map[string]any
	testutil.DecodeJSON(t, bytes.NewReader([]byte(`{"value":"x","n":1}`)), &parsed)
	testutil.RequireEqual(t, parsed["value"].(string), "x", "decoded value")
	testutil.RequireEqual(t, parsed["n"].(float64), float64(1), "decoded n")
	raw, err := json.Marshal(parsed)
	testutil.RequireNoError(t, err, "marshal")
	testutil.Require(t, len(raw) > 0, "empty raw json")
}
