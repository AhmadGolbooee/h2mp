#!/usr/bin/env python3
"""WP7 SQLite WAL validation PoC against a subset of the H2MP data model."""
import hashlib
import json
import os
import shutil
import sqlite3
import sys
import tempfile
import threading
import time

MIGRATIONS = [
    (1, """
CREATE TABLE tenants(id TEXT PRIMARY KEY, slug TEXT UNIQUE NOT NULL, created_at TEXT NOT NULL);
CREATE TABLE servers(id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE, name TEXT NOT NULL);
CREATE TABLE traffic_usage_events(
  id INTEGER PRIMARY KEY AUTOINCREMENT, tenant_id TEXT NOT NULL, user_id TEXT NOT NULL, instance_id TEXT NOT NULL,
  server_id TEXT NOT NULL, agent_id TEXT NOT NULL, agent_sequence INTEGER NOT NULL, event_id TEXT NOT NULL,
  tx_bytes INTEGER NOT NULL CHECK(tx_bytes >= 0), rx_bytes INTEGER NOT NULL CHECK(rx_bytes >= 0),
  counter_reset INTEGER NOT NULL DEFAULT 0, window_start TEXT NOT NULL, window_end TEXT NOT NULL, received_at TEXT NOT NULL,
  UNIQUE(agent_id, agent_sequence), UNIQUE(agent_id, event_id));
CREATE TABLE traffic_usage_buckets(
  tenant_id TEXT NOT NULL, user_id TEXT NOT NULL, instance_id TEXT NOT NULL, bucket_start TEXT NOT NULL,
  granularity TEXT NOT NULL, tx_bytes INTEGER NOT NULL DEFAULT 0 CHECK(tx_bytes >= 0),
  rx_bytes INTEGER NOT NULL DEFAULT 0 CHECK(rx_bytes >= 0), updated_at TEXT NOT NULL,
  PRIMARY KEY(tenant_id,user_id,instance_id,bucket_start,granularity));
CREATE TABLE operation_tasks(
  id INTEGER PRIMARY KEY AUTOINCREMENT, tenant_id TEXT NOT NULL, type TEXT NOT NULL, target_type TEXT NOT NULL,
  target_id TEXT NOT NULL, idempotency_key TEXT, status TEXT NOT NULL CHECK(status IN ('queued','leased','dispatched','running','succeeded','failed','cancelled')),
  lease_owner TEXT, lease_expires_at TEXT, attempt INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
  UNIQUE(tenant_id, idempotency_key));
CREATE UNIQUE INDEX one_active_task_per_target ON operation_tasks(target_type,target_id)
  WHERE status IN ('queued','leased','dispatched','running');
CREATE INDEX idx_tasks_claim ON operation_tasks(status, id);
"""),
    (2, """
ALTER TABLE servers ADD COLUMN status TEXT NOT NULL DEFAULT 'active';
CREATE INDEX idx_usage_events_user_time ON traffic_usage_events(tenant_id,user_id,received_at);
"""),
]


def sha(text):
    return hashlib.sha256(text.encode()).hexdigest()


def connect(path, timeout=5.0):
    con = sqlite3.connect(path, timeout=timeout, isolation_level=None)
    con.row_factory = sqlite3.Row
    con.execute("PRAGMA busy_timeout=%d" % int(timeout * 1000))
    con.execute("PRAGMA journal_mode=WAL")
    con.execute("PRAGMA synchronous=FULL")
    con.execute("PRAGMA foreign_keys=ON")
    return con


