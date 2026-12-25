# H2MP Reliability, Client Subscription & Release Acceptance — Final Report

Date: 2026-12-26
Repository: `D:\Project\hy` (`AhmadGolbooee/h2mp`)
Final deployed release: **`1.0.0-m13.7`** (schema 13), commit **`6cbdfd27e3c14f629644aaff418eb39cdc8e29a7`**
Final test VPS: `185.230.137.46` / `panel.jol.mom` — installed **`1.0.0-m13.7`** (schema 13), channel `standalone`, pinned Hysteria Core `v2.14.1` (`a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2`).

> Note: `1.0.0-m13.6` was published first from commit `7d019d9` with the complete feature set, then the live upgrade check found a stale installation-row schema version in `/api/v1/system/info`. That defect was fixed with regression tests in `1.0.0-m13.7` (`6cbdfd2`), which supersedes `1.0.0-m13.6`; the VPS was upgraded to `1.0.0-m13.7`. Pre-existing unrelated user files (`architecture/implementation/gate-matrix.md`, `research/independent-full-project-audit.md`, `h2mp-acc-rootfs.tar`) were preserved untouched.

---

## 1. Deliverables

- **GitHub Release:** https://github.com/AhmadGolbooee/h2mp/releases/tag/v1.0.0-m13.7 (pre-release, 17 assets; `v1.0.0-m13.6` remains published as a superseded pre-release).
- **Release assets:** `h2mp-1.0.0-m13.7-linux-amd64.tar.gz`, `h2mp-agent-1.0.0-m13.7-linux-amd64.tar.gz`, `install.sh`, `public.key`, `RELEASE-NOTES.md`, `DEPENDENCY-INVENTORY.md`, per-channel `manifest.json`/`manifest.sig`/`SHA256SUMS`/`sbom.json`/`BUILD-INFO.txt`, `release-assets.sha256`.
- **Local staged assets:** `D:\Project\hy\dist\release-assets-m13.7\`.
- **Reports/docs:** this report; `research/client-subscription-capabilities.md`; `research/native-subscription-final-report.md`; updated `implementation/docs/subscriptions-and-client-config.md`, `web-panel-capability-matrix.md`, `release-notes-m13.md`, `release-artifacts.md`, `release-ceremony.md`, `known-limitations.md`.

### Release checksums and signature verification

Campaign public key file SHA-256: `691a87060db3fb39a7b01bb90eabdc977ad5214a2b3a388e084e98e97b5ff9b5` (`public.key`; same trusted campaign key previously installed on the VPS as `/root/trusted-release-m13.4.pub`).

| Artifact | SHA-256 |
|---|---|
| `h2mp-1.0.0-m13.7-linux-amd64.tar.gz` | `e4ad55ae5d22a18e487094832fc2262098c8dc9de42aa314853a29ae59a8e0b6` |
| `h2mp-agent-1.0.0-m13.7-linux-amd64.tar.gz` | `a30f0aff91e14fdb2f2b7a58e9f0b0e587d2532e4fdfc02ab646af98f129a8c8` |
| Standalone `manifest.json` / `manifest.sig` | `368cfbf6deb0de4efd52bd98f1ba11051981996af918f335f15fca7e54bab3ca` / `2e88a8e3d36c9d052d86b4576ad5ec993536e1df5e040bc1b6d071ae9a510b97` |
| Agent `manifest.json` / `manifest.sig` | `587e3b0b934ef1bc2e04331d1c1f97cd8eca07b7d55fdeefca383f620145d31c` / `2549ab8473547bf98c5e620e017e417224b46dd435f52c7d48df45a258d5db23` |
| Standalone `SHA256SUMS` / `sbom.json` | `d6ccd09e83fe40f40ed63aa49b3be4c89bf71e4ceaa076d1bdb3311dfbbedb5f` / `7a53de1884bb4a934c5797bc41e4647e06bdb5db8be4698fd4b4fafdf598ef87` |
| Agent `SHA256SUMS` / `sbom.json` | `a834c5d54edbb378978ec0027d664429cd113505859ead3cce5cedc491d3bd9b` / `3b1f5b5284894fe407c6fce45d0c510aefe1fc8f7aa810a19f0c10619f412cf3` |
| `RELEASE-NOTES.md` / `install.sh` | `2660b6cb4f7354e8f78669e3a9693b127cff897c6149e4f5b98d6de96ddce951` / `6a8b3ed2aa2590a1b3f216a3514f8b742e76e6eb7eac0e7c729900bea08b8227` |

Verification evidence:

- Reproducible double build from clean clone (`REPRODUCIBLE`, 0 diffs between dist-a and dist-b; identical tar hashes, manifests, signatures and SBOMs).
- Local `release-tool verify` standalone/agent PASS; `sha256sum -c SHA256SUMS` PASS both channels; `bin/h2mp update verify --bundle ... --public-key ...` PASS; bundle content/separation PASS (agent contains no `h2mp-server` binary/unit); `h2mp-wizard version` = `1.0.0-m13.7`; `h2mp version --json` commit `6cbdfd2...`, date `2026-12-25T21:12:52Z`, Go `1.27.5`.
- Independent download from GitHub Release verified: both tarballs and `public.key` match `release-assets.sha256` and expected SHA-256; extracted standalone verifies with 16 artifacts (`manifest_sha256=368cfbf6...`); extracted agent verifies with 14 artifacts (`manifest_sha256=587e3b0b...`).
- VPS independently downloaded the standalone tarball from the exact GitHub Release, verified SHA-256 and signature with `/root/trusted-release-m13.4.pub`, then upgraded.

---

## 2. Security audit — scope, findings, fixes

### Areas audited

- **Authentication/sessions:** password login, lockout counters, Argon2id rehash, TOTP challenges (attempt limits, expiry, replay counter, recovery-code consumption), step-up auth, session token/CSRF hashing, cookie flags (`HttpOnly`, `Secure`, `SameSite=Lax`), session idle/absolute expiry, revoke-session/logout/password-change rotation, admin disable/delete/reset revoking sessions, last-owner protection.
- **Authorization/tenant isolation:** service-layer `Authorize` reloads current RBAC state for every request; API-key scopes intersected with owner permissions; tenant scopes derived only from principal/session; cross-tenant lookups return not-found semantics; bulk preview/execute paths re-authorize in the service layer.
- **CSRF/Origin/HTTP hardening:** strict JSON decoding/unknown-field rejection, Origin/Referer checks, double-submit CSRF hash verification, security headers/CSP/no-store, request ID, rate limiters (login/TOTP/step-up/public subscription), trusted-proxy parsing, subscription-token redaction in logs/problems.
- **Authd:** peercred allowlist on the control Unix socket; callback route exact `/auth`, Basic instance-secret verification with constant-time compare, body/header limits, per-instance rate limiter/concurrency gate, TLS listener, signed offline snapshot TTL/monotonic validation, fail-closed behaviour on malformed/expired state.
- **Agent mTLS:** CA/key file modes, client-certificate verification (CA signature, non-CA, validity, clientAuth EKU, binding Subject tenant/server/agent), credential fingerprint/serial/revocation/expiry binding, timestamp skew, request replay idempotency, in-flight credential revocation, enrollment single-use/expiry, rotation overlap.
- **Certificates/keys:** encrypted private-key storage with record-bound AAD, certificate/key validation, SAN coverage checks, certificate-only hot-reload assignment, renewal failure preserving working material, revocation/unassign safety, master-key rotation coverage.
- **Subscription exposure:** token format/entropy (`h2mp_sub_<8hex>_<43 base64url>`), HMAC hash storage, token returned once only, rotation invalidation, expiry/revocation/user status/quota/gap checks, generic public 404 with redacted instance, no-store/no-referrer/nosniff headers, ETag/304, format allowlist gating.
- **Admin/ops surfaces:** webhook SSRF restrictions (HTTPS by default, private/link-local/loopback blocked, DNS resolved and re-validated per dial, redirects not followed), update-bundle signature + manifest + Core pin validation, backup archive encryption/key wrapping, backup restore schema/integrity checks.

### Findings and fixes

1. **Master-key rotation could silently rotate only a subset of remote node backup keys / large batches (fixed).**
   - `keyrotation.go` requested `RemoteLifecycle().List(..., "backup_key", 500)`, but the request-facing list bound is 200 (and SQLite resets out-of-range limits to 50), silently skipping older wrapped keys. Added `RemoteLifecycleRepository.ListAll(ctx, scope, kind)` (SQLite + PostgreSQL) and used it for key rotation; added fail-closed guards for per-tenant certificate/ACME/DNS/user/notification/instance lists when a batch reaches the 500-row bound so rotation refuses to run partially instead of leaving secrets under the old key.
   - Regression tests: `TestSQLiteRemoteLifecycleListAllReturnsEveryBackupKey` (60 wrapped keys, bounded `List` still caps at 10, `ListAll` returns all 60); existing SQLite/PostgreSQL rotation dry-run/forward/rollback tests pass.
2. **Stale installation schema metadata after upgrade (fixed in `1.0.0-m13.7`).**
   - Live check after `1.0.0-m13.5 -> 1.0.0-m13.6` showed `/api/v1/system/info` reporting `schema_version: 12` while `/api/v1/system/health` and the database reported 13; the helper updated `install.json` but not the persisted `installation` row, and `SystemInfo` trusted that row.
   - Fixed `migrateDatabase` to synchronize `installation.schema_version` and `installation.product_version` after successful migration, and `SystemInfo` to report the live migrated store schema with the stored row as fallback. Regression tests added: `TestUpgradeUpdatesInstallationSchemaMetadata` and `TestM13SystemInfoReportsLiveSchemaVersion`. Verified live on VPS after `m13.7`: `installation_row=(13, '1.0.0-m13.7')` and `/system/info` reports schema 13.
3. **Subscription 404 investigation (no accidental 404 found in final release).**
   - On `1.0.0-m13.5`, the three native endpoints did not exist (404 before upgrade); migration `0013_native_subscription_formats` appended `xray`, `singbox-full`, `mihomo` to the existing active subscriptions' formats and updated the delivery-stat check constraint. VPS pre-upgrade inspection showed 2 active users, 2 active subscriptions, 2 active recoverable `userpass` credentials, 0 open accounting gaps, 1 running enabled instance, 1 valid ACME certificate.
   - After upgrade to `1.0.0-m13.7`, all native and legacy formats return 200 with correct content types/headers; only intentional negative cases return the generic redacted 404. Fail-closed 404 conditions remain deliberate: revoked/expired subscription, disabled/expired/deleted/quota-exceeded user, blocking exhausted/zero quota, open accounting gap affecting user/instance, no renderable linked instance, non-recoverable human-chosen `userpass` credential (by design; reversible human passwords are never stored), or format not enabled.
4. **Auth/authz/tenant/mTLS/certificate review:** no additional critical defect was identified in the audited paths; the existing fail-closed boundaries and regression suites are preserved intact.

Reported race (`TestRemoteExpiredEnrollmentTokenAndInFlightRevocation`): targeted `go test -race ./internal/agentremote -run TestRemoteExpiredEnrollmentTokenAndInFlightRevocation -count=1 -v` PASS; full `go test -race ./... -count=1` PASS (`EXIT=0`) after all campaign changes.

---

## 3. Core / client compatibility and native subscriptions

- **Pinned Hysteria Core unchanged:** `v2.14.1`, commit `9e099131c474a699d2c310bab676d0d717c497f0`, SHA-256 `a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2`, size `25313440`. No update was necessary.
- **Server feature parity:** instance config supports Salamander and Gecko (`obfs` + packet bounds), congestion (`bbr` profile standard/conservative/aggressive), Brutal bandwidth (`up_mbps`/`down_mbps`, loss compensation), and `ignoreClientBandwidth`; persisted in encrypted revisions, rendered into YAML, editable in Web Panel, emitted into all subscription formats, and covered by diagnostics. VPS config preserves `obfs.type: salamander` and `auth.type: http` after both upgrades.
- **Native client formats:** `/sub/v1/{token}/xray` (4988 bytes live), `/sub/v1/{token}/singbox-full` (3146 bytes), `/sub/v1/{token}/mihomo` (2498 bytes); curated variants BBR standard/conservative/aggressive, Xray Reno fallback, selector/url-test/fallback groups, loopback Clash API for sing-box, explicit Brutal bandwidth only when both template rates exist and server ignores-client-bandwidth is false, hopping variants only with an active applied hopping profile. All TLS verification flags are false/off for insecure bypass in the generated configs; self-signed pinning is automatic only when needed (VPS uses trusted ACME cert, so no pin).
- **Legacy formats preserved:** `/sub/v1/{token}/uri`, `/clash`, `/singbox`, `/json`, default `/sub/v1/{token}` (prefers `uri`) and `/qr?format=png|svg&size=64..2048` all return 200 live.
- **Real validators (live VPS configs pulled and checked locally):**
  - Xray `26.12.22` `run -test -c xray.json` → exit 0 for native; legacy not applicable.
  - sing-box `1.14.11` `check -c` → exit 0 for `singbox-full` and legacy `singbox`.
  - Mihomo `1.19.36 -t -d <dir> -f` → exit 0 for native `mihomo` and legacy `clash`.
- **Local validator scenario suite:** `TestNativeConfigsWithActualCoreValidators` (Gecko + hopping + Brutal, no-obfs/no-hop/no-bw, Salamander + random hop; all three cores) PASS in 69.45s against `/home/x/h2mp-w2/tools/{xray,sing-box,mihomo}`.
- **Structural live checks:** xray outbounds tags `edge - BBR standard/conservative/aggressive`, `edge - Reno fallback`, `direct`, balancer `h2mp-auto`; sing-box outbounds include variants + `auto`, `select`, `direct`, route final `select`, `experimental.clash_api.external_controller=127.0.0.1:9090`; Mihomo groups include variants, `H2MP` select, `Auto` url-test, `Fallback` fallback; URI all `hysteria2://` with `obfs=`; no insecure/skip-cert-verify true anywhere.

