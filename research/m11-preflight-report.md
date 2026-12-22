# M11 Preflight Report - Standalone Release, Installer, Upgrade and Mode A Operation

Date: 2026-12-22. Status: **PROCEED within the approved Standalone (Mode A)
scope and the platform limitations recorded below.** No implementation change
was made before this report. M12 and M13 remain unauthorized.

## 1. Existing deployment architecture

- **Profile:** Mode A single-host/standalone. One unprivileged `h2mp-server`
  (Go modular monolith + embedded Vue SPA), one unprivileged local
  `h2mp-agent`, one unprivileged `h2mp-authd`, one restricted root
  `h2mp-helper`, and zero or more `hysteria` Core instances under systemd.
  SQLite WAL is the control-plane database; Loopback/Unix sockets connect the
  daemons; no inbound management network listener is required except the
  operator-facing panel listener (default loopback HTTP, non-loopback requires
  TLS).
- **Existing units (`internal/helper/units/`):** `h2mp-helper.service`
  (root, hardened, `CapabilityBoundingSet=CAP_NET_ADMIN CAP_CHOWN
  CAP_DAC_OVERRIDE CAP_FOWNER`), `h2mp-server.service` (`h2mp` user, loopback
  `127.0.0.1:8080`, fixed paths, `RuntimeDirectory=h2mp`),
  `h2mp-agent.service` (`h2mp-agent` + supplementary `h2mp`, runtime/state
  dirs), `h2mp-authd.service` (`h2mp-authd` group `h2mp`, runtime/state dirs),
  `h2mp-instance@.service` (`hysteria`, `CAP_NET_BIND_SERVICE`,
  `--disable-update-check`, `HYSTERIA_DISABLE_UPDATE_CHECK=1`,
  `SSL_CERT_FILE=/run/h2mp-authd/ca.pem`). All units use
  `NoNewPrivileges`, `ProtectSystem=strict`, `ProtectHome`, `PrivateTmp`,
  `RestrictAddressFamilies`, `RestrictNamespaces`, `RestrictRealtime`,
  `RestrictSUIDSGID`, `LockPersonality`, `MemoryDenyWriteExecute`, `RemoveIPC`,
  `ProtectClock/Kernel*/ControlGroups/Proc`, `SystemCallArchitectures=native`
  and restrictive `UMask`.
- **Existing build/install slices:** `scripts/build.ps1`/`build.sh` build the
  five Go binaries and a placeholder M0 manifest signed with an ephemeral test
  key. `h2mp-helper install` (M3) creates fixed directories, optional service
  users and the embedded unit templates only; it does not install binaries,
  verify a release bundle, generate configs, initialize the DB, or manage
  upgrades/uninstall. `scripts/build-core.ps1`/`.sh` reproducibly build and
  verify the pinned official Core. `scripts/m12?` does not exist; M12/M13
  functionality is absent by design.
- **Existing bootstrap/auth:** `server.Bootstrap` (M2) runs in one SQLite
  transaction, requires an existing master key, refuses a second bootstrap
  with `409 conflict`, creates installation/tenant/Owner (must-change-password,
  one-time password with TTL), seeds RBAC and Owner binding. `h2mp init` (M8)
  delivers the one-time secret only to TTY or `--secret-fd`, never argv/env/
  logs; `h2mp-server keygen` generates the master key `0600` and refuses
  overwrite. `h2mp doctor` currently checks API/context/health only (no local
  host posture scan).
- **Existing secrets/backup/update:** AES-256-GCM envelope encryption with
  per-record AAD; master key file outside DB; M9 local encrypted SQLite
  backup (`backup.Create` AES-256-GCM + Argon2id recovery key or master-derived
  automated key), verify, preview and isolated restore workspace; live cutover
  is explicitly `false`; PostgreSQL/node backup deferred. M0 release manifest
  is a single-artifact Ed25519-signed v1 schema; no signed multi-artifact
  bundle, anti-downgrade check, staged local upgrade/rollback, or production
  signing-key ceremony exists yet.
- **Existing M10 network services:** certs/ACME HTTP-01 (DNS-01 blocked,
  panel TLS runtime deferred), managed `inet h2mp` firewall plan/observe/
  apply/rollback, port allocation/bind probe, hopping profiles and client
  renderer, real pinned Core hopping E2E PASS inside isolated netns. All
  privileged host work is through the typed Helper RPC; CP/Agent/authd remain
  non-root.
