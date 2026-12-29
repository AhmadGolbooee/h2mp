# 02 — Normative Authd/Agent Subscription-Aware Protocol v2

> **Phase 0.5 authority note:** Superseded/amended by `docs/soosisvpn/phase-0.5-design-remediation/02-authd-agent-protocol-remediation.md` for exact protocol versions (`1.0`/`2.0`), snapshot batching/limits, `credentials` array and credential hash v2/proxy lookup, capability registry and `server_agents` columns, WAL/offline v1→v2 migration, online/reservation/kick/gap/sweep isolation and stale bounds. Phase 0.5 prevails on conflicts (including `"2"` vs `"2.0"` and `subscription_key` references).

**Status:** Specified design correction. Not implemented, not tested, not runtime verified.

This resolves Phase 0.2 critical blocker 2. It defines exact v2 wire contracts, validation, capabilities, mixed-version behavior, rollout and rollback boundaries. Historical Phase 0.1/0.2 descriptions are superseded where they are less precise.

## 1. Compatibility principles

- Existing v1 behavior remains the baseline for old components: `authd.SnapshotFormat = 1`, `agentproto.ProtocolVersion = "1.0"` (`implementation/internal/authd/types.go:12-20`, `implementation/internal/agentproto/protocol.go:18-21`).
- **No silent format mixing:** current `authd.ValidateSnapshotPayload` rejects `Format != 1` (`authd/keys.go:105-108`), rejects duplicate snapshot usernames (`keys.go:149-157`), and only accepts quota subjects `user|access_profile` (`keys.go:178-180`). Current Agent/CP strict JSON decoders reject unknown fields (`agentproto/protocol.go:402+`, `server/authd_internal.go:215,251`; `authd/cpclient.go:77`).
- **Feature gating:** multi-subscription identities/usage/auth IDs are enabled only when every node serving the affected user subscriptions advertises/verifies v2 capability. Until then, CP behaves as legacy v1 (single active subscription per user, AuthID=user ID) and rejects multi-subscription-dependent mutations with `protocol_incompatible`.
- **No in-place downgrade after v2 data:** old authd rejects snapshot format 2; old binary rejects newer schema. Rollback requires explicit pre-upgrade restore/stop boundary (see §8).
- `AuthID` definition: subscription-bound identity → `AuthID = subscriptions.id` (UUIDv7); legacy user-bound identity → `AuthID = users.id` (UUIDv7). AuthID is the Core auth callback ID returned to Hysteria 2. It is unique per active identity in a tenant/instance snapshot.

## 2. Capability advertisement and negotiation

### 2.1 Authd capabilities

Add to authd `/health` response (local control API) and `authd.HealthResponse`:

```json
{
  "ready": true,
  "protocol_version": "2.0",
  "capabilities": ["authd-snapshot-v2", "authd-offline-accounting-v2"],
  "instances": []
}
```

- Authd binary version/build determines support; `/health` is authoritative for local Agent.
- `InstanceHealth` and `StateApplyResponse` remain otherwise compatible; `StateApplyResponse` adds optional `applied_snapshot_formats` / `accepted_protocol_version`.

### 2.2 Agent capabilities and CP gating

- Agent `HeartbeatRequest.Capabilities` (`agentproto/protocol.go:156-165`) must include:
  - `authd-snapshot-v2` iff local authd `/health` reports `authd-snapshot-v2` and local Agent binary supports v2 DTOs;
  - `usage-auth-id-v2` iff Agent binary supports v2 usage/online/offline DTOs/WAL/hash. Both capabilities must be advertised/verified together for multi-sub enablement; partial capability = incompatible.
- CP stores/updates capabilities in existing `server_agents.capabilities` (`0002_servers_instances_ops.sql:27-42`) and exposes server/agent compatibility status.
- Local Mode A/standalone: server binary and authd binary are installed from the same signed bundle; server checks authd `/health`/version at startup and periodically; if local authd lacks v2, CP stays legacy/v1 mode and blocks multi-sub enablement.
- Remote node: CP `BuildAuthdStateForServer` checks the server's stored agent capabilities and last heartbeat freshness. If v2 verified and feature enabled → emit v2 snapshots; otherwise emit legacy v1 state for legacy single-sub behavior and mark `multi_subscription_ready=false`.
- CP mutation gates:
  - Enable multi-subscription feature/backfill completion requires all active nodes (local + remote servers used by subscriptions) v2 verified; otherwise block with structured error and operator-visible status.
  - Creating a second active subscription, adding subscription-bound credentials, or linking a profile/instance to a v2-only identity on a non-v2 node returns `protocol_incompatible`.
  - Admin UI/diagnostics show node capability/version and why blocked.
