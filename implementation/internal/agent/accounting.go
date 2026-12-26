package agent

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/domain"
)

type accountingTargetsCP interface {
	AccountingTargets(ctx context.Context, agentID string) (agentproto.AccountingTargetsResponse, error)
}

// usageUploader matches HTTPClient.UploadUsage without colliding with fake CPs.
type usageUploader interface {
	UploadUsage(ctx context.Context, agentID string, req agentproto.UsageUploadRequest) (agentproto.UsageUploadResponse, error)
}

type accountingTargetsFile struct {
	Targets   []agentproto.AccountingTarget `json:"targets"`
	FetchedAt time.Time                     `json:"fetched_at"`
}

type accountingManager struct {
	rt  *Runtime
	wal *AccountingWAL

	mu              sync.Mutex
	targets         []agentproto.AccountingTarget
	targetFetchedAt time.Time
	nextDue         map[string]time.Time
	failCount       map[string]int
	lastUploadTry   time.Time
	dirty           bool

	ipcListener net.Listener
	ipcServer   *http.Server
	ipcInfo     os.FileInfo
	ipcWG       sync.WaitGroup
}

type ipcConnKey struct{}

func newAccountingManager(rt *Runtime) (*accountingManager, error) {
	nextID := func() (string, error) {
		id, err := rt.ids.NewID()
		return string(id), err
	}
	wal, err := OpenAccountingWAL(rt.cfg.StateDir, rt.accountingMaxEvents, rt.accountingMaxBytes, rt.accountingMaxGaps, nextID)
	if err != nil {
		return nil, err
	}
	if wal.Corrupt() {
		rt.logger.Error("agent_accounting_wal_corrupt_quarantined")
	}
	m := &accountingManager{rt: rt, wal: wal, nextDue: map[string]time.Time{}, failCount: map[string]int{}}
	m.loadTargets()
	return m, nil
}

func (m *accountingManager) PendingCount() int { return m.wal.PendingCount() }

func (m *accountingManager) targetPath() string {
	return filepath.Join(m.rt.cfg.StateDir, "accounting-targets.json")
}

func validateAccountingTarget(t agentproto.AccountingTarget) error {
	if _, err := domain.ParseID(t.InstanceID); err != nil {
		return err
	}
	if _, err := domain.ParseID(t.TenantID); err != nil {
		return err
	}
	if _, err := domain.ParseID(t.ServerID); err != nil {
		return err
	}
	if err := domain.ValidateInstanceName(t.InstanceName); err != nil {
		return err
	}
	if _, err := core.ValidateStatsListen(t.StatsListen); err != nil {
		return err
	}
	if err := core.ValidateStatsSecret(t.StatsSecret); err != nil {
		return err
	}
	if t.PollIntervalSeconds < 0 || t.PollIntervalSeconds > 300 {
		return errors.New("invalid poll interval")
	}
	if t.ConfigGeneration < 0 || len(t.ConfigSHA256) > 128 {
		return errors.New("invalid target config metadata")
	}
	return nil
}

func (m *accountingManager) loadTargets() {
	data, err := readFileBounded(m.targetPath(), 256*1024)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		m.rt.logger.Error("agent_accounting_targets_read_failed")
		return
	}
	var file accountingTargetsFile
	if err := json.Unmarshal(data, &file); err != nil || len(file.Targets) > 128 {
		m.rt.logger.Error("agent_accounting_targets_invalid")
		return
	}
	for _, t := range file.Targets {
		if err := validateAccountingTarget(t); err != nil {
			m.rt.logger.Error("agent_accounting_targets_invalid")
			return
		}
	}
	m.targets = file.Targets
	m.targetFetchedAt = file.FetchedAt
}

func (m *accountingManager) persistTargets() {
	file := accountingTargetsFile{Targets: m.targets, FetchedAt: m.targetFetchedAt}
	data, err := json.Marshal(file)
	if err != nil || len(data) > 256*1024 {
		return
	}
	if err := writeFileAtomic(m.targetPath(), data, 0o600); err != nil {
		m.rt.logger.Error("agent_accounting_targets_persist_failed")
	}
}

