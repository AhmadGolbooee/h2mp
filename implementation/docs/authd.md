# M6 Auth Daemon, Users & Official Core Authentication

This document describes the M6 implementation: independent `h2mp-authd`,
official Hysteria Core HTTP callback integration, signed offline policy
snapshots, client users/credentials/access profiles/authentication policies,
and the approved security boundaries. It does not authorize or describe M7
traffic accounting, quota enforcement, sessions/kick, M8 subscriptions or UI,
or any later milestone.

## 1. Approved architecture decisions implemented

1. **Per-instance callback secret via URL userinfo (`1-A`).** Core's
   `auth.http.url` is rendered as
   `https://<instance-id>:<instance-secret>@127.0.0.1:<port>/auth`.
   Go's HTTP client (used by the pinned Core binary) converts URL userinfo into
   the standard `Authorization: Basic base64(instance-id:secret)` header. Authd
   requires that exact Basic credential on every callback and compares the
   instance id/secret verifier in constant time. The per-instance secret is
   32 CSPRNG bytes (base64url), independent per instance, generated only by
   the CP secure config path, stored encrypted in the existing config document
   envelope, and redacted from API responses/logs/audit/errors/status. M5 URL
   validation was minimally extended to accept/validate userinfo (`/auth` and
   loopback HTTPS/port rules preserved; `insecure:true` forbidden).
2. **Instance-scoped TLS trust (`2-A`).** Authd owns a local ECDSA P-256 CA
   (`/var/lib/h2mp-authd/pki/ca.key`, `0600`) and per-instance ECDSA P-256
   server certificates with IP SAN `127.0.0.1` and DNS SAN `localhost`
   (90-day validity, renewed within 30 days of expiry). Only the public CA
   certificate is published to `/run/h2mp-authd/ca.pem` (`0644`);
   `h2mp-instance@.service` sets `SSL_CERT_FILE=/run/h2mp-authd/ca.pem`.
   No OS trust-store mutation and no `insecure:true` is used. Actual pinned
   Core E2E verifies valid CA/SAN trust, wrong CA rejection, and behavior when
   authd is unavailable; PKI tests verify untrusted CA and expired certificates.
3. **Offline authentication policy (`3-A`).** Snapshots are Ed25519-signed
   (key derived from the existing M2 master key, domain-separated label), with
   format/identity/version/TTL/skew checks, TTL cap 900 s, maximum future skew
   60 s, fail-closed at/after wall or monotonic deadline, no snapshot deny,
   safe replacement (an invalid update leaves the prior valid snapshot), and
   `0600` cache files. Existing authenticated Core sessions continue because
   Core only calls authd for new QUIC connections. M6 does **not** calculate
   usage, enforce quotas, reserve traffic, sweep, or call Core `/kick`.
   Administrative user status `quota_exceeded` is rejected as a status only.
4. **Per-instance listeners (`4-A`).** One `h2mp-authd` process/unit per node
   serves one separate loopback HTTPS listener per HTTP-auth instance, each
   with its own port, callback secret verifier, TLS certificate, signed
   snapshot cache, rate-limit buckets, concurrency semaphore, counters and
   health/readiness state. Listener bind failures, invalid snapshots or rate
   limits for one instance do not affect others. Ports are allocated from
   `20000-29999` through the existing `port_allocations` table
   (`protocol=tcp`, `purpose=adapter`) and conflicts are rejected; duplicate
   ports in pushed state are structurally rejected.

## 2. Auth daemon lifecycle and independence

- Binary/unit: `cmd/h2mp-authd`, `internal/authd`, unit
  `h2mp-authd.service`; unprivileged user `h2mp-authd`, `Group=h2mp` (to reach
  the CP local socket), no capabilities, `NoNewPrivileges`, `ProtectSystem=strict`,
  `RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX`, `MemoryDenyWriteExecute`,
  `PrivateTmp`, `UMask=0077`.
