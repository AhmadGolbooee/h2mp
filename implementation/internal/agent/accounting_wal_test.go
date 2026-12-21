package agent

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/core"
)

func testWAL(t *testing.T, maxEvents, maxBytes, maxGaps int) (*AccountingWAL, string) {
	t.Helper()
	dir := t.TempDir()
	wal, err := OpenAccountingWAL(dir, maxEvents, maxBytes, maxGaps, nil)
	if err != nil {
		t.Fatalf("open wal: %v", err)
	}
	return wal, dir
}

func TestAccountingWALDeltasResetReplayAndPersistence(t *testing.T) {
	wal, dir := testWAL(t, 100, 1<<20, 100)
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	inst := "01900000-0000-7000-8000-000000000001"
	user := "01900000-0000-7000-8000-000000000002"
	// First zero baseline creates no event/gap.
	if events, gaps, err := wal.ApplyObservation(inst, map[string]core.TrafficEntry{user: {Tx: 0, Rx: 0}}, nil, time.Time{}, now); err != nil || events != 0 || gaps != 0 {
		t.Fatalf("zero baseline events=%d gaps=%d err=%v", events, gaps, err)
	}
	samples := []struct {
		tx, rx   uint64
		dtx, drx int64
		reset    bool
	}{
		{100, 200, 100, 200, false},
		{180, 260, 80, 60, false},
		{180, 300, 0, 40, false},
		{30, 40, 30, 40, true}, // reset: count post-reset, never subtract
		{50, 60, 20, 20, false},
	}
	for i, s := range samples {
		events, gaps, err := wal.ApplyObservation(inst, map[string]core.TrafficEntry{user: {Tx: s.tx, Rx: s.rx}}, nil, time.Time{}, now.Add(time.Duration(i+1)*time.Second))
		if err != nil || events != 1 || gaps != 0 {
			t.Fatalf("sample %d events=%d gaps=%d err=%v", i, events, gaps, err)
		}
	}
	batch := wal.UploadBatch(agentproto.MaxUsageEvents, agentproto.MaxUsageGaps)
	if len(batch.Events) != 5 {
		t.Fatalf("pending events=%d want 5", len(batch.Events))
	}
	var sumTx, sumRx int64
	for i, ev := range batch.Events {
		if ev.AgentSequence != int64(i+1) {
			t.Fatalf("event %d sequence=%d", i, ev.AgentSequence)
		}
		if ev.TxBytes != samples[i].dtx || ev.RxBytes != samples[i].drx || ev.CounterReset != samples[i].reset {
			t.Fatalf("event %d=%+v want dtx=%d drx=%d reset=%v", i, ev, samples[i].dtx, samples[i].drx, samples[i].reset)
		}
		sumTx += ev.TxBytes
		sumRx += ev.RxBytes
	}
	if sumTx != 230 || sumRx != 360 {
		t.Fatalf("totals=%d/%d want 230/360", sumTx, sumRx)
	}
	// Reopen before ack: pending events survive crash/restart.
	wal2, err := OpenAccountingWAL(dir, 100, 1<<20, 100, nil)
	if err != nil {
		t.Fatal(err)
	}
	if wal2.PendingEvents() != 5 || wal2.Cursor(inst, user).Tx != 50 {
		t.Fatalf("reopened pending=%d cursor=%+v", wal2.PendingEvents(), wal2.Cursor(inst, user))
	}
	// Ack all applied events and verify idempotent replay ack.
	resp := agentproto.UsageUploadResponse{Results: make([]agentproto.UsageEventResult, 0, len(batch.Events))}
	for _, ev := range batch.Events {
		resp.Results = append(resp.Results, agentproto.UsageEventResult{EventID: ev.EventID, Outcome: "applied"})
	}
	if err := wal2.ApplyUploadAck(resp, now.Add(10*time.Second)); err != nil {
		t.Fatal(err)
	}
	if wal2.PendingEvents() != 0 {
		t.Fatalf("pending after ack=%d", wal2.PendingEvents())
	}
	if err := wal2.ApplyUploadAck(resp, now.Add(11*time.Second)); err != nil {
		t.Fatal(err)
	}
	local := wal2.LocalState(inst, now.Add(9*time.Second), now.Add(12*time.Second), 100)
	if local.Overflow {
		t.Fatalf("unexpected local overflow: %+v", local)
	}
	var gotTx, gotRx int64
	for _, d := range local.Deltas {
		gotTx += d.TxBytes
		gotRx += d.RxBytes
	}
	if gotTx != 230 || gotRx != 360 {
		t.Fatalf("local state totals=%d/%d want 230/360", gotTx, gotRx)
	}
	// Batch idempotence: duplicate same event in WAL would still be acked.
	wal3, err := OpenAccountingWAL(dir, 100, 1<<20, 100, nil)
	if err != nil || wal3.PendingEvents() != 0 {
		t.Fatalf("reopen after ack err=%v pending=%d", err, wal3.PendingEvents())
	}
}