func (m *accountingManager) fetchTargets(ctx context.Context, provider accountingTargetsCP, agentID string) error {
	callCtx, cancel := context.WithTimeout(ctx, time.Duration(m.rt.cfg.RequestTimeoutSeconds)*time.Second)
	defer cancel()
	resp, err := provider.AccountingTargets(callCtx, agentID)
	if err != nil {
		return err
	}
	if len(resp.Targets) > 128 {
		return errors.New("too many accounting targets")
	}
	seen := map[string]bool{}
	for _, t := range resp.Targets {
		if err := validateAccountingTarget(t); err != nil {
			return errors.New("invalid accounting target")
		}
		if seen[t.InstanceID] {
			return errors.New("duplicate accounting target")
		}
		seen[t.InstanceID] = true
	}
	now := m.rt.clock.Now().UTC()
	m.mu.Lock()
	old := map[string]bool{}
	for _, t := range m.targets {
		old[t.InstanceID] = true
	}
	m.targets = resp.Targets
	m.targetFetchedAt = now
	if len(resp.Targets) == 0 {
		// No active configs yet: retry on a 2-second cadence instead of 15s.
		m.targetFetchedAt = now.Add(-13 * time.Second)
	}
	for _, t := range resp.Targets {
		if !old[t.InstanceID] {
			m.nextDue[t.InstanceID] = now
		}
	}
	m.persistTargets()
	m.mu.Unlock()
	return nil
}

func (m *accountingManager) targetSnapshot() ([]agentproto.AccountingTarget, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := append([]agentproto.AccountingTarget(nil), m.targets...)
	due := make(map[string]time.Time, len(m.nextDue))
	for k, v := range m.nextDue {
		due[k] = v
	}
	now := m.rt.clock.Now().UTC()
	_ = due
	return out, len(out) > 0 && now.Sub(m.targetFetchedAt) > 15*time.Second
}

func (m *accountingManager) run(ctx context.Context) {
	if strings.TrimSpace(m.rt.cfg.AccountingSocket) != "" {
		if err := m.startIPC(ctx); err != nil {
			m.rt.logger.Error("agent_accounting_ipc_failed")
		}
	}
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	m.tick(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.tick(ctx)
		}
	}
}

func (m *accountingManager) tick(ctx context.Context) {
	now := m.rt.clock.Now().UTC()
	agentID := ""
	if id, ok, err := loadIdentity(m.rt.cfg.StateDir); err == nil && ok {
		agentID = id.AgentID
	}
	// Fetch targets periodically or when cache is empty; on failure keep the
	// last known targets so Core polling continues through CP outages.
	if agentID != "" {
		if provider, ok := m.rt.client.(accountingTargetsCP); ok {
			m.mu.Lock()
			stale := len(m.targets) == 0 || m.targetFetchedAt.IsZero() || now.Sub(m.targetFetchedAt) >= 15*time.Second
			retryDue := m.targetFetchedAt.IsZero() || now.Sub(m.targetFetchedAt) >= 2*time.Second
			m.mu.Unlock()
			if stale && retryDue {
				if err := m.fetchTargets(ctx, provider, agentID); err != nil {
					m.mu.Lock()
					m.targetFetchedAt = now
					m.mu.Unlock()
					m.rt.logger.Error("agent_accounting_targets_fetch_failed", "code", cpErrorCode(err))
				}
			}
		}
	}
	// Poll due Core stats per instance (single loop => never overlapping polls
	// for the same instance).
	m.mu.Lock()
	targets := append([]agentproto.AccountingTarget(nil), m.targets...)
	due := make(map[string]time.Time, len(m.nextDue))
	for k, v := range m.nextDue {
		due[k] = v
	}
	m.mu.Unlock()
	for _, target := range targets {
		if !due[target.InstanceID].IsZero() && now.Before(due[target.InstanceID]) {
			continue
		}
		interval := time.Duration(target.PollIntervalSeconds) * time.Second
		if interval < time.Second {
			interval = 5 * time.Second
		}
		if interval > 5*time.Minute {
			interval = 5 * time.Minute
		}
		m.pollTarget(ctx, target, now)
		m.mu.Lock()
		m.nextDue[target.InstanceID] = m.rt.clock.Now().UTC().Add(interval)
		m.mu.Unlock()
	}
	// Upload bounded batches when there is local work or new observation.
	m.mu.Lock()
	dirty := m.dirty
	lastTry := m.lastUploadTry
	m.mu.Unlock()
	if agentID == "" || (!dirty && m.wal.PendingCount() == 0) {
		return
	}
	if !lastTry.IsZero() && now.Sub(lastTry) < time.Second {
		return
	}
	uploader, ok := m.rt.client.(usageUploader)
	if !ok {
		return
	}
	batch := m.wal.UploadBatch(agentproto.MaxUsageEvents, agentproto.MaxUsageGaps)
	if len(batch.Events) == 0 && len(batch.Gaps) == 0 && len(batch.Online) == 0 {
		return
	}
	m.mu.Lock()
	m.lastUploadTry = now
	m.mu.Unlock()
	callCtx, cancel := context.WithTimeout(ctx, time.Duration(m.rt.cfg.RequestTimeoutSeconds)*time.Second)
	resp, err := uploader.UploadUsage(callCtx, agentID, batch)
	cancel()
	if err != nil {
		m.rt.logger.Error("agent_usage_upload_failed", "code", cpErrorCode(err))
		return
	}
	if err := m.wal.ApplyUploadAck(resp, m.rt.clock.Now().UTC()); err != nil {
		m.rt.logger.Error("agent_usage_ack_persist_failed")
		return
	}
	m.mu.Lock()
	m.dirty = false
	m.mu.Unlock()
}

