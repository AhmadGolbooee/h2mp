# 04 — Protocol and Transport Final Contract

**Status:** Normative design; **NOT IMPLEMENTED / NOT TESTED / NOT RUNTIME VERIFIED.**  
**Supersedes:** Phase 0.5 doc 02 §§1–3, 6.1–6.2; conflicting Phase 0.3 doc 02; `NEW-02`, `NEW-05`, `NEW-08`, `PROTO-01`, `PROTO-05`, `PROTO-06`.  
**Baseline source facts (static):** existing CP gateway route `/agent/v1/authd/state` (not `/agent/v1/authd-state`); `agentproto.MaxBodyBytes=64 KiB`; `agentproto.DecodeStrict` rejects unknown JSON fields on both requests and responses; `EnrollResponse`/`HeartbeatResponse` return constant `ProtocolVersion="1.0"`; `authd/offline.go` hard cap 4 MiB; `agent/accounting_wal.go` cap 16 MiB; `agentremote/gateway.go` authd-state response checked against 64 KiB; `agent/authd_sync.go` 5s client timeout; `server/authd_internal.go` 2–3s coordinator timeout; `authd.Config.MaxStateBytes` validated against `MaxControlBodyBytes=8 MiB`.

## 1. Protocol negotiation (NEW-02 / PROTO-05)

### 1.1 Wire versions and headers

Version strings: `"1.0"` and `"2.0"` only. JSON `protocol_version` remains a string; `"2"` invalid. New HTTP headers (case-insensitive per HTTP, canonical spelling shown):

| Header | Direction | Value | Meaning |
|---|---|---|---|
| `X-H2MP-Protocol-Versions` | Agent → CP on enroll/heartbeat (optional) | comma-separated subset of `1.0,2.0`, e.g. `1.0,2.0`; max 32 bytes | Agent's supported protocol versions; absent = legacy Agent |
| `X-H2MP-Protocol-Version` | Agent → CP only, on heartbeat/usage/authd-state requests after selection | `1.0` or `2.0`; max 8 bytes | Selected request encoding/decoder for this request |
| `X-H2MP-Supported-Protocol-Versions` | CP → Agent on enroll/heartbeat responses | `1.0,2.0` on new CP; omitted by old CP | CP advertised supported versions; old Agents ignore unknown response headers |
| `X-H2MP-Selected-Protocol` | CP → Agent on heartbeat response when request opted in and CP selects `2.0` | `2.0` or `1.0`; omitted by old CP | CP-confirmed negotiated version for this Agent session |

Rules:

