package agent

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/domain"
)

const (
	DefaultAccountingMaxEvents = 10000
	DefaultAccountingMaxBytes  = 16 << 20
	DefaultAccountingMaxGaps   = 512
	DefaultRecentAckedEvents   = 512
	accountingRecentMaxAge     = 2 * time.Hour
)

var (
	errWALBackpressure = errors.New("agent: accounting WAL full")
	errWALCorrupt      = errors.New("agent: accounting WAL corrupt")
)

type AccountingWALEvent struct {
	EventID       string    `json:"event_id"`
	AgentSequence int64     `json:"agent_sequence"`
	InstanceID    string    `json:"instance_id"`
	UserID        string    `json:"user_id"`
	TxBytes       int64     `json:"tx_bytes"`
	RxBytes       int64     `json:"rx_bytes"`
	WindowStart   time.Time `json:"window_start"`
	WindowEnd     time.Time `json:"window_end"`
	CounterReset  bool      `json:"counter_reset"`
	Source        string    `json:"source"`
	RestartID     string    `json:"restart_id,omitempty"`
	PayloadHash   string    `json:"payload_hash"`
	CapturedAt    time.Time `json:"captured_at"`
}

type AccountingWALGap struct {
	GapID      string     `json:"gap_id"`
	InstanceID string     `json:"instance_id,omitempty"`
	UserID     string     `json:"user_id,omitempty"`
	Kind       string     `json:"kind"`
	Detail     string     `json:"detail,omitempty"`
	StartAt    *time.Time `json:"start_at,omitempty"`
	EndAt      *time.Time `json:"end_at,omitempty"`
	ObservedAt time.Time  `json:"observed_at"`
}

type AccountingCursor struct {
	Tx             uint64    `json:"tx"`
	Rx             uint64    `json:"rx"`
	Initialized    bool      `json:"initialized"`
	RunID          string    `json:"run_id,omitempty"`
	UpdatedAt      time.Time `json:"updated_at"`
	LastObservedAt time.Time `json:"last_observed_at"`
}

type AccountingOnlineState struct {
	Counts     map[string]int64 `json:"counts"`
	ObservedAt time.Time        `json:"observed_at"`
}

type accountingWALState struct {
	Version         int                                    `json:"version"`
	NextSequence    int64                                  `json:"next_sequence"`
	PendingEvents   []AccountingWALEvent                   `json:"pending_events"`
	PendingGaps     []AccountingWALGap                     `json:"pending_gaps"`
	RecentAcked     []AccountingWALEvent                   `json:"recent_acked"`
	RecentAckedAt   []time.Time                            `json:"recent_acked_at"`
	Cursors         map[string]map[string]AccountingCursor `json:"cursors"`
	Online          map[string]AccountingOnlineState       `json:"online"`
	TargetBaselines map[string]time.Time                   `json:"target_baselines,omitempty"`
}

// AccountingWAL is the durable Agent-local accounting queue and baseline
// state. Cursor updates and event/gap appends are persisted atomically before
// the caller advances in-memory observation state; CP acknowledgement only
// removes already-persisted records.
type AccountingWAL struct {
	mu        sync.Mutex
	dir       string
	path      string
	state     accountingWALState
	maxEvents int
	maxBytes  int
	maxGaps   int
	nextID    func() (string, error)
	corrupt   bool
}

