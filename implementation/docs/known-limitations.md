# H2MP Known Limitations and Accepted Scope (1.0.0-m13.8)

This document records the known limitations, residual risks and owner-controlled
items for the `1.0.0-m13.8` release candidate (M13 hardening baseline plus the
guided installer/remediation work). It is the canonical limitation register
referenced by the release-readiness reports and documentation sign-off
checklist.

## 1. Scope and distribution

- **Personal-use scope (G-E01):** no public distribution, commercialization,
  trademark clearance or legal opinion is claimed. The pinned official Core
  binary is recorded in SBOM/dependency inventory for technical traceability
  only; do not redistribute it publicly without re-opening legal/licence
  review.
- **Single active Control Plane, no active-active HA (G-E10):** Mode B uses one
  active `h2mp-server` with PostgreSQL; HA/multi-replica CP and automatic
  failover are not implemented. Use tested encrypted PostgreSQL backups/PITR
  and a documented restore/standby runbook.
- **Post-MCPR P2/P3 backlog:** no multi-protocol/plugin runtime, Telegram admin
  auth, Mini App, SSH orchestration, reseller/payments, 3proxy/WireGuard,
  CORE-08 Realm, CORE-09 Mimic, CORE-13 ECH, CORE-14 speed test, AUTH-05 full
  HWID, PANEL-07 portal, PANEL-13 Telegram notifications, full notification
  catalogue, PANEL-17 locales/RTL, PANEL-18 import, OPS-05 container images, or
  external SIEM/Prometheus export. No fake endpoints or mock-only claims exist.

## 2. Platform, architecture and environment

- **Verified matrix:** Linux amd64 on Ubuntu 24.04, Ubuntu 22.04, Debian 12 and
  Rocky Linux 9 under WSL2 systemd environments (see `platform-support.md`).
  The `1.0.0-m13.8` guided-installer acceptance additionally ran P1/P2/P3/P4,
  resume, nftables preflight and real Cloudflare A/AAAA checks on disposable
  clean Ubuntu 24.04 amd64 WSL2 VMs with real Cloudflare and Let's Encrypt
  staging (`research/installer-remediation-evidence/`).
- **Not verified / not claimed:** arm64/aarch64 (no artifact/environment
  tested), physical/bare-metal hosts, independent external hypervisor VMs,
  non-WSL kernels, other distributions/versions. No live-server acceptance was
  performed in the release-preparation session; only existing implementation
  and acceptance evidence was used.
- **WSL2 caveat:** all four distro environments share the Microsoft WSL2
  kernel; distro-specific systemd/nftables/userspace behavior was tested, but
  independent-kernel/hypervisor behavior is not claimed.

## 3. Security assessment boundary

- **Internal security regression and automated scans:** full Go test/race
  suites, static/provenance/secret scans, fuzz targets, govulncheck (`No
  vulnerabilities found`), npm production audit (0 vulnerabilities), root
  helper/systemd/nftables real-process E2E, TLS/port/posture scans and canary
  secret scans were executed for M13.
- **Independent penetration test/certification:** **NOT PERFORMED / NOT
  CLAIMED.** M13 prepared the full regression matrix, scope and evidence, but
  an independent third-party assessment has not been commissioned. This is a
  release-gate blocker (G-D06) until the owner accepts the risk or commissions
  an assessment.
- **Accepted residual risks G-E01..G-E12** remain as recorded in
  `architecture/implementation/gate-matrix.md`; owner acknowledgement is
  required in the M13 sign-off checklist. In particular:
  - Core stats API is loopback-only plain HTTP with a high-entropy per-instance
    secret and non-constant-time comparison (G-E02); `/dump/streams` is never
    proxied/exposed.
  - Core `/kick` is one-shot; counters/online are in-memory reset on Core
    restart; durable revocation is enforced via authd denial (G-E03).
  - Offline authd snapshot TTL defaults to 900 s; existing sessions continue,
    new sessions fail closed after expiry; bounded quota overrun/revocation lag
    is inherent (G-E04).
  - Master-key compromise decrypts encrypted DB secrets by design (G-E05);
    key file is `0600` in `0700` dir with offline escrow required.
  - SQLite is single-writer and single-host only (G-E06).
  - Long-poll connections are bounded (~25 s) with short-poll fallback; proxies
    may terminate long polls (G-E07); benchmarked envelope is below.
  - Pin-only client TLS profiles require explicit opt-in risk note; default
    profiles use trusted CA with `insecure:false` (G-E08).
  - Core auth callback is per QUIC connection with `{addr, auth, tx}`; device
    limits are connection-granularity (G-E09).
  - Loss of master key or backup recovery key makes encrypted secrets/backups
    unrecoverable (G-E11); no backdoor.
  - Core update-check is always disabled by unit arg and env (G-E12); platform
    updates use signed manifests only.

