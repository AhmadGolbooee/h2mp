# M11 Completion Report — Standalone Release, Installer, Upgrade and Mode A Operation

Date: 2026-12-22. Status: **M11 COMPLETE within the approved Standalone (Mode A)
scope and validated platform limitations, with documented PARTIAL/DEFERRED/
NOT VERIFIED items. M12 and M13 are NOT AUTHORIZED / NOT STARTED — stop and
await explicit M12 authorization. No product-wide MCPR readiness is claimed.**

## 1. Approved scope, preflight and decisions

- Mandatory preflight was completed before implementation at
  `research/m11-preflight-report.md` (19 required sections, decisions/blockers,
  conclusion **PROCEED**).
- Preserved: M0–M10 behavior/history/ADRs, pinned Core `v2.14.1` commit
  `9e099131c474a699d2c310bab676d0d717c497f0`, SHA-256
  `a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2`, size
  `25313440` (never patched/replaced/upgraded); privilege separation
  (`h2mp-server`, `h2mp-agent`, `h2mp-authd`, `hysteria` non-root; root only
  via narrowly scoped `h2mp-helper`; CLI ordinary user; no shell/raw commands);
  single master-key system; encrypted backup recovery model; forward-only
  migrations `0001`–`0009` untouched; existing M2–M10 APIs/semantics.
- Decisions implemented: Ubuntu 24.04 LTS amd64 (WSL2, systemd 255, nftables
  1.0.9) is the only claimed platform and installer fails closed on others;
  disposable Ed25519 test key for release verification (production signing key
  ceremony remains G-D10/M13); public ACME staging NOT VERIFIED, DNS-01
  BLOCKED (G-B16/OQ-19), panel TLS runtime/ACME deferred; full-node DR not
  claimed; uninstall retention/purge modes; M9 CLI parity F-14 deferred except
  `backup`/`restore`/`update` commands; external notification channel G-B21/F-02
  out of M11 scope; no M12/M13 functionality.
- **Recorded layout deviation from preflight note:** Agent state uses
  `/var/lib/h2mp-agent` (`h2mp-agent:h2mp-agent 0700`, unit
  `ReadWritePaths=/var/lib/h2mp-agent /run/h2mp-agent`) rather than
  `/var/lib/h2mp/agent`, because `/var/lib/h2mp` is `h2mp:h2mp 0700` for the
  server/master key/DB and the unprivileged Agent must own its state/cache/WAL
  without traversing server-private state. Doctor and installer enforce the
  dedicated path.

## 2. Implemented functionality

- **Signed release engineering:** `internal/release` `BundleManifest`
  (`format_version: 1`, channel `standalone`, version/commit/build date/os/arch/
  min_version/Core pin/artifacts), canonical signing/verification, strict
  unknown-field/traversal/symlink/mode/size rejection, semantic version compare;
  `scripts/release-tool` (Go stdlib only: `keygen|sign|verify|archive`);
  deterministic `scripts/release-build.ps1`/`.sh` (`-trimpath -buildvcs=false`,
  fixed ldflags/version/commit/date, CGO disabled, pinned Core hash/size
  verification, fixed artifact layout, SBOM/BUILD-INFO normalization, Ed25519
  signing, deterministic tar.gz).
