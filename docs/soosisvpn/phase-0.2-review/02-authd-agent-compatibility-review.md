# 02 — Authd and Agent Protocol Compatibility Review

**Area status: `NOT READY`**

## 1. Verified existing capabilities and limitations

### 1.1 Authd snapshot and decision path

| Source | Verified behavior / limitation | Classification |
|---|---|---|
| `implementation/internal/authd/types.go:12-20` | `SnapshotFormat = 1`; `MaxSnapshotBytes = 2 MiB`; callback max auth bytes 2048; control body max 8 MiB. | Verified limitation |
| `implementation/internal/authd/types.go:101-130` | `SnapshotUser` has one `Credential`, one `SubscriptionID`, one `MaxConcurrentConnections`, user-level `Quotas`; `SnapshotPayload` has `Users []SnapshotUser`. | Verified limitation |
| `implementation/internal/authd/types.go:67-99` | `SnapshotQuota.SubjectType` values accepted by validator are only `user` and `access_profile`; `SnapshotPolicy` requires HTTP/fail-closed/TTL. | Verified limitation |
| `implementation/internal/authd/keys.go:78-108` | `VerifySnapshot` strictly decodes JSON with `decodeStrictJSON` and rejects `Format != 1` (`unsupported snapshot format`). Unknown fields are rejected by strict decoder. | Verified existing behavior; important rollout constraint |
| `implementation/internal/authd/keys.go:104-224` | Validator rejects duplicate snapshot usernames (`seen[u.Username]`), only allows quota subject `user|access_profile`, validates credential verifier/kind/status, max 50,000 users, quota/credential bounds. | Verified limitation |
| `implementation/internal/authd/snapshot.go:121-137` | Cache maps `users[lowercased username] = SnapshotUser`; duplicate usernames cannot be represented; proxy lookup scans `payload.Users`. | Verified limitation |
| `implementation/internal/authd/snapshot.go:204-327` | Userpass lookup resolves one user by username; proxy password scans all users; decision returns `UserID` and enforces one user credential/subscription/quotas/max connections. | Verified limitation |
| `implementation/internal/authd/snapshot.go:271-327` | Offline decision enforces user status/expiry, credential status/expiry, `MaxConcurrentConnections` fail-closed offline, quotas/gap/reserved bytes; no subscription-level distinction beyond one `SubscriptionID`. | Verified limitation |
| `implementation/internal/authd/types.go:206-259` | `Decision`, `CPDecisionResponse`, `DecisionEvent` carry `UserID`/`Username`/credential/reservation/quota fields; no `AuthID`/`SubscriptionID` field on decision/event. | Verified limitation |
| `implementation/internal/authd/daemon.go:910-946` | Live callback calls CP; on `errCPUnavailable` falls back to signed offline snapshot; on other CP errors returns internal error; maps `resp.ID` to `Decision.UserID` and requires non-empty ID when allowed. | Verified existing behavior |
| `implementation/internal/authd/cpclient.go:24-37,49-95` | CP Unix HTTP client timeout default 1s, max response 8 KiB for decision, requires `out.ID` non-empty on allow, `Reason` non-empty. | Verified limitation |
| `implementation/internal/authd/daemon.go:965-998` | Decision audit event records `UserID`, username hint, credential info, reservation/quota/connection IDs; no subscription ID. | Verified limitation |
| `implementation/internal/app/authd.go:1265-1588` | Live CP decision authenticates credential → user, evaluates user status/expiry, user-level gaps/quotas/reservations, connection limit via `GetActiveByUser`, returns `ID = user.ID`; quota `disable` mutates user status. | Verified limitation |
| `implementation/internal/app/authd.go:1696-1769,1811-1824` | Snapshot builder emits one `SnapshotUser` per user, one credential, one active subscription (`GetActiveByUser`), user/profile quotas, user reserved/gap. | Verified limitation |
| `implementation/internal/server/authd_internal.go:343-449` | Local CP pushes full `AuthdState` to authd every second via control socket; `BuildAuthdState` result includes per-instance signed snapshots. | Verified existing capability |
| `implementation/internal/agent/authd_sync.go:78-145` | Remote Agent fetches server-scoped state from CP, validates tenant/instance/basic fields, pushes JSON to local authd control socket; skips identical `Revision`; no format/capability negotiation. | Verified limitation |
| `implementation/internal/agent/authd_sync_test.go:41-120` | Existing test covers remote Agent pushing scoped authd state/revision behavior; does not test version/format compatibility. | Verified existing test (not executed) |
| `implementation/internal/authd/daemon_linux_test.go`, `authd_test.go`, `offline_test.go` | Existing tests cover snapshot validation/offline decisions/limited offline fail-closed; no multi-subscription identity tests. | Verified existing tests (not executed) |

