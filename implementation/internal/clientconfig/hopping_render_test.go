package clientconfig

import (
	"strings"
	"testing"

	"h2mp.local/h2mp/internal/domain"
)

func hopInput(format string) Input {
	in := baseInput(format)
	in.Instances[0].Port = 443
	in.Instances[0].HopPortStart = 20000
	in.Instances[0].HopPortEnd = 20010
	in.Instances[0].HopIntervalSeconds = 30
	return in
}

func TestHoppingRenderSupportedFormats(t *testing.T) {
	body, _, err := Render(hopInput(domain.SubscriptionFormatURI))
	if err != nil {
		t.Fatalf("uri: %v", err)
	}
	if !strings.Contains(string(body), "203.0.113.10:20000-20010") || strings.Contains(string(body), "hopInterval") {
		t.Fatalf("URI hopping output: %s", body)
	}
	body, _, err = Render(hopInput(domain.SubscriptionFormatClash))
	if err != nil {
		t.Fatalf("clash: %v", err)
	}
	for _, needle := range []string{`ports: "20000-20010"`, "hop-interval: 30", "skip-cert-verify: false"} {
		if !strings.Contains(string(body), needle) {
			t.Fatalf("Clash hopping output missing %q:\n%s", needle, body)
		}
	}
	if strings.Contains(string(body), "skip-cert-verify: true") {
		t.Fatalf("Clash output contains insecure TLS: %s", body)
	}
	body, _, err = Render(hopInput(domain.SubscriptionFormatSingBox))
	if err != nil {
		t.Fatalf("singbox: %v", err)
	}
	for _, needle := range []string{`"server_ports": [`, `"20000:20010"`, `"hop_interval": "30s"`, `"insecure": false`} {
		if !strings.Contains(string(body), needle) {
			t.Fatalf("sing-box hopping output missing %q:\n%s", needle, body)
		}
	}
	if strings.Contains(string(body), `"server_port"`) {
		t.Fatalf("sing-box hopping output must not conflict with server_port: %s", body)
	}
	body, _, err = Render(hopInput(domain.SubscriptionFormatJSON))
	if err != nil {
		t.Fatalf("json: %v", err)
	}
	for _, needle := range []string{`"port_range": "20000-20010"`, `"mode": "fixed"`, `"seconds": 30`} {
		if !strings.Contains(string(body), needle) {
			t.Fatalf("JSON hopping output missing %q:\n%s", needle, body)
		}
	}
}

func TestHoppingRenderRandomAndValidation(t *testing.T) {
	in := hopInput(domain.SubscriptionFormatClash)
	in.Instances[0].HopIntervalSeconds = 0
	in.Instances[0].HopMinInterval = 15
	in.Instances[0].HopMaxInterval = 45
	body, _, err := Render(in)
	if err != nil || !strings.Contains(string(body), `hop-interval: "15-45"`) {
		t.Fatalf("random hopping: %v\n%s", err, body)
	}
	// Range containing the base port is rejected.
	in = hopInput(domain.SubscriptionFormatClash)
	in.Instances[0].HopPortStart = 443
	in.Instances[0].HopPortEnd = 500
	if _, _, err := Render(in); err == nil {
		t.Fatal("range containing base port accepted")
	}
	// Interval without range is rejected.
	in = baseInput(domain.SubscriptionFormatClash)
	in.Instances[0].HopIntervalSeconds = 30
	if _, _, err := Render(in); err == nil {
		t.Fatal("interval without range accepted")
	}
	// Invalid random interval order is rejected.
	in = hopInput(domain.SubscriptionFormatClash)
	in.Instances[0].HopIntervalSeconds = 0
	in.Instances[0].HopMinInterval = 60
	in.Instances[0].HopMaxInterval = 30
	if _, _, err := Render(in); err == nil {
		t.Fatal("invalid random interval accepted")
	}
}