- **Installer/upgrader/uninstaller/restore/doctor (`internal/install`):**
  - `h2mp-helper install --bundle --public-key [--secret-fd N] [--json]`:
    fail-closed platform/root/secret-channel checks, signed bundle + layout +
    unit hardening + pinned Core verification, fixed service user creation,
    directory/file/socket custody, single master-key generation without
    overwrite, Agent/authd config generation/validation, forward-only DB
    migrations, atomic bootstrap, one-time secret only via TTY/secret-fd,
    ordered service start and health wait; idempotent same-version reinstall and
    interrupted-install resume without resetting credentials/data.
  - `h2mp-helper upgrade --bundle --public-key [--json]`: anti-downgrade and
    `min_version` checks, existing config/key validation before mutation,
    pre-upgrade binary/unit/metadata snapshot, verified encrypted
    master-derived pre-upgrade backup, safe stop order, atomic binary/Core/unit
    swap, forward-only migration, health/instance verification, automatic
    rollback restoring DB/binaries/units/services on failure; explicit
    `--rollback --backup --snapshot-dir --confirm` recovery (no fake downgrade).
  - `h2mp-helper uninstall [--purge-config --purge-data --remove-users
    --confirm-purge] [--json]`: removes app/units/binaries/runtime/own
    `inet h2mp` only; preserves config/data/master key/certs/backups/users by
    default; explicit destructive options require `--confirm-purge`; idempotent.
  - `RestoreOffline`/`h2mp restore --backup --db --master-key`: refuses active
    services/socket; decrypts with recovery key or master-derived automated key;
    verifies archive/SQLite/migrations; preserves previous DB as
    `.pre-restore-<UTC>`; removes WAL/SHM; atomic `0600` ownership; no live
    overwrite in verify/preview/isolated restore.
  - `h2mp-helper doctor [--json]`: local posture checks for users, metadata,
    pinned Core, binaries, custody modes/owners, master key format, strict
    configs, unit hardening, listener policy, sockets, fixed unit activity and
    service accounts; detects loose DB/key/socket modes, tampered Core and
    unhardened units without printing secrets.
- **Host/systemd integration:** fixed service users/removal, Core verify/install,
  fixed-path allowlisted systemctl operations, TCP bind probe, disk-free check,
  `inet h2mp` cleanup; unit updates (timeouts, Agent state path, `AF_INET/
  AF_INET6/AF_UNIX` for Agent stats polling, instance enable-on-start for boot
  persistence, ordered `Wants=` dependencies, hardening preserved); Agent/authd
  version metadata from `internal/version` ldflags; health
  `dependencies.database/authd/local_agent` with honest `degraded` when authd
  unavailable or Agent offline/stale; Agent/authd client PollResponse deep
  payload decode bound raised to 16 for compiled firewall task parameters.
- **CLI:** `h2mp backup list|show|create|verify|preview|restore|delete|
  restore-history` with recovery key via env/FD/stdin/TTY, confirmation for
  isolated restore, redacted output; local break-glass `h2mp restore`;
  `h2mp update verify|status|apply`; remaining deferred placeholders explicit
  (`cert`, `firewall`, `job`, `notify`, `server add`); legacy M3
  `h2mp-helper install` slice preserved.
- **Documentation:** standalone installation, first-run setup, configuration,
  service lifecycle, upgrade/rollback, backup/recovery, troubleshooting,
  platform support, release artifacts, release notes, CLI/provenance updates.

## 3. Changed files and components

- `implementation/internal/release/{bundle.go,bundle_test.go}`
- `implementation/scripts/{release-tool/main.go,release-build.ps1,release-build.sh,m11-linux-tests.ps1}`
- `implementation/internal/install/{options.go,install.go,restore.go,doctor.go,install_test.go}`
- `implementation/internal/helper/{install.go,install_host_linux.go,install_host_other.go,core_linux.go,core_other.go,server.go,systemd_linux.go,systemd_other.go,units/*.service}`
- `implementation/cmd/h2mp-helper/{main.go,main_test.go}`
- `implementation/internal/cli/{commands_m11.go,cli.go,cli_test.go,m8_cli_test.go,m11_cli_test.go}`
- `implementation/internal/agent/{config.go,client.go,client_test.go}`,
  `internal/agentproto/protocol.go`, `internal/agentgw/handler.go`
- `implementation/internal/app/{platform.go,servers_m8.go}`, `internal/authd/daemon.go`,
  `internal/server/{authd_internal.go,server.go}`, `internal/testutil/repo_constraints_test.go`
- `implementation/docs/{standalone-installation,first-run-setup,standalone-configuration,service-lifecycle,upgrade-and-rollback,backup-and-recovery,troubleshooting,platform-support,release-artifacts,release-notes-m11}.md`,
  `docs/{cli,provenance-and-dependencies}.md`