// OpenAccountingWAL loads durable WAL state. A corrupt WAL is quarantined and
// replaced with an explicit durable wal_corrupt gap (never silent reset).
func OpenAccountingWAL(stateDir string, maxEvents, maxBytes, maxGaps int, nextID func() (string, error)) (*AccountingWAL, error) {
	if nextID == nil {
		nextID = randomAccountingID
	}
	if maxEvents <= 0 {
		maxEvents = DefaultAccountingMaxEvents
	}
	if maxBytes <= 0 {
		maxBytes = DefaultAccountingMaxBytes
	}
	if maxGaps <= 0 {
		maxGaps = DefaultAccountingMaxGaps
	}
	dir := filepath.Join(stateDir, "accounting")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("accounting wal: create directory: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, fmt.Errorf("accounting wal: chmod directory: %w", err)
	}
	w := &AccountingWAL{
		dir: dir, path: filepath.Join(dir, "wal.json"), maxEvents: maxEvents, maxBytes: maxBytes, maxGaps: maxGaps, nextID: nextID,
		state: accountingWALState{Version: 1, NextSequence: 1, Cursors: map[string]map[string]AccountingCursor{}, Online: map[string]AccountingOnlineState{}, TargetBaselines: map[string]time.Time{}},
	}
	data, err := os.ReadFile(w.path)
	if errors.Is(err, os.ErrNotExist) {
		return w, nil
	}
	if err != nil {
		return nil, fmt.Errorf("accounting wal: read: %w", err)
	}
	if len(data) > 64*1024*1024 {
		return nil, errors.New("accounting wal: exceeds read bound")
	}
	var loaded accountingWALState
	if err := json.Unmarshal(data, &loaded); err != nil || loaded.Version != 1 || loaded.NextSequence < 1 {
		// Quarantine corrupt state and preserve explicit evidence as a gap.
		quarantine := w.path + ".corrupt." + time.Now().UTC().Format("20060102T150405.000000000Z")
		_ = os.Rename(w.path, quarantine)
		w.corrupt = true
		gapID, _ := randomAccountingID()
		now := time.Now().UTC()
		w.state.PendingGaps = append(w.state.PendingGaps, AccountingWALGap{
			GapID: gapID, Kind: "wal_corrupt", Detail: "agent accounting WAL was corrupt/quarantined; unknown interval preserved",
			ObservedAt: now,
		})
		if err := w.persistLocked(w.state); err != nil {
			return nil, err
		}
		return w, nil
	}
	if loaded.Cursors == nil {
		loaded.Cursors = map[string]map[string]AccountingCursor{}
	}
	if loaded.Online == nil {
		loaded.Online = map[string]AccountingOnlineState{}
	}
	if loaded.TargetBaselines == nil {
		loaded.TargetBaselines = map[string]time.Time{}
	}
	if len(loaded.RecentAckedAt) != len(loaded.RecentAcked) {
		loaded.RecentAckedAt = make([]time.Time, len(loaded.RecentAcked))
	}
	w.state = loaded
	return w, nil
}

func randomAccountingID() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func (w *AccountingWAL) Corrupt() bool { return w.corrupt }
func (w *AccountingWAL) Path() string  { return w.path }

func (w *AccountingWAL) persistLocked(state accountingWALState) error {
	if len(state.PendingEvents) > w.maxEvents {
		return errWALBackpressure
	}
	if len(state.PendingGaps) > w.maxGaps {
		return errWALBackpressure
	}
	if accountingStateBytes(state) > w.maxBytes {
		return errWALBackpressure
	}
	data, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("accounting wal: encode: %w", err)
	}
	if len(data) > w.maxBytes {
		return errWALBackpressure
	}
	if err := writeFileAtomic(w.path, data, 0o600); err != nil {
		return fmt.Errorf("accounting wal: persist: %w", err)
	}
	return nil
}

func accountingStateBytes(state accountingWALState) int {
	// Deterministic conservative estimate without encoding large state twice.
	bytes := 256 + len(state.PendingEvents)*320 + len(state.PendingGaps)*300 + len(state.RecentAcked)*260
	for _, users := range state.Cursors {
		bytes += len(users) * 160
	}
	for _, online := range state.Online {
		bytes += 64 + len(online.Counts)*64
	}
	return bytes
}

