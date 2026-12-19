#!/usr/bin/env python3
"""WP5 accounting validation PoC (isolated, SQLite WAL). Not production code."""
import hashlib
import json
import os
import sqlite3
import subprocess
import sys
import tempfile
import threading
import time

SCHEMA = """
CREATE TABLE IF NOT EXISTS agent_cursors(
  agent_id TEXT NOT NULL, user_id TEXT NOT NULL,
  last_tx INTEGER NOT NULL, last_rx INTEGER NOT NULL, last_seq INTEGER,
  updated_at TEXT NOT NULL, PRIMARY KEY(agent_id, user_id));
CREATE TABLE IF NOT EXISTS traffic_usage_events(
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  agent_id TEXT NOT NULL, agent_sequence INTEGER NOT NULL, event_id TEXT NOT NULL,
  user_id TEXT NOT NULL, tx_bytes INTEGER NOT NULL CHECK(tx_bytes >= 0),
  rx_bytes INTEGER NOT NULL CHECK(rx_bytes >= 0), counter_reset INTEGER NOT NULL DEFAULT 0,
  window_start TEXT NOT NULL, window_end TEXT NOT NULL, received_at TEXT NOT NULL,
  payload_hash TEXT NOT NULL,
  UNIQUE(agent_id, agent_sequence), UNIQUE(agent_id, event_id));
CREATE TABLE IF NOT EXISTS traffic_usage_buckets(
  user_id TEXT NOT NULL, bucket_start TEXT NOT NULL,
  tx_bytes INTEGER NOT NULL DEFAULT 0, rx_bytes INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY(user_id, bucket_start));
CREATE TABLE IF NOT EXISTS accounting_gaps(
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  agent_id TEXT NOT NULL, user_id TEXT NOT NULL, kind TEXT NOT NULL,
  detail TEXT NOT NULL, detected_at TEXT NOT NULL,
  UNIQUE(agent_id, user_id, kind, detail));
"""


def connect(path):
    con = sqlite3.connect(path, timeout=15, isolation_level=None)
    con.row_factory = sqlite3.Row
    con.execute("PRAGMA busy_timeout=15000")
    con.execute("PRAGMA journal_mode=WAL")
    con.execute("PRAGMA synchronous=FULL")
    con.execute("PRAGMA foreign_keys=ON")
    return con


def init(path):
    con = connect(path)
    con.executescript(SCHEMA)
    return con