1. **Old Agent ↔ new CP:** old Agent sends exact v1 JSON and no version headers; new CP sees no opt-in, decodes v1, returns exact legacy v1 response body (strict decoder compatible) with optional `X-H2MP-Supported-Protocol-Versions: 1.0,2.0` response header (old Agent ignores headers). Negotiation stays 1.0.
2. **New Agent ↔ old CP:** new Agent always starts with exact legacy v1 JSON body (optionally adding `X-H2MP-Protocol-Versions: 1.0,2.0` request header); old CP ignores the header and returns its exact v1 response with no new headers; new Agent observes no `X-H2MP-Supported-Protocol-Versions`/`X-H2MP-Selected-Protocol` and remains 1.0. It never sends v2 JSON fields to old CP.
3. **New Agent ↔ new CP:** enroll is always v1 JSON body; new CP response is base v1 enroll response fields (strict decoder compatible for old Agents) plus `X-H2MP-Supported-Protocol-Versions: 1.0,2.0`. On first heartbeat, new Agent sends v1 heartbeat JSON body plus `X-H2MP-Protocol-Versions: 1.0,2.0`. New CP returns v1-compatible heartbeat body plus `X-H2MP-Supported-Protocol-Versions: 1.0,2.0` and `X-H2MP-Selected-Protocol: 2.0`. Subsequent requests from new Agent use header `X-H2MP-Protocol-Version: 2.0` and v2 JSON bodies where v2 schema is defined (heartbeat v2 fields, usage v2, authd-state manifest request); new CP selects v2 decoder only when header `X-H2MP-Protocol-Version: 2.0` AND body `protocol_version=="2.0"` (heartbeat/usage) match. Header/body mismatch → 400 `schema_invalid`. New CP accepts `X-H2MP-Protocol-Version: 2.0` only after successful v1 enroll + selection exchange on that Agent certificate/session; otherwise it returns 400 `protocol_not_negotiated` (closed code).
4. **Unsupported version:** explicit request for a version not in CP set (`X-H2MP-Protocol-Version` unknown or body protocol_version unknown) → 426 `protocol_version_unsupported`; new Agent configured `min_protocol=2.0` that does not observe `2.0` support stays v1, fails closed with local `protocol_version_unsupported`, creates no v2-only local state; if already negotiated 2.0 and later sees CP downgrade/no support, it stops v2 usage/state, keeps prior local v2 state immutable/pending (no data loss), and reports `protocol_incompatible` until operator rollback/reset.
5. **Enrollment:** `EnrollRequest` v2-only fields (`protocol_capabilities`, `authd_capabilities`) are sent only in the first v2 heartbeat (not in enroll body), because enroll must remain old-CP-safe. Enrollment token remains single-use; `EnrollResponse` base fields exact legacy schema. v2 heartbeat body carries `protocol_version:"2.0"`, `protocol_capabilities` (subset of closed set), `authd_revision`, `authd_capabilities`; CP validates via `KnownProtocolCapability` and persists in `server_agents` only after valid v2 heartbeat.
6. **Re-probe:** new Agent always performs a v1 heartbeat probe after process restart, certificate rotation, or transport/5xx/404/426 failure before using v2 again. Negotiated version is not persisted as authority across CP restarts; CP restart with old binary must never receive v2 body.
7. **Authd `/health`:** unchanged capability advertisement; v2 authd adds `protocol_version:"2.0"` and `capabilities:["authd-snapshot-v2","authd-offline-accounting-v2"]`. Local CP/Agent check `/health`; old authd lacks fields → v2 not advertised.

### 1.2 Endpoint negotiation table (final)

| Endpoint | v1.0 | v2.0 | Selection |
|---|---|---|---|
| `POST /agent/v1/enroll` | exact existing request/response | same request body as v1 (no v2 fields); response base v1 schema + supported header | v1 body always; header advertisement only |
| `POST /agent/v1/heartbeat` | exact existing request/response | request adds optional `protocol_capabilities`, `authd_revision`, `authd_capabilities`; response same base fields | header+body version `2.0` after selection |
| `POST /agent/v1/usage` | exact existing user_id events | `protocol_version:"2.0"`, `events[].auth_id`, `gaps[].auth_id?`, online by auth_id; no user_id in v2 event | header+body version `2.0`; v1/v2 never mixed |
| `GET /agent/v1/authd/state` | existing `AuthdState` ≤64 KiB | with `X-H2MP-Protocol-Version: 2.0` returns manifest ≤256 KiB (not full state) | header version; old CP ignores header and returns v1 (new Agent only requests v2 after selection) |
| `GET /agent/v1/authd/state/instances/{instance_id}/batches/{index}` | not present (old CP 404) | signed snapshot batch ≤2 MiB JSON; route response cap 4 MiB | only new CP after v2 selection; mTLS + ownership |
| `POST /internal/authd/v1/decision` | exact existing | request `protocol_version:"2.0"`; response v2 fields | authd v2 sends v1 until applied v2 state; CP v2 returns v1 for no-version request |
| `GET /health` authd | existing | adds protocol_version/capabilities | capability detection |
| `PUT /v1/state` authd control | v1 `AuthdState` | v2 batch envelope | local CP/Agent chooses by authd `/health`; strict decode |

### 1.3 Mixed-version/upgrade/rollback matrix

