# H2MP Automated Installation Experience — Specification

Status: Proposal (research deliverable; no code changed)
Repository state at authoring: HEAD `e0f072b`, M11–M13 complete
Scope: Automated/guided installation for **4 deployment profiles**, unified
**Cloudflare DNS + ACME certificate provisioning**, and a **low-interaction
guided wizard**, reusing existing components wherever possible.

Every claim below is grounded in the current working tree. Existing
functionality and missing functionality are separated explicitly (§2, §11).

---

## 1. Goal and Non-Goals

### 1.1 Goals

1. One guided, low-interaction flow that takes an operator from a bare
   Ubuntu 24.04 amd64 host to a fully configured H2MP deployment for one of
   four profiles (§4).
2. Unified Cloudflare DNS-01 certificate issuance for public panel
   hostnames, fully automated end-to-end (token preflight → issue → wire →
   renew).
3. Zero secret exposure: no credential ever appears in argv, logs, or on
   hosts where it does not belong (§8).
4. Idempotent, re-runnable steps with the existing upgrade / rollback /
   recovery machinery as the only lifecycle path (§9).
5. Reuse-first: the wizard orchestrates existing entry points; it does not
   duplicate install, ACME, PKI, or firewall logic (§10).

### 1.2 Non-Goals

- No new parallel installer engine; no modification of `internal/install`
  guarantees (fixed paths, no shell).
- No production Cloudflare credentials or public domain testing in this
  repository (public ACME staging is NOT VERIFIED today and stays gated on
  owner credentials, §13).
- No zone-wide Cloudflare SSL/TLS setting changes (§7.3).
- No new notification channels beyond the existing in-app + webhook surface
  (G-B21/F-02 boundary).

---

## 2. Grounded Inventory — What Exists Today

