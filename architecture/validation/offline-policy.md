# Phase 4 — Offline Policy, Quota and Clock-Skew Validation (WP6)

- **Status:** COMPLETE (2026-12-19). Isolated decision-engine PoC; no production `h2mp-authd` implementation or core integration.
- **PoC source:** `validation-poc/wp6_offline/offline_poc.py` (Python 3.12, Ed25519 signed snapshot, monotonic/wall clock model, in-memory usage ledger).
- **Evidence:** `validation-poc/results/wp6_offline_results.json`.
- **Scope:** signed policy snapshot validation, fail-closed TTL, clock skew/rollback, quota reservation/enforcement, offline reconciliation/conflict handling, snapshot refresh.

## 1. PoC policy model

- Snapshot payload includes `instance`, monotonic version, `issued_at`, `ttl_seconds` (default **900 s**), tenant, users (status, expiry, credential hash, quota, baseline usage), signature (Ed25519 in PoC).
- Snapshot is rejected on bad signature, wrong signing key, wrong instance, same-version replay, or version rollback.
- Local authd tracks a monotonic receipt time so wall-clock rollback cannot extend validity; max future clock skew in the PoC is **60 s**.
- Quota reservation: an allowed session reserves requested bytes; effective used = local observed usage + active reservations; actual session usage is recorded as immutable delta events; pending events are retained for CP reconciliation.

## 2. Executed results

### 2.1 Snapshot validation and basic auth decisions

| Test | Observed | Verdict |
|---|---|---|
| Valid signed snapshot loads | `[true, "loaded"]` | Passed |
| Valid credential | `allow:true`, reason `ok`, quota 1000, reserved 400 | Passed |
| Bad password | `allow:false`, `bad_credential` | Passed |
| Disabled user | `allow:false`, `user_disabled` | Passed |
| Expired credential | `allow:false`, `credential_expired` | Passed |
| Unknown user | `allow:false`, `unknown_user` | Passed |
| Tampered payload | `[false, "bad_signature"]` | Passed |
| Wrong signing key | `[false, "bad_signature"]` | Passed |
| Wrong instance id | `[false, "wrong_instance"]` | Passed |
| Same-version snapshot replay | `[false, "non_monotonic_version"]` | Passed |
| Version rollback | `[false, "non_monotonic_version"]` | Passed |

### 2.2 TTL and existing sessions

| Test | Observed | Verdict |
|---|---|---|
| New session at T0+900 s (deadline) | Denied `snapshot_wall_expired` (deadline comparison is `>=`) | Passed (fail-closed) |
| New session at T0+901 s | Denied `snapshot_wall_expired` | Passed |
| Existing session continues after snapshot expiry | `true` | Passed (matches Phase 3 rule) |
| Default TTL | 900 s (15 min) | Matches OQ-07 default |

### 2.3 Clock skew and rollback

| Test | Observed | Verdict |
|---|---|---|
| Local clock 10 min ahead | Snapshot loads with shorter remaining validity; new session denied at T0+901 `snapshot_wall_expired` | Passed |
| Local clock 30 s behind | Snapshot loads; after 901 s monotonic time since receipt new session denied `snapshot_ttl_elapsed_monotonic` | Passed |
| Local clock behind beyond 60 s skew (snapshot `issued_at` in future) | Rejected `issued_in_future_beyond_skew` | Passed |
| Max skew parameter | 60 s in PoC; production value/config to be decided | Recorded |

### 2.4 Quota enforcement

| Test | Observed | Verdict |
|---|---|---|
| Reserve 600 against quota 1000 | Allowed, reserved 600 | Passed |
| Actual usage 650 recorded | Event persisted; local observed 650 | Passed |
| New session requesting 400 | Denied `quota_exceeded` (used 650, quota 1000) | Passed |
| New session requesting 350 (exact remaining) | Allowed, reserved 350 | Passed |
| Another 1 byte while 350 reservation active | Denied `quota_exceeded` (used 1000 = 650 + 350, quota 1000) | Passed |
| Overrun behavior | Actual 650 exceeded the original 600 reservation; overrun was recorded, not invented or dropped | Observed trade-off |

### 2.5 Reconciliation and conflicting CP counters

| Step | Observed | Verdict |
|---|---|---|
| CP partial counter 300 while local observed 500 (2 pending events) | `conflict_hold_local_max`: effective usage stays 500; pending events kept (2); conflict recorded `cp_below_local_observed_stale_or_delayed` | Passed |
| CP catches up to 500 | `reconciled`; pending events cleared; effective 500 | Passed |
| New local 150 event (pending 1) | Local observed 650; event pending | Passed |
| Stale CP counter 200 | `conflict_hold_local_max`: effective remains local max 650; pending event kept | Passed |
| CP catches up to 650 | `reconciled`; pending cleared; effective 650 | Passed |
| No snapshot available | `allow:false`, `no_snapshot` | Passed (fail-closed) |
| Refresh snapshot version 2 | Loads; new session allowed with used 650 | Passed |

## 3. Trade-offs (explicit)

1. **Availability vs security:** during CP outage, existing sessions continue; new sessions are allowed only while a signed snapshot is within TTL (default 15 min). After TTL, new authentications fail closed.
2. **Revocation lag:** disable/expiry/quota changes made on CP are not visible offline until snapshot refresh; maximum lag is bounded by TTL (or snapshot push interval). This is the accepted cost of offline availability.
3. **Quota accuracy:** local authd enforces quota against the last signed baseline plus observed local deltas and active reservations. Actual session usage can exceed the reservation (observed 600 reserved → 650 actual), and concurrent/offline usage can overshoot slightly before the next decision; overrun is recorded, never invented or dropped.
4. **Clock handling:** snapshots issued too far in the future are rejected; validity is also capped by monotonic time since receipt, so a local clock rollback cannot extend a snapshot indefinitely. NTP remains a deployment requirement.
5. **Reconciliation monotonicity:** local effective usage never decreases; stale/conflicting CP counters are flagged and held at local maximum while immutable pending events are retried and deduped by `event_id`, preventing double charge.
6. **Session continuity vs enforcement:** existing sessions are not terminated solely because CP/snapshot is unavailable; quota/disable enforcement for active sessions depends on Agent/CP kick plus auth denial at next connection (WP2 showed `/kick` is one-shot, not durable).

## 4. Limitations

- In-memory Python decision engine; not the production Go `h2mp-authd`; no actual loopback HTTPS server, core callback integration, rate limiter, or credential constant-time verification benchmark.
- Snapshot signing used Ed25519 in PoC; production key management/custody and CP signing service are not implemented. Snapshot does not include device-limit/HWID policies beyond quota/status/expiry.
- Time was simulated by injecting wall/monotonic values; no OS clock jumps or NTP steps were executed.
- Quota reservations were session byte reservations; production may use time/byte reservation policies and multi-period quotas (daily/weekly/monthly/total), which were not tested.
- Only single instance/node; no multi-node snapshot fan-out, key rotation, or signed snapshot rollback across CP failover.
- Max clock skew (60 s) and TTL default (900 s) are PoC parameters; product/security acceptance of OQ-07 and actual skew threshold remain open.

## 5. Implementation gates

- Product/risk acceptance of offline TTL, clock-skew threshold, reservation model, and overrun tolerance (OQ-07).
- Go `h2mp-authd` with real loopback HTTPS, signed snapshot verification, monotonic receipt guard, constant-time credential verification, rate limits, and decision audit.
- End-to-end core integration: auth denial + kick for disabled/over-quota/expired users; snapshot refresh; CP outage and recovery tests.
- Multi-period quota and reservation tests; clock jump tests on target Linux distros.