func (w *AccountingWAL) cloneLocked() accountingWALState {
	out := accountingWALState{
		Version: w.state.Version, NextSequence: w.state.NextSequence,
		PendingEvents:   append([]AccountingWALEvent(nil), w.state.PendingEvents...),
		PendingGaps:     append([]AccountingWALGap(nil), w.state.PendingGaps...),
		RecentAcked:     append([]AccountingWALEvent(nil), w.state.RecentAcked...),
		RecentAckedAt:   append([]time.Time(nil), w.state.RecentAckedAt...),
		Cursors:         make(map[string]map[string]AccountingCursor, len(w.state.Cursors)),
		Online:          make(map[string]AccountingOnlineState, len(w.state.Online)),
		TargetBaselines: make(map[string]time.Time, len(w.state.TargetBaselines)),
	}
	for k, v := range w.state.TargetBaselines {
		out.TargetBaselines[k] = v
	}
	for inst, users := range w.state.Cursors {
		m := make(map[string]AccountingCursor, len(users))
		for k, v := range users {
			m[k] = v
		}
		out.Cursors[inst] = m
	}
	for inst, online := range w.state.Online {
		counts := make(map[string]int64, len(online.Counts))
		for k, v := range online.Counts {
			counts[k] = v
		}
		out.Online[inst] = AccountingOnlineState{Counts: counts, ObservedAt: online.ObservedAt}
	}
	return out
}

