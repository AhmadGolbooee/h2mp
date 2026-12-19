#!/usr/bin/env python3
"""WP6 offline policy snapshot / quota / clock-skew / reconciliation PoC (isolated)."""
import base64
import hashlib
import hmac
import json
import os
import sys
import uuid
from cryptography.exceptions import InvalidSignature
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey, Ed25519PublicKey


def canonical(obj):
    return json.dumps(obj, sort_keys=True, separators=(",", ":")).encode()


def cred_hash(secret, user, password, version=1):
    return hmac.new(secret, ("cred|%s|%s|%d" % (user, password, version)).encode(), hashlib.sha256).hexdigest()


def sign(private_key, payload):
    return {"payload": payload, "signature": base64.b64encode(private_key.sign(canonical(payload))).decode()}


def verify(public_key, envelope):
    try:
        public_key.verify(base64.b64decode(envelope["signature"]), canonical(envelope["payload"]))
        return True
    except (InvalidSignature, KeyError, ValueError):
        return False


def make_snapshot(private_key, version, issued_at, ttl, users, instance="node-1", usage_baseline=None, tenant="t1"):
    usage_baseline = usage_baseline or {}
    payload = {
        "format": 1, "snapshot_id": "snap-%d" % version, "version": version, "tenant_id": tenant, "instance_id": instance,
        "issued_at": issued_at, "ttl_seconds": ttl, "issuer": "h2mp-cp-poc", "users": users,
        "usage_baseline": usage_baseline,
    }
    return sign(private_key, payload)


class Authd:
    """Offline-capable decision cache. All times are epoch seconds passed explicitly for deterministic tests."""
    def __init__(self, public_key, instance_id="node-1", max_skew=60):
        self.public_key = public_key
        self.instance_id = instance_id
        self.max_skew = max_skew
        self.snapshot = None
        self.received_at = None
        self.mono_deadline = None
        self.wall_deadline = None
        self.version = 0
        self.baseline = {}
        self.pending = []  # list of {event_id,user,bytes}
        self.local_observed = {}
        self.sessions = {}
        self.reload_rejections = []

    def load_snapshot(self, envelope, wall_now, mono_now):
        if not verify(self.public_key, envelope):
            self.reload_rejections.append("bad_signature")
            return False, "bad_signature"
        p = envelope["payload"]
        if p.get("instance_id") != self.instance_id:
            self.reload_rejections.append("wrong_instance")
            return False, "wrong_instance"
        if p.get("version", 0) <= self.version:
            self.reload_rejections.append("non_monotonic_version")
            return False, "non_monotonic_version"
        if p.get("issued_at", 0) - wall_now > self.max_skew:
            self.reload_rejections.append("issued_in_future_beyond_skew")
            return False, "issued_in_future_beyond_skew"
        issued, ttl = p["issued_at"], p["ttl_seconds"]
        wall_deadline = issued + ttl
        if wall_deadline <= wall_now:
            self.reload_rejections.append("already_expired")
            return False, "already_expired"
        remaining_wall = wall_deadline - wall_now
        # never allow a local-clock rollback to extend validity beyond ttl seconds of monotonic receipt
        effective = min(remaining_wall, ttl)
        self.snapshot = envelope
        self.received_at = (wall_now, mono_now)
        self.wall_deadline = wall_deadline
        self.mono_deadline = mono_now + effective
        self.version = p["version"]
        self.baseline = dict(p.get("usage_baseline", {}))
        self.pending = []
        self.local_observed = dict(self.baseline)
        return True, "loaded"

    def snapshot_fresh(self, wall_now, mono_now):
        if self.snapshot is None:
            return False, "no_snapshot"
        if wall_now >= self.wall_deadline:
            return False, "snapshot_wall_expired"
        if mono_now >= self.mono_deadline:
            return False, "snapshot_ttl_elapsed_monotonic"
        return True, "fresh"

    def effective_usage(self, user):
        # Local observed usage plus outstanding reservations of active sessions.
        base = self.baseline.get(user, 0)
        pend = sum(e["bytes"] for e in self.pending if e["user"] == user)
        reserved = sum(s["reserved"] for s in self.sessions.values() if s["user"] == user)
        return max(self.local_observed.get(user, base) + reserved, base + pend + reserved)

    def end_session(self, sid):
        self.sessions.pop(sid, None)

    def decide_new_session(self, user, password, want_bytes, wall_now, mono_now):
        fresh, why = self.snapshot_fresh(wall_now, mono_now)
        if not fresh:
            return {"allow": False, "reason": why}
        p = self.snapshot["payload"]
        u = p["users"].get(user)
        if not u:
            return {"allow": False, "reason": "unknown_user"}
        if u["status"] != "active":
            return {"allow": False, "reason": "user_" + u["status"]}
        if wall_now >= u["expires_at"]:
            return {"allow": False, "reason": "credential_expired"}
        pepper = u["pepper"].encode() if isinstance(u["pepper"], str) else u["pepper"]
        if not hmac.compare_digest(u["cred_hash"], cred_hash(pepper, user, password, u.get("cred_version", 1))):
            return {"allow": False, "reason": "bad_credential"}
        used = self.effective_usage(user)
        if used + want_bytes > u["quota_bytes"]:
            return {"allow": False, "reason": "quota_exceeded", "used": used, "quota": u["quota_bytes"]}
        sid = "s-" + uuid.uuid4().hex[:12]
        self.sessions[sid] = {"user": user, "started_at": wall_now, "started_mono": mono_now, "reserved": want_bytes}
        return {"allow": True, "reason": "ok", "session_id": sid, "used": used, "quota": u["quota_bytes"], "reserved": want_bytes}

    def existing_session_continues(self, sid, wall_now, mono_now):
        # Policy: existing sessions continue across CP outage and snapshot expiry; usage keeps being recorded.
        return sid in self.sessions

    def record_usage(self, user, delta_bytes, source="offline-observed"):
        if delta_bytes < 0:
            raise ValueError("delta must be non-negative")
        eid = "evt-" + uuid.uuid4().hex
        self.pending.append({"event_id": eid, "user": user, "bytes": delta_bytes, "source": source})
        self.local_observed[user] = self.local_observed.get(user, 0) + delta_bytes
        return eid

    def reconcile(self, cp_usage_by_user, cp_ingest_pending=True, cp_restored_stale=False):
        """Reconcile local observed usage with CP authoritative counters after reconnect.

        CP dedupes by event_id. Local usage never decreases; stale/conflicting CP counters raise a conflict marker.
        """
        result = {"users": {}, "conflicts": []}
        for user in sorted(set(list(self.baseline) + list(self.local_observed) + [e["user"] for e in self.pending])):
            pend = [e for e in self.pending if e["user"] == user]
            uncommitted = sum(e["bytes"] for e in pend)
            expected = self.baseline.get(user, 0) + uncommitted
            cp = cp_usage_by_user.get(user, 0)
            if cp >= expected:
                self.local_observed[user] = cp
                self.baseline[user] = cp
                self.pending = [e for e in self.pending if e["user"] != user]
                result["users"][user] = {"status": "reconciled", "cp": cp, "effective": cp, "cleared_events": len(pend)}
            else:
                effective = max(cp, expected, self.local_observed.get(user, 0))
                # keep pending events for retry; if CP simply has not ingested them, preserve them (dedupe makes retry safe)
                self.local_observed[user] = effective
                result["conflicts"].append({"user": user, "cp": cp, "local_observed": effective, "expected": expected,
                                             "reason": "cp_below_local_observed_stale_or_delayed", "pending_events_kept": len(pend)})
                result["users"][user] = {"status": "conflict_hold_local_max", "cp": cp, "effective": effective, "uncommitted": uncommitted}
        result["conflict_count"] = len(result["conflicts"])
        return result


