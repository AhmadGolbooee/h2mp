package agentremote_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agent"
	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/helper"
	"h2mp.local/h2mp/internal/install"
	"h2mp.local/h2mp/internal/ops"
	"h2mp.local/h2mp/internal/release"
)

func writeAgentReleaseBundle(t *testing.T, dir, version string) (string, string) {
	t.Helper()
	bins, _ := release.RequiredBundleBinaries(release.ChannelAgent)
	units, _ := release.RequiredBundleUnits(release.ChannelAgent)
	write := func(rel, content string, mode os.FileMode) release.BundleArtifact {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
		_ = os.Chmod(full, mode)
		sum := sha256.Sum256([]byte(content))
		modeText := "0644"
		if mode == 0o755 {
			modeText = "0755"
		}
		return release.BundleArtifact{Path: rel, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(content)), Mode: modeText}
	}
	var artifacts []release.BundleArtifact
	for _, b := range bins {
		artifacts = append(artifacts, write("bin/"+b, "binary "+b+" "+version, 0o755))
	}
	artifacts = append(artifacts, write("core/hysteria-linux-amd64", "core-"+version, 0o755))
	for _, u := range units {
		content := "NoNewPrivileges=yes\nProtectSystem=strict\nProtectHome=yes\nPrivateTmp=yes\nRestrictAddressFamilies=AF_UNIX\nUMask=0077\n"
		if u == "h2mp-instance@.service" {
			content += "--disable-update-check\nHYSTERIA_DISABLE_UPDATE_CHECK=1\nSSL_CERT_FILE=/run/h2mp-authd/ca.pem\n"
		}
		artifacts = append(artifacts, write("units/"+u, content, 0o644))
	}
	pin := core.Pinned()
	m := release.BundleManifest{
		FormatVersion: release.BundleFormatVersion, Version: version, Commit: "closure-" + version,
		BuildDate: "2026-12-22T00:00:00Z", Channel: release.ChannelAgent, OS: "linux", Arch: "amd64",
		MinVersion: "1.0.0-m11", CoreVersion: pin.Version, CoreCommit: pin.Commit,
		CoreSHA256: pin.SHA256, CoreSize: pin.Size, CreatedAt: "2026-12-22T00:00:00Z", Artifacts: artifacts,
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
	pubPath := filepath.Join(t.TempDir(), "release.pub")
	if err := release.WritePublicKeyFile(pubPath, pub); err != nil {
		t.Fatal(err)
	}
	return pubPath, hex.EncodeToString(pub)
}