def account(con, agent, user, tx, rx, event_id, seq, ts, window=None):
    """Apply one cumulative counter sample transactionally.

    Returns dict with outcome: applied | duplicate | conflict | gap.
    Never invents bytes for a gap or reset; reset counts only post-reset observed bytes.
    """
    window = window or ts
    for attempt in range(20):
        try:
            con.execute("BEGIN IMMEDIATE")
            payload_hash = hashlib.sha256(("%s|%d|%d|%s|%s" % (user, tx, rx, window, ts)).encode()).hexdigest()
            existing = con.execute("SELECT * FROM traffic_usage_events WHERE agent_id=? AND event_id=?", (agent, event_id)).fetchone()
            if existing is not None:
                con.execute("ROLLBACK")
                if existing["payload_hash"] == payload_hash:
                    return {"outcome": "duplicate"}
                return {"outcome": "conflict", "detail": "same event_id with different payload"}
            seq_row = con.execute("SELECT id, event_id FROM traffic_usage_events WHERE agent_id=? AND agent_sequence=?", (agent, seq)).fetchone()
            if seq_row is not None:
                con.execute("ROLLBACK")
                return {"outcome": "conflict", "detail": "same agent_sequence already used by another event_id"}
            cur = con.execute("SELECT * FROM agent_cursors WHERE agent_id=? AND user_id=?", (agent, user)).fetchone()
            gaps = []
            outcome = "applied"
            reset = 0
            if cur is None:
                base_tx = base_rx = 0
                last_seq = None
                if tx != 0 or rx != 0:
                    outcome = "gap_initial_nonzero"
                    gaps.append(("initial_nonzero_counter", "tx=%d,rx=%d not charged without cursor" % (tx, rx)))
            else:
                base_tx, base_rx, last_seq = cur["last_tx"], cur["last_rx"], cur["last_seq"]
                if tx < base_tx:
                    reset = 1
                    dtx = tx
                    gaps.append(("counter_reset", "tx %d -> %d: counted post-reset %d" % (base_tx, tx, tx)))
                else:
                    dtx = tx - base_tx
                if rx < base_rx:
                    reset = 1
                    drx = rx
                    gaps.append(("counter_reset", "rx %d -> %d: counted post-reset %d" % (base_rx, rx, rx)))
                else:
                    drx = rx - base_rx
            # compute deltas for the cursor-present path
            if cur is not None:
                dtx = tx if tx < base_tx else tx - base_tx
                drx = rx if rx < base_rx else rx - base_rx
                if last_seq is not None and seq > last_seq + 1:
                    missing = seq - last_seq - 1
                    gaps.append(("sequence_gap", "missing %d event(s) in (%d,%d)" % (missing, last_seq, seq)))
                    outcome = "gap_sequence"
            else:
                dtx = drx = 0
            con.execute("INSERT INTO traffic_usage_events(agent_id,agent_sequence,event_id,user_id,tx_bytes,rx_bytes,counter_reset,window_start,window_end,received_at,payload_hash) VALUES(?,?,?,?,?,?,?,?,?,?,?)",
                        (agent, seq, event_id, user, dtx, drx, reset, window, window, ts, payload_hash))
            con.execute("INSERT INTO agent_cursors(agent_id,user_id,last_tx,last_rx,last_seq,updated_at) VALUES(?,?,?,?,?,?) "
                        "ON CONFLICT(agent_id,user_id) DO UPDATE SET last_tx=excluded.last_tx,last_rx=excluded.last_rx,"
                        "last_seq=CASE WHEN agent_cursors.last_seq IS NULL OR excluded.last_seq > agent_cursors.last_seq THEN excluded.last_seq ELSE agent_cursors.last_seq END, updated_at=excluded.updated_at",
                        (agent, user, tx, rx, seq, ts))
            if dtx or drx:
                con.execute("INSERT INTO traffic_usage_buckets(user_id,bucket_start,tx_bytes,rx_bytes) VALUES(?,?,?,?) "
                            "ON CONFLICT(user_id,bucket_start) DO UPDATE SET tx_bytes=tx_bytes+excluded.tx_bytes, rx_bytes=rx_bytes+excluded.rx_bytes",
                            (user, window[:10], dtx, drx))
            for kind, detail in gaps:
                con.execute("INSERT OR IGNORE INTO accounting_gaps(agent_id,user_id,kind,detail,detected_at) VALUES(?,?,?,?,?)",
                            (agent, user, kind, detail, ts))
            con.execute("COMMIT")
            return {"outcome": outcome, "delta_tx": dtx, "delta_rx": drx, "counter_reset": bool(reset), "gaps": gaps}
        except sqlite3.OperationalError as exc:
            try:
                con.execute("ROLLBACK")
            except Exception:
                pass
            if "locked" in str(exc).lower() or "busy" in str(exc).lower():
                time.sleep(0.02 * (attempt + 1))
                continue
            raise
    raise RuntimeError("could not acquire SQLite write lock")


