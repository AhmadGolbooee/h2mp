# Domain Separation, Real-Time Accounting/Monitoring & Per-Subscription Connection Limits — Implementation Report

Date: 2026-12-26
Release: `1.0.0-m14` (tag `v1.0.0-m14`); publication evidence is appended in the release-publication section after upload. No live VPS deploy/upgrade or live server config change was performed.
Note: the working tree already contained prior post-M13 audit remediation changes; they were preserved and built upon. The unrelated untracked rootfs archive (`h2mp-acc-rootfs.tar`) was not committed, modified or reverted.

## 1. Executive summary

Implemented three end-to-end improvements across domain/models/repositories, SQLite+PostgreSQL migrations, API, CP/Authd/Agent/Wizard, and Web Panel:

1. **Separated Panel domain from Hysteria2 apex domain** with cryptographically random 5-character lowercase panel label, DB + DNS collision checks, idempotent A/AAAA upsert, optional DNS resolution verification, separate ACME certificates for panel and apex, atomic mapping commit, apex SAN/certificate migration of existing Hysteria instances, regeneration/manual label support, verification API, and apex override in every Hysteria2 subscription/config.
2. **Authoritative live Interface/global monitoring and traffic accounting** from real Core `/online` and `/traffic` telemetry through the Agent WAL into CP: per-Interface connected users/sessions/per-user rates/totals/24h history, globally deduplicated users/sessions/totals/per-user aggregation, stale/out-of-order evidence protection, restart/disconnect handling, and 5-second auto-refreshing Web UI.
3. **Per-Subscription `max_concurrent_connections`** (0 explicitly unlimited; positive values such as 1/2/3/5) enforced by atomic connection-slot reservations in the live CP/Authd authentication path, shared across all linked Interfaces, independent per Subscription, with disconnect/timeout/revocation/expiry release, restart/stale recovery, non-secret rejection diagnostics, and fail-closed offline behavior for limited subscriptions.

All executed Go, race, frontend, migration, and real pinned Hysteria Core integration gates passed. PostgreSQL runtime execution is **BLOCKED** in this environment (no server binaries), and live VPS/public-DNS acceptance was intentionally not executed per stop constraints.

## 2. Architecture & root causes addressed

### 2.1 Domain separation (Panel vs Hysteria2 apex)

**Root cause:** the installer/panel used one hostname for both panel serving TLS and Hysteria2 client endpoints (`instance SAN` / access-profile `client_template.server` / request host). There was no tenant mapping of an apex domain to a separate random panel subdomain, no collision-checked random panel label, and no atomic DNS+TLS provisioning for both names.

**Implementation:**
- New table `tenant_domain_mappings` (one row per tenant): `apex_domain`, `panel_label` (5 chars), `panel_hostname`, optional DNS provider/certificate IDs, DNS addresses, verification timestamp, version, global unique apex/panel hostnames.
- New `domain.TenantDomainMapping` model and `DomainMappingRepository` (SQLite + PostgreSQL).
- Cryptographically random 5-char lowercase panel label (`crypto/rand`, rejection sampling, first char lowercase letter, lowercase alphanumeric remainder). Collision checks:
  - DB mapping collision check via `FindByHostname` (apex + panel, tenant-safe conflict);
  - Cloudflare exact-name any-record check (`NameHasRecords`) before allocating/accepting a manual label;
  - idempotent reuse when re-running with the same apex and no regeneration request.
- `SetupDomainConfiguration` service (`PUT /api/v1/domains/configuration`):
  - validates apex/panel label/hostname and at least one literal IPv4/IPv6;
  - Cloudflare preflight zone/probe before mutation;
  - idempotent A/AAAA upsert for both apex and panel (apex is always DNS-only for Hysteria2 QUIC/UDP; panel can optionally be CDN-proxied with explicit full-strict acknowledgement);
  - optional public DNS resolution verification (`verify_dns`, bounded timeout);
  - ensures wizard ACME account and issues/reuses **separate** ACME DNS-01 certificates for panel and apex; validates both bundles cover their target host before commit;
  - atomically commits mapping plus creates validated config revisions for existing enabled Hysteria instances with `tls.sans=[apex]` and the trusted apex certificate; enqueues config apply tasks for those revisions;
  - any hostname/certificate failure returns an error and leaves the previous mapping untouched (fail closed).
