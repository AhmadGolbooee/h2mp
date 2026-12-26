# H2MP — Comprehensive Post-M13 Independent Full-System Audit

- **Audit date:** 2026-12-26
- **Repository:** `D:\Project\hy` (`master`)
- **Baseline M13 completion commit:** `e0f072bff0b04e592b500a2065710f63b039d605` (2026-12-24, docs: reflect M12/M13 closure status and current limitations)
- **Audited HEAD before remediation edits:** `542e588ddc2672ffc20ca99a428afdf20b9e32a4` (2026-12-26, docs: add post-report live subscription fix report)
- **Scope:** all work after M13 completion (commits `e0f072b..542e588`) plus independent verification of the live test VPS.
- **Constraints honored:** no commits, pushes, tags, releases, artifact publication, VPS upgrades or application deployments were performed in this campaign. Pre-existing unrelated user work (`architecture/implementation/gate-matrix.md`, `h2mp-acc-rootfs.tar`, `research/independent-full-project-audit.md`) was preserved untouched. All remediation changes remain uncommitted in the working tree for owner review.
- **Secret handling:** no credentials, tokens, obfuscation passwords, ECH private keys, subscription URLs/tokens or private keys are reproduced in this report.

---

## 1. Executive summary

### Most important findings

1. **Certificate-expiry alerting was broken (fixed, High/Medium).** The `certificate_expiry` alert category constant was added post-M13 but omitted from `alertCategories`. The seeded default "Certificate expiring" rule failed validation, `InitializeTenantAutomation` returned an error that server startup ignored, and the Web Panel could not select/create the category. Fixed in `internal/domain/platform_m9.go`; added regression test; frontend filter/form options updated. Alert evaluation and wizard expiry watch were also widened from "auto-renew due only" to all valid/expiring inventory certificates.
2. **Renewed panel TLS certificates never reached the running server (fixed, High).** The installer wizard wrote `/etc/h2mp/panel-tls/panel.crt|key` once and configured `h2mp-server` and the Agent gateway from them. ACME renewal updated certificate inventory only; `ServeTLS` loaded the files once. After the 90-day certificate lifetime the panel/Agent gateway would expire despite renewal. Fixed end-to-end: wizard/installer/doctor now give the panel service user ownership of `panel-tls` (0700/0600); renewal atomically refreshes the fixed files (with hostname guard and audit); `h2mp-server` reloads certificate files for both the panel HTTPS listener and the remote Agent gateway without restart. Regression tests added.
3. **Imported self-signed certificates were treated as trusted in subscriptions (fixed, High/Medium).** `subscriptionInstancesTx` checked only `Origin != self_signed`, so an imported self-signed certificate omitted client pinning and produced broken TLS subscriptions. Fixed to require `Issuer != Subject` (matching diagnostics/auto-selection); regression test added.
4. **Master-key rotation failed for tenants with ≥200 subscriptions (fixed, Medium).** Subscription token ciphertext rotation used a capped `List(200)` and refused at the batch bound. Added `SubscriptionRepository.ListAll` (SQLite + PostgreSQL) used by rotation; regression test with 205 subscriptions passes.
5. **Wizard silently reused stale DNS provider credentials (fixed, Medium).** Re-running the wizard with an existing `wizard-<host>` provider reused the stored (possibly rotated) Cloudflare token instead of applying the freshly preflighted token. Added `PATCH /api/v1/dns-providers/{id}` service/route and wizard update call; regression test verifies credential rotation and no secret echo.
6. **Onboarding "Link profile" action was unreachable when an instance was unlinked (fixed, Medium).** The button was gated on the same computed value that returned null when no profile was linked. Fixed with a concrete `linkTargetProfile` fallback; vitest regression added.
7. **Smaller correctness/security hardening fixed:** wizard port/trusted-proxy input validation (newline/env-file injection prevention), wizard preflight path/body provider-ID match + DNS verify timeout bound, Xray multi-instance direct-DNS host list, wildcard admin render/diagnostics fallback, wildcard SAN diagnostics skip, proxied DNS origin-leak rejection, ACME wizard account directory mismatch fail-closed, bracketed IPv6 host normalization, `GetServerLive` server lookup by ID, subscription analytics unbounded count.

### Overall verification status