---

## 4. Accounting, subscription reliability and 404 behaviour

- **WAL/accounting/quota/gaps:** existing WAL cursor/gap durability, idempotent ingest, reservation/quota evaluation, reconciliation sweeps and fail-closed auth/subscription gates remain intact. Dedicated real-stack gap E2E and M8/M9 E2E tests are now committed and pass in full suites.
- **Live VPS accounting:** `accounting/gaps` total 1, open 0 (one previously reconciled gap); reconciliation summary `open_gaps=0`, `reconciled_gaps=1`, no fabricated bytes; subscription delivery analytics succeeded for all formats during the acceptance fetch (`success=25`, no new denials caused by the campaign; the 2 denied entries are the deliberate unknown-token/unknown-format negative probes recorded by the analytics test window); fetch counts increment only on successful delivery.
- **Subscription response contract verified live:** 200 with `Cache-Control: no-store`, `Referrer-Policy: no-referrer`, `X-Content-Type-Options: nosniff`, quoted SHA-256 `ETag`; `If-None-Match` returns 304; QR returns `image/png`; unknown token returns generic 404 with `code=not_found`, `detail="subscription not available"`, `instance=/sub/v1/[redacted]/xray`; unknown format returns 404. No tokens/secrets were printed or written to reports/logs during verification.