- `POST /api/v1/domains/panel-label/regenerate` rotates only the panel label/certificate via the same fail-closed provisioning path; existing apex subscriptions and instance apex revisions are preserved.
- `GET /api/v1/domains/verification` checks DNS resolution, certificate validity/coverage, and every enabled instance's active/latest revision apex SAN + certificate coverage; returns explicit `dns_errors`/`certificate_errors`/instance checks and `valid=false` on invalidation.
- **Apex canonicalization:**
  - `prepareInstanceConfigTx` forces `tls.sans=[apex]` when a mapping exists (for new revisions/migrations).
  - `subscriptionInstancesTx` and `renderSubscriptionTx` override both instance host and access-profile `client_template.server`/`sni` with the apex domain; rendering fails closed if the selected config certificate does not cover the apex.
  - Legacy installations without a mapping keep prior behavior unchanged. Existing subscription records/tokens are preserved; their rendered configs switch to apex after mapping setup.
- **Wizard:** new `--apex-domain <fqdn>` and optional `--panel-label <5-char>` flags. `wizardApexDomainProvision` stores provider after preflight, asks for IPv4/IPv6/panel proxy/ACME contact, calls the domain setup endpoint with `verify_dns=true`, waits for instance apex apply operations, calls verification (fails on certificate/instance invalidation), and keeps the legacy `--hostname` flow intact. After TLS restart it verifies public HTTPS health, HTTP→HTTPS redirect (308), and public subscription base reachability (`/sub/v1/`), printing explicit notes when public verification cannot be confirmed from the host.
- **UI:** Settings page card for current mapping/verification/panel URL/subscription URL base, provisioning form, manual 5-char label override, and regenerate button.

### 2.2 Real-time Interface/global monitoring & traffic accounting

**Root cause:** existing accounting stored per-Instance online counts and usage buckets, and a server-level live view existed, but there was no per-Interface live view, no global deduplicated user/session aggregation, no staleness-aware per-Interface totals/history, and no out-of-order protection on online observations.

**Authoritative source and precision:**
- **Active session definition:** a Core `/online` entry is keyed by Core auth ID and counts authenticated QUIC connections (Hysteria `LogOnlineState(id,true/false)` increments/decrements on successful auth and connection teardown). It is **not** a stream count and failed auth never increments it. A user with 2 devices has count 2 on that Interface; across Interfaces counts sum while the user is deduplicated globally.
- **Traffic:** Core `/traffic` cumulative tx/rx counters are sampled by the Agent into the existing durable WAL; deltas/resets/overflow gaps are idempotent and never fabricate bytes. Live rates use accepted raw usage events in the last 60s only (not daily rollup buckets) to avoid double counting; history uses retained hourly buckets for the last 24h.
- **Intervals:** Agent target poll interval is CP-configurable (`AccountingPollInterval`, default 5s); online evidence freshness is `AccountingOnlineFresh` (default 30s); live window = 60s; UI auto-refresh = 5s.
- **Staleness/out-of-order handling:**
  - `online_sessions` upserts only when `excluded.observed_at >= existing.observed_at`;
  - whole out-of-order older `/online` snapshots are ignored before mutating state/slots;
  - live views exclude rows older than `AccountingOnlineFresh` or future-skewed >1s and mark the Interface/global view `online_data_stale=true` with zero live session counts (no stale sessions presented as live);
  - disconnect/restart zero observations clear sessions; traffic history remains preserved.