def ingest_event(con, agent, user, dtx, drx, event_id, seq, ts, reset=False, window=None):
    """CP-side idempotent ingest of an immutable Agent-generated delta event.

    Events may arrive out of order or be replayed; only unique event_id/sequence is applied.
    """
    window = window or ts
    for attempt in range(20):
        try:
            con.execute("BEGIN IMMEDIATE")
            payload_hash = hashlib.sha256(("%s|%d|%d|%s|%s" % (user, dtx, drx, window, ts)).encode()).hexdigest()
            existing = con.execute("SELECT * FROM traffic_usage_events WHERE agent_id=? AND event_id=?", (agent, event_id)).fetchone()
            if existing is not None:
                con.execute("ROLLBACK")
                if existing["payload_hash"] == payload_hash:
                    return {"outcome": "duplicate"}
                return {"outcome": "conflict", "detail": "same event_id with different payload"}
            seq_row = con.execute("SELECT id, event_id FROM traffic_usage_events WHERE agent_id=? AND agent_sequence=?", (agent, seq)).fetchone()
            if seq_row is not None:
                con.execute("ROLLBACK")
                return {"outcome": "conflict", "detail": "same agent_sequence already used by another event_id"}
            max_seq_row = con.execute("SELECT MAX(agent_sequence) m FROM traffic_usage_events WHERE agent_id=?", (agent,)).fetchone()
            max_seq = max_seq_row["m"]
            gaps = []
            outcome = "applied"
            if max_seq is not None and seq > max_seq + 1:
                gaps.append(("sequence_gap", "missing %d event(s) in (%d,%d)" % (seq - max_seq - 1, max_seq, seq)))
                outcome = "gap_sequence"
            con.execute("INSERT INTO traffic_usage_events(agent_id,agent_sequence,event_id,user_id,tx_bytes,rx_bytes,counter_reset,window_start,window_end,received_at,payload_hash) VALUES(?,?,?,?,?,?,?,?,?,?,?)",
                        (agent, seq, event_id, user, dtx, drx, 1 if reset else 0, window, window, ts, payload_hash))
            if dtx or drx:
                con.execute("INSERT INTO traffic_usage_buckets(user_id,bucket_start,tx_bytes,rx_bytes) VALUES(?,?,?,?) "
                            "ON CONFLICT(user_id,bucket_start) DO UPDATE SET tx_bytes=tx_bytes+excluded.tx_bytes, rx_bytes=rx_bytes+excluded.rx_bytes",
                            (user, window[:10], dtx, drx))
            for kind, detail in gaps:
                con.execute("INSERT OR IGNORE INTO accounting_gaps(agent_id,user_id,kind,detail,detected_at) VALUES(?,?,?,?,?)",
                            (agent, user, kind, detail, ts))
            con.execute("COMMIT")
            return {"outcome": outcome, "delta_tx": dtx, "delta_rx": drx, "counter_reset": bool(reset), "gaps": gaps}
        except sqlite3.OperationalError as exc:
            try:
                con.execute("ROLLBACK")
            except Exception:
                pass
            if "locked" in str(exc).lower() or "busy" in str(exc).lower():
                time.sleep(0.02 * (attempt + 1))
                continue
            raise
    raise RuntimeError("could not acquire SQLite write lock")


def totals(con, user):
    row = con.execute("SELECT COALESCE(SUM(tx_bytes),0) t, COALESCE(SUM(rx_bytes),0) r, COUNT(*) n FROM traffic_usage_events WHERE user_id=?", (user,)).fetchone()
    brow = con.execute("SELECT COALESCE(SUM(tx_bytes),0) t, COALESCE(SUM(rx_bytes),0) r FROM traffic_usage_buckets WHERE user_id=?", (user,)).fetchone()
    return {"events_tx": row["t"], "events_rx": row["r"], "event_count": row["n"], "bucket_tx": brow["t"], "bucket_rx": brow["r"]}