def main(out):
    secret = b"wp6-poc-instance-pepper-not-real"
    sk = Ed25519PrivateKey.generate(); pk = sk.public_key()
    sk2 = Ed25519PrivateKey.generate(); pk2 = sk2.public_key()
    users = {
        "alice": {"status": "active", "expires_at": 2000, "quota_bytes": 1000, "pepper": "p", "cred_version": 1, "cred_hash": cred_hash(b"p", "alice", "alice-pw", 1)},
        "bob": {"status": "disabled", "expires_at": 2000, "quota_bytes": 1000, "pepper": "p", "cred_version": 1, "cred_hash": cred_hash(b"p", "bob", "bob-pw", 1)},
        "carol": {"status": "active", "expires_at": 1000, "quota_bytes": 1000, "pepper": "p", "cred_version": 1, "cred_hash": cred_hash(b"p", "carol", "carol-pw", 1)},
    }
    T0 = 1000  # issued_at; alice expiration 2000
    snap1 = make_snapshot(sk, 1, T0, 900, users, usage_baseline={"alice": 0, "bob": 0, "carol": 0})
    res = {"tests": {}}

    # 1. valid snapshot, normal decisions
    a = Authd(pk)
    ok, why = a.load_snapshot(snap1, wall_now=T0 + 10, mono_now=0)
    d_ok = a.decide_new_session("alice", "alice-pw", 400, T0 + 10, 0)
    d_badpw = a.decide_new_session("alice", "wrong", 100, T0 + 10, 0)
    d_disabled = a.decide_new_session("bob", "bob-pw", 100, T0 + 10, 0)
    d_expired = a.decide_new_session("carol", "carol-pw", 100, T0 + 10, 0)
    d_unknown = a.decide_new_session("mallory", "x", 100, T0 + 10, 0)
    res["tests"]["snapshot_load_and_basic_decisions"] = {"load": [ok, why], "valid": d_ok, "bad_password": d_badpw,
        "disabled_user": d_disabled, "expired_credential": d_expired, "unknown_user": d_unknown}

    # 2. signature / instance / tamper / version checks
    bad_sig = {"payload": json.loads(json.dumps(snap1["payload"])), "signature": snap1["signature"]}
    bad_sig["payload"]["users"]["alice"]["quota_bytes"] = 999999
    a2 = Authd(pk)
    r_badsig = a2.load_snapshot(bad_sig, T0 + 10, 0)
    r_wrongkey = a2.load_snapshot(snap1, T0 + 10, 0) if False else Authd(pk2).load_snapshot(snap1, T0 + 10, 0)
    wrong_inst = make_snapshot(sk, 2, T0 + 10, 900, users, instance="node-2")
    r_wronginst = Authd(pk).load_snapshot(wrong_inst, T0 + 20, 10)
    # load v1 then replay older signature / same version
    a3 = Authd(pk); a3.load_snapshot(snap1, T0 + 10, 0)
    r_samever = a3.load_snapshot(snap1, T0 + 20, 10)
    older = make_snapshot(sk, 1, T0 + 5, 900, users)
    # manually construct version 0 signed snapshot to test rollback
    payload0 = json.loads(json.dumps(snap1["payload"])); payload0["version"] = 0; payload0["snapshot_id"] = "snap-0"; payload0["issued_at"] = T0 + 15
    snap0 = sign(sk, payload0)
    r_rollback = a3.load_snapshot(snap0, T0 + 20, 10)
    res["tests"]["tamper_and_version_checks"] = {"tampered_payload_signature_fails": r_badsig, "wrong_signing_key_fails": r_wrongkey,
        "wrong_instance_fails": r_wronginst, "same_version_replay_rejected": r_samever, "version_rollback_rejected": r_rollback}

    # 3. snapshot TTL and fail-closed for new sessions; existing sessions continue
    a4 = Authd(pk); a4.load_snapshot(snap1, T0 + 10, mono_now=100)
    s1 = a4.decide_new_session("alice", "alice-pw", 100, T0 + 10, 100)
    # wall clock at T0+900+1 (just after 15 min)
    after_wall = a4.decide_new_session("alice", "alice-pw", 100, T0 + 901, 100 + 891)
    existing_after = a4.existing_session_continues(s1["session_id"], T0 + 901, 100 + 891)
    # exactly at deadline considered expired
    at_deadline = a4.decide_new_session("alice", "alice-pw", 100, T0 + 900, 100 + 890)
    res["tests"]["snapshot_ttl_and_existing_sessions"] = {"initial_allow": s1, "new_session_at_T0+900_deadline_fail_closed": at_deadline,
        "new_session_at_T0+901_fail_closed": after_wall, "existing_session_continues_after_expiry": existing_after,
        "default_ttl_seconds": 900}

    # 4. clock skew: ahead -> expires sooner; behind -> bounded by monotonic receipt cap
    a_ahead = Authd(pk); ok_a, _ = a_ahead.load_snapshot(snap1, wall_now=T0 + 600, mono_now=0)
    ahead_dec = a_ahead.decide_new_session("alice", "alice-pw", 100, T0 + 600, 0)
    ahead_after = a_ahead.decide_new_session("alice", "alice-pw", 100, T0 + 901, 301)
    # clock 30s behind CP issue time at receipt (within 60s skew): allowed, but monotonic cap ends after ttl seconds
    a_behind = Authd(pk); ok_b, _ = a_behind.load_snapshot(snap1, wall_now=T0 - 30, mono_now=0)
    behind_early = a_behind.decide_new_session("alice", "alice-pw", 100, T0 - 30, 0)
    behind_after_mono = a_behind.decide_new_session("alice", "alice-pw", 100, T0 - 30, 901)
    # clock far in future relative to issued_at (> skew) rejected
    a_future = Authd(pk); future_rejected = a_future.load_snapshot(snap1, wall_now=T0 - 120, mono_now=0)
    res["tests"]["clock_skew"] = {"ahead_10min_loads_but_shorter_validity": [ok_a, ahead_dec, ahead_after],
        "behind_30s_loads": [ok_b, behind_early, "new_session_after_901s_monotonic=" + str(behind_after_mono)],
        "clock_behind_beyond_skew_rejected": future_rejected, "max_skew_seconds": 60}

    # 5. quota enforcement and overrun recording; existing sessions continue
    a5 = Authd(pk); a5.load_snapshot(snap1, T0 + 10, 0)
    q1 = a5.decide_new_session("alice", "alice-pw", 600, T0 + 10, 0)
    e1 = a5.record_usage("alice", 650, "core-observed")  # actual usage in existing session exceeds reservation
    a5.end_session(q1["session_id"])  # reservation released when session ends; actual usage remains 650
    q2 = a5.decide_new_session("alice", "alice-pw", 400, T0 + 11, 1)  # used 650 + 400 > 1000 => deny
    q3 = a5.decide_new_session("alice", "alice-pw", 350, T0 + 12, 2)  # 650+350 = 1000 => allow exactly at quota
    q4 = a5.decide_new_session("alice", "alice-pw", 1, T0 + 13, 3)
    # while the second session reserves 350, a further 1 byte is denied because active reservations count toward quota
    res["tests"]["quota_enforcement"] = {"reserve_600_allowed": q1, "recorded_actual_650": e1, "new_400_denied": q2,
        "new_350_exact_quota_allowed": q3, "active_reservation_counts_denies_1": q4, "local_observed": a5.local_observed.get("alice")}

    # 6. offline reconnect reconciliation, dedupe, stale/conflicting updates
    a6 = Authd(pk); a6.load_snapshot(snap1, T0 + 10, 0)
    ev_a = a6.record_usage("alice", 300); ev_b = a6.record_usage("alice", 200)
    # CP had already 100 committed at snapshot time? here baseline 0; simulate CP received event A only (300)
    cp_after_partial = {"alice": 300, "bob": 0, "carol": 0}
    r_partial = a6.reconcile(cp_after_partial)
    # retry with CP now having 500 (dedupe: event A not double counted by CP dedupe; local ships pending again)
    cp_after_full = {"alice": 500, "bob": 0, "carol": 0}
    r_full = a6.reconcile(cp_after_full)
    # conflicting stale CP counter (e.g., restored old DB) lower than local observed
    ev_c = a6.record_usage("alice", 150)
    r_conflict = a6.reconcile({"alice": 200, "bob": 0, "carol": 0})
    effective_after_conflict = a6.effective_usage("alice")
    # after CP eventually ingests all deduped events -> 650
    r_resolved = a6.reconcile({"alice": 650, "bob": 0, "carol": 0})
    res["tests"]["offline_reconnect_and_conflicts"] = {"pending_events": [ev_a, ev_b],
        "cp_partial_300": r_partial, "cp_full_500": r_full, "new_local_150_event": ev_c,
        "cp_stale_conflict_200": r_conflict, "effective_after_conflict": effective_after_conflict,
        "cp_catches_up_650": r_resolved, "pending_after_resolved": a6.pending}

    # 7. offline authd without snapshot fails closed; CP reconnect refresh loads new snapshot
    a7 = Authd(pk)
    no_snap = a7.decide_new_session("alice", "alice-pw", 100, T0 + 10, 0)
    snap2 = make_snapshot(sk, 2, T0 + 910, 900, users, usage_baseline={"alice": 650})
    a7.load_snapshot(snap2, T0 + 915, 0)
    after_refresh = a7.decide_new_session("alice", "alice-pw", 100, T0 + 915, 0)  # 650+100 <= 1000
    res["tests"]["no_snapshot_and_refresh"] = {"no_snapshot": no_snap, "refreshed_snapshot_version": a7.version, "after_refresh": after_refresh}

    res["trade_offs"] = [
        "Availability: during CP outage, existing sessions continue and new sessions are allowed only while a signed snapshot is within TTL (default 15 min).",
        "Security: after TTL, new authentications fail closed; credential revocation/disablement made on CP is not visible offline until snapshot refresh (bounded by TTL).",
        "Quota: local authd can only enforce quota to the last signed baseline plus observed local deltas; reservations can overrun when actual session usage exceeds the reservation, and overrun is recorded, never invented or dropped.",
        "Clock skew: authd rejects snapshots issued too far in the future and caps validity by monotonic time since receipt so clock rollback cannot extend a snapshot indefinitely.",
        "Reconciliation: local effective usage never decreases; stale/conflicting CP counters are flagged and pending immutable delta events are retried (deduped by event_id), avoiding double charge.",
    ]
    os.makedirs(os.path.dirname(out), exist_ok=True)
    with open(out, "w", encoding="utf-8") as f:
        json.dump(res, f, indent=2)
    print(json.dumps(res, indent=2)[:8000])


if __name__ == "__main__":
    main(sys.argv[1] if len(sys.argv) > 1 else "wp6_results.json")