def migrate(con, target=2, apply=False):
    con.execute("CREATE TABLE IF NOT EXISTS schema_migrations(version INTEGER PRIMARY KEY, checksum TEXT NOT NULL, applied_at TEXT NOT NULL)")
    applied = {r["version"]: r["checksum"] for r in con.execute("SELECT version, checksum FROM schema_migrations")}
    # verify checksums of applied migrations
    for v, checksum in applied.items():
        known = dict((ver, sha(sql)) for ver, sql in MIGRATIONS).get(v)
        if known != checksum:
            raise RuntimeError("migration checksum mismatch for version %s" % v)
    if applied and max(applied) > target:
        raise RuntimeError("database schema version %d is newer than binary supports (%d)" % (max(applied), target))
    if not apply:
        return {"applied_versions": sorted(applied), "checksums_ok": True}
    for ver, sql in MIGRATIONS:
        if ver in applied or ver > target:
            continue
        con.execute("BEGIN IMMEDIATE")
        for stmt in [s.strip() for s in sql.split(";") if s.strip()]:
            con.execute(stmt)
        con.execute("INSERT INTO schema_migrations(version,checksum,applied_at) VALUES(?,?,?)", (ver, sha(sql), "2026-12-19T00:00:00Z"))
        con.execute("COMMIT")
    return {"applied_versions": [r["version"] for r in con.execute("SELECT version FROM schema_migrations ORDER BY version")]}


def seed(con):
    con.execute("INSERT OR IGNORE INTO tenants(id,slug,created_at) VALUES('t1','default','2026-12-19T00:00:00Z')")
    con.execute("INSERT OR IGNORE INTO servers(id,tenant_id,name) VALUES('s1','t1','node-1')")
    for i in range(20):
        con.execute("INSERT INTO operation_tasks(tenant_id,type,target_type,target_id,status,created_at,updated_at) VALUES('t1','config.apply','instance','i%d','queued','2026-12-19T00:00:00Z','2026-12-19T00:00:00Z')" % i)


def apply_usage(con, event_id, seq, user, tx, rx, bucket="2026-12-19T00:00:00Z"):
    """Atomic insert event + upsert bucket; duplicate event is a no-op."""
    con.execute("BEGIN IMMEDIATE")
    try:
        existing = con.execute("SELECT 1 FROM traffic_usage_events WHERE agent_id='a1' AND event_id=?", (event_id,)).fetchone()
        if existing:
            con.execute("ROLLBACK")
            return "duplicate"
        con.execute("INSERT INTO traffic_usage_events(tenant_id,user_id,instance_id,server_id,agent_id,agent_sequence,event_id,tx_bytes,rx_bytes,window_start,window_end,received_at) VALUES('t1',?,'i1','s1','a1',?,?,?,?,?,?,'2026-12-19T00:00:00Z')",
                    (user, seq, event_id, tx, rx, bucket, bucket))
        con.execute("INSERT INTO traffic_usage_buckets(tenant_id,user_id,instance_id,bucket_start,granularity,tx_bytes,rx_bytes,updated_at) VALUES('t1',?,'i1',?,'hour',?,?,'2026-12-19T00:00:00Z') "
                    "ON CONFLICT(tenant_id,user_id,instance_id,bucket_start,granularity) DO UPDATE SET tx_bytes=tx_bytes+excluded.tx_bytes, rx_bytes=rx_bytes+excluded.rx_bytes, updated_at=excluded.updated_at",
                    (user, bucket, tx, rx))
        con.execute("COMMIT")
        return "applied"
    except Exception:
        con.execute("ROLLBACK")
        raise


def claim_one(con, owner):
    """SQLite atomic claim (single-writer serialized by BEGIN IMMEDIATE)."""
    for _ in range(30):
        try:
            con.execute("BEGIN IMMEDIATE")
            row = con.execute("SELECT id FROM operation_tasks WHERE status='queued' ORDER BY id LIMIT 1").fetchone()
            if row is None:
                con.execute("COMMIT")
                return None
            cur = con.execute("UPDATE operation_tasks SET status='leased', lease_owner=?, lease_expires_at='2026-12-19T00:05:00Z', attempt=attempt+1, updated_at='2026-12-19T00:00:01Z' WHERE id=? AND status='queued'", (owner, row["id"]))
            con.execute("COMMIT")
            if cur.rowcount == 1:
                return row["id"]
        except sqlite3.OperationalError as exc:
            try:
                con.execute("ROLLBACK")
            except Exception:
                pass
            if "locked" in str(exc).lower() or "busy" in str(exc).lower():
                time.sleep(0.02)
                continue
            raise
    raise RuntimeError("claim contention exhausted retries")


