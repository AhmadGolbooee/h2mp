# 03 — Authd / Agent / Core Re-Audit

**Area verdict: `NOT READY` (partial design resolution)**  
**Evidence:** static inspection of Phase 0.5 doc 02 and actual source; no protocol/runtime tests executed. **NOT VERIFIED**.

## 1. Verified design resolutions

- Snapshot batching/limits (`doc 02 §3`): 2 MiB per signed batch, 32 batches, 64 MiB state, 50k identities/32 quotas; credential array 0..2; exact v2 payload/validation; `AuthdState` batch envelope; atomic cache apply requirement.
- Credential hashing (`§5`): exact v1/v2 userpass prefixes/canonical strings and v2 proxy lookup hash (tenant+secret, uniqueness prevents reuse), verifier type discrimination, AAD v2, no rehash legacy.
- Capability registry (`§2`): separate protocol capability set, new `server_agents` columns, local/remote validation/gating, mismatch handling, OD-10 trust acceptance.
- Online/gap/reservation/kick/sweep isolation (`§6.3`): canonical `online_sessions` auth_id key, per-identity gap scope, per-subscription connection reconciliation, exact kick params/target/idempotency, per-sub sweep semantics.
- WAL/offline v1→v2 migration (`§6.1/§6.2`): exact v2 JSON structure, v1 pending upload-first strategy, no mixed batches, hash selection, offline v2 state.

## 2. Independent findings