- `research/m11-evidence/{run_m11_e2e.sh,m11_api_e2e.py,wsl_tcp_relay.py,README.md,logs/*,release/*}`,
  `research/m11-preflight-report.md`, `research/m11-completion-report.md`, `research/progress.md`

## 4. Architecture, privilege separation and data flow

- Mode A single host: `h2mp-server` (unprivileged, loopback panel `127.0.0.1:8080`,
  SQLite, Agent/authd sockets) → `h2mp-helper` (root, fixed paths/units/nft
  only) → `hysteria` Core instances; `h2mp-authd` (unprivileged, local CA,
  callback listeners, offline snapshot/accounting); `h2mp-agent` (unprivileged,
  heartbeat/poll, durable journal/WAL, local accounting IPC). CLI is an
  ordinary-user HTTP client; no shell/raw command path added.
- Filesystem custody verified: `/etc/h2mp` `root:root 0751`; instances
  `root:hysteria 0750`; certs `root:root 0700`; Agent config
  `h2mp-agent:h2mp-agent 0600`; authd root `h2mp-authd:h2mp 0750`, config
  `0600`; `/var/lib/h2mp` `h2mp:h2mp 0700`; DB/master key `0600`; helper
  `root:root 0700`; `/var/lib/h2mp-agent` `h2mp-agent:h2mp-agent 0700`;
  `/var/lib/h2mp-authd` `h2mp-authd:h2mp 0700`; binaries `root:root 0755`;
  units `0644`; sockets `0660`; metadata `root:root 0644`.
- Start order authd → server → helper → agent → instances on demand; shutdown
  reverse; boot enablement verified; socket peer permissions verified
  (`nobody` denied, intended Agent allowed).
- Core remains separate verified upstream binary at
  `/usr/local/lib/h2mp/hysteria`; no update check; local authd CA/callback
  materialization; Core config/cert hot reload without PID change.

## 5. Master key and secret custody

- Single `/var/lib/h2mp/master.key` (32 random bytes, `h2mp:h2mp 0600`,
  parent `0700`); generated only if absent; existing key never overwritten;
  loose permissions fail closed; doctor validates format/ownership. Never in
  DB/backups/logs/argv/API/evidence/artifacts.
- First-run admin credential delivered only to `--secret-fd`/TTY; Owner
  password change required first login; CLI context/session `0600` contain no
  raw passwords/tokens; user credential/subscription token delivered via
  secret-fd. Canary scans for admin secret, Owner password, recovery key and
  master key hex/base64 found no leaks in journal, configs/state, CLI outputs,
  harness outputs or backup archives; private signing key remained outside the
  repository and bundle.

## 6. Release bundle format and reproducible build

- `manifest.json` format version 1 with canonical sorted artifacts; detached
  Ed25519 signature over canonical manifest; `SHA256SUMS`; `public.key`
  convenience only (installer requires explicit trusted `--public-key`);
  `sbom.json` (`h2mp-sbom-v1`), `docs/BUILD-INFO.txt` normalized for output
  path independence, `docs/DEPENDENCY-INVENTORY.md`, `docs/RELEASE-NOTES.md`.
- M0 single-artifact `Manifest` preserved separately. Release bundle includes
  five binaries, pinned Core, five units, docs and metadata; no dev assets,
  source maps, private keys, test credentials or test-only binaries.
- Reproducibility evidence: two clean builds from commit `d00ba3a`
  (`dirty:false`, build date `2026-12-22T00:23:27Z`) into separate output
  directories produced identical manifest SHA-256
  `cd1350836138d976db38f2b007d32541e52211538f1fd247a4dc5b1d1768382d`, tar.gz
  SHA-256 `c4f22f9d74a08084e9b8d2ad1ad746a959807315f205905bba19a4de8b64faaf`,
  and zero differing files (`release-reproducibility.log`). Production key
  ceremony/custody remains G-D10/M13.

## 7. First-run setup and configuration