- New `GetMonitoringLive` (`GET /api/v1/monitoring/live`) and `GetInstanceLive` (`GET /api/v1/instances/{id}/live`) return:
  - per Interface: connected users, active sessions, per-user sessions/rates/window bytes, Interface totals/rates, fresh online evidence timestamp + stale flag, 24h hourly history;
  - global: deduplicated connected users, summed active sessions, totals/rates, per-user aggregated sessions/rates with per-Interface breakdown, all Interfaces, stale Interface count, global 24h history.
- UI Monitoring page adds a live section with KPIs, per-Interface table, global per-user table, expandable per-Interface per-user details, and 5s auto-refresh.

### 2.3 Per-Subscription concurrent connection limits

**Root cause:** no per-subscription connection cap or atomic shared reservation state existed; `max_concurrent_connections` was absent; Authd/CP auth path only enforced byte quotas; multi-interface/reconnect behavior had no authoritative slot accounting.

**Implementation:**
- `subscriptions.max_concurrent_connections INTEGER NOT NULL DEFAULT 0 CHECK >= 0` (0 = unlimited, positive bounded to 1..100000); existing rows migrate to 0 unlimited.
- `connection_reservations` table: tenant/subscription/user/instance, opaque decision ID, source (`auth`/`observed`), status (`active`/`released`/`expired`/`revoked`), timestamps, expiry, last-seen, release reason; indexed by subscription/status/expiry, instance/status, user/status.
- **Atomic live enforcement in CP/Authd callback path:** inside `DecideClientAuthWithDecision` after credential/user/gap/quota checks and under `LockUser` (serializes concurrent decisions for the same user/subscription), `reserveConnectionSlotTx`:
  - expires timed-out slots;
  - returns the existing slot for an idempotent active decision ID;
  - counts active non-expired slots for the subscription across **all** Interfaces and denies with closed reason `connection_limit_reached` when `active >= limit` (failed auth/gaps/quota denial never creates a slot);
  - creates a lease slot (`ConnectionReservationTTL`, default 2m) only on successful auth;
  - if a quota reservation was created earlier in the same transaction and the connection limit then denies, the quota reservation is released in-transaction.
  - Authd audit records `connection_limit_reached` as denied and forwards the non-secret reservation ID; CP audits `auth.client.connection_reserved` and `auth.client.concurrent_limit` with limit/active/instance/subscription metadata and no credentials.
- **Authoritative reconciliation from Core `/online`:** on every online observation, `reconcileInstanceConnectionReservationsTx`:
  - releases slots when online count drops/zero (reason `online_disconnect`) or on timeout (`timeout`);
  - renews confirmed slots;
  - only lets observations disprove slots created at/before the observation timestamp (avoids race where a newer auth is not yet visible in `/online`);
  - re-creates `observed` slots for live Core connections that lack a reservation (stale/restart recovery, capped by the subscription limit) so a new auth cannot bypass the cap.
- **Sweep:** periodic `SweepAccounting` expires timed-out slots, releases slots for revoked/expired subscriptions, unlimited limit changes, inactive/expired users, and reconciles from fresh stored online evidence.
- **Explicit release paths:** `RevokeSubscription` releases all active slots (`revoked`/`subscription_revoked`); setting limit to 0 releases (`released`/`limit_unlimited`); subscription expiry release is applied by auth check/sweep; lowering a limit keeps existing connections but blocks new auths until disconnect/limit increase.
- **Offline Authd behavior:** signed snapshots include `subscription_id` and `max_concurrent_connections`; limited subscriptions **fail closed** offline with closed reason `connection_limit_authority_unavailable` because exact cross-Interface atomic slot state requires live CP. Unlimited subscriptions keep existing offline quota/snapshot behavior unchanged.
- **API/UI:** create/patch subscription accepts `max_concurrent_connections` (0 or positive, invalid rejected with 422); `GET /api/v1/subscriptions/{id}/connections` returns non-secret active count + slot history (decision IDs/internal auth IDs omitted); Web Panel create/edit forms and detail view show/edit limit and active slots.

## 3. Migrations & API changes