## 4. Release signing and provenance

- **Production signing key ceremony NOT EXECUTED.** The `1.0.0-m13.8` release
  candidate is built with a disposable campaign Ed25519 key outside the
  repository; its public key and artifact hashes are recorded in the release
  preparation evidence/report. Production key generation, offline/HSM-like
  custody, ceremony execution and public-key out-of-band distribution remain
  owner-controlled steps described in `release-ceremony.md`. Historical M13
  rehearsal candidates (`1.0.0-m13` / `1.0.0-m13.1`) used earlier clean source
  commits and are superseded by this candidate.
- **Pre-release publication:** `v1.0.0-m13.8` is published on GitHub as a
  campaign-signed pre-release (no production-signed GA release). Tags
  `v1.0.0-m11` and `v1.0.0-m11.1` remain unchanged. No production VPS or
  production credentials/databases were used; live validation used a
  disposable test server.

## 5. Upgrade, backup and disaster recovery

- **Schema-changing upgrades:** run the helper from the extracted **new**
  signed bundle (`<bundle>/bin/h2mp-helper upgrade ...`) for upgrades spanning
  new migrations (e.g. M11.1 schema 9 -> M13 schema 12). An older installed
  helper embeds only its own migrations and can leave `install.json` schema
  metadata stale even though the new server auto-migrates on startup.
- **Upgrade health probe (fixed in 1.0.0-m13.8):** earlier candidates probed
  only `http://127.0.0.1:8080/healthz` after restarting services, so upgrades
  on wizard-TLS panels (listener moved to HTTPS `:443` via
  `/etc/h2mp/server-flags.env`) failed the post-upgrade health check and
  rolled back. `1.0.0-m13.8` reads `H2MP_SERVE_LISTEN`/`H2MP_SERVE_TLS_CERT`
  from that file and probes the loopback HTTPS listener as well; a signed
  bundle upgrade on a wizard-TLS test server verified the fix.
- **Rollback:** migrations are forward-only; explicit `upgrade --rollback`
  restores the encrypted pre-upgrade archive and snapshot (losing writes after
  the backup by design). Downgrade bundles are refused. If the pre-upgrade
  backup/snapshot/master key is missing, rollback fails closed and requires the
  clean-host recovery procedure.
- **Full-node recovery:** clean-host SQLite restore re-materializes
  Agent/authd/instance files on startup/config re-apply; `/etc/h2mp/instances`
  runtime files and authd local CA are outside the DB archive. PostgreSQL
  logical backup/restore and PITR require matching external client tools and an
  operator-managed DSN/archive directory. Public ACME state/certs must be
  re-issued or re-applied if not escrowed.
- **Backup/PITR envelope:** tested with PostgreSQL 16.2; other PostgreSQL major
  versions are not claimed. WAL PITR requires `archive_mode=on` and a protected
  `archive_command`.
- **Retention:** backups/metrics/alerts, audit/security events, raw usage and
  usage rollups now have controlled retention cleanup with audit tombstones and
  day rollups preserving quota totals (`storage-and-retention.md`). Direct
  UPDATE/DELETE bypass remains blocked. Retention policy windows are fixed by
  `internal/config/retention.go`; owner overrides are a future enhancement.

## 6. Operations and scale

- **Performance envelope:** M13 characterized sequential single-client
  operations on an 8-vCPU/3.7 GiB WSL2 host. Concrete campaign targets and
  measured results are in `research/m13-performance-benchmark-report.md`; they
  are not saturation, multi-host or long-soak guarantees. Remote/centralized
  metrics aggregation and external export are not implemented.
- **Disk-full:** verified safe failure/rollback on a small tmpfs (no crash,
  health endpoint remains responsive, failed backup row recorded, no partial
  archives, recovery after free space, SQLite integrity ok). Disk exhaustion can
  still surface as generic API failures/401 on DB-dependent auth checks; ensure
  disk monitoring/backups.
- **Clock skew/chaos:** covered by Go integration tests (TTL/skew/restart) and
  isolated multi-process/network-namespace outage/reconnect drills; true
  multi-hypervisor VM partition/corruption campaign and long soak were not
  executed.
- **Step-up re-authentication:** sensitive restore/update actions require a
  session-bound step-up grant via `POST /api/v1/auth/step-up` (password plus
  TOTP when enabled; default TTL 5 minutes). API keys cannot satisfy interactive
  step-up for those routes. The CLI supports `auth step-up`; the restore UI
  prompts for the current password.
- **Master-key rotation:** `h2mp-server rotate-key` re-wraps all envelope-
  encrypted DB values into a new master key file atomically and keeps a
  `.previous` old-key backup; the old key must remain escrowed until old
  automated backups expire. PostgreSQL and real installed-host rotation drills
  still require owner execution in the target environment.
