package install

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agent"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/release"
)

func writeAgentTestBundle(t *testing.T, dir, version string, mutate func(*release.BundleManifest)) (release.BundleManifest, string) {
	t.Helper()
	write := func(rel, content string) release.BundleArtifact {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		fileMode := os.FileMode(0o644)
		modeText := "0644"
		if strings.HasPrefix(rel, "bin/") || strings.HasPrefix(rel, "core/") {
			fileMode = 0o755
			modeText = "0755"
		}
		if err := os.WriteFile(full, []byte(content), fileMode); err != nil {
			t.Fatal(err)
		}
		_ = os.Chmod(full, fileMode)
		sum := sha256.Sum256([]byte(content))
		return release.BundleArtifact{Path: rel, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(content)), Mode: modeText}
	}
	var artifacts []release.BundleArtifact
	for _, name := range requiredAgentBinaries {
		artifacts = append(artifacts, write("bin/"+name, "binary "+name+" "+version))
	}
	artifacts = append(artifacts, write("bin/h2mp-wizard", "binary h2mp-wizard "+version))
	artifacts = append(artifacts, write("core/hysteria-linux-amd64", "core-"+version))
	for _, name := range requiredAgentUnits {
		content := "NoNewPrivileges=yes\nProtectSystem=strict\nProtectHome=yes\nPrivateTmp=yes\nRestrictAddressFamilies=AF_UNIX\nUMask=0077\n"
		if name == "h2mp-instance@.service" {
			content += "--disable-update-check\nHYSTERIA_DISABLE_UPDATE_CHECK=1\nSSL_CERT_FILE=/run/h2mp-authd/ca.pem\n"
		}
		artifacts = append(artifacts, write("units/"+name, content))
	}
	pin := core.Pinned()
	m := release.BundleManifest{
		FormatVersion: release.BundleFormatVersion, Version: version, Commit: "agentcommit", BuildDate: "2026-12-22T00:00:00Z",
		Channel: release.ChannelAgent, OS: "linux", Arch: "amd64", MinVersion: "1.0.0-m11",
		CoreVersion: pin.Version, CoreCommit: pin.Commit, CoreSHA256: pin.SHA256, CoreSize: pin.Size,
		CreatedAt: "2026-12-22T00:00:00Z", Artifacts: artifacts,
	}
	if mutate != nil {
		mutate(&m)
	}
	pub, priv, err := release.GenerateSigningKey()
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := release.BundleCanonical(m)
	if err != nil {
		t.Fatal(err)
	}
	sig, err := release.SignBundle(priv, m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), canonical, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.sig"), []byte(hex.EncodeToString(sig)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pubPath := filepath.Join(t.TempDir(), "agent-release.pub")
	if err := release.WritePublicKeyFile(pubPath, pub); err != nil {
		t.Fatal(err)
	}
	return m, pubPath
}

func writeTestCPCA(t *testing.T, dir string) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "h2mp-test-cp-ca"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		IsCA: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature, BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "cp-ca.pem")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func agentTestOptions(t *testing.T, base, bundle, pub, ca, token, url string) Options {
	t.Helper()
	opts := DefaultOptions()
	opts.BundleDir = bundle
	opts.PublicKeyPath = pub
	opts.SkipOwnership = true
	opts.AllowUnsupportedPlatform = true
	opts.Start = false
	opts.ConfigRoot = filepath.Join(base, "etc-h2mp")
	opts.AgentConfigPath = filepath.Join(opts.ConfigRoot, "agent.json")
	opts.AuthdRoot = filepath.Join(base, "etc-authd")
	opts.AuthdConfigPath = filepath.Join(opts.AuthdRoot, "authd.json")
	opts.StateRoot = filepath.Join(base, "state")
	opts.AgentStateRoot = filepath.Join(base, "agent-state")
	opts.AuthdStateRoot = filepath.Join(base, "authd-state")
	opts.RuntimeRoot = filepath.Join(base, "run")
	opts.AuthdRuntimeRoot = filepath.Join(base, "run-authd")
	opts.AgentRuntimeRoot = filepath.Join(base, "run-agent")
	opts.SystemdRoot = filepath.Join(base, "systemd")
	opts.BinaryRoot = filepath.Join(base, "bin")
	opts.CLIBinDir = filepath.Join(base, "clibin")
	opts.MetadataPath = filepath.Join(opts.StateRoot, "install.json")
	opts.ControlPlaneURL = url
	opts.CPCAPath = ca
	opts.EnrollmentTokenPath = token
	opts.Output = &strings.Builder{}
	return opts
}