### 1.2 Agent usage/online/offline path

| Source | Verified behavior / limitation | Classification |
|---|---|---|
| `implementation/internal/agentproto/protocol.go:296-310` | `UsageEvent` carries `UserID`, no `AuthID`/`SubscriptionID`; strict JSON decoder rejects unknown fields. | Verified limitation |
| `implementation/internal/agentproto/protocol.go:312-329` | `UsageGap.UserID`; `OnlineObservation.Counts map[string]int64` keyed by Core auth ID; no subscription identity type. | Verified limitation |
| `implementation/internal/agentproto/protocol.go:354-365` | `LocalUsageDelta.UserID` exposed to authd offline accounting; no subscription identity. | Verified limitation |
| `implementation/internal/agentproto/protocol.go:402-...` | `DecodeStrict` rejects unknown fields; protocol version baseline `1.0` (`protocol.go:18-20`); heartbeat/enroll include `Capabilities` (`protocol.go:105-165`) but existing authd state sync does not negotiate capabilities. | Verified limitation |
| `implementation/internal/agent/accounting_wal.go:266-335` | WAL treats Core traffic map key as `UserID`; creates `AccountingWALEvent{UserID: userID}`; cursors map keyed by that string; payload hash uses `UserID`. | Verified limitation |
| `implementation/internal/agent/accounting_wal.go:249-428` | Observation processing handles duplicate/invalid auth IDs/gaps/counter resets per auth key; supports arbitrary string keys in cursors but DTOs/CP interpret as user ID. | Verified existing behavior / limitation |
| `implementation/internal/app/accounting_ingest.go:187-229,292-365` | Usage event validation requires `domain.ParseID(ev.UserID)` (UUIDv7), resolves `Users().Get`, unknown auth ID creates `unknown_user` gap and no bytes; event written with `UserID`. | Verified limitation |
| `implementation/internal/app/accounting_ingest.go:515-570` | Online observation resolves auth ID as user ID, upserts `online_sessions` by user. | Verified limitation |
| `implementation/internal/app/accounting.go:814-853,858-889` | Kick task `AuthIDs` is `string(userID)`; session kick endpoint treats `sessionID` as user ID. | Verified limitation |
| `implementation/internal/domain/accounting_m7.go:276-286`; `app/accounting_ingest.go:221-228` | `UsagePayloadHash` canonical format binds `UserID`, no auth/subscription field. | Verified limitation |
| `implementation/internal/store/migrations/sqlite/0003_users_accounting.sql:119-151` | `traffic_usage_events.user_id` FK users; `traffic_usage_buckets` PK includes `user_id`, no subscription_id. | Verified limitation |
| `implementation/internal/store/migrations/sqlite/0006_accounting_quota.sql:63-127` | `quota_reservations`, `usage_resets`, `online_sessions` keyed by user; offline overrun/conflict keyed by user. | Verified limitation |
| `implementation/internal/store/migrations/sqlite/0003_users_accounting.sql:184`; `app/subscriptions.go:233-235` | One active subscription per user; auth decision chooses it via `GetActiveByUser`. | Verified limitation |

## 2. Assessment of Phase 0.1 protocol v2 design

### 2.1 Proposed design (from `docs/soosisvpn/03-multiple-subscriptions-design.md`)
- AuthID = subscription ID for subscription-bound credentials; legacy AuthID = user ID.
- Extend `SnapshotPayload` Format=2 with `Identities []SnapshotIdentity` containing AuthID/UserID/Username/SubscriptionID/user+subscription status/expiry/credential/quota/limits; cache maps username to list and scans proxy identities.
- Extend live CP decision/audit/event with AuthID/SubscriptionID; Agent usage/online/gap/WAL with AuthID; capability names `authd-snapshot-v2`/`usage-auth-id-v2`; CP gates multi-sub state by node capability; upgrade CP first then signed Agent/authd bundles.

### 2.2 Blocking gaps

1. **Snapshot v2 is not a complete wire contract.**
   - No exact JSON field names/types/omitempty/validation rules for `SnapshotIdentity`; current `ValidateSnapshotPayload` strictly checks `Format == 1`, duplicate usernames, quota subjects `user|access_profile`, max users/quotas; old authd rejects Format=2 and unknown fields. Must define full v2 schema, bounds, duplicate AuthID/username/credential rules, quota subject `subscription`, and how legacy `Users`/`Identities` coexist.
   - Must explicitly change `SnapshotCache.users` keying and userpass lookup to handle multiple identities with same username (current validation rejects duplicates). Need define deterministic lookup when multiple identities share username; password uniqueness or credential matching.
   - Need exact signature/canonicalization/size handling (2 MiB `MaxSnapshotBytes`, `MaxControlBodyBytes`, 50k users) for large subscription counts; snapshot format v2 may exceed limits.
   - Need exact `SnapshotFormat`/authd version negotiation: current authd has no capability field in `AuthdState`/snapshot; Agent sync has no capability negotiation. `HeartbeatRequest.Capabilities` exists (`agentproto/protocol.go:156-165`), but design must define how CP records/uses node authd version/capability and what happens if unknown/missing.