| CP | Authd | Agent | Behavior |
|---|---|---|---|
| old (v1) | old | old | Existing single-sub user-ID behavior; Format=1; AuthID=user ID |
| old | new v2 (v1-compatible) | old | Old CP sees v1 responses; authd supports Format=1 + v2; new features not enabled |
| old | new v2 | new Agent | New Agent probes v1, gets no supported header, stays 1.0; v1 state/usage only; no v2 JSON sent; works |
| new CP v2 feature off | old | old/new | Compatibility adapter; Format=1 legacy shape; multi-sub mutations blocked `protocol_incompatible`; new Agent negotiates v1 because feature off/not selected |
| new CP v2 feature on | old | old | old components negotiate/operate v1; multi-sub remains blocked until capabilities/authd support |
| new CP v2 feature on | new v2 | old | Old Agent v1 only; new CP sends exact v1 state ≤64 KiB / v1 decisions; no v2 fields |
| new CP v2 feature on | new v2 | new Agent | Header selection 2.0; v2 heartbeat/usage/state batches; multi-sub enabled after all nodes fresh + capabilities + applied revision |
| downgrade CP | any | new Agent | No in-place schema downgrade: restore pre-upgrade backup/old binaries; new Agent re-probes v1; any pending v2 WAL/offline data must be uploaded/drained or controlled reset before old CP; old CP never receives v2 body |

Rollout order: CP/schema/feature flag off with compatibility adapter → new Authd/Agent bundles waves → enable flag only after every non-decommissioned node fresh heartbeat (<60s) with both `authd-snapshot-v2` + `usage-auth-id-v2` + required authd capabilities and applied revision evidence. Feature disable allowed only after v2 pending WAL/offline reports drained and Agents re-probe v1; rollback requires pre-upgrade restore boundary. Tests `PROTO-T03`, `PROTO-T09`.

## 2. Authd-state remote/local transport (NEW-08 / PROTO-01)

### 2.1 Limits and constants (exact implementation contract)

| Constant/field | Value | Scope |
|---|---:|---|
| `authd.MaxSnapshotBytes` | 2,097,152 bytes (2 MiB) | One signed snapshot batch JSON envelope (`SignedSnapshot`) |
| `agentproto.MaxBodyBytes` | 65,536 bytes (64 KiB) | Existing routes; legacy `/agent/v1/authd/state` response cap; request body cap except route-specific overrides below |
| `agentproto.MaxAuthdStateManifestBytes` | 262,144 bytes (256 KiB) | v2 manifest response `/agent/v1/authd/state` when v2 selected |
| `agentproto.MaxAuthdStateBatchBytes` | 4,194,304 bytes (4 MiB) | Route response cap for v2 batch endpoint (includes signed JSON envelope; signed batch JSON itself ≤2 MiB) |
| `agentproto.MaxUsageUploadBytes` | 524,288 bytes (512 KiB) | Request body cap for `POST /agent/v1/usage` only |
| `authd.MaxControlBodyBytes` | 67,108,864 bytes (64 MiB) | Local authd control `PUT /v1/state` request/response cap and v2 state logical total |
| `authd.Config.MaxStateBytes` | default 67,108,864; min 65,536; max 67,108,864 | Validated `64 KiB <= MaxStateBytes <= MaxControlBodyBytes` |
| Max identities/instance | 50,000 | Across all batches |
| Max quotas/identity | 32 | Snapshot validator |
| Max credentials/identity | 2 (≤1 userpass, ≤1 proxy_password) | Snapshot validator |
| Max batches/instance | 32 (`batch_index 0..31`, `batch_count 1..32`) | v2 state |
| Max instances per server state | 128 | Manifest/state validator |
| Total state logical JSON | 67,108,864 bytes | CP builder rejects `snapshot_too_large`; authd rejects > cap |
| CP manifest request timeout | 10s | Agent `remote_client` |
| CP batch request timeout | 15s | Agent `remote_client` |
| Agent overall authd sync timeout | 120s | `agent/authd_sync.go` context |
| Local authd control server | ReadHeaderTimeout 3s, ReadTimeout 60s, WriteTimeout 60s, IdleTimeout 30s, MaxHeaderBytes 16 KiB | `server/authd_internal.go` / authd daemon control |
| Local CP coordinator push timeout | 60s | `server/authd_internal.go` |
| Agent local authd push timeout | 60s | `agent/authd_sync.go` |