---

## 5. Web Panel acceptance

- **New/updated UI pages (built into embedded SPA, verified served live from VPS):**
  - `Infrastructure -> Updates`: list verified signed Agent bundles, upload signed Agent bundle with step-up re-authentication, create canary/percentage/rest wave plans (optional server targets), view target status/details, abort plans with step-up. Live chunks served 200 and contain `Upload signed bundle`; API `/api/v1/updates/bundles` and `/api/v1/updates/plans` return 200.
  - `Reliability -> Notification channels`: create/edit/delete/test webhook channels, write-only encrypted signing secret, minimum severity, event types, delivery history. Live chunk served 200 and contains `Add webhook channel`; API `/api/v1/notification-channels` returns 200; alerts page links to channels and no longer claims external channels are deferred.
  - `Infrastructure -> Servers & agents -> Node backups`: list per-server node backups, queue encrypted node backup via owning Agent, queue node restore with typed `RESTORE <id>` confirmation and step-up auth. Live chunk served 200 and contains `Node backups`.
  - Existing areas remain available: instances/config/obfs/congestion/bandwidth/diagnostics, users/credentials/profiles/plans, subscriptions/native URLs/QR, certificates/ACME, firewall/ports/hopping, servers/agents/enrollment/revoke, accounting/gaps/quotas/usage, backups/restore, monitoring/alerts/live/ops/jobs, security/audit/roles/API keys/settings/logs. Live admin API checks: servers local/online, health online, firewall plan 200 `desired_rules=6`, `drift=false`, `actual_known=true`, 6 rules, certificate `wizard-panel-panel.jol.mom` valid ACME auto-renew remaining 89 days, monitoring snapshot fresh with 11 metrics, users `delta2`/`client1` active.