- New Agent→CP state observation: Agent must report local authd applied state revision and `/health` capability in `HeartbeatRequest` (add optional `authd_revision`, `authd_capabilities` fields; protocol v2). CP uses it for outbox/reconciliation (doc 03).

## 3. Authd snapshot payload v2 (normative)

### 3.1 JSON schema (strict; exact field names)

```json
{
  "format": 2,
  "snapshot_id": "string 1..128",
  "tenant_id": "uuidv7-string",
  "instance_id": "uuidv7-string",
  "version": 123,
  "issued_at": "RFC3339 UTC",
  "ttl_seconds": 900,
  "policy": {
    "mode": "http",
    "fail_closed": true,
    "offline_snapshot_ttl_seconds": 900
  },
  "verifier_pepper": "64 lowercase hex chars",
  "identities": [
    {
      "auth_id": "uuidv7",
      "user_id": "uuidv7",
      "username": "1..64 normalized lowercase",
      "subscription_id": "uuidv7 or omitted/null for legacy identity",
      "user_status": "active|disabled|expired|quota_exceeded|deleted",
      "user_expires_at": "RFC3339 UTC or omitted/null",
      "subscription_status": "active|expired|quota_exceeded|revoked (omitted/null for legacy identity)",
      "subscription_expires_at": "RFC3339 UTC or omitted/null",
      "credential": {
        "kind": "userpass|proxy_password",
        "version": 1,
        "status": "active",
        "expires_at": "RFC3339 UTC or omitted/null",
        "verifier_type": "argon2id|hmac-sha256",
        "verifier": "string bounded"
      },
      "max_concurrent_connections": 0,
      "quotas": [
        {
          "id": "uuidv7",
          "subject_type": "subscription|user|access_profile",
          "period": "daily|weekly|monthly|total",
          "limit_bytes": 0,
          "reset_anchor": "RFC3339 UTC second precision",
          "action": "disable|block_auth|notify_only",
          "baseline_used_bytes": 0,
          "window_start": "RFC3339 UTC or omitted",
          "window_end": "RFC3339 UTC or omitted"
        }
      ],
      "reserved_bytes": 0,
      "gap_blocked": false
    }
  ]
}
```

### 3.2 Validation rules

- `format` must equal 2 for v2. **Do not include legacy `users` array in v2**; v2 payload has exactly `identities` (strict decoder rejects unknown fields). A v2 identity with `subscription_id` absent is legacy user-bound identity and must have `auth_id == user_id`, `subscription_status`/`subscription_expires_at` absent, and quotas subject `user|access_profile`; a subscription-bound identity must have `subscription_id != ""` and `auth_id == subscription_id`, `subscription_status` present, quotas for that identity must use `subject_type='subscription'` (validator rejects user/access_profile quota entries in subscription-bound identity to prevent shared quota leakage; legacy identity uses user/access_profile).
- `auth_id` must be unique across identities; `(username)` may repeat across identities (multiple subscriptions same user). For same username, each identity must have distinct verifier/lookup uniqueness; service must ensure distinct passwords for userpass. Validator rejects duplicate `(username, credential.verifier)` and duplicate proxy lookup verifier values. `user_id`, `username` rules as current; max identities ≤ 50,000, max quotas per identity ≤ 32 (may be raised with coordinated size limit); total payload ≤ existing `MaxSnapshotBytes` unless paired authd/Agent release explicitly raises bounds; verify exact bound with coordinated tests.
- `SnapshotCache` changes:
  - `usernames map[string][]SnapshotIdentity` (not `map[string]SnapshotUser`);
  - proxy lookup scans all identities with `credential.kind=='proxy_password'` and verifies lookup hash;
  - `decideUserpass` iterates identities for username and verifies each active credential (Argon2id or HMAC v2); exactly one match required; multiple matches → `ReasonBadCredential` (never pick arbitrary); no match → dummy work + bad credential;
  - `Decision` carries `AuthID`, `UserID`, `Username`, `SubscriptionID?`, `CredentialKind`, `CredentialVersion`, `ReservationID`, `QuotaAction`, `ConnectionReservationID`.
  - For subscription-bound identity, eligibility checks: account-level `user_status`/`user_expires_at` (disabled/deleted/expired account denial) **and** `subscription_status=='active'` and `subscription_expires_at` future; ownership consistency; quota subject already per identity; max connections as existing; offline limited subscription fails closed when live authority unavailable.