def main(out):
    d = tempfile.mkdtemp(prefix="h2mp-wp5-")
    db = os.path.join(d, "cp.sqlite")
    con = init(db)
    res = {"temp_dir": d, "sqlite_version": sqlite3.sqlite_version, "journal_mode": con.execute("PRAGMA journal_mode").fetchone()[0],
           "synchronous": con.execute("PRAGMA synchronous").fetchone()[0], "tests": {}}

    # 1. cumulative no-clear deltas (seed zero baseline cursor as an Agent would at first sample)
    con.execute("INSERT INTO agent_cursors(agent_id,user_id,last_tx,last_rx,last_seq,updated_at) VALUES('agent-a','u1',0,0,0,'2026-12-19T10:00:00Z')")
    r = []
    for i, (tx, rx) in enumerate([(100, 200), (180, 260), (180, 300)], 1):
        r.append(account(con, "agent-a", "u1", tx, rx, "evt-a-%d" % i, i, "2026-12-19T10:0%d:00Z" % i))
    res["tests"]["cumulative_deltas"] = {"steps": r, "totals": totals(con, "u1"),
                                          "expected": {"events_tx": 180, "events_rx": 300, "bucket_tx": 180, "bucket_rx": 300}}

    # 2. duplicate and conflicting event IDs
    dup = account(con, "agent-a", "u1", 180, 300, "evt-a-3", 3, "2026-12-19T10:03:00Z")
    conflict = account(con, "agent-a", "u1", 999, 300, "evt-a-3", 4, "2026-12-19T10:04:00Z")
    seq_conflict = account(con, "agent-a", "u1", 181, 301, "evt-a-other", 3, "2026-12-19T10:05:00Z")
    res["tests"]["dedupe_and_conflict"] = {"duplicate": dup, "conflicting_event_id": conflict, "reused_sequence": seq_conflict, "totals": totals(con, "u1")}

    # 3. counter reset (both directions)
    reset1 = account(con, "agent-a", "u1", 30, 40, "evt-a-4", 4, "2026-12-19T10:06:00Z")
    after = account(con, "agent-a", "u1", 50, 60, "evt-a-5", 5, "2026-12-19T10:07:00Z")
    res["tests"]["counter_reset"] = {"reset_sample": reset1, "next_sample": after, "totals": totals(con, "u1"),
                                      "expected_after": {"events_tx": 180 + 30 + 20, "events_rx": 300 + 40 + 20}}

    # 4. sequence gap marker (missing event 6)
    gap = account(con, "agent-a", "u1", 70, 80, "evt-a-7", 7, "2026-12-19T10:09:00Z")
    gaps = [dict(x) for x in con.execute("SELECT kind, detail FROM accounting_gaps WHERE user_id='u1' ORDER BY id").fetchall()]
    res["tests"]["missing_data_gap"] = {"sample": gap, "gaps": gaps, "totals": totals(con, "u1"),
                                         "note": "gap creates a marker; no bytes are invented for missing sequence"}

    # 5. first sample with no cursor and non-zero counter is not silently charged
    first = account(con, "agent-b", "u2", 500, 700, "evt-b-1", 1, "2026-12-19T10:10:00Z")
    second = account(con, "agent-b", "u2", 550, 760, "evt-b-2", 2, "2026-12-19T10:11:00Z")
    res["tests"]["missing_cursor_nonzero"] = {"first": first, "second": second, "totals": totals(con, "u2")}

    # 6. concurrent duplicate submissions (8 threads, same event)
    con.execute("INSERT INTO agent_cursors(agent_id,user_id,last_tx,last_rx,last_seq,updated_at) VALUES('agent-c','u3',0,0,0,'2026-12-19T11:00:00Z')")
    dup_threads_res = []
    lock = threading.Lock()
    def worker_same(i):
        c = connect(db)
        try:
            rr = account(c, "agent-c", "u3", 123, 456, "same-evt-1", 1, "2026-12-19T11:00:00Z")
        finally:
            c.close()
        with lock:
            dup_threads_res.append(rr["outcome"])
    ts = [threading.Thread(target=worker_same, args=(i,)) for i in range(8)]
    [t.start() for t in ts]; [t.join() for t in ts]
    res["tests"]["concurrent_duplicate_same_event"] = {"outcomes": sorted(dup_threads_res), "applied": dup_threads_res.count("applied"),
                                                        "duplicate": dup_threads_res.count("duplicate"), "totals": totals(con, "u3")}

    # 7. concurrent writers across users with lock contention (sequence is unique per agent)
    errs = []
    for i in range(8):
        con.execute("INSERT INTO agent_cursors(agent_id,user_id,last_tx,last_rx,last_seq,updated_at) VALUES(?,?,0,0,0,'2026-12-19T12:00:00Z')", ("agent-d-%d" % i, "cu%d" % i))
    def worker_user(user_idx):
        c = connect(db)
        try:
            user = "cu%d" % user_idx
            agent = "agent-d-%d" % user_idx
            for j in range(1, 11):
                rr = account(c, agent, user, j * 10, j * 20, "evt-%s-%d" % (user, j), j, "2026-12-19T12:00:%02dZ" % j)
                if rr["outcome"] != "applied":
                    with lock: errs.append((user, j, rr))
        except Exception as exc:
            with lock: errs.append((user_idx, str(exc)))
        finally:
            c.close()
    ts = [threading.Thread(target=worker_user, args=(i,)) for i in range(8)]
    [t.start() for t in ts]; [t.join() for t in ts]
    per_user = {("cu%d" % i): totals(con, "cu%d" % i) for i in range(8)}
    res["tests"]["concurrent_writers"] = {"errors": errs, "per_user": per_user,
                                           "expected_each": {"events_tx": 100, "events_rx": 200, "event_count": 10}}

    # 8. agent WAL persistence + delayed delivery / replay (separate agent-local SQLite)
    agent_wal = os.path.join(d, "agent_wal.sqlite")
    acon = connect(agent_wal)
    acon.executescript("""
    CREATE TABLE outbox(seq INTEGER PRIMARY KEY, event_id TEXT UNIQUE NOT NULL, user_id TEXT NOT NULL,
      delta_tx INTEGER NOT NULL, delta_rx INTEGER NOT NULL, cumulative_tx INTEGER NOT NULL, cumulative_rx INTEGER NOT NULL,
      counter_reset INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, state TEXT NOT NULL DEFAULT 'pending');
    CREATE TABLE agent_cursor(user_id TEXT PRIMARY KEY, last_tx INTEGER NOT NULL, last_rx INTEGER NOT NULL, next_seq INTEGER NOT NULL);
    """)
    acon.execute("INSERT INTO agent_cursor VALUES('u4',0,0,1)")
    # agent polls cumulative counters and atomically records immutable delta events in its local WAL
    samples = [(0, 0), (100, 200), (150, 250), (150, 250), (400, 500)]
    for tx, rx in samples:
        acon.execute("BEGIN IMMEDIATE")
        cur = acon.execute("SELECT * FROM agent_cursor WHERE user_id='u4'").fetchone()
        reset = 1 if (tx < cur["last_tx"] or rx < cur["last_rx"]) else 0
        dtx = tx if tx < cur["last_tx"] else tx - cur["last_tx"]
        drx = rx if rx < cur["last_rx"] else rx - cur["last_rx"]
        seq = cur["next_seq"]; eid = "agent-wal-u4-%d" % seq
        acon.execute("INSERT INTO outbox(seq,event_id,user_id,delta_tx,delta_rx,cumulative_tx,cumulative_rx,counter_reset,created_at) VALUES(?,?,?,?,?,?,?,?,?)",
                     (seq, eid, "u4", dtx, drx, tx, rx, reset, "2026-12-19T13:00:%02dZ" % seq))
        acon.execute("UPDATE agent_cursor SET last_tx=?,last_rx=?,next_seq=? WHERE user_id='u4'", (tx, rx, seq + 1))
        acon.execute("COMMIT")
    # simulate agent process death after WAL writes and reopen
    del acon
    acon2 = connect(agent_wal)
    pending = [dict(x) for x in acon2.execute("SELECT * FROM outbox ORDER BY seq").fetchall()]
    # delayed/out-of-order delivery: seq 2, then 1, then 4,5, then 3 (seq 4 creates a gap marker before 3 arrives), then full replay
    delivery_order = [2, 1, 4, 5, 3]
    ship = []
    for s in delivery_order:
        row = next(x for x in pending if x["seq"] == s)
        rr = ingest_event(con, "agent-e", "u4", row["delta_tx"], row["delta_rx"], row["event_id"], s, row["created_at"], bool(row["counter_reset"]), window="2026-12-19T13:00:00Z")
        ship.append({"seq": s, "result": rr})
    replay = []
    for row in pending:
        replay.append({"seq": row["seq"], "result": ingest_event(con, "agent-e", "u4", row["delta_tx"], row["delta_rx"], row["event_id"], row["seq"], row["created_at"], bool(row["counter_reset"]), window="2026-12-19T13:00:00Z")})
    # conflicting replay of seq 2 (same event_id, different payload)
    bad = ingest_event(con, "agent-e", "u4", 999, 999, "agent-wal-u4-2", 99, "2026-12-19T13:10:00Z", window="2026-12-19T13:00:00Z")
    cp_gaps = [dict(x) for x in con.execute("SELECT kind, detail FROM accounting_gaps WHERE agent_id='agent-e'").fetchall()]
    acon2.close()
    res["tests"]["agent_wal_delayed_out_of_order_and_replay"] = {
        "pending_at_start": pending, "ship_order": [2, 1, 4, 5, 3], "ship": ship, "replay_outcomes": [x["result"]["outcome"] for x in replay],
        "conflicting_replay": bad, "cp_gap_markers": cp_gaps, "totals": totals(con, "u4"),
        "expected": {"events_tx": 400, "events_rx": 500, "bucket_tx": 400, "bucket_rx": 500},
        "note": "out-of-order arrival is safe because immutable deltas are generated at capture time; late seq 3 resolves the missing data but the gap marker remains as audit evidence",
    }

    # 9. WAL crash recovery: child commits and os._exit without closing connection
    child_code = r'''
import sqlite3, os, sys
db = sys.argv[1]
c = sqlite3.connect(db, timeout=15, isolation_level=None)
c.execute("PRAGMA busy_timeout=15000"); c.execute("PRAGMA journal_mode=WAL"); c.execute("PRAGMA synchronous=FULL")
c.execute("BEGIN IMMEDIATE")
c.execute("INSERT INTO traffic_usage_events(agent_id,agent_sequence,event_id,user_id,tx_bytes,rx_bytes,counter_reset,window_start,window_end,received_at,payload_hash) VALUES('agent-crash',1,'crash-evt-1','u-crash',77,88,0,'2026-12-19T14:00:00Z','2026-12-19T14:00:00Z','2026-12-19T14:00:00Z','crash-test-hash')")
c.execute("INSERT INTO traffic_usage_buckets(user_id,bucket_start,tx_bytes,rx_bytes) VALUES('u-crash','2026-12-19',77,88)")
c.execute("COMMIT")
os._exit(0)
'''
    cp = subprocess.run([sys.executable, "-c", child_code, db], capture_output=True, text=True, timeout=30)
    # open new connection and verify
    con2 = connect(db)
    crash_row = dict(con2.execute("SELECT * FROM traffic_usage_events WHERE event_id='crash-evt-1'").fetchone() or {})
    # check integrity
    integrity = con2.execute("PRAGMA integrity_check").fetchone()[0]
    # WAL checkpoint + backup consistency
    bak = os.path.join(d, "backup.sqlite")
    bcon = sqlite3.connect(bak)
    con2.backup(bcon)
    bcon.close()
    con2.close()
    con3 = connect(bak)
    bak_totals = totals(con3, "u-crash")
    con3.close()
    res["tests"]["wal_crash_recovery_and_backup"] = {
        "child_rc": cp.returncode, "row_present_after_unclean_exit": crash_row, "integrity_check": integrity,
        "backup_copy_totals": bak_totals, "sqlite_sequence": None,
    }

    con.close()
    os.makedirs(os.path.dirname(out), exist_ok=True)
    with open(out, "w", encoding="utf-8") as f:
        json.dump(res, f, indent=2)
    print(json.dumps(res, indent=2)[:8000])


if __name__ == "__main__":
    main(sys.argv[1] if len(sys.argv) > 1 else "wp5_results.json")