func archiveReleaseDir(t *testing.T, dir string) []byte {
	t.Helper()
	var files []string
	if err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, rel := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		data, err := os.ReadFile(full)
		if err != nil {
			t.Fatal(err)
		}
		info, _ := os.Stat(full)
		if err := tw.WriteHeader(&tar.Header{Name: rel, Typeflag: tar.TypeReg, Mode: int64(info.Mode().Perm()), Size: int64(len(data)), ModTime: time.Unix(0, 0)}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestRemoteNodeBackupRestoreAndSignedUpdateEndToEndLinux(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("real helper Unix-socket integration runs on Linux WSL")
	}
	if _, err := os.Stat("/usr/bin/systemctl"); err != nil {
		t.Skip("systemctl binary unavailable for helper validation")
	}
	if _, err := os.Stat("/usr/sbin/nft"); err != nil {
		t.Skip("nft binary unavailable for helper validation")
	}
	e := newM12Env(t)
	serverID := e.createRemote("lifecycle-node")
	token := e.token(serverID)
	base := t.TempDir()
	bundleDir := filepath.Join(base, "bundle-v1")
	pubPath, _ := writeAgentReleaseBundle(t, bundleDir, "1.0.0-m12")
	caPath := filepath.Join(base, "cp-ca.pem")
	if err := os.WriteFile(caPath, e.caPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	tokenSource := filepath.Join(base, "source.token")
	if err := os.WriteFile(tokenSource, []byte(token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	opts := install.DefaultOptions()
	opts.BundleDir = bundleDir
	opts.PublicKeyPath = pubPath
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
	opts.ControlPlaneURL = e.server.URL
	opts.CPCAPath = caPath
	opts.EnrollmentTokenPath = tokenSource
	opts.Output = &strings.Builder{}
	if _, err := install.InstallAgent(e.ctx, opts); err != nil {
		t.Fatalf("real Agent-only install: %v", err)
	}
	// Node instance config file included in node backup scope.
	instanceConfig := filepath.Join(opts.ConfigRoot, "instances", "edge", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(instanceConfig), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(instanceConfig, []byte("listen: :443\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Start real privileged-helper protocol server (unprivileged test process).
	hcfg := helper.DefaultConfig()
	hcfg.RequireRoot = false
	hcfg.RootDir = opts.ConfigRoot
	hcfg.StateDir = filepath.Join(opts.StateRoot, "helper")
	hcfg.AgentStateDir = opts.AgentStateRoot
	hcfg.AuthdRoot = opts.AuthdRoot
	hcfg.AuthdStateDir = opts.AuthdStateRoot
	hcfg.SocketPath = filepath.Join(opts.RuntimeRoot, "helper.sock")
	hcfg.SocketMode = 0o600
	hcfg.AllowedUID = uint32(os.Getuid())
	hcfg.CoreBinaryPath = filepath.Join(opts.BinaryRoot, "hysteria")
	updateOpts := opts
	hcfg.UpdateApplier = func(ctx context.Context, updateID, archivePath, publicKeyPath string) (map[string]any, error) {
		result, err := install.ApplyAgentUpdateStage(ctx, updateOpts, archivePath, publicKeyPath)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"version": result.Version, "commit": result.Commit, "channel": result.Channel,
			"core_installed_sha256": result.CoreInstalledSHA256, "manifest_sha256": result.ManifestSHA256,
			"restart_required": true,
		}, nil
	}
	helperServer, err := helper.NewServer(hcfg)
	if err != nil {
		t.Fatalf("helper NewServer: %v", err)
	}
	helperCtx, cancelHelper := context.WithCancel(e.ctx)
	defer cancelHelper()
	if err := helperServer.Start(helperCtx); err != nil {
		t.Fatalf("helper Start: %v", err)
	}
	defer helperServer.Close()

	agentCfg, err := agent.LoadConfig(opts.AgentConfigPath)
	if err != nil {
		t.Fatalf("load installed Agent config: %v", err)
	}
	if _, err := agent.EnrollRemote(e.ctx, agentCfg); err != nil {
		t.Fatalf("Agent enrollment through installed config: %v", err)
	}
	rt, err := agent.NewRuntime(agent.Options{Config: agentCfg, BackoffBase: 10 * time.Millisecond, BackoffMax: 100 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	runCtx, cancelRun := context.WithCancel(e.ctx)
	done := make(chan error, 1)
	go func() { done <- rt.Run(runCtx) }()

	wait := func(desc string, check func() bool) {
		t.Helper()
		deadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(deadline) {
			if check() {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		cancelRun()
		<-done
		t.Fatalf("timeout waiting for %s", desc)
	}
	wait("Agent enrollment heartbeat", func() bool {
		agent, err := e.st.LocalAgents().GetAgentByServerID(e.ctx, e.scope, serverID)
		return err == nil && agent.LastHeartbeatAt != nil
	})
	backup, err := e.svc.CreateNodeBackup(e.ctx, e.principal, serverID)
	if err != nil {
		t.Fatalf("create remote backup: %v", err)
	}
	wait("remote node backup completion", func() bool {
		b, err := e.st.Backups().GetBackup(e.ctx, e.scope, backup.Backup.ID)
		return err == nil && b.Status == "completed" && len(b.ManifestSHA256) == 64 && b.SizeBytes > 0
	})
	backupArchive := filepath.Join(hcfg.StateDir, "backups", string(backup.Backup.ID)+".h2mpnb")
	if info, err := os.Lstat(backupArchive); err != nil || !info.Mode().IsRegular() || (info.Mode().Perm()&0o077 != 0) {
		t.Fatalf("node backup archive missing or insecure: %v %v", info, err)
	}
	if err := os.WriteFile(instanceConfig, []byte("changed-after-backup\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	restore, err := e.svc.CreateNodeRestore(e.ctx, e.principal, backup.Backup.ID, "RESTORE "+string(backup.Backup.ID))
	if err != nil {
		t.Fatalf("create remote restore: %v", err)
	}
	wait("remote node restore completion", func() bool {
		op, err := e.st.Backups().GetRestoreOperation(e.ctx, e.scope, restore.Restore.ID)
		return err == nil && op.Status == "succeeded"
	})
	body, _ := os.ReadFile(instanceConfig)
	if string(body) != "listen: :443\n" {
		t.Fatalf("restored instance config mismatch: %q", body)
	}
	op, _ := e.st.Backups().GetRestoreOperation(e.ctx, e.scope, restore.Restore.ID)
	if !strings.Contains(op.Result, "pre_restore_backup_id") || !strings.Contains(op.Result, "verified_target_side") {
		t.Fatalf("restore result missing target-side evidence: %s", op.Result)
	}
	// Signed Agent update upload + plan + real target-side helper apply.
	v2Dir := filepath.Join(base, "bundle-v2")
	_, pubHex := writeAgentReleaseBundle(t, v2Dir, "1.0.0-m12.1")
	archive := archiveReleaseDir(t, v2Dir)
	artifact, err := e.svc.UploadUpdateBundle(e.ctx, e.principal, pubHex, archive)
	if err != nil {
		t.Fatalf("upload signed update bundle: %v", err)
	}
	plan, err := e.svc.CreateUpdatePlan(e.ctx, e.principal, app.UpdatePlanInput{ArtifactID: artifact.ID, ServerIDs: []string{string(serverID)}, HealthGateSecs: 60})
	if err != nil {
		t.Fatalf("create update plan: %v", err)
	}
	wait("Agent signed update task success and installed metadata", func() bool {
		raw, err := os.ReadFile(opts.MetadataPath)
		if err != nil {
			return false
		}
		var meta struct {
			Version string `json:"version"`
		}
		if json.Unmarshal(raw, &meta) != nil || meta.Version != "1.0.0-m12.1" {
			return false
		}
		p, err := e.svc.GetUpdatePlan(e.ctx, e.principal, domain.ID(plan.ID))
		if err != nil || len(p.Targets) != 1 || p.Targets[0].TaskID == "" {
			return false
		}
		task, err := e.svc.Ops().Get(e.ctx, e.scope, domain.ID(p.Targets[0].TaskID))
		return err == nil && task.Status == domain.TaskSucceeded
	})
	bin, _ := os.ReadFile(filepath.Join(opts.BinaryRoot, "h2mp-agent"))
	if !strings.Contains(string(bin), "1.0.0-m12.1") {
		t.Fatalf("real helper update did not install new Agent binary: %q", bin)
	}
	// Stop the old Agent process, then report the new heartbeat version and
	// let the CP health gate advance the plan.
	cancelRun()
	<-done
	client, err := agent.NewRemoteHTTPClient(agentCfg, 5*time.Second, e.clock, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if _, err := client.Heartbeat(e.ctx, "", agentproto.HeartbeatRequest{Sequence: 99, AgentVersion: "1.0.0-m12.1", ProtocolVersion: agentproto.ProtocolVersion, Capabilities: ops.Capabilities()}); err != nil {
		t.Fatalf("new-version heartbeat: %v", err)
	}
	if err := e.svc.AdvanceUpdatePlan(e.ctx, e.scope, domain.ID(plan.ID), ops.Actor{Type: domain.ActorSystem}); err != nil {
		t.Fatalf("advance plan after health gate: %v", err)
	}
	final, err := e.svc.GetUpdatePlan(e.ctx, e.principal, domain.ID(plan.ID))
	if err != nil || final.Status != "completed" || len(final.Targets) != 1 || final.Targets[0].ObservedVersion != "1.0.0-m12.1" {
		t.Fatalf("final update plan: %+v err=%v", final, err)
	}
}