| Area | Status |
|---|---|
| Full Go test suite (SQLite, all packages) | **PASS** |
| `go vet ./...` | **PASS** |
| Go race detector (changed packages) | **PASS** (exit 0; app 298s, api 428s, server 103s, clientconfig, sqlite 191s, acme, wizard, install, domain, testutil all `ok`) |
| Frontend `vue-tsc`, ESLint, Vitest, production build | **PASS** (7 files / 26 tests) |
| Pinned Xray/sing-box/Mihomo actual validators | **PASS** (all scenarios incl. ECH, Gecko, Salamander, hopping, Brutal, IPv6, fragment aliases) |
| Real pinned Hysteria Core v2.14.1 ECH key startup | **PASS** (loopback server started with generated ECH key PEM; logged ECH enabled + server up) |
| SQLite migrations 13/14 upgrade + legacy data preservation | **PASS** |
| PostgreSQL runtime integration tests | **BLOCKED** (no PostgreSQL server binary installed in this environment; tests skipped) |
| Live VPS non-destructive verification | **PASS** (version/schema/services/instance/firewall/hopping/subscriptions/validators) |
| Third-party GUI client import/refresh/selector UX | **NOT VERIFIED** |
| Real-network data-plane DPI/speed behavior (Gecko/hopping/Brutal/ECH) | **NOT VERIFIED** |
| Clean Ubuntu VM fresh-install/upgrade acceptance | **NOT VERIFIED** in this campaign (wizard acceptance tests only) |
| Live VPS rollback execution | **NOT EXECUTED** (readiness only, unchanged from prior report) |

**Release readiness assessment:** **Not release-ready to ship without owner review.** The remediation fixes resolve all critical/high/medium defects discovered in this audit and all mandatory local gates pass; however PostgreSQL runtime integration, clean-VM installer acceptance, third-party GUI/data-plane validation, and an owner-reviewed release ceremony remain open. No new release was built or deployed, per instructions.

---

## 2. Baseline, inventory and architecture map

### 2.1 Post-M13 commit range

Commits after M13 completion `e0f072b` through `542e588`:

| Commit | Summary |
|---|---|
| `f08931c` | release: prepare 1.0.0-m13.2 installer bundles and docs |
| `b151b6d` | docs(install): one-command standalone installer script |
| `164cd8e` | feat(install): offer all four profiles in one-command installer |
| `0db87db` | feat: web-first onboarding, auto TLS/auth/profile management and diagnostics |
| `616464a` | feat: Salamander obfs support and wizard firewall fix (m13.4) |
| `9324f39` | fix: probe wizard-TLS HTTPS listener during upgrade health check (m13.5) |
| `7d019d9` | feat: complete native subscriptions and Web Panel management (m13.6) |
| `6cbdfd2` | fix: synchronize installation schema metadata on migration (m13.7) |
| `593f4a7` | docs: m13.7 reliability and client acceptance final report |
| `6ef4b79` | feat: persist encrypted subscription token links in Web Panel (m13.8) |
| `9218d95` | feat: subscription usage reporting, creation quotas, live node traffic (m13.8) |
| `c7dbbe0` | feat: align Xray/sing-box subscriptions with app-importable normal/fragment configs |
| `12a04f6` | feat: Cartesian Hysteria2 variants, ECH server/client, variant diagnostics (m13.9) |
| `fe7e803` | chore: point installer at 1.0.0-m13.9 release |
| `eb3abb7` | docs: record 1.0.0-m13.9 release and VPS upgrade verification |
| `542e588` | docs: add post-report live subscription fix report |

Tags present: `v1.0.0-m11`, `v1.0.0-m11.1`, `v1.0.0-m13.2`, `v1.0.0-m13.3`, `v1.0.0-m13.4`, `v1.0.0-m13.5`. Release `v1.0.0-m13.9` is published on GitHub (17 assets) and its source is `fe7e803`.

### 2.2 Feature inventory (post-M13)

1. **Installer/wizard campaign**
   - New `h2mp-wizard` binary (`cmd/h2mp-wizard/{main,bootstrap,client,enroll,install,state}.go`) with profiles standalone/control-plane/node/all-in-one, resumable non-secret state, helper bootstrap from verified signed bundle, secret-via-env/fd/stdin, Cloudflare preflight, optional A/AAAA record management, DNS verification, DNS-01 panel certificate issuance, panel TLS wiring (`/etc/h2mp/panel-tls`, `/etc/h2mp/server-flags.env`), Agent gateway listener (8443), optional local firewall stage, doctor/report.
   - `install.sh` one-command installer for four profiles (downloads/verifies signed bundle, asks questions, drives wizard).
   - Control-plane-only profile (`--panel-only`) in helper/install/doctor: no local Agent binary/service/config and no Hysteria Core.
   - `EnvironmentFile=-/etc/h2mp/server-flags.env` + allowlisted `applyServeFlagEnvironment` server env mapping; explicit argv wins.
   - Upgrade health probes TLS-configured panels using `server-flags.env`.
   - `migrateDatabase` synchronizes `installation.schema_version`/`product_version`; `SystemInfo` reports live migrated schema.
   - Installer/doctor directory custody updates (including panel-tls ownership, wizard state file, agent-ca).