| Area | Status | Evidence |
|---|---|---|
| Installer engine (install/upgrade/rollback/uninstall/restore/doctor, standalone + agent) | **Exists** | `internal/install/{install,agent,restore,doctor,options}.go`, driven by `cmd/h2mp-helper` verbs `install\|upgrade\|rollback\|uninstall\|status\|doctor [--mode standalone\|agent]` |
| Signed release bundles, Ed25519 manifest, SHA256SUMS, pinned Core (hysteria v2.14.1), SBOM | **Exists** | `internal/release`, `docs/release-artifacts.md`, `scripts/release-build.{ps1,sh}` (`-Channel agent`) |
| ACME HTTP-01 issuance client | **Exists** | `internal/acme/client.go` (`IssueHTTP01`, ECDSA P-256 account keys, HTTPS-enforced directory URLs) |
| ACME DNS-01 + Cloudflare provider (TXT create/delete, zone lookup) | **Exists** | `internal/acme/dns01.go` (`DNSProvider`, `CloudflareProvider` with `zoneFor`/`CreateTXT`/`DeleteTXT`) |
| Tenant-scoped DNS provider CRUD, Cloudflare-only type, encrypted credentials | **Exists** | `internal/app/dnsproviders.go` (encrypted `dns_provider_credentials`: `api_token`, optional `api_base` for loopback tests only) |
| ACME accounts (encrypted keys, AAD `h2mp:acme:account:key:v1:`) + issue service (DNS-01 and HTTP-01) | **Exists** | `internal/app/acme.go` (`IssueDNS01` call site L189, `IssueHTTP01` L193, metadata-only `ACMEAccountView`) |
| Certificate CRUD: import / generate / verify / delete, tenant scope | **Exists** | `internal/app/certificates.go` |
| Scheduled renewal: seeded `cert_renew` job (`30 3 * * *` UTC), 30-day window, old cert preserved on failure | **Exists** | `internal/app/jobs_m9.go` L507/L619, `RenewDueCertificates` (`internal/app/acme.go` L399) |
| Panel TLS serving + HTTP→HTTPS 308 redirect + HSTS, fail-closed non-loopback without TLS | **Exists** | `internal/server/server.go`, `internal/server/cli.go` (`--tls-cert/--tls-key/--http-redirect/--trusted-proxy/--listen`) |
| Remote Agent mTLS gateway + separate Agent CA + CSR-based enrollment | **Exists** | `internal/server` (`--agent-listen`, `ClientAuth: RequestClientCert`, TLS 1.2), `internal/agentremote/pki.go`, `internal/agent/remote_client.go` (`EnrollRemote`) |
| One-time enrollment tokens (hashed at rest, TTL) | **Exists** | `internal/app/remote_servers.go` (`CreateEnrollmentToken`, `HashEnrollmentToken`) |
| Node-side private-key generation (key never leaves node) | **Exists** | `agentremote.GenerateKeyAndCSR` — key generated on node, stored 0600 **before** the enrollment request; only the CSR travels |
| Firewall rule model + nftables compiler | **Exists** | `internal/network/firewall.go` (`Validate`/`Compile`/`Hash`), `internal/app/firewall.go` (CRUD + local-agent apply path) |
| Encrypted webhook notification channel (SSRF/rebinding/redirect guards, retry/dead-letter) | **Exists** | G-B21 PASS rows, `architecture/implementation/gate-matrix.md` |
| Node backup/restore (encrypted `h2mp-nodebackup-v1`, fixed paths) | **Exists** | helper RPCs `backup.create/verify/restore`; CP stores per-backup keys wrapped with master key |
| CLI (`h2mp`) with secret-delivery conventions (`--*-env/--*-fd/--*-stdin`/TTY, exit codes 0–6) | **Exists** | `internal/cli/cli.go`; `cert/firewall/job/notify` commands **deferred (F-14)** |
| Embedded web UI | **Exists** | `internal/web/embed.go` (`go:embed all:dist`) |
| Panel ACME runtime (panel obtains/rotates its own serving cert automatically) | **MISSING** | PANEL-10: "panel ACME runtime NOT IMPLEMENTED" (gate-matrix); shipped unit runs plain `--listen 127.0.0.1:8080` with no TLS flags |
| Installer TLS wiring (installer sets `--tls-cert/--tls-key/--http-redirect/--agent-listen` unit args) | **MISSING** | `installUnits` installs bundle units verbatim; no flag templating / EnvironmentFile mechanism exists |
| DNS record automation for the panel hostname (A/AAAA create) | **MISSING** | `CloudflareProvider` is TXT-only (`DNSRecord` = zone+record for TXT cleanup); no A/AAAA support anywhere |
| Cloudflare token preflight/validation wizard step | **MISSING** (trivially composable) | `NewCloudflareProvider` validates non-empty token; `zoneFor` + a probe `CreateTXT`/`DeleteTXT` round-trip can be composed for preflight |
| Guided wizard orchestrator | **MISSING** | No such component exists; this spec defines it |
| Certificate-expiry alert metric/rule | **MISSING** | Seeded alert rules cover `subscription_expiry` etc. (`internal/app/alerts.go` L867); no cert-expiry metric |
| Public ACME / real Cloudflare DNS-01 verification | **NOT VERIFIED** | Gate-matrix: "public ACME staging/real Cloudflare DNS-01 not verified (no credentials/domain)" — mock/provider-surface tests only |
| CLI `cert/firewall/job/notify` | **MISSING (F-14)** | `internal/cli/cli.go` usage text lists them as deferred |

---

## 3. Ground Rules Inherited from the Existing Installer

These constraints are **not negotiable** in the wizard design; they are the
M11 safety posture that the spec must preserve:

- All privileged mutation goes through `h2mp-helper` typed RPCs; actions are
  limited to **fixed paths** (`/etc/h2mp`, `/var/lib/h2mp`,
  `/usr/local/lib/h2mp`, `/var/lib/h2mp-agent/…`), fixed unit names, and the
  pinned Core. No shell, no arbitrary paths.
- Release bundles are verified (Ed25519 `manifest.sig`, `SHA256SUMS`, Core
  hash pin, channel layout) **before** any host mutation; downgrades are
  refused; standalone/agent channel mixing is refused.
- Secrets are delivered via TTY, file-descriptor, env, or 0600 file —
  **never argv**. One-time admin password and recovery key go only to the
  secret output channel.