func TestAgentOnlyInstallUpgradeRollbackAndUninstall(t *testing.T) {
	base := t.TempDir()
	bundle := filepath.Join(base, "bundle-v1")
	_, pub := writeAgentTestBundle(t, bundle, "1.0.0-m12", nil)
	ca := writeTestCPCA(t, base)
	tokenPath := filepath.Join(base, "enroll.token")
	const token = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	if err := os.WriteFile(tokenPath, []byte(token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	opts := agentTestOptions(t, base, bundle, pub, ca, tokenPath, "https://cp.example.test:8443")
	res, err := InstallAgent(context.Background(), opts)
	if err != nil {
		t.Fatalf("install agent: %v", err)
	}
	if res.Channel != release.ChannelAgent || res.Version != "1.0.0-m12" || res.ServicesStarted {
		t.Fatalf("unexpected install result: %+v", res)
	}
	meta, err := loadMetadata(opts.MetadataPath)
	if err != nil || meta.Channel != release.ChannelAgent {
		t.Fatalf("agent metadata: %+v err=%v", meta, err)
	}
	cfg, err := agent.LoadConfig(opts.AgentConfigPath)
	if err != nil || !cfg.IsRemote() || cfg.ControlPlaneURL != "https://cp.example.test:8443" {
		t.Fatalf("agent config: %+v err=%v", cfg, err)
	}
	if cfg.TLSKeyFile != filepath.Join(opts.AgentStateRoot, "tls", "agent.key") || cfg.EnrollmentTokenFile != filepath.Join(opts.AgentStateRoot, "enroll.token") {
		t.Fatalf("agent TLS/token paths not in writable state dir: %+v", cfg)
	}
	tokenData, err := os.ReadFile(filepath.Join(opts.AgentStateRoot, "enroll.token"))
	if err != nil || strings.TrimSpace(string(tokenData)) != token {
		t.Fatalf("installed token mismatch: %q err=%v", tokenData, err)
	}
	if _, err := os.Stat(filepath.Join(opts.BinaryRoot, "h2mp-server")); !os.IsNotExist(err) {
		t.Fatalf("Agent-only install placed h2mp-server binary: %v", err)
	}
	if _, err := os.Stat(filepath.Join(opts.SystemdRoot, "h2mp-server.service")); !os.IsNotExist(err) {
		t.Fatalf("Agent-only install placed h2mp-server unit: %v", err)
	}
	for _, unit := range requiredAgentUnits {
		if _, err := os.Stat(filepath.Join(opts.SystemdRoot, unit)); err != nil {
			t.Fatalf("missing Agent unit %s: %v", unit, err)
		}
	}
	// Idempotent same-version reinstall preserves config and token.
	opts.EnrollmentTokenPath = ""
	opts.CPCAPath = ""
	if _, err := InstallAgent(context.Background(), opts); err != nil {
		t.Fatalf("idempotent Agent reinstall: %v", err)
	}
	// Refuse a standalone bundle on the Agent-only installer.
	standaloneDir := filepath.Join(base, "standalone-bundle")
	_, standalonePub := writeAgentTestBundle(t, standaloneDir, "1.0.0-m12", func(m *release.BundleManifest) {
		m.Channel = release.ChannelStandalone
	})
	badOpts := opts
	badOpts.BundleDir, badOpts.PublicKeyPath = standaloneDir, standalonePub
	if _, err := InstallAgent(context.Background(), badOpts); err == nil {
		t.Fatal("Agent installer accepted a standalone bundle")
	}
	// Upgrade to a newer signed bundle.
	v2Bundle := filepath.Join(base, "bundle-v2")
	_, v2Pub := writeAgentTestBundle(t, v2Bundle, "1.0.0-m12.1", nil)
	upOpts := opts
	upOpts.BundleDir, upOpts.PublicKeyPath = v2Bundle, v2Pub
	upRes, err := UpgradeAgent(context.Background(), upOpts)
	if err != nil {
		t.Fatalf("upgrade agent: %v", err)
	}
	if upRes.Version != "1.0.0-m12.1" || upRes.UpgradedFrom != "1.0.0-m12" || upRes.Channel != release.ChannelAgent || upRes.PreUpgradeBackup != "" {
		t.Fatalf("unexpected upgrade result: %+v", upRes)
	}
	bin, _ := os.ReadFile(filepath.Join(opts.BinaryRoot, "h2mp-agent"))
	if !strings.Contains(string(bin), "1.0.0-m12.1") {
		t.Fatalf("binary was not upgraded: %q", bin)
	}
	if _, err := agent.LoadConfig(opts.AgentConfigPath); err != nil {
		t.Fatalf("upgrade lost Agent config: %v", err)
	}
	// Downgrade is refused.
	downOpts := opts
	downOpts.BundleDir, downOpts.PublicKeyPath = bundle, pub
	if _, err := UpgradeAgent(context.Background(), downOpts); err == nil {
		t.Fatal("Agent downgrade was accepted")
	}
	// Snapshot rollback restores v1 binary/metadata.
	entries, err := os.ReadDir(filepath.Join(opts.StateRoot, "upgrade-snapshots"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("upgrade snapshot missing: %v %v", entries, err)
	}
	snapshotDir := filepath.Join(opts.StateRoot, "upgrade-snapshots", entries[0].Name())
	if err := RollbackAgentUpgrade(opts, snapshotDir); err != nil {
		t.Fatalf("rollback agent: %v", err)
	}
	meta, _ = loadMetadata(opts.MetadataPath)
	if meta.Version != "1.0.0-m12" {
		t.Fatalf("rollback metadata version=%q", meta.Version)
	}
	bin, _ = os.ReadFile(filepath.Join(opts.BinaryRoot, "h2mp-agent"))
	if !strings.Contains(string(bin), "1.0.0-m12") || strings.Contains(string(bin), "1.0.0-m12.1") {
		t.Fatalf("rollback did not restore old binary: %q", bin)
	}
	// Runtime authd publishes its public CA in the runtime directory; uninstall
	// must not leave that runtime asset/directory behind.
	runtimeCA := filepath.Join(opts.AuthdRuntimeRoot, "ca.pem")
	if err := os.MkdirAll(opts.AuthdRuntimeRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(runtimeCA, []byte("public runtime CA"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Default uninstall removes application but preserves config/token/state.
	if err := UninstallAgent(opts); err != nil {
		t.Fatalf("uninstall agent: %v", err)
	}
	if _, err := os.Stat(runtimeCA); !os.IsNotExist(err) {
		t.Fatalf("uninstall left runtime CA: %v", err)
	}
	if _, err := os.Stat(filepath.Join(opts.BinaryRoot, "h2mp-agent")); !os.IsNotExist(err) {
		t.Fatalf("agent binary not removed: %v", err)
	}
	if _, err := os.Stat(opts.AgentConfigPath); err != nil {
		t.Fatalf("default uninstall removed config: %v", err)
	}
	if _, err := os.Stat(filepath.Join(opts.AgentStateRoot, "enroll.token")); err != nil {
		t.Fatalf("default uninstall removed enrollment token: %v", err)
	}
	// Destructive purge requires confirmation and then removes config/data.
	purge := opts
	purge.PurgeConfig, purge.PurgeData = true, true
	if err := UninstallAgent(purge); err == nil {
		t.Fatal("destructive Agent uninstall without confirmation accepted")
	}
	purge.ConfirmPurge = true
	if err := UninstallAgent(purge); err != nil {
		t.Fatalf("purge uninstall: %v", err)
	}
	if _, err := os.Stat(opts.AgentConfigPath); !os.IsNotExist(err) {
		t.Fatalf("purged config still exists: %v", err)
	}
	if _, err := os.Stat(opts.AgentStateRoot); !os.IsNotExist(err) {
		t.Fatalf("purged state still exists: %v", err)
	}
}

func TestAgentInstallRejectsUntrustedAndInsecureInputs(t *testing.T) {
	base := t.TempDir()
	bundle := filepath.Join(base, "bundle")
	_, pub := writeAgentTestBundle(t, bundle, "1.0.0-m12", nil)
	ca := writeTestCPCA(t, base)
	tokenPath := filepath.Join(base, "enroll.token")
	const token = "abcdefabcdefabcdefabcdefabcdefabcdefabcdefabcdefabcdefabcdefabcd"
	if err := os.WriteFile(tokenPath, []byte(token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	opts := agentTestOptions(t, base, bundle, pub, ca, tokenPath, "https://cp.example.test")
	// Tampered artifact is rejected before any host mutation.
	tampered := filepath.Join(base, "tampered")
	if err := os.CopyFS(tampered, os.DirFS(bundle)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tampered, "bin", "h2mp-agent"), []byte("tampered"), 0o755); err != nil {
		t.Fatal(err)
	}
	bad := opts
	bad.BundleDir = tampered
	if _, err := InstallAgent(context.Background(), bad); err == nil {
		t.Fatal("tampered Agent bundle accepted")
	}
	if _, err := os.Stat(opts.MetadataPath); !os.IsNotExist(err) {
		t.Fatal("failed verification left install metadata")
	}
	// Insecure token mode rejected on POSIX.
	if os.PathSeparator != '\\' {
		if err := os.Chmod(tokenPath, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := InstallAgent(context.Background(), opts); err == nil {
			t.Fatal("world-readable enrollment token accepted")
		}
		_ = os.Chmod(tokenPath, 0o600)
	}
	// Insecure Control Plane URL is rejected before install.
	badURL := opts
	badURL.ControlPlaneURL = "http://cp.example.test"
	if _, err := InstallAgent(context.Background(), badURL); err == nil {
		t.Fatal("insecure Control Plane URL accepted")
	}
	// Wrong signing key rejected.
	_, otherPub := writeAgentTestBundle(t, filepath.Join(base, "other"), "1.0.0-m12", nil)
	badKey := opts
	badKey.PublicKeyPath = otherPub
	if _, err := InstallAgent(context.Background(), badKey); err == nil {
		t.Fatal("wrong signing key accepted")
	}
}