2. **Web Panel / onboarding**
   - New/updated views: Setup wizard (`OnboardingView`), Access profiles, Auth policies, Updates (signed Agent bundles + coordinated wave plans), Notification channels, Node backups/restore + live node info in Servers, Subscription usage/analytics/diagnostics/native URLs, Instance ECH/obfs/congestion/bandwidth editor, alert/alert-rule category updates, nav/routes/command palette.
   - Auto instance config management: trusted certificate auto-selection, default access profile auto-link/template population, auth-mode metadata reconciliation, self-signed auto-pin in subscriptions.
   - Instance diagnostics endpoint + UI.
3. **Subscriptions**
   - Seven persisted formats: legacy `uri`, `clash`, `singbox`, `json`; native `xray`, `singbox-full`, `mihomo`. Fragment aliases `xray-fragment`, `singbox-full-fragment` resolved at delivery time (deprecated/inert for Hysteria2 QUIC, compatibility only).
   - Native renderers with Cartesian variants: BBR standard/conservative/aggressive × base/hop, Xray-only Reno × base/hop, conditional Brutal × base/hop; stable IDs/tags; machine-readable exclusions/diagnostics; exact-representation warnings; no insecure TLS; format-specific pins; mTLS fail-closed; server-matched obfs/ECH/hopping.
   - Encrypted recoverable subscription token ciphertext (migration 0014) + admin `url_path`/`url_paths` links; create/rotate responses; bulk URL paths.
   - Subscription usage/quota endpoint and `Subscription-Userinfo` headers; subscription analytics (deliveries by format/outcome, series, active/revoked/expired/expiring, rotation/revocation counts); public usage endpoint.
   - Creation quotas on user create (traffic limit convenience or quota list); creation quota permission enforcement.
   - Live node info endpoint (connected users/connections, per-user 60s upload/download rates, stale online evidence handling).
4. **Hysteria2 server config/Agent/Helper**
   - Salamander and Gecko obfs, Gecko packet bounds, server congestion/BBR profile, server bandwidth limits + loss compensation toggle, `ignoreClientBandwidth`, ECH (`tls.ech` key generation/import/validation, redaction, placeholder resolution on update, `ech.keyPath` YAML, Agent desired-state write-only key delivery, helper `ech-keys.pem` 0600 owned by Core UID).
   - Core config input/validation/redaction/desired-state/helper paths/tests.
5. **Native subscriptions + migration 0013**
   - Delivery stats format CHECK expansion and backfill of native formats to non-empty profile/plan/subscription format arrays; native format API enums/CLI/OpenAPI.
6. **API/OpenAPI**
   - New routes: subscription usage/diagnostics, public usage, instance diagnostics, server live, wizard DNS/cert/TLS-material/expiry endpoints, DNS provider PATCH (remediation addition).
7. **Security/operations fixes from prior campaign included in range**
   - Master-key rotation batch-completeness for remote backup keys, install schema metadata sync, subscription token 404 investigation, live acceptance, backup/restore verification.

### 2.3 Architecture / dependency map (relevant post-M13 paths)

```
cmd/h2mp-wizard ──► release.VerifyBundle/VerifyAgentBundle ──► install (helper bootstrap)
       │                 │
       │                 └─► h2mp-helper install/upgrade/doctor (root, fixed paths)
       └─► panel REST API (session/API key; loopback HTTP pre-TLS, HTTPS post-TLS)
              ├─► app.Wizard* ─► app.ACME/DNS provider ─► acme (Cloudflare/ACME DNS-01)
              ├─► app.Instance* ─► core config/ECH/cert ─► Agent desired state ─► helper files ─► Core systemd
              ├─► app.Subscription* ─► clientconfig render/variants/diagnostics
              ├─► app.Notification*/Alerts ─► notify webhook / alerts
              ├─► app.RemoteLifecycle/Update* ─► ops engine ─► Agent (remote mTLS) ─► helper node backup/update
              └─► store (SQLite standalone / PostgreSQL centralized; migrations 0013/0014)
web SPA (embedded internal/web/dist) ──► API/OpenAPI
h2mp-server ──► TLS cert reloader (panel HTTPS + Agent gateway), serve flags env, web SPA, API, agent gateway/authd
```

---

## 3. Subsystem audit results

### A. Subscription and Variant Generation — **PASS** (with noted limitations)