- Fresh installs require ≥ `MinFreeBytes` (256 MiB), a free panel listen
  port, fixed service users, and no foreign files in H2MP paths
  (`checkNoForeignFiles`).
- Uninstall preserves data by default and requires explicit confirmation
  flags to purge.
- Every issue/renew/upgrade is audited; renewal keeps the old certificate on
  failure (fail-safe).

---

## 4. Installation Profile Matrix

| | **P1 — Standalone** | **P2 — Centralized CP (no local node workload)** | **P3 — Remote Node (agent-only)** | **P4 — CP + Local Node, one host** |
|---|---|---|---|---|
| Audience | Single-server operator | Multi-node operator (control host) | Node host added to an existing CP | Single host, wants UI + local hysteria instances |
| Bundle / channel | `standalone` (runtime binaries incl. wizard + server unit) | `standalone` | `agent` (`h2mp-agent-<ver>-…` incl. wizard, no `h2mp-server`) | `standalone` |
| Existing entry point | `h2mp-helper install --mode standalone` | `h2mp-helper install --mode standalone --panel-only` | `h2mp-helper install --mode agent` (+ `--bundle --public-key`, token via 0600 file or `--enrollment-token-fd`) | `h2mp-helper install --mode standalone` (provisions local agent + instance units + agent socket) |
| Panel (web UI/API) | Yes — loopback default; TLS via wizard | Yes | **No** (no server binary) | Yes |
| Public hostname + ACME cert | Yes (wizard) | Yes (wizard) | No | Yes (wizard) |
| Cloudflare token allowed | CP host only | CP host only | **Never** | CP host only |
| Node mTLS client cert | n/a | enrolled later via wizard step E | issued at first start (`EnrollRemote`), 30d TTL, auto-rotation | local agent uses Mode A SO_PEERCRED socket (no mTLS needed) |
| Post-install health | `h2mp-helper doctor` + CLI `status` | doctor + enrollment status | `doctor --mode agent` | doctor |
| Existing-gap delta | TLS wiring (§11 G-1) | TLS wiring + panel-only install knob (§11 G-6) | none — architecture already complete | TLS wiring |

P2 note (D4 resolved 2026-12-25): `install.Install` accepts
`Options.PanelOnly` (helper `--panel-only`, wizard `control-plane` passes it).
A panel-only host installs only the four control binaries and panel services;
it omits the local Agent binary/config/state/unit, the Hysteria core binary and
`h2mp-instance@.service`. Metadata records profile `control-plane-only` and
`h2mp-helper doctor` validates the panel-only layout. The panel still exposes
the remote Agent gateway on port 8443 for later P3 enrollment.

P3 note: `InstallAgent` refuses standalone/mixed hosts by design ("use the
Standalone installer or a separate host"). The wizard must never attempt to
convert an existing host between channels in place.

---

## 5. Guided Wizard — Complete Interaction Flow

The wizard is an **unprivileged orchestrator** (proposed: `h2mp-wizard`,
plain Go binary using the same secret conventions as the CLI) that drives
only existing interfaces: `h2mp-helper` verbs, the loopback panel API, and
`h2mp` CLI. Interactive prompts are minimized; every prompt has a flag/env
escape hatch for full automation.

### Stage 0 — Preflight (all profiles)

1. Detect platform (Ubuntu 24.04 amd64, systemd, root or sudo).
2. Locate release bundle + trusted public key (separate trusted channel —
   the wizard never accepts `public.key` from inside the bundle alone).
3. Verify the signed bundle and self-bootstrap `bundle/bin/h2mp-helper` to
   `/usr/local/lib/h2mp/h2mp-helper` when missing/different (no manual copy).
4. Require `nftables` (`/usr/sbin/nft`); fail fast with the distro install
   hint (e.g. `apt-get install -y nftables`) before any mutation.
5. Free-disk ≥ 256 MiB, port probe for panel listen (reuse helper probes;
   skipped when `/var/lib/h2mp/install.json` already exists so resume/upgrade
   works while the panel owns 8080).
6. Print plan; require explicit confirmation (or `--yes`).

### Stage 1 — Profile selection

Prompt: `standalone | control-plane | node | all-in-one` (default
`standalone`). Selection maps 1:1 to §4 entry points. For `node`, the CP
host must have completed P2 first; the wizard prints the exact CP-side
commands.

### Stage 2 — Install / upgrade

- Existing install → offer `upgrade` (verified encrypted pre-upgrade backup,
  forward-only migrations, snapshot rollback on failure); `--upgrade` forces
  the upgrade path on an already-completed install.
- Fresh → `h2mp-helper install` (profile-appropriate mode; `control-plane`
  passes `--panel-only`).
- Admin bootstrap: one-time password delivered **only** via TTY / `--secret-fd`
  output channel; wizard relays it without logging.
- Progress is persisted to the non-secret state file after each
  stage/milestone (`install`, `login`, `dns`, `certificate`, `tls`,
  `firewall`, `report`) so an interrupted run resumes without repeating
  completed stages or bootstrap rotation.

### Stage 3 — DNS + TLS (P1/P2/P4 only; skippable with `--no-tls` for
loopback-only installs)

