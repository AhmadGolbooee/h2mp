# M13 Post-Audit Implementation Report

- **Date:** 2026-12-23
- **Baseline:** `05467d59aa5f2a10c1bd0d31b0e9db26d01015a5`
- **Purpose:** implement the genuine P0/P1 implementation gaps identified by the
  documentation/evidence audit, without weakening controls or claiming external
  verification that did not occur.

## Implemented work packages

| Item | Status | Key files / behavior |
|---|---|---|
| WP1 minimal external webhook channel (G-B21 / PANEL-14 P1 minimal / OPS-04) | **IMPLEMENTED / tested locally** | `internal/notify/notify.go` (HTTPS-only, private/loopback/metadata rejection, dial-time IP revalidation, redirect rejection, bounded timeout/body, HMAC signature), `internal/app/notifications.go`, `internal/api/handlers_m13.go`, delivery outbox migration, test-send/delivery history, encrypted write-only HMAC secret. Tests: `TestM13NotificationChannelSecretEncryptionAndConfigValidation`, `TestM13NotificationChannelDeliveryAPIAndSecretRedaction`, notify SSRF/signature/redirect/error tests. |
| WP2 step-up re-auth (PANEL-04 / PANEL-11 / G-C16) | **IMPLEMENTED / tested locally** | Migration `0012` session column; `POST /api/v1/auth/step-up` with password + TOTP when enabled, 5m default TTL, replay counter advancement, invalidation on logout/rotation/revocation/password change, `step_up_required` 403 on restore/update routes; CLI `auth step-up`; restore UI prompt. Tests: `TestM13StepUpEnforcesPasswordAndExpiry`, API gate test, CLI workflow, Playwright restore. |
| WP3A `cert_renew` job (CORE-12 / PANEL-15) | **IMPLEMENTED / tested locally** | Allowlisted `cert_renew`, default-seeded `cert-renew` (`30 3 * * *` UTC), executor calls bounded `RenewDueCertificates`; failure preserves old cert/redacted state. Test: `TestM13CertRenewJobIsSeededAndExecutable`. |
| WP3B ACME DNS-01 + encrypted provider (CORE-12 / G-B16) | **IMPLEMENTED provider surface / mock-tested; public staging NOT VERIFIED** | `dns_providers` encrypted credentials API (`/api/v1/dns-providers`), Cloudflare v4 adapter in `internal/acme/dns01.go`, TXT create/cleanup/bounded propagation check, certificate stores challenge/provider ref, `challenge:"dns01"` + `dns_provider_id` on issue/renew. Tests: `TestM13ACMEDNS01IssueRenewWithMockProviderAndCleanup`. Public ACME/real Cloudflare zone not executed. |
| WP3C panel TLS/HTTP→HTTPS redirect (PANEL-10) | **IMPLEMENTED redirect / TLS config tested locally** | `--http-redirect <addr>`/`Config.HTTPRedirectAddr` distinct listener, 308 to HTTPS, requires TLS; uploaded/startup certificate remains supported cert path; panel ACME runtime not implemented. Tests: `TestM13PanelHTTPRedirectToHTTPS`, `TestM13RedirectListenerRequiresTLSAndDistinctAddress`. |
| WP4 audit/security/usage retention (G-B19 / G-C09 / G-C19 / G-D08 / G-13) | **IMPLEMENTED / SQLite tested; PG-specific retention integration not executed here** | Audit prune with `audit_pruned_events` tombstones and trigger/function guard preserving append-only direct mutation block; chain verification handles tombstones; raw usage rolls into day buckets, hourly/rollup pruning, `UsageBytes`/`UsageDirectionTotals` include day rollups; purge audited. Tests: `TestM13RetentionPrunesAuditAndVerifiesChain`, `TestM13RetentionPreservesUsageTotalsAfterRawAndHourlyPrune`. |
| WP5 master-key rotation (G-D09 / G-C12 / G-B14) | **IMPLEMENTED CLI/API method / SQLite drill tested; PG/host drill not executed here** | `Service.RotateMasterKeyData` + `h2mp-server rotate-key` dry-run/real, re-wraps all envelope-encrypted types (TOTP, cert, ACME, DNS provider, client creds, notification secret, remote backup keys, instance configs), transactional updates, atomic key swap, `.previous` escrow, swap-failure rollback attempt. Tests: app rotation and CLI rotate-key. |
| WP6 F-04/F-14 scope | **DEFERRED / backlog decision recorded** | Remote Agent metrics/multi-server and CLI parity for `cert/firewall/job/notify`/SDK remain post-MCPR backlog/owner waiver unless scope is expanded; not falsely claimed implemented. |

## Verification executed

Evidence logs: `research/m13-evidence/remediation-post-audit/`

- Windows full Go suite: `go test -count=1 ./...` — **PASS** (`go-test-all.log`)
- `go vet ./...` — **PASS** (`go-vet.log`)
- `gofmt -l .` — **clean** (`gofmt-check.log`)
- Targeted M13/feature tests — **PASS** (`m13-feature-tests.log`)
- Frontend `vue-tsc`, ESLint, Vitest 23/23, Vite build — **PASS** (logs)
- Playwright 5/5 against installed panel (including step-up restore UI) — **PASS** (`frontend-playwright.log`)
- Static constraint tests (`TestM0StaticConstraints` etc.) are included in the
  full Go suite and passed after the explicit `internal/notify` egress package
  allowlist addition.

## Not verified / remaining external or owner work

- `go test -race` for the new code could not be rerun on this host: Windows has
  no C compiler (`gcc` missing for cgo) and the WSL Ubuntu 24.04 environment
  currently has no Go toolchain. Marked **NOT VERIFIED** for the remediation
  diff; prior M13 race evidence remains historical evidence only.
- PostgreSQL retention/rotation/notification integration tests were not executed
  because no disposable PostgreSQL DSN was configured in this run; SQLite
  implementations and shared contracts passed. Marked **NOT VERIFIED** for PG
  integration of the new paths.
- Public ACME staging/production and real Cloudflare DNS-01 validation —
  **NOT VERIFIED**.
- Independent third-party penetration test (G-D06) — **NOT PERFORMED**;
  owner waiver or assessment required.
- arm64/bare-metal/independent-hypervisor VM matrix (G-D03) — **NOT VERIFIED**;
  owner waiver or real environment required.
- Production signing key ceremony/final owner-signed artifacts (G-D10) —
  **NOT EXECUTED** (owner-controlled).
- Owner MCPR/docs/accepted-risk/key-loss sign-off (G-D02/G-D09/G-D12) —
  **PENDING SIGNATURE**.
- Full fresh-install posture/TLS/port scan with Core+masquerade/hopping and
  HTTP redirect on a real installed host, real failed-update rollback host
  drill, external proxy/load/soak, and independent VM chaos remain
  **NOT VERIFIED** beyond prior M13 evidence; do not treat this report as closing
  them.

## Current status

- Implementation gaps tracked in the earlier audit (G-B21/PANEL-14 minimal,
  step-up, cert_renew, DNS-01 provider surface, panel redirect, audit/usage
  retention, master-key rotation tool, UI/CLI step-up hooks) are now addressed
  in code and covered by local tests.
- Overall milestone/release status remains:
  - `M13 IMPLEMENTED — VERIFICATION INCOMPLETE` (remaining external/owner
    verification and environment coverage)
  - `RELEASE NOT READY`