- **Capability matrix updated:** remote Agent updates and webhook notification channels moved from Partial to Yes; added remote node backups/restore UI row.
- **Deliberate remaining limitation:** control-plane host self-upgrade/uninstall is still privileged helper CLI maintenance (no unprivileged panel self-upgrade API); only webhook notification channels are implemented (email/other catalogue deferred). These are recorded in `known-limitations.md` and below.

---

## 6. Backup, restore, upgrade and rollback evidence

### VPS backups created before upgrade (host-level complete + consistent DB)

1. Pre-m13.6 backup:
   - Path: `/root/h2mp-backups/pre-m13.6-20261225T210053Z/`
   - `backup.tar.gz` (148 MB) SHA-256 `a230ab6cb980c12dab2c17de750f14721d5e09b9c1d5491f423542771bdedd35`
   - consistent `db/h2mp.db` SHA-256 `2570de1da5ec4341c9219bb489635dc5d1840e39f84b6315ded9d95e907ed4b8`
   - covers `/etc/h2mp`, `/etc/h2mp-authd`, `/var/lib/h2mp` (excludes live db/wal/shm; consistent snapshot in `db/h2mp.db`), `/var/lib/h2mp-authd`, `/var/lib/h2mp-agent`, `/usr/local/lib/h2mp`, `/usr/local/bin`, `/etc/systemd/system`, trusted release key; manifest/install metadata/stable files.
   - Isolated restore test: extracted to fresh temp dir; SQLite `integrity_check=ok`; counts users=2, subscriptions=2, credentials=2, instances=1, certificates=1, usage events 1781, audit events 81; `master.key` mode 0600 owner `h2mp:h2mp`; 32 key/state files and 7 config files present; temp restore removed.