func (m *accountingManager) pollTarget(ctx context.Context, target agentproto.AccountingTarget, now time.Time) {
	statsTimeout := 2 * time.Second
	statsClient, err := core.NewStatsClient(target.StatsListen, target.StatsSecret, statsTimeout)
	if err != nil {
		m.recordStatsFailure(ctx, target, now, "stats_invalid_config")
		return
	}
	// Poll /online first: Core /traffic has no entry for a user until the first
	// traffic log, while /online exposes connected auth IDs. Seeding a zero
	// baseline for online users lets the first real delta be charged without a
	// false initial_nonzero gap. Online evidence is also used for sessions and
	// reservation reconciliation.
	onlineCtx, onlineCancel := context.WithTimeout(ctx, statsTimeout)
	online, onlineErr := statsClient.Online(onlineCtx)
	onlineCancel()
	callCtx, cancel := context.WithTimeout(ctx, statsTimeout)
	traffic, trafficErr := statsClient.Traffic(callCtx)
	cancel()
	if trafficErr != nil {
		code := core.StatsCodeUnavailable
		var statsErr *core.StatsError
		if errors.As(trafficErr, &statsErr) {
			code = statsErr.Code
		}
		m.recordStatsFailure(ctx, target, now, code)
		return
	}
	var onlineArg map[string]int64
	onlineAt := time.Time{}
	if onlineErr == nil {
		onlineArg = online
		onlineAt = m.rt.clock.Now().UTC()
		for authID := range online {
			if _, exists := traffic[authID]; !exists {
				traffic[authID] = core.TrafficEntry{}
			}
		}
	}
	m.mu.Lock()
	m.failCount[target.InstanceID] = 0
	m.mu.Unlock()
	if _, gaps, applyErr := m.wal.ApplyObservation(target.InstanceID, traffic, onlineArg, onlineAt, m.rt.clock.Now().UTC()); applyErr != nil {
		m.rt.logger.Error("agent_accounting_wal_append_failed")
		if gaps > 0 {
			m.mu.Lock()
			m.dirty = true
			m.mu.Unlock()
		}
		return
	}
	m.mu.Lock()
	m.dirty = true
	m.mu.Unlock()
}

func (m *accountingManager) recordStatsFailure(ctx context.Context, target agentproto.AccountingTarget, now time.Time, code string) {
	m.mu.Lock()
	m.failCount[target.InstanceID]++
	count := m.failCount[target.InstanceID]
	if code == core.StatsCodeUnauthorized {
		// Core's loopback stats secret is rotated with each applied config
		// revision. A 401 usually means this cached accounting target is still
		// using the previous revision's secret; force an immediate targets
		// refresh before consecutive failures become a durable accounting gap
		// that would fail-closed all subscriptions/auth.
		m.targetFetchedAt = time.Time{}
	}
	m.mu.Unlock()
	m.rt.logger.Error("agent_stats_poll_failed", "instance_id", target.InstanceID, "code", code)
	if count != 3 {
		return
	}
	// Record an explicit instance-attributed gap once per failure episode.
	// Unknown usage bytes remain unknown; the gap is closed only on CP with
	// evidence (never automatically).
	start := now
	gap := AccountingWALGap{
		InstanceID: target.InstanceID, Kind: "stats_unavailable",
		Detail: "Core loopback stats poll failed: " + code, StartAt: &start, EndAt: &now, ObservedAt: now,
	}
	if err := m.wal.RecordGap(gap); err != nil {
		m.rt.logger.Error("agent_accounting_gap_append_failed")
		return
	}
	m.rt.recordAudit(LocalAuditEvent{Event: "accounting.gap_recorded", Outcome: "failure", Code: code})
	m.mu.Lock()
	m.dirty = true
	m.mu.Unlock()
}