- Fresh install bootstraps Owner (must-change-password, TTL one-time secret),
  schema 9, verifies `/healthz`/`/readyz`, fixed units active/enabled, doctor
  34/34 ok, health dependencies database/authd/local_agent ok/online.
- Generated strict Agent/authd configs validated; existing configs preserved
  and invalid configs fail closed. Panel loopback default; non-loopback plain
  HTTP refused; TLS flags/drop-in or same-host TLS reverse proxy documented.
- CLI login/change-password/re-login/status/doctor/server list verified;
  profile/instance/user/subscription CLI flow verified including public
  `/sub/v1/<token>` fetch and URI/Clash rendering.

## 8. Systemd lifecycle, outage and reboot behavior

- Verified active/enabled fixed units; `systemd-analyze verify` clean;
  `systemd-analyze security` exposure levels recorded (authd 2.8, server 4.6,
  helper 3.8, agent 2.9 — informational; hardening directives enforced).
- authd stop → health degraded/authd unavailable → start recovers; CP stop →
  Core/authd offline snapshot + Agent accounting allows real pinned Core client
  echo; Agent/Helper stop → Core unit/PID unaffected and services recover.
  Note: quota-checked auth may fail closed `agent_accounting_unavailable` when
  both CP and Agent accounting are unavailable (observed security behavior).
- SIGKILL recovery: server restarted by systemd with SQLite WAL recovery and
  login/session access; Agent restarted/heartbeat online; Helper stale socket
  cleanup + doctor ok; instance unit restart + real Core echo.
- Actual `wsl --shutdown`/relaunch: boot ID changed, fixed units and
  `h2mp-instance@e2e-node` active/enabled, health ok, real pinned Core echo
  succeeded. Evidence includes genuine WSL reboot, not only systemctl restart.

## 9. Real pinned Core and installed-panel E2E

- On installed services: instance config apply/materialization; real Core
  client echo pre-cert and post-cert; accounting accepted_total_bytes/event
  recorded; quota write/read; certificate generate/verify/assign hot reload
  with unchanged Core PID, unchanged config hash, updated materialized cert
  fingerprint and post-reload echo; managed firewall create/plan/apply/observe/
  real nftables/rollback; port allocate/helper bind check/release; hopping
  preview/apply real nftables/disable/delete; audit redaction; public
  subscription fetch.
- Browser: Playwright against the real installed panel (test-only loopback TCP
  relay from Windows to WSL because WSL localhost forwarding was unavailable)
  ran existing M10 + M9 suites: **5 passed**, including CSP/security headers,
  secure cookies/no token storage, keyboard/mobile navigation, users/groups/
  notes/timeline/bulk/search, subscriptions token lifecycle/public fetch/
  rotate/revoke, monitoring/alerts/backups/settings/logs/analytics/security/
  audit/API explorer/jobs, certificates/firewall/ports/hopping, Axe WCAG A/AA
  no serious/critical violations and no console/page errors.

## 10. Backup, verify, preview and isolated restore

- CLI manual backup create/list/show/verify/preview/restore/delete/
  restore-history verified against installed services; wrong recovery key
  `verified=false`; preview `compatible=true/key_verified=true`; isolated
  restore `status=succeeded`, `integrity_ok=true`, `live_cutover=false`;
  history recorded; archive owned `h2mp:h2mp 0600`; no recovery key in archive
  or CLI/API output; active-service offline restore refused; wrong-key offline
  restore rejected before creating DB.
- Offline restore to separate DB preserved previous target behavior; verified
  schema 9/integrity, pre-backup `alice` present, post-backup marker absent;
  live DB untouched by verify/preview/isolated/separate restore.
- Clean-host recovery drill: purge uninstall → fresh signed install (new
  key/DB) → replace with escrowed original master key → offline restore into
  live DB (previous fresh DB preserved) → clear fresh Agent identity state so
  restored local-agent identity re-bootstraps → start services → original
  Owner login works, pre-backup users restored, post-backup marker absent →
  re-apply instance config via API (`PUT config` generation 3 + `apply`) to
  re-materialize `/etc/h2mp/instances` and certs/authd CA → real Core echo →
  doctor ok. This confirms local SQLite DR procedure and its required
  re-materialization steps; full-node DR is not claimed.