- **Scope decisions (F-04/F-14):** remote Agent metrics/multi-server collection
  (`F-04`) and CLI parity for `cert`, `firewall`, `job`, `notify` plus SDK
  generation (`F-14`) remain post-MCPR backlog unless the owner explicitly
  expands MCPR scope; they are not silently implemented.
- **Notifications:** minimal external webhook delivery is implemented with
  encrypted signing secrets, SSRF/DNS-rebinding/redirect protections,
  retry/backoff/dead-letter and test-send (G-B21/PANEL-14 P1 minimal). Email,
  full notification catalogue, templates and routing remain P2/post-MCPR
  backlog; see `m13-hardening-implementation.md`.
- **Web-panel management scope (`1.0.0-m13.8`):** Access profiles, auth
  policies, onboarding/setup wizard and per-instance connectivity diagnostics
  are available in the Web Panel. Auth mode metadata is reconciled from the
  active config; trusted certificates are auto-selected for new/re-saved config
  revisions and pins are managed automatically (current fingerprint for
  self-signed fallback; removed when a trusted certificate is active).
  Control-plane host self-upgrade and uninstall remain privileged helper CLI
  maintenance (no unprivileged panel self-upgrade API). Remote Agent update
  bundles/plans (Infrastructure -> Updates), webhook notification channels
  (Reliability -> Notification channels) and remote node backups/restore
  (Infrastructure -> Servers & agents -> Node backups) are manageable in the
  Web Panel. **Hysteria 2 obfs (Salamander and Gecko), congestion
  profile, bandwidth limits and ignoreClientBandwidth** are supported in the
  instance config editor/API and emitted/reflected in subscription generation;
  obfs password is redacted from API reads and preserved on UI save. Three
  complete native subscription formats (`xray`, `singbox-full`, `mihomo`) add
  curated variants and selector/auto/fallback. Xray has no manual selector
  (balancer/observatory is automatic), and the sing-box selector requires Clash
  API (loopback listener included; third-party GUI behavior not verified). See
  `web-panel-capability-matrix.md` and
  `../../research/client-subscription-capabilities.md`.
- **Provider/network firewall:** the panel can manage H2MP-owned local `inet
  h2mp` rules but cannot inspect/modify a VPS provider firewall; diagnostics
  explicitly reports external UDP reachability as unverified and never treats a
  local listener or outbound-only `egress_guard` table as proof of inbound
  reachability.
- **ACME/DNS:** HTTP-01 remains verified against a mock CA. DNS-01 is
  implemented with the encrypted Cloudflare provider adapter and the guided
  installer; the 2026-12-25 remediation acceptance verified real Cloudflare
  zone preflight, DNS-01 TXT publication, real Cloudflare A/AAAA upsert
  (create/idempotent/conflict) and Let's Encrypt **staging** certificate
  issuance end-to-end. Let's Encrypt **production** issuance remains
  **NOT VERIFIED** (acceptance used `--staging`); validate on a disposable
  hostname before relying on it. Provider errors never log tokens. Panel TLS
  from the wizard uses `/etc/h2mp/panel-tls/` + `/etc/h2mp/server-flags.env`
  and the optional HTTP→HTTPS redirect (`--http-redirect`); manual/imported
  startup certificates remain supported separately.
- **Installer acceptance boundaries:** the wizard firewall-stage base-URL bug
  (calling `127.0.0.1:8080` after the TLS restart) is fixed in `1.0.0-m13.8`;
  H2MP-managed `inet h2mp` apply/observe was verified on a live test server,
  while a clean-VM acceptance run of the full wizard stage 3b remains
  recommended. Automatic AAAA creation on a host with real public IPv6
  connectivity is **NOT VERIFIED** (strict gating is unit-tested and Cloudflare
  AAAA API upsert was verified via the panel API). A real sing-box 1.14.11
  Hysteria 2 tunnel (Salamander obfs, UDP 443, HTTP auth callback, Let's
  Encrypt production certificate) was verified directly without a VPN against
  a live test server; Clash/Mihomo and mobile client handshakes were not
  separately executed. `nftables` must be installed before installing
  (`apt-get install -y nftables` or `dnf install -y nftables`); the wizard and
  helper fail fast with an install hint when missing.
- **Operator prerequisites:** host clock sync/NTP, secure offline custody of
  master key and recovery keys, disk capacity monitoring, firewall/VPN for
  panel access, nftables at `/usr/sbin/nft`, and matching PostgreSQL client
  tools for Mode B backups.

## 1.0.0-m14 domain, accounting and connection-limit boundaries