def main(out):
    d = tempfile.mkdtemp(prefix="h2mp-wp7-sqlite-")
    db = os.path.join(d, "h2mp.sqlite")
    res = {"temp_dir": d, "sqlite_version": sqlite3.sqlite_version, "tests": {}}
    con = connect(db)
    res["tests"]["pragmas"] = {"journal_mode": con.execute("PRAGMA journal_mode").fetchone()[0],
                               "synchronous": con.execute("PRAGMA synchronous").fetchone()[0],
                               "foreign_keys": con.execute("PRAGMA foreign_keys").fetchone()[0],
                               "compile_options_subset": [r[0] for r in con.execute("PRAGMA compile_options") if "THREADSAFE" in r[0] or "FTS" in r[0] or "MAX_VARIABLE" in r[0]][:8]}

    # migrations v1 then v2 and checksum guard
    m1 = migrate(con, target=1, apply=True)
    seed(con)
    m2 = migrate(con, target=2, apply=True)
    rerun = migrate(con, target=2, apply=True)
    res["tests"]["migrations"] = {"v1": m1, "v2": m2, "rerun_noop": rerun,
                                   "server_columns": [r["name"] for r in con.execute("PRAGMA table_info(servers)")],
                                   "newer_schema_rejected": None}
    # simulate a binary that only knows target=1 opening a v2 database
    try:
        migrate(con, target=1, apply=False)
        res["tests"]["migrations"]["newer_schema_rejected"] = False
    except RuntimeError as exc:
        res["tests"]["migrations"]["newer_schema_rejected"] = str(exc)

    # transactional atomicity: event insert + bucket update roll back together on constraint failure
    before_events = con.execute("SELECT COUNT(*) FROM traffic_usage_events").fetchone()[0]
    try:
        con.execute("BEGIN IMMEDIATE")
        con.execute("INSERT INTO traffic_usage_events(tenant_id,user_id,instance_id,server_id,agent_id,agent_sequence,event_id,tx_bytes,rx_bytes,window_start,window_end,received_at) VALUES('t1','u1','i1','s1','a1',1,'rollback-evt',10,20,'w','w','now')")
        con.execute("INSERT INTO traffic_usage_buckets(tenant_id,user_id,instance_id,bucket_start,granularity,tx_bytes,rx_bytes,updated_at) VALUES('t1','u1','i1','w','hour',-5,0,'now')")
        con.execute("COMMIT")
    except sqlite3.IntegrityError as exc:
        con.execute("ROLLBACK")
        err = str(exc)
    after_events = con.execute("SELECT COUNT(*) FROM traffic_usage_events").fetchone()[0]
    res["tests"]["transaction_atomicity"] = {"constraint_error": err, "events_before": before_events, "events_after": after_events,
                                              "rolled_back": before_events == after_events}

    # constraints
    constraints = {}
    for name, sql in [
        ("negative_bytes", "INSERT INTO traffic_usage_events(tenant_id,user_id,instance_id,server_id,agent_id,agent_sequence,event_id,tx_bytes,rx_bytes,window_start,window_end,received_at) VALUES('t1','u1','i1','s1','a1',50,'neg',-1,0,'w','w','now')"),
        ("bad_status", "INSERT INTO operation_tasks(tenant_id,type,target_type,target_id,status,created_at,updated_at) VALUES('t1','x','instance','z','bogus','n','n')"),
        ("duplicate_active_task_same_target", "INSERT INTO operation_tasks(tenant_id,type,target_type,target_id,status,created_at,updated_at) VALUES('t1','x','instance','i0','queued','n','n')"),
        ("fk_missing_server", "INSERT INTO servers(id,tenant_id,name) VALUES('sx','no-tenant','x')"),
    ]:
        try:
            con.execute("BEGIN IMMEDIATE"); con.execute(sql); con.execute("COMMIT")
            constraints[name] = "UNEXPECTEDLY_ACCEPTED"
        except sqlite3.IntegrityError as exc:
            try: con.execute("ROLLBACK")
            except Exception: pass
            constraints[name] = "rejected: " + str(exc)
    res["tests"]["constraints"] = constraints

    # concurrent job claiming: 20 tasks, 8 workers, each task claimed once
    claims = []
    claim_lock = threading.Lock()
    def claim_worker(wid):
        c = connect(db, timeout=10)
        try:
            while True:
                tid = claim_one(c, "worker-%d" % wid)
                if tid is None:
                    break
                with claim_lock:
                    claims.append(tid)
        finally:
            c.close()
    ts = [threading.Thread(target=claim_worker, args=(i,)) for i in range(8)]
    [t.start() for t in ts]; [t.join() for t in ts]
    res["tests"]["concurrent_job_claim"] = {"claimed_count": len(claims), "unique_claimed": len(set(claims)),
                                             "expected": 20, "missing": sorted(set(range(1, 21)) - set(claims)),
                                             "duplicates": len(claims) - len(set(claims))}

    # lease expiry reclaim: simulate expired lease and atomic reclaim
    con.execute("UPDATE operation_tasks SET status='queued', lease_owner=NULL, lease_expires_at=NULL WHERE id=(SELECT MIN(id) FROM operation_tasks WHERE status='leased')")
    reclaimed = claim_one(con, "worker-reclaim")
    res["tests"]["lease_expiry_reclaim"] = {"reclaimed_task_id": reclaimed, "attempt": con.execute("SELECT attempt FROM operation_tasks WHERE id=?", (reclaimed,)).fetchone()[0]}

    # concurrent same event submissions: exactly one applied, bucket incremented once
    out_list = []
    def usage_worker(i):
        c = connect(db, timeout=10)
        try:
            r = apply_usage(c, "same-evt", 1, "u-conc", 111, 222)
            with claim_lock: out_list.append(r)
        finally:
            c.close()
    ts = [threading.Thread(target=usage_worker, args=(i,)) for i in range(8)]
    [t.start() for t in ts]; [t.join() for t in ts]
    ev = con.execute("SELECT COUNT(*) n, COALESCE(SUM(tx_bytes),0) tx, COALESCE(SUM(rx_bytes),0) rx FROM traffic_usage_events WHERE event_id='same-evt'").fetchone()
    bk = con.execute("SELECT tx_bytes, rx_bytes FROM traffic_usage_buckets WHERE user_id='u-conc'").fetchone()
    res["tests"]["concurrent_same_event"] = {"outcomes": sorted(out_list), "events": dict(ev), "bucket": dict(bk) if bk else None}

    # lock contention: writer holds lock, second writer waits then succeeds; short timeout fails
    c1 = connect(db, timeout=5)
    c1.execute("BEGIN IMMEDIATE")
    c1.execute("INSERT INTO tenants(id,slug,created_at) VALUES('t-lock','lock','now')")
    waited = {"ok": None, "ms": None}
    def second_writer():
        c2 = connect(db, timeout=3)
        t0 = time.time()
        try:
            c2.execute("BEGIN IMMEDIATE")
            c2.execute("INSERT INTO tenants(id,slug,created_at) VALUES('t-lock2','lock2','now')")
            c2.execute("COMMIT")
            waited["ok"] = True
        except Exception as exc:
            waited["ok"] = "error: " + str(exc)
        waited["ms"] = round((time.time() - t0) * 1000, 1)
        c2.close()
    th = threading.Thread(target=second_writer); th.start()
    time.sleep(0.8)
    c1.execute("COMMIT")
    th.join()
    # short-timeout failure
    c3 = connect(db, timeout=0.2)
    c1.execute("BEGIN IMMEDIATE")
    c1.execute("INSERT INTO tenants(id,slug,created_at) VALUES('t-lock3','lock3','now')")
    t0 = time.time()
    try:
        c3.execute("BEGIN IMMEDIATE")
        short = "unexpectedly acquired"
        c3.execute("ROLLBACK")
    except sqlite3.OperationalError as exc:
        short = str(exc)
    short_ms = round((time.time() - t0) * 1000, 1)
    c1.execute("COMMIT")
    res["tests"]["lock_contention"] = {"second_writer_after_0.8s_hold": waited, "short_timeout_result": short, "short_timeout_ms": short_ms}
    c1.close(); c3.close()

    # online backup consistency while another connection writes
    stop_flag = {"stop": False}
    writer_errors = []
    def background_writer():
        c = connect(db, timeout=10)
        i = 1000
        try:
            while not stop_flag["stop"]:
                try:
                    apply_usage(c, "bg-%d" % i, i, "u-bg", 1, 2)
                except Exception as exc:
                    writer_errors.append(str(exc))
                i += 1
                time.sleep(0.005)
        finally:
            c.close()
    wt = threading.Thread(target=background_writer); wt.start()
    time.sleep(0.15)
    bak = os.path.join(d, "online-backup.sqlite")
    bcon = sqlite3.connect(bak)
    con.backup(bcon)
    bcon.close()
    stop_flag["stop"] = True
    wt.join()
    b = connect(bak)
    integrity = b.execute("PRAGMA integrity_check").fetchone()[0]
    # logical consistency: bucket total equals sum of events per user
    mismatches = b.execute("""SELECT COUNT(*) FROM (
      SELECT e.user_id, SUM(e.tx_bytes) etx, SUM(e.rx_bytes) erx, b.tx_bytes btx, b.rx_bytes brx
      FROM traffic_usage_events e JOIN traffic_usage_buckets b ON b.user_id=e.user_id AND b.tenant_id=e.tenant_id
      GROUP BY e.user_id HAVING etx != btx OR erx != brx)""").fetchone()[0]
    backup_counts = {"events": b.execute("SELECT COUNT(*) FROM traffic_usage_events").fetchone()[0],
                     "buckets": b.execute("SELECT COUNT(*) FROM traffic_usage_buckets").fetchone()[0],
                     "integrity": integrity, "bucket_event_mismatches": mismatches}
    b.close()
    res["tests"]["online_backup_consistency"] = {"backup": backup_counts, "background_writer_errors": writer_errors[:3], "wal_mode_backup_api": True}

    # corruption detection on a copy of the backup
    corrupt = os.path.join(d, "corrupt.sqlite")
    shutil.copy2(bak, corrupt)
    size = os.path.getsize(corrupt)
    with open(corrupt, "r+b") as f:
        f.seek(size // 2)
        f.write(b"\x00" * 256)
    try:
        cc = sqlite3.connect(corrupt)
        chk = [r[0] for r in cc.execute("PRAGMA integrity_check").fetchall()]
        cc.close()
        corrupt_result = {"integrity_check": chk[:3], "detected": not (len(chk) == 1 and chk[0] == "ok")}
    except sqlite3.DatabaseError as exc:
        corrupt_result = {"detected": True, "error": str(exc)}
    res["tests"]["corruption_detection"] = corrupt_result

    con.close()
    os.makedirs(os.path.dirname(out), exist_ok=True)
    with open(out, "w", encoding="utf-8") as f:
        json.dump(res, f, indent=2)
    print(json.dumps(res, indent=2)[:6000])


if __name__ == "__main__":
    main(sys.argv[1] if len(sys.argv) > 1 else "wp7_sqlite_results.json")