Implementation must change actual limits at the named source locations only for the named routes; no global `MaxBodyBytes` increase. `gateway.go` request/response reads must use route-specific limit functions (`routeBodyLimit(path, version)`); `remote_client.go` must use `callBounded` with explicit response limit; `authd_sync.go` uses manifest/batch client; `server/authd_internal.go` uses 60s/64MiB; `authd/config.go` validation updated.

### 2.2 v2 manifest and batch endpoint contract

**Manifest:** `GET /agent/v1/authd/state` with mTLS Agent identity, header `X-H2MP-Protocol-Version: 2.0`, no query/body; response `application/json`, no-store, no compression:

```json
{
  "protocol_version": "2.0",
  "tenant_id": "uuidv7",
  "revision": "string1..128",
  "public_key": "base64/hex existing format",
  "state_format": 2,
  "instances": [{
    "instance_id": "uuidv7",
    "instance_name": "string1..64",
    "version": 123,
    "issued_at": "RFC3339 UTC",
    "ttl_seconds": 900,
    "batch_count": 1,
    "batches": [{
      "index": 0,
      "size_bytes": 12345,
      "sha256": "64 lowercase hex",
      "snapshot_id": "string1..128"
    }],
    "manifest_sha256": "64 lowercase hex"
  }]
}
```

Manifest rules: `protocol_version` must be `"2.0"` and `state_format` must be `2`; if response lacks these (e.g. old CP returned v1 state after downgrade) Agent discards it and re-probes v1; ≤128 instances; each `batch_count` 1..32; `batches` length == batch_count, indices 0..n-1 contiguous; each `size_bytes` 1..2,097,152 and equals actual signed batch JSON byte length; `sha256` over exact signed batch JSON bytes; `manifest_sha256` over canonical JSON of instance entry (fields sorted, no whitespace) as defined by implementation; tenant/revision match Agent tenant/server state; only instances owned by Agent's server; total state size sum ≤64 MiB; invalid/oversize/mismatch → 500 `authd_state_manifest_invalid` on CP or Agent rejects and keeps prior cache.

**Batch:** `GET /agent/v1/authd/state/instances/{instance_id}/batches/{index}?revision=<manifest revision>` with same mTLS + header; no request body; response exact signed snapshot JSON batch (Phase 0.5 doc 02 §3/§4) ≤2 MiB; route response cap 4 MiB; headers `ETag: "<revision>:<instance_id>:<index>"`, `Cache-Control: no-store`. Query contract: only `revision` is accepted (1..128 chars, URL-encoded); any other query parameter is rejected 400. Errors: 400 invalid UUID/index/query; 401/403 peer/ownership; 404 not owned/not found; 409 `revision_changed` when `revision` differs from current manifest revision; 500 internal. No redirects/compression.

**Agent fetch algorithm:** fetch manifest (10s) → validate version/tenant/revision/instance count/batches/sizes/hash metadata/total ≤64MiB → for each instance, fetch batches sequentially (15s each, overall sync context 120s) → verify batch JSON length == manifest size_bytes, sha256 matches, snapshot signature, format=2, tenant/instance/version/issued_at/ttl/batch_index/batch_count and identity uniqueness across batches → all-or-nothing apply under cache lock only if revision is newer than current and all instances/batches validated; if revision changed mid-fetch (409/ETag/hash mismatch) discard partial and restart from manifest; max 3 restarts per sync tick; failure keeps prior cache, records safe error/report, retries with backoff 5s→60s; no partial state served; stale limited-subscription fail-closed policy remains.

**Integrity/auth:** mTLS Agent certificate identity + server ownership per instance; signed snapshot verification with state public key; manifest SHA-256 binds sizes/hashes; revision monotonic per instance; no compression/redirect; reject unknown fields strictly; request body none; rate/concurrency per Agent max 4 in-flight requests to avoid amplification; all limits enforced before allocation/read via `io.LimitReader`.