2. **Live decision wire contract is incomplete.**
   - `CPDecisionResponse` currently only `ID` (user ID) and no subscription/AuthID fields (`authd/types.go:228-240`); `cpclient.decide` requires `ID` non-empty (`cpclient.go:83-95`); `authd/daemon.go:912-923` maps `resp.ID` to `Decision.UserID`; `writeCallbackDecision` returns `ID` to Core. Need exact field names, validation rules, compatibility behavior for old CP/old authd, and how Core auth ID maps to subscription/user.
   - `Decision`/`DecisionEvent`/audit DTOs need exact new fields and validation; old authd/CP strict decoders reject unknown fields, so mixed-version behavior is fail-closed at best and must be specified.
3. **Agent protocol v2 is incomplete and version boundary unspecified.**
   - Need exact `UsageEvent`/`UsageGap`/`OnlineObservation`/`LocalUsageDelta` v2 JSON schema/field names/requiredness; current `agentproto.DecodeStrict` rejects unknown fields and protocol version is fixed `1.0`; how old/new Agent/CP negotiate or reject must be specified.
   - Need exact `UsagePayloadHashV2` formula/domain version and old/new event acceptance rules; old events use `UserID`, new use `AuthID`/subscription; replay/idempotency/conflict behavior across mixed events must be defined.
   - Need exact WAL cursor/state migration for existing Agent local state (keys currently Core auth ID treated as user ID); how old cursor/event WAL is uploaded/upgraded; gaps for counter resets/new auth IDs; no bytes invented/lost.
   - Need exact offline authd accounting `OfflineLocalState`/`LocalUsageDelta`/`OfflineReservation`/`OfflineOverrunReport`/`OfflineConflictReport` subscription/AuthID fields and reconciliation rules; currently all user-ID-centric.
4. **Capability/rollout gating is not implementable from current design.**
   - No existing mechanism in `authd_sync.go` or CP `BuildAuthdStateForServer` to know node authd version/snapshot format capability; heartbeat capabilities are stored/available? Need verify actual use in `agentgw`/`remote` and define exact capability names, advertisement, storage, gating, downgrade/rollback behavior. Current `agent/authd_sync.go:117-119` skips identical revision without compatibility check.
   - If CP sends Format=2 to old authd, current `ValidateSnapshotPayload` rejects it (`keys.go:106-107`); if old CP receives unknown Agent fields, strict decoder rejects; no graceful mixed-version data path exists. Must define upgrade order, capability gates, explicit compatibility boundary, and rollback (old binary refuses newer schema/format; signed Agent update waves).
5. **Stale snapshot/in-flight behavior and revocation isolation not fully specified.**
   - Existing live path falls back to offline snapshot only on `errCPUnavailable` (`daemon.go:924-928`); in-flight request may complete against old state; snapshot TTL max 900s (`types.go:14-20`, `keys.go:124-130`); stale snapshot could allow revoked/deleted subscription until sync/kick. Need exact max staleness, revocation enforcement strategy (live CP when available, authd snapshot push/kick, connection reservation release, reconciliation), and tests.
   - Per-subscription revocation/deletion must not invalidate sibling subscriptions; requires identity-specific snapshot removal/update, auth ID resolution, reservation release, kick targeting; current snapshot rebuild/revision mechanism is full-state push; need exact change.

### 2.3 Proposed protocol v2 contract (needed corrections)

A complete contract must define at least:

```text
Authd snapshot payload v2 (strict schema, versioned):
  Format = 2
  SnapshotID, TenantID, InstanceID, Version, IssuedAt, TTLSeconds,
  Policy, VerifierPepper
  Identities[]:
    AuthID (UUIDv7), UserID, Username, SubscriptionID?,
    UserStatus, UserExpiresAt?,
    SubscriptionStatus?, SubscriptionExpiresAt?,
    Credential{Kind, Version, Status, ExpiresAt?, VerifierType, Verifier},
    MaxConcurrentConnections, Quotas[], ReservedBytes, GapBlocked
  Legacy Users[] may be omitted for v2; exact dual-format/compatibility rule required.
```