// --- secure local IPC for authd ---

func (m *accountingManager) startIPC(ctx context.Context) error {
	path := m.rt.cfg.AccountingSocket
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || info.Mode()&os.ModeSocket == 0 {
			return errors.New("accounting socket path exists and is not a socket")
		}
		if err := os.Remove(path); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	if err := os.Chmod(path, 0o660); err != nil {
		_ = ln.Close()
		_ = os.Remove(path)
		return err
	}
	if m.rt.cfg.AccountingAllowedGID != nil {
		_ = os.Chown(path, -1, int(*m.rt.cfg.AccountingAllowedGID))
	}
	info, _ := os.Lstat(path)
	m.ipcListener = ln
	m.ipcInfo = info
	server := &http.Server{
		Handler:           http.HandlerFunc(m.handleIPC),
		ReadHeaderTimeout: 2 * time.Second, ReadTimeout: 3 * time.Second, WriteTimeout: 3 * time.Second,
		IdleTimeout: 15 * time.Second, MaxHeaderBytes: 8 * 1024,
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			return context.WithValue(ctx, ipcConnKey{}, c)
		},
	}
	m.ipcServer = server
	m.ipcWG.Add(1)
	go func() {
		defer m.ipcWG.Done()
		_ = server.Serve(ln)
	}()
	return nil
}

func (m *accountingManager) ipcPeerAllowed(conn net.Conn) bool {
	uid, gid, err := agentPeerCredential(conn)
	if err != nil {
		return false
	}
	if m.rt.cfg.AccountingAllowedUID != nil && uid == *m.rt.cfg.AccountingAllowedUID {
		return true
	}
	if m.rt.cfg.AccountingAllowedGID != nil && gid == *m.rt.cfg.AccountingAllowedGID {
		return true
	}
	return uid == agentCurrentEUID()
}

func (m *accountingManager) handleIPC(w http.ResponseWriter, r *http.Request) {
	conn, _ := r.Context().Value(ipcConnKey{}).(net.Conn)
	if conn == nil || !m.ipcPeerAllowed(conn) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if r.Method != http.MethodGet || r.URL.Path != "/v1/accounting/local-state" {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	for key := range r.URL.Query() {
		if key != "instance_id" && key != "since" {
			http.Error(w, "unsupported query", http.StatusBadRequest)
			return
		}
	}
	instanceID := r.URL.Query().Get("instance_id")
	if _, err := domain.ParseID(instanceID); err != nil {
		http.Error(w, "invalid instance", http.StatusBadRequest)
		return
	}
	since, err := time.Parse(time.RFC3339Nano, r.URL.Query().Get("since"))
	if err != nil {
		http.Error(w, "invalid since", http.StatusBadRequest)
		return
	}
	m.mu.Lock()
	known := false
	for _, t := range m.targets {
		if t.InstanceID == instanceID {
			known = true
			break
		}
	}
	m.mu.Unlock()
	if !known {
		http.Error(w, "unknown instance", http.StatusNotFound)
		return
	}
	resp := m.wal.LocalState(instanceID, since.UTC(), m.rt.clock.Now().UTC(), 2048)
	data, err := json.Marshal(resp)
	if err != nil || len(data) > 1024*1024 {
		http.Error(w, "response unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (m *accountingManager) close() {
	if m.ipcServer != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = m.ipcServer.Shutdown(ctx)
		cancel()
	}
	if m.ipcListener != nil {
		_ = m.ipcListener.Close()
	}
	m.ipcWG.Wait()
	if m.ipcInfo != nil {
		if current, err := os.Lstat(m.rt.cfg.AccountingSocket); err == nil && os.SameFile(current, m.ipcInfo) {
			_ = os.Remove(m.rt.cfg.AccountingSocket)
		}
	}
}