- `SnapshotQuota` validation additions: `subject_type` accepts `subscription`; window/period/TTL rules unchanged; baseline used bytes non-negative; duplicate quota IDs rejected per identity.

### 3.3 Credential lookup hash v2 (backward compatibility)

- Legacy credentials keep stored `lookup_hash` values untouched and verification functions accept legacy derivation (current HMAC derivation uses tenant/user/kind/version and password; proxy lookup uses `ProxyLookupHash(pepper, tenant, auth)`).
- New subscription-bound HMAC credentials must include `subscription_id` in credential derivation/AAD to prevent cross-subscription hash reuse: define `CredentialLookupHashV2(pepper, tenant, userID, subscriptionID, kind, version, secret)` and `ProxyLookupHashV2(pepper, tenant, subscriptionID, secret)` (exact string domain prefix e.g. `h2mp:credential:v2|...`; implementation must define canonical form and `.version`/hash prefix marker so v1 vs v2 verification is unambiguous). Existing HMAC verifiers retain legacy verification path; new v2 verifiers use v2 path. Credential AAD for encrypted secret includes subscription ID for new credentials. No rehash of existing credentials is possible without plaintext; migration preserves them.

## 4. Live CP decision protocol v2

### 4.1 CP decision request/response

`CPDecisionRequest` v2 adds optional `protocol_version:"2"` and `auth_capabilities` omitted; old requests omit these fields. Strict decoding on CP v2 must accept both old and v2 request shapes (separate decoder path/known compatibility; do not silently accept unknown fields).

`CPDecisionResponse` v1 unchanged exactly (old authd expects only legacy fields, strict decoder rejects unknown fields). `CPDecisionResponse` v2 (returned only when request `protocol_version=="2"`):

```json
{
  "allow": true,
  "id": "uuidv7 (Core auth ID = AuthID)",
  "auth_id": "uuidv7",
  "user_id": "uuidv7",
  "subscription_id": "uuidv7 or omitted",
  "username": "...",
  "credential_kind": "...",
  "credential_version": 1,
  "reason": "ok",
  "reservation_id": "...",
  "quota_action": "...",
  "connection_reservation_id": "..."
}
```

- For subscription-bound identity, `id == auth_id == subscription_id`; legacy identity `id == auth_id == user_id`, `subscription_id` omitted.
- Validation: allow requires non-empty `id`, `auth_id`, `user_id`, reason; subscription-bound allow requires `subscription_id` equal `auth_id`; reasons use existing closed set plus subscription-specific reasons where needed (`subscription_expired`, `subscription_revoked`, `subscription_quota_exceeded`, `subscription_not_found`; add to safe reason enum). Core callback response remains `{ok,id}` with `id=AuthID`.
- CP live decision resolves credentials:
  - userpass: parse username/password, look up user, iterate active credentials across subscription-bound and legacy; verify password; matching credential determines subscription (must be active/eligible); ambiguous multiple active credentials matching same password must be rejected/denied and reported (prefer enforce unique passwords);
  - proxy: lookup credential by v2/v1 hash; legacy hash identifies user-bound credential; v2 hash identifies credential/subscription directly;
  - subscription-bound: enforce account user status/deleted/disabled/account expiry + subscription status/expiry + gaps + subscription quotas + reservations + connection slot; quota `disable` sets subscription status `quota_exceeded` (not user status) and queues kick for AuthID only; expiry/revocation denial targets only that identity.
  - legacy user-bound: preserve existing user-level behavior (AuthID=user ID) for single-sub/no-sub legacy compatibility.
- CP decision audit/event v2 adds `auth_id`, `subscription_id`; authd `DecisionEvent` v2 adds same; existing old authd/CP events remain legacy. Audit metadata redaction/no secrets.

### 4.2 Internal authd CP decision compatibility

- New authd v2 sends `protocol_version:"2"`; new CP returns v2 response. Old authd sends no version; new CP returns exact v1 response (no extra fields) preserving old strict decoder. Old CP receiving v2 request: layout of new request field `protocol_version` would be rejected by old CP strict decoder (`agentproto.DecodeStrict` used in `authd_internal.go:215`); therefore **new authd must not be deployed before CP v2** and CP v2 capability gate must reject/roll out in order. Upgrade CP first.
- New CP decision handler must validate `protocol_version` and select exact response shape; tests both shapes.

## 5. Agent usage/online/offline protocol v2

### 5.1 Usage and online DTO v2 (strict)