1. Prompt: public panel hostname (e.g. `panel.example.com`), ACME directory
   (default Let's Encrypt production; `--staging` flag recommended default
   for first run), contact email.
2. Prompt: Cloudflare API token — TTY / `--cf-token-fd` / `--cf-token-env`;
   never argv, never echoed (§7 explains creation).
3. **Preflight** (new wizard-side composition of existing primitives):
   `NewCloudflareProvider` → `zoneFor(hostname)` (Zone:Read live check) →
   probe `CreateTXT`/`DeleteTXT` on `_acme-challenge-wizard.<hostname>`
   (DNS:Edit live check). Any failure aborts with the exact missing
   permission.
4. Create DNS provider + ACME account via **loopback panel API** with admin
   auth (credentials immediately encrypted at rest with the master key; the
   plaintext token is discarded from wizard memory).
5. Optional A/AAAA record upsert via panel API (opt-in; proxied A/AAAA require
   explicit `full-strict` acknowledgement and the wizard never changes zone
   settings). IPv4 autodetection rejects private/link-local/loopback; AAAA is
   offered only after a strict public IPv6 source + successful outbound
   `tcp6` dial check.
6. Issue certificate (DNS-01) via panel API. Panel persists cert + key
   (key encrypted). Wizard polls `GET /certificates/{id}` until `status` is
   issued, with the ACME propagation timeout as the upper bound. Propagation
   queries the zone's authoritative nameservers by concrete IPv4 address
   (with a short grace period and default-resolver fallback).
7. **TLS wiring** (D1 mechanism, implemented): write panel TLS files under
   `/etc/h2mp/panel-tls/` (`0750 root:h2mp`, files `0640 root:h2mp`) and the
   bounded non-secret `/etc/h2mp/server-flags.env`; restart via
   `h2mp-helper`-scoped systemctl; verify local HTTPS with HSTS and `:80`
   redirect; also write `H2MP_SERVE_AGENT_LISTEN=0.0.0.0:8443` and
   `H2MP_SERVE_AGENT_CA_DIR=/var/lib/h2mp/agent-ca` and verify the gateway
   listener. Unit `ExecStart` omits `--listen`; explicit argv flags win over
   the env file and env fills unset flags.
8. Firewall: prompt "open 80/443 + Agent gateway 8443?" (default yes) → create
   firewall rules via panel API (model + nftables compiler + local-agent apply
   path exist). CLI `firewall` command remains F-14; wizard uses the API
   directly.

### Stage 4 — Node enrollment (P3, and P2 later-adds)

CP side: wizard drives API `CreateEnrollmentToken(serverID, ttl)`; the
one-time token is written to a 0600 file for out-of-band transfer
(scp/paste). It is shown once, never logged.
Node side: wizard `enroll --node-side` verifies the signed agent bundle,
self-bootstraps `bundle/bin/h2mp-helper`, then runs
`h2mp-helper install --mode agent --bundle … --public-key …` with
`--enrollment-token-file` (0600) or `--enrollment-token-fd`; the agent
performs `EnrollRemote` on first start: key generated **on the node**, CSR
sent over one-way TLS + one-time token, 30-day clientAuth cert issued and
validated (CP CA pinned, public key + identity binding checked).
Verification: enrollment status via CLI/doctor; gateway requires the
fingerprint/serial/tenant/server/agent binding unrevoked on **every**
request thereafter.