- All renderers and native Cartesian variants reviewed and exercised by tests plus real pinned validators.
- Completeness/uniqueness: tests cover 10/8/8 variants with hints+active hopping; conditional counts 4/3/3 base, Reno exclusion for sing-box/Mihomo, Brutal conditional on explicit hints and `ignoreClientBandwidth=false`, hopping only with active profile, Gecko bounds/obfs/ECH/pin propagation, mTLS fail-closed, fragment aliases deprecated/inert.
- Token lifecycle: create/rotate hashes + encrypted ciphertext; old token 404; encrypted links survive master-key rotation (fixed >200 bug, test added); revoked/expired/disabled/gap/quota failures fail closed with generic 404; delivery stats/usage headers work.
- Diagnostics expose no secrets; exact-representation warnings for legacy formats; deprecated/inert labels for fragment aliases.
- **Limitations:** legacy formats intentionally omit variants/pins/ECH; Xray `/xray` returns an array of complete documents (per-variant + aggregate), which third-party GUIs may or may not import as a multi-document subscription — **third-party GUI behavior NOT VERIFIED**.

### B. Hysteria2 Core and Networking — **PASS** (runtime ECH now verified) / data-plane **NOT VERIFIED**

- Server config validation/YAML reviewed; Salamander/Gecko, congestion/BBR, bandwidth/loss compensation, ignoreClientBandwidth, ECH key path all covered by unit/API/document tests.
- **Real Hysteria Core v2.14.1** started on loopback with a generated ECH key file and config (`ech.keyPath`), logged `ECH enabled` and `server up and running` → **PASS**.
- Hopping: server/profile/firewall redirect + port allocations verified via tests and live VPS (`UDP 21000-21010 -> 443`, active profile fixed 30s).
- TLS/SNI/ALPN/pins/mTLS/ECH matching reviewed; no insecure flags; sing-box unmappable whole-cert pin and mTLS fail closed.
- IPv4/IPv6 rendering and multi-instance rendering validated by actual Xray/sing-box/Mihomo binaries.
- **Not verified:** real-network QUIC behavior, DPI resistance, BBR/Reno/Brutal throughput, hopping effect, Gecko/ECH live handshakes; QUIC window/MTU/GSO/PMTUD tuning intentionally not exposed.

### C. Security — **PASS (within audit scope)**, with residual risks documented

- Auth/session/RBAC/tenant boundaries/CSRF/Origin/step-up/idempotency remain covered by existing suites; new endpoints enforce permissions (`subscription:read`, `instance:read`, `server:read`, `dnsprovider:write`, `certificate:write/read`), reject unknown query/body fields, redact secrets.
- New ECH/obfs secrets are write-only/redacted; placeholder resolution preserves previous secrets only for authorized config updates; ECH private key delivered only via desired state to helper 0600.
- Wizard secrets use env/fd/stdin, never argv/state; token redaction in logs/problems verified by existing tests; DNS provider update does not echo tokens.
- Remediation closed: panel TLS renewal/refresh and service ownership; wizard env-file newline injection; proxied DNS origin leak; preflight path/body mismatch; ACME account directory mismatch.
- **Residual/accepted risks:** subscription `url_path`/`url_paths` are decryptable by any principal with `subscription:read` by design (encrypted persistent links feature); notification channels remain webhook-only; provider firewall cannot be verified from host; no independent third-party penetration test.

### D. Backend, Database and API — **PASS (SQLite)** / PostgreSQL runtime **BLOCKED**

- Migrations 0013/0014 SQLite upgrade from v12 preserving legacy data/formats/stats verified; idempotent rerun verified; checksum/parity test passes (14 migrations each dialect).
- Migration 0013 PostgreSQL SQL reviewed: constraint drop/add (inline check name), JSONB backfill; 0014 adds BYTEA with empty default. Store SQLite/PostgreSQL subscription code includes `token_ciphertext` scan/create/update/rotate; new `ListAll` added to both.
- **BLOCKED:** PostgreSQL runtime contract/migration tests could not execute because this environment has only `postgresql-client-16` (no server/`initdb`/`pg_ctl`) and `H2MP_TEST_POSTGRES_DSN` was unset; those packages pass with tests skipped. No PostgreSQL integration PASS is claimed.
- API contracts/authorization reviewed; new PATCH DNS provider route added; OpenAPI enum/schema updated for native formats/templates/wizard.

### E. Agent, Helper and Deployment — **PASS (unit/API/desired-state)**, full Linux root E2E not re-run this campaign

- Desired-state ECH key delivery/validation/write `ech-keys.pem` 0600 helper allowlist verified by unit/API tests and real Hysteria startup with generated PEM.
- Control-plane-only install/doctor/unit filtering reviewed; installer/doctor directory ownership updated and existing install tests pass.
- Panel TLS reloader verified for HTTP/Agent gateway TLS config path; server TLS integration tests pass.
- **Not re-executed this campaign:** full root systemd/nftables M3/M4/M5/M6/M7/M10 harnesses and Mode B remote Agent live E2E (prior evidence remains prior-campaign evidence; unit/API suites pass).

### F. Web Panel — **PASS**