### Migrations (schema version 14 → 15)
- `implementation/internal/store/migrations/sqlite/0015_domain_accounting_limits.sql`
- `implementation/internal/store/migrations/postgres/0015_domain_accounting_limits.sql`
- Adds `subscriptions.max_concurrent_connections`, `connection_reservations`, `tenant_domain_mappings`; both dialects kept in parity (checksum/parity test updated to 15).
- Existing tests asserting schema version were updated from 14 to 15; new SQLite upgrade test `m0015_migration_test.go` verifies legacy subscription default 0, limit update/check constraint, mapping label constraint, and reservation FK.

### API endpoints added/changed
- `GET/PUT /api/v1/domains/configuration`
- `POST /api/v1/domains/panel-label/regenerate`
- `GET /api/v1/domains/verification`
- `GET /api/v1/monitoring/live`
- `GET /api/v1/instances/{id}/live`
- `GET /api/v1/subscriptions/{id}/connections`
- `POST /api/v1/subscriptions` / `PATCH /api/v1/subscriptions/{id}` now accept `max_concurrent_connections`.
- OpenAPI schemas updated for `DomainSetupRequest`, subscription limit fields, and new documented routes.

## 4. Primary files added/changed by this campaign

(Existing prior-audit changes and unrelated files preserved; `internal/web/dist` was rebuilt from the updated frontend.)

**Domain/backend/API/wizard:**
- `implementation/internal/domain/domains.go` (new)
- `implementation/internal/store/domains.go`, `implementation/internal/store/sqlite/domains.go`, `implementation/internal/store/postgres/domains.go` (new)
- `implementation/internal/store/migrations/{sqlite,postgres}/0015_domain_accounting_limits.sql` (new)
- `implementation/internal/app/domains.go` (new)
- `implementation/internal/app/instances_m6.go`, `implementation/internal/app/subscriptions.go`
- `implementation/internal/acme/dnsrecords.go` (added `NameHasRecords`)
- `implementation/internal/api/handlers_domains.go` (new), `implementation/internal/api/routes.go`
- `implementation/cmd/h2mp-wizard/{install.go,client.go,state.go,main.go}`
- `implementation/web/src/views/SettingsView.vue`, `implementation/web/src/api/types.ts`

**Monitoring/accounting:**
- `implementation/internal/app/monitoring_live.go` (new)
- `implementation/internal/app/accounting_ingest.go`, `implementation/internal/app/node_live.go` (existing live view retained)
- `implementation/internal/store/accounting.go`, `implementation/internal/store/sqlite/accounting.go`, `implementation/internal/store/postgres/accounting.go`
- `implementation/internal/api/handlers_live.go` (new), `implementation/internal/api/routes.go`
- `implementation/web/src/views/MonitoringView.vue`, `implementation/web/src/api/types.ts`

**Connection limits:**
- `implementation/internal/domain/connection_limits.go` (new), `implementation/internal/domain/subscription.go`
- `implementation/internal/store/{store.go,accounting.go,subscription.go}`, SQLite/PostgreSQL accounting+subscription implementations
- `implementation/internal/app/connection_limits.go` (new), `implementation/internal/app/authd.go`, `implementation/internal/app/service.go`, `implementation/internal/app/accounting_ingest.go`
- `implementation/internal/authd/{types.go,daemon.go,snapshot.go}` (closed reasons, audit forwarding, snapshot limit metadata, offline fail-closed)
- `implementation/internal/api/handlers_subscriptions.go`, `implementation/internal/api/routes.go`
- `implementation/web/src/views/{SubscriptionsView.vue,SubscriptionDetailView.vue}`, `implementation/web/src/api/types.ts`