### Stage 5 — Post-install report + doctor

Run `h2mp-helper doctor` (and `--mode agent` on nodes), print a summary
table (version/commit/core SHA, schema, services started, cert expiry
dates, enrollment state), and register the expiry-watch follow-ups (§6.3).

Re-run semantics: every stage is idempotent; state is persisted after each
stage/milestone and skipped on resume (re-authenticating with the rotated
admin password or API key without repeating rotation), the wizard detects
`install.json` metadata and routes to upgrade/verify-only paths, and `--upgrade`
forces the upgrade path on a completed install, mirroring installer behavior.

### Distribution

`h2mp-wizard` is shipped inside both signed release bundles (`bin/h2mp-wizard`
for `standalone` and `agent` channels), and is verified by
`release.RequiredBundleBinaries` plus bundle signature verification.

---

## 6. DNS and Certificate Lifecycle

### 6.1 Issuance (grounded path)

```
wizard/CLI → POST /dns-providers (type=cloudflare, api_token → encrypted at rest)
          → POST /acme/accounts (directory URL, email; account key generated,
             encrypted with AAD "h2mp:acme:account:key:v1:")
          → POST /certificates:acme-issue {account, domains, challenge=dns01}
                → CloudflareProvider.zoneFor (Zone:Read)
                → CreateTXT _acme-challenge.<domain> (DNS:Edit)
                → propagation wait → ACME order → DeleteTXT cleanup
                → certificate + key stored (key encrypted, master key)
```

Both DNS-01 and HTTP-01 exist in the service layer; DNS-01 is the wizard
default because it requires no inbound-80 ACME listener and works for
proxied hostnames.

### 6.2 Renewal (grounded, fully automatic)

Seeded durable job `cert_renew` runs daily at `30 3 * * *` UTC;
`RenewDueCertificates(tenant, 30×24h)` re-issues anything expiring within 30
days using the stored DNS provider + ACME account. On failure the old
certificate is preserved and the outcome is audited. Renewal requires no
wizard involvement. Manual `RunScheduledJobNow` (with dry-run) exists for
verification.

### 6.3 Panel consumption + expiry watch (partially missing)

- Serving: the panel consumes a cert only via `--tls-cert/--tls-key` flags
  (unit args). After a renewal, the files must be updated and the server
  restarted — this wiring is **missing** (G-1/D1).
- Expiry alerting: no certificate-expiry alert metric exists today (G-5);
  until then the wizard's post-install report and `doctor` are the
  observation points, plus the audited `cert_renew` outcomes.

### 6.4 Node certificates (grounded — requirement already satisfied)

Remote-node mTLS client certs: private keys are generated **on the node**
(`GenerateKeyAndCSR`), stored 0600 before any network call; the CP signs the
CSR (30-day default TTL, 90-day max, 24h rotation overlap, revocation
checks per request). The "private keys stay on their nodes" requirement is
**already guaranteed by the existing architecture**; the wizard adds no
cross-host key transfer.

---

## 7. Cloudflare Permission Requirements

### 7.1 Token creation (manual guided step)

URL: `https://dash.cloudflare.com/profile/api-tokens` → *Create Token* →
custom token. The wizard prints this instruction with the exact permission
list below (there is intentionally **no** API to create Cloudflare tokens —
least privilege starts with the user creating a scoped token themselves).

### 7.2 Required permissions (minimal set)

| Permission | Level | Needed for |
|---|---|---|
| Zone → Zone → Read | Include → Specific zone (recommended) | `zoneFor` hostname→zone lookup |
| Zone → DNS → Edit | Include → Specific zone | TXT create/delete for DNS-01 (wizard probe + issuance + renewals) |
| (optional, opt-in D2) | — | same DNS:Edit token covers A/AAAA creation if the user opts into wizard-managed records |