- All new/updated views reviewed for API integration, permission gating, validation/loading/error/empty states.
- Fixed Onboarding link-profile reachability; added alert category options/filter and certificate-expiry hint; rebuilt embedded SPA (`internal/web/dist` changed with new hashed assets; old assets removed by Vite).
- Frontend gates: `vue-tsc`, ESLint, Vitest 7 files/26 tests, Vite production build all PASS.
- **Not verified:** live browser Playwright run and third-party GUI import UX in this campaign.

### G. Installer, Upgrade and Operations — **PASS (unit/acceptance tests)** / clean-VM **NOT VERIFIED**

- `install.sh` reviewed: signed bundle download/verification, four profiles, secret input, wizard driving; control-plane skips local firewall and passes `--no-firewall`; node profile delegates to `enroll --node-side`.
- Wizard acceptance tests pass (TLS stage, preflight failure, one-time password rotation, state secret-free, validation, client behaviors).
- Upgrade schema metadata sync, TLS health probe, backup/restore/rollback failure-path tests pass in suite; helper upgrade path from m13.7→m13.9 was prior-campaign evidence.
- **Residual risk:** `install.sh` feeds prompt answers via stdin based on its own IPv4/IPv6 detection; if detection diverges from the wizard's, prompt alignment could still break (now port/CIDR validation fails fast rather than writing malformed env). Full clean-VM install/upgrade/restore/rollback was not executed in this campaign.

---

## 4. Discovered issues, root causes, fixes and regression tests

| ID | Severity | Subsystem | Root cause | Fix | Regression test(s) |
|---|---|---|---|---|---|
| F-01 | High/Medium | Alerts / domain / Web Panel | `AlertCategoryCertificateExpiry` added to constants but missing from `alertCategories` map → validation rejected seeded default rule and API/UI creation | Added map entry; frontend filter/select/hint; expiry evaluation/watch widened to all valid/expiring inventory certs (not only auto-renew due) | `TestCertificateExpiryAlertCategorySeedsDefaultRule` |
| F-02 | High | Installer TLS / ACME renewal / server | Panel cert files written once; renewal updated inventory only; `ServeTLS` loaded cert once; directory root-owned so service could not rewrite | Wizard/install/doctor set panel-tls 0700/0600 owned by h2mp service user; renewal atomically refreshes files with hostname guard + audit; server reloadable cert provider for HTTPS and Agent gateway | `TestWizardPanelCertificateRenewalRefreshesPanelTLSFiles`, `TestCertificateReloaderPicksUpAtomicReplacement`; existing install/server tests |
| F-03 | High/Medium | Subscriptions TLS trust | Imported self-signed cert (`Origin=imported`, `Issuer=Subject`) treated trusted → pin omitted → clients reject TLS | Require `Origin != self_signed && Issuer != Subject` for trust; otherwise auto-pin fingerprint | `TestImportedSelfSignedCertificateIsPinnedInSubscriptions` |
| F-04 | Medium | Master-key rotation / store | Subscription token rewrap used capped `List(200)` and failed at batch bound; 200+ subscriptions could never rotate | Added `SubscriptionRepository.ListAll` (SQLite/PostgreSQL), used by rotation; analytics counts also use it | `TestMasterKeyRotationRewrapsMoreThan200SubscriptionTokens`, `TestMasterKeyRotationRewrapsSubscriptionTokenCiphertext`, contract suite update |
| F-05 | Medium | Wizard DNS provider | Reuse path ignored fresh preflighted token; no update API existed | Added `UpdateDNSProvider` service + `PATCH /api/v1/dns-providers/{id}` + wizard client update call; preserves config/status, re-encrypts credentials, audits, redacts | `TestUpdateDNSProviderRotatesCredentialsWithoutLeakingSecrets` |
| F-06 | Medium | Onboarding Web UI | "Link profile" button condition referenced `linkProfile` which was null when unlinked; `linkProfile()` returned early | Added `linkTargetProfile` (linked → default → first) used by action and button | `onboarding-link-profile.test.ts` |
| F-07 | Medium/Low | Wizard input validation | Panel port / trusted-proxy strings written into `server-flags.env` without newline/format validation | Added `validatePanelPort` and `validateTrustedProxyList` (`net.ParseCIDR`, control-char rejection) before writing env file | `TestValidatePanelPortRejectsInjectionAndOutOfRange`, `TestValidateTrustedProxyList` |
| F-08 | Low/Medium | Wizard API contract | `POST /wizard/dns-providers/{id}/preflight` ignored path `{id}`; body/path could disagree; DNS verify accepted >10m | Parse path ID, require body match if present, use path ID; reject timeout >10m | Extended `TestWizardEndpointsRequireAuthAndValidation` |
| F-09 | Low | Client config Xray multi-instance | Xray DNS direct-resolution domains included only first instance host, not all unique hosts | Collect all unique server hosts into direct DNS domains; added IPv6/multi-host validator scenario | `TestNativeConfigsWithActualCoreValidators` (`ipv6-host-salamander` scenario); fixtures pass |
| F-10 | Low | Subscription admin render/diagnostics | Wildcard-listen instance without template server failed when request host absent despite hostname SAN available | Fallback to first concrete hostname SAN for wildcard host | covered by subscription/render suites; behavior verified via `go test ./...` |
| F-11 | Low | Instance diagnostics | DNS lookup attempted literal wildcard SAN `*.example.com` | Skip empty/IP/wildcard SANs when selecting hostname | existing diagnostics tests + suite |
| F-12 | Low | ACME/DNS address verify | Proxied verification accepted any non-empty answer despite comment requiring origin not leak | Reject proxied resolution containing origin IP | existing acme/wizard tests; full suite |
| F-13 | Low | Wizard ACME account | Existing reserved wizard account reused even when requested directory URL differed (staging vs production) | Fail closed with conflict when requested directory differs from stored account | existing wizard/ACME tests; full suite |
| F-14 | Low | Client config host normalization | Bracketed IPv6 template host passed brackets to sing-box/Mihomo | Strip outer brackets after host selection/validation | IPv6 validator scenario |
| F-15 | Low | Live node API | `GetServerLive` used capped `Servers().List(1000)` to find one server | Use `Servers().Get` directly | `TestM8ServerLiveStatsAPI` |
| F-16 | Low | Certificate expiry watch | Wizard expiry watch used auto-renew-due query only | List all valid/expiring inventory certs within window, sorted by expiry | full suite |

