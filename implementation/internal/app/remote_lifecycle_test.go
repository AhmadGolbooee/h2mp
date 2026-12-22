package app_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/ops"
	"h2mp.local/h2mp/internal/release"
)

func remoteLifecyclePrincipal(t *testing.T) (*testEnv, *app.Principal, domain.TenantScope) {
	t.Helper()
	e := newTestEnv(t)
	boot := e.bootstrap()
	login := e.login(boot.AdminUsername, boot.OneTimePassword)
	changed := e.changeBootstrapPassword(login.SessionToken, boot.OneTimePassword, "Remote-Lifecycle-Pass-2026!")
	p, err := e.svc.AuthenticateSession(e.ctx, changed.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	scope, err := domain.NewTenantScope(boot.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	return e, p, scope
}

func createRemoteAgent(t *testing.T, e *testEnv, p *app.Principal, scope domain.TenantScope, name, version string) (domain.ID, domain.LocalAgent) {
	t.Helper()
	view, err := e.svc.CreateRemoteServer(e.ctx, p, app.CreateRemoteServerInput{Name: name})
	if err != nil {
		t.Fatal(err)
	}
	serverID := domain.ID(view.ServerID)
	agentID := mustID(t)
	la, err := e.st.AgentCredentials().CreateAgent(e.ctx, scope, serverID, agentID, agentproto.ProtocolVersion, version, "linux", "amd64", ops.Capabilities(), e.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.LocalAgents().UpdateAgentHeartbeat(e.ctx, scope, agentID, e.clock.Now(), agentproto.ProtocolVersion, version, "linux", "amd64", ops.Capabilities(), nil, 0, "online"); err != nil {
		t.Fatal(err)
	}
	la, _ = e.st.LocalAgents().GetAgent(e.ctx, scope, agentID)
	return serverID, la
}

func signedAgentBundleArchive(t *testing.T, version string) ([]byte, string, release.BundleManifest) {
	t.Helper()
	bins, _ := release.RequiredBundleBinaries(release.ChannelAgent)
	units, _ := release.RequiredBundleUnits(release.ChannelAgent)
	files := map[string]string{}
	for _, b := range bins {
		files["bin/"+b] = "binary " + b + " " + version
	}
	files["core/hysteria-linux-amd64"] = "core-" + version
	for _, u := range units {
		content := "NoNewPrivileges=yes\nProtectSystem=strict\nProtectHome=yes\nPrivateTmp=yes\nRestrictAddressFamilies=AF_UNIX\nUMask=0077\n"
		if u == "h2mp-instance@.service" {
			content += "--disable-update-check\nHYSTERIA_DISABLE_UPDATE_CHECK=1\nSSL_CERT_FILE=/run/h2mp-authd/ca.pem\n"
		}
		files["units/"+u] = content
	}
	var artifacts []release.BundleArtifact
	for path, content := range files {
		mode := "0644"
		if strings.HasPrefix(path, "bin/") || strings.HasPrefix(path, "core/") {
			mode = "0755"
		}
		sum := sha256.Sum256([]byte(content))
		artifacts = append(artifacts, release.BundleArtifact{Path: path, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(content)), Mode: mode})
	}
	pin := core.Pinned()
	m := release.BundleManifest{
		FormatVersion: release.BundleFormatVersion, Version: version, Commit: "closurecommit", BuildDate: "2026-12-22T00:00:00Z",
		Channel: release.ChannelAgent, OS: "linux", Arch: "amd64", MinVersion: "1.0.0-m11",
		CoreVersion: pin.Version, CoreCommit: pin.Commit, CoreSHA256: pin.SHA256, CoreSize: pin.Size,
		CreatedAt: "2026-12-22T00:00:00Z", Artifacts: artifacts,
	}
	pub, priv, err := release.GenerateSigningKey()
	if err != nil {
		t.Fatal(err)
	}
	canonical, _ := release.BundleCanonical(m)
	sig, _ := release.SignBundle(priv, m)
	files["manifest.json"] = string(canonical)
	files["manifest.sig"] = hex.EncodeToString(sig) + "\n"
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for path, content := range files {
		mode := int64(0o644)
		if strings.HasPrefix(path, "bin/") || strings.HasPrefix(path, "core/") {
			mode = 0o755
		}
		_ = tw.WriteHeader(&tar.Header{Name: path, Typeflag: tar.TypeReg, Mode: mode, Size: int64(len(content)), ModTime: time.Unix(0, 0)})
		_, _ = tw.Write([]byte(content))
	}
	_ = tw.Close()
	_ = gz.Close()
	return buf.Bytes(), hex.EncodeToString(pub), m
}

func pollAndFinishTask(t *testing.T, e *testEnv, scope domain.TenantScope, la domain.LocalAgent, assignResult string, success bool, errorCode string) domain.OperationTask {
	t.Helper()
	poll, err := e.svc.Ops().Poll(e.ctx, scope, la, 0, 4)
	if err != nil || len(poll) != 1 {
		t.Fatalf("poll: %+v err=%v", poll, err)
	}
	a := poll[0]
	if _, err := e.svc.Ops().Ack(e.ctx, scope, la, domain.ID(a.TaskID), a.Attempt, a.LeaseID); err != nil {
		t.Fatal(err)
	}
	req := ops.ResultInput{TaskID: domain.ID(a.TaskID), Attempt: a.Attempt, LeaseID: a.LeaseID, Success: success, Result: json.RawMessage(assignResult)}
	if !success {
		req.ErrorClass = agentproto.ErrorClassPermanent
		req.ErrorCode = errorCode
		req.ErrorMessage = "target-side failure"
	}
	if _, err := e.svc.Ops().ReportResult(e.ctx, scope, la, req); err != nil {
		t.Fatal(err)
	}
	task, err := e.svc.Ops().Get(e.ctx, scope, domain.ID(a.TaskID))
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func TestRemoteNodeBackupRestoreLifecycleAndScoping(t *testing.T) {
	e, p, scope := remoteLifecyclePrincipal(t)
	serverA, agentA := createRemoteAgent(t, e, p, scope, "edge-a", "1.0.0-m12")
	_, agentB := createRemoteAgent(t, e, p, scope, "edge-b", "1.0.0-m12")
	view, err := e.svc.CreateNodeBackup(e.ctx, p, serverA)
	if err != nil {
		t.Fatalf("create node backup: %v", err)
	}
	// Key is wrapped in durable storage, never in task parameters, and cannot be fetched by another server's Agent.
	task := view.OperationTaskID
	taskID := domain.ID(task)
	stored, err := e.svc.Ops().Get(e.ctx, scope, taskID)
	if err != nil || strings.Contains(stored.Parameters, "key_hex") || strings.Contains(stored.Parameters, "0123456789") {
		t.Fatalf("task parameters unexpectedly carry key material: %+v err=%v", stored, err)
	}
	keyResp, err := e.svc.BackupKeyForAgent(e.ctx, scope, agentA, view.Backup.ID)
	if err != nil || len(keyResp.KeyHex) != 64 {
		t.Fatalf("owner backup key: %+v err=%v", keyResp, err)
	}
	if _, err := e.svc.BackupKeyForAgent(e.ctx, scope, agentB, view.Backup.ID); !domain.IsCode(err, domain.ProblemNotFound) {
		t.Fatalf("cross-server backup key access error=%v", err)
	}
	rec, err := e.st.RemoteLifecycle().Get(e.ctx, scope, "backup_key", string(view.Backup.ID))
	if err != nil || strings.Contains(rec.Payload, keyResp.KeyHex) {
		t.Fatalf("backup key stored in plaintext or missing: %+v err=%v", rec, err)
	}
	archiveHash := strings.Repeat("a", 64)
	pollAndFinishTask(t, e, scope, agentA, `{"backup_id":"`+string(view.Backup.ID)+`","archive_sha256":"`+archiveHash+`","size_bytes":4096,"files":3}`, true, "")
	backups, err := e.svc.ListNodeBackups(e.ctx, p, serverA, 10)
	if err != nil || len(backups) != 1 || backups[0].Status != "completed" || backups[0].ManifestSHA256 != archiveHash || backups[0].SizeBytes != 4096 {
		t.Fatalf("completed node backup: %+v err=%v", backups, err)
	}
	restore, err := e.svc.CreateNodeRestore(e.ctx, p, view.Backup.ID, "RESTORE "+string(view.Backup.ID))
	if err != nil {
		t.Fatalf("create restore: %v", err)
	}
	if restore.Restore.Status == "succeeded" || restore.Restore.OperationTaskID == nil || *restore.Restore.OperationTaskID == "" {
		t.Fatalf("restore reported success before target result: %+v", restore.Restore)
	}
	// Restore task is routed to the backup's owning server only.
	if pollB, err := e.svc.Ops().Poll(e.ctx, scope, agentB, 0, 4); err != nil || len(pollB) != 0 {
		t.Fatalf("restore leaked to other server: %+v err=%v", pollB, err)
	}
	pollAndFinishTask(t, e, scope, agentA, `{"backup_id":"`+string(view.Backup.ID)+`","restored":true,"files":3,"pre_restore_backup_id":"pre-restore-1","archive_sha256":"`+archiveHash+`","plaintext_sha256":"`+strings.Repeat("b", 64)+`"}`, true, "")
	restoreOps, err := e.svc.ListRestoreOperations(e.ctx, p, "", 10)
	if err != nil || len(restoreOps) != 1 || restoreOps[0].Status != "succeeded" {
		t.Fatalf("restore completion: %+v err=%v", restoreOps, err)
	}
	if !strings.Contains(restoreOps[0].Result, `"verified_target_side":true`) {
		t.Fatalf("restore result missing target-side verification: %s", restoreOps[0].Result)
	}
	// A failed target-side restore is reported failed, not succeeded.
	restore2, err := e.svc.CreateNodeRestore(e.ctx, p, view.Backup.ID, "RESTORE "+string(view.Backup.ID))
	if err != nil {
		t.Fatal(err)
	}
	pollAndFinishTask(t, e, scope, agentA, `{}`, false, "restore_failed")
	op2, err := e.svc.GetRestoreOperation(e.ctx, p, domain.ID(restore2.Restore.ID))
	if err != nil || op2.Status != "failed" {
		t.Fatalf("failed restore status: %+v err=%v", op2, err)
	}
	// Cross-tenant server backup list is 404.
	tenant, admin := e.createTenantOwner("other", "other-owner", "Other-Owner-Pass-2026!")
	_ = admin
	login, err := e.svc.Login(e.ctx, app.LoginInput{Username: "other-owner", Password: "Other-Owner-Pass-2026!", TenantSlug: tenant.Slug})
	if err != nil {
		t.Fatal(err)
	}
	other, err := e.svc.AuthenticateSession(e.ctx, login.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.ListNodeBackups(e.ctx, other, serverA, 10); !domain.IsCode(err, domain.ProblemNotFound) {
		t.Fatalf("cross-tenant node backup list error=%v", err)
	}
}

func TestRemoteUpdateWaveCanaryHealthGateAndAbort(t *testing.T) {
	e, p, scope := remoteLifecyclePrincipal(t)
	serverA, agentA := createRemoteAgent(t, e, p, scope, "canary-a", "1.0.0-m12")
	serverB, agentB := createRemoteAgent(t, e, p, scope, "rest-b", "1.0.0-m12")
	_ = agentA
	archive, pubHex, manifest := signedAgentBundleArchive(t, "1.0.0-m12.2")
	artifact, err := e.svc.UploadUpdateBundle(e.ctx, p, pubHex, archive)
	if err != nil {
		t.Fatalf("upload update bundle: %v", err)
	}
	if artifact.Version != manifest.Version || artifact.Channel != "agent" || len(artifact.SHA256) != 64 {
		t.Fatalf("artifact view: %+v", artifact)
	}
	// Tampered/truncated upload is rejected.
	tampered := append([]byte(nil), archive[:len(archive)-100]...)
	if _, err := e.svc.UploadUpdateBundle(e.ctx, p, pubHex, tampered); err == nil {
		t.Fatal("tampered update bundle accepted by Control Plane")
	}
	plan, err := e.svc.CreateUpdatePlan(e.ctx, p, app.UpdatePlanInput{
		ArtifactID: artifact.ID, CanaryPercent: 10, ServerIDs: []string{string(serverA), string(serverB)}, HealthGateSecs: 60,
	})
	if err != nil {
		t.Fatalf("create plan: %v", err)
	}
	if plan.Status != "running" || len(plan.Targets) != 2 {
		t.Fatalf("plan initial state: %+v", plan)
	}
	// Only canary task exists initially; rest server must not be dispatched before health gate.
	canaryID := plan.Targets[0].ServerID
	canaryAgent, restAgent := agentA, agentB
	if canaryID == string(serverB) {
		canaryAgent, restAgent = agentB, agentA
	}
	if pollB, err := e.svc.Ops().Poll(e.ctx, scope, restAgent, 0, 4); err != nil || len(pollB) != 0 {
		t.Fatalf("rest wave dispatched before canary gate: %+v err=%v", pollB, err)
	}
	canaryPoll, err := e.svc.Ops().Poll(e.ctx, scope, canaryAgent, 0, 4)
	if err != nil || len(canaryPoll) != 1 {
		t.Fatalf("canary poll: %+v err=%v", canaryPoll, err)
	}
	if _, err := e.svc.Ops().Ack(e.ctx, scope, canaryAgent, domain.ID(canaryPoll[0].TaskID), canaryPoll[0].Attempt, canaryPoll[0].LeaseID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Ops().ReportResult(e.ctx, scope, canaryAgent, ops.ResultInput{
		TaskID: domain.ID(canaryPoll[0].TaskID), Attempt: canaryPoll[0].Attempt, LeaseID: canaryPoll[0].LeaseID,
		Success: true, Result: json.RawMessage(`{"update_id":"` + artifact.ID + `","version":"1.0.0-m12.2","applied":true,"channel":"agent","core_installed_sha256":"` + strings.Repeat("c", 64) + `","manifest_sha256":"` + strings.Repeat("d", 64) + `","restart_required":true}`),
	}); err != nil {
		t.Fatal(err)
	}
	// Task success alone is NOT enough: no wave 2/3 task until Agent heartbeat reports target version.
	if pollB, err := e.svc.Ops().Poll(e.ctx, scope, restAgent, 0, 4); err != nil || len(pollB) != 0 {
		t.Fatalf("rest wave dispatched without target version heartbeat: %+v err=%v", pollB, err)
	}
	if err := e.st.LocalAgents().UpdateAgentHeartbeat(e.ctx, scope, canaryAgent.AgentID, e.clock.Now(), agentproto.ProtocolVersion, "1.0.0-m12.2", "linux", "amd64", ops.Capabilities(), nil, 0, "online"); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.AdvanceUpdatePlan(e.ctx, scope, domain.ID(plan.ID), ops.Actor{Type: domain.ActorSystem}); err != nil {
		t.Fatal(err)
	}
	updated, err := e.svc.GetUpdatePlan(e.ctx, p, domain.ID(plan.ID))
	if err != nil {
		t.Fatal(err)
	}
	if updated.CurrentWave != 3 {
		t.Fatalf("next wave=%d want 3: %+v", updated.CurrentWave, updated)
	}
	restPoll, err := e.svc.Ops().Poll(e.ctx, scope, restAgent, 0, 4)
	if err != nil || len(restPoll) != 1 {
		t.Fatalf("rest poll after canary gate: %+v err=%v", restPoll, err)
	}
	if _, err := e.svc.Ops().Ack(e.ctx, scope, restAgent, domain.ID(restPoll[0].TaskID), restPoll[0].Attempt, restPoll[0].LeaseID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Ops().ReportResult(e.ctx, scope, restAgent, ops.ResultInput{
		TaskID: domain.ID(restPoll[0].TaskID), Attempt: restPoll[0].Attempt, LeaseID: restPoll[0].LeaseID,
		Success: false, ErrorClass: agentproto.ErrorClassPermanent, ErrorCode: "update_outcome_invalid", ErrorMessage: "target-side update failed",
	}); err != nil {
		t.Fatal(err)
	}
	failed, err := e.svc.GetUpdatePlan(e.ctx, p, domain.ID(plan.ID))
	if err != nil || failed.Status != "failed" {
		t.Fatalf("plan after wave failure: %+v err=%v", failed, err)
	}
	if _, err := e.svc.AbortUpdatePlan(e.ctx, p, domain.ID(plan.ID), "noop"); err == nil {
		t.Fatal("aborting terminal plan succeeded")
	}
	// New plan can be aborted safely.
	plan2, err := e.svc.CreateUpdatePlan(e.ctx, p, app.UpdatePlanInput{ArtifactID: artifact.ID, ServerIDs: []string{string(serverA)}, HealthGateSecs: 60})
	if err != nil {
		t.Fatal(err)
	}
	aborted, err := e.svc.AbortUpdatePlan(e.ctx, p, domain.ID(plan2.ID), "operator_window")
	if err != nil || aborted.Status != "aborted" {
		t.Fatalf("abort plan: %+v err=%v", aborted, err)
	}
	_ = os.ErrNotExist
	_ = filepath.Separator
}