- **Existing backup/restore operation:** M9 `backup`/`restore` API works only
  with the in-process SQLite store; CLI `backup`/`update` commands are currently
  explicitly deferred in `internal/cli/cli.go` (M9 F-14 backlog); no local
  offline DB restore command exists yet.

## 2. Current installation state

- The WSL2 test environment currently has **no H2MP installation**: no
  `/etc/h2mp`, `/etc/h2mp-authd`, `/var/lib/h2mp`, `/run/h2mp`, systemd H2MP
  units or `h2mp`/`h2mp-agent`/`h2mp-authd`/`hysteria` service users (checked).
  `/usr/local/lib/h2mp` exists empty from earlier M3/M5 test fixtures. This is
  a disposable test environment, not a developer production server.
- Existing tests create temporary directories/sockets/users and clean up; M11
  will perform real install/upgrade/restore tests in this WSL2 environment and
  remove all installed assets between scenarios, while preserving the existing
  M2 evidence and untracked M2 fast-verification files.

## 3. Supported operating system and architecture evidence

- Actual executed evidence to date: **Ubuntu 24.04.5 LTS (Noble), Linux kernel
  `6.18.58.1-microsoft-standard-WSL2`, x86_64/amd64, systemd 255 (system state
  `running`), nftables 1.0.9, Go 1.27.3 build toolchain (Windows host
  cross-compiling CGO-disabled Linux binaries), SQLite (modernc), portable
  PostgreSQL 16.2 for regression contracts**.
- Core binary evidence: pinned `apernet/hysteria` `v2.14.1`, commit
  `9e099131c474a699d2c310bab676d0d717c497f0`, SHA-256
  `a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2`, size
  25313440, reproducible build PASS in M5/M7.
- No arm64, Debian, RHEL, bare-metal VM, real physical host or non-WSL kernel
  evidence exists. Those targets must not be labeled supported in M11.

## 4. Supported Linux distribution matrix

- Approved design default in `gate-matrix.md` G-B17/G-D03 mentions Debian
  12+/Ubuntu 22.04+/one RHEL-family 9 and amd64+arm64 as the **future full
  matrix**. Actual executable evidence is only Ubuntu 24.04 amd64/WSL2.
- **M11 decision (derived, not invented):** the M11 Standalone release
  supports **Ubuntu 24.04 LTS amd64 with systemd 255 and nftables 1.0.9 with
  the actual tested WSL2 systemd environment**. Any other distribution/arch is
  **NOT VERIFIED / not claimed**; broader distro/arch validation remains
  **G-D03 (M13)**. Installer will fail closed with a clear message on
  unsupported distro/architecture unless an explicit test override is supplied
  for disposable test harnesses; no silent broad compatibility claim.

## 5. Required system packages and dependencies

- Runtime host packages (Ubuntu 24.04): systemd 255+, util-linux (`useradd`,
  `systemctl`), nftables 1.0.9 (`/usr/sbin/nft`), coreutils, shadow/passwd,
  a POSIX shell only for test/operator scripts (product binaries never invoke
  a shell), CA certificates for outbound HTTPS if used, SQLite is embedded
  (modernc), no external DB required for Mode A.
- Build/test-only: Go 1.27.3 toolchain, Node/npm only for frontend build/tests
  (embedded `internal/web/dist` committed so Go builds stay offline/Node-free),
  Python/bash utilities in test scripts, portable PostgreSQL 16.2 for M0–M10
  regression contracts, Playwright/Chromium preinstalled, `script`/PTY for
  one-time secret output tests if available.
- Go modules remain the M10 allowlist (`modernc.org/sqlite`, `pgx/v5`,
  `golang.org/x/crypto` incl. `acme`, `x/sys`, `yaml.v3`, `rsc.io/qr`, etc.).
  M11 adds no new Go module or frontend package; release tooling uses standard
  library crypto/json.

## 6. Required users and groups

- `h2mp` (system user/group): `h2mp-server`, owns `/var/lib/h2mp` state and
  SQLite/master key; group `h2mp` also grants socket access to agent/authd as
  designed.
- `h2mp-agent` (system user/group): `h2mp-agent`, supplementary group `h2mp`
  for server/helper socket access; owns `/var/lib/h2mp/agent` and its config.
- `h2mp-authd` (system user, primary group `h2mp` per existing unit): owns
  `/etc/h2mp-authd/authd.json` and `/var/lib/h2mp-authd`.
- `hysteria` (system user/group): Core instances only; owns
  `/etc/h2mp/instances` group access and instance TLS key material.