Account-scoped tokens work but zone-scoped is the documented recommendation
(**owner decision D7** for the default wording). No Cloudflare *account*
settings, no SSL/TLS zone settings, no cache/purge permissions are needed or
used.

### 7.3 Proxied hostnames — explicit boundary

If the panel hostname is proxied (orange cloud), DNS-01 still works
(TXT records are not proxied), and end-to-end TLS becomes
`visitor→Cloudflare edge→origin`. The wizard **must never** change
zone-wide SSL/TLS mode silently: it detects a proxied record, and requires
the user to either (a) confirm origin mode "Full (strict)" — recommended,
works with the issued cert — or (b) switch the record to DNS-only. This is a
prompt with an explicit accept, never a background API call (**owner
decision D3** for defaults). The API token itself never needs SSL-zone
write permission.

---

## 8. Secret Handling and Security Boundaries

| Secret | Created where | Storage | Transport | Never |
|---|---|---|---|---|
| Cloudflare API token | user (dashboard) | CP DB, encrypted (`dns_provider_credentials`, master-key AAD) | TTY/FD/env → wizard → loopback API | on nodes; in argv/logs/core config/env (G-B16 canary) |
| ACME account key | panel | CP DB, encrypted, AAD `h2mp:acme:account:key:v1:` | never leaves CP | in any view API (`ACMEAccountView` is metadata-only) |
| Panel cert private key | panel (issue) or user (import) | CP DB, encrypted | wizard never exports it | in logs; in any listing |
| Master key | installer (`ensureMasterKey`) | `/var/lib/h2mp/master.key` 0600 | must pre-exist for server | argv |
| Admin one-time password + recovery key | bootstrap | (one-time / user-held) | TTY/FD/env output channel | argv, logs |
| Enrollment token | CP API | hashed at rest; 0600 file on node | one-time, out-of-band file/fd | argv (`--enrollment-token-fd` exists precisely for this) |
| Node mTLS key | **node** | `/var/lib/h2mp-agent/tls/agent.key` 0600, 0700 dir | only CSR leaves the node | transmitted to CP, ever |
| Agent CA key | CP (`LoadOrCreateCA`) | `0700` dir / `0600` file, outside DB | n/a | DB |

Wizard rules: read secrets only via the established channels; scrub
prompt buffers; never write secrets to the report; propagate the CLI exit
code conventions (0–6) so automation can branch without parsing prose.

---

## 9. Install / Upgrade / Rollback / Recovery Behavior (grounded, reused verbatim)

- **Install**: verify → users → dirs → master key → binaries + pinned Core +
  units → configs → migrate → bootstrap → metadata → optional start.
  Idempotent re-run with identical version allowed; different version is
  redirected to `upgrade`.
- **Upgrade**: verify bundle → **verified encrypted pre-upgrade backup** →
  snapshot binaries/units/metadata → forward-only migrations → health gate →
  commit. Migration or health failure ⇒ automatic rollback of binaries/DB.
  Downgrades refused.
- **Rollback**: `h2mp-helper rollback` restores the snapshot (both modes).
- **Uninstall**: preserves data/config by default; explicit purge flags
  required for deletion (separate confirmation).
- **Offline recovery**: `RestoreOffline` + node `backup.create/verify/restore`
  (encrypted `h2mp-nodebackup-v1`; CP wraps per-backup keys with the master
  key; restore takes a durable pre-restore snapshot and rolls back on
  failure).
- **Wizard duty**: on any stage failure, stop, print the failed step with the
  underlying tool's exit code, and point at the grounded recovery verb —
  never improvise cleanup.

---

## 10. Reuse Map