**Local authd control:** `PUT /v1/state` carries full v2 batch envelope ≤64 MiB; authd validates all-or-nothing, applies only newer revision, preserves prior cache on any error; CP/Agent local push uses 60s timeout and bounded reader; authd control UID allowlist unchanged (Agent trusted node boundary, OD-10).

## 3. Offline accounting state and Agent WAL limits (NEW-05 / PROTO-06)

### 3.1 Offline ledger v2 (sharded)

- Directory `stateDir/offline-accounting/v2/` contains `manifest.json` and shard files `shard-00.json`..`shard-31.json`.
- `manifest.json` exact: `{version:2, shard_count:32, revision:int>=0, updated_at:RFC3339, shards:[{index:0..31, file:"shard-00.json", size_bytes:int, sha256:64hex}]}`; manifest ≤16 KiB; checksum over canonical JSON of each shard bytes.
- Shard selection: `sha256(auth_id)` first byte `mod 32`; all reservations/overruns/conflicts/local_max keys for that auth_id live in that shard. `local_max` key string exact `auth_id|quota_id|window_key`.
- Bounds (hard, validated on load and write): per shard serialized ≤2,097,152 bytes; total across shards ≤67,108,864 bytes (64 MiB); identities with offline state ≤50,000; reservations ≤50,000; overruns+conflicts combined ≤50,000; `local_max` keys ≤250,000; auth_id/username/quota/window strings bounded (auth_id UUID, quota_id UUID, window_key ≤64 chars, bytes int64 ≥0); shard record count ≤20,000; manifest revision monotonic. Legacy v1 file `offline-accounting.json` is loaded into v1 arrays then migrated to v2 shards: legacy v1 entries have no auth_id key, so each `LocalReservation{user_id}` maps to the shard computed from `auth_id=user_id` with `legacy:true`; v1 overruns/conflicts/local_max map identically to the `auth_id=user_id` shard; the v1 file is retained read-only as `offline-accounting.v1.json.bak` (not automatically deleted; retention OD-14) and v2 is active.
- Write algorithm: decide/update in memory; marshal touched shard(s) only; if new shard bytes >2 MiB or total >64 MiB or count cap exceeded → abort write, restore in-memory previous state, return explicit `offline_state_limit` (no partial file); write temp file in same dir 0600, fsync file, atomic rename, fsync dir; update manifest atomically temp+fsync+rename with new revision/size/hash; on any I/O error return `offline_state_io_error` and fail closed.
- Load: read manifest ≤16 KiB; validate version/count/index/size/hash; read each shard with limit 2 MiB+1; any missing/extra/corrupt/hash mismatch/limit violation → fail closed `offline_state_corrupt` (do not silently reset/drop); authd reports `offline_state_unavailable`; offline decisions deny new auth/reservations with reason `offline_state_unavailable` (limited and unlimited alike in offline mode; live CP decisions unaffected); CP report includes gap/error `offline_state_corrupt|offline_state_limit`.
- Concurrency/commit: single authd cache lock serializes writes; readers use immutable snapshot; no concurrent shard write. Exact write order: write new shard files with revision suffix `shard-XX.r<rev>.json`, fsync each; write manifest temp file, fsync, atomic rename over manifest referencing new revision, fsync directory; then remove old revision files (cleanup failure is harmless). On load, ignore unreferenced `.tmp` files; any referenced shard missing or size/SHA-256 mismatch fails closed `offline_state_corrupt`. Any disk-full/write/rename error fails closed `offline_state_io_error`; no partial state is accepted. Transient disk usage is bounded to 2×64 MiB + old revision; writes exceeding caps are rejected before rename. Crash before manifest rename leaves old manifest and old revision valid; crash after manifest rename leaves new revision referenced and valid.
- Offline report v2 adds `protocol_version:"2.0"`, `auth_id`/`subscription_id?`, `legacy:bool`, `revision`; CP reconcile accepts v1/v2 exact shapes, idempotent IDs, no double attribution; unknown auth_id → gap no bytes.

### 3.2 Agent WAL files and upload