- Users must be created with `-r -U -M`, shell `/usr/sbin/nologin`, home
  `/nonexistent`; installer idempotently reuses existing users. Never run
  server/agent/authd/core as root.

## 7. Filesystem layout

Existing approved conventions (`deployment-modes.md`) versus actual code; M11
will install and verify:

| Path | Owner/mode (target) | Purpose |
|---|---|---|
| `/usr/local/lib/h2mp/{h2mp,h2mp-server,h2mp-agent,h2mp-helper,h2mp-authd}` | root:root `0755` | Release binaries (and `h2mp` CLI symlink/entry) |
| `/usr/local/lib/h2mp/hysteria` | root:root `0755` | Verified pinned Core binary |
| `/usr/local/bin/h2mp` (and optionally server/helper symlinks?) | root:root `0755` | Operator CLI/path convenience; unit paths stay fixed under `/usr/local/lib/h2mp` |
| `/etc/h2mp/` | root:root `0751` (M11 adjustment; helper currently forces group hysteria `0750`) | Traversable config root; no listing for other users; `instances/` stays root:hysteria `0750` |
| `/etc/h2mp/agent.json` | h2mp-agent:h2mp-agent `0600` | Strict Agent config (loader rejects group/world bits) |
| `/etc/h2mp/instances/` | root:hysteria `0750` | Per-instance dirs `root:hysteria 0750`, config `root:hysteria 0640`, `tls/` `hysteria:hysteria 0700`, key `0600`, cert `0640` (helper-managed) |
| `/etc/h2mp/certs/` | root:root `0700` | Helper cert write allowlist (M3) |
| `/etc/h2mp-authd/` | h2mp-authd:h2mp `0750` | Authd config dir |
| `/etc/h2mp-authd/authd.json` | h2mp-authd:h2mp `0600` | Strict authd config (`LoadConfig` rejects group/world bits) |
| `/var/lib/h2mp/` | h2mp:h2mp `0710` | Server state: DB `h2mp.db 0600`, WAL/SHM `0600`, `master.key 0600`, `backups/` `0700`, `restore-workspace/` `0700`; group traverse for agent helper path |
| `/var/lib/h2mp/helper/{,firewall}` | root:root `0700` | Helper snapshots |
| `/var/lib/h2mp/agent/` | h2mp-agent:h2mp-agent `0700` | Agent state/cache/WAL |
| `/var/lib/h2mp-authd/` | h2mp-authd:h2mp `0700` | Authd CA/state/cache |
| `/run/h2mp/` | systemd RuntimeDirectory `h2mp:h2mp 0750`; helper creates safely if absent with group h2mp-agent | Unix sockets `agent.sock`, `helper.sock`, `authd.sock` (modes `0660`, peercred + user/group checks) |
| `/run/h2mp-authd/` | systemd RuntimeDirectory `h2mp-authd:h2mp 0755` | Authd control socket `0660`, per-instance local CA/cert paths (`ca.pem` `0644`, no private CA key exposed to Core) |
| `/run/h2mp-agent/` | systemd RuntimeDirectory `h2mp-agent:h2mp-agent 0755` | Agent accounting IPC socket `0660`, group `h2mp` via chown |
| `/etc/systemd/system/h2mp*.service` | root:root `0644` | Five hardened unit templates (verified against bundle manifest) |
| `/var/lib/h2mp/install.json` | root:root `0644` | Installed release metadata (version/commit/schema/manifest digest/core identity); no secrets |
| `/etc/h2mp/release-public.key` (optional) | root:root `0644` | Operator can persist trusted release public key; installer requires explicit `--public-key` |

Notes: the existing helper `prepareCoreRootDirs` changes `/etc/h2mp` to
`root:hysteria 0750`; M11 will adjust this to keep `/etc/h2mp` traversable by
the agent config path (`0751 root:root`) while keeping `instances/` group
`hysteria` `0750`, unless an existing approved test requires otherwise. This is
a release-integration fix, not an architecture change.

## 8. Service dependency graph

- `h2mp-authd.service`: independent unprivileged daemon; starts after
  `local-fs.target`; creates control socket and local CA/state; soft-wanted by
  `h2mp-server` and Core instance units (not hard-required for existing Core
  process continuity, but required for new auth decisions/CP sync readiness).
- `h2mp-server.service`: after `network-online.target` + `h2mp-authd.service`
  (`Wants=` authd, not `Requires=` so panel can still start/degrade if authd is
  down; but readiness/health must report degraded), owns `/run/h2mp` and
  `agent.sock`/`authd.sock`. Requires master key/DB; refuses non-loopback
  without TLS.
