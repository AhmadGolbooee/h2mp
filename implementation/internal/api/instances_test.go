package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/ops"
)

func TestInstancesAPIConfigLifecycleDesiredStateAndRedaction(t *testing.T) {
	e := newAPIEnv(t, nil)
	c, _ := e.loggedInOwner()
	ctx := context.Background()
	identity, err := e.svc.Ops().EnsureLocalAgent(ctx, "default", "local", agentproto.ProtocolVersion, "0.5.0", "linux", "amd64", ops.Capabilities())
	if err != nil {
		t.Fatalf("ensure local agent: %v", err)
	}
	scope, err := domain.NewTenantScope(e.boot.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	const passwordCanary = "M5_CANARY_AUTH_PASSWORD_123"
	cfg := map[string]any{
		"listen": ":24443",
		"tls": map[string]any{
			"sni_guard": "strict", "sans": []string{"localhost", "127.0.0.1"},
		},
		"auth":               map[string]any{"type": "password", "password": passwordCanary},
		"traffic_stats_port": 29001,
	}
	// Unauthenticated rejected.
	resp, body := e.request(e.newClient(), http.MethodGet, "/api/v1/instances", nil)
	expectProblem(t, resp, body, http.StatusUnauthorized, "unauthenticated")
	// Core version catalog exposes pinned metadata only.
	resp, body = e.request(c, http.MethodGet, "/api/v1/meta/core-versions", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "v2.14.1") || !strings.Contains(string(body), "a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2") {
		t.Fatalf("core versions: %d %s", resp.StatusCode, body)
	}
	if strings.Contains(string(body), passwordCanary) {
		t.Fatal("core version response leaked canary")
	}
	resp, body = e.request(c, http.MethodGet, "/api/v1/meta/core-capabilities?version=v2.14.1", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "stats.loopback_auth") {
		t.Fatalf("core capabilities: %d %s", resp.StatusCode, body)
	}
	if resp, body = e.request(c, http.MethodGet, "/api/v1/meta/core-capabilities?version=v9.9.9", nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown core version: %d %s", resp.StatusCode, body)
	}

	// Invalid configs rejected before any instance/revision is created.
	badCfg := map[string]any{
		"listen":             ":24443",
		"tls":                map[string]any{"sni_guard": "strict"},
		"auth":               map[string]any{"type": "http", "http": map[string]any{"url": "https://127.0.0.1:9443/auth", "insecure": true}},
		"traffic_stats_port": 29001,
	}
	resp, body = e.request(c, http.MethodPost, "/api/v1/instances", map[string]any{"name": "bad-node", "config": badCfg}, withCSRF(e, c))
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("insecure config accepted: %d %s", resp.StatusCode, body)
	}
	commandCfg := map[string]any{"listen": ":24443", "tls": map[string]any{"sni_guard": "strict"}, "auth": map[string]any{"type": "command"}, "traffic_stats_port": 29001}
	if resp, body = e.request(c, http.MethodPost, "/api/v1/instances", map[string]any{"name": "cmd-node", "config": commandCfg}, withCSRF(e, c)); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("command auth accepted: %d %s", resp.StatusCode, body)
	}

	// Create instance with revision 1.
	resp, body = e.request(c, http.MethodPost, "/api/v1/instances", map[string]any{"name": "node-1", "config": cfg}, withCSRF(e, c))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create instance: %d %s", resp.StatusCode, body)
	}
	if strings.Contains(string(body), passwordCanary) || strings.Contains(string(body), "PRIVATE KEY") {
		t.Fatalf("create response leaked secret material: %s", body)
	}
	var created struct {
		Instance struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			Status   string `json:"status"`
			UnitName string `json:"unit_name"`
			Version  int    `json:"version"`
		} `json:"instance"`
		Config struct {
			ID           string `json:"id"`
			Generation   int64  `json:"generation"`
			Status       string `json:"status"`
			ConfigSHA256 string `json:"config_sha256"`
			Certificate  struct {
				FingerprintSHA256 string `json:"fingerprint_sha256"`
				CertPEM           string `json:"cert_pem"`
			} `json:"certificate"`
			Input map[string]any `json:"input"`
		} `json:"config"`
	}
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	if created.Instance.ID == "" || created.Instance.Name != "node-1" || created.Instance.UnitName != "h2mp-instance@node-1.service" || created.Instance.Status != "stopped" {
		t.Fatalf("unexpected instance response: %s", body)
	}
	if created.Config.Generation != 1 || created.Config.Status != "validated" || created.Config.ConfigSHA256 == "" || created.Config.Certificate.FingerprintSHA256 == "" || !strings.Contains(created.Config.Certificate.CertPEM, "BEGIN CERTIFICATE") {
		t.Fatalf("unexpected config metadata: %s", body)
	}
	if auth := created.Config.Input["auth"].(map[string]any); auth["password"] != nil {
		t.Fatalf("redacted config leaked password field: %+v", auth)
	}
	instanceID := created.Instance.ID
	// Duplicate name conflict.
	if resp, body = e.request(c, http.MethodPost, "/api/v1/instances", map[string]any{"name": "node-1", "config": cfg}, withCSRF(e, c)); resp.StatusCode != http.StatusConflict {
		t.Fatalf("duplicate instance: %d %s", resp.StatusCode, body)
	}

	// Desired state served to Agent contains config/cert but API never exposes secrets.
	desired, err := e.svc.DesiredState(ctx, scope, domain.ID(instanceID), 1)
	if err != nil {
		t.Fatalf("desired state: %v", err)
	}
	if desired.ConfigSHA256 != created.Config.ConfigSHA256 || desired.Certificate.FingerprintSHA256 != created.Config.Certificate.FingerprintSHA256 || !strings.Contains(desired.ConfigYAML, "trafficStats:") || !strings.Contains(desired.Certificate.KeyPEM, "PRIVATE KEY") {
		t.Fatalf("unexpected desired state: %+v", desired)
	}
	if _, err := e.svc.DesiredState(ctx, scope, domain.ID(instanceID), 0); err == nil {
		t.Fatal("desired state without active config succeeded")
	}

	// Config GET redacted and PUT new revision.
	resp, body = e.request(c, http.MethodGet, "/api/v1/instances/"+instanceID+"/config", nil)
	if resp.StatusCode != http.StatusOK || strings.Contains(string(body), passwordCanary) || strings.Contains(string(body), "PRIVATE KEY") {
		t.Fatalf("config get: %d %s", resp.StatusCode, body)
	}
	// Dry-run validation.
	resp, body = e.request(c, http.MethodPost, "/api/v1/instances/"+instanceID+"/config/validate", cfg, withCSRF(e, c))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"valid":true`) || strings.Contains(string(body), passwordCanary) {
		t.Fatalf("validate config: %d %s", resp.StatusCode, body)
	}
	cfg2 := map[string]any{
		"listen": ":24444",
		"tls": map[string]any{
			"sni_guard": "strict", "sans": []string{"localhost"},
		},
		"auth":               map[string]any{"type": "password", "password": passwordCanary},
		"traffic_stats_port": 29002,
	}
	resp, body = e.request(c, http.MethodPut, "/api/v1/instances/"+instanceID+"/config", cfg2, withCSRF(e, c))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("put config: %d %s", resp.StatusCode, body)
	}
	var rev2 struct {
		Generation   int64  `json:"generation"`
		ConfigSHA256 string `json:"config_sha256"`
	}
	_ = json.Unmarshal(body, &rev2)
	if rev2.Generation != 2 || rev2.ConfigSHA256 == "" || rev2.ConfigSHA256 == created.Config.ConfigSHA256 {
		t.Fatalf("unexpected revision 2: %s", body)
	}
	if resp, body = e.request(c, http.MethodPut, "/api/v1/instances/"+instanceID+"/config", badCfg, withCSRF(e, c)); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("invalid PUT accepted: %d %s", resp.StatusCode, body)
	}
	// Start before active config conflicts.
	resp, body = e.request(c, http.MethodPost, "/api/v1/instances/"+instanceID+"/actions/start", nil, withCSRF(e, c))
	expectProblem(t, resp, body, http.StatusConflict, "conflict")

	// Apply revision 1 with API idempotency key; replay returns same operation.
	applyBody := map[string]any{"generation": 1}
	resp, body = e.request(c, http.MethodPost, "/api/v1/instances/"+instanceID+"/config/apply", applyBody,
		withCSRF(e, c), withHeader("Idempotency-Key", "apply-rev-1"))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("apply config: %d %s", resp.StatusCode, body)
	}
	var accepted struct {
		OperationID string `json:"operation_id"`
		Status      string `json:"status"`
	}
	_ = json.Unmarshal(body, &accepted)
	if accepted.OperationID == "" || accepted.Status != "queued" {
		t.Fatalf("unexpected apply response: %s", body)
	}
	firstBody := append([]byte(nil), body...)
	resp, body = e.request(c, http.MethodPost, "/api/v1/instances/"+instanceID+"/config/apply", applyBody,
		withCSRF(e, c), withHeader("Idempotency-Key", "apply-rev-1"))
	if resp.StatusCode != http.StatusAccepted || string(body) != string(firstBody) || resp.Header.Get("Idempotent-Replayed") != "true" {
		t.Fatalf("apply replay mismatch: %d %s header=%v", resp.StatusCode, body, resp.Header)
	}
	// Exactly one queued task exists and revision is applying.
	tasks, err := e.svc.Ops().List(ctx, scope, 20)
	if err != nil || len(tasks) != 1 || tasks[0].Type != ops.TaskCoreConfigApply {
		t.Fatalf("apply tasks: %+v err=%v", tasks, err)
	}
	// Per-instance target lock rejects concurrent active operations.
	resp, body = e.request(c, http.MethodPost, "/api/v1/instances/"+instanceID+"/config/apply", map[string]any{"generation": 2}, withCSRF(e, c))
	expectProblem(t, resp, body, http.StatusConflict, "conflict")
	// Simulate Agent execution of config.apply.
	assignments, err := e.svc.Ops().Poll(ctx, scope, identity, 0, 2)
	if err != nil || len(assignments) != 1 || assignments[0].TaskID != accepted.OperationID {
		t.Fatalf("poll apply: %+v err=%v", assignments, err)
	}
	a := assignments[0]
	if _, err := e.svc.Ops().Ack(ctx, scope, identity, domain.ID(a.TaskID), a.Attempt, a.LeaseID); err != nil {
		t.Fatalf("ack apply: %v", err)
	}
	result := map[string]any{
		"instance_id": instanceID, "instance_name": "node-1", "generation": 1,
		"config_sha256": created.Config.ConfigSHA256, "certificate_fingerprint": created.Config.Certificate.FingerprintSHA256,
		"applied": true, "restarted": true, "rolled_back": false, "unit_state": "active", "main_pid": 4242, "stats_ok": true, "healthy": true,
	}
	resultRaw, _ := json.Marshal(result)
	if _, err := e.svc.Ops().ReportResult(ctx, scope, identity, ops.ResultInput{TaskID: domain.ID(a.TaskID), Attempt: a.Attempt, LeaseID: a.LeaseID, Success: true, Result: resultRaw}); err != nil {
		t.Fatalf("report apply result: %v", err)
	}
	resp, body = e.request(c, http.MethodGet, "/api/v1/instances/"+instanceID+"/status", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("instance status: %d %s", resp.StatusCode, body)
	}
	var statusView struct {
		Instance struct {
			Status               string `json:"status"`
			ActiveConfigID       string `json:"active_config_id"`
			ObservedConfigSHA256 string `json:"observed_config_sha256"`
		} `json:"instance"`
		ActiveConfig struct {
			Generation int64 `json:"generation"`
		} `json:"active_config"`
		Drift bool `json:"drift"`
	}
	_ = json.Unmarshal(body, &statusView)
	if statusView.Instance.Status != "running" || statusView.Instance.ActiveConfigID != created.Config.ID || statusView.Instance.ObservedConfigSHA256 != created.Config.ConfigSHA256 || statusView.ActiveConfig.Generation != 1 || statusView.Drift {
		t.Fatalf("unexpected status after apply: %s", body)
	}
	// Lifecycle stop -> stopped, start -> running, status observation healthy/degraded.
	runAction := func(action string, resultFields map[string]any) {
		t.Helper()
		resp, body := e.request(c, http.MethodPost, "/api/v1/instances/"+instanceID+"/actions/"+action, nil, withCSRF(e, c))
		if resp.StatusCode != http.StatusAccepted {
			t.Fatalf("action %s: %d %s", action, resp.StatusCode, body)
		}
		var op struct {
			OperationID string `json:"operation_id"`
		}
		_ = json.Unmarshal(body, &op)
		got, err := e.svc.Ops().Poll(ctx, scope, identity, 0, 2)
		if err != nil || len(got) != 1 || got[0].TaskID != op.OperationID {
			t.Fatalf("poll action %s: %+v err=%v", action, got, err)
		}
		if _, err := e.svc.Ops().Ack(ctx, scope, identity, domain.ID(op.OperationID), got[0].Attempt, got[0].LeaseID); err != nil {
			t.Fatal(err)
		}
		payload := map[string]any{"instance_id": instanceID, "instance_name": "node-1", "generation": 1, "config_sha256": created.Config.ConfigSHA256, "certificate_fingerprint": created.Config.Certificate.FingerprintSHA256}
		for k, v := range resultFields {
			payload[k] = v
		}
		raw, _ := json.Marshal(payload)
		if _, err := e.svc.Ops().ReportResult(ctx, scope, identity, ops.ResultInput{TaskID: domain.ID(op.OperationID), Attempt: got[0].Attempt, LeaseID: got[0].LeaseID, Success: true, Result: raw}); err != nil {
			t.Fatalf("report action %s: %v", action, err)
		}
	}
	runAction("stop", map[string]any{"unit_state": "inactive", "main_pid": 0, "stats_ok": false, "healthy": false})
	resp, body = e.request(c, http.MethodGet, "/api/v1/instances/"+instanceID, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"stopped"`) {
		t.Fatalf("stop status: %d %s", resp.StatusCode, body)
	}
	runAction("start", map[string]any{"unit_state": "active", "main_pid": 4243, "stats_ok": true, "healthy": true})
	runAction("status", map[string]any{"unit_state": "failed", "main_pid": 0, "stats_ok": false, "healthy": false})
	resp, body = e.request(c, http.MethodGet, "/api/v1/instances/"+instanceID+"/status", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"failed"`) {
		t.Fatalf("observed failed status: %d %s", resp.StatusCode, body)
	}
	// Failed config apply with rollback keeps previous active config and running state.
	runAction("start", map[string]any{"unit_state": "active", "main_pid": 4244, "stats_ok": true, "healthy": true})
	resp, body = e.request(c, http.MethodPost, "/api/v1/instances/"+instanceID+"/config/apply", map[string]any{"generation": 2}, withCSRF(e, c))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("apply rev2: %d %s", resp.StatusCode, body)
	}
	var apply2 struct {
		OperationID string `json:"operation_id"`
	}
	_ = json.Unmarshal(body, &apply2)
	got2, err := e.svc.Ops().Poll(ctx, scope, identity, 0, 2)
	if err != nil || len(got2) != 1 {
		t.Fatalf("poll rev2: %+v err=%v", got2, err)
	}
	params2, err := ops.ParseCoreConfigApplyParams(string(got2[0].Parameters))
	if err != nil || params2.PreviousGeneration != 1 {
		t.Fatalf("apply2 params: %+v err=%v", params2, err)
	}
	if _, err := e.svc.Ops().Ack(ctx, scope, identity, domain.ID(apply2.OperationID), got2[0].Attempt, got2[0].LeaseID); err != nil {
		t.Fatal(err)
	}
	failRes, _ := json.Marshal(map[string]any{
		"instance_id": instanceID, "instance_name": "node-1", "generation": 2,
		"config_sha256": rev2.ConfigSHA256, "certificate_fingerprint": params2.CertificateFingerprint,
		"applied": false, "rolled_back": true, "rolled_back_generation": 1, "unit_state": "active", "main_pid": 4244, "stats_ok": true, "healthy": false,
	})
	if _, err := e.svc.Ops().ReportResult(ctx, scope, identity, ops.ResultInput{
		TaskID: domain.ID(apply2.OperationID), Attempt: got2[0].Attempt, LeaseID: got2[0].LeaseID,
		Success: false, Result: failRes, ErrorClass: agentproto.ErrorClassPermanent, ErrorCode: "core_startup_failed", ErrorMessage: "core startup failed; rolled back",
	}); err != nil {
		t.Fatalf("report rollback: %v", err)
	}
	resp, body = e.request(c, http.MethodGet, "/api/v1/instances/"+instanceID+"/status", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status after rollback: %d %s", resp.StatusCode, body)
	}
	if !strings.Contains(string(body), `"status":"running"`) || !strings.Contains(string(body), `"generation":1`) {
		t.Fatalf("rollback did not preserve previous active config: %s", body)
	}
	// Audit contains M5 transitions and never contains secret canary.
	events, err := e.st.Audit().List(ctx, &scope, 200)
	if err != nil {
		t.Fatal(err)
	}
	actions := map[string]bool{}
	for _, ev := range events {
		actions[ev.Action] = true
		if strings.Contains(ev.Metadata, passwordCanary) {
			t.Fatalf("audit metadata leaked canary: %+v", ev)
		}
	}
	for _, want := range []string{"instance.created", "instance.config.validated", "instance.config.applied", "instance.stopped", "instance.started", "instance.config.rolled_back"} {
		if !actions[want] {
			t.Fatalf("missing audit action %s (%v)", want, actions)
		}
	}
	if err := e.st.Audit().VerifyChain(ctx, &scope); err != nil {
		t.Fatalf("audit chain: %v", err)
	}
}