Add `protocol_version:"2"` to `UsageUploadRequest`; CP v2 accepts request without field as legacy v1, with field `"2"` as v2. v2 shapes:

```json
UsageEventV2 {
  event_id, agent_sequence, instance_id,
  auth_id: "uuidv7",              // required, replaces user_id semantics
  tx_bytes, rx_bytes, window_start, window_end,
  counter_reset, source, restart_id?, payload_hash
}
```
- v1 events keep `user_id` (UUIDv7) exactly as today; v2 events use `auth_id` and omit `user_id`. CP strict validation rejects a v2 request containing v1 user_id events or both/missing identifier; CP accepts v1 request with legacy events only. No mixed event shapes in one request (simpler deterministic validation); Agent sends v2 batches after upgrade.
- `UsageGapV2`: adds optional `auth_id` (required when user-specific for v2); `OnlineObservation` remains `{instance_id, counts:{auth_id:count}, observed_at}` with keys interpreted as AuthID in v2 requests.
- `UsagePayloadHashV2`: canonical string `h2mp:usage:v2|<event_id>|<agent_sequence>|<instance_id>|<auth_id>|<tx>|<rx>|<counter_reset>|<source>|<restart_id>|<window_start RFC3339Nano UTC>|<window_end>` SHA-256 hex. CP verifies v1 hash for v1 events, v2 hash for v2 events; never reinterpret.
- Agent WAL v2:
  - Cursors are keyed `(instance_id, auth_id)` and `AccountingWALEvent` carries `auth_id`. Old WAL state (cursors keyed legacy auth ID/user ID, pending v1 events) is preserved and uploaded as legacy v1 batches to CP v2; it is never rewritten. New observations after upgrade use Core auth IDs from the v2 snapshot (subscription ID for subscription identities; user ID for legacy identities). CP `ResolveAuthID` deterministically looks up `subscriptions.id` first (any status; validates tenant/instance ownership), then treats the value as a legacy user ID and looks up `users.id`; UUIDv7 identifiers are globally distinct so a value cannot resolve to both. CP v2 `IngestUsageBatch` parses v2 `auth_id`, resolves subscription when found else legacy user, and stores the event with resolved `user_id` NOT NULL and `subscription_id` nullable. Unknown `auth_id` records a gap (`unknown_auth_id`/`unknown_user`) and invents no bytes. Quota/usage applies to the subscription identity when `subscription_id` is non-null, otherwise to the legacy user.
  - Online observation v2: same resolution; upsert `online_sessions` keyed auth_id/subscription_key; connection reservations reconciliation operates per subscription.
- Offline accounting v2 DTOs:
  - `OfflineLocalState`/`LocalUsageDelta` add `auth_id`, optional `subscription_id`, key deltas by auth_id; `OfflineReservation` adds `auth_id`/`subscription_id?`; `OfflineOverrunReport`/`OfflineConflictReport` add `auth_id`; report adds `protocol_version:"2"`.
  - authd offline ledger keys reservations/overruns/conflicts by `auth_id` and enforces snapshot identity quotas/max connections; CP reconcile accepts legacy report (v1) and v2 report (exact shape), maps auth_id to user/subscription, validates; no double attribution; legacy report maps user_id legacy identity. Limited subscription offline behavior remains fail-closed when live authority unavailable; offline ledger per auth ID isolates siblings.
- Kick: CP must enqueue `AuthIDs` using AuthID(s); subscription deletion/refund/expiry enqueues only affected AuthID for subscription; `KickUser` enumerates all current subscription AuthIDs + legacy user AuthID; `KickInstanceSession` accepts AuthID and verifies existence as subscription identity or legacy user identity; audit metadata records auth_id/subscription_id/user_id.

## 6. Mixed-version compatibility matrix (normative)

| CP | Authd | Agent | Behavior |
|---|---|---|---|
| v1 | v1 | v1 | Existing current behavior; one active subscription per user; AuthID=user ID. |
| v2 (feature off) | v1 | v1 | CP accepts legacy single-sub; sends Format=1 snapshots; rejects multi-sub enablement with `protocol_incompatible`; legacy flows unchanged. |
| v2 (feature on requested) | v1 on any required node | v1 | **Blocked**: feature enable/multi-sub mutations rejected; node shows incompatible; CP never sends Format=2 to v1 authd. |
| v2 | v2 | v1 | **Blocked for multi-sub:** Agent cannot send v2 AuthIDs; CP must not enable multi-sub for nodes without both capabilities. During rollout, v2 authd supports both snapshot formats and emits legacy user-ID decisions when CP sends Format=1, and subscription AuthID decisions when CP sends Format=2; capability is advertised but CP gates multi-sub enablement. |
| v2 | v2 | v2 | Full multi-sub identity/auth/usage/offline support. |
| v1 | v2 | v2 | **Unsupported** after multi-sub enabled: old CP cannot produce v2 responses/snapshot identities; must not deploy new authd/Agent before CP v2. If encountered, old CP strict decoder rejects new request fields; fail closed; rollback restore required. |
| any rollback after v2 data | old binaries | old binaries | **Unsupported in place**: old authd rejects Format=2, old binary refuses newer schema; requires stop, restore pre-upgrade backup + old binaries + reinitialize node authd/agent state; no downgrade migration. |