- `h2mp-helper.service`: root; after local-fs + `h2mp-server` (Wants, not
  Requires? helper creates socket dir safely if server absent), owns
  `/run/h2mp/helper.sock`, state snapshots, systemd/nftables operations;
  `ConditionPathIsDirectory=/etc/h2mp`.
- `h2mp-agent.service`: after server+helper; wants server, requires helper as
  currently (or soft-want with fail-closed ops; M11 will keep recovery clear
  and ensure no misleading health); connects to both Unix sockets, heartbeats
  to CP to establish local node identity.
- `h2mp-instance@<instance>.service`: Core; after network-online + authd;
  does NOT require CP/Agent; survives CP/Agent/helper stop/restart; `Wants=`
  authd only so it still starts for existing connections but auth failures are
  honest when authd is down. `Restart=on-failure`, `CAP_NET_BIND_SERVICE`,
  update check disabled via arg and env.
- No service has `WantedBy=multi-user.target` dependency on another unless
  explicitly ordered; enabling all units plus instance template produces
  deterministic startup. `systemctl enable` server/agent/helper/authd; instance
  units are started by helper on config apply (not globally enabled).

## 9. Service startup and shutdown order

- **Startup:** filesystem → `h2mp-authd` (control socket/CA) → `h2mp-server`
  (DB migrations/master key/sockets; authd sync with retry) → `h2mp-helper`
  (Unix socket/snapshot dir, no automatic nftables mutation) → `h2mp-agent`
  (load config, heartbeat establishes local server/agent identity, poll tasks)
  → instance units on demand (started by Agent/Helper after config apply).
  First-run installer performs DB init/master key/config/bootstrap and starts
  services in this order; failure of a later service does not silently mark
  overall installation healthy.
- **Shutdown (reverse):** systemd stops agent/helper/server/authd and instances
  with graceful SIGTERM; server `Shutdown` drains HTTP (`10s` timeout) and
  closes agent/authd sockets + SQLite; helper/agent/authd remove their own
  sockets only if same inode; SQLite WAL checkpoints/recovery on next open;
  Core instances stop gracefully and restart on boot. Timeouts/restart specs
  will be reviewed (`TimeoutStartSec/TimeoutStopSec/RestartSec`).
- **Crash/recovery:** `Restart=on-failure` with backoff; stale Unix sockets are
  removed only after live-connect check; SQLite WAL recovery; Agent journal/
  WAL durable; Core instances independent of CP/Agent.

## 10. Secret and master-key custody

- Single approved system: `/var/lib/h2mp/master.key` 32 random bytes,
  owner `h2mp:h2mp` `0600`, parent `0700`/`0710`; never in DB/backups/logs/
  argv/API. Installer generates only if missing (CSPRNG via existing
  `crypto.GenerateMasterKeyFile`), refuses overwrite, and never prints key
  material. Existing `h2mp-server keygen` remains.
- Backup recovery key model (G-B15): manual backup uses Argon2id-derived key
  from operator recovery key (never stored/returned); scheduled backup uses
  master-derived automated key; encrypted archive contains no master/recovery
  key. Offline restore requires archive key (recovery key or master key) **and**
  the original master key to decrypt DB secrets; both are separate operator
  custody. No second master-key system will be introduced.
- First-run admin one-time password: generated CSPRNG via existing bootstrap
  (24 bytes token), delivered only to TTY or explicit secret FD/file descriptor,
  never stdout logs/process args/config/DB plaintext; hash stored Argon2id;
  expires and forces change. Installer must not echo it in normal logs; tests
  will use `--secret-fd` into a 0600 temp file and canary-scan logs/configs/
  release artifacts for it.
- Agent/authd configs contain no secrets; certificate/ACME/client credentials
  remain envelope-encrypted in DB or generated Core config (materialized under
  root/hysteria modes). Diagnostics/posture output redacts secret values.

## 11. Database initialization

- SQLite WAL DB at `/var/lib/h2mp/h2mp.db`; installer opens/migrates using the
  existing embedded forward-only migrations (0001–0009), verifies schema
  version, file mode/ownership (`h2mp`, `0600`; WAL/SHM same), and does not
  overwrite an existing initialized database. Existing DB is preserved and
  migrated forward on upgrade after encrypted pre-upgrade backup.
