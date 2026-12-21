package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/ops"
)

func TestM9DashboardPreferencesSearchGroupsNotesBulkImportExport(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	fx := setupM8Fixture(t, e, owner, "alice", []string{"uri", "clash"})

	// Dashboard aggregate from real data.
	resp, body := e.request(owner, http.MethodGet, "/api/v1/dashboard?range=7d", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"total_users"`) || !strings.Contains(string(body), `"instance_health"`) {
		t.Fatalf("dashboard: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/dashboard?range=bogus", nil)
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")

	// Dashboard preference and saved views.
	resp, body = e.request(owner, http.MethodPut, "/api/v1/preferences/dashboard", map[string]any{
		"dashboard":       map[string]any{"widgets": []string{"kpi_users", "traffic_chart"}, "hidden": []string{}, "order": []string{"kpi_users", "traffic_chart"}},
		"refresh_seconds": 20,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"refresh_seconds":20`) {
		t.Fatalf("dashboard preference: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPut, "/api/v1/preferences/dashboard", map[string]any{"dashboard": map[string]any{"widgets": []string{}}, "refresh_seconds": 2}, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
	resp, body = e.request(owner, http.MethodPost, "/api/v1/saved-views", map[string]any{
		"resource": "users", "name": "Active users", "filters": map[string]any{"status": "active"}, "sort": "created_at_desc", "columns": []string{"username", "status"}, "page_size": 25, "is_default": true,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create saved view: %d %s", resp.StatusCode, body)
	}
	view := decodeBody[struct {
		ID string `json:"id"`
	}](t, body)
	resp, body = e.request(owner, http.MethodGet, "/api/v1/saved-views?resource=users", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), view.ID) {
		t.Fatalf("list saved views: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPatch, "/api/v1/saved-views/"+view.ID, map[string]any{"name": "Active users v2", "filters": map[string]any{"status": "active"}, "columns": []string{"username"}, "page_size": 50}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Active users v2") {
		t.Fatalf("update saved view: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodDelete, "/api/v1/saved-views/"+view.ID, nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete saved view: %d %s", resp.StatusCode, body)
	}

	// Search is permission-aware and tenant scoped.
	resp, body = e.request(owner, http.MethodGet, "/api/v1/search?q=alice", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"type":"user"`) {
		t.Fatalf("search: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/search?q=a", nil)
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")

	// Groups and membership.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/user-groups", map[string]any{"name": "VIP", "description": "organizational only"}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create group: %d %s", resp.StatusCode, body)
	}
	group := decodeBody[struct {
		ID string `json:"id"`
	}](t, body)
	resp, body = e.request(owner, http.MethodPut, "/api/v1/user-groups/"+group.ID+"/members", map[string]any{"user_ids": []string{fx.userID}}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), fx.userID) {
		t.Fatalf("group members: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/users?group_id="+group.ID, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"username":"alice"`) {
		t.Fatalf("group filter: %d %s", resp.StatusCode, body)
	}

	// Notes, detail and timeline.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/users/"+fx.userID+"/notes", map[string]any{"body": "VIP customer; contact via internal channel"}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create note: %d %s", resp.StatusCode, body)
	}
	note := decodeBody[struct {
		ID      string `json:"id"`
		Version int    `json:"version"`
	}](t, body)
	resp, body = e.request(owner, http.MethodPatch, "/api/v1/users/"+fx.userID+"/notes/"+note.ID, map[string]any{"body": "Updated internal note"}, withCSRF(e, owner), withHeader("If-Match", `"1"`))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Updated internal note") {
		t.Fatalf("update note: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/users/"+fx.userID+"/detail", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"groups"`) || !strings.Contains(string(body), "Updated internal note") {
		t.Fatalf("user detail: %d %s", resp.StatusCode, body)
	}
	var detailResp struct {
		User struct {
			ID              string `json:"id"`
			Username        string `json:"username"`
			AccessProfileID string `json:"access_profile_id"`
			Credential      *struct {
				Kind string `json:"kind"`
			} `json:"credential"`
		} `json:"user"`
		InstanceIDs []string `json:"instance_ids"`
	}
	if err := json.Unmarshal(body, &detailResp); err != nil {
		t.Fatalf("decode user detail: %v (%s)", err, body)
	}
	if detailResp.User.ID != fx.userID || detailResp.User.Username != "alice" || detailResp.User.AccessProfileID != fx.profileID || detailResp.User.Credential == nil {
		t.Fatalf("flattened user detail shape: %+v", detailResp.User)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/users/"+fx.userID+"/timeline", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"kind":"note"`) {
		t.Fatalf("timeline: %d %s", resp.StatusCode, body)
	}

	// Bulk preview/execute.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/users/bulk/preview", map[string]any{"action": "disable", "user_ids": []string{fx.userID}}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"allowed":true`) {
		t.Fatalf("bulk preview: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/users/bulk/execute", map[string]any{"action": "disable", "user_ids": []string{fx.userID}}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"ok":true`) {
		t.Fatalf("bulk execute: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/users/"+fx.userID, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"disabled"`) {
		t.Fatalf("disabled after bulk: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/users/bulk/execute", map[string]any{"action": "enable", "user_ids": []string{fx.userID}}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("bulk enable: %d %s", resp.StatusCode, body)
	}

	// Import dry-run then execute; export excludes secrets.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/users/import/preview", map[string]any{"rows": []map[string]any{{"username": "m9import", "access_profile_id": fx.profileID}}}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"dry_run":true`) || !strings.Contains(string(body), `"created":1`) {
		t.Fatalf("import preview: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/users/import/execute", map[string]any{"rows": []map[string]any{{"username": "m9import", "access_profile_id": fx.profileID}}}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"secret_shown":true`) || !strings.Contains(string(body), `"username":"m9import"`) {
		t.Fatalf("import execute: %d %s", resp.StatusCode, body)
	}
	var importResp struct {
		Results []struct {
			Secret string `json:"secret"`
		} `json:"results"`
	}
	_ = json.Unmarshal(body, &importResp)
	importedSecret := ""
	if len(importResp.Results) > 0 {
		importedSecret = importResp.Results[0].Secret
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/users/export?format=csv&fields=username,status,tags", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "username,status,tags") || (importedSecret != "" && strings.Contains(string(body), importedSecret)) {
		t.Fatalf("export users: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/users/export?format=csv&fields=secret", nil)
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
}

func TestM9SubscriptionPlansAnalyticsForecastAndTrafficAnalytics(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	fx := setupM8Fixture(t, e, owner, "planuser", []string{"uri", "clash"})
	ctx := context.Background()
	scope, err := domain.NewTenantScope(e.boot.TenantID)
	if err != nil {
		t.Fatal(err)
	}

	// Create/render subscription to generate real delivery stats.
	resp, body := e.request(owner, http.MethodPost, "/api/v1/subscriptions", map[string]any{"user_id": fx.userID}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create subscription: %d %s", resp.StatusCode, body)
	}
	created := decodeBody[subscriptionEnvelope](t, body)
	anon := e.newClient()
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+created.Token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("public delivery for stats: %d %s", resp.StatusCode, body)
	}

	// Plan create/validate/duplicate/apply.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/subscription-plans", map[string]any{
		"name": "M9 Plan", "description": "M9 template", "access_profile_id": fx.profileID, "formats": []string{"uri", "json"},
		"expires_in_days": 30, "quotas": []map[string]any{{"period": "monthly", "limit_bytes": 1048576, "reset_anchor": "2026-01-01T00:00:00Z", "action": "block_auth", "enabled": true}},
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create plan: %d %s", resp.StatusCode, body)
	}
	plan := decodeBody[struct {
		ID      string `json:"id"`
		Version int    `json:"version"`
	}](t, body)
	resp, body = e.request(owner, http.MethodPost, "/api/v1/subscription-plans/"+plan.ID+"/validate", nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"valid":true`) {
		t.Fatalf("validate plan: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/subscription-plans/"+plan.ID+"/duplicate", map[string]any{"name": "M9 Plan copy"}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), "M9 Plan copy") {
		t.Fatalf("duplicate plan: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/subscription-plans/"+plan.ID+"/apply", map[string]any{"user_id": fx.userID}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"quotas_replaced":true`) || !strings.Contains(string(body), `"subscription_updated":true`) {
		t.Fatalf("apply plan: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/users/"+fx.userID+"/quota", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"limit_bytes":1048576`) {
		t.Fatalf("plan quotas: %d %s", resp.StatusCode, body)
	}

	// Subscription analytics/forecast reflect real delivery and expiry.
	resp, body = e.request(owner, http.MethodGet, "/api/v1/subscriptions/analytics", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"total_deliveries"`) || !strings.Contains(string(body), `"active":1`) {
		t.Fatalf("subscription analytics: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/subscriptions/forecast?user_id="+fx.userID, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "planuser") && !strings.Contains(string(body), fx.userID) {
		t.Fatalf("subscription forecast: %d %s", resp.StatusCode, body)
	}

	// Ingest real usage so analytics/forecast are non-zero.
	agent, err := e.st.LocalAgents().GetLocalAgent(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	now := e.clock.Now().UTC()
	ev := agentproto.UsageEvent{EventID: "m9-evt-1", AgentSequence: 1, InstanceID: fx.instanceID, UserID: fx.userID,
		TxBytes: 100, RxBytes: 50, WindowStart: now, WindowEnd: now.Add(time.Second), Source: "core.traffic"}
	ev.PayloadHash = domain.UsagePayloadHash(domain.TrafficUsageEvent{
		EventID: ev.EventID, AgentSequence: ev.AgentSequence, InstanceID: domain.ID(ev.InstanceID), UserID: domain.ID(ev.UserID),
		TxBytes: ev.TxBytes, RxBytes: ev.RxBytes, Source: ev.Source, WindowStart: ev.WindowStart, WindowEnd: ev.WindowEnd,
	})
	upload, err := e.svc.IngestUsageBatch(ctx, scope, agent, agentproto.UsageUploadRequest{Events: []agentproto.UsageEvent{ev}})
	if err != nil {
		t.Fatalf("ingest usage: %v", err)
	}
	if len(upload.Results) != 1 || upload.Results[0].Outcome != "applied" {
		t.Fatalf("usage event not applied: %+v", upload)
	}
	toParam := e.clock.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	fromParam := e.clock.Now().UTC().Add(-7 * 24 * time.Hour).Format(time.RFC3339)
	resp, body = e.request(owner, http.MethodGet, "/api/v1/analytics/traffic?granularity=day&from="+fromParam+"&to="+toParam, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"total_bytes":150`) || !strings.Contains(string(body), `"forecast"`) || !strings.Contains(string(body), `"heatmap"`) {
		t.Fatalf("traffic analytics: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/analytics/quota-forecast?user_id="+fx.userID, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"limit_bytes":1048576`) || !strings.Contains(string(body), `"is_estimate":true`) {
		t.Fatalf("quota forecast: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/analytics/traffic?anomaly_ratio=1", nil)
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")

	// Reconciliation summary and gap resolution.
	gapID, _ := domain.NewID()
	instID := domain.ID(fx.instanceID)
	userID := domain.ID(fx.userID)
	if _, err := e.st.Accounting().RecordGap(ctx, scope, domain.AccountingGap{
		ID: gapID, TenantID: e.boot.TenantID, AgentID: agent.AgentID, InstanceID: &instID, UserID: &userID,
		Kind: "m9_test", Detail: "M9 gap", Status: domain.GapOpen, GapKey: "m9-gap", CreatedAt: e.clock.Now().UTC(),
	}); err != nil {
		t.Fatalf("record gap: %v", err)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/accounting/reconciliation", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"open_gaps":1`) {
		t.Fatalf("reconciliation: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/accounting/gaps/"+string(gapID)+"/resolve", map[string]any{"resolution": "M9 evidence", "evidence_sha256": strings.Repeat("cd", 32)}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("resolve gap: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/accounting/reconciliation", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"open_gaps":0`) {
		t.Fatalf("reconciliation after resolve: %d %s", resp.StatusCode, body)
	}
}

func TestM9MonitoringAlertsJobsBackupsSettingsTools(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	fx := setupM8Fixture(t, e, owner, "m9ops", []string{"uri"})

	// Monitoring collection/snapshot/query (host metrics may be unsupported on Windows).
	resp, body := e.request(owner, http.MethodPost, "/api/v1/monitoring/collect", nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"metrics"`) {
		t.Fatalf("monitoring collect: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/monitoring/snapshot", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"stale"`) {
		t.Fatalf("monitoring snapshot: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/metrics/names", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"items"`) {
		t.Fatalf("metric names: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/metrics/query", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"series"`) {
		t.Fatalf("metric query: %d %s", resp.StatusCode, body)
	}

	// Alert rule that evaluates true on zero open gaps (threshold -1, gt).
	resp, body = e.request(owner, http.MethodPost, "/api/v1/alert-rules", map[string]any{
		"name": "M9 gap rule", "category": "accounting", "metric": "open_gaps", "comparator": "gt", "threshold": -1,
		"window_seconds": 60, "evaluation_interval_seconds": 60, "cooldown_seconds": 0, "severity": "warning", "enabled": true, "params": map[string]any{},
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create alert rule: %d %s", resp.StatusCode, body)
	}
	rule := decodeBody[struct {
		ID string `json:"id"`
	}](t, body)
	resp, body = e.request(owner, http.MethodPost, "/api/v1/alerts/evaluate", nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"evaluated":true`) {
		t.Fatalf("evaluate alerts: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/alerts?limit=20", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "M9 gap rule") {
		t.Fatalf("list alerts: %d %s", resp.StatusCode, body)
	}
	var alertList struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	_ = json.Unmarshal(body, &alertList)
	if len(alertList.Items) == 0 {
		t.Fatalf("no alert generated: %s", body)
	}
	alertID := alertList.Items[0].ID
	resp, body = e.request(owner, http.MethodGet, "/api/v1/alerts/unread-count", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"unread":1`) {
		t.Fatalf("unread count: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/alerts/"+alertID+"/read", nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("mark read: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/alerts/"+alertID+"/ack", nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"acknowledged"`) {
		t.Fatalf("ack alert: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/alerts/"+alertID+"/silence", map[string]any{"until": e.clock.Now().UTC().Add(time.Hour).Format(time.RFC3339)}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"silenced"`) {
		t.Fatalf("silence alert: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/alerts/"+alertID+"/resolve", nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"resolved"`) {
		t.Fatalf("resolve alert: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodDelete, "/api/v1/alert-rules/"+rule.ID, nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete rule: %d %s", resp.StatusCode, body)
	}

	// Scheduled job dry-run and manual execution.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/scheduled-jobs", map[string]any{
		"name": "M9 alert eval", "kind": "alert_eval", "schedule_cron": "*/5 * * * *", "timezone": "UTC", "enabled": true, "payload": map[string]any{},
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create job: %d %s", resp.StatusCode, body)
	}
	job := decodeBody[struct {
		ID string `json:"id"`
	}](t, body)
	resp, body = e.request(owner, http.MethodPost, "/api/v1/scheduled-jobs/"+job.ID+"/run?dry_run=true", nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"next_run_at"`) {
		t.Fatalf("job dry-run: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/scheduled-jobs/"+job.ID+"/run", nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"last_status":"succeeded"`) {
		t.Fatalf("job run: %d %s", resp.StatusCode, body)
	}

	// Encrypted backup, verify, restore preview/execute in isolated workspace.
	recoveryKey := "m9-recovery-key-0123456789"
	resp, body = e.request(owner, http.MethodPost, "/api/v1/backups", map[string]any{"scope": "control_plane", "recovery_key": recoveryKey}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), `"status":"completed"`) || strings.Contains(string(body), recoveryKey) {
		t.Fatalf("create backup: %d %s", resp.StatusCode, body)
	}
	backupResp := decodeBody[struct {
		ID string `json:"id"`
	}](t, body)
	resp, body = e.request(owner, http.MethodPost, "/api/v1/backups/"+backupResp.ID+"/verify", map[string]any{"recovery_key": recoveryKey}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"verified":true`) || !strings.Contains(string(body), `"integrity_ok":true`) {
		t.Fatalf("verify backup: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/backups/"+backupResp.ID+"/verify", map[string]any{"recovery_key": "wrong-recovery-key-00"}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"verified":false`) {
		t.Fatalf("wrong key verify: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/backups/"+backupResp.ID+"/restore/preview", map[string]any{"recovery_key": recoveryKey}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"key_verified":true`) || !strings.Contains(string(body), `"compatible":true`) {
		t.Fatalf("restore preview: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/backups/"+backupResp.ID+"/restore", map[string]any{"recovery_key": recoveryKey, "confirmation": "RESTORE " + backupResp.ID}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"succeeded"`) || !strings.Contains(string(body), `"integrity_ok":true`) || !strings.Contains(string(body), `"live_cutover":false`) {
		t.Fatalf("restore: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/restore-operations", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"succeeded"`) {
		t.Fatalf("restore operations: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodDelete, "/api/v1/backups/"+backupResp.ID, nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete backup: %d %s", resp.StatusCode, body)
	}

	// Logs/settings/security/system info tools.
	resp, body = e.request(owner, http.MethodGet, "/api/v1/system/logs?limit=10", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"bounded_ring":true`) || !strings.Contains(string(body), "http_request") {
		t.Fatalf("system logs: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/system/settings", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"monitoring_enabled":true`) {
		t.Fatalf("settings: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPatch, "/api/v1/system/settings", map[string]any{"monitoring_enabled": true, "metrics_retention_days": 7, "alert_eval_interval_seconds": 60, "backup_retention_days": 30, "backup_schedule_cron": "0 2 * * *", "dashboard_refresh_seconds": 30}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"metrics_retention_days":7`) {
		t.Fatalf("update settings: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPatch, "/api/v1/system/settings", map[string]any{"backup_schedule_cron": "not cron"}, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
	resp, body = e.request(owner, http.MethodGet, "/api/v1/system/security", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"audit_chain_valid":true`) {
		t.Fatalf("security dashboard: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/system/info", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"deployment_mode":"standalone"`) || !strings.Contains(string(body), `"dependencies"`) {
		t.Fatalf("system info: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/config-templates", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "http-auth") {
		t.Fatalf("config templates: %d %s", resp.StatusCode, body)
	}
	_ = fx
}

func TestM9ScheduledBackupMasterKeyAndJobValidation(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	if _, err := e.svc.Ops().EnsureLocalAgent(context.Background(), "default", "local", agentproto.ProtocolVersion, "0.9.0-m9", "linux", "amd64", ops.Capabilities()); err != nil {
		t.Fatalf("ensure local agent: %v", err)
	}

	// Disallowed job kinds and invalid cron expressions are rejected.
	resp, body := e.request(owner, http.MethodPost, "/api/v1/scheduled-jobs", map[string]any{
		"name": "shell job", "kind": "shell", "schedule_cron": "*/5 * * * *", "timezone": "UTC", "enabled": true, "payload": map[string]any{"cmd": "whoami"},
	}, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
	resp, body = e.request(owner, http.MethodPost, "/api/v1/scheduled-jobs", map[string]any{
		"name": "bad cron", "kind": "backup", "schedule_cron": "99 * * * *", "timezone": "UTC", "enabled": true, "payload": map[string]any{},
	}, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
	resp, body = e.request(owner, http.MethodPost, "/api/v1/scheduled-jobs", map[string]any{
		"name": "bad tz", "kind": "backup", "schedule_cron": "0 2 * * *", "timezone": "Not/AZone", "enabled": true, "payload": map[string]any{},
	}, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")

	// A scheduled backup uses the master-derived archive key and needs no operator key.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/scheduled-jobs", map[string]any{
		"name": "nightly backup", "kind": "backup", "schedule_cron": "0 2 * * *", "timezone": "UTC", "enabled": true, "payload": map[string]any{},
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create backup job: %d %s", resp.StatusCode, body)
	}
	job := decodeBody[struct {
		ID string `json:"id"`
	}](t, body)
	resp, body = e.request(owner, http.MethodPost, "/api/v1/scheduled-jobs/"+job.ID+"/run?dry_run=true", nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"next_run_at"`) {
		t.Fatalf("backup job dry-run: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/backups", nil)
	if resp.StatusCode != http.StatusOK || strings.Contains(string(body), `"id"`) {
		t.Fatalf("dry-run unexpectedly created backup: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/scheduled-jobs/"+job.ID+"/run", nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"last_status":"succeeded"`) {
		t.Fatalf("run backup job: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/backups", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"key_fingerprint"`) {
		t.Fatalf("list automated backups: %d %s", resp.StatusCode, body)
	}
	var list struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &list); err != nil || len(list.Items) == 0 {
		t.Fatalf("decode automated backup list: %v %s", err, body)
	}
	backupID := list.Items[0].ID
	resp, body = e.request(owner, http.MethodPost, "/api/v1/backups/"+backupID+"/verify", map[string]any{}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"verified":true`) || !strings.Contains(string(body), `"decrypted":true`) || !strings.Contains(string(body), `"key_mode":"automated_master_key"`) {
		t.Fatalf("verify automated backup without recovery key: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/backups/"+backupID+"/restore/preview", map[string]any{}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"requires_recovery_key":false`) || !strings.Contains(string(body), `"key_verified":true`) {
		t.Fatalf("preview automated restore without key: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/backups/"+backupID+"/restore", map[string]any{"confirmation": "RESTORE " + backupID}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"succeeded"`) || !strings.Contains(string(body), `"integrity_ok":true`) {
		t.Fatalf("restore automated backup: %d %s", resp.StatusCode, body)
	}
	// Manual backups still require a recovery key of sufficient length.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/backups", map[string]any{"scope": "control_plane", "recovery_key": "short"}, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
	// Unknown scheduled job kind/action rejects invalid payloads on operations templates too.
	resp, body = e.request(owner, http.MethodGet, "/api/v1/scheduled-jobs", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"kind":"backup"`) {
		t.Fatalf("list jobs: %d %s", resp.StatusCode, body)
	}
}