## 7. Upgrade/rollout sequence (normative)

1. Implement/test v2 schemas/capabilities/legacy compatibility while feature flag off; freeze contract tests.
2. Upgrade H2MP control plane/schema/backfill (doc 01) with the multi-sub feature flag off. CP v2 runs an explicit **legacy compatibility adapter** for any required node not yet v2-verified (v1 authd and/or v1 Agent): CP emits Format=1 snapshots containing a legacy user identity (`AuthID=user ID`) with the single active subscription's effective credential/quota/expiry metadata in v1 shape; CP returns exact v1 decision shape for legacy authd; CP resolves legacy Agent usage/online events by user ID to the user's single active subscription for quota/accounting. Multi-subscription creation/enablement and Format=2 state remain blocked while any required node lacks v2 capabilities. Backfill may run in this stage because the adapter preserves legacy credential/link behavior deterministically (old nodes still see at most one active subscription per user).
3. Upgrade node Agents/authd in signed-bundle waves; Agent checks local authd capabilities; heartbeat updates CP readiness.
4. Once all required nodes are v2-verified and the compatibility adapter is verified, enable the multi-sub feature flag. New authd snapshots use Format=2 with subscription AuthID; each node's full snapshot revision replaces its previous v1 state; verify per-node AuthID switch and usage cursor/gap behavior. No node serves mixed v1/v2 identity shapes for an identity after its snapshot switch.
5. Test the rollback/restore boundary. Because schema migrations are forward-only and old binaries reject newer schema/Format=2, reverting binaries or data requires: stop services, restore the pre-upgrade encrypted backup (or full post-v2 restore boundary) with old binaries, reinitialize external node state as specified, and verify integrity. There is no in-place schema/protocol downgrade.

## 8. Stale snapshots, in-flight auth and revocation

- Existing fallback rule: live CP unavailable (`errCPUnavailable`) → offline snapshot until TTL max 900s (`authd/daemon.go:910-946`, `keys.go:124-130`); other CP errors fail closed. Preserve.
- Bounded staleness: live CP revocation/expiry/delete updates DB and queues Authd state sync + Agent kick (doc 03); push interval local ~1s (`server/authd_internal.go:416-449`), remote Agent sync interval ~15s (`agent/authd_sync.go:34-45`) + kick task; document maximum expected staleness and require reconciliation. Live authd uses CP live decision when reachable, so CP DB denial is immediate for new auth (except CP unavailable fallback).
- In-flight auth with old snapshot: snapshot version monotonic (`snapshot.go:95-97`); old snapshot remains valid until replacement/TTL; revocation may not affect an already-established stream until kick; kick targets AuthID; tests define acceptable bounded window and verify sibling unaffected.
- Limit concurrency/rate semantics unchanged; snapshot expiry/version checks remain.

## 9. Failure/recovery and required tests

- Old authd rejects v2 snapshot → previous valid snapshot retained; CP records sync error, no multi-sub enablement; test.
- CP unavailable/timeout (1s client timeout `cpclient.go:24-37`) → offline snapshot/accounting; limited subscription fail-closed; old/new offline report compatibility; no sibling leakage.
- Agent/CP version mismatch/strict decode failure → fail closed/observable; no misattribution.
- WAL old→v2 migration: pending v1 events uploaded as v1; new v2 events separate; cursors/resets/gaps preserve bytes; no double attribution.
- Subscription deletion/revocation/expiry with two subs same user: only affected AuthID removed/kicked; sibling remains auth/usage; connection reservations correct; snapshot rebuild full revision.
- Multi-node: scoped state only own server; capability propagation; upgrade waves; network partition/reconnect reconciliation; rollback restore.
- Required exact tests listed in `08-acceptance-test-matrix.md`; none executed in Phase 0.3.