**Tests added/updated:**
- `implementation/internal/app/connection_limits_test.go` (new)
- `implementation/internal/app/monitoring_live_test.go` (new)
- `implementation/internal/api/domains_test.go` (new)
- `implementation/internal/api/limits_live_api_test.go` (new)
- `implementation/internal/authd/offline_test.go`
- `implementation/internal/store/sqlite/m0015_migration_test.go` (new)
- `implementation/internal/helper/m14_core_compat_integration_linux_test.go` (new real pinned Core integration test)
- `implementation/internal/api/m13_dns01_test.go` (mock CA now tracks per-order domain for multi-cert domain tests)
- migration schema version assertions updated in store/install/cli/app tests.

## 5. Verification commands & results

Environment: Windows host + WSL Ubuntu-24.04, Go `/opt/go/bin/go`, pinned Core binary `/mnt/d/Project/hy/implementation/dist/hysteria-linux-amd64` (SHA-256 verified `v2.14.1` pinned value).

| Gate | Command | Result |
|---|---|---|
| Go vet | `cd implementation && /opt/go/bin/go vet ./...` | **PASS** (exit 0) |
| Full Go tests | `cd implementation && /opt/go/bin/go test -count=1 ./...` | **PASS** (all packages ok; includes migrations parity, API/domain/limits/monitoring/authd/helper) |
| Race tests (changed core packages) | `/opt/go/bin/go test -race -count=1 ./internal/app ./internal/api ./internal/authd ./internal/store/sqlite ./internal/agent` | **PASS** |
| Real pinned Hysteria Core integration | `H2MP_CORE_INTEGRATION=1 H2MP_CORE_INTEGRATION_BIN=/mnt/d/Project/hy/implementation/dist/hysteria-linux-amd64 /opt/go/bin/go test -count=1 ./internal/helper -run TestM14RealCoreTelemetryLimitsAndLiveMonitoring -v` | **PASS** (5.1s; real Core auth callback → CP limit, live monitoring/rates/history, second-device denial, disconnect release/reconnect, Core restart recovery) |
| Frontend typecheck | `cd implementation/web && npm run typecheck` | **PASS** |
| Frontend lint | `npm run lint` | **PASS** (0 warnings) |
| Frontend unit tests | `npm test -- --run` | **PASS** (7 files, 26 tests) |
| Frontend build | `npm run build` | **PASS** (rebuilt `internal/web/dist`) |
| SQLite migration upgrade test | `go test -count=1 ./internal/store/sqlite -run TestSQLiteM15` | **PASS** |
| PostgreSQL runtime tests | `H2MP_TEST_POSTGRES_DSN` unset; WSL has only `psql` client (`/usr/lib/postgresql/16/bin` has no `initdb`/`pg_ctl`/`postgres`) | **BLOCKED** (not executed) |

No executed gate produced a **FAIL**.

## 6. PASS / FAIL / NOT VERIFIED / BLOCKED

**PASS**
- Domain model/store/migration, random 5-char label generation, collision checks, DNS upsert idempotency, separate panel/apex certificate issuance & validation, atomic mapping commit, existing subscription preservation + apex rendering, regeneration, manual label collision rejection, verification failure on certificate mismatch.
- Monitoring dedup, per-Interface/global totals/rates, per-user sessions, 60s rate window isolation, 24h history, stale/out-of-order observation protection, disconnect/restart clearing, no-fabrication empty state.
- Limits 1/2/3/5/0-unlimited, failed-auth no-slot, independent subscriptions, shared across two Interfaces, reconnect after disconnect, timeout release, observed-slot stale recovery/no bypass, revocation release, limit edit/unlimited release, concurrent atomic auth, audit non-secret diagnostics, offline limited fail-closed snapshot metadata.
- Real pinned Hysteria Core end-to-end test above.
- SQLite migration and both-dialect migration parity/checksum tests.
- Frontend typecheck/lint/unit/build.

**FAIL**
- None in executed gates.