Additional gate failure caught and corrected during remediation: adding `net/netip` to `cmd/h2mp-wizard/install.go` violated `TestM0StaticConstraints`; replaced with allowed `net.ParseCIDR` import.

---

## 5. Remediation files changed (uncommitted, owner review pending)

New files:
- `implementation/internal/app/panel_tls.go` — atomic panel TLS file refresh on renewal with hostname guard and audit.
- `implementation/internal/server/tlsreload.go` — reloading panel/Agent-gateway certificate provider.
- `implementation/internal/server/tlsreload_test.go`
- `implementation/internal/api/panel_tls_renewal_test.go`
- `implementation/internal/api/dns_provider_update_test.go`
- `implementation/internal/app/post_m13_regressions_test.go`
- `implementation/cmd/h2mp-wizard/validation_test.go`
- `implementation/web/tests/unit/onboarding-link-profile.test.ts`

Modified source (non-build):
- `implementation/internal/domain/platform_m9.go`
- `implementation/internal/app/{subscriptions,acme,alerts,wizard,dnsproviders,diagnostics,keyrotation,node_live,plans,service}.go`
- `implementation/internal/server/server.go`
- `implementation/internal/api/{handlers_m13,handlers_wizard,routes}.go`
- `implementation/internal/store/subscription.go`, `internal/store/{sqlite,postgres}/subscription.go`, `internal/store/storetest/contract_m8.go`
- `implementation/internal/clientconfig/{native,render}.go`
- `implementation/internal/acme/dnsrecords.go`
- `implementation/internal/install/{install,doctor}.go`
- `implementation/internal/helper/native_validator_test.go`
- `implementation/cmd/h2mp-wizard/{install,client}.go`
- `implementation/internal/api/wizard_endpoints_test.go`
- Frontend: `implementation/web/src/views/{AlertsView,AlertRulesView,OnboardingView}.vue`; rebuilt `implementation/internal/web/dist/**`.

Unrelated pre-existing changes preserved: `architecture/implementation/gate-matrix.md` (modified), `h2mp-acc-rootfs.tar` (untracked), `research/independent-full-project-audit.md` (untracked).

---

## 6. Database migration and backward compatibility

- **SQLite:** `TestSQLiteM13NativeFormatsMigrationPreservesDataAndEnablesFormats` upgrades v12 fixture → v14: preserves legacy profile/subscription/plan formats and delivery stats, adds native formats once, keeps empty profile arrays for runtime defaults, adds `token_ciphertext` empty default, rerun migration idempotent. **PASS**.
- **Migration parity/checksums:** 14 migrations each dialect; statement splitter/checksum tests **PASS**.
- **PostgreSQL:** SQL reviewed for 0013/0014; runtime migration/contract suite **BLOCKED** (no PG server binary in this environment; skipped). No claim of PostgreSQL runtime PASS.
- **Backward compatibility:** legacy subscription formats/URLs remain; fragment aliases remain deliverable; old subscriptions without `token_ciphertext` remain valid and show no stored links until rotated; config documents without ECH/obfs remain valid; schema remains 14.

