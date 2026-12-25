package helper

import (
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"h2mp.local/h2mp/internal/clientconfig"
	"h2mp.local/h2mp/internal/domain"
)

func nativeValidatorInput(format string) clientconfig.Input {
	return clientconfig.Input{
		SubscriptionID: "sub-validator", Username: "alice", ProfileName: "Default",
		CredentialKind: domain.CredentialUserPass, CredentialSecret: "s3cret-pass",
		Template: clientconfig.Template{BandwidthUpMbps: 50, BandwidthDownMbps: 200},
		Instances: []clientconfig.Instance{{
			ID: "inst-1", Name: "edge-1", ServerHost: "203.0.113.10", Port: 443,
			SNI: "vpn.example.com", ALPN: []string{"h3"}, Enabled: true,
			ObfsType: "gecko", ObfsPassword: "obfs-secret-2026", ObfsMinPacketSize: 512, ObfsMaxPacketSize: 1200,
			CertificateFingerprint:     strings.Repeat("a", 64),
			CertificatePublicKeySHA256: base64.StdEncoding.EncodeToString(make([]byte, 32)),
			HopPortStart:               20000, HopPortEnd: 20010, HopIntervalSeconds: 30,
		}},
		Format: format,
	}
}

// TestNativeConfigsWithActualCoreValidators runs the generated native configs
// through the real Xray, sing-box and Mihomo validators when their binaries are
// provided. It is skipped by default so unit tests remain hermetic.
//
// Example:
//
//	H2MP_XRAY_BIN=/path/xray H2MP_SINGBOX_BIN=/path/sing-box \
//	H2MP_MIHOMO_BIN=/path/mihomo go test ./internal/helper -run TestNativeConfigsWithActualCoreValidators
func TestNativeConfigsWithActualCoreValidators(t *testing.T) {
	xrayBin := strings.TrimSpace(os.Getenv("H2MP_XRAY_BIN"))
	singboxBin := strings.TrimSpace(os.Getenv("H2MP_SINGBOX_BIN"))
	mihomoBin := strings.TrimSpace(os.Getenv("H2MP_MIHOMO_BIN"))
	if xrayBin == "" || singboxBin == "" || mihomoBin == "" {
		t.Skip("set H2MP_XRAY_BIN, H2MP_SINGBOX_BIN and H2MP_MIHOMO_BIN to run actual core validators")
	}
	run := func(name string, args ...string) error {
		out, err := exec.Command(name, args...).CombinedOutput()
		if err != nil {
			return &nativeValidatorError{err: err, output: string(out)}
		}
		return nil
	}
	dir := t.TempDir()
	scenarios := map[string]func(*clientconfig.Input){
		"gecko-hopping-brutal": func(in *clientconfig.Input) {},
		"no-obfs-no-hop-no-bw": func(in *clientconfig.Input) {
			in.Template = clientconfig.Template{}
			in.Instances[0].ObfsType, in.Instances[0].ObfsPassword = "", ""
			in.Instances[0].HopPortStart, in.Instances[0].HopPortEnd, in.Instances[0].HopIntervalSeconds = 0, 0, 0
		},
		"salamander-random-hop": func(in *clientconfig.Input) {
			in.Instances[0].ObfsType, in.Instances[0].ObfsMinPacketSize, in.Instances[0].ObfsMaxPacketSize = "salamander", 0, 0
			in.Instances[0].HopIntervalSeconds = 0
			in.Instances[0].HopMinInterval, in.Instances[0].HopMaxInterval = 15, 45
		},
	}
	for name, mutate := range scenarios {
		for _, tc := range []struct {
			format string
			ext    string
			check  func(path string) error
		}{
			{domain.SubscriptionFormatXray, ".json", func(path string) error {
				return run(xrayBin, "run", "-test", "-c", path)
			}},
			{domain.SubscriptionFormatSingBoxFull, ".json", func(path string) error {
				return run(singboxBin, "check", "-c", path)
			}},
			{domain.SubscriptionFormatMihomo, ".yaml", func(path string) error {
				cfgDir := filepath.Join(dir, "mihomo-"+name)
				if err := os.MkdirAll(cfgDir, 0o755); err != nil {
					return err
				}
				return run(mihomoBin, "-t", "-d", cfgDir, "-f", path)
			}},
		} {
			in := nativeValidatorInput(tc.format)
			mutate(&in)
			body, _, err := clientconfig.Render(in)
			if err != nil {
				t.Fatalf("%s/%s render: %v", name, tc.format, err)
			}
			path := filepath.Join(dir, name+"-"+tc.format+tc.ext)
			if err := os.WriteFile(path, body, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := tc.check(path); err != nil {
				t.Fatalf("%s/%s validator failed: %v\nconfig:\n%s", name, tc.format, err, body)
			}
		}
	}
}

type nativeValidatorError struct {
	err    error
	output string
}

func (e *nativeValidatorError) Error() string { return e.err.Error() + "\n" + e.output }