**NOT VERIFIED**
- Live VPS deployment/upgrade/rollback and live server config (explicitly out of scope; no server modifications made).
- Real public Cloudflare + Let's Encrypt production/staging DNS/TLS/redirect acceptance (tested with loopback mock Cloudflare/ACME CA and API-level DNS/TLS/certificate checks; public network acceptance remains a manual/live step).
- Actual browser E2E/Playwright visual acceptance (Vue typecheck/lint/unit/build passed; Playwright E2E not run).
- Opt-in root/systemd M6/M7 legacy suites were not rerun in this campaign; existing prior baseline remains, and new real-Core non-root integration test passed.
- Abrupt network drop (silent client loss) against real Core was not forced; release path is covered by unit timeout/sweep tests and Core's QUIC idle timeout + lease TTL. Graceful client disconnect and Core restart were verified against real Core.
- PostgreSQL runtime behavior (SQL parity compiled and reviewed, but no PG server execution).

**BLOCKED**
- PostgreSQL runtime integration/migration execution: no `initdb`/`pg_ctl`/`postgres` server binary installed in WSL and `H2MP_TEST_POSTGRES_DSN` unset.

## 7. Limitations & manual acceptance steps

1. **Live domain provisioning:** configure a real Cloudflare DNS provider and ACME directory/email in Settings → “Separated Panel & Hysteria2 apex domains” (or run `h2mp-wizard install --apex-domain example.com --cf-token-env ...`). Verify:
   - apex A/AAAA records are DNS-only and panel subdomain records/certificate exist;
   - panel URL (`https://<5-char>.example.com`) serves HTTPS and HTTP→HTTPS redirects (308);
   - `GET /api/v1/domains/verification` reports `valid=true` and all instances `pass`;
   - migrated instance config revisions are applied by the Agent (queued tasks) before expecting subscriptions to render; rendering fails closed until the active/latest certificate covers apex;
   - existing subscription tokens remain valid and rendered configs use `@example.com` / `sni=example.com`, never the panel hostname.
2. **Connection limits:** set per-subscription `max_concurrent_connections` to 1/2/3/5 (or 0 unlimited) in UI/API. Verify a second device on another linked Interface is rejected with audited reason `connection_limit_reached`; disconnect first device (or wait for lease timeout after Core idle timeout) and reconnect; `GET /subscriptions/{id}/connections` shows active/reservations and release reasons.
3. **Offline limitation:** limited subscriptions intentionally fail closed when CP is unreachable (exact cross-Interface atomicity cannot be guaranteed offline); unlimited subscriptions retain existing offline snapshot behavior. This is intentional and documented in snapshot/reason `connection_limit_authority_unavailable`.
4. **Lease tuning:** default connection lease TTL is 2 minutes (validated 5s–1h) while Agent poll interval defaults to 5s and online freshness to 30s. Abrupt disconnect without Agent/Core evidence is released by lease timeout, and stale recovery re-creates observed slots from authoritative `/online`.
5. **PostgreSQL:** when a PostgreSQL server/DSN is available, run `H2MP_TEST_POSTGRES_DSN=... go test ./internal/app ./internal/api ./internal/store/postgres ./internal/store/sqlite` to validate PG runtime migrations/repositories/contracts.
6. **UI:** Monitoring page auto-refreshes live data every 5 seconds; manual browser/Playwright acceptance can verify visual layout and permissions (requires `monitoring:read` for global live, `instance:read` for per-Interface live, `subscription:read` for connections, `certificate:write` + `dnsprovider:write` for domain provisioning).

## 8. Release publication evidence (`1.0.0-m14`)

Authorized follow-up: all implementation/audit/test/report changes were committed, pushed to `origin master`, tagged, built reproducibly from a clean clone, and published as a GitHub pre-release. No live VPS deploy/upgrade or server configuration change was performed.