- **Domain separation automation:** random 5-character panel-label allocation,
  database and Cloudflare DNS collision checks, idempotent A/AAAA upserts,
  separate panel/apex DNS-01 certificate validation, fail-closed atomic mapping
  and instance apex SAN migration are covered by unit/API/mock-provider/mock-CA
  tests and SQLite migration tests. Live public Cloudflare + Let's Encrypt
  production/staging provisioning, real HTTP→HTTPS redirect and public
  subscription-route acceptance were **NOT VERIFIED** in this campaign (no live
  server/DNS mutation was performed). Existing installations require the queued
  apex config revisions to be applied before subscription rendering succeeds;
  rendering fails closed while the active certificate lacks the apex SAN/name.
- **Monitoring/accounting:** active sessions are authoritative Core `/online`
  authenticated QUIC connections (not streams); an abrupt silent client loss is
  released by Core's QUIC idle timeout and the bounded connection lease TTL
  (default 2 minutes, Agent poll default 5s, online freshness 30s), not
  instantaneously. Stale/missing telemetry reports stale flags with zero live
  session counts and never fabricates traffic. Real Core integration verified
  auth callback/limits, `/online`/`/traffic`, WAL ingest, reconnect and Core
  restart; a forced silent network drop against real Core was **NOT VERIFIED**.
- **Connection limits:** limited subscriptions intentionally **fail closed
  offline** with `connection_limit_authority_unavailable` because exact
  cross-Interface atomic slot state requires live Control Plane authority;
  unlimited subscriptions keep existing offline snapshot behavior. Lowering a
  limit blocks new authentications while existing connections continue until
  disconnect/expiry/release. PostgreSQL runtime repository/migration execution
  for migration 0015 was **BLOCKED** in the M14 build environment (no
  PostgreSQL server binary); post-deployment remediation provisioned an
  isolated PostgreSQL 16 cluster and executed the migration chain and runtime
  integration tests (see `research/m14-post-deployment-remediation-report.md`).

## Post-deployment remediation (1.0.0-m14 build, schema 16)

- **Arbitrary UDP Port Sets:** migration `0016_hopping_port_sets` adds
  `hopping_profiles.port_set` and backfills existing range profiles. Port sets
  accept individual ports, inclusive ranges, and combinations, normalize
  duplicates/overlaps, allow the base listen port (served directly by Core),
  and create one managed redirect rule per non-base contiguous interval.
  Redirect rules carry `iifname != "lo"` so loopback services such as
  systemd-resolved on 127.0.0.53/54:53 are never hijacked.
- **Firewall boot restore:** the Helper persists the last successfully applied
  desired `inet h2mp` script (`/var/lib/h2mp/helper/firewall/desired.json`,
  root-only, digest/shape validated) and restores it on startup when the
  runtime table is absent after a reboot. Unrelated tables are never touched.
- **Client format data-plane fixes:** Xray FinalMask UDP mask order is emitted
  as `salamander`, then `udphop` (Xray reverses internally; both base and
  hopping/Brutal configs verified with real Xray traffic), Xray server-hostname
  bootstrap uses the special `localhost` system DNS server, and Mihomo adds
  `proxy-server-nameserver: [system://]` so the proxy server hostname resolves
  even when public DoH is blocked. Official Hysteria URI multi-port host syntax
  is supported by the pinned Hysteria fork parser; third-party URI importers
  using a standard RFC 3986 parser may reject comma/range ports, so native
  formats are recommended for sing-box/Xray/Mihomo clients.
- **Brutal activation:** server `bandwidth.up_mbps`/`down_mbps` and access
  profile `bandwidth_up_mbps`/`bandwidth_down_mbps` are explicit operator
  inputs; H2MP never guesses rates. On the test VPS, conservative measured
  values (client up 20 / down 30 Mbps; server up 30 / down 20 Mbps with
  `ignoreClientBandwidth=false`) were applied and verified negotiated
  (`tx=3750000` bytes/s in Core connect logs). Brutal throughput is bounded by
  the configured rates and Gecko overhead and is not guaranteed higher than
  BBR/Salamander/Gecko paths on loss-free links; measure in the target network.
- **UDP/53 candidate port:** server redirect rules/host listeners are safe
  (loopback excluded), but inbound UDP/53 may be blocked by a hosting provider
  or test network path; per-candidate reachability must be verified from the
  intended client networks and failed/blocked candidates excluded from active
  Port Sets or reported as failures.
- **Acceptance boundaries:** GUI client handshakes, full host reboot,
  PostgreSQL runtime, live offline restore cutover and forced abrupt-loss
  lease expiry were exercised during post-deployment remediation as documented
  in the remediation report; live cutover requires an explicit maintenance
  window and remains a separate owner-approved operation.