2. Pre-m13.7 backup:
   - Path: `/root/h2mp-backups/pre-m13.7-20261225T212017Z/`
   - `backup.tar.gz` (205 MB) SHA-256 `e82c25b43dfe740b5568d702b19c7821a060ab2674ea748a3503a43d3547b78b`
   - consistent `db/h2mp.db` SHA-256 `96d30e8b0878301ca162f6e798f228119fdc2eb03af97b7b426f813e57b5b107`
   - `sha256sum -c SHA256SUMS` OK; required archive entries present; DB integrity `ok`; counts users=2, subscriptions=2, usage events 1894. (Per-file verification only for this backup; full isolated-extraction restore drill was executed for the pre-m13.6 backup above and unit/integration restore tests run in Go.)
3. Helper-created pre-upgrade encrypted DB backups:
   - `/var/lib/h2mp/backups/pre-upgrade-1.0.0-m13.5-20261225T210222Z.h2mpbak`
   - `/var/lib/h2mp/backups/pre-upgrade-1.0.0-m13.6-20261225T212235Z.h2mpbak`
4. Rollback snapshot readiness:
   - Latest snapshot `/var/lib/h2mp/upgrade-snapshots/pre-20261225T212234Z/` contains `h2mp`, `h2mp-server`, `h2mp-agent`, `h2mp-helper`, `h2mp-authd`, `hysteria`, units, and `install.json`; snapshot `h2mp-server version` reports `1.0.0-m13.6`, matching the pre-upgrade version. Pre-upgrade backup + snapshot together satisfy the helper rollback procedure (`h2mp-helper upgrade --rollback --backup <...> --snapshot-dir <...> --confirm`). Actual live rollback execution was **not** performed (readiness only); failure-path rollback (migration failure and post-upgrade health failure, restoring binaries/units/metadata/DB) is covered by `TestUpgradeRollbackOnMigrationAndHealthFailure` and passed in the full Go suite.
5. `1.0.0-m13.5 -> 1.0.0-m13.6` upgrade:
   - pre-upgrade services all active; signed bundle verified; helper output `upgraded 1.0.0-m13.5 -> 1.0.0-m13.6 (schema 13)`; pre-upgrade backup path recorded; all four services active; local and public HTTPS health 200 (`ssl_verify_result=0`); Core v2.14.1 hash match; instance running; migration 0013 applied; subscriptions formats expanded to all seven; doctor PASS; instance log `server up and running :443`.
