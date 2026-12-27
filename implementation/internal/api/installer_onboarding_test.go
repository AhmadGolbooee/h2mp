package api_test

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/ops"
)

type apiTaskDriver struct {
	t        *testing.T
	e        *apiEnv
	owner    *http.Client
	scope    domain.TenantScope
	identity domain.LocalAgent
}

func newAPITaskDriver(t *testing.T, e *apiEnv, owner *http.Client) *apiTaskDriver {
	t.Helper()
	ctx := context.Background()
	identity, err := e.svc.Ops().EnsureLocalAgent(ctx, "default", "local", agentproto.ProtocolVersion, "api-test", "linux", "amd64", ops.Capabilities())
	if err != nil {
		t.Fatalf("ensure local agent: %v", err)
	}
	scope, err := domain.NewTenantScope(e.boot.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	return &apiTaskDriver{t: t, e: e, owner: owner, scope: scope, identity: identity}
}

func (d *apiTaskDriver) planForServer(serverID string) app.FirewallPlanView {
	d.t.Helper()
	path := "/api/v1/firewall"
	if serverID != "" {
		path += "?server_id=" + serverID
	}
	resp, body := d.e.request(d.owner, http.MethodGet, path, nil)
	if resp.StatusCode != http.StatusOK {
		d.t.Fatalf("firewall plan: %d %s", resp.StatusCode, body)
	}
	var plan app.FirewallPlanView
	if err := json.Unmarshal(body, &plan); err != nil {
		d.t.Fatalf("decode plan: %v", err)
	}
	return plan
}

func (d *apiTaskDriver) verifiedRulesFor(serverID string) []domain.FirewallVerifiedRule {
	d.t.Helper()
	path := "/api/v1/firewall-rules"
	if serverID != "" {
		path += "?server_id=" + serverID
	}
	resp, body := d.e.request(d.owner, http.MethodGet, path, nil)
	if resp.StatusCode != http.StatusOK {
		d.t.Fatalf("list firewall rules: %d %s", resp.StatusCode, body)
	}
	var list struct {
		Items []domain.FirewallRule `json:"items"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		d.t.Fatalf("decode rules: %v", err)
	}
	out := []domain.FirewallVerifiedRule{}
	for _, r := range list.Items {
		if !r.Enabled {
			continue
		}
		vr := domain.FirewallVerifiedRule{Protocol: r.Protocol, PortStart: r.PortStart, PortEnd: r.PortEnd, Action: r.Action}
		if r.RedirectToPort != nil {
			vr.RedirectToPort = *r.RedirectToPort
		}
		out = append(out, vr)
	}
	return out
}

func (d *apiTaskDriver) completeAssignment(a agentproto.Assignment, result map[string]any) {
	d.t.Helper()
	ctx := context.Background()
	if _, err := d.e.svc.Ops().Ack(ctx, d.scope, d.identity, domain.ID(a.TaskID), a.Attempt, a.LeaseID); err != nil {
		d.t.Fatalf("ack %s: %v", a.Type, err)
	}
	raw, _ := json.Marshal(result)
	if _, err := d.e.svc.Ops().ReportResult(ctx, d.scope, d.identity, ops.ResultInput{
		TaskID: domain.ID(a.TaskID), Attempt: a.Attempt, LeaseID: a.LeaseID, Success: true, Result: raw,
	}); err != nil {
		d.t.Fatalf("report %s: %v", a.Type, err)
	}
}

func (d *apiTaskDriver) processTask(taskType string, serverID string, resultBuilder func(a agentproto.Assignment) map[string]any) domain.OperationTask {
	d.t.Helper()
	ctx := context.Background()
	deadline := time.Now().Add(5 * time.Second)
	for {
		assignments, err := d.e.svc.Ops().Poll(ctx, d.scope, d.identity, 0, 20)
		if err != nil {
			d.t.Fatalf("poll: %v", err)
		}
		for _, a := range assignments {
			if a.Type != taskType {
				continue
			}
			if serverID != "" && a.ServerID != "" && a.ServerID != serverID {
				continue
			}
			d.completeAssignment(a, resultBuilder(a))
			task, err := d.e.st.Tasks().Get(ctx, d.scope, domain.ID(a.TaskID))
			if err != nil {
				d.t.Fatalf("get completed task: %v", err)
			}
			if task.Status != domain.TaskSucceeded {
				d.t.Fatalf("task %s status=%s", a.Type, task.Status)
			}
			return task
		}
		if time.Now().After(deadline) {
			d.t.Fatalf("timed out waiting for task %s", taskType)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (d *apiTaskDriver) completeCoreConfigApply(serverID string, result map[string]any) domain.OperationTask {
	return d.processTask(ops.TaskCoreConfigApply, serverID, func(agentproto.Assignment) map[string]any { return result })
}

func (d *apiTaskDriver) failTask(taskType, serverID, errorCode string) domain.OperationTask {
	d.t.Helper()
	ctx := context.Background()
	deadline := time.Now().Add(5 * time.Second)
	for {
		assignments, err := d.e.svc.Ops().Poll(ctx, d.scope, d.identity, 0, 20)
		if err != nil {
			d.t.Fatalf("poll: %v", err)
		}
		for _, a := range assignments {
			if a.Type != taskType {
				continue
			}
			if serverID != "" && a.ServerID != "" && a.ServerID != serverID {
				continue
			}
			if _, err := d.e.svc.Ops().Ack(ctx, d.scope, d.identity, domain.ID(a.TaskID), a.Attempt, a.LeaseID); err != nil {
				d.t.Fatalf("ack %s: %v", a.Type, err)
			}
			raw, _ := json.Marshal(map[string]any{"applied": false})
			if _, err := d.e.svc.Ops().ReportResult(ctx, d.scope, d.identity, ops.ResultInput{
				TaskID: domain.ID(a.TaskID), Attempt: a.Attempt, LeaseID: a.LeaseID, Success: false,
				Result: raw, ErrorClass: string(agentproto.ErrorClassPermanent), ErrorCode: errorCode,
				ErrorMessage: "simulated " + taskType + " failure",
			}); err != nil {
				d.t.Fatalf("report failure %s: %v", a.Type, err)
			}
			task, err := d.e.st.Tasks().Get(ctx, d.scope, domain.ID(a.TaskID))
			if err != nil {
				d.t.Fatalf("get failed task: %v", err)
			}
			if task.Status != domain.TaskFailed {
				d.t.Fatalf("task %s status=%s want failed", a.Type, task.Status)
			}
			return task
		}
		if time.Now().After(deadline) {
			d.t.Fatalf("timed out waiting for task %s", taskType)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (d *apiTaskDriver) completeFirewallApply(serverID string) domain.OperationTask {
	plan := d.planForServer(serverID)
	rules := d.verifiedRulesFor(serverID)
	return d.processTask(ops.TaskFirewallApply, serverID, func(agentproto.Assignment) map[string]any {
		return map[string]any{
			"table": "inet h2mp", "plan_sha256": plan.DesiredSHA256, "chains": plan.DesiredChains,
			"applied": true, "snapshot_id": strings.Repeat("a", 32), "present": true,
			"after_sha256": plan.DesiredSHA256, "verified_rules": rules,
		}
	})
}

func freeTCPListener(t *testing.T) (int, net.Listener) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	return ln.Addr().(*net.TCPAddr).Port, ln
}

func freeUDPPort(t *testing.T) int {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := pc.LocalAddr().(*net.UDPAddr).Port
	_ = pc.Close()
	return port
}

// boundUDPPort keeps a wildcard UDP listener open for the test lifetime so the
// per-port local listener probe observes a real bound socket.
func boundUDPPort(t *testing.T) int {
	t.Helper()
	pc, err := net.ListenPacket("udp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	return pc.LocalAddr().(*net.UDPAddr).Port
}

func TestFirewallReconcileReportsEveryPortAndHonorsResponsibleNode(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	driver := newAPITaskDriver(t, e, owner)
	ctx := context.Background()

	// Keep real local listeners bound so listener verification can pass.
	httpPort, _ := freeTCPListener(t)
	httpsPort, _ := freeTCPListener(t)
	agentPort, _ := freeTCPListener(t)
	udpPort := freeUDPPort(t)

	// Preserve an unrelated administrator rule across reconciliation.
	resp, body := e.request(owner, http.MethodPost, "/api/v1/firewall-rules", map[string]any{
		"rule_group": "custom-admin", "description": "unrelated admin rule", "priority": 500,
		"family": "ipv4", "protocol": "tcp", "port_start": 9999, "port_end": 9999, "action": "accept",
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create unrelated rule: %d %s", resp.StatusCode, body)
	}

	// Installer-style reconcile with actual panel ports.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/firewall/reconcile", map[string]any{
		"include_panel": true, "panel_http_port": httpPort, "panel_https_port": httpsPort,
		"agent_gateway_port": agentPort, "confirm": true,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("reconcile panel: %d %s", resp.StatusCode, body)
	}
	driver.completeFirewallApply("")
	// Unrelated rule preserved.
	resp, body = e.request(owner, http.MethodGet, "/api/v1/firewall-rules", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "unrelated admin rule") {
		t.Fatalf("unrelated rule not preserved: %d %s", resp.StatusCode, body)
	}

	// Create an Interface on the local server and apply its config.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/instances", map[string]any{
		"name": "edge-fw",
		"config": map[string]any{
			"listen": ":" + itoaTest(udpPort), "tls": map[string]any{"sni_guard": "strict", "sans": []string{"fw.example.com"}},
			"auth": map[string]any{"type": "http"}, "traffic_stats_port": 29111,
		},
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create instance: %d %s", resp.StatusCode, body)
	}
	var inst struct {
		Instance struct {
			ID       string `json:"id"`
			ServerID string `json:"server_id"`
		} `json:"instance"`
	}
	if err := json.Unmarshal(body, &inst); err != nil || inst.Instance.ID == "" {
		t.Fatalf("decode instance: %s", body)
	}
	var cfgResp struct {
		Config struct {
			ID           string `json:"id"`
			Generation   int64  `json:"generation"`
			ConfigSHA256 string `json:"config_sha256"`
			Certificate  struct {
				FingerprintSHA256 string `json:"fingerprint_sha256"`
			} `json:"certificate"`
		} `json:"config"`
	}
	// create response includes config metadata
	if err := json.Unmarshal(body, &cfgResp); err != nil || cfgResp.Config.Generation != 1 {
		t.Fatalf("decode created config: %s", body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/instances/"+inst.Instance.ID+"/config/apply", map[string]any{"generation": 1}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("apply config: %d %s", resp.StatusCode, body)
	}
	driver.completeCoreConfigApply(inst.Instance.ServerID, map[string]any{
		"instance_id": inst.Instance.ID, "generation": 1, "config_sha256": cfgResp.Config.ConfigSHA256,
		"certificate_fingerprint": cfgResp.Config.Certificate.FingerprintSHA256, "applied": true,
		"unit_state": "active", "main_pid": 1234, "stats_ok": true, "healthy": true,
	})
	// Config apply automatically synced the interface rule and queued firewall apply.
	driver.completeFirewallApply(inst.Instance.ServerID)

	// Create and apply a hopping profile including the base port plus a range.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/hopping-profiles", map[string]any{
		"name": "edge-fw-hop", "instance_id": inst.Instance.ID,
		"port_set": itoaTest(udpPort) + ",20000-20002", "interval_mode": "fixed", "interval_seconds": 30, "enabled": true,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create hopping: %d %s", resp.StatusCode, body)
	}
	var hop struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &hop); err != nil || hop.ID == "" {
		t.Fatalf("decode hopping: %s", body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/hopping-profiles/"+hop.ID+"/apply", map[string]any{"confirm": true}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("apply hopping: %d %s", resp.StatusCode, body)
	}
	driver.completeFirewallApply(inst.Instance.ServerID)

	// Per-port report: every required port individually, local rule verified,
	// provider firewall honestly BLOCKED and never marked PASS from local rule.
	resp, body = e.request(owner, http.MethodGet, "/api/v1/firewall/reconciliation", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reconciliation report: %d %s", resp.StatusCode, body)
	}
	var report app.FirewallPortReport
	if err := json.Unmarshal(body, &report); err != nil {
		t.Fatalf("decode report: %v body=%s", err, body)
	}
	if report.ProviderFirewallSupported || !strings.Contains(report.ProviderFirewallDetail, "provider") {
		t.Fatalf("provider firewall limitation not reported: %+v", report)
	}
	required := map[string]app.FirewallRequiredPort{}
	for _, p := range report.Ports {
		required[p.Protocol+":"+itoaTest(p.Port)+":"+p.Role] = p
		if p.ProviderFirewallStatus != "blocked" {
			t.Fatalf("provider status must be blocked: %+v", p)
		}
		if p.LocalRuleStatus != "pass" {
			t.Fatalf("local rule not verified for %s/%d: %+v", p.Protocol, p.Port, p)
		}
		if p.OverallStatus == "pass" {
			t.Fatalf("overall port status must not claim external reachability: %+v", p)
		}
	}
	for _, key := range []string{
		"tcp:" + itoaTest(httpPort) + ":panel-http",
		"tcp:" + itoaTest(httpsPort) + ":panel-https",
		"tcp:" + itoaTest(agentPort) + ":agent-gateway",
		"udp:" + itoaTest(udpPort) + ":interface-udp",
		"udp:20000:hopping", "udp:20001:hopping", "udp:20002:hopping",
	} {
		if _, ok := required[key]; !ok {
			t.Fatalf("required port %s missing from report: %+v", key, report.Ports)
		}
	}
	// All required ports are present; non-hopping local listeners should be PASS
	// and provider layer remains blocked.
	if p := required["tcp:"+itoaTest(httpPort)+":panel-http"]; p.LocalListenerStatus != "pass" || p.OverallStatus != "blocked" {
		t.Fatalf("panel port listener/overall mismatch: %+v", p)
	}

	// Conflict detection: an overlapping redirect on a hopping port must fail
	// closed without mutating the existing rules.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/firewall-rules", map[string]any{
		"rule_group": "custom-conflict", "description": "conflicting redirect", "priority": 10,
		"family": "ipv4", "protocol": "udp", "port_start": 20000, "port_end": 20000,
		"action": "redirect", "redirect_to_port": 9999,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create conflicting rule: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/firewall/reconcile", map[string]any{"confirm": true}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("conflict reconcile status=%d body=%s", resp.StatusCode, body)
	}
	var conflictResult app.FirewallReconcileResult
	if err := json.Unmarshal(body, &conflictResult); err != nil || len(conflictResult.Conflicts) == 0 || conflictResult.Task != nil {
		t.Fatalf("expected conflict without task: %v %s", err, body)
	}

	// Remote node ownership: Interface/hopping rules are created for the
	// remote server, panel ports are not copied there, and no task is assigned
	// to the local Agent.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/servers", map[string]any{"name": "remote-edge-1"}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create remote server: %d %s", resp.StatusCode, body)
	}
	var remote struct {
		ServerID string `json:"server_id"`
	}
	if err := json.Unmarshal(body, &remote); err != nil || remote.ServerID == "" {
		t.Fatalf("decode remote server: %s", body)
	}
	remoteUDP := freeUDPPort(t)
	resp, body = e.request(owner, http.MethodPost, "/api/v1/instances", map[string]any{
		"name": "remote-if", "server_id": remote.ServerID,
		"config": map[string]any{
			"listen": ":" + itoaTest(remoteUDP), "tls": map[string]any{"sni_guard": "strict", "sans": []string{"remote.example.com"}},
			"auth": map[string]any{"type": "http"}, "traffic_stats_port": 29112,
		},
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create remote instance: %d %s", resp.StatusCode, body)
	}
	remoteInstanceID := decodeID(t, body, "instance")
	// Remote reconciliation creates desired Interface rules for the responsible
	// server but cannot claim local verification without an enrolled Agent.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/firewall/reconcile", map[string]any{
		"server_id": remote.ServerID, "confirm": true,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reconcile remote without agent: %d %s", resp.StatusCode, body)
	}
	var remoteReconcile app.FirewallReconcileResult
	if err := json.Unmarshal(body, &remoteReconcile); err != nil || remoteReconcile.Task != nil || len(remoteReconcile.Conflicts) != 0 {
		t.Fatalf("remote reconcile without agent must not queue local task: %v %s", err, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/hopping-profiles", map[string]any{
		"name": "remote-hop", "instance_id": remoteInstanceID, "port_set": itoaTest(remoteUDP) + ",20010-20011",
		"interval_mode": "fixed", "interval_seconds": 30, "enabled": true,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create remote hopping: %d %s", resp.StatusCode, body)
	}
	var remoteHop struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &remoteHop); err != nil || remoteHop.ID == "" {
		t.Fatalf("decode remote hopping: %s", body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/hopping-profiles/"+remoteHop.ID+"/apply", map[string]any{"confirm": true}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("apply remote hopping: %d %s", resp.StatusCode, body)
	}
	var remoteTask struct {
		OperationID string `json:"operation_id"`
	}
	if err := json.Unmarshal(body, &remoteTask); err != nil || remoteTask.OperationID == "" {
		t.Fatalf("decode remote task: %s", body)
	}
	taskRow, err := e.st.Tasks().Get(ctx, driver.scope, domain.ID(remoteTask.OperationID))
	if err != nil {
		t.Fatalf("get remote task: %v", err)
	}
	if taskRow.ServerID == nil || string(*taskRow.ServerID) != remote.ServerID {
		t.Fatalf("remote firewall task assigned to wrong server: %+v", taskRow)
	}
	// Remote desired rules contain Interface/hopping ports and never panel ports.
	resp, body = e.request(owner, http.MethodGet, "/api/v1/firewall-rules?server_id="+remote.ServerID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("remote rules: %d %s", resp.StatusCode, body)
	}
	var remoteRules struct {
		Items []domain.FirewallRule `json:"items"`
	}
	if err := json.Unmarshal(body, &remoteRules); err != nil {
		t.Fatalf("decode remote rules: %v", err)
	}
	sawInterface, sawHopping, sawPanel := false, false, false
	for _, r := range remoteRules.Items {
		switch r.RuleGroup {
		case "interface":
			sawInterface = true
		case "hopping":
			sawHopping = true
		case "wizard-web":
			sawPanel = true
		}
	}
	if !sawInterface || !sawHopping || sawPanel {
		t.Fatalf("remote rules mismatch interface=%v hopping=%v panel=%v: %+v", sawInterface, sawHopping, sawPanel, remoteRules.Items)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/firewall/reconciliation?server_id="+remote.ServerID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("remote report: %d %s", resp.StatusCode, body)
	}
	var remoteReport app.FirewallPortReport
	if err := json.Unmarshal(body, &remoteReport); err != nil {
		t.Fatalf("decode remote report: %v", err)
	}
	if remoteReport.ServerID != remote.ServerID || len(remoteReport.Ports) < 3 {
		t.Fatalf("remote report missing ports: %+v", remoteReport)
	}
	joinedWarnings := strings.Join(remoteReport.Warnings, " ")
	if !strings.Contains(joinedWarnings, "No Agent") {
		t.Fatalf("remote report must state no agent blocks local verification: %+v", remoteReport.Warnings)
	}
	for _, p := range remoteReport.Ports {
		if p.Role == "panel-http" || p.Role == "panel-https" || p.Role == "agent-gateway" {
			t.Fatalf("remote node must not inherit panel/agent ports: %+v", p)
		}
		if p.LocalRuleStatus == "pass" || p.OverallStatus == "pass" {
			t.Fatalf("remote port must not be claimed verified from CP desired rows: %+v", p)
		}
	}
}

type apiConfigMeta struct {
	ID           string `json:"id"`
	Generation   int64  `json:"generation"`
	ConfigSHA256 string `json:"config_sha256"`
	Certificate  struct {
		FingerprintSHA256 string   `json:"fingerprint_sha256"`
		SANs              []string `json:"sans"`
	} `json:"certificate"`
	Input map[string]any `json:"input"`
}

func latestConfigMeta(t *testing.T, e *apiEnv, owner *http.Client, instanceID string) apiConfigMeta {
	t.Helper()
	resp, body := e.request(owner, http.MethodGet, "/api/v1/instances/"+instanceID+"/config/revisions", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("config revisions: %d %s", resp.StatusCode, body)
	}
	var out struct {
		Revisions []apiConfigMeta `json:"revisions"`
	}
	if err := json.Unmarshal(body, &out); err != nil || len(out.Revisions) == 0 {
		t.Fatalf("decode revisions: %v %s", err, body)
	}
	return out.Revisions[0]
}

func applyInstanceGeneration(t *testing.T, e *apiEnv, owner *http.Client, driver *apiTaskDriver, instanceID, serverID string, generation int64) {
	t.Helper()
	resp, body := e.request(owner, http.MethodPost, "/api/v1/instances/"+instanceID+"/config/apply", map[string]any{"generation": generation}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("apply generation %d: %d %s", generation, resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/instances/"+instanceID+"/config/revisions", nil)
	var list struct {
		Revisions []apiConfigMeta `json:"revisions"`
	}
	_ = json.Unmarshal(body, &list)
	var target apiConfigMeta
	for _, rev := range list.Revisions {
		if rev.Generation == generation {
			target = rev
			break
		}
	}
	if target.ID == "" {
		t.Fatalf("generation %d not found in revisions", generation)
	}
	driver.completeCoreConfigApply(serverID, map[string]any{
		"instance_id": instanceID, "generation": generation, "config_sha256": target.ConfigSHA256,
		"certificate_fingerprint": target.Certificate.FingerprintSHA256, "applied": true,
		"unit_state": "active", "main_pid": 4321, "stats_ok": true, "healthy": true,
	})
}

func TestOnboardingFullInterfaceDependenciesSubscriptionsAndFirewall(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	driver := newAPITaskDriver(t, e, owner)
	udpPort := freeUDPPort(t)

	// Installer created panel rules first (real fresh-install order).
	httpPort, _ := freeTCPListener(t)
	httpsPort, _ := freeTCPListener(t)
	agentPort, _ := freeTCPListener(t)
	resp, body := e.request(owner, http.MethodPost, "/api/v1/firewall/reconcile", map[string]any{
		"include_panel": true, "panel_http_port": httpPort, "panel_https_port": httpsPort,
		"agent_gateway_port": agentPort, "confirm": true,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("installer reconcile: %d %s", resp.StatusCode, body)
	}
	driver.completeFirewallApply("")

	// Full first-run Interface config: SNI guard disable, ECH auto key, Gecko,
	// BBR aggressive, directional Brutal limits, ignore=false, HTTP auth.
	baseConfig := map[string]any{
		"listen": ":" + itoaTest(udpPort),
		"tls": map[string]any{
			"sni_guard": "disable", "sans": []string{"vpn.example.com"},
			"ech": map[string]any{
				"enabled": true, "public_name": "vpn.example.com", "max_name_length": 16,
				"aeads": []string{"aes-128-gcm", "chacha20-poly1305"},
			},
		},
		"auth":                    map[string]any{"type": "http"},
		"obfs":                    map[string]any{"type": "gecko", "password": "gecko-secret-2026", "min_packet_size": 600, "max_packet_size": 900},
		"congestion":              map[string]any{"type": "bbr", "bbr_profile": "aggressive"},
		"bandwidth":               map[string]any{"up_mbps": 30, "down_mbps": 20, "disable_loss_compensation": false},
		"ignore_client_bandwidth": false,
		"traffic_stats_port":      29120,
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/instances", map[string]any{
		"name": "edge-full", "config": baseConfig,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create full instance: %d %s", resp.StatusCode, body)
	}
	instanceID := decodeID(t, body, "instance")
	var created struct {
		Instance struct {
			ServerID string `json:"server_id"`
		} `json:"instance"`
	}
	_ = json.Unmarshal(body, &created)
	serverID := created.Instance.ServerID
	applyInstanceGeneration(t, e, owner, driver, instanceID, serverID, 1)
	// Auto firewall apply queued after config apply because panel rules exist.
	driver.completeFirewallApply(serverID)

	// Create/apply Port Hopping profile including base port + range.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/hopping-profiles", map[string]any{
		"name": "edge-full-hop", "instance_id": instanceID,
		"port_set": itoaTest(udpPort) + ",20000-20002", "interval_mode": "fixed", "interval_seconds": 30, "enabled": true,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create hopping: %d %s", resp.StatusCode, body)
	}
	var hop struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(body, &hop)
	resp, body = e.request(owner, http.MethodPost, "/api/v1/hopping-profiles/"+hop.ID+"/apply", map[string]any{"confirm": true}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("apply hopping: %d %s", resp.StatusCode, body)
	}
	driver.completeFirewallApply(serverID)

	// Config revision is authoritative and exposes public ECH config list only.
	meta := latestConfigMeta(t, e, owner, instanceID)
	tls, _ := meta.Input["tls"].(map[string]any)
	ech, _ := tls["ech"].(map[string]any)
	oldECHList, _ := ech["ech_config_list"].(string)
	if oldECHList == "" {
		t.Fatalf("ECHConfigList not exposed in config metadata: %+v", meta.Input)
	}
	if ech["key_pem"] != "[REDACTED]" || ech["key_configured"] != true {
		t.Fatalf("ECH key redaction mismatch: %+v", ech)
	}
	if tls["sni_guard"] != "disable" {
		t.Fatalf("sni_guard=%v want disable", tls["sni_guard"])
	}
	obfs, _ := meta.Input["obfs"].(map[string]any)
	if obfs["type"] != "gecko" || obfs["password"] != "[REDACTED]" || obfs["min_packet_size"] != float64(600) || obfs["max_packet_size"] != float64(900) {
		t.Fatalf("gecko redaction mismatch: %+v", obfs)
	}
	if meta.Certificate.FingerprintSHA256 == "" || !containsString(meta.Certificate.SANs, "vpn.example.com") {
		t.Fatalf("certificate does not cover SAN/ECH public name: %+v", meta.Certificate)
	}

	// Profile with explicit client bandwidth hints, user and subscription.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/access-profiles", map[string]any{
		"name": "Full Profile", "description": "full", "is_default": true,
		"client_template": map[string]any{
			"name": "edge-full", "server": "vpn.example.com", "sni": "vpn.example.com",
			"alpn": []string{"h3"}, "bandwidth_up_mbps": 50, "bandwidth_down_mbps": 200,
		},
		"subscription_formats": []string{"uri", "clash", "singbox", "json", "xray", "singbox-full", "mihomo"},
		"instance_ids":         []string{instanceID},
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create profile: %d %s", resp.StatusCode, body)
	}
	var profile struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(body, &profile)
	resp, body = e.request(owner, http.MethodPost, "/api/v1/users", map[string]any{
		"username": "fulluser", "display_name": "Full User", "access_profile_id": profile.ID,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create user: %d %s", resp.StatusCode, body)
	}
	var user struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	_ = json.Unmarshal(body, &user)
	resp, body = e.request(owner, http.MethodPost, "/api/v1/subscriptions", map[string]any{
		"user_id": user.User.ID,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create subscription: %d %s", resp.StatusCode, body)
	}
	var sub struct {
		Subscription struct {
			ID string `json:"id"`
		} `json:"subscription"`
		Token string `json:"token"`
	}
	if err := json.Unmarshal(body, &sub); err != nil || sub.Token == "" || sub.Subscription.ID == "" {
		t.Fatalf("decode subscription: %s", body)
	}

	anon := e.newClient()
	fetch := func(format string) string {
		t.Helper()
		resp, body := e.request(anon, http.MethodGet, "/sub/v1/"+sub.Token+"/"+format, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("fetch %s: %d %s", format, resp.StatusCode, body)
		}
		return string(body)
	}
	formats := map[string]string{}
	for _, f := range []string{"uri", "clash", "singbox", "json", "xray", "singbox-full", "mihomo"} {
		formats[f] = fetch(f)
	}
	// ECHConfigList distributed to every compatible format; URI cannot encode
	// ECH and says so in diagnostics. sing-box formats encode the public
	// ECHConfigList as an ECH CONFIGS PEM block; other compatible formats use
	// the base64 ECHConfigList directly.
	for _, f := range []string{"clash", "singbox", "json", "xray", "singbox-full", "mihomo"} {
		if f == "singbox" || f == "singbox-full" {
			if !strings.Contains(formats[f], "BEGIN ECH CONFIGS") || !strings.Contains(formats[f], `"enabled": true`) {
				t.Fatalf("%s subscription missing ECH config:\n%s", f, formats[f])
			}
		} else if !strings.Contains(formats[f], oldECHList) {
			t.Fatalf("%s subscription missing ECHConfigList:\n%s", f, formats[f])
		}
		if strings.Contains(formats[f], "BEGIN ECH KEYS") {
			t.Fatalf("%s leaked private ECH key", f)
		}
	}
	if strings.Contains(formats["uri"], oldECHList) {
		t.Fatal("URI unexpectedly encoded ECH")
	}
	// Gecko password/bounds and hopping port set present in compatible formats.
	for _, f := range []string{"clash", "singbox", "json", "xray", "singbox-full", "mihomo"} {
		if !strings.Contains(formats[f], "gecko-secret-2026") {
			t.Fatalf("%s missing obfs password", f)
		}
	}
	if !strings.Contains(formats["uri"], "obfs=gecko") || !strings.Contains(formats["uri"], "obfs-password=gecko-secret-2026") {
		t.Fatalf("URI missing gecko obfs: %s", formats["uri"])
	}
	for _, f := range []string{"xray", "singbox-full", "mihomo"} {
		if !strings.Contains(formats[f], "600") || !strings.Contains(formats[f], "900") {
			t.Fatalf("%s missing gecko bounds", f)
		}
		hopNeedle := "20000-20002"
		if f == "singbox-full" {
			hopNeedle = "20000:20002"
		}
		if !strings.Contains(formats[f], hopNeedle) {
			t.Fatalf("%s missing hopping port set %q", f, hopNeedle)
		}
	}
	// Brutal directional semantics: server upload=30 -> client download=30;
	// server download=20 -> client upload=20, derived from the Interface
	// config even though the profile template says 50/200. BBR profiles remain
	// preserved in native variants.
	for _, want := range []string{`"brutalUp": "20 mbps"`, `"brutalDown": "30 mbps"`, `"bbrProfile": "conservative"`, `"bbrProfile": "aggressive"`} {
		if !strings.Contains(formats["xray"], want) {
			t.Fatalf("xray missing %s", want)
		}
	}
	for _, want := range []string{`"up_mbps": 20`, `"down_mbps": 30`, `"bbr_profile": "aggressive"`} {
		if !strings.Contains(formats["singbox-full"], want) {
			t.Fatalf("singbox-full missing %s", want)
		}
	}

	// Diagnostics counts/exclusions and no secret leakage.
	resp, body = e.request(owner, http.MethodGet, "/api/v1/subscriptions/"+sub.Subscription.ID+"/diagnostics", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("subscription diagnostics: %d %s", resp.StatusCode, body)
	}
	var subDiag struct {
		Diagnostics struct {
			Cores []struct {
				Core   string `json:"core"`
				Counts struct {
					Variants int `json:"variants"`
					Excluded int `json:"excluded"`
				} `json:"counts"`
			} `json:"cores"`
			Formats []struct {
				Format   string `json:"format"`
				Warnings []struct {
					Code string `json:"code"`
				} `json:"warnings"`
			} `json:"formats"`
			Counts struct {
				Variants int `json:"variants"`
				Excluded int `json:"excluded"`
				Formats  int `json:"formats"`
			} `json:"counts"`
		} `json:"diagnostics"`
	}
	if err := json.Unmarshal(body, &subDiag); err != nil {
		t.Fatalf("decode sub diagnostics: %v", err)
	}
	if subDiag.Diagnostics.Counts.Variants == 0 || subDiag.Diagnostics.Counts.Excluded == 0 || subDiag.Diagnostics.Counts.Formats < 7 {
		t.Fatalf("diagnostics counts missing: %+v", subDiag.Diagnostics.Counts)
	}
	if strings.Contains(string(body), "gecko-secret-2026") || strings.Contains(string(body), oldECHList) || strings.Contains(string(body), "BEGIN ECH KEYS") {
		t.Fatalf("subscription diagnostics leaked secret/key material: %s", body)
	}

	// Instance diagnostics explain ECH cert coverage, hopping and dependencies.
	resp, body = e.request(owner, http.MethodGet, "/api/v1/instances/"+instanceID+"/diagnostics", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("instance diagnostics: %d %s", resp.StatusCode, body)
	}
	var instDiag app.InstanceDiagnosticsView
	if err := json.Unmarshal(body, &instDiag); err != nil {
		t.Fatalf("decode instance diagnostics: %v", err)
	}
	if instDiag.ECHConfigList != oldECHList || !instDiag.ECHCertificateCovered || instDiag.HoppingStatus != "active" || instDiag.HoppingPortSet == "" {
		t.Fatalf("instance dependency diagnostics mismatch: %+v", instDiag)
	}

	// Per-port firewall report includes every hopping port individually.
	resp, body = e.request(owner, http.MethodGet, "/api/v1/firewall/reconciliation", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("firewall report: %d %s", resp.StatusCode, body)
	}
	var fwReport app.FirewallPortReport
	if err := json.Unmarshal(body, &fwReport); err != nil {
		t.Fatalf("decode firewall report: %v", err)
	}
	hopPorts := map[int]bool{}
	for _, p := range fwReport.Ports {
		if p.Role == "hopping" && p.LocalRuleStatus == "pass" {
			hopPorts[p.Port] = true
		}
	}
	for _, port := range []int{20000, 20001, 20002} {
		if !hopPorts[port] {
			t.Fatalf("hopping port %d not individually verified in report: %+v", port, fwReport.Ports)
		}
	}

	// ECH key rotation creates a new public ECHConfigList and subscriptions
	// converge after apply. The PUT omits key_pem so the platform generates a
	// fresh ECH key while preserving the other Interface fields.
	resp, body = e.request(owner, http.MethodPut, "/api/v1/instances/"+instanceID+"/config", baseConfig, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("put rotated config: %d %s", resp.StatusCode, body)
	}
	gen2 := latestConfigMeta(t, e, owner, instanceID)
	ech2 := gen2.Input["tls"].(map[string]any)["ech"].(map[string]any)
	newECHList, _ := ech2["ech_config_list"].(string)
	if newECHList == "" || newECHList == oldECHList {
		t.Fatalf("ECH rotation did not produce a new ECHConfigList: old=%s new=%s", oldECHList, newECHList)
	}
	applyInstanceGeneration(t, e, owner, driver, instanceID, serverID, gen2.Generation)
	xray2 := fetch("xray")
	if !strings.Contains(xray2, newECHList) || strings.Contains(xray2, oldECHList) {
		t.Fatalf("xray did not converge to rotated ECHConfigList")
	}

	// ignoreClientBandwidth=true removes Brutal variants with explicit exclusion.
	ignoreConfig := cloneMap(baseConfig)
	ignoreConfig["ignore_client_bandwidth"] = true
	resp, body = e.request(owner, http.MethodPut, "/api/v1/instances/"+instanceID+"/config", ignoreConfig, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("put ignore-bandwidth config: %d %s", resp.StatusCode, body)
	}
	gen3 := latestConfigMeta(t, e, owner, instanceID)
	applyInstanceGeneration(t, e, owner, driver, instanceID, serverID, gen3.Generation)
	xray3 := fetch("xray")
	if strings.Contains(xray3, "Brutal explicit bandwidth") || strings.Contains(xray3, `"brutalUp"`) {
		t.Fatalf("ignoreClientBandwidth did not suppress Brutal variants:\n%s", xray3)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/subscriptions/"+sub.Subscription.ID+"/diagnostics", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "brutal_ignored_by_server") {
		t.Fatalf("missing brutal_ignored_by_server exclusion: %d %s", resp.StatusCode, body)
	}
}

func TestMultiInterfaceConfigChangeIdempotencyHoppingDisableAndFailureRecovery(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	driver := newAPITaskDriver(t, e, owner)

	httpPort, _ := freeTCPListener(t)
	httpsPort, _ := freeTCPListener(t)
	agentPort, _ := freeTCPListener(t)
	resp, body := e.request(owner, http.MethodPost, "/api/v1/firewall/reconcile", map[string]any{
		"include_panel": true, "panel_http_port": httpPort, "panel_https_port": httpsPort,
		"agent_gateway_port": agentPort, "confirm": true,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("installer reconcile: %d %s", resp.StatusCode, body)
	}
	driver.completeFirewallApply("")

	used := map[int]bool{}
	uniqueUDP := func() int {
		for {
			p := boundUDPPort(t)
			if !used[p] {
				used[p] = true
				return p
			}
		}
	}
	udpA, udpB, udpA2, udpA3 := uniqueUDP(), uniqueUDP(), uniqueUDP(), uniqueUDP()

	createInterface := func(name string, port int, statsPort int) (instanceID, serverID string, generation int64) {
		t.Helper()
		resp, body := e.request(owner, http.MethodPost, "/api/v1/instances", map[string]any{
			"name": name,
			"config": map[string]any{
				"listen": ":" + itoaTest(port), "tls": map[string]any{"sni_guard": "strict", "sans": []string{"multi.example.com"}},
				"auth": map[string]any{"type": "http"}, "traffic_stats_port": statsPort,
			},
		}, withCSRF(e, owner))
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("create %s: %d %s", name, resp.StatusCode, body)
		}
		var created struct {
			Instance struct {
				ID       string `json:"id"`
				ServerID string `json:"server_id"`
			} `json:"instance"`
			Config struct {
				Generation int64 `json:"generation"`
			} `json:"config"`
		}
		if err := json.Unmarshal(body, &created); err != nil || created.Instance.ID == "" || created.Config.Generation != 1 {
			t.Fatalf("decode created %s: %v %s", name, err, body)
		}
		applyInstanceGeneration(t, e, owner, driver, created.Instance.ID, created.Instance.ServerID, 1)
		driver.completeFirewallApply(created.Instance.ServerID)
		return created.Instance.ID, created.Instance.ServerID, 1
	}

	idA, serverID, _ := createInterface("multi-a", udpA, 29201)
	idB, _, _ := createInterface("multi-b", udpB, 29202)

	reportFor := func(server string) app.FirewallPortReport {
		t.Helper()
		path := "/api/v1/firewall/reconciliation"
		if server != "" {
			path += "?server_id=" + server
		}
		resp, body := e.request(owner, http.MethodGet, path, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("report: %d %s", resp.StatusCode, body)
		}
		var report app.FirewallPortReport
		if err := json.Unmarshal(body, &report); err != nil {
			t.Fatalf("decode report: %v", err)
		}
		return report
	}
	portByRole := func(report app.FirewallPortReport, protocol string, port int, role string) *app.FirewallRequiredPort {
		for i := range report.Ports {
			p := &report.Ports[i]
			if p.Protocol == protocol && p.Port == port && p.Role == role {
				return p
			}
		}
		return nil
	}

	report := reportFor(serverID)
	for _, port := range []int{udpA, udpB} {
		p := portByRole(report, "udp", port, "interface-udp")
		if p == nil || p.LocalRuleStatus != "pass" || p.OverallStatus != "blocked" {
			t.Fatalf("multi-interface port %d not verified individually: %+v all=%+v", port, p, report.Ports)
		}
	}

	// Config change: move Interface A to a new UDP port. Old desired/verified
	// rule must be reconciled away and the new port must be applied + reported.
	resp, body = e.request(owner, http.MethodPut, "/api/v1/instances/"+idA+"/config", map[string]any{
		"listen": ":" + itoaTest(udpA2), "tls": map[string]any{"sni_guard": "strict", "sans": []string{"multi.example.com"}},
		"auth": map[string]any{"type": "http"}, "traffic_stats_port": 29201,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("update multi-a config: %d %s", resp.StatusCode, body)
	}
	gen2 := latestConfigMeta(t, e, owner, idA)
	if gen2.Generation < 2 {
		t.Fatalf("config update generation=%d want >=2", gen2.Generation)
	}
	applyInstanceGeneration(t, e, owner, driver, idA, serverID, gen2.Generation)
	driver.completeFirewallApply(serverID)
	report = reportFor(serverID)
	if portByRole(report, "udp", udpA2, "interface-udp") == nil {
		t.Fatalf("new Interface port %d missing from report: %+v", udpA2, report.Ports)
	}
	if portByRole(report, "udp", udpA, "interface-udp") != nil {
		t.Fatalf("old Interface port %d still in report after config change: %+v", udpA, report.Ports)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/firewall-rules", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("rules: %d %s", resp.StatusCode, body)
	}
	var rules struct {
		Items []domain.FirewallRule `json:"items"`
	}
	if err := json.Unmarshal(body, &rules); err != nil {
		t.Fatal(err)
	}
	for _, r := range rules.Items {
		if r.RuleGroup == "interface" && r.PortStart == udpA {
			t.Fatalf("old managed Interface rule for port %d was not removed", udpA)
		}
	}

	// Idempotent reconcile: no state change, no new task, verification remains.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/firewall/reconcile", map[string]any{"confirm": true}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("idempotent reconcile status=%d body=%s", resp.StatusCode, body)
	}
	var noChange app.FirewallReconcileResult
	if err := json.Unmarshal(body, &noChange); err != nil || noChange.Task != nil || len(noChange.Conflicts) != 0 {
		t.Fatalf("idempotent reconcile queued task or conflict: %v %s", err, body)
	}

	// Hopping: every redirect port is individually reported; disable removes them.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/hopping-profiles", map[string]any{
		"name": "multi-b-hop", "instance_id": idB,
		"port_set": itoaTest(udpB) + ",20120-20121", "interval_mode": "random",
		"min_interval_seconds": 15, "max_interval_seconds": 45, "enabled": true,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create hopping: %d %s", resp.StatusCode, body)
	}
	var hop struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &hop); err != nil || hop.ID == "" {
		t.Fatalf("decode hopping: %s", body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/hopping-profiles/"+hop.ID+"/apply", map[string]any{"confirm": true}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("apply hopping: %d %s", resp.StatusCode, body)
	}
	driver.completeFirewallApply(serverID)
	report = reportFor(serverID)
	for _, port := range []int{20120, 20121} {
		p := portByRole(report, "udp", port, "hopping")
		if p == nil || p.LocalRuleStatus != "pass" || p.Action != "redirect" || p.RedirectToPort != udpB {
			t.Fatalf("hopping port %d not individually verified: %+v", port, p)
		}
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/hopping-profiles/"+hop.ID+"/disable", map[string]any{"confirm": true}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("disable hopping: %d %s", resp.StatusCode, body)
	}
	driver.completeFirewallApply(serverID)
	report = reportFor(serverID)
	for _, port := range []int{20120, 20121} {
		if p := portByRole(report, "udp", port, "hopping"); p != nil {
			t.Fatalf("disabled hopping port %d still reported: %+v", port, p)
		}
	}

	// Failure recovery: a failed firewall apply must surface FAIL per port and
	// reconcile must retry apply on the responsible node, then verify again.
	resp, body = e.request(owner, http.MethodPut, "/api/v1/instances/"+idA+"/config", map[string]any{
		"listen": ":" + itoaTest(udpA3), "tls": map[string]any{"sni_guard": "strict", "sans": []string{"multi.example.com"}},
		"auth": map[string]any{"type": "http"}, "traffic_stats_port": 29201,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("update multi-a config 2: %d %s", resp.StatusCode, body)
	}
	gen3 := latestConfigMeta(t, e, owner, idA)
	applyInstanceGeneration(t, e, owner, driver, idA, serverID, gen3.Generation)
	driver.failTask(ops.TaskFirewallApply, serverID, "nftables_apply_failed")
	report = reportFor(serverID)
	failed := portByRole(report, "udp", udpA3, "interface-udp")
	if failed == nil || failed.LocalRuleStatus != "fail" || failed.OverallStatus != "fail" || !strings.Contains(failed.Detail, "last firewall operation failed") {
		t.Fatalf("failed apply not reported honestly: %+v", failed)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/firewall/reconcile", map[string]any{"confirm": true}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("failure recovery reconcile status=%d body=%s", resp.StatusCode, body)
	}
	var retry app.FirewallReconcileResult
	if err := json.Unmarshal(body, &retry); err != nil || retry.Task == nil {
		t.Fatalf("failure recovery reconcile did not retry apply: %v %s", err, body)
	}
	driver.completeFirewallApply(serverID)
	report = reportFor(serverID)
	recovered := portByRole(report, "udp", udpA3, "interface-udp")
	if recovered == nil || recovered.LocalRuleStatus != "pass" {
		t.Fatalf("firewall apply failure did not recover after reconcile: %+v", recovered)
	}
}

func TestObfsPlaceholderWithoutPreviousPasswordAutoGenerates(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	resp, body := e.request(owner, http.MethodPost, "/api/v1/servers", map[string]any{"name": "obfs-remote"}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create remote server: %d %s", resp.StatusCode, body)
	}
	var remote struct {
		ServerID string `json:"server_id"`
	}
	if err := json.Unmarshal(body, &remote); err != nil || remote.ServerID == "" {
		t.Fatalf("decode remote: %s", body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/instances", map[string]any{
		"name": "obfs-auto", "server_id": remote.ServerID,
		"config": map[string]any{
			"listen": ":443", "tls": map[string]any{"sni_guard": "strict", "sans": []string{"obfs.example.com"}},
			"auth": map[string]any{"type": "http"}, "traffic_stats_port": 29211,
		},
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create instance: %d %s", resp.StatusCode, body)
	}
	instanceID := decodeID(t, body, "instance")
	// Simulate the detail editor enabling Gecko while leaving the password
	// field empty: the API receives the redacted placeholder and must generate
	// a real password automatically instead of failing.
	resp, body = e.request(owner, http.MethodPut, "/api/v1/instances/"+instanceID+"/config", map[string]any{
		"listen": ":443", "tls": map[string]any{"sni_guard": "strict", "sans": []string{"obfs.example.com"}},
		"auth":               map[string]any{"type": "http"},
		"obfs":               map[string]any{"type": "gecko", "password": "[REDACTED]", "min_packet_size": 512, "max_packet_size": 1200},
		"traffic_stats_port": 29211,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("auto-generate obfs password revision: %d %s", resp.StatusCode, body)
	}
	if !strings.Contains(string(body), `"password_configured":true`) {
		t.Fatalf("redacted revision missing password_configured=true: %s", body)
	}
	// Dry-run validation also succeeds with the generated password and reports
	// the configured flag without leaking the secret.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/instances/"+instanceID+"/config/validate?against=active", map[string]any{
		"listen": ":443", "tls": map[string]any{"sni_guard": "strict", "sans": []string{"obfs.example.com"}},
		"auth":               map[string]any{"type": "http"},
		"obfs":               map[string]any{"type": "salamander", "password": ""},
		"traffic_stats_port": 29211,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("empty explicit obfs password should still be rejected, got %d %s", resp.StatusCode, body)
	}
}

func cloneMap(in map[string]any) map[string]any {
	raw, _ := json.Marshal(in)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out
}

func containsString(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}

func itoaTest(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func decodeID(t *testing.T, body []byte, kind string) string {
	t.Helper()
	switch kind {
	case "instance":
		var out struct {
			Instance struct {
				ID string `json:"id"`
			} `json:"instance"`
		}
		if err := json.Unmarshal(body, &out); err != nil {
			t.Fatalf("decode instance id: %v", err)
		}
		return out.Instance.ID
	}
	t.Fatalf("unknown id kind %s", kind)
	return ""
}