---

## 7. Core compatibility and native config validation

Pinned versions used:
- Hysteria Core `v2.14.1` (`/home/x/h2mp-w2/src/dist/hysteria-linux-amd64`)
- Xray `26.12.22`
- sing-box `1.14.11`
- Mihomo `Meta v1.19.36`

Executed:
- `TestNativeConfigsWithActualCoreValidators` against all three real binaries across scenarios: `gecko-hopping-brutal`, `no-obfs-no-hop-no-bw`, `salamander-random-hop`, `ech-gecko-hopping-brutal`, `ignore-bandwidth-trusted-cert`, `ipv6-host-salamander`; includes Xray normal/fragment aliases, sing-box normal/fragment aliases, Mihomo; every document validated by the corresponding pinned binary. **PASS** (73.89 s).
- Real Hysteria Core ECH startup: generated key PEM written to temp, loopback config with `ech.keyPath`, server started (`ECH enabled`, `server up and running`) then stopped cleanly. **PASS**.
- Live VPS fetched native configs validated locally with pinned binaries (exit 0 each). **PASS**.

---

## 8. Test commands and executed results

All Go commands run in WSL2 Ubuntu 24.04 with `/opt/go/bin/go` (Go 1.27.5).

| Command | Result |
|---|---|
| `go vet ./...` | **PASS** (exit 0) |
| `go test ./... -count=1` | **PASS** (all packages ok, exit 0; final run after remediation edits) |
| `CGO_ENABLED=1 go test -race ./internal/app ./internal/api ./internal/server ./internal/clientconfig ./internal/store/sqlite ./internal/acme ./cmd/h2mp-wizard ./internal/install ./internal/domain ./internal/testutil -count=1` | **PASS** (exit 0; all 10 packages `ok`, zero race findings) |
| `H2MP_XRAY_BIN=... H2MP_SINGBOX_BIN=... H2MP_MIHOMO_BIN=... go test ./internal/helper -run TestNativeConfigsWithActualCoreValidators -count=1 -v` | **PASS** (73.89 s) |
| Real Hysteria ECH startup script (temp key/config, `hysteria-linux-amd64 server -c`, 3 s check) | **PASS** (`ECH enabled`, `server up and running`) |
| `npm run typecheck` | **PASS** |
| `npm run lint` | **PASS** |
| `npm test -- --run` | **PASS** — 7 files / 26 tests |
| `npm run build` | **PASS** — embedded SPA rebuilt |
| PostgreSQL integration (`H2MP_TEST_POSTGRES_DSN=... go test ./internal/store/postgres/...`, app Postgres tests) | **BLOCKED** — no server binary (`postgresql-client-16` only), DSN unset; skipped |

Final remediation run summary: `VET_EXIT=0`, `TEST_EXIT=0`, `RACE_EXIT=0`.

### 8.1 Final test run output (remediation tree)

- `go vet ./...`: exit 0.
- `go test ./... -count=1`: all packages `ok`; exit 0 (including `internal/testutil` static constraints and `internal/store/postgres` which reports `ok` with PG tests skipped because DSN is unset).
- Race detector on changed packages: all selected packages `ok`; exit 0 — `internal/app` 298.053s, `internal/api` 428.222s, `internal/server` 103.409s, `internal/clientconfig` 2.107s, `internal/store/sqlite` 191.448s, `internal/acme` 1.174s, `cmd/h2mp-wizard` 42.338s, `internal/install` 83.498s, `internal/domain` 1.161s, `internal/testutil` 22.288s.
- Frontend: typecheck/lint clean; Vitest 7 files/26 tests passed; build succeeded.
- Pinned validators (executed against current native renderer with the added multi-host/IPv6 scenario): 73.89s PASS.
- Real Hysteria v2.14.1 loopback ECH startup: PASS.

---

## 9. Live VPS verification (non-destructive)

Target: `185.230.137.46` / `panel.jol.mom` — verified independently via public API and local read-only checks; no upgrades, no config changes, no token rotation, no secret/token printed.