- Legacy `stateDir/accounting/wal.json` v1 remains unchanged schema and max 16,777,216 bytes; new `stateDir/accounting/wal-v2.json` exact version 2 schema from Phase 0.5 doc 02 §6.1 (pending_events_v2, pending_gaps_v2, recent_acked_v2, cursors by auth_id, online by auth_id, target_baselines) with max 33,554,432 bytes (32 MiB), max 100,000 pending v2 events, max 10,000 pending gaps, max 100,000 recent_acked IDs; per event serialized ≤4 KiB; total v1+v2 ≤48 MiB; legacy v1 pending events/gaps still in `wal.json`; if both files exist load both; if v1 file absent treat empty; `wal-v2.json` absent create empty on first v2 write.
- Atomic write: temp file same dir 0600, fsync, rename, fsync dir; bounded decode via `io.LimitReader` and strict JSON; corrupt/oversize/partial → fail closed `wal_corrupt`/`wal_limit`; do not drop or upload partial. Agent reports error, stops new local observations and returns `wal_backpressure` for new reservation attempts (fail closed for limited subscriptions, no unacked loss); existing sessions unaffected. When overflow occurs, Agent records the local error and enqueues a CP gap event `wal_backpressure` if it fits within existing gap bounds without growing the WAL; if it cannot be persisted, Agent reports `wal_backpressure` via heartbeat/error metric; no silent drop.
- Upload: v1 pending batches first (1..64 events, exact v1 JSON, no v2 header or `X-H2MP-Protocol-Version: 1.0`), durable ack removes v1 events; only when v1 pending empty, v2 batches `protocol_version:"2.0"` with `X-H2MP-Protocol-Version: 2.0`, 1..64 events or 256 KiB request body whichever first; `POST /agent/v1/usage` request cap 512 KiB route-specific; never mix v1/v2 in one request; retries/acks/cursors/recent_acked per Phase 0.5 doc 02; no invented/double bytes; CP resolves auth_id; unknown → gap; v1 legacy mapping unchanged.
- Migration v1→v2: existing `wal.json` remains v1 file (not rewritten to v2) to preserve old-CP rollback; new v2 data written to `wal-v2.json`; both coexist; legacy v1 upload first; tests verify old CP can still ingest v1 while v2 pending not sent to old CP.

## 4. Snapshot/validator contract references

The Phase 0.5 doc 02 §4–§6.3 contracts remain normative except where superseded above: payload v2 exact fields, credential hashes, multiple credential kinds, capability registry, CP decision v2, online/reservation/kick/gap/sweeps, staleness bounds. Phase 0.7 corrections: endpoint path `/agent/v1/authd/state`; transport limits/timeouts; quota `origin_key`/multiple same-period subscription quotas; `KickUser` enumerated subscription targets; no user-wide reservation; no 7-day deletion. Tests in `08-acceptance-test-matrix.md`.

## 5. Error codes (closed)

`protocol_version_unsupported` (426), `protocol_not_negotiated` (400), `schema_invalid` (400), `protocol_incompatible` (409/503 gating), `snapshot_too_large` (500/409), `authd_state_manifest_invalid` (500), `authd_state_batch_invalid` (500), `revision_changed` (409), `wal_backpressure` (local/report), `wal_corrupt` (local fail-closed), `wal_limit` (local), `offline_state_limit` (local), `offline_state_corrupt` (local), `offline_state_io_error` (local), `unknown_auth_id` (gap only, no bytes). Error responses use `Problem` `{code,message,request_id,retryable}` with no secret/internal detail.

## 6. Verification requirements (specified only)

`PROTO-T01` snapshot/limits/partial reject; `PROTO-T03` capability/negotiation mixed-version; `PROTO-T04` WAL v1/v2 migration/upload/offline; `PROTO-T07` remote manifest/batch limits/timeouts/auth/integrity/DoS; `PROTO-T08` local control 64MiB/timeouts; `PROTO-T09` old/new negotiation matrix; `PROTO-T10` offline shard cap/corruption/recovery; `PROTO-T11` WAL split caps/backpressure/corruption. All **not implemented/executed**.