| Wizard need | Existing component (reuse as-is) |
|---|---|
| Host mutation, units, users, migration, bootstrap | `internal/install` via `h2mp-helper install/upgrade/rollback/uninstall/status/doctor` |
| Bundle trust | `internal/release` verification (already inside install verbs; wizard passes bundle + external public key) |
| DNS provider storage/validation | `internal/app/dnsproviders.go` API |
| ACME account + issuance (DNS-01/HTTP-01) | `internal/app/acme.go` + `internal/acme` |
| Cloudflare calls | `internal/acme.CloudflareProvider` (wizard preflight composes `zoneFor`+`CreateTXT`/`DeleteTXT` — no new provider code) |
| Renewal | seeded `cert_renew` job + `RenewDueCertificates` |
| Cert verification/reporting | `internal/app/certificates.go` (`VerifyCertificate`, expiry fields) |
| TLS serving, redirect, HSTS, XFF | `internal/server` flags (`--tls-cert/--tls-key/--http-redirect/--trusted-proxy`) |
| Node enrollment PKI | `internal/agentremote` + `internal/agent.EnrollRemote` |
| Enrollment tokens | `CreateEnrollmentToken` / `HashEnrollmentToken` |
| Firewall model + apply | `internal/network` compiler + `internal/app/firewall.go` |
| Node backup/recovery | helper `backup.*` RPCs + `RestoreOffline` |
| Post-install checks | `install.Doctor` / `DoctorAgent` |
| Secret delivery conventions | CLI `--*-env/--*-fd/--*-stdin`/TTY patterns, exit codes 0–6 |

New code is limited to: the wizard orchestrator itself, the TLS-wiring
mechanism (D1), optional A/AAAA record support (D2), and small additive API
surfaces listed in §11.

---

## 11. Exact Missing Functionality (the complete gap list)

| # | Gap | Precise current state | Required delta |
|---|---|---|---|
| G-1 | **Panel TLS wiring automation** | Implemented (2026-12-25): fixed `/etc/h2mp/server-flags.env` via `EnvironmentFile=` in the bundle unit template; ExecStart omits `--listen` so explicit argv wins and env fills unset flags; wizard writes TLS + Agent gateway flags. | Done; real-VM verified. |
| G-2 | **Wizard orchestrator** | Implemented: `cmd/h2mp-wizard` (install/enroll/version), shipped in both signed bundles, self-bootstraps helper. | Done; P1–P4 real-VM verified. |
| G-3 | **CF token preflight** | Implemented: `PreflightZone` + wizard preflight-before-store. | Done; real Cloudflare verified. |
| G-4 | **A/AAAA record automation** | Implemented: `UpsertAddressRecord`, panel/wizard endpoints, strict IPv4/IPv6 gating. | Done; real Cloudflare A/AAAA create/idempotent/conflict verified. |
| G-5 | **Certificate-expiry alert** | Implemented: seeded rule + `expiring-certificates` endpoint + report stage. | Done; delivery mock-level only. |
| G-6 | **CP-only install knob** (P2) | Implemented (D4 resolved): `Options.PanelOnly` / `--panel-only`; wizard `control-plane` is genuinely panel-only. | Done; real-VM verified including doctor absence checks. |
| G-7 | **CLI cert/firewall/job/notify** | Deferred F-14. | Out of scope for the wizard (it uses the API), but the CLI commands remain the eventual operator surface. |
| G-8 | **Public ACME staging verification** | Verified with Let's Encrypt staging (real Cloudflare + real DNS-01); production directory remains untested by design (`--staging`). | Done for staging. |
| G-9 | **Guided token-creation handoff** | Implemented: wizard prints §7 instructions verbatim. | Done. |

Non-gaps worth restating: node key custody (§6.4), renewal automation
(§6.2), enrollment, backup/restore, and upgrade/rollback are **complete
today** and are reused unchanged.

---

## 12. Implementation Phases and Acceptance Tests

### Phase 1 — Wizard skeleton + profiles (no new privileges)

Deliver: `h2mp-wizard` stages 0/1/2/5 driving existing verbs end-to-end for
all 4 profiles; `--no-tls` path fully functional.
Acceptance:
- Fresh-VM P1 install via wizard, panel healthy on loopback, doctor all-pass.
- P3 node join driven entirely by wizard output (CP commands + node
  commands), enrollment verified, `doctor --mode agent` green.
- Re-run wizard on installed host ⇒ upgrade/verify-only path, no mutation
  surprises; `checkNoForeignFiles` still clean.
- Failure-injection: bad bundle signature / downgraded version / mixed
  channel ⇒ wizard aborts before mutation with the installer's error.