- Bootstrap (`h2mp init`/installer) creates installation/tenant/Owner/RBAC
  atomically; repeat bootstrap returns safe `409` and never resets/corrupts.
  Interrupted init: empty/partial temp DB is not left active; if DB schema
  exists without installation row, bootstrap can complete on rerun; if
  installation exists, rerun refuses and preserves state. Installer uses
  temp/atomic file handling and chowns after schema creation.
- Local node identity is established by the real Agent heartbeat/poll after
  services start (`default`/`local` server/agent); installer waits for
  heartbeat/health where needed and reports failure clearly.

## 12. Core installation and binary verification

- Pinned official Core binary remains `v2.14.1` commit
  `9e099131c474a699d2c310bab676d0d717c497f0`, SHA-256
  `a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2`, size
  25313440. Release bundle includes `core/hysteria-linux-amd64`; installer
  verifies manifest hash/size/signature, file digest/size, `version` output and
  commit/platform, and atomically installs to `/usr/local/lib/h2mp/hysteria`
  via existing `helper.InstallCore` (which rejects tamper/mismatch). No
  patch/upgrade/fork.
- Core unit uses `--disable-update-check` + `HYSTERIA_DISABLE_UPDATE_CHECK=1`,
  `SSL_CERT_FILE=/run/h2mp-authd/ca.pem`, `trafficStats` loopback only, no
  `/dump/streams`/`/online` exposure; M5–M10 integration evidence preserved.
- Release build/reproducibility: build script invokes fixed deterministic
  ldflags (`-trimpath`, `-buildvcs=false`, version/commit/date/dirty fixed from
  git commit/`SOURCE_DATE_EPOCH`), CGO disabled, verifies Core hash, stages
  fixed artifact allowlist, signs bundle manifest with Ed25519; build twice in
  clean temp dirs and compare hashes to claim reproducibility.

## 13. Certificate and ACME constraints

- M10 HTTP-01 ACME is implemented and verified against a local RFC 8555 mock
  CA using real `x/crypto/acme`: account/order/HTTP-01/finalize/renew/failure
  preservation/redaction. Public Let's Encrypt staging/production issuance is
  **NOT VERIFIED** (no public domain/port-80 exposure; no production issuance
  during tests). DNS-01 provider automation remains **BLOCKED** (G-B16/OQ-19)
  with no provider SDK/inert controls; TLS-ALPN-01 not selected.
- Panel TLS runtime/ACME remains **DEFERRED** (M11 boundary); server supports
  startup `--tls-cert/--tls-key` and refuses non-loopback plain HTTP. Supported
  safe Standalone path: default bind `127.0.0.1:8080` with an operator-managed
  TLS reverse proxy on the same host (`--trusted-proxy` for XFF when configured)
  or direct startup TLS flags/drop-in for non-loopback bind. Installer must
  never expose plain HTTP on a non-loopback address; docs will state this.
- M11 decision: public staging issuance is **not required to close the Mode A
  candidate** because the approved M10 decision accepted mock/staging
  directory verification and this environment has no safe public challenge
  infrastructure; it is reported Implemented-not-externally-verified / PARTIAL
  for G-B16. DNS-01 remains blocked/deferred, not required for current
  Standalone HTTP-01 functionality. No provider implementation or silent panel
  TLS architecture will be added.

## 14. Backup and restore requirements

- Verify existing M9 manual + scheduled backup, encrypted archive verify
  (wrong/missing/tampered key), preview, isolated restore workspace, history,
  interrupted backup cleanup, corrupted archive rejection, DB integrity/schema/
  app compatibility. No live DB overwrite during verify/preview/isolated
  restore.
- **Gap identified:** M9 restore only produces isolated workspace file; no
  offline restore-to-DB workflow for clean-host Standalone recovery, no CLI
  backup commands (explicitly deferred F-14). M11 will add:
  - CLI `h2mp backup list|show|create|verify|preview|restore|delete` via API
    with recovery key from env/FD/stdin/TTY (never argv), confirmation for
    restore, redacted output;
  - local break-glass `h2mp restore --backup <archive> --db <path>` (root or
    h2mp runtime user; refuses if live server/socket detected; decrypts only
    with recovery key via FD/stdin/TTY or master key for automated archives;
    verifies archive/SQLite integrity/schema; saves pre-restore backup copy;
    writes atomically with `0600` and proper ownership; never used by preview/
    verify paths);
  - clean-host recovery drill: fresh release install + separately escrowed
    master key + encrypted archive -> offline restore -> start services ->
    login/data verification -> instance config re-materialization/re-apply
    because `/etc/h2mp/instances` runtime files and authd local CA are not in
    the DB archive; document that complete recovery requires master key and
    re-materialization, not just the DB file. Do not claim full-node DR beyond
    this scope; PostgreSQL/node DR remains M12/M13.