// ApplyObservation processes one Core /traffic snapshot for a target,
// computes deltas/resets/gaps against durable cursors, and persists both
// events/gaps and new cursors atomically. Optional online counts are persisted
// as latest observation evidence. Capacity pressure records an explicit gap
// and never invents bytes; if even that cannot be persisted, backpressure is
// returned with cursors unchanged.
func (w *AccountingWAL) ApplyObservation(instanceID string, entries map[string]core.TrafficEntry, online map[string]int64, onlineObservedAt time.Time, now time.Time) (eventsAdded, gapsAdded int, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	next := w.cloneLocked()
	hadTargetBaseline := !next.TargetBaselines[instanceID].IsZero()
	if !hadTargetBaseline {
		next.TargetBaselines[instanceID] = now.UTC()
	}
	if next.Cursors[instanceID] == nil {
		next.Cursors[instanceID] = map[string]AccountingCursor{}
	}
	userIDs := make([]string, 0, len(entries))
	for id := range entries {
		userIDs = append(userIDs, id)
	}
	sort.Strings(userIDs)
	newID := func() string {
		if id, idErr := w.nextID(); idErr == nil && strings.TrimSpace(id) != "" {
			return id
		}
		buf := make([]byte, 16)
		_, _ = rand.Read(buf)
		return hex.EncodeToString(buf)
	}
	addGap := func(gap AccountingWALGap) error {
		if len(next.PendingGaps) >= w.maxGaps {
			return errWALBackpressure
		}
		next.PendingGaps = append(next.PendingGaps, gap)
		gapsAdded++
		return nil
	}
	addEvent := func(ev AccountingWALEvent) error {
		if len(next.PendingEvents) >= w.maxEvents {
			return errWALBackpressure
		}
		next.PendingEvents = append(next.PendingEvents, ev)
		eventsAdded++
		return nil
	}
	for _, userID := range userIDs {
		if strings.TrimSpace(userID) == "" || len(userID) > 128 || strings.ContainsAny(userID, "\x00\r\n") {
			// Unusable Core auth ID: record an instance-scoped gap, never invent user.
			if err := addGap(AccountingWALGap{
				GapID: newID(), InstanceID: instanceID, Kind: "invalid_auth_id",
				Detail: "core /traffic returned an invalid auth id", StartAt: &now, EndAt: &now, ObservedAt: now,
			}); err != nil {
				return 0, 0, err
			}
			continue
		}
		obs := entries[userID]
		cursor := next.Cursors[instanceID][userID]
		makeEvent := func(tx, rx uint64, reset bool, captured time.Time) (AccountingWALEvent, error) {
			if tx > uint64(domainSafeMaxInt64) || rx > uint64(domainSafeMaxInt64) {
				return AccountingWALEvent{}, errors.New("counter overflow")
			}
			ev := AccountingWALEvent{
				EventID: newID(), AgentSequence: next.NextSequence, InstanceID: instanceID, UserID: userID,
				TxBytes: int64(tx), RxBytes: int64(rx), WindowStart: captured.UTC(), WindowEnd: captured.UTC(),
				CounterReset: reset, Source: "core.traffic", RestartID: cursor.RunID, CapturedAt: captured.UTC(),
			}
			ev.PayloadHash = domain.UsagePayloadHash(domain.TrafficUsageEvent{
				EventID: ev.EventID, AgentSequence: ev.AgentSequence, InstanceID: domain.ID(ev.InstanceID),
				UserID: domain.ID(ev.UserID), TxBytes: ev.TxBytes, RxBytes: ev.RxBytes, CounterReset: ev.CounterReset,
				Source: ev.Source, RestartID: ev.RestartID, WindowStart: ev.WindowStart, WindowEnd: ev.WindowEnd,
			})
			return ev, nil
		}
		recordOverflowGap := func(start time.Time, detail string, obs core.TrafficEntry) error {
			if err := addGap(AccountingWALGap{
				GapID: newID(), InstanceID: instanceID, UserID: userID, Kind: "wal_overflow",
				Detail: detail, StartAt: &start, EndAt: &now, ObservedAt: now,
			}); err != nil {
				return err
			}
			cursor.Tx, cursor.Rx, cursor.Initialized = obs.Tx, obs.Rx, true
			cursor.UpdatedAt = now
			cursor.LastObservedAt = now
			next.Cursors[instanceID][userID] = cursor
			return nil
		}
		if !cursor.Initialized {
			runID := newID()
			cursor.RunID = runID
			cursor.Initialized = true
			cursor.UpdatedAt = now
			cursor.LastObservedAt = now
			if obs.Tx != 0 || obs.Rx != 0 {
				if hadTargetBaseline {
					// This target was polled successfully before this auth ID ever
					// appeared, so any Core counters for it started after baseline
					// (Core has no entry until first traffic). Charge the observed
					// post-baseline bytes as the first delta.
					ev, evErr := makeEvent(obs.Tx, obs.Rx, false, now)
					if evErr != nil {
						if gapErr := recordOverflowGap(now, "initial counters do not fit int64", obs); gapErr != nil {
							return 0, 0, gapErr
						}
						continue
					}
					if evErr := addEvent(ev); evErr != nil {
						if gapErr := recordOverflowGap(now, fmt.Sprintf("WAL full on first post-baseline observation tx=%d rx=%d", obs.Tx, obs.Rx), obs); gapErr != nil {
							return 0, 0, gapErr
						}
						continue
					}
					next.NextSequence++
					cursor.Tx, cursor.Rx = obs.Tx, obs.Rx
					next.Cursors[instanceID][userID] = cursor
					continue
				}
				// First-ever sample ever seen for this target: baseline unknown,
				// do not invent or charge prior cumulative bytes.
				cursor.Tx, cursor.Rx = obs.Tx, obs.Rx
				next.Cursors[instanceID][userID] = cursor
				if err := addGap(AccountingWALGap{
					GapID: newID(), InstanceID: instanceID, UserID: userID, Kind: "initial_nonzero_counter",
					Detail:  fmt.Sprintf("first observation tx=%d rx=%d without prior cursor; bytes not charged", obs.Tx, obs.Rx),
					StartAt: &now, EndAt: &now, ObservedAt: now,
				}); err != nil {
					return 0, 0, err
				}
				continue
			}
			cursor.Tx, cursor.Rx = 0, 0
			next.Cursors[instanceID][userID] = cursor
			continue
		}
		if obs.Tx >= cursor.Tx && obs.Rx >= cursor.Rx {
			dtx, drx := obs.Tx-cursor.Tx, obs.Rx-cursor.Rx
			if dtx == 0 && drx == 0 {
				cursor.UpdatedAt = now
				cursor.LastObservedAt = now
				next.Cursors[instanceID][userID] = cursor
				continue
			}
			ev, evErr := makeEvent(dtx, drx, false, now)
			if evErr != nil {
				if err := recordOverflowGap(cursor.UpdatedAt, "counter delta does not fit int64", obs); err != nil {
					return 0, 0, err
				}
				continue
			}
			if evErr := addEvent(ev); evErr != nil {
				if errors.Is(evErr, errWALBackpressure) {
					if gapErr := recordOverflowGap(cursor.UpdatedAt, fmt.Sprintf("WAL full; unknown delta tx=%d rx=%d", dtx, drx), obs); gapErr != nil {
						return 0, 0, gapErr
					}
					continue
				}
				return 0, 0, evErr
			}
			next.NextSequence++
			cursor.Tx, cursor.Rx = obs.Tx, obs.Rx
			cursor.UpdatedAt = now
			cursor.LastObservedAt = now
			next.Cursors[instanceID][userID] = cursor
			continue
		}
		// Counter decrease means Core process restart/reset: count post-reset
		// observed bytes as delta, never subtract prior cumulative bytes.
		newRun := newID()
		cursor.RunID = newRun
		reset := AccountingWALEvent{}
		if obs.Tx != 0 || obs.Rx != 0 {
			ev, evErr := makeEvent(obs.Tx, obs.Rx, true, now)
			if evErr != nil {
				if err := recordOverflowGap(cursor.UpdatedAt, "counter reset value does not fit int64", obs); err != nil {
					return 0, 0, err
				}
				continue
			}
			reset = ev
			if err := addEvent(ev); err != nil {
				if errors.Is(err, errWALBackpressure) {
					if gapErr := recordOverflowGap(cursor.UpdatedAt, fmt.Sprintf("WAL full during counter reset; unknown post-reset bytes tx=%d rx=%d", obs.Tx, obs.Rx), obs); gapErr != nil {
						return 0, 0, gapErr
					}
					continue
				}
				return 0, 0, err
			}
			next.NextSequence++
		}
		cursor.Tx, cursor.Rx = obs.Tx, obs.Rx
		cursor.UpdatedAt = now
		cursor.LastObservedAt = now
		next.Cursors[instanceID][userID] = cursor
		_ = reset
	}
	if online != nil && !onlineObservedAt.IsZero() {
		next.Online[instanceID] = AccountingOnlineState{Counts: online, ObservedAt: onlineObservedAt.UTC()}
	}
	if err := w.persistLocked(next); err != nil {
		return 0, 0, err
	}
	w.state = next
	return eventsAdded, gapsAdded, nil
}

