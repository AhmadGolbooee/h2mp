package app_test

import (
	"bufio"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/ops"
)

// Dedicated E2E coverage for M8 (notifications) and M9 (scheduled jobs).
// These flows exercise the real service stack end to end: SQLite store,
// secret encryption, SSRF-guarded webhook delivery with HMAC, the alert to
// outbox pipeline, the job lease/execute/complete lifecycle and the due-job
// runner. They complement (not replace) the API-level suites.

const (
	e2eM8WebhookSecret  = "e2e-webhook-signing-secret"
	e2eM8WebhookSecret2 = "e2e-webhook-signing-secret-2"
)

type e2eWebhookCall struct {
	Timestamp string
	Signature string
	UserAgent string
	Body      []byte
}

// e2eWebhookSink is a real loopback HTTP webhook sink. It records every wire
// request so the test can verify the HMAC contract at the receiver. It is
// built directly on net.Listener + textproto because the app test layer is
// forbidden net/http by the M2 import boundary (repo_constraints_test.go);
// the wire behavior (request line, headers, Content-Length framing,
// status-line reply) is identical to what net/http serves, and the delivery
// side under test is the real production HTTP client in internal/notify.
type e2eWebhookSink struct {
	listener net.Listener
	mu       sync.Mutex
	calls    []e2eWebhookCall
}

func startE2EWebhookSink(t *testing.T, statusCode int) *e2eWebhookSink {
	t.Helper()
	sink := &e2eWebhookSink{}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	sink.listener = ln
	sinkURL := "http://" + ln.Addr().String()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				reader := bufio.NewReader(conn)
				tp := textproto.NewReader(reader)
				for {
					line, err := tp.ReadLine()
					if err != nil {
						return
					}
					if line == "" {
						continue
					}
					header, err := tp.ReadMIMEHeader()
					if err != nil {
						return
					}
					contentLength, _ := strconv.Atoi(header.Get("Content-Length"))
					if contentLength < 0 || contentLength > 1<<20 {
						return
					}
					var body []byte
					if contentLength > 0 {
						body = make([]byte, contentLength)
						if _, err := io.ReadFull(reader, body); err != nil {
							return
						}
					}
					sink.mu.Lock()
					sink.calls = append(sink.calls, e2eWebhookCall{
						Timestamp: header.Get("X-H2MP-Timestamp"),
						Signature: header.Get("X-H2MP-Signature"),
						UserAgent: header.Get("User-Agent"),
						Body:      append([]byte(nil), body...),
					})
					sink.mu.Unlock()
					// One request per connection: the explicit close header
					// makes the production client open a fresh connection
					// for each delivery, which keeps this loop race-free.
					fmt.Fprintf(conn, "HTTP/1.1 %d OK\r\nContent-Length: 0\r\nConnection: close\r\n\r\n", statusCode)
					return
				}
			}()
		}
	}()
	t.Cleanup(func() { _ = ln.Close() })
	// Wait until the sink is connectable so the first delivery cannot race
	// with listener setup.
	waitE2ESinkConnectable(t, sinkURL)
	return sink
}

// waitE2ESinkConnectable polls the sink URL until a TCP connection succeeds.
func waitE2ESinkConnectable(t *testing.T, sinkURL string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	addr := strings.TrimPrefix(sinkURL, "http://")
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", addr, 250*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("webhook sink %s never became connectable", sinkURL)
}

// url returns the loopback base URL of the sink for channel configuration.
func (s *e2eWebhookSink) url() string { return "http://" + s.listener.Addr().String() }

func (s *e2eWebhookSink) all() []e2eWebhookCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]e2eWebhookCall(nil), s.calls...)
}

// e2eVerifyWebhookHMAC validates the receiver-side contract of
// notify.DeliverWebhook: UA marker plus HMAC-SHA256 over "timestamp.body".
func e2eVerifyWebhookHMAC(t *testing.T, call e2eWebhookCall, secret string) {
	t.Helper()
	if call.UserAgent != "H2MP-Webhook/1" {
		t.Fatalf("unexpected webhook user agent %q", call.UserAgent)
	}
	if _, err := strconv.ParseInt(call.Timestamp, 10, 64); err != nil {
		t.Fatalf("webhook timestamp %q invalid: %v", call.Timestamp, err)
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(call.Timestamp))
	_, _ = mac.Write([]byte("."))
	_, _ = mac.Write(call.Body)
	want := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if call.Signature != want {
		t.Fatalf("webhook HMAC mismatch: got %q want %q", call.Signature, want)
	}
}