## 15. Upgrade and rollback strategy

- Release bundle manifest verifies version/commit/build date/os/arch/
  core hash/signature/all artifact digests; installer records
  `/var/lib/h2mp/install.json` with installed version/schema/manifest digest.
- Upgrade order: verify new bundle signature/hash/core/platform; read current
  install metadata and reject downgrade/incompatible platform; create encrypted
  pre-upgrade DB backup using master-derived key (verified, owned h2mp `0600`);
  stop running H2MP units in safe order (instance units listed from
  `/etc/h2mp/instances`, then agent/server/helper/authd as needed); atomically
  stage/rename new binaries/core/units/config-compatible files; apply
  forward-only migrations under root with DB stopped (chown DB/WAL/SHM to
  h2mp); start services; verify active units, health/ready, local agent
  identity, authd coordination and core binary hash; on any failure restore
  previous binaries/units and DB backup, restart previous services, report
  failure honestly. Historical migrations 0001–0009 are never modified; no
  downgrade is attempted after forward migration—recovery uses pre-upgrade
  backup. Test current/repeated same-version, v8→v9 migration behavior, M10
  schema preservation, tampered/unsigned/wrong-key/downgrade/invalid manifest,
  migration failure recovery and post-upgrade data/secrets preservation.
- Rollback entry point: `h2mp-helper upgrade --rollback` (or explicit
  `--pre-upgrade-backup`) restores last pre-upgrade backup + binaries only with
  explicit confirmation; documented as recovery, not routine downgrade.

## 16. Packaging and release artifact design

Derived from approved C24/G-B22/M0 manifest mechanism; no new distribution
architecture:

- Deterministic release directory:
  `h2mp-<version>-linux-amd64/` containing
  `bin/{h2mp,h2mp-server,h2mp-agent,h2mp-helper,h2mp-authd}`,
  `core/hysteria-linux-amd64`, `units/*.service`,
  `manifest.json`, `manifest.sig`, `SHA256SUMS`, `public.key`,
  `docs/{RELEASE-NOTES.md,DEPENDENCY-INVENTORY.md,LICENSE}` (or repo-level docs
  copied) and optional `sbom.json`.
- New `release.BundleManifest` (strict JSON, signed Ed25519 over canonical
  bytes; separate from M0 single-artifact v1 `Manifest`, preserving v1
  tests): format version, version/commit/build date/os/arch/channel,
  min_version, artifacts list (path/sha256/size/mode), core pin version/commit/
  sha256/size, created_at. Installer requires explicit trusted public key path
  (never trusts `public.key` inside bundle by default); validates signature,
  manifest schema, every artifact hash/size, expected filename/platform/core
  pin, no extra undeclared runtime files.
- Build/verification scripts: `scripts/release-build.ps1` + `.sh` (deterministic
  build), small `scripts/release-tool/main.go` (Go stdlib only; `keygen`,
  `sign`, `verify`, `init`/bundle?) called by scripts; `scripts/m11-linux-tests.ps1`
  (build twice compare, tamper/unsigned/wrong-key/downgrade, install/upgrade/
  uninstall/restore/doctor/E2E). Release signing private key supplied via
  `H2MP_RELEASE_SIGNING_KEY_FILE` `0600`; test evidence uses disposable test
  key only (never committed); production key ceremony documented.
- Artifact tar.gz: deterministic GNU tar (`--sort=name --mtime=... --owner=0
  --group=0 --numeric-owner`) if tar available; directory bundle + tar hash
  compared across two builds.

## 17. Gate mapping

- **G-B14 (master key custody) PASS:** existing envelope/master-key
  tests plus installer-only key generation, no overwrite, `0600/0700`,
  secret canary scan. **G-B15 (backup recovery-key model) PASS:** existing
  Argon2id/automated model + CLI/offline restore test with wrong/missing key,
  tamper, rotation/rewrap existing.
- **G-B17 (packaging/installer matrix) PARTIAL:** signed bundle/installer/
  upgrade/uninstall/idempotent on actual Ubuntu 24.04 amd64 WSL2 evidence;
  broader Debian/RHEL/arm64 VM matrix remains G-D03 (M13), not claimed.