const domainSafeMaxInt64 = int64(^uint64(0) >> 1)

// RecordGap durably appends an explicit gap marker (e.g. stats unavailable or
// invalid Core auth) without advancing any cursor or inventing bytes.
func (w *AccountingWAL) RecordGap(gap AccountingWALGap) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	next := w.cloneLocked()
	if len(next.PendingGaps) >= w.maxGaps {
		return errWALBackpressure
	}
	if strings.TrimSpace(gap.GapID) == "" {
		id, err := w.nextID()
		if err != nil {
			return err
		}
		gap.GapID = id
	}
	if gap.ObservedAt.IsZero() {
		gap.ObservedAt = time.Now().UTC()
	}
	next.PendingGaps = append(next.PendingGaps, gap)
	if err := w.persistLocked(next); err != nil {
		return err
	}
	w.state = next
	return nil
}

// UploadBatch returns the oldest bounded pending events/gaps plus latest
// online evidence for the Agent /agent/v1/usage upload.
func (w *AccountingWAL) UploadBatch(maxEvents, maxGaps int) agentproto.UsageUploadRequest {
	w.mu.Lock()
	defer w.mu.Unlock()
	if maxEvents <= 0 || maxEvents > agentproto.MaxUsageEvents {
		maxEvents = agentproto.MaxUsageEvents
	}
	if maxGaps <= 0 || maxGaps > agentproto.MaxUsageGaps {
		maxGaps = agentproto.MaxUsageGaps
	}
	var req agentproto.UsageUploadRequest
	n := len(w.state.PendingEvents)
	if n > maxEvents {
		n = maxEvents
	}
	for i := 0; i < n; i++ {
		ev := w.state.PendingEvents[i]
		req.Events = append(req.Events, agentproto.UsageEvent{
			EventID: ev.EventID, AgentSequence: ev.AgentSequence, InstanceID: ev.InstanceID, UserID: ev.UserID,
			TxBytes: ev.TxBytes, RxBytes: ev.RxBytes, WindowStart: ev.WindowStart, WindowEnd: ev.WindowEnd,
			CounterReset: ev.CounterReset, Source: ev.Source, RestartID: ev.RestartID, PayloadHash: ev.PayloadHash,
		})
	}
	g := len(w.state.PendingGaps)
	if g > maxGaps {
		g = maxGaps
	}
	for i := 0; i < g; i++ {
		gap := w.state.PendingGaps[i]
		req.Gaps = append(req.Gaps, agentproto.UsageGap{
			GapID: gap.GapID, InstanceID: gap.InstanceID, UserID: gap.UserID, Kind: gap.Kind, Detail: gap.Detail,
			StartAt: gap.StartAt, EndAt: gap.EndAt, ObservedAt: gap.ObservedAt,
		})
	}
	instances := make([]string, 0, len(w.state.Online))
	for id := range w.state.Online {
		instances = append(instances, id)
	}
	sort.Strings(instances)
	for _, id := range instances {
		if len(req.Online) >= agentproto.MaxUsageOnline {
			break
		}
		online := w.state.Online[id]
		counts := make(map[string]int64, len(online.Counts))
		for k, v := range online.Counts {
			counts[k] = v
		}
		req.Online = append(req.Online, agentproto.OnlineObservation{InstanceID: id, Counts: counts, ObservedAt: online.ObservedAt})
	}
	return req
}