- Fixed paths: config `/etc/h2mp-authd/authd.json` (strict JSON, owner-only
  `0600`); state `/var/lib/h2mp-authd` (`0700`); runtime
  `/run/h2mp-authd` (`0755`, CA public cert/control socket only); CP socket
  `/run/h2mp/authd.sock`; internal authd control socket
  `/run/h2mp-authd/control.sock` (`0660`, group `h2mp`, peercred restricted to
  configured allowed UID(s) via repeatable `--control-allowed-user` (`h2mp` for
  the standalone CP and `h2mp-agent` for remote Agent state push).
- Independence: authd does not import/embed Agent or helper execution code,
  does not require the Agent process, and loads persisted listener/snapshot
  state from its private state directory on restart. Stopping/restarting the
  Agent does not affect authd. Stopping the CP makes authd fall back to the
  signed snapshot until TTL (fail closed after); authd restarts from its cache
  and remains able to authenticate while CP is down until snapshot expiry.
  Stopping authd denies new callback authentication but does not terminate
  existing authenticated Core sessions; Core remains active.
- Background CP synchronization loop pushes signed state to authd over the
  control socket (default 1 s interval, configurable) and updates instance
  readiness. `core.config.apply` for HTTP-auth instances calls
  `EnsureInstance`, which synchronously pushes state and verifies that the
  target listener is ready before enqueuing the Agent operation.
- Logging is structured/secret-safe; audit decisions are queued in a bounded
  local JSONL file (`audit-queue.jsonl`, `0600`) and flushed in batches to the
  CP protected internal socket, which appends them to the existing M2
  tenant-scoped hash-chained audit log.

## 3. Exact Core callback contract

Verified from pinned source (`repositories/apernet-hysteria` commit
`9e099131c474a699d2c310bab676d0d717c497f0`):

- `POST /auth` with `Content-Type: application/json`; JSON body exactly
  `{"addr": string, "auth": string, "tx": uint64}`. `addr` is the
  Core-observed QUIC peer address (`conn.RemoteAddr()`), `auth` is the client
  authentication string, `tx` is the client-declared receive bandwidth.
- Response on valid callback requests: HTTP 200 JSON `{"ok": bool, "id": string}`.
  On success `id` is the stable client user UUID (Core stores it as `authID`
  for traffic/online mapping); on denial `{"ok":false,"id":""}`. Every denial
  reason returns the same external response so users cannot be enumerated.
- Rejections: non-POST `405`, non-`/auth` `404`, missing/wrong Basic auth
  `401`, wrong Content-Type `415`, malformed/duplicate-key/missing/invalid-type
  JSON `400`, oversized body `>4096` bytes `413`, concurrency saturation `503`.
  Core treats any non-200/TLS/JSON error or `ok:false` as authentication
  failure and denies the connection. Authd bounds processing to 2 s (Core
  timeout is 10 s, no retries).
- Callback frequency: once per QUIC connection at the initial auth request
  (`h.authenticated` guard); not per stream and not per user session.
- TLS: listener is `127.0.0.1:<port>` HTTPS only with `insecure:false` and a
  per-instance certificate signed by the authd local CA trusted by Core via
  `SSL_CERT_FILE`.
- Basic Authorization proof: actual pinned Core E2E passed authentication
  through authd with the generated URL userinfo credential; direct callback
  tests showed missing/wrong Basic -> 401, wrong instance secret -> 401, wrong
  user credential -> 200 `ok:false`, valid -> 200 `ok:true` with user UUID.

## 4. User authentication and credential model

- Entities reuse existing M1 tables: `users`, `user_credentials`,
  `access_profiles`, `authentication_policies`, `port_allocations`,
  `audit_events`; no schema migration was added.
- Client users are separate from administrators, tenant-scoped, unique
  username per tenant, status lifecycle (`active`, `disabled`, `expired`,
  `quota_exceeded`, `deleted`), optional expiry, access profile, optional auth
  policy. `disabled` also represents administrative suspension.
- Credentials: one active credential per kind (`userpass`/`proxy_password`).
  Generated credentials are 32 CSPRNG bytes (base64url), shown once; recoverable
  `secret_ciphertext` is envelope-encrypted with AAD binding tenant/credential
  (`h2mp|secret|v1|...`) and `lookup_hash` is a domain-separated keyed
  HMAC-SHA-256 verifier derived from the existing M2 master key. An optional
  operator-supplied `userpass` password uses the approved M2 Argon2id PHC
  implementation; only the one-way PHC verifier is stored (no recoverable
  ciphertext, plaintext never stored/returned/logged). Rotation revokes the
  previous active credential and increments version.
- Live CP decision channel (`POST /internal/authd/v1/decision` over the
  protected CP Unix socket, peercred allowlist) resolves `userpass`
  (`username:password`) or single-string `proxy_password`, verifies
  credential/version/status/expiry, user status/expiry, and returns the stable
  user UUID. Authd falls back to the signed snapshot only on CP transport
  timeout/unavailability/503; malformed CP responses or internal errors fail
  closed.
- Authd offline decision verifies the same in the signed snapshot. Snapshot
  includes user status/expiry, active credential kind/version/expiry and
  verifier material (Argon2id PHC or keyed HMAC verifier) plus the credential
  verifier pepper; no raw password is ever included. It checks freshness
  first, then credential and account status/expiry.
- Rate limits: per-instance fixed-window limiter keyed by Core-observed `addr`
  and username (and per-instance concurrency semaphore); default 60
  attempts/60 s, configurable; bounded key map (fail closed when full).

## 5. Offline snapshot details

- Envelope: `{payload: <exact JSON>, signature: base64(Ed25519(payload))}`.
  Signing key derived from M2 master key via `h2mp:authd-snapshot-signing:v1`;
  public key is delivered in CP state and persisted with cached state; authd
  never holds the master key.
- Payload: format, snapshot id, tenant/instance IDs, version, issued_at, TTL
  (0..900), policy mode `http`/fail_closed true/TTL, verifier pepper hex,
  users with credential verifier material. Snapshot ID/version are monotonic
  per instance.
- Validation: signature, strict schema, instance/tenant match, version >
  previous accepted (same-version replay and rollback rejected), issued_at not
  > now + 60 s, expiry/remaining TTL, monotonic receipt cap
  (`wallDeadline = issued_at + ttl`;
  `monoDeadline = receivedMono + min(remainingWall, ttl)`). Fresh iff
  `now < wallDeadline && monoNow < monoDeadline`. TTL 0 loads as immediately
  expired (no offline grace); default/no policy TTL 900.
- Replacement is atomic under cache lock; failed validation leaves the prior
  valid snapshot intact. State apply is per-instance: one instance's invalid
  snapshot/bind failure does not invalidate another instance. Persisted state
  is written atomically `0600`.
- Clock/skew/restart/TTL behavior is covered by deterministic fake-clock unit
  tests plus real process/E2E tests; wall rollback cannot extend validity
  beyond the monotonic deadline.

## 6. Multi-instance listeners and configuration

- Each HTTP-auth instance appears in pushed `AuthdState` with instance id/name,
  tenant, loopback port, callback secret SHA-256 verifier, and signed snapshot.
  Authd creates/keeps one HTTPS listener per instance; reconfiguration updates
  only that listener; removal closes it; duplicate id/port is rejected; bind
  failure marks only that instance not ready and keeps other listeners
  operational.
- `authd.json` example:

```json
{
  "control_socket": "/run/h2mp-authd/control.sock",
  "state_dir": "/var/lib/h2mp-authd",
  "runtime_dir": "/run/h2mp-authd",
  "cp_socket": "/run/h2mp/authd.sock",
  "max_concurrency": 32,
  "request_timeout_seconds": 2,
  "rate_limit_attempts": 60,
  "rate_limit_window_seconds": 60,
  "max_state_bytes": 4194304,
  "log_level": "info"
}
```

The file must be a regular non-symlink owner-only (`0600`) file readable by
the `h2mp-authd` service user (e.g. owned `h2mp-authd:h2mp`, mode `0600`;
parent directory traversable by that user). Production unit passes
`--control-allowed-user h2mp --control-allowed-user h2mp-agent`; the CP server unit passes
`--authd-socket /run/h2mp/authd.sock --authd-allowed-user h2mp-authd
--authd-control-socket /run/h2mp-authd/control.sock`.

## 7. CP API (additive, existing RBAC/tenant scope)

- `GET/POST /api/v1/users`, `GET/PATCH/DELETE /api/v1/users/{id}`,
  `POST /api/v1/users/{id}/enable|disable`,
  `POST /api/v1/users/{id}/credentials/rotate` (one-time secret not cached in
  idempotency store; credentials never returned by GET/list).
- `GET/POST /api/v1/access-profiles`, `GET/PATCH/DELETE
  /api/v1/access-profiles/{id}`.
- `GET/POST /api/v1/auth-policies`, `GET/PATCH/DELETE
  /api/v1/auth-policies/{id}` (`command` mode unavailable; `fail_closed=false`
  rejected; TTL bounded 0..900).
- Instance config `auth.type: "http"` without URL derives listener port/secret
  automatically; a loopback HTTPS `/auth` URL without userinfo is accepted for
  M5 placeholder compatibility and the platform injects userinfo. Admin-
  supplied callback userinfo is rejected. Config API responses expose only a
  userinfo-stripped callback URL and `http_credentials_configured` flag.

## 8. Security controls and limitations

- No callback listener public; loopback HTTPS only; strict Basic auth/TLS;
  fail closed on every error/dependency/malformed/invalid-snapshot path; no
  raw credentials in responses/logs/audit/state snapshots; secret canaries
  scanned in tests; helper remains the only root process; Core remains
  `hysteria`; Agent/CP/authd unprivileged (E2E asserts authd/Agent/Core UIDs).
- `port_allocations` assigned per adapter instance; no automatic release on
  instance decommission yet (M6 has no decommission API); schema unchanged.
- **M6 exclusion:** no traffic accounting, usage aggregation, quota
  calculation/reservation/enforcement, automatic kick, billing/subscription
  enforcement, or Core `/kick` calls. `quota_exceeded` is only a status check;
  quota-dependent gate criteria remain for M7.
- M6 is single-node Mode A; remote CP/mTLS decision channel, multi-server
  fan-out and production installer/upgrade/distro matrix remain M12/M11.
- Local authd policy currently reads the effective enabled tenant/instance
  policy with HTTP mode; per-user policy override is not implemented; device/
  online/IP limit fields exist but are not enforced in M6 (M7/session policy).
- Authd uses the same CS/m2 master-key-derived keys; master-key rotation
  requires CP state refresh/new snapshots (public key change resets cache).
- Race detector remains NOT VERIFIED in this environment (no GCC/CGO).

## 9. M7 offline quota addendum

- Signed snapshot format 1 adds optional per-user fields `gap_blocked`, `reserved_bytes`, and `quotas[]` (`id`, `subject_type`, `period`, `limit_bytes`, `reset_anchor`, `action`, `baseline_used_bytes`, window timestamps). Existing M6 snapshots remain valid; quota fields are validated strictly (bounds, enums, UTC second precision, window consistency).
- Live CP decisions now check open accounting gaps (fail closed `accounting_gap`), evaluate all active user/profile quotas atomically (`tx+rx` bytes, zero limit allowed) and create idempotent TTL reservations (`decision_id`; default 64 MiB / 10 min). Denial/disable status changes and kick task enqueue are transactional; `block_auth`/`notify_only` never kick.
- Offline decisions use signed baseline + durable Agent-local deltas fetched via secure Agent IPC (`agent_accounting_socket`; peercred-protected Unix socket) + local offline reservations. Missing/overflow local state fails closed for quota-limited users. Local maximum wins stale CP baselines; conflicts/overruns are recorded and reconciled after reconnect via `/internal/authd/v1/reconcile`. Expired uncertain reservations become Held and continue counting until evidence-based reconciliation. M6 TTL 900 s, future skew 60 s, monotonic rollback guard and fail-closed new-auth behavior are unchanged; existing sessions continue.
- Authd state adds `offline-accounting.json` (`0600`) and optional config `agent_accounting_socket`, `reservation_bytes`, `reservation_ttl_seconds`, `reservation_renew_seconds`. Audit decision events add optional `reservation_id` and `quota_action` (no secrets).
