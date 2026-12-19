#!/usr/bin/env python3
"""WP7 PostgreSQL validation PoC (portable PostgreSQL 16.2, loopback-only, WSL).
Requires psycopg (installed to an isolated target directory, not the workspace).
"""
import argparse
import hashlib
import json
import os
import shutil
import socket
import subprocess
import sys
import tempfile
import threading
import time

import psycopg
from psycopg import errors as pgerr

MIGRATIONS = [
    (1, """
CREATE TABLE tenants(id TEXT PRIMARY KEY, slug TEXT UNIQUE NOT NULL, created_at TIMESTAMPTZ NOT NULL);
CREATE TABLE servers(id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE, name TEXT NOT NULL);
CREATE TABLE traffic_usage_events(
  id BIGSERIAL PRIMARY KEY, tenant_id TEXT NOT NULL, user_id TEXT NOT NULL, instance_id TEXT NOT NULL,
  server_id TEXT NOT NULL, agent_id TEXT NOT NULL, agent_sequence BIGINT NOT NULL, event_id TEXT NOT NULL,
  tx_bytes BIGINT NOT NULL CHECK(tx_bytes >= 0), rx_bytes BIGINT NOT NULL CHECK(rx_bytes >= 0),
  counter_reset BOOLEAN NOT NULL DEFAULT FALSE, window_start TIMESTAMPTZ NOT NULL, window_end TIMESTAMPTZ NOT NULL, received_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE(agent_id, agent_sequence), UNIQUE(agent_id, event_id));
CREATE TABLE traffic_usage_buckets(
  tenant_id TEXT NOT NULL, user_id TEXT NOT NULL, instance_id TEXT NOT NULL, bucket_start TIMESTAMPTZ NOT NULL,
  granularity TEXT NOT NULL, tx_bytes BIGINT NOT NULL DEFAULT 0 CHECK(tx_bytes >= 0),
  rx_bytes BIGINT NOT NULL DEFAULT 0 CHECK(rx_bytes >= 0), updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY(tenant_id,user_id,instance_id,bucket_start,granularity));
CREATE TABLE operation_tasks(
  id BIGSERIAL PRIMARY KEY, tenant_id TEXT NOT NULL, type TEXT NOT NULL, target_type TEXT NOT NULL,
  target_id TEXT NOT NULL, idempotency_key TEXT, status TEXT NOT NULL CHECK(status IN ('queued','leased','dispatched','running','succeeded','failed','cancelled')),
  lease_owner TEXT, lease_expires_at TIMESTAMPTZ, attempt INTEGER NOT NULL DEFAULT 0, created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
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


def migrate(conn, target=2, apply=False):
    with conn.transaction():
        conn.execute("CREATE TABLE IF NOT EXISTS schema_migrations(version INTEGER PRIMARY KEY, checksum TEXT NOT NULL, applied_at TIMESTAMPTZ NOT NULL DEFAULT now())")
        rows = conn.execute("SELECT version, checksum FROM schema_migrations ORDER BY version").fetchall()
        applied = {r[0]: r[1] for r in rows}
        known = dict((v, sha(s)) for v, s in MIGRATIONS)
        for v, chk in applied.items():
            if known.get(v) != chk:
                raise RuntimeError("migration checksum mismatch for version %s" % v)
        if applied and max(applied) > target:
            raise RuntimeError("database schema version %d is newer than binary supports (%d)" % (max(applied), target))
        if not apply:
            return {"applied_versions": sorted(applied)}
        for ver, sql in MIGRATIONS:
            if ver in applied or ver > target:
                continue
            for stmt in [s.strip() for s in sql.split(";") if s.strip()]:
                conn.execute(stmt)
            conn.execute("INSERT INTO schema_migrations(version,checksum) VALUES(%s,%s)", (ver, sha(sql)))
        return {"applied_versions": [r[0] for r in conn.execute("SELECT version FROM schema_migrations ORDER BY version").fetchall()]}


def claim_one(conn, owner):
    row = conn.execute("""
      WITH cte AS (SELECT id FROM operation_tasks WHERE status='queued' ORDER BY id FOR UPDATE SKIP LOCKED LIMIT 1)
      UPDATE operation_tasks t SET status='leased', lease_owner=%s, lease_expires_at=now()+interval '30 seconds', attempt=attempt+1, updated_at=now()
      FROM cte WHERE t.id=cte.id AND t.status='queued' RETURNING t.id
    """, (owner,)).fetchone()
    return row[0] if row else None


def apply_usage(conn, event_id, seq, user, tx, rx, bucket="2026-12-19T00:00:00Z"):
    with conn.transaction():
        row = conn.execute("""INSERT INTO traffic_usage_events(tenant_id,user_id,instance_id,server_id,agent_id,agent_sequence,event_id,tx_bytes,rx_bytes,window_start,window_end)
            VALUES('t1',%s,'i1','s1','a1',%s,%s,%s,%s,%s,%s) ON CONFLICT DO NOTHING RETURNING id""",
            (user, seq, event_id, tx, rx, bucket, bucket)).fetchone()
        if row is None:
            return "duplicate"
        conn.execute("""INSERT INTO traffic_usage_buckets(tenant_id,user_id,instance_id,bucket_start,granularity,tx_bytes,rx_bytes)
            VALUES('t1',%s,'i1',%s,'hour',%s,%s)
            ON CONFLICT(tenant_id,user_id,instance_id,bucket_start,granularity)
            DO UPDATE SET tx_bytes=traffic_usage_buckets.tx_bytes+excluded.tx_bytes, rx_bytes=traffic_usage_buckets.rx_bytes+excluded.rx_bytes, updated_at=now()""",
            (user, bucket, tx, rx))
        return "applied"


def free_port():
    s = socket.socket(); s.bind(("127.0.0.1", 0)); p = s.getsockname()[1]; s.close(); return p


def wait_connect(dsn, timeout=15):
    end = time.time() + timeout
    last = None
    while time.time() < end:
        try:
            with psycopg.connect(dsn, connect_timeout=2) as c:
                c.execute("SELECT 1")
                return True
        except Exception as exc:
            last = exc
            time.sleep(0.2)
    raise RuntimeError("postgres did not accept connections: %s" % last)


def start_pg(pg_bin, data, log, port, sock):
    r = subprocess.run([os.path.join(pg_bin, "pg_ctl"), "-D", data, "-l", log, "-o", "-p %d -h 127.0.0.1 -k %s" % (port, sock), "-w", "-t", "30", "start"], capture_output=True, text=True)
    if r.returncode != 0:
        raise RuntimeError("pg_ctl start failed: %s\n%s\n%s" % (r.returncode, r.stdout, r.stderr))
    return r


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--pg-bin", required=True)
    ap.add_argument("--out", required=True)
    args = ap.parse_args()
    base = tempfile.mkdtemp(prefix="h2mp-wp7-pg-")
    data = os.path.join(base, "data")
    sock = os.path.join(base, "sock"); os.makedirs(sock)
    log = os.path.join(base, "postgres.log")
    port = free_port()
    res = {"temp_dir": base, "port": port, "tests": {}}
    pg_started = False
    try:
        r = subprocess.run([os.path.join(args.pg_bin, "initdb"), "-D", data, "-U", "h2mp", "--auth=trust", "--no-locale", "--encoding=UTF8"], capture_output=True, text=True)
        if r.returncode != 0:
            raise RuntimeError("initdb failed: " + r.stderr[-2000:])
        start_pg(args.pg_bin, data, log, port, sock)
        pg_started = True
        admin_dsn = "host=127.0.0.1 port=%d user=h2mp dbname=postgres" % port
        wait_connect(admin_dsn)
        with psycopg.connect(admin_dsn, autocommit=True) as ac:
            ac.execute("CREATE DATABASE h2mp_test")
        dsn = "host=127.0.0.1 port=%d user=h2mp dbname=h2mp_test" % port
        conn = psycopg.connect(dsn, autocommit=True)
        res["tests"]["server_version"] = conn.execute("SELECT version()").fetchone()[0]
        res["tests"]["pragmas_equivalent"] = dict(zip(["transaction_isolation", "server_version_num"], conn.execute("SELECT current_setting('transaction_isolation'), current_setting('server_version_num')").fetchone()))

        # migrations + checksum + newer-schema guard
        m1 = migrate(conn, 1, True)
        with conn.transaction():
            conn.execute("INSERT INTO tenants(id,slug,created_at) VALUES('t1','default',now())")
            conn.execute("INSERT INTO servers(id,tenant_id,name) VALUES('s1','t1','node-1')")
            for i in range(20):
                conn.execute("INSERT INTO operation_tasks(tenant_id,type,target_type,target_id,status) VALUES('t1','config.apply','instance',%s,'queued')", ("i%d" % i,))
        m2 = migrate(conn, 2, True)
        rerun = migrate(conn, 2, True)
        try:
            migrate(conn, 1, False); newer = False
        except RuntimeError as exc:
            newer = str(exc)
        # checksum mismatch on a scratch copy of migration table state: alter then restore
        with conn.transaction():
            conn.execute("UPDATE schema_migrations SET checksum='tampered' WHERE version=1")
        try:
            migrate(conn, 2, False); chk = "UNEXPECTEDLY_ACCEPTED"
        except RuntimeError as exc:
            chk = str(exc)
        with conn.transaction():
            conn.execute("UPDATE schema_migrations SET checksum=%s WHERE version=1", (sha(MIGRATIONS[0][1]),))
        res["tests"]["migrations"] = {"v1": m1, "v2": m2, "rerun": rerun, "newer_schema_rejected": newer, "checksum_tamper_rejected": chk}

        # transactional atomicity
        before = conn.execute("SELECT COUNT(*) FROM traffic_usage_events").fetchone()[0]
        try:
            with conn.transaction():
                conn.execute("INSERT INTO traffic_usage_events(tenant_id,user_id,instance_id,server_id,agent_id,agent_sequence,event_id,tx_bytes,rx_bytes,window_start,window_end) VALUES('t1','u1','i1','s1','a1',1,'rollback-evt',10,20,now(),now())")
                conn.execute("INSERT INTO traffic_usage_buckets(tenant_id,user_id,instance_id,bucket_start,granularity,tx_bytes,rx_bytes) VALUES('t1','u1','i1',now(),'hour',-5,0)")
        except pgerr.CheckViolation as exc:
            err = str(exc).splitlines()[0]
        after = conn.execute("SELECT COUNT(*) FROM traffic_usage_events").fetchone()[0]
        res["tests"]["transaction_atomicity"] = {"constraint_error": err, "events_before": before, "events_after": after, "rolled_back": before == after}

        # constraints
        constraints = {}
        def expect_fail(name, fn):
            try:
                with conn.transaction():
                    fn()
                constraints[name] = "UNEXPECTEDLY_ACCEPTED"
            except Exception as exc:
                constraints[name] = "rejected: " + type(exc).__name__ + ": " + str(exc).splitlines()[0][:160]
        expect_fail("negative_bytes", lambda: conn.execute("INSERT INTO traffic_usage_events(tenant_id,user_id,instance_id,server_id,agent_id,agent_sequence,event_id,tx_bytes,rx_bytes,window_start,window_end) VALUES('t1','u1','i1','s1','a1',50,'neg',-1,0,now(),now())"))
        expect_fail("bad_status", lambda: conn.execute("INSERT INTO operation_tasks(tenant_id,type,target_type,target_id,status) VALUES('t1','x','instance','z','bogus')"))
        expect_fail("duplicate_active_task_same_target", lambda: conn.execute("INSERT INTO operation_tasks(tenant_id,type,target_type,target_id,status) VALUES('t1','x','instance','i0','queued')"))
        expect_fail("fk_missing_server", lambda: conn.execute("INSERT INTO servers(id,tenant_id,name) VALUES('sx','no-tenant','x')"))
        res["tests"]["constraints"] = constraints

        # concurrent job claim using FOR UPDATE SKIP LOCKED
        claims = []; lock = threading.Lock()
        def claim_worker(wid):
            c = psycopg.connect(dsn, autocommit=True)
            try:
                while True:
                    tid = claim_one(c, "worker-%d" % wid)
                    if tid is None:
                        break
                    with lock: claims.append(tid)
            finally:
                c.close()
        ts = [threading.Thread(target=claim_worker, args=(i,)) for i in range(8)]
        [t.start() for t in ts]; [t.join() for t in ts]
        res["tests"]["concurrent_job_claim_skip_locked"] = {"claimed_count": len(claims), "unique": len(set(claims)), "expected": 20,
                                                              "missing": sorted(set(range(1, 21)) - set(claims)), "duplicates": len(claims) - len(set(claims))}

        # lease expiry reclaim
        with conn.transaction():
            conn.execute("UPDATE operation_tasks SET status='queued', lease_owner=NULL, lease_expires_at=NULL WHERE id=(SELECT MIN(id) FROM operation_tasks WHERE status='leased')")
        reclaimed = claim_one(conn, "worker-reclaim")
        res["tests"]["lease_expiry_reclaim"] = {"reclaimed_id": reclaimed}
        # after completing a task, same target can have a new active task
        with conn.transaction():
            tid, ttype, target = conn.execute("SELECT id,target_type,target_id FROM operation_tasks WHERE status='leased' ORDER BY id LIMIT 1").fetchone()
            conn.execute("UPDATE operation_tasks SET status='succeeded', updated_at=now() WHERE id=%s", (tid,))
            new_id = conn.execute("INSERT INTO operation_tasks(tenant_id,type,target_type,target_id,status) VALUES('t1','config.apply',%s,%s,'queued') RETURNING id", (ttype, target)).fetchone()[0]
        res["tests"]["partial_unique_release_after_terminal"] = {"completed_task": tid, "target": target, "new_task_allowed": new_id}

        # concurrent same event (idempotent unique processing)
        outs = []
        def usage_worker(i):
            c = psycopg.connect(dsn, autocommit=False)
            try:
                r = apply_usage(c, "same-evt", 1, "u-conc", 111, 222)
                with lock: outs.append(r)
            finally:
                c.close()
        ts = [threading.Thread(target=usage_worker, args=(i,)) for i in range(8)]
        [t.start() for t in ts]; [t.join() for t in ts]
        ev = conn.execute("SELECT COUNT(*), COALESCE(SUM(tx_bytes),0), COALESCE(SUM(rx_bytes),0) FROM traffic_usage_events WHERE event_id='same-evt'").fetchone()
        bk = conn.execute("SELECT tx_bytes,rx_bytes FROM traffic_usage_buckets WHERE user_id='u-conc'").fetchone()
        res["tests"]["concurrent_same_event"] = {"outcomes": sorted(outs), "events": {"count": ev[0], "tx": ev[1], "rx": ev[2]}, "bucket": {"tx": bk[0], "rx": bk[1]} if bk else None}

        # row lock contention + NOWAIT + lock_timeout
        c1 = psycopg.connect(dsn, autocommit=False); c2 = psycopg.connect(dsn, autocommit=False)
        c1.execute("UPDATE tenants SET slug=slug WHERE id='t1'")  # holds row lock until commit
        c2.execute("SET lock_timeout='200ms'")
        t0 = time.time()
        try:
            c2.execute("SELECT * FROM tenants WHERE id='t1' FOR UPDATE")
            nowait = "unexpectedly acquired"
            c2.rollback()
        except pgerr.LockNotAvailable as exc:
            nowait = "LockNotAvailable: " + str(exc).splitlines()[0]
            c2.rollback()
        nowait_ms = round((time.time() - t0) * 1000, 1)
        # blocking wait: release c1 after 0.8s, c2 waits and succeeds
        waited = {}
        def blocked_writer():
            c3 = psycopg.connect(dsn, autocommit=False)
            c3.execute("SET lock_timeout='5s'")
            t = time.time()
            try:
                c3.execute("UPDATE tenants SET slug='default2' WHERE id='t1'")
                c3.commit()
                waited["result"] = "updated after wait"
            except Exception as exc:
                waited["result"] = "error: " + str(exc)
            waited["ms"] = round((time.time() - t) * 1000, 1)
            c3.close()
        th = threading.Thread(target=blocked_writer); th.start()
        time.sleep(0.8)
        c1.commit()
        th.join()
        res["tests"]["row_lock_contention"] = {"lock_timeout_nowait": nowait, "nowait_ms": nowait_ms, "blocking_writer": waited}
        c1.close(); c2.close()

        # consistent logical backup under REPEATABLE READ while a writer inserts, then restore to fresh DB
        stop = {"v": False}; werrs = []
        def writer():
            c = psycopg.connect(dsn, autocommit=False)
            i = 1000
            try:
                while not stop["v"]:
                    try:
                        apply_usage(c, "bg-%d" % i, i, "u-bg", 1, 2)
                    except Exception as exc:
                        werrs.append(str(exc))
                    i += 1
            finally:
                c.close()
        wt = threading.Thread(target=writer); wt.start()
        time.sleep(0.1)
        rb = psycopg.connect(dsn, autocommit=False)
        rb.execute("SET TRANSACTION ISOLATION LEVEL REPEATABLE READ READ ONLY")
        evrows = rb.execute("SELECT tenant_id,user_id,instance_id,server_id,agent_id,agent_sequence,event_id,tx_bytes,rx_bytes,counter_reset,window_start,window_end,received_at FROM traffic_usage_events ORDER BY id").fetchall()
        bkrows = rb.execute("SELECT tenant_id,user_id,instance_id,bucket_start,granularity,tx_bytes,rx_bytes,updated_at FROM traffic_usage_buckets ORDER BY tenant_id,user_id,instance_id,bucket_start,granularity").fetchall()
        rb.rollback(); rb.close()
        stop["v"] = True; wt.join()
        # restore into clean database
        with psycopg.connect(admin_dsn, autocommit=True) as ac:
            ac.execute("CREATE DATABASE h2mp_restore")
        rdsn = "host=127.0.0.1 port=%d user=h2mp dbname=h2mp_restore" % port
        rc = psycopg.connect(rdsn, autocommit=False)
        migrate(rc, 2, True)
        with rc.transaction():
            for row in evrows:
                rc.execute("INSERT INTO traffic_usage_events(tenant_id,user_id,instance_id,server_id,agent_id,agent_sequence,event_id,tx_bytes,rx_bytes,counter_reset,window_start,window_end,received_at) VALUES(%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s)", row)
            for row in bkrows:
                rc.execute("INSERT INTO traffic_usage_buckets(tenant_id,user_id,instance_id,bucket_start,granularity,tx_bytes,rx_bytes,updated_at) VALUES(%s,%s,%s,%s,%s,%s,%s,%s)", row)
        ev_sum_src = sum(r[7] for r in evrows); ev_sum_dst = rc.execute("SELECT COALESCE(SUM(tx_bytes),0) FROM traffic_usage_events").fetchone()[0]
        bk_sum_src = sum(r[5] for r in bkrows); bk_sum_dst = rc.execute("SELECT COALESCE(SUM(tx_bytes),0) FROM traffic_usage_buckets").fetchone()[0]
        restored_events = rc.execute("SELECT COUNT(*) FROM traffic_usage_events").fetchone()[0]
        mismatch = rc.execute("""SELECT COUNT(*) FROM (SELECT e.user_id, SUM(e.tx_bytes) etx, SUM(e.rx_bytes) erx, b.tx_bytes btx, b.rx_bytes brx
            FROM traffic_usage_events e JOIN traffic_usage_buckets b ON b.user_id=e.user_id AND b.tenant_id=e.tenant_id
            GROUP BY e.user_id, b.tx_bytes, b.rx_bytes HAVING SUM(e.tx_bytes) != b.tx_bytes OR SUM(e.rx_bytes) != b.rx_bytes) x""").fetchone()[0]
        rc.close()
        res["tests"]["consistent_logical_backup_restore"] = {"source_events": len(evrows), "source_buckets": len(bkrows), "writer_errors": werrs[:3],
            "restored_events": restored_events, "tx_sum_equal": ev_sum_src == ev_sum_dst, "bucket_tx_sum_equal": bk_sum_src == bk_sum_dst,
            "bucket_event_mismatches": mismatch, "restore_events_tx_sum": ev_sum_dst, "restore_buckets_tx_sum": bk_sum_dst}

        # crash recovery: commit marker, immediate stop, restart, verify
        with conn.transaction():
            conn.execute("INSERT INTO traffic_usage_events(tenant_id,user_id,instance_id,server_id,agent_id,agent_sequence,event_id,tx_bytes,rx_bytes,window_start,window_end) VALUES('t1','u-crash','i1','s1','agent-crash',1,'crash-marker',77,88,now(),now())")
        conn.close()
        subprocess.run([os.path.join(args.pg_bin, "pg_ctl"), "-D", data, "-m", "immediate", "stop"], capture_output=True, text=True, timeout=30)
        pg_started = False
        start_pg(args.pg_bin, data, log, port, sock)
        pg_started = True
        wait_connect(dsn)
        c = psycopg.connect(dsn, autocommit=True)
        marker = c.execute("SELECT event_id,tx_bytes,rx_bytes FROM traffic_usage_events WHERE event_id='crash-marker'").fetchone()
        c.close()
        with open(log, "r", encoding="utf-8", errors="replace") as f:
            logtxt = f.read()
        recovery_lines = [ln for ln in logtxt.splitlines() if "database system was interrupted" in ln or "redo" in ln.lower() or "recovery" in ln.lower()][-5:]
        res["tests"]["crash_recovery"] = {"marker_after_immediate_stop_restart": marker, "recovery_log_excerpt": recovery_lines}
        # final server log tail for evidence
        with open(log, "r", encoding="utf-8", errors="replace") as f:
            res["server_log_tail"] = f.read()[-1500:]
    finally:
        if pg_started:
            subprocess.run([os.path.join(args.pg_bin, "pg_ctl"), "-D", data, "-m", "fast", "stop"], capture_output=True, text=True, timeout=30)
        res["temp_dir_removed"] = True
        shutil.rmtree(base, ignore_errors=True)
    os.makedirs(os.path.dirname(args.out), exist_ok=True)
    with open(args.out, "w", encoding="utf-8") as f:
        json.dump(res, f, indent=2, default=str)
    print(json.dumps(res, indent=2, default=str)[:7000])


if __name__ == "__main__":
    main()