// ApplyUploadAck removes durably acknowledged events/gaps and retains a
// bounded recent-acked ring for authd's offline local-delta IPC.
func (w *AccountingWAL) ApplyUploadAck(resp agentproto.UsageUploadResponse, now time.Time) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	next := w.cloneLocked()
	results := make(map[string]agentproto.UsageEventResult, len(resp.Results))
	for _, r := range resp.Results {
		results[r.EventID] = r
	}
	keptEvents := next.PendingEvents[:0]
	for _, ev := range next.PendingEvents {
		if _, ok := results[ev.EventID]; !ok {
			keptEvents = append(keptEvents, ev)
			continue
		}
		next.RecentAcked = append(next.RecentAcked, ev)
		next.RecentAckedAt = append(next.RecentAckedAt, now.UTC())
	}
	next.PendingEvents = keptEvents
	ackedGaps := make(map[string]bool, len(resp.AcceptedGapIDs))
	for _, id := range resp.AcceptedGapIDs {
		ackedGaps[id] = true
	}
	keptGaps := next.PendingGaps[:0]
	for _, gap := range next.PendingGaps {
		if !ackedGaps[gap.GapID] {
			keptGaps = append(keptGaps, gap)
		}
	}
	next.PendingGaps = keptGaps
	// Prune recent-acked ring by age and count.
	cutoff := now.Add(-accountingRecentMaxAge)
	keptRecent := next.RecentAcked[:0]
	keptAt := next.RecentAckedAt[:0]
	for i, ev := range next.RecentAcked {
		at := next.RecentAckedAt[i]
		if at.Before(cutoff) {
			continue
		}
		keptRecent = append(keptRecent, ev)
		keptAt = append(keptAt, at)
	}
	if len(keptRecent) > DefaultRecentAckedEvents {
		start := len(keptRecent) - DefaultRecentAckedEvents
		keptRecent = keptRecent[start:]
		keptAt = keptAt[start:]
	}
	next.RecentAcked = keptRecent
	next.RecentAckedAt = keptAt
	if err := w.persistLocked(next); err != nil {
		return err
	}
	w.state = next
	return nil
}

// PendingCount returns pending events + gaps for heartbeat/status.
func (w *AccountingWAL) PendingCount() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.state.PendingEvents) + len(w.state.PendingGaps)
}

// PendingEvents returns pending event count.
func (w *AccountingWAL) PendingEvents() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.state.PendingEvents)
}