## 11. Upgrade, rollback and migration behavior

- Rejected with no metadata/state change: downgrade bundle, `min_version`
  newer than installed, missing unit, unhardened unit (real host rollback path
  exercised and services stayed healthy), wrong public key, tampered bundle,
  invalid existing Agent config.
- Same-version signed upgrade created verified encrypted master-derived
  pre-upgrade backup (`600 h2mp:h2mp`), preserved DB/users/secrets/master key,
  restarted services, doctor ok, instance active, real Core echo post-upgrade.
- Linux tests additionally verified: injected migration failure rollback
  (binaries/units/metadata/DB sentinel restored), post-upgrade health failure
  rollback, successful upgrade with pre-upgrade backup/data preservation, and
  schema v8→v9 migration creating migration 0009 tables while preserving data.
- Explicit rollback path implemented/tested at unit level; forward-only
  migrations mean rollback restores pre-upgrade snapshot/DB (no fake downgrade).
- Historical migrations 0001–0009 were not modified.

## 12. Uninstall, retention and reinstall

- Purge with `--purge-config --purge-data --remove-users --confirm-purge`
  removed H2MP app/config/data/users/units/runtime and only `inet h2mp`;
  unrelated `inet m11_unrelated` nftables table and outside file intact;
  rerun idempotent; destructive flags without confirmation fail before deleting
  anything (unit test).
- Default uninstall removed units/binaries/CLI/runtime/empty binary dir/
  metadata/`inet h2mp` only; preserved `/etc/h2mp`, `/etc/h2mp-authd`,
  `/var/lib/h2mp` (DB/master key/backups), Agent/authd state and service users;
  unrelated nft table preserved; rerun idempotent. Reinstall same bundle after
  default uninstall reused preserved DB/master key/config with
  `already_initialized=true, bootstrapped=false`, services healthy, doctor ok,
  old Owner login and preserved `alice` data.

## 13. Security/posture evidence

- Doctor detects loose DB mode, loose master key mode, tampered Core binary,
  unhardened unit, loose helper socket mode; reverting restores all checks ok.
- Socket peer credentials: unprivileged `nobody` denied helper and authd
  control sockets; intended `h2mp-agent` group can connect helper socket.
- Listener scan: panel only `127.0.0.1:8080`; no wildcard/public H2MP
  management/Core stats listeners; Unix socket modes `0660`.
- Release artifact scan: no dev assets/source maps/private keys/test credentials;
  bundle signature/SHA256SUMS/Core pin verified; private signing key never in
  bundle/repo.
- Platform fail-closed test: Debian `/etc/os-release` bind-mounted in a private
  mount namespace rejected (`unsupported Linux distribution`), host unchanged.
- Non-root install, wrong key, unsigned/tampered bundle, conflicting foreign
  file, symlink config path rejected without unsafe overwrite/mutation.
- Secret canary scans clean; backup/API redaction clean.

## 14. Tests executed and exact results

- `gofmt -l .`: clean; `go vet ./...`: RC=0.
- `go test -count=1 ./...` Windows full suite: **PASS** (RC=0).
- `scripts/static-check.ps1`: **PASS**; `scripts/ci.ps1`: **CI: PASS**
  (including fuzz, static/secret/provenance, build, M0 acceptance).
- `CGO_ENABLED=1 go test -race ./...`: **NOT VERIFIED** — gcc/CGO missing
  (`runtime/cgo` build failure, not a product test failure).
- Frontend: typecheck/lint/Vitest (5 files/23 tests)/build **PASS**.
- Reproducible clean build A/B: `DIFFERENCES=0`; manifest
  `cd1350…382d`, tar `c4f22f…faaf`: **PASS**.
- Linux WSL harness (`scripts/m11-linux-tests.ps1`): install/release tests,
  agent/agentgw tests, full M0–M10 regression binaries, PostgreSQL 16.2
  contracts/migrations (`LINUX_TEST_RC=0`), isolated-netns root firewall,
  real pinned Core hopping E2E, M11 installed E2E part1, Playwright 5/5,
  actual WSL reboot persistence + real Core echo: **M11 LINUX TESTS: PASS**.