| Check | Result |
|---|---|
| Installed version / schema | `1.0.0-m13.9`, schema `14`, SQLite `ok` |
| Subsystem health | authd coordination ok, database ok, installation bootstrapped, instances running=1 failed=0, local agent online |
| Instance `edge` | status running, enabled, config gen 4, auth_mode `http`; listen `:443`; `ignoreClientBandwidth=false`; TLS `sni_guard=strict`, SAN `panel.jol.mom`, `client_ca=false`, ECH none; obfs `salamander`; server congestion/bandwidth unset (defaults) |
| Access profile Default | v3, default, 1 instance linked, all 7 formats; template name/server/sni/alpn h3, bandwidth hints `100/100 Mbps` |
| Hopping profile `auto-hop` | active, enabled, UDP `21000-21010`, fixed `30s`, `applied_at` 2026-12-26T02:10:21Z, no error |
| Firewall plan | 7 desired rules, actual known, `drift=false`; managed hopping rule UDP `21000-21010 -> 443` present; active UDP `21000-21010` hopping allocation present |
| Subscription delivery | 2 subscriptions total, 1 active; active subscription has all 7 formats + fragment alias paths and stored URL path; `/xray`, `/singbox-full`, `/mihomo`, `/usage` all HTTP 200 |
| Native counts | Xray 11 JSON docs (10 variants + 1 aggregate); sing-box 8 Hysteria2 outbounds; Mihomo 8 Hysteria2 proxies |
| Live native validators | Xray validator exit 0 (all 11 docs), sing-box check exit 0, Mihomo test exit 0 |
| Usage response | `has_quota=false`, used bytes reported (live usage; exact value not sensitive), quotas 0 |
| Server inventory | local server online, agent version `1.0.0-m13.9` |

No live invasive tests, no destructive checks, no upgrades or deployments were performed.

---

## 10. Remaining risks, limitations and blocked tests

1. **PostgreSQL runtime integration/migration suite — BLOCKED.** No PostgreSQL server binary in the current environment (`postgresql-client-16` only; no `initdb`/`pg_ctl`), so `H2MP_TEST_POSTGRES_DSN` tests were skipped. SQLite parity/upgrade tests and static SQL review pass; PG runtime must be run in an environment with PostgreSQL 16.
2. **Clean-VM installer/upgrade/rollback acceptance — NOT VERIFIED in this campaign.** Wizard acceptance tests and install unit suites pass; `install.sh` full run on a clean Ubuntu VM, live rollback execution, and interrupted-install recovery were not executed here.
3. **Third-party GUI clients — NOT VERIFIED.** v2rayN/Clash Verge/Hiddify/Karing/NekoBox import/refresh/selector behavior, including Xray multi-document array import and fragment aliases, requires manual client testing.
4. **Real-network data plane — NOT VERIFIED.** Gecko/ECH/hopping/Brutal/BBR/Reno behavior on real ISP/DPI paths and throughput measurements were not performed; config generation/validators do not prove connectivity.
5. **Provider/external firewall — UNVERIFIED by design.** Diagnostics explicitly report provider firewall unverified; live VPS local nftables is healthy.
6. **`install.sh` prompt-answer alignment risk.** The script feeds wizard prompts through stdin using its own IPv4/IPv6 detection; port/CIDR validation now fails closed on malformed values, but detection divergence remains a residual risk (mitigation: run interactive wizard or harden flags in future).
7. **Panel TLS sync failure handling.** If atomic file refresh fails after renewal (e.g., permission/disk failure), renewal records failure and audit event but the new certificate remains in inventory; manual/next renewal attention required. Ownership upgrade fixes normal deployments.
8. **Master-key rotation still fails closed at 500-row bounds for other secret classes** (certificates/ACME/DNS/users/notifications/instances/remote backups) as designed; subscription tokens now unbounded via `ListAll`.
9. **Subscription token links** are visible to any principal with `subscription:read` by design of the persistent-links feature; owner should confirm this matches least-privilege expectations.
10. **Analytics audit event counts** (rotations/revocations) capped at 500 per window; high-volume tenants may see lower counts.
11. **Prior-campaign evidence not re-executed:** full root M3/M4/M5/M6/M7/M10 Linux E2E harnesses, Mode B remote-Agent live multi-node E2E, Playwright 5/5, independent-VM multi-node tests, production signing-key ceremony.
12. **No commits/pushes/releases/deployments** were made in this campaign; remediation changes await owner review.

---

## 11. Final release-readiness assessment

- **All discovered fixable critical/high/medium defects in post-M13 code were fixed and regression-tested** (F-01–F-06; F-07–F-16 low-severity hardening).
- **Mandatory local gates executed:** Go vet, full Go test suite, race detector on changed packages, frontend typecheck/lint/tests/build, real pinned validators (including IPv6), real Hysteria Core ECH startup, SQLite migration/upgrade, live VPS read-only verification — **PASS**.
- **Open gates before a new release:** PostgreSQL runtime integration tests in a PG-enabled environment; clean-VM installer/upgrade/restore/rollback acceptance; manual third-party GUI and real-network data-plane verification; owner review of uncommitted remediation diff; release build/signing/ceremony (not performed by instruction).
- **Verdict:** **RELEASE NOT READY (pending owner review and the open verification gates above).** No known critical or high-severity issue remains unresolved in the audited code; the remaining gaps are environment/external validation and process gates rather than known code defects.