- **G-B19 (retention defaults/policy) PARTIAL:** defaults exposed and local
  metrics/backup retention job tested; audit retention/disk-full sizing remains
  G-D08/M13; no new deletion policy invented. **G-B21 (external notification
  channel) DEFERRED/PARTIAL:** in-app alerts complete; outbound channel is F-02
  and not authorized by M11 release scope; documented, no fake endpoint.
- **G-B22 (update manifest/bundle) PASS:** signed bundle manifest, anti-
  downgrade, staged upgrade/rollback, tamper/unsigned/wrong-key verification.
- **G-C11 (Linux backup/restore DR) PASS local SQLite offline restore /
  PARTIAL full-node DR:** encrypted backup/tamper/wrong-key/verify/preview/
  isolated restore + clean-host offline restore drill; PostgreSQL/node DR
  remains M12/M13, explicitly documented as not claimed.
- **G-C12 (envelope integration) PASS:** existing crypto integration/tests
  preserved; M11 backup/restore canary scan. **G-C13 (installer/updater/systemd)
  PASS on validated platform / PARTIAL matrix:** fresh/repeated/upgrade/
  uninstall/reboot/systemd-analyze/posture evidence on Ubuntu 24.04 amd64;
  other distros unverified. **G-C15 (canary/redaction) PASS M11 scope:**
  release bundle/log/config/posture/backup canary scans; full persisted
  observability remains M13. **G-C19 (observability/jobs) PARTIAL:** existing
  metrics/alerts/jobs/retention; disk-full/scale/outbound channel deferred.
- **G-D01 (Mode A production-use release gate):** evidence target PASS/
  PARTIAL-pending-owner-signoff only after installer/E2E/backup/restore/upgrade/
  security/CLI/UI tests complete; no final product-wide MCPR claim. **G-D03/
  D04/D05/D06/D07/D08/D09/D10/D11/D12:** M11 provides documentation/evidence
  foundations (SBOM/dependency inventory, signing mechanism test, posture
  scan, DR runbook, fresh install) but full matrix/performance/pen-test/scale/
  disk-fill/production ceremony remain M13/unverified and must be reported
  PARTIAL/NOT VERIFIED, not closed merely by M11 presence. M11 does not claim
  G-D02 or MCPR readiness.

## 18. Release test strategy

- Unit/package tests: `internal/release` bundle manifest sign/verify/tamper/
  downgrade/unknown fields; `internal/install` bundle verify/apply/plan,
  config/mode/ownership calculations (temp root), upgrade/rollback state
  machine with injected failure, offline restore validation/conflicts,
  uninstall retention modes, posture checks; backup CLI secret source handling;
  installer CLI usage/exit codes.
- Reproducible build: run `scripts/release-build.ps1` twice into clean output
  dirs with same commit/version/`SOURCE_DATE_EPOCH`, compare SHA256 of all
  artifacts, manifest, signature (deterministic Ed25519) and tar; verify Core
  hash/version; verify embedded SPA via Go tests; scan bundle for dev assets/
  test credentials/private keys.
- Linux WSL2 root harness (`scripts/m11-linux-tests.ps1`):
  1. Fresh install from signed bundle (test public key) with `--secret-fd`;
     verify platform checks, users/dirs/modes/owners, binaries/core hashes,
     units/hardening, master key/DB ownership, config validity, bootstrap,
     first-run secret delivered only via FD, no secret in logs/argv/files
     except DB hash, repeated install idempotency, partial/interrupted rerun,
     invalid/missing deps/tampered/unsigned/wrong-key/conflict/disk checks.
  2. Service lifecycle: all units active; systemd-analyze security; Agent
     heartbeat/local identity; Authd CA/coordination; CLI login/status/doctor;
     Web panel browser test via Playwright against installed server (login/
     dashboard/users/subscriptions/monitoring/alerts/operations/certs/
     firewall/ports/hopping/settings/backups/audit/logout); CSP/a11y.
  3. Standalone E2E with real pinned Core: create profile/user/subscription,
     instance HTTP/password auth, apply, official Core client connect/echo,
     traffic accounting/quota, subscription fetch/render, cert assignment/hot
     reload (PID unchanged), firewall plan/apply/rollback on real nftables,
     port allocation/check, hopping apply/real redirect or reuse root netns
     test, operation/audit records, restart CP/Agent/core/helper/authd and
     outage survival; CLI JSON/exit-code/secret tests; M10 features via API.
  4. Backup/restore: manual backup with recovery key via CLI/API, verify/preview/
     isolated restore, scheduled backup job, wrong/missing/corrupt/tamper
     rejection, interrupted temp cleanup, offline restore clean-host drill
     with separately escrowed master key and re-apply instance config,
     post-restore login/data/integrity, retention/history.
  5. Upgrade: repeated same version; previous M10 release build/installed state
     upgrade; DB v8→v9 migration behavior/preserved data/secrets; tampered/
     unsigned/wrong-key/downgrade/invalid manifest rejected; migration/health
     failure rollback restores binaries/DB/services; version mismatch messages.
  6. Uninstall: application removal stops/removes units/binaries/runtime and
     only `inet h2mp`; preserves config/data/master key/certs/backups; explicit
     `--purge-config`/`--purge-data` with confirmation removes only requested
     H2MP assets; service users optional; idempotent rerun.
  7. Reboot/restart: service restart/kill recovery, WAL recovery, stale socket
     cleanup, reboot persistence (attempt WSL shutdown/restart; if environment
     cannot complete, honestly mark NOT VERIFIED with exact reason and provide
     enablement/order evidence).
  8. Security/posture: `h2mp-helper doctor` detects loose modes/wrong owner/
     missing update-check/core tamper/unsafe listeners; systemd-analyze;
     `ss`/listener scan (only loopback panel + intended Core; no public stats/
     agent/authd/helper); peercred/socket modes; scanner for release artifacts
     (no test secrets/private keys/dev server assets); M0–M10 regressions
     (`go test ./...`, static checks, CI, Linux full tests, PostgreSQL).