- Exact logs under `research/m11-evidence/logs/`; index in
  `research/m11-evidence/README.md`.

## 15. Tests not executed, skipped, blocked or NOT VERIFIED

- `go test -race ./...`: **NOT VERIFIED** (no GCC/CGO).
- Broader platform matrix (Debian 12+, Ubuntu 22.04, RHEL 9, arm64,
  bare-metal/physical host/non-WSL kernels): **NOT VERIFIED / not claimed**
  (G-D03/M13). Only Ubuntu 24.04 amd64 WSL2 with systemd 255/nftables 1.0.9.
- Public ACME staging/production issuance: **NOT VERIFIED** (no public
  domain/port-80 challenge infrastructure); HTTP-01 mock CA verified. DNS-01:
  **BLOCKED** (G-B16/OQ-19); panel TLS runtime/ACME deferred.
- Production release signing key generation/custody/ceremony: **NOT DONE**
  (G-D10/M13); disposable test key used for evidence.
- Full-node/PostgreSQL disaster recovery: **NOT IMPLEMENTED/CLAIMED** (M12/M13);
  local SQLite offline restore + clean-host re-materialization procedure only.
- External outbound notification channels (G-B21/F-02): deferred/out of scope;
  in-app alerts preserved.
- Generated SDK / full M9 CLI parity F-14: deferred (only M11 backup/restore/
  update commands added); no fake deferred commands.
- Historical pre-installer M10 binary in-place upgrade: M10 was not installed
  by this installer; verified synthetic v8→v9 migration + same-version signed
  upgrade + clean-host restore instead; no claim of an untested binary swap.
- Performance/scale/pen-test/disk-fill/audit-retention sizing and production
  G-D03..D12 hardening gates: remain M13/unverified, not closed by M11.
- M12 remote Agent/mTLS/multi-server and M13 hardening/DR are not implemented
  or authorized.

## 16. Gate-by-gate status

| Gate | Status | Evidence / limitation |
|---|---|---|
| G-B14 (master key custody) | **PASS** | Single key generation/no overwrite/0600+0700, doctor, canary scans, backup non-inclusion |
| G-B15 (backup recovery-key model) | **PASS** | Manual/automated encrypted backups, wrong/missing/tampered key rejection, preview/isolated/offline restore, redaction |
| G-B16 (ACME/TLS) | **PARTIAL / BLOCKED DNS-01 / public staging NOT VERIFIED** | Preserved M10 mock-CA HTTP-01 + failure preservation; DNS-01 blocked G-B16/OQ-19; panel TLS runtime deferred; loopback + reverse proxy/TLS guidance documented |
| G-B17 (packaging/installer matrix) | **PARTIAL** | Signed bundle/installer/upgrade/uninstall/doctor/reproducibility verified on Ubuntu 24.04 amd64 WSL2; broader distro/arch matrix remains G-D03/M13 |
| G-B19 (retention defaults/policy) | **PARTIAL** | Retention defaults/backup retention behavior preserved; audit retention/disk-full sizing remains G-D08/M13 |
| G-B21 (external notification channel) | **DEFERRED / PARTIAL** | In-app alerts complete; outbound channel F-02 not in M11 scope; no fake endpoint |
| G-B22 (update manifest/bundle) | **PASS** | Signed bundle manifest/signature/verify, anti-downgrade/min-version, staged upgrade/rollback, tamper/unsigned/wrong-key rejection |
| G-C11 (backup/restore DR) | **PASS local SQLite / PARTIAL full-node DR** | CLI/offline restore, isolated restore, clean-host drill; PostgreSQL/node DR not claimed (M12/M13) |
| G-C12 (envelope integration) | **PASS** | Existing crypto/backup tests preserved; restore/backup canary/redaction clean |
| G-C13 (installer/updater/systemd) | **PASS validated platform / PARTIAL matrix** | Fresh/idempotent/interrupted install, upgrade/rollback, uninstall retention/purge, doctor tamper detection, systemd verify/security, actual WSL reboot |
| G-C15 (canary/redaction) | **PASS M11 scope** | Journal/config/state/CLI/harness/backup/bundle canary scans; full persisted observability remains M13 |
| G-C19 (observability/jobs) | **PARTIAL** | Existing metrics/alerts/jobs/retention preserved; disk-full/scale/outbound channel deferred |
| G-D01 (Mode A production-use release gate) | **PARTIAL — pending owner signoff** | M11 candidate evidence complete for validated platform; no final product-wide MCPR claim; owner signoff/M13 gates remain |
| G-D03/D04/D05/D06/D07/D08/D09/D10/D11/D12 | **PARTIAL / NOT VERIFIED (M13)** | M11 provides SBOM/dependency docs, signing mechanism, posture scan, DR runbook, fresh-install evidence; full matrix/performance/pen-test/scale/disk-fill/production key ceremony remain M13/unverified; G-D10 production key ceremony NOT DONE |