### Phase 2 — Unified Cloudflare DNS-01 + TLS (G-1, D1 landed)

Deliver: preflight (G-3), DNS provider + ACME account + issuance via loopback
API, TLS wiring mechanism, redirect + firewall prompts, post-install cert
report.
Acceptance:
- Loopback/mock-CA test (existing mock surface): token→preflight→issue→wire→
  `https` health with HSTS, 308 on `:80`; token absent from
  core config/env/logs (G-B16 canary check).
- Preflight against a stubbed CF API asserts exact missing-permission error
  for Zone:Read and DNS:Edit separately.
- Renewal: force due date ⇒ `cert_renew` re-issues, files re-wired, old cert
  preserved on injected provider failure.
- Proxied-hostname prompt (D3): wizard refuses to proceed without explicit
  SSL-mode acknowledgement; makes **zero** zone-setting API calls.

### Phase 3 — Expiry watch + reporting polish (G-5)

Acceptance: cert-expiry alert fires via in-app + webhook channel on a mock
expiry; wizard report includes issuer, notAfter, auto-renew window.

### Phase 4 — Public verification gate (G-8, owner-gated)

Acceptance: real Let's Encrypt **staging** + real Cloudflare zone, full
wizard run on a disposable VM; evidence recorded in gate-matrix style; then
a production-optional run. Requires owner-provided domain + scoped token
(D5). Until this phase, the spec's status matches the current gate-matrix:
"public ACME NOT VERIFIED".

---

## 13. Risks, Dependencies, Unresolved Owner Decisions

**Risks / dependencies**
- R1: The only deep architectural gap is G-1 — TLS wiring touches the
  release bundle's unit template, i.e. a small release-engineering change,
  not just wizard code. Mitigation: D1 mechanism review before Phase 2.
- R2: Public DNS-01 behavior (propagation timing, CF rate limits) is
  unverified against the real API; mock tests cannot catch TTL edge cases.
  Mitigation: Phase 4 gate; wizard honors ACME propagation bounds.
- R3: Wizard-driven firewall changes can lock out remote operators.
  Mitigation: default-off for SSH changes, explicit opt-in, doctor
  verification step.
- R4: `--trusted-proxy` misconfiguration would spoof XFF. Wizard enables it
  only when a reverse proxy is explicitly declared, with CIDR prompt.
- R5: Proxied origin TLS (D3) can silently downgrade security if defaulted.
  Mitigation: explicit acknowledgement; never zone-setting writes.

**Owner decisions (recorded)**
- D1 (resolved): fixed `EnvironmentFile` (`/etc/h2mp/server-flags.env`)
  consumed by the bundle unit template; implemented and verified.
- D2 (resolved): wizard may create/update A/AAAA when explicitly opted in;
  default stays manual DNS.
- D3 (resolved): proxied hostnames require explicit `full-strict`
  acknowledgement; wizard never writes zone settings.
- D4 (resolved 2026-12-25): P2 `control-plane` is **genuinely panel-only** —
  no local Agent binary/service/config/unit and no Hysteria core/instance
  unit. Implemented via `Options.PanelOnly` / helper `--panel-only`; wizard
  passes it for `control-plane`; doctor validates the panel-only layout.
- D5 (resolved during WS2): domain + zone-scoped Cloudflare token and staging
  verification authorized; real acceptance executed with LE staging.
- D6 (resolved): existing webhook channel default.
- D7 (resolved): zone-scoped token wording in wizard guidance.

---

## 14. Implementation Recommendation (single, concise)

Build the wizard as a thin, unprivileged `h2mp-wizard` orchestrator that
drives **only** existing entry points (`h2mp-helper` verbs, loopback panel
API, `h2mp` CLI), landing exactly two bounded extensions first — (1) the
G-1 TLS-wiring mechanism as a fixed `EnvironmentFile` + release-bundle unit
template update, and (2) wizard-side Cloudflare preflight composed from the
existing `CloudflareProvider` methods — then phase in expiry alerting and
the owner-gated public ACME staging verification. Everything else in this
spec (profiles, enrollment, renewal, rollback, recovery) is already
implemented and is reused unchanged.