// LocalState aggregates durable Agent-local usage (all pending events plus
// recent acked events since the snapshot issue time) for authd IPC. It never
// returns the stats secret; if the aggregate cannot be represented it sets
// Overflow so authd fails closed.
func (w *AccountingWAL) LocalState(instanceID string, since time.Time, now time.Time, maxDeltas int) agentproto.LocalAccountingStateResponse {
	w.mu.Lock()
	defer w.mu.Unlock()
	if maxDeltas <= 0 || maxDeltas > 4096 {
		maxDeltas = 4096
	}
	resp := agentproto.LocalAccountingStateResponse{
		InstanceID: instanceID, GeneratedAt: now.UTC(), Pending: len(w.state.PendingEvents),
	}
	type key struct {
		userID      string
		instanceID  string
		windowStart time.Time
		pending     bool
	}
	type agg struct {
		delta agentproto.LocalUsageDelta
		acked *time.Time
	}
	aggs := map[key]*agg{}
	add := func(ev AccountingWALEvent, pending bool, ackedAt *time.Time) {
		if instanceID != "" && ev.InstanceID != instanceID {
			return
		}
		ws := ev.WindowStart.UTC().Truncate(time.Hour)
		k := key{userID: ev.UserID, instanceID: ev.InstanceID, windowStart: ws, pending: pending}
		a, ok := aggs[k]
		if !ok {
			a = &agg{delta: agentproto.LocalUsageDelta{
				UserID: ev.UserID, InstanceID: ev.InstanceID, WindowStart: ws, Pending: pending, AckedAt: ackedAt,
			}}
			aggs[k] = a
		}
		tx, ok1 := domain.SafeAddBytes(a.delta.TxBytes, ev.TxBytes)
		rx, ok2 := domain.SafeAddBytes(a.delta.RxBytes, ev.RxBytes)
		if !ok1 || !ok2 {
			resp.Overflow = true
			return
		}
		a.delta.TxBytes, a.delta.RxBytes = tx, rx
		if ev.CapturedAt.After(a.delta.LastEventAt) {
			a.delta.LastEventAt = ev.CapturedAt.UTC()
		}
		if ackedAt != nil && (a.acked == nil || ackedAt.After(*a.acked)) {
			t := *ackedAt
			a.acked = &t
			a.delta.AckedAt = &t
		}
	}
	for _, ev := range w.state.PendingEvents {
		add(ev, true, nil)
	}
	for i, ev := range w.state.RecentAcked {
		var at time.Time
		if i < len(w.state.RecentAckedAt) {
			at = w.state.RecentAckedAt[i]
		}
		if !since.IsZero() && !at.IsZero() && at.Before(since) {
			continue
		}
		atCopy := at
		add(ev, false, &atCopy)
	}
	keys := make([]key, 0, len(aggs))
	for k := range aggs {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].userID != keys[j].userID {
			return keys[i].userID < keys[j].userID
		}
		if keys[i].windowStart != keys[j].windowStart {
			return keys[i].windowStart.Before(keys[j].windowStart)
		}
		if keys[i].pending != keys[j].pending {
			return keys[i].pending
		}
		return keys[i].instanceID < keys[j].instanceID
	})
	if len(keys) > maxDeltas {
		resp.Overflow = true
		keys = keys[:maxDeltas]
	}
	for _, k := range keys {
		a := aggs[k]
		if a.acked != nil && !a.acked.IsZero() {
			t := *a.acked
			a.delta.AckedAt = &t
		}
		resp.Deltas = append(resp.Deltas, a.delta)
	}
	for _, gap := range w.state.PendingGaps {
		if gap.Kind == "wal_corrupt" || gap.Kind == "wal_overflow" {
			resp.Overflow = true
			break
		}
	}
	return resp
}

// PendingGapKinds returns kinds for tests/diagnostics.
func (w *AccountingWAL) PendingGapKinds() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]string, 0, len(w.state.PendingGaps))
	for _, gap := range w.state.PendingGaps {
		out = append(out, gap.Kind)
	}
	return out
}

// Cursor returns a copy of one durable cursor for tests.
func (w *AccountingWAL) Cursor(instanceID, userID string) AccountingCursor {
	w.mu.Lock()
	defer w.mu.Unlock()
	if users := w.state.Cursors[instanceID]; users != nil {
		return users[userID]
	}
	return AccountingCursor{}
}