Prior M0–M10 gate statuses are preserved; M11 does not close M13 gates or claim
G-D02/MCPR readiness.

## 17. Dependencies, provenance and license changes

- M11 adds no Go module, no new third-party import, no frontend package and no
  DB driver (`go.mod`/`go.sum`/`web/package-lock.json` unchanged from M10).
- `internal/release` and `scripts/release-tool` use Go stdlib only; installer
  uses existing internal packages plus existing `golang.org/x/sys/unix` via
  helper. `internal/install` allowed `net/http` in repo constraint test.
- Core unchanged pinned official binary; upstream notices recorded.
- Docs updated: `docs/provenance-and-dependencies.md` M11 section, `docs/cli.md`
  M11 addendum, standalone/release/platform docs, release notes copied into
  bundle as `docs/RELEASE-NOTES.md`.

## 18. Defects found and fixed during verification

- **Agent PollResponse deep payload rejection:** nested compiled firewall task
  parameters exceeded `agentproto.DecodeStrict` max depth 8 when wrapped in
  PollResponse, causing `agent_poll_failed malformed_response` and firewall
  apply `lease_expired` on the installed path. Fixed with bounded
  `agentproto.MaxTaskPayloadDepth = 16` for response/result decoding and added
  `internal/agent/client_test.go` regression; real nftables apply/observe/
  rollback then passed.
- **Uninstall left empty `/usr/local/lib/h2mp` directory:** fixed to remove the
  H2MP-owned binary dir only when empty (never recursive foreign deletion).
- **Upgrade rollback/retention edge cases:** restored active instance units on
  explicit rollback; disabled instance units on uninstall; allowed H2MP runtime
  artifacts (`h2mp.db.pre-restore-*`, Agent `accounting-targets.json`, atomic
  `.tmp-*`) in foreign-file conflict checks; offline restore directory creation
  uses owned `0700`; release `docs/BUILD-INFO.txt` absolute output path
  normalization achieved deterministic reproducibility; helper `--json` keeps
  stdout pure JSON and progress on stderr.
- **Clean-host recovery findings:** fresh Agent state must be cleared so the
  Agent re-bootstraps the restored local-agent identity; instance config/certs
  must be re-applied via API/UI after restore to materialize `/etc/h2mp/instances`
  and authd CA/listeners. Documented in `backup-and-recovery.md`; drill passes.
- **Systemd/Agent integration:** Agent needed `AF_INET/AF_INET6` in
  `RestrictAddressFamilies` for Core stats polling; instance start now enables
  the unit for boot persistence while explicit stop disables it; Agent state
  moved to dedicated `/var/lib/h2mp-agent`.
- **Test harness issues fixed:** POSIX install fixture modes (0755/0644) for
  Linux verification; orchestrator captures full output and propagates exit
  codes; PostgreSQL portable script runs as non-root WSL user; Playwright
  invocation avoids PowerShell native-stderr termination; test-only relay
  exposes loopback panel to Windows browser without loosening product listener.