- Quota `SubjectType` must allow `subscription` for v2 (current authd validation rejects it; DB `traffic_quotas` CHECK also rejects it).
- AuthID uniqueness validation; multiple identities per username allowed with exact credential matching rules; duplicate AuthID rejected.
- Bounds for identities/quotas/bytes; max snapshot/control size updated or bounded batching defined; signature covers exact canonical JSON.
- `CPDecisionResponse` v2 fields: `AuthID`, `SubscriptionID?`, `UserID`, `Allow`, `Reason`, credential/reservation/quota/connection fields; exact validation and old/new compatibility matrix.
- `UsageEvent`/online/gap v2 fields and payload hash v2; exact old/new acceptance rules and strict decode behavior.
- Offline accounting v2 DTOs and local ledger keys per AuthID/subscription.
- Capability advertisement/storage/gating and explicit error/fallback behavior when node lacks v2.

### 2.4 Compatibility matrix (current design assessment)

| CP | Authd | Agent | Expected behavior | Status |
|---|---|---|---|---|
| Old | Old | Old | Current single-active-sub behavior; no multi-sub support. | Verified existing design |
| New | Old | Old | Old authd rejects Format=2 (`keys.go:106`); old Agent rejects unknown fields/strict protocol; must not enable multi-sub for these nodes. Capability gate required. | Proposed only / not specified precisely — **Blocking** |
| New | New | Old | New authd v2 may work locally, but old Agent usage/online still sends user IDs; multi-sub attribution impossible; must gate. | Proposed only — **Blocking** |
| Old | New | New | Old CP cannot produce v2 decision fields/snapshot identities or resolve AuthID; must not run new components against old CP for multi-sub; explicit compatibility boundary required. | Proposed only — **Blocking** |
| New | New | New | Intended multi-sub operation; requires all protocol changes/tests. | Proposed design — unverified |
| Rollback new→old | — | — | Old binary refuses newer schema/format; explicit restore/compatibility boundary required; no in-place downgrade proven. | Unverified assumption / blocking rollout plan |

### 2.5 Required upgrade/rollout sequence (proposed)

1. Freeze and implement protocol v2 schemas/capability names and validation tests; define explicit old/new compatibility boundary (likely old nodes cannot serve multi-sub identities; new CP must keep single-sub/legacy behavior until node upgraded).
2. Implement CP acceptance of legacy usage/online/decision inputs and v2 formats (decode both; never silently reinterpret).
3. Upgrade CP/control plane first; verify legacy single-sub operation with old nodes unchanged.
4. Upgrade signed Agent/authd bundles node-by-node/waves (existing signed update mechanism), verify capability advertisement and v2 snapshot/decision/usage on each node; do not enable multi-sub for users linked to unupgraded nodes.
5. Run migration/backfill and enable multiple subscriptions only after capability coverage is verified.
6. Rollback: old binaries cannot parse newer snapshots/schema; rollback requires explicit pre-upgrade backup/restore and stopping new multi-sub writes; define maintenance window/restore procedure. No silent downgrade.

### 2.6 Failure/recovery and race test requirements

- Old authd receives v2 snapshot -> rejects; old snapshot remains active; CP must not mark node ready for multi-sub; alarm/status visible.
- New authd receives v1/legacy state during transition -> exact fallback/upgrade behavior defined and tested.
- CP unavailable/stale snapshot: in-flight auth, revoked/deleted subscription, sibling subscription unaffected; snapshot TTL/expiry; offline limited subscription fail-closed.
- Concurrent subscription expiry/delete vs auth callback; snapshot revision race (old snapshot arrives after new? monotonic version check existing `snapshot.go:95-97`); live vs offline decision race; kick target AuthID correctness.
- Usage event replay/out-of-order/sequence gaps/counter reset/unknown AuthID/forged AuthID; WAL migration old→new; offline accounting reconciliation per AuthID; duplicate event conflict.
- Multi-node: Agent gets scoped state only for its server; stale revision behavior; node upgrade failure/rollback; old/new mixed cluster.
- Real Core/Authd/Agent integration tests (Linux) with two subscriptions same user, independent quota/expiry/connection/usage/kick, plus legacy single-sub clients.

## 3. Conclusion

**Area status: `NOT READY`.** The direction (subscription-scoped AuthID, snapshot v2, usage auth IDs, capability gating) is plausible, but the current Phase 0.1 design does not yet provide a complete, validated protocol contract or an implementable compatibility boundary. Critical blockers are the closed snapshot format validator, duplicate-username rejection, missing exact v2 schemas/validation, missing capability negotiation, incomplete Agent/offline DTO and hash contract, and unproven mixed-version/rollback behavior.