- **Source commit:** `ba49d2b2ce8e550c1a082550c016982184ef0c68` (`feat: separate panel/apex domains, live accounting and subscription connection limits (1.0.0-m14)`), pushed to `origin master`.
- **Release tag:** annotated tag `v1.0.0-m14` (tag object `cfbcad9c3e13c991abc336aad9006e4b97e122eb` → commit `ba49d2b2ce8e550c1a082550c016982184ef0c68`), pushed to `origin`.
- **GitHub pre-release:** <https://github.com/AhmadGolbooee/h2mp/releases/tag/v1.0.0-m14> (release ID `498490118`; `draft=false`, `prerelease=true`; 17 uploaded assets).
- **Build:** clean WSL clone `release-src-m14` of the pushed commit (`git status --porcelain` empty), build date `2026-12-26T14:11:21Z`, `version=1.0.0-m14`, `dirty=false`, Go `1.27.5`, pinned Hysteria Core `v2.14.1` SHA-256 `a6890bfd...53db2` / size `25313440`. Two independent builds (`dist-m14-a`, `dist-m14-b`) for both standalone and agent channels matched with **0 differences**.
- **Verification results:** local `release-tool verify` PASS for both channels (standalone 16 artifacts, agent 14 artifacts); `sha256sum -c SHA256SUMS` PASS both channels; standalone `h2mp update verify --bundle . --public-key <campaign pub>` PASS; agent bundle exclusion of `h2mp-server` binary/unit PASS; binary versions report `1.0.0-m14` and commit `ba49d2b...`; remote public downloads of both tarballs, `public.key` and `install.sh` matched local SHA-256 values; remote API asset list has 17 uploaded assets with GitHub digests matching local values for the 16 assets listed in `release-assets.sha256` (the manifest's own `release-assets.sha256` file is not self-listed). Post-push Go gates on the committed tree: `go vet ./...` PASS and full `go test -count=1 ./...` PASS.
- **Release signing identity:** existing campaign Ed25519 public key raw hex `61032763929db2c40dd12613105d6db9d4a5caf5745c6773d8b65c39552cffb6`, fingerprint `SHA256:1dd7bfede061f3f126290d656d5341b4caf78f642104846094be6cd24d74b147`; `public.key` SHA-256 `691a87060db3fb39a7b01bb90eabdc977ad5214a2b3a388e084e98e97b5ff9b5`. Signing key material was never committed or logged; the production signing ceremony remains owner-controlled.
- **Key artifact SHA-256 values:**

| Artifact | SHA-256 |
|---|---|
| `h2mp-1.0.0-m14-linux-amd64.tar.gz` | `72c6ce94cbe48d3eef1434ae65db8695efd31d170eccecb70234e4d3a8ca7077` |
| `h2mp-agent-1.0.0-m14-linux-amd64.tar.gz` | `8d8275b5fe2eda0954e49b746971ac369b00676ace69100ab1115529de72e51f` |
| standalone `manifest.json` / `manifest.sig` | `9b4f589819109caee64d8ed2f20f913e90b7bf57e6ee9dd91aab085b766d1e6c` / `62e596f152a8693a6942fc353fa4ab88c5ba8b8420d03639eb2db13eaacc618d` |
| agent `manifest.json` / `manifest.sig` | `44ee8e2af4a93d5e3582a2e28b0fbf2cb46196f7ac2746daeb1223f3e11b10bc` / `9bd184487d15281b9e92d681749717e57abc1e86ac49344a24ccc4b711bfbdd4` |
| `install.sh` / `public.key` | `b1efd866d7c1a8981a68dbbdb467629336c256a7a273b06bc6813a2f337a265f` / `691a87060db3fb39a7b01bb90eabdc977ad5214a2b3a388e084e98e97b5ff9b5` |
| `release-assets.sha256` | `41292e866ef6d8df352892008d1e222fffceb77982e1a0615a00a46a74a291ef` |

- **Unchanged release boundaries:** PostgreSQL runtime execution remains **BLOCKED** in this environment; live public Cloudflare/Let's Encrypt DNS/TLS/redirect acceptance, live VPS deploy/upgrade, browser Playwright visual acceptance and forced abrupt silent-drop release remain **NOT VERIFIED** as listed in section 6. The unrelated untracked `h2mp-acc-rootfs.tar` remained untouched and was not committed.