func TestAccountingWALInitialNonzeroGapAndOverflowBackpressure(t *testing.T) {
	wal, _ := testWAL(t, 1, 1<<20, 1)
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	inst := "01900000-0000-7000-8000-000000000011"
	user := "01900000-0000-7000-8000-000000000012"
	// First-ever nonzero sample is not charged; explicit gap.
	if events, gaps, err := wal.ApplyObservation(inst, map[string]core.TrafficEntry{user: {Tx: 500, Rx: 700}}, nil, time.Time{}, now); err != nil || events != 0 || gaps != 1 {
		t.Fatalf("initial nonzero events=%d gaps=%d err=%v", events, gaps, err)
	}
	// Next delta fills the single event slot.
	if events, gaps, err := wal.ApplyObservation(inst, map[string]core.TrafficEntry{user: {Tx: 550, Rx: 760}}, nil, time.Time{}, now.Add(time.Second)); err != nil || events != 1 || gaps != 0 {
		t.Fatalf("delta events=%d gaps=%d err=%v", events, gaps, err)
	}
	// Next delta cannot persist an event: one gap slot already used by initial
	// gap, so WAL backpressure leaves cursor unchanged (no invented/zero bytes).
	cursorBefore := wal.Cursor(inst, user)
	if events, gaps, err := wal.ApplyObservation(inst, map[string]core.TrafficEntry{user: {Tx: 600, Rx: 800}}, nil, time.Time{}, now.Add(2*time.Second)); err == nil || events != 0 || gaps != 0 {
		t.Fatalf("expected backpressure events=%d gaps=%d err=%v", events, gaps, err)
	}
	cursorAfter := wal.Cursor(inst, user)
	if cursorAfter.Tx != cursorBefore.Tx || cursorAfter.Rx != cursorBefore.Rx {
		t.Fatalf("cursor advanced under backpressure: before=%+v after=%+v", cursorBefore, cursorAfter)
	}
	// Ack gap to free gap slot, then delta becomes explicit wal_overflow gap and
	// advances cursor without charging bytes.
	batch := wal.UploadBatch(agentproto.MaxUsageEvents, agentproto.MaxUsageGaps)
	if len(batch.Gaps) != 1 || batch.Gaps[0].Kind != "initial_nonzero_counter" {
		t.Fatalf("batch gaps=%+v", batch.Gaps)
	}
	if err := wal.ApplyUploadAck(agentproto.UsageUploadResponse{AcceptedGapIDs: []string{batch.Gaps[0].GapID}}, now.Add(3*time.Second)); err != nil {
		t.Fatal(err)
	}
	events, gaps, err := wal.ApplyObservation(inst, map[string]core.TrafficEntry{user: {Tx: 600, Rx: 800}}, nil, time.Time{}, now.Add(4*time.Second))
	if err != nil || events != 0 || gaps != 1 {
		t.Fatalf("overflow gap events=%d gaps=%d err=%v", events, gaps, err)
	}
	kinds := wal.PendingGapKinds()
	if len(kinds) != 1 || kinds[0] != "wal_overflow" {
		t.Fatalf("gap kinds=%v", kinds)
	}
}

func TestAccountingWALCorruptQuarantinePreservesEvidence(t *testing.T) {
	_, dir := testWAL(t, 10, 1<<20, 10)
	path := filepath.Join(dir, "accounting", "wal.json")
	if err := os.WriteFile(path, []byte("{not-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	wal, err := OpenAccountingWAL(dir, 10, 1<<20, 10, nil)
	if err != nil {
		t.Fatalf("open corrupt: %v", err)
	}
	if !wal.Corrupt() {
		t.Fatalf("corrupt flag not set")
	}
	kinds := wal.PendingGapKinds()
	if len(kinds) != 1 || kinds[0] != "wal_corrupt" {
		t.Fatalf("kinds=%v", kinds)
	}
	local := wal.LocalState("01900000-0000-7000-8000-000000000001", time.Time{}, time.Now(), 100)
	if !local.Overflow {
		t.Fatalf("corrupt WAL must report local overflow/fail-closed state")
	}
	matches, _ := filepath.Glob(path + ".corrupt.*")
	if len(matches) != 1 {
		t.Fatalf("quarantine files=%v", matches)
	}
}