- Evidence: `research/m11-evidence/logs/*` (build/repro, installer, upgrade,
  restore, E2E, browser, security, uninstall, reboot/limitation, CI/regression),
  `research/m11-evidence/release/` small manifest/signature/public-key/
  checksums/SBOM/release-notes (no private key/binaries committed).

## 19. Open decisions and blockers

1. **Supported platform matrix:** resolved as **Ubuntu 24.04 LTS amd64 with
   systemd 255 + nftables 1.0.9 in tested WSL2 environment only**; broader
   G-B17/G-D03 matrix explicitly unverified/not claimed. Installer fails closed
   on other platforms (with explicit test override only for disposable tests).
   No blocker to M11 standalone candidate; G-D03 remains open M13.
2. **Production release signing key:** mechanism verified with a disposable
   test Ed25519 key; production offline/HSM-like key generation, custody and
   ceremony are owner/M13 actions (G-D10). M11 will not commit or invent a
   production private key. Installer requires explicit trusted public key.
   Not a blocker to release-engineering verification; G-D10 remains PARTIAL.
3. **Public ACME staging verification:** not required for current Mode A
   candidate given approved mock/staging authority and no public challenge
   infrastructure; HTTP-01 implemented/mock-verified, public staging NOT
   VERIFIED. DNS-01 blocked/deferred G-B16/OQ-19; panel TLS runtime deferred;
   loopback default + external TLS termination path documented. No blocker.
4. **External notification channel (G-B21/F-02):** out of M11 release scope;
   in-app alert center remains; no fake/mock external channel. Report
   DEFERRED/PARTIAL.
5. **Full-node disaster recovery:** backup archive alone is insufficient;
   separate master key custody and post-restore instance re-materialization are
   required. M11 implements and verifies local SQLite offline restore + clean-
   host recovery procedure; PostgreSQL/node DR remains M12/M13 and is not
   claimed. No blocker to local Mode A recovery evidence.
6. **Reboot test environment:** WSL2 systemd reboot may not be safely
   observable in a single session; will attempt actual reboot/relaunch or
   explicitly mark that sub-check NOT VERIFIED with service enablement +
   restart evidence and document limitation.
7. **Uninstall policy:** approved OPS-01 says remove only H2MP assets and never
   silently delete config/data/master key/backups/certs. Resolved as two
   explicit retained-data modes (`--purge-config`, `--purge-data`) requiring
   confirmation; default preserves data/config/master key/certs/backups.
8. **M9 CLI parity (F-14):** generated SDK and full M9 CLI parity remain
   deferred backlog; M11 adds only required release/CLI operational commands
   (`backup`, local `restore`, and update/verify/status as appropriate) and
   keeps deferred commands explicit in help. No generated SDK work.

**Conclusion: PROCEED with M11 Standalone release implementation within the
recorded decisions and platform limitations; do not claim broader distro
compatibility, production signing ceremony, public ACME staging, full-node DR,
external notification channels, or M12/M13 readiness. Stop and report if a
stop condition in the authorization is encountered.**