func e2eWaitAuditAction(t *testing.T, e *testEnv, principal *app.Principal, action, metadataFragment string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		page, err := e.svc.QueryAudit(e.ctx, principal, app.AuditQueryInput{Action: action, Limit: 100})
		if err == nil {
			for _, ev := range page.Events {
				if metadataFragment == "" || strings.Contains(ev.Metadata, metadataFragment) {
					return
				}
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("audit action %q (metadata contains %q) not observed", action, metadataFragment)
}

// e2eRecordUnknownUserGap drives the real agent usage-upload ingest path with
// an unknown core auth ID so the CP durably records an open accounting gap
// (unknown bytes are never invented or charged).
func e2eRecordUnknownUserGap(t *testing.T, e *testEnv, principal *app.Principal) domain.AccountingGap {
	t.Helper()
	ctx := e.ctx
	agent, err := e.svc.Ops().EnsureLocalAgent(ctx, "default", "local", agentproto.ProtocolVersion, "0.7.0-e2e", "linux", "amd64", ops.Capabilities())
	if err != nil {
		t.Fatalf("ensure local agent: %v", err)
	}
	instView, err := e.svc.CreateInstance(ctx, principal, app.CreateInstanceInput{
		Name: "e2e-m8-node",
		Config: core.ConfigInput{
			Listen: ":25443", TLS: core.TLSInput{SANs: []string{"localhost", "127.0.0.1"}},
			Auth: core.AuthInput{Type: "http"}, TrafficStatsPort: 29501,
		},
	})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	inst, err := e.st.Instances().Get(ctx, scope, instView.Instance.ID)
	if err != nil {
		t.Fatal(err)
	}
	inst.Status = domain.InstanceRunning
	if err := e.st.Instances().Update(ctx, scope, inst); err != nil {
		t.Fatal(err)
	}
	missingID, err := domain.NewID()
	if err != nil {
		t.Fatal(err)
	}
	now := e.clock.Now().UTC()
	ev := agentproto.UsageEvent{
		EventID: "e2e-unknown-user-1", AgentSequence: 1, InstanceID: string(inst.ID),
		UserID: string(missingID), TxBytes: 100, RxBytes: 50,
		WindowStart: now, WindowEnd: now.Add(time.Second), Source: "core.traffic",
	}
	ev.PayloadHash = domain.UsagePayloadHash(domain.TrafficUsageEvent{
		EventID: ev.EventID, AgentSequence: ev.AgentSequence, InstanceID: domain.ID(ev.InstanceID),
		UserID: domain.ID(ev.UserID), TxBytes: ev.TxBytes, RxBytes: ev.RxBytes,
		Source: ev.Source, WindowStart: ev.WindowStart, WindowEnd: ev.WindowEnd,
	})
	resp, err := e.svc.IngestUsageBatch(ctx, scope, agent, agentproto.UsageUploadRequest{Events: []agentproto.UsageEvent{ev}})
	if err != nil {
		t.Fatalf("ingest usage batch: %v", err)
	}
	if len(resp.Results) != 1 || resp.Results[0].Outcome != "rejected" {
		t.Fatalf("unknown-user event outcome=%+v", resp.Results)
	}
	gaps, err := e.svc.ListAccountingGaps(ctx, principal, string(domain.GapOpen), 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, gap := range gaps {
		if gap.Kind == "unknown_user" {
			return gap
		}
	}
	t.Fatalf("open unknown_user gap not recorded; open gaps=%+v", gaps)
	return domain.AccountingGap{}
}

// TestE2EM8NotificationWebhookDeliveryRetryDeadLetterAndAlertFlow verifies the
// full notification pipeline on real components: loopback HTTP sink with HMAC
// verification, alert evaluation to outbox delivery, and retry/backoff to
// dead_letter after notificationMaxAttempts.
func TestE2EM8NotificationWebhookDeliveryRetryDeadLetterAndAlertFlow(t *testing.T) {
	e := newTestEnvTuned(t, func(cfg *app.Config) {
		cfg.NotificationAllowLocal = true // loopback test sink only
	})
	boot := e.bootstrap()
	login := e.login(boot.AdminUsername, boot.OneTimePassword)
	changed := e.changeBootstrapPassword(login.SessionToken, boot.OneTimePassword, "E2E-M8-Strong-Pass-2026!")
	principal, err := e.svc.AuthenticateSession(e.ctx, changed.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	scope, err := domain.NewTenantScope(boot.TenantID)
	if err != nil {
		t.Fatal(err)
	}

	// Stage 1: channel test delivers over real HTTP and the sink verifies the
	// wire contract (UA marker + HMAC-SHA256 over timestamp + "." + body).
	sink := startE2EWebhookSink(t, 200)
	channel, err := e.svc.CreateNotificationChannel(e.ctx, principal, app.NotificationChannelInput{
		Name: "e2e-sink", Type: "webhook",
		Config: json.RawMessage(`{"url":"` + sink.url() + `"}`),
		Secret: e2eM8WebhookSecret, MinSeverity: "warning",
	})
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}
	testOut, err := e.svc.TestNotificationChannel(e.ctx, principal, channel.ID)
	if err != nil {
		t.Fatalf("test channel: %v", err)
	}
	if testOut.Status != "delivered" || testOut.Attempts != 1 {
		t.Fatalf("test delivery=%+v", testOut)
	}
	if testOut.ResponseStatus == nil || *testOut.ResponseStatus != 200 || testOut.DeliveredAt == nil {
		t.Fatalf("test delivery outcome=%+v", testOut)
	}
	calls := sink.all()
	if len(calls) != 1 {
		t.Fatalf("sink calls=%d", len(calls))
	}
	e2eVerifyWebhookHMAC(t, calls[0], e2eM8WebhookSecret)
	if !strings.Contains(string(calls[0].Body), `"test":true`) {
		t.Fatalf("unexpected test payload: %s", calls[0].Body)
	}
	e2eWaitAuditAction(t, e, principal, "notification_channel.test", "")
	if err := e.svc.VerifyAuditChain(e.ctx, &scope); err != nil {
		t.Fatalf("audit chain invalid: %v", err)
	}

	// Stage 2: deterministic open accounting gap -> alert rule evaluation ->
	// real alert webhook delivery through the outbox.
	gap := e2eRecordUnknownUserGap(t, e, principal)
	rule, err := e.svc.CreateAlertRule(e.ctx, principal, app.AlertRuleInput{
		Name: "e2e-open-gaps", Category: string(domain.AlertCategoryAccounting), Metric: "open_gaps",
		Comparator: "gt", Threshold: 0, WindowSeconds: 60, EvaluationIntervalSecs: 60,
		CooldownSeconds: 1, Severity: "warning",
	})
	if err != nil {
		t.Fatalf("create alert rule: %v", err)
	}
	created, err := e.svc.EvaluateAlertsNow(e.ctx, principal)
	if err != nil || created < 1 {
		t.Fatalf("evaluate alerts created=%d err=%v", created, err)
	}
	e2eWaitAuditAction(t, e, principal, "accounting.gap.recorded", "unknown_user")
	e2eWaitAuditAction(t, e, principal, "alert.fired", string(rule.ID))
	deliveries, err := e.svc.ListNotificationDeliveries(e.ctx, principal, &channel.ID, 50)
	if err != nil {
		t.Fatal(err)
	}
	var alertDelivery *domain.NotificationDelivery
	for i := range deliveries {
		if deliveries[i].AlertID != nil && strings.Contains(deliveries[i].Payload, "open_gaps") {
			alertDelivery = &deliveries[i]
		}
	}
	if alertDelivery == nil {
		t.Fatalf("alert delivery not enqueued: %+v", deliveries)
	}
	if alertDelivery.Status != "delivered" || alertDelivery.Attempts != 1 {
		t.Fatalf("alert delivery=%+v", alertDelivery)
	}
	calls = sink.all()
	if len(calls) < 2 {
		t.Fatalf("sink calls after alert=%d", len(calls))
	}
	alertCall := calls[len(calls)-1]
	e2eVerifyWebhookHMAC(t, alertCall, e2eM8WebhookSecret)
	if !strings.Contains(string(alertCall.Body), `"severity":"warning"`) ||
		!strings.Contains(string(alertCall.Body), string(gap.TenantID)) {
		t.Fatalf("unexpected alert payload: %s", alertCall.Body)
	}

	// Stage 3: persistent outage -> bounded retries with backoff -> dead_letter.
	failing := startE2EWebhookSink(t, 500)
	failingChannel, err := e.svc.CreateNotificationChannel(e.ctx, principal, app.NotificationChannelInput{
		Name: "e2e-failing", Type: "webhook",
		Config: json.RawMessage(`{"url":"` + failing.url() + `"}`),
		Secret: e2eM8WebhookSecret2, MinSeverity: "warning",
	})
	if err != nil {
		t.Fatalf("create failing channel: %v", err)
	}
	failingOut, err := e.svc.TestNotificationChannel(e.ctx, principal, failingChannel.ID)
	if err != nil {
		t.Fatalf("test failing channel: %v", err)
	}
	if failingOut.Status != "failed" || failingOut.Attempts != 1 ||
		failingOut.ResponseStatus == nil || *failingOut.ResponseStatus != 500 {
		t.Fatalf("first failing delivery=%+v", failingOut)
	}
	// Fixed clock makes backoff deterministic: drive attempts 2..5; the fifth
	// failure must dead-letter instead of retrying again.
	delivery := failingOut
	for attempt := 2; attempt <= 5; attempt++ {
		e.clock.Advance(5 * time.Minute)
		processed, err := e.svc.ProcessDueNotificationDeliveries(e.ctx, 50)
		if err != nil || processed < 1 {
			t.Fatalf("process due attempt=%d processed=%d err=%v", attempt, processed, err)
		}
		dels, err := e.svc.ListNotificationDeliveries(e.ctx, principal, &failingChannel.ID, 10)
		if err != nil {
			t.Fatal(err)
		}
		delivery = domain.NotificationDelivery{}
		found := false
		for i := range dels {
			if dels[i].ID == failingOut.ID {
				delivery = dels[i]
				found = true
			}
		}
		if !found {
			t.Fatalf("delivery %s vanished", failingOut.ID)
		}
		if delivery.Attempts != attempt {
			t.Fatalf("attempts=%d want=%d delivery=%+v", delivery.Attempts, attempt, delivery)
		}
		if attempt < 5 {
			if delivery.Status != "failed" || delivery.ResponseStatus == nil || *delivery.ResponseStatus != 500 {
				t.Fatalf("retry delivery=%+v", delivery)
			}
		}
	}
	if delivery.Status != "dead_letter" {
		t.Fatalf("delivery must dead-letter after 5 attempts: %+v", delivery)
	}
	if !strings.Contains(delivery.LastError, "500") {
		t.Fatalf("last error=%q", delivery.LastError)
	}
	// Dead-lettered deliveries are never retried again.
	e.clock.Advance(5 * time.Minute)
	processed, err := e.svc.ProcessDueNotificationDeliveries(e.ctx, 50)
	if err != nil || processed != 0 {
		t.Fatalf("dead-letter redelivered: processed=%d err=%v", processed, err)
	}
	if err := e.svc.VerifyAuditChain(e.ctx, &scope); err != nil {
		t.Fatalf("audit chain invalid: %v", err)
	}
}

// TestE2EM9ScheduledJobsLifecycleDueRunnerAndFailurePath verifies the M9 job
// lifecycle on the real stack: validation, dry-run, lease + execute + complete
// with audit, the due-job runner under lease conflict/expiry, and the failure
// path recording last_status=failed.
func TestE2EM9ScheduledJobsLifecycleDueRunnerAndFailurePath(t *testing.T) {
	// BackupDir is poisoned with a regular file so the backup job fails
	// deterministically at archive creation time.
	e := newTestEnvTuned(t, func(cfg *app.Config) {
		cfg.BackupDir = filepath.Join(cfg.BackupDir, "blocked")
		if err := os.MkdirAll(filepath.Dir(cfg.BackupDir), 0o700); err != nil {
			t.Fatalf("create backup parent dir: %v", err)
		}
		if err := os.WriteFile(cfg.BackupDir, []byte("not a directory"), 0o644); err != nil {
			t.Fatalf("poison backup dir: %v", err)
		}
	})
	boot := e.bootstrap()
	login := e.login(boot.AdminUsername, boot.OneTimePassword)
	changed := e.changeBootstrapPassword(login.SessionToken, boot.OneTimePassword, "E2E-M9-Strong-Pass-2026!")
	principal, err := e.svc.AuthenticateSession(e.ctx, changed.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	scope, err := domain.NewTenantScope(boot.TenantID)
	if err != nil {
		t.Fatal(err)
	}

	// Stage 1: input validation.
	if _, err := e.svc.CreateScheduledJob(e.ctx, principal, app.ScheduledJobInput{
		Name: "bad-cron", Kind: "health_check", ScheduleCron: "not-a-cron", Timezone: "UTC",
	}); err == nil {
		t.Fatal("invalid cron accepted")
	}
	if _, err := e.svc.CreateScheduledJob(e.ctx, principal, app.ScheduledJobInput{
		Name: "disabled-kind", Kind: "update_check", ScheduleCron: "* * * * *", Timezone: "UTC",
	}); err == nil {
		t.Fatal("disabled job kind accepted")
	}

	// Stage 2: health_check lifecycle: create -> dry-run -> forced run.
	job, err := e.svc.CreateScheduledJob(e.ctx, principal, app.ScheduledJobInput{
		Name: "e2e-health", Kind: "health_check", ScheduleCron: "*/5 * * * *", Timezone: "UTC",
	})
	if err != nil {
		t.Fatalf("create job: %v", err)
	}
	if job.NextRunAt == nil {
		t.Fatalf("next run not scheduled: %+v", job)
	}
	dry, err := e.svc.RunScheduledJobNow(e.ctx, principal, job.ID, true)
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if dry.LastStatus != nil || dry.LastRunAt != nil {
		t.Fatalf("dry run must not execute: %+v", dry)
	}
	run, err := e.svc.RunScheduledJobNow(e.ctx, principal, job.ID, false)
	if err != nil {
		t.Fatalf("run now: %v", err)
	}
	if run.LastStatus == nil || *run.LastStatus != "succeeded" || run.LastRunAt == nil {
		t.Fatalf("job run result=%+v", run)
	}
	e2eWaitAuditAction(t, e, principal, "scheduled_job.run", `"status":"succeeded"`)

	// Stage 3: due-job runner with a held lease (worker conflict), then after
	// lease expiry the runner executes the job exactly once. The stage-2 job is
	// deleted so it cannot also come due when the clock advances.
	if err := e.svc.DeleteScheduledJob(e.ctx, principal, job.ID); err != nil {
		t.Fatalf("delete stage-2 job: %v", err)
	}
	dueJob, err := e.svc.CreateScheduledJob(e.ctx, principal, app.ScheduledJobInput{
		Name: "e2e-due", Kind: "quota_sweep", ScheduleCron: "0 12 * * *", Timezone: "UTC",
	})
	if err != nil {
		t.Fatalf("create due job: %v", err)
	}
	e.clock.Advance(25 * time.Hour) // the fixed clock makes the job due
	now := e.clock.Now().UTC()
	leased, err := e.st.Jobs().TryLeaseScheduledJob(e.ctx, dueJob.ID, "external-worker", now, now.Add(2*time.Minute))
	if err != nil || !leased {
		t.Fatalf("external lease leased=%v err=%v", leased, err)
	}
	executed, err := e.svc.RunDueScheduledJobs(e.ctx, "worker-a")
	if err != nil || executed != 0 {
		t.Fatalf("runner must skip leased job: executed=%d err=%v", executed, err)
	}
	e.clock.Advance(3 * time.Minute) // lease expires
	executed, err = e.svc.RunDueScheduledJobs(e.ctx, "worker-a")
	if err != nil || executed != 1 {
		t.Fatalf("runner must execute due job once: executed=%d err=%v", executed, err)
	}
	updated, err := e.svc.GetScheduledJob(e.ctx, principal, dueJob.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.LastStatus == nil || *updated.LastStatus != "succeeded" {
		t.Fatalf("due job result=%+v", updated)
	}
	if updated.LeaseOwner != nil || updated.LeaseExpiresAt != nil {
		t.Fatalf("lease not released: %+v", updated)
	}
	// No longer due: the next occurrence is in the future.
	executed, err = e.svc.RunDueScheduledJobs(e.ctx, "worker-a")
	if err != nil || executed != 0 {
		t.Fatalf("job re-executed early: executed=%d err=%v", executed, err)
	}
	page, err := e.svc.QueryAudit(e.ctx, principal, app.AuditQueryInput{Action: "scheduled_job.created", ResourceID: string(dueJob.ID), Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Events) != 1 {
		t.Fatalf("scheduled_job.created audit events=%d", len(page.Events))
	}

	// Stage 4: failing job (backup into the poisoned directory) records
	// last_status=failed and still completes lease + audit bookkeeping.
	backupJob, err := e.svc.CreateScheduledJob(e.ctx, principal, app.ScheduledJobInput{
		Name: "e2e-backup", Kind: "backup", ScheduleCron: "0 3 * * *", Timezone: "UTC",
	})
	if err != nil {
		t.Fatalf("create backup job: %v", err)
	}
	if _, err := e.svc.RunScheduledJobNow(e.ctx, principal, backupJob.ID, false); err == nil {
		t.Fatal("backup job must fail on unwritable backup dir")
	}
	failedJob, err := e.svc.GetScheduledJob(e.ctx, principal, backupJob.ID)
	if err != nil {
		t.Fatal(err)
	}
	if failedJob.LastStatus == nil || *failedJob.LastStatus != "failed" {
		t.Fatalf("failed job result=%+v", failedJob)
	}
	if failedJob.LeaseOwner != nil {
		t.Fatalf("lease not released after failure: %+v", failedJob)
	}
	e2eWaitAuditAction(t, e, principal, "scheduled_job.run", `"status":"failed"`)
	if err := e.svc.VerifyAuditChain(e.ctx, &scope); err != nil {
		t.Fatalf("audit chain invalid: %v", err)
	}
}