6. `1.0.0-m13.6 -> 1.0.0-m13.7` upgrade:
   - signed bundle downloaded from exact GitHub Release, SHA-256 OK, signature verified; helper output `upgraded 1.0.0-m13.6 -> 1.0.0-m13.7 (schema 13)`; pre-upgrade backup `/var/lib/h2mp/backups/pre-upgrade-1.0.0-m13.6-20261225T212235Z.h2mpbak`; all four services + `h2mp-instance@edge` active; `h2mp-server`/`h2mp-wizard` report `1.0.0-m13.7`; DB integrity `ok`; live schema 13; `installation_row=(13, '1.0.0-m13.7')`; subscriptions intact with all formats; instance running; usage events preserved and increased (1919); local/public health 200/ssl=0; doctor PASS.
7. Migrations/tests: SQLite migration suite through schema 13 and PostgreSQL 16.2 contract/migration/integration suites passed after campaign changes; migration `0013_native_subscription_formats` expands delivery-stats format constraint and adds native formats to existing non-empty profiles/plans/subscriptions. VPS SQLite migration 12→13 applied successfully with data preserved.

---

## 7. VPS health after final upgrade (`1.0.0-m13.7`)

- **Install metadata:** version `1.0.0-m13.7`, commit `6cbdfd27e3c14f629644aaff418eb39cdc8e29a7`, schema 13, channel `standalone`, Core `v2.14.1`, Core SHA-256 matches pin.
- **Services:** `h2mp-server`, `h2mp-agent`, `h2mp-authd`, `h2mp-helper`, `h2mp-instance@edge` all `active`.
- **Health/TLS:** `https://127.0.0.1/healthz` 200; `https://panel.jol.mom/healthz` 200 with `ssl_verify_result=0`; panel cert subject `CN=panel.jol.mom`, issuer Let's Encrypt `YE1`, valid `2026-12-25` to `2027-03-25`, SAN `DNS:panel.jol.mom`.
- **Listeners:** Hysteria2 UDP `*:443` (pid owned by running hysteria); panel TCP `*:443` and `*:80`.
- **Firewall:** `inet h2mp` table present; API plan `desired_rules=6`, `desired_chains=1`, `drift=false`, `actual_known=true`; live `nft` input chain accepts TCP 80/443/8443 (note: idempotent duplicate entries already present from earlier operations were observed and left untouched; drift reports false).
- **Agent/accounting:** local server `online`, instance_count 1/running 1; agent heartbeat fresh at `2026-12-25T21:24:43Z`; agent WAL/identity/status files present; open accounting gaps 0.
- **Hysteria/diagnostics:** API diagnostics checks `config/listener/auth/obfs/dns/tls/profiles/local_firewall/service` all `pass`; `provider_firewall=unverified` (expected explicit limitation); Core binary `/usr/local/lib/h2mp/hysteria` SHA-256 `a6890bfd...`; config preserves `listen :443`, strict SNI guard, HTTP auth, Salamander obfs.
- **Subscriptions:** all three native URLs (`xray`, `singbox-full`, `mihomo`) and legacy (`uri`, `clash`, `singbox`, `json`), default, and QR return 200; ETag 304 works; unknown token/format return generic redacted 404; live configs validated by actual Xray/sing-box/Mihomo binaries; subscription analytics records successful deliveries per format; no unexpected subscription 404s observed.
- **Web Panel:** SPA index and lazy chunks for Updates/Notification channels/Servers (node backups) served 200 with expected UI strings; new management APIs return 200.

---

## 8. Exact commands and results (summary)

Local/WSL gates (all after campaign changes; final `m13.7` run):

