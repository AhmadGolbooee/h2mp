# M13 Hardening Implementation (Post-Audit Remediation)

This document records the implementation added after the M13 audit to close
the open P0/P1 implementation gaps. Verification limitations are tracked in
`known-limitations.md`, `research/m13-evidence/remediation-post-audit/README.md`
and the M13 release-readiness report.

## 1. Minimal external alert channel (G-B21 / PANEL-14 P1)

- APIs (permission `alert:write` for writes, `monitoring:read` for reads):
  - `GET /api/v1/notification-channels`
  - `POST /api/v1/notification-channels`
  - `GET|PATCH|DELETE /api/v1/notification-channels/{id}`
  - `POST /api/v1/notification-channels/{id}/test`
  - `GET /api/v1/notification-channels/{id}/deliveries`
- Channel type: `webhook` only (email/full catalogue remain post-MCPR backlog).
- Config: `{"url":"https://..."}`; credentials/signing secret is write-only,
  envelope-encrypted with AAD `h2mp|secret|v1|tenant:<id>|record:<id>|field:
  notification_channel_secret`, never returned/logged/audited.
- Egress protections (`internal/notify`): HTTPS required (HTTP loopback only
  with explicit `NotificationAllowLocal` test config), no URL credentials,
  reject loopback/private/link-local/multicast/unspecified target IPs, resolve
  all addresses, pin/re-validate at dial time against DNS rebinding, reject
  redirects, bounded timeout/response body.
- Delivery outbox (`notification_deliveries`): durable pending/failed/
  delivered/dead-letter states, attempt counter, exponential backoff (max 5
  attempts), dedupe unique per `(tenant, channel, dedupe_key)`, alert-fired
  enqueue hook and bounded retry processing; HMAC-SHA256 signature over
  `X-H2MP-Timestamp + "." + body` in `X-H2MP-Signature`.
- Tests: `internal/app` secret encryption/config validation; `internal/api`
  create/test/delivery/redaction/private-target rejection; `internal/notify`
  SSRF/redirect/signature/error tests.

## 2. Step-up re-authentication (PANEL-04 / PANEL-11 / G-C16)

- Migration `0012` adds `admin_sessions.step_up_expires_at`.
- `POST /api/v1/auth/step-up` (`authSession`, rate limited) accepts
  `{current_password, code?}`; verifies current password and TOTP when enabled,
  advances TOTP replay counter, stores expiry on the current session, audits
  `auth.step_up` with no secrets. Default TTL: 5 minutes (configurable
  `Config.StepUpTTL`, 1 minute–1 hour). Grants are cleared on logout, session
  revocation/rotation and password change.
- Protected routes return `403 step_up_required`: backup restore, remote node
  restore, update bundle upload, update plan creation and update plan abort.
  Restore/update confirmation requirements remain in addition to step-up.
- CLI: `h2mp auth step-up --password-env <VAR> [--code-env <VAR>]`.
- UI: backup restore modal prompts for current password (and TOTP when enabled)
  and calls `/auth/step-up` before restore.
- Tests: app expiry/wrong-password/logout; API 403-before/200-after and wrong
  password rejection; CLI helper workflow; Playwright restore workflow.

## 3. Certificate lifecycle (CORE-12 / PANEL-15 / G-B16 / PANEL-10)

- `cert_renew` is an allowlisted durable scheduled job kind, default-seeded as
  `cert-renew` (`30 3 * * *` UTC), executes `RenewDueCertificates` with a bounded
  30-day look-ahead window; failed renewal keeps old certificate, records
  redacted failure state/attempts. `update_check` remains disabled by default.
- ACME DNS-01:
  - `dns_providers` repository and encrypted credentials (`api_token`,
    optional `api_base` test override; AAD `...field:dns_provider_credentials`).
  - `POST/GET /api/v1/dns-providers`, `GET /api/v1/dns-providers/{id}`
    (permission `dnsprovider:write` / `certificate:read`).
  - `internal/acme` Cloudflare v4 adapter with zone discovery/TXT create/delete
    and bounded cleanup; ACME DNS-01 issue/renew via `challenge:"dns01"` +
    `dns_provider_id`; certificate stores `challenge` and `dns_provider_id`.
  - DNS-01 provider credential errors never include tokens; canary/redaction
    tests cover API responses and audit.
  - Public Let's Encrypt **staging** issuance and real Cloudflare DNS-01 /
    A/AAAA upsert were verified by the 2026-12-25 guided-installer acceptance;
    Let's Encrypt production issuance remains NOT VERIFIED.