### PROTO-05 / NEW-02 — HIGH — PARTIALLY RESOLVED: Protocol v2 negotiation bootstrap deadlock
- **Affected spec:** Phase 0.5 doc 02 §1 table (lines 11-16).
- **Source evidence:** Existing `agentremote/gateway.go:418-423,666-678` strictly decodes `HeartbeatRequest`/`EnrollRequest` and rejects unknown fields/unsupported protocol; `HeartbeatResponse.ProtocolVersion` and `EnrollResponse.ProtocolVersion` always return `agentproto.ProtocolVersion` (`gateway.go:469-470,761-764`) which is `1.0` (`agentproto/protocol.go:18-21`); `ValidateProtocol` currently accepts only `1.x` (`protocol.go:518-520`). Doc 02 says v2 `EnrollRequest`/`HeartbeatRequest` adds new fields and “CP accepts both; responds negotiated `protocol_version`=min(agent,CP max)`. If a new Agent sends those v2 fields to an old CP, old CP strict decoder rejects unknown fields. If it sends v1 shape to a new CP, CP sees agent max=1.0 and negotiates 1.0, so Agent must never send v2 fields. There is no defined pre-v2 capability probe or response advertising CP max version while returning v1.
- **Failure scenario:** In a rolling upgrade with old CP or new CP + new Agent, either new Agent gets 400 schema error from old CP, or new Agent pinned to 1.0 against new CP and capability/Format=2 rollout cannot start; mixed-version upgrade matrix cannot be executed.
- **Required next action:** Define explicit bootstrap: e.g. v1 enroll/heartbeat response includes `supported_protocol_versions`/`max_protocol_version` (additive response field old Agent ignores; old CP simply doesn't advertise 2.0), Agent retries/enrolls/negotiates 2.0 only after seeing support; or separate capability probe endpoint; update exact wire schemas/old CP behavior/tests.

### PROTO-01 / NEW-08 — MEDIUM — PARTIALLY RESOLVED: Remote authd-state transport limits not reconciled in exact source components
- **Affected spec:** Phase 0.5 doc 02 §3.
- **Source evidence:** Doc 02 sets state max 64 MiB and says update CP/Agent state HTTP client/server limits/timeouts. Actual `agentremote/gateway.go:633-635` rejects `authd-state` response `len(res.body) > agentproto.MaxBodyBytes` where `MaxBodyBytes = 64 * 1024` (`agentproto/protocol.go:25`); `agent/remote_client.go:364-368` uses `c.call` whose response read/body limits are bounded by agentproto protocol (inspect `c.call`/client code), and remote gateway request body limit `agentproto.MaxBodyBytes` at `gateway.go:399-403/658-659`. Existing `authd.Config.MaxStateBytes` default 4 MiB and validation `> MaxControlBodyBytes` (`authd/config.go:24,150`) with `MaxControlBodyBytes=8 MiB` (`authd/types.go:27-28`). Doc 02 mentions constants but does not give exact route-specific changes/values for remote GET `/agent/v1/authd-state`, remote Agent response read, local control PUT/get and timeouts, nor tests for >64 KiB state.
- **Failure scenario:** If implementation only raises authd local state but not agentremote response/agent client route limit, any v2 batch state >64 KiB returns HTTP 500 “authd state exceeds transport bound”; remote multi-sub rollout impossible; if limits raised without timeouts, 64 MiB state upload times out at existing 5s Agent sync/2-3s CP coordinator.
- **Required next action:** Specify exact per-route/transport limits and timeout values/files (`agentremote` response/body, remote_client call, agent authd_sync, authd control server, CP coordinator), update tests with >64 KiB/max size fixtures.

### PROTO-06 / NEW-05 — MEDIUM — PARTIALLY RESOLVED: Offline/authd persisted state size limits not updated for v2/multi-sub
- **Affected spec:** Phase 0.5 doc 02 §6.2 (offline ledger v2) and §6.1 (WAL).
- **Source evidence:** Actual `implementation/internal/authd/offline.go:147-155` `persistStateLocked` rejects marshaled offline state > `4*1024*1024` bytes (“authd: offline accounting state too large”); state contains `reservations`, `overruns`, `conflicts`, `LocalMax` keyed per auth/quota/window; v2 adds `auth_id` keys and supports up to 50k identities/32 quotas. Doc 02 §6.2 defines v2 fields but no maximum state size/partition/rotation or error behavior; existing `agent/accounting_wal.go:23,184-198` WAL `maxBytes=16MiB` also not revisited for separate v1/v2 pending arrays. `authd.Config.MaxStateBytes` is snapshot/state body limit, not offline ledger.
- **Failure scenario:** On a populated multi-sub node, offline accounting state exceeds 4 MiB; every offline `DecideOffline` persistence fails -> `ReasonInternalError`/fail closed or drops ability to reserve, causing auth outage during CP outage; WAL backpressure gaps similar.
- **Required next action:** Define offline ledger v2 size bound/partitioning/retention/rotation and exact error behavior; update WAL max bytes/limits for v1+v2 coexistence; add large-state/offline tests.

### PROTO-08 — HIGH — VERIFIED RESOLVED (design) with residual trust acceptance
- **Affected spec:** doc 02 §2; owner OD-10.
- **Source evidence:** Actual authd control socket unit allows `h2mp-agent` and `daemon.go:418-458` checks only UID, `/v1/state` accepts caller `PublicKey`; doc 02 acknowledges trust boundary and requires CP applied-revision verification/mismatch; OD-10 documents residual security acceptance. Design controls are coherent, but owner security sign-off and real Linux cross-UID tests remain required; no claim existing Agent trust removed.

## 3. Hidden user-ID assumptions check

Phase 0.5 covers `online_sessions`, `traffic_usage_events/buckets`, reservations/resets/offline/gaps, kick target/params, snapshot/decision/usage/offline DTOs. Remaining hidden assumptions: `authd/offline.go` state cap (NEW-05); `agentremote/gateway.go`/`agent/remote_client.go` authd-state 64KiB transport cap (NEW-08); `authd/config.go` MaxStateBytes ≤ `MaxControlBodyBytes` constant dependency; `agentremote/gateway.go` enrollment/heartbeat protocol negotiation (NEW-02). Secondary user-scoped app/UI paths in MIG-08 also remain outside authd/Agent but affect implementation.

## 4. Area conclusion

Core v2 design is materially improved and most protocol findings are design-resolved, but v2 negotiation bootstrap is a HIGH deadlock, remote state limit compatibility and offline state cap are unresolved, and no runtime tests exist. **NOT READY**.
