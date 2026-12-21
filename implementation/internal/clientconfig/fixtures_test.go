package clientconfig

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"h2mp.local/h2mp/internal/domain"
)

// TestM8ClientFixtures pins the rendered URI/Clash/sing-box/JSON outputs as
// parser fixtures. Update with H2MP_UPDATE_M8_FIXTURES=1 when renderer output
// intentionally changes; fixture files are checked into testdata/m8.
func TestM8ClientFixtures(t *testing.T) {
	cases := []struct {
		format string
		file   string
	}{
		{domain.SubscriptionFormatURI, "uri.txt"},
		{domain.SubscriptionFormatClash, "clash.yaml"},
		{domain.SubscriptionFormatSingBox, "singbox.json"},
		{domain.SubscriptionFormatJSON, "json.json"},
	}
	dir := filepath.Join("testdata", "m8")
	if _, err := os.Stat(filepath.Join("internal", "clientconfig", "testdata", "m8")); err == nil {
		dir = filepath.Join("internal", "clientconfig", "testdata", "m8")
	}
	if os.Getenv("H2MP_UPDATE_M8_FIXTURES") == "1" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range cases {
		body, _, err := Render(baseInput(tc.format))
		if err != nil {
			t.Fatalf("render %s: %v", tc.format, err)
		}
		path := filepath.Join(dir, tc.file)
		if os.Getenv("H2MP_UPDATE_M8_FIXTURES") == "1" {
			if err := os.WriteFile(path, body, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		fixture, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read fixture %s: %v", path, err)
		}
		if !bytes.Equal(bytes.TrimSpace(fixture), bytes.TrimSpace(body)) {
			t.Fatalf("fixture %s drifted from renderer output:\nfixture:\n%s\nrendered:\n%s", path, fixture, body)
		}
	}
}