- `go vet ./...` → `VET=0`
- `go test ./... -count=1` → `TEST=0` (all packages `ok`; first full run listed 33+ packages passing)
- `go test -race ./... -count=1` (CGO_ENABLED=1, CC=/usr/bin/gcc, `/opt/go/bin/go` 1.27.5) → `EXIT=0`
- `H2MP_XRAY_BIN=... H2MP_SINGBOX_BIN=... H2MP_MIHOMO_BIN=... go test ./internal/helper -run TestNativeConfigsWithActualCoreValidators -count=1 -v` → PASS (69.45s)
- PostgreSQL 16.2 userspace cluster on `127.0.0.1:5433` (`H2MP_TEST_POSTGRES_DSN=postgres://audituser@127.0.0.1:5433/postgres?sslmode=disable`): `go test -count=1 ./internal/store/postgres/...` → ok; `go test -count=1 -run Postgres ./internal/app` → ok
- `npm run build` (vue-tsc + Vite) → PASS, 173 modules, new chunks `UpdatesView`, `NotificationChannelsView`, updated `ServersView`
- `npm test -- --run` → 6 files / 25 tests passed
- Targeted new/changed tests: `TestSQLiteRemoteLifecycleListAllReturnsEveryBackupKey`, `TestUpgradeUpdatesInstallationSchemaMetadata`, `TestM13SystemInfoReportsLiveSchemaVersion`, `TestUpgradeMigratesSchemaV8ToV9AndPreservesData` → all PASS
- Release build script (clean clone of `6cbdfd2`, both channels built twice to dist-a/dist-b) → `REPRODUCIBLE`, `VERIFY-SA=0`, `VERIFY-AGENT=0`, `SUMS-SA=0`, `SUMS-AGENT=0`, `CLI-VERIFY-SA=0`, `CONTENT-SEPARATION=0`
- GitHub Release publish (API) → created `v1.0.0-m13.7` with 17 uploaded assets; independent download verification `sha256sum -c` OK and `release-tool verify` PASS for both channels.

VPS commands/evidence (via protected SSH wrapper; no secrets printed):

- pre-upgrade state: OS Ubuntu 24.04 LTS; version `1.0.0-m13.5`, schema 12, all services active.
- backup/restore commands executed as described in §6; `BACKUP_VERIFY=PASS`; `sha256sum -c SHA256SUMS` OK; `PRAGMA integrity_check` `ok`; isolated restore counts/keys verified.
- upgrade command: `h2mp-helper upgrade --bundle /root/h2mp-1.0.0-m13.7-linux-amd64 --public-key /root/trusted-release-m13.4.pub --confirm --mode standalone --json` → schema 13, all services active, health 200, doctor PASS.
- live subscription probes: `curl` GET to `/sub/v1/{token}/{xray|singbox-full|mihomo|uri|clash|singbox|json}`, default and `/qr?format=png&size=128`; statuses and headers recorded; ETag conditional GET 304; negative unknown token/format 404 generic; local validator commands all exit 0 as listed in §3.

---

## 9. Remaining NOT VERIFIED / BLOCKED / limitations

- **Live rollback execution on VPS:** not executed (only readiness artifacts/snapshot verified; failure-path rollback covered by automated Go tests).
- **Control-plane host self-upgrade/uninstall via Web Panel:** not implemented by design (privileged helper CLI only; no unprivileged panel self-upgrade API). Agent update bundles/plans are fully manageable in the Web Panel.
- **Notification channels:** only webhook channels enabled; email/other catalogue/notifications remain deferred.
- **Third-party GUI client behavior:** actual GUI client import/refresh/selector/variant selection (v2rayN/Clash Verge/Hiddify/Karing/mobile) NOT VERIFIED; only real core validators and served-config structure were verified. sing-box selector control via Clash API was verified in prior local mission, not through a third-party GUI.
- **Independent hypervisor multi-node Mode B E2E / arm64 / bare metal / non-WSL kernels:** NOT VERIFIED (WSL2 shared-kernel evidence only).
- **Independent third-party penetration test (G-D06):** NOT VERIFIED/not performed; this audit is internal review + live acceptance, not a universal security PASS.
- **Production signing-key ceremony and out-of-band trust-root distribution:** NOT EXECUTED; campaign disposable Ed25519 key used (`public.key` above).
- **PostgreSQL on the live VPS:** VPS is SQLite standalone; PostgreSQL schema/migration/integration tests passed on PostgreSQL 16.2 in the lab, not live-upgraded on this VPS (upgrade path uses SQLite).
- **Provider firewall / external UDP reachability:** explicitly unverified by design; diagnostics retain `provider_firewall=unverified`. Local `inet h2mp` state is healthy.
- **`1.0.0-m13.6` release:** remains published as a superseded pre-release; `1.0.0-m13.7` is the final verified release installed on the VPS.