- Panel TLS/HTTP redirect: `--http-redirect <addr>` (or
  `Config.HTTPRedirectAddr`) starts a distinct plain-HTTP server when TLS is
  configured; every request receives 308 to `https://host+request-uri`; requires
  TLS and a different listen address. The guided installer now automates panel
  TLS via Cloudflare DNS-01, writes `/etc/h2mp/panel-tls/` and
  `/etc/h2mp/server-flags.env`, and wires the remote Agent gateway; manual
  uploaded/startup certificates remain supported. Real firewall apply via the
  wizard's optional firewall stage was NOT VERIFIED in acceptance (runs used
  `--no-firewall`).

## 4. Real retention and quota-safe pruning (G-B19 / G-C09 / G-C19 / G-D08 / G-13)

- Retention job calls `runRetention`:
  - metrics/alerts/backups as before;
  - audit events: general cutoff 365 days, security/admin events 730 days
    (`internal/config/retention.go`). Pruned rows are recorded by
    `(chain_key, chain_seq, event_hash, pruned_at)` in `audit_pruned_events`
    before DELETE; the append-only delete trigger/function permits DELETE only
    for matching tombstoned rows. Direct UPDATE/DELETE remains blocked.
    `VerifyChain` walks tombstones for gaps and still fails on unexplained gaps,
    wrong prev_hash/event_hash or sequence mismatch.
  - usage: raw events older than 30 days are rolled into `traffic_usage_buckets`
    `day` rows before deletion; hourly buckets older than 90 days and
    day/month rollups older than 395 days are pruned. `UsageBytes` and
    `UsageDirectionTotals` include day rollups so all-time/quota-window totals
    survive raw/hourly pruning. `usage_retention_baselines` table is present for
    future baseline extensions; current preservation uses day rollups.
  - purge run is audited (`retention.pruned`) with counts only.
- Tests: audit prune/chain verification/direct-delete block; usage totals and
  recent-window totals after raw/hourly prune; existing SQLite clean-host and PG
  tests continue to pass. PG-specific retention integration requires a PG DSN
  and is not claimed executed here.

## 5. Master-key rotation (G-D09 / G-C12 / G-B14)

- `h2mp-server rotate-key --db <path> --master-key <old> --new-master-key <new>
  [--dry-run]` (or PG flags). It re-wraps all encrypted DB values: admin TOTP
  secrets, certificate keys, ACME account keys, DNS-provider credentials,
  client credential secrets, notification webhook secrets, remote backup keys,
  encrypted instance configuration revisions. Every rewrap is verified by
  decrypting the new blob under the new master before writes.
- Real run executes updates in one transaction, atomically swaps the master key
  file (`0600`), preserves `<old>.previous`, and attempts DB rollback to the old
  key if the file swap fails. Dry-run validates without mutation.
- Tests: app rotation dry-run/real with notification/certificate secrets; CLI
  rotate-key real SQLite workflow, key swap/backup and decrypt-under-new-key
  verification. PostgreSQL/real-host rotation drill remains owner execution
  evidence (not claimed as executed here).

## 6. API/DTO/OpenAPI notes

- New routes are registered with permission/documentation metadata and appear in
  `/api/v1/openapi.json`.
- `ACMEIssueRequest`/`ACMERenewRequest` accept optional `challenge` (`http01`
  default or `dns01`) and `dns_provider_id`.
- Error code `step_up_required` maps to HTTP 403 with RFC 9457 problem body.

## 7. Remaining scope and limitations

- F-04 remote metrics/multi-server and F-14 CLI parity/SDK remain backlog/waiver
  decisions; CLI `cert`, `firewall`, `job`, `notify` remain explicit deferred
  placeholders.
- Independent third-party penetration test, arm64/bare-metal independent VM
  matrix, Let's Encrypt **production** issuance, real firewall apply via the
  wizard stage, automatic AAAA on a host with real public IPv6 connectivity,
  end-to-end VPN client tunnel handshake, PostgreSQL retention/rotation drills
  and production signing ceremony require owner/external execution; they are
  tracked as NOT VERIFIED / BLOCKED, not claimed PASS.