- **Flaky browser login observation:** one combined Playwright run on a reused
  non-fresh host hit login 401/409 (`administrator version conflict`) on a
  mobile context; the test passed standalone and full 5/5 on fresh install
  evidence run. No product change was made; noted as observed transient on
  reused host under test-only relay; final evidence run is clean 5/5.

## 19. Git commits and evidence pointers

Implementation commits on top of M10 final `5688f99`:
`c31cfaa` (release bundle/tooling/preflight), `4da177d` (installer/upgrade/
restore/CLI/health/harness), `51cf6ff`/`d00ba3a` (release dirty-check scope),
`b1343db`/`3ab5465`/`b49c7c7`/`9b69e50` (Linux orchestrator fixes),
`ce7b6e8` (POSIX install fixture modes), `36cb17a` (API E2E workdir), plus
docs/evidence/completion commit `be974d5` and hash-record follow-up. Final clean release
artifact was built from `d00ba3a` (`dirty:false`); later commits are test
harness/evidence/docs only and do not change release binaries (the release
manifest commit field remains `d00ba3a`).

Evidence pointers:
- `research/m11-preflight-report.md` (approved decisions/blockers)
- `research/m11-evidence/README.md` and `research/m11-evidence/logs/*`
- `research/m11-evidence/release/*` (small manifest/sig/public key/checksums/
  sbom/build-info/release-notes; no private key/binaries)
- `implementation/docs/standalone-installation.md`, `first-run-setup.md`,
  `standalone-configuration.md`, `service-lifecycle.md`,
  `upgrade-and-rollback.md`, `backup-and-recovery.md`, `troubleshooting.md`,
  `platform-support.md`, `release-artifacts.md`, `release-notes-m11.md`
- `research/progress.md` M11 execution log/outcome.

## 20. Scope confirmation, stop and review

- M11 Standalone release implementation, verification, documentation, evidence
  and reporting are complete within the authorized Mode A scope and recorded
  platform/limitations. M0–M10 behavior/history/ADRs and pinned Core are
  preserved; untracked `research/m2-fast-verification-*` files remain untouched.
- No M12/M13 functionality, no production ACME issuance, no production signing
  key ceremony, no production firewall/cert/port/service changes and no
  product-wide MCPR claim were made.
- **STOP after M11 and await explicit M12 authorization.**

## Post-M11 GitHub publication addendum (2026-12-22)

- This report was written for the pre-publication M11 delivery and is retained
  with its original commit identifiers as historical provenance. All existing
  project commits were subsequently rewritten on 2026-12-22 to author/
  committer `AhmadGolbooee <golbouei@gmail.com>`; complete mapping is in
  `research/git-history-rewrite-map.csv`, and trees/messages/timestamps/parents
  were verified unchanged.
- The active M11 release was rebuilt from rewritten clean commit
  `88eaf677b912970e1abe0bd20bc9f1850ad5d64e` (manifest SHA-256
  `26d24390b2802dadb173185093d9702d8a2a34905716a6e8802119c9d5d48f45`,
  tar.gz SHA-256
  `927decac21b8e6d946bf35d64350bd49d1005e41ace46b01d8b109130e3cf361`) and
  published under `AhmadGolbooee/h2mp` (Private) with tag `v1.0.0-m11`.
  Reproducible-build verification showed zero differences between two clean
  builds. Current publication/deployment reports and logs are under
  `research/publication-evidence/`, `research/github-publication-report.md` and
  `research/server-deployment-test-report.md`.
- Root deployment wrappers, README and `docs/deployment/standalone-server.md`
  were added after the rewrite; M11 platform/signing/ACME/DR/M12/M13
  limitations remain unchanged (Ubuntu 24.04 amd64 WSL2 verified only; existing
  M11 Ed25519 test signing identity; `go test -race` NOT VERIFIED; public ACME
  staging NOT VERIFIED; DNS-01 BLOCKED; panel TLS runtime/ACME deferred;
  full-node DR not claimed; M12/M13 not implemented/authorized).
